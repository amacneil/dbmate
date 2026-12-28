package dbmate

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/amacneil/dbmate/v2/pkg/dbutil"
)

// Error codes
var (
	ErrNoMigrationFiles                    = errors.New("no migration files found")
	ErrInvalidURL                          = errors.New("invalid url, have you set your --url flag or DATABASE_URL environment variable?")
	ErrNoRollback                          = errors.New("can't rollback: no migrations have been applied")
	ErrCantConnect                         = errors.New("unable to connect to database")
	ErrUnsupportedDriver                   = errors.New("unsupported driver")
	ErrNoMigrationName                     = errors.New("please specify a name for the new migration")
	ErrMigrationAlreadyExist               = errors.New("file already exists")
	ErrMigrationDirNotFound                = errors.New("could not find migrations directory")
	ErrMigrationNotFound                   = errors.New("can't find migration file")
	ErrCreateDirectory                     = errors.New("unable to create directory")
	ErrMigrationLockUnsupported            = errors.New("driver does not support the migration lock")
	ErrMigrationApplicationNameUnsupported = errors.New("driver does not support migration application_name")
)

// migrationFileRegexp pattern for valid migration files
var migrationFileRegexp = regexp.MustCompile(`^(\d+).*\.sql$`)

// DB allows dbmate actions to be performed on a specified database
type DB struct {
	// AutoDumpSchema generates schema.sql after each action
	AutoDumpSchema bool
	// DumpIncludePrivileges includes access privileges in PostgreSQL schema dumps.
	DumpIncludePrivileges bool
	// DatabaseURL is the database connection string
	DatabaseURL *url.URL
	// DriverName used to force specific driver (overrides deriving from url scheme)
	DriverName string
	// FS specifies the filesystem, or nil for OS filesystem
	FS fs.FS
	// Log is the interface to write stdout
	Log io.Writer
	// MigrationsDir specifies the directory or directories to find migration files
	MigrationsDir []string
	// MigrationsTableName specifies the database table to record migrations in
	MigrationsTableName string
	// SchemaFile specifies the location for schema.sql file
	SchemaFile string
	// Fail if migrations would be applied out of order
	Strict bool
	// Verbose prints the result of each statement execution
	Verbose bool
	// WaitBefore will wait for database to become available before running any actions
	WaitBefore bool
	// WaitInterval specifies length of time between connection attempts
	WaitInterval time.Duration
	// WaitTimeout specifies maximum time for connection attempts
	WaitTimeout time.Duration
	// Additional arguments for the subcommand being invoked e.g. pg_dump/mysqldump
	Args []string
	// UseMigrationLock holds an exclusive lock for the duration of the migration run,
	// so that concurrent dbmate instances wait for each other (see DriverMigrationLock)
	UseMigrationLock bool
	// MigrationLockTimeout specifies maximum time to wait for the migration lock
	MigrationLockTimeout time.Duration
	// MigrationApplicationName records the migration version in application_name during execution (PostgreSQL only)
	MigrationApplicationName bool
}

// StatusResult represents an available migration status
type StatusResult struct {
	Filename string
	Applied  bool
}

// New initializes a new dbmate database
func New(databaseURL *url.URL) *DB {
	return &DB{
		AutoDumpSchema:           true,
		DatabaseURL:              databaseURL,
		FS:                       nil,
		Log:                      os.Stdout,
		MigrationsDir:            []string{"./db/migrations"},
		MigrationsTableName:      "schema_migrations",
		SchemaFile:               "./db/schema.sql",
		Strict:                   false,
		Verbose:                  false,
		WaitBefore:               false,
		WaitInterval:             time.Second,
		WaitTimeout:              60 * time.Second,
		Args:                     []string{},
		UseMigrationLock:         false,
		MigrationLockTimeout:     5 * time.Minute,
		MigrationApplicationName: false,
	}
}

// Driver initializes the appropriate database driver
func (db *DB) Driver() (Driver, error) {
	if db.DatabaseURL == nil || db.DatabaseURL.Scheme == "" {
		return nil, ErrInvalidURL
	}

	driverName := db.DatabaseURL.Scheme
	if db.DriverName != "" {
		driverName = db.DriverName
	}
	driverFunc := drivers[driverName]
	if driverFunc == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedDriver, driverName)
	}

	config := DriverConfig{
		DatabaseURL:           db.DatabaseURL,
		Log:                   db.Log,
		MigrationsTableName:   db.MigrationsTableName,
		DumpIncludePrivileges: db.DumpIncludePrivileges,
	}
	drv := driverFunc(config)

	if db.WaitBefore {
		if err := db.wait(drv); err != nil {
			return nil, err
		}
	}

	return drv, nil
}

func (db *DB) wait(drv Driver) error {
	// attempt connection to database server
	err := drv.Ping()
	if err == nil {
		// connection successful
		return nil
	}

	fmt.Fprint(db.Log, "Waiting for database")
	for i := 0 * time.Second; i < db.WaitTimeout; i += db.WaitInterval {
		fmt.Fprint(db.Log, ".")
		time.Sleep(db.WaitInterval)

		// attempt connection to database server
		err = drv.Ping()
		if err == nil {
			// connection successful
			fmt.Fprint(db.Log, "\n")
			return nil
		}
	}

	// if we find ourselves here, we could not connect within the timeout
	fmt.Fprint(db.Log, "\n")
	return fmt.Errorf("%w: %s", ErrCantConnect, err)
}

// Wait blocks until the database server is available. It does not verify that
// the specified database exists, only that the host is ready to accept connections.
func (db *DB) Wait() error {
	drv, err := db.Driver()
	if err != nil {
		return err
	}

	// if db.WaitBefore is true, wait() will get called twice, no harm
	return db.wait(drv)
}

// CreateAndMigrate creates the database (if necessary) and runs migrations
func (db *DB) CreateAndMigrate() error {
	migrations, err := db.readMigrationFiles()
	if err != nil {
		return err
	}

	drv, err := db.Driver()
	if err != nil {
		return err
	}

	// create database if it does not already exist
	// skip this step if we cannot determine status
	// (e.g. user does not have list database permission)
	exists, err := drv.DatabaseExists()
	if err == nil && !exists {
		if err := drv.CreateDatabase(); err != nil {
			return err
		}
	}

	return db.migrate(migrations)
}

// Create creates the current database
func (db *DB) Create() error {
	drv, err := db.Driver()
	if err != nil {
		return err
	}

	return drv.CreateDatabase()
}

// Drop drops the current database (if it exists)
func (db *DB) Drop() error {
	drv, err := db.Driver()
	if err != nil {
		return err
	}

	return drv.DropDatabase()
}

// DumpSchema writes the current database schema to a file
func (db *DB) DumpSchema() error {
	drv, err := db.Driver()
	if err != nil {
		return err
	}

	sqlDB, err := db.openDatabaseForMigration(drv)
	if err != nil {
		return err
	}
	defer dbutil.CloseOrWarn(sqlDB)

	schema, err := drv.DumpSchema(sqlDB, db.Args...)
	if err != nil {
		return err
	}

	fmt.Fprintf(db.Log, "Writing: %s\n", db.SchemaFile)

	// ensure schema directory exists
	if err = ensureDir(filepath.Dir(db.SchemaFile)); err != nil {
		return err
	}

	// write schema to file
	return os.WriteFile(db.SchemaFile, schema, 0o644)
}

// LoadSchema loads schema file to the current database
func (db *DB) LoadSchema() error {
	drv, err := db.Driver()
	if err != nil {
		return err
	}

	sqlDB, err := drv.Open()
	if err != nil {
		return err
	}
	defer dbutil.CloseOrWarn(sqlDB)

	_, err = os.Stat(db.SchemaFile)
	if err != nil {
		return err
	}

	fmt.Fprintf(db.Log, "Reading: %s\n", db.SchemaFile)

	bytes, err := os.ReadFile(db.SchemaFile)
	if err != nil {
		return err
	}

	// Strip psql meta-commands (e.g., \restrict, \unrestrict) that cannot be
	// executed directly against the database server.
	bytes, err = dbutil.StripPsqlMetaCommands(bytes)
	if err != nil {
		return err
	}

	result, err := sqlDB.Exec(string(bytes))
	if err != nil {
		return err
	} else if db.Verbose {
		db.printVerbose(result)
	}

	return nil
}

// ensureDir creates a directory if it does not already exist
func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("%w `%s`", ErrCreateDirectory, dir)
	}

	return nil
}

const migrationTemplate = "-- migrate:up\n\n\n-- migrate:down\n\n"

// NewMigration creates a new migration file
func (db *DB) NewMigration(name string) error {
	// new migration name
	timestamp := time.Now().UTC().Format("20060102150405")
	if name == "" {
		return ErrNoMigrationName
	}
	name = fmt.Sprintf("%s_%s.sql", timestamp, name)

	// create migrations dir if missing
	if err := ensureDir(db.MigrationsDir[0]); err != nil {
		return err
	}

	// migrations are identified by their version, so do not create a second
	// file with the same timestamp (e.g. two migrations created within the same
	// second), which would then be rejected as a duplicate version
	for _, dir := range db.MigrationsDir {
		files, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}

		for _, file := range files {
			matches := migrationFileRegexp.FindStringSubmatch(file.Name())
			if !file.IsDir() && len(matches) >= 2 && matches[1] == timestamp {
				return fmt.Errorf("%w: migration version `%s` is already used by `%s`",
					ErrMigrationAlreadyExist, timestamp, filepath.Join(dir, file.Name()))
			}
		}
	}

	// check file does not already exist
	path := filepath.Join(db.MigrationsDir[0], name)
	fmt.Fprintf(db.Log, "Creating migration: %s\n", path)

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return ErrMigrationAlreadyExist
	}

	// write new migration
	return os.WriteFile(path, []byte(migrationTemplate), 0o666)
}

func doTransaction(sqlDB *sql.DB, txFunc func(dbutil.Transaction) error) error {
	tx, err := sqlDB.Begin()
	if err != nil {
		return err
	}

	if err := txFunc(tx); err != nil {
		if err1 := tx.Rollback(); err1 != nil {
			return err1
		}

		return err
	}

	return tx.Commit()
}

func (db *DB) openDatabaseForMigration(drv Driver) (*sql.DB, error) {
	sqlDB, err := drv.Open()
	if err != nil {
		return nil, err
	}

	if err := drv.CreateMigrationsTable(sqlDB); err != nil {
		dbutil.CloseOrWarn(sqlDB)
		return nil, err
	}

	return sqlDB, nil
}

// Migrate migrates database to the latest version
func (db *DB) Migrate() error {
	migrations, err := db.readMigrationFiles()
	if err != nil {
		return err
	}
	return db.migrate(migrations)
}

func (db *DB) migrate(migrations []Migration) error {
	drv, err := db.Driver()
	if err != nil {
		return err
	}

	if db.MigrationApplicationName {
		if _, ok := drv.(DriverMigrationContext); !ok {
			return ErrMigrationApplicationNameUnsupported
		}
	}

	var sqlDB *sql.DB
	if db.UseMigrationLock {
		drvLock, ok := drv.(DriverMigrationLock)
		if !ok {
			return ErrMigrationLockUnsupported
		}

		// every statement below runs on the connection holding the lock, and the
		// deferred close is what releases it (see DriverMigrationLock)
		sqlDB, err = drvLock.OpenWithMigrationLock(db.MigrationLockTimeout)
	} else {
		sqlDB, err = drv.Open()
	}
	if err != nil {
		return err
	}
	defer dbutil.CloseOrWarn(sqlDB)

	// applied migrations must be read after the lock is acquired, otherwise an
	// instance that waited for the lock would re-apply what the holder just did
	if err := markAppliedMigrations(drv, sqlDB, migrations); err != nil {
		return err
	}

	if len(migrations) == 0 {
		return ErrNoMigrationFiles
	}

	highestAppliedMigrationVersion := ""
	pendingMigrations := []Migration{}
	for _, migration := range migrations {
		if migration.Applied {
			if db.Strict && highestAppliedMigrationVersion <= migration.Version {
				highestAppliedMigrationVersion = migration.Version
			}
		} else {
			pendingMigrations = append(pendingMigrations, migration)
		}
	}

	// an applied migration whose file is missing still sets the order
	highestAppliedNote := ""
	if db.Strict && len(pendingMigrations) > 0 {
		missing, err := appliedMigrationsWithoutFile(drv, sqlDB, migrations)
		if err != nil {
			return err
		}
		if n := len(missing); n > 0 && missing[n-1] > highestAppliedMigrationVersion {
			highestAppliedMigrationVersion = missing[n-1]
			highestAppliedNote = " (file not found)"
		}
	}

	if len(pendingMigrations) > 0 && db.Strict && pendingMigrations[0].Version <= highestAppliedMigrationVersion {
		return fmt.Errorf(
			"migration `%s` is out of order with already applied migrations, the version number has to be higher than the applied migration `%s`%s in --strict mode",
			pendingMigrations[0].Version,
			highestAppliedMigrationVersion,
			highestAppliedNote,
		)
	}

	if err := drv.CreateMigrationsTable(sqlDB); err != nil {
		return err
	}

	for _, migration := range pendingMigrations {
		fmt.Fprintf(db.Log, "Applying: %s\n", migration.FileName)

		start := time.Now()

		parsed, err := migration.Parse()
		if err != nil {
			return err
		}

		for i, migrationSection := range parsed {
			// record the migration version only after the final section, so a
			// file with multiple migrate:up sections inserts its version
			// exactly once instead of once per section (see #820).
			isLastSection := i == len(parsed)-1
			execMigration := func(tx dbutil.Transaction) error {
				// run actual migration
				result, err := tx.Exec(migrationSection.Up)
				if err != nil {
					return drv.QueryError(migrationSection.Up, err)
				} else if db.Verbose {
					db.printVerbose(result)
				}

				// record migration
				if !isLastSection {
					return nil
				}
				return drv.InsertMigration(tx, migration.Version)
			}

			if migrationSection.UpOptions.Transaction() {
				// begin transaction
				err = doTransaction(sqlDB, func(tx dbutil.Transaction) error {
					if db.MigrationApplicationName {
						if ctxDrv, ok := drv.(DriverMigrationContext); ok {
							if err := ctxDrv.SetMigrationContext(tx, migration.Version); err != nil {
								return err
							}
						}
					}

					return execMigration(tx)
				})
			} else {
				// run outside of transaction
				err = execMigration(sqlDB)
			}

			if err != nil {
				return err
			}
		}

		elapsed := time.Since(start)
		fmt.Fprintf(db.Log, "Applied: %s in %s\n", migration.FileName, elapsed)
	}

	// automatically update schema file, silence errors
	if db.AutoDumpSchema {
		_ = db.DumpSchema()
	}

	return nil
}

func (db *DB) printVerbose(result sql.Result) {
	lastInsertID, err := result.LastInsertId()
	if err == nil {
		fmt.Fprintf(db.Log, "Last insert ID: %d\n", lastInsertID)
	}
	rowsAffected, err := result.RowsAffected()
	if err == nil {
		fmt.Fprintf(db.Log, "Rows affected: %d\n", rowsAffected)
	}
}

func (db *DB) readMigrationsDir(dir string) ([]fs.DirEntry, error) {
	path := path.Clean(dir)

	// We use nil instead of os.DirFS() because DirFS cannot support both relative and absolute
	// directory paths - it must be anchored at either "." or "/", which we do not know in advance.
	// See: https://github.com/amacneil/dbmate/issues/403
	if db.FS == nil {
		return os.ReadDir(path)
	}

	return fs.ReadDir(db.FS, path)
}

// FindMigrations lists all available migrations
func (db *DB) FindMigrations() ([]Migration, error) {
	migrations, err := db.readMigrationFiles()
	if err != nil {
		return nil, err
	}

	drv, err := db.Driver()
	if err != nil {
		return nil, err
	}

	sqlDB, err := drv.Open()
	if err != nil {
		return nil, err
	}
	defer dbutil.CloseOrWarn(sqlDB)

	if err := markAppliedMigrations(drv, sqlDB, migrations); err != nil {
		return nil, err
	}
	return migrations, nil
}

// checkLatestAppliedMigrationFile returns an error if the most recently applied
// migration has no file, so rollback does not silently undo an older one instead
func checkLatestAppliedMigrationFile(drv Driver, sqlDB *sql.DB, latest *Migration) error {
	applied, err := drv.SelectMigrations(sqlDB, -1)
	if err != nil {
		return err
	}

	missing := ""
	for version := range applied {
		if (latest == nil || version > latest.Version) && version > missing {
			missing = version
		}
	}

	if missing != "" {
		return fmt.Errorf("%w for applied migration `%s`, can't rollback in --strict mode", ErrMigrationNotFound, missing)
	}

	return nil
}

// markAppliedMigrations reads the ledger through the caller's connection.
func markAppliedMigrations(drv Driver, sqlDB *sql.DB, migrations []Migration) error {
	exists, err := drv.MigrationsTableExists(sqlDB)
	if err != nil || !exists {
		return err
	}
	applied, err := drv.SelectMigrations(sqlDB, -1)
	if err != nil {
		return err
	}
	for i := range migrations {
		_, migrations[i].Applied = applied[migrations[i].Version]
	}
	return nil
}

// readMigrationFiles validates version uniqueness across all migration directories.
func (db *DB) readMigrationFiles() ([]Migration, error) {
	migrations := []Migration{}
	pathsByVersion := map[string]string{}
	for _, dir := range db.MigrationsDir {
		// find filesystem migrations
		files, err := db.readMigrationsDir(dir)
		if err != nil {
			return nil, fmt.Errorf("%w `%s`", ErrMigrationDirNotFound, dir)
		}

		for _, file := range files {
			if file.IsDir() {
				continue
			}

			matches := migrationFileRegexp.FindStringSubmatch(file.Name())
			if len(matches) < 2 {
				continue
			}

			version := matches[1]
			filePath := path.Join(dir, file.Name())
			if previous, exists := pathsByVersion[version]; exists {
				return nil, fmt.Errorf("duplicate migration version `%s` in `%s` and `%s`", version, previous, filePath)
			}
			pathsByVersion[version] = filePath

			migrations = append(migrations, Migration{
				FileName: file.Name(),
				FilePath: filePath,
				FS:       db.FS,
				Version:  version,
			})
		}
	}

	sort.Slice(
		migrations, func(i, j int) bool {
			return migrations[i].FileName < migrations[j].FileName
		},
	)

	return migrations, nil
}

// Rollback rolls back the most recent migration
func (db *DB) Rollback() error {
	migrations, err := db.readMigrationFiles()
	if err != nil {
		return err
	}

	drv, err := db.Driver()
	if err != nil {
		return err
	}

	if db.MigrationApplicationName {
		if _, ok := drv.(DriverMigrationContext); !ok {
			return ErrMigrationApplicationNameUnsupported
		}
	}

	sqlDB, err := db.openDatabaseForMigration(drv)
	if err != nil {
		return err
	}
	defer dbutil.CloseOrWarn(sqlDB)

	// find last applied migration
	var latest *Migration
	if err := markAppliedMigrations(drv, sqlDB, migrations); err != nil {
		return err
	}

	for i, migration := range migrations {
		if migration.Applied {
			latest = &migrations[i]
		}
	}

	if db.Strict {
		if err := checkLatestAppliedMigrationFile(drv, sqlDB, latest); err != nil {
			return err
		}
	}

	if latest == nil {
		return ErrNoRollback
	}

	fmt.Fprintf(db.Log, "Rolling back: %s\n", latest.FileName)

	start := time.Now()

	parsedSections, err := latest.Parse()
	if err != nil {
		return err
	}

	// roll back sections in reverse order, so a later section is undone
	// before an earlier one it may depend on
	for i := len(parsedSections) - 1; i >= 0; i-- {
		migrationSection := parsedSections[i]
		// remove the migration record only after the final section to run
		// (the first in the file), so a file with multiple migrate:down
		// sections deletes its version exactly once instead of once per
		// section (see #820).
		isLastSection := i == 0
		execMigration := func(tx dbutil.Transaction) error {
			// rollback migration
			result, err := tx.Exec(migrationSection.Down)
			if err != nil {
				return drv.QueryError(migrationSection.Down, err)
			} else if db.Verbose {
				db.printVerbose(result)
			}

			// remove migration record
			if !isLastSection {
				return nil
			}
			return drv.DeleteMigration(tx, latest.Version)
		}

		if migrationSection.DownOptions.Transaction() {
			// begin transaction
			err = doTransaction(sqlDB, func(tx dbutil.Transaction) error {
				if db.MigrationApplicationName {
					if ctxDrv, ok := drv.(DriverMigrationContext); ok {
						if err := ctxDrv.SetMigrationContext(tx, latest.Version); err != nil {
							return err
						}
					}
				}

				return execMigration(tx)
			})
		} else {
			// run outside of transaction
			err = execMigration(sqlDB)
		}

		if err != nil {
			return err
		}
	}

	elapsed := time.Since(start)
	fmt.Fprintf(db.Log, "Rolled back: %s in %s\n", latest.FileName, elapsed)

	// automatically update schema file, silence errors
	if db.AutoDumpSchema {
		_ = db.DumpSchema()
	}

	return nil
}

// Status shows the status of all migrations
func (db *DB) Status(quiet bool) (int, error) {
	results, err := db.readMigrationFiles()
	if err != nil {
		return -1, err
	}

	drv, err := db.Driver()
	if err != nil {
		return -1, err
	}

	sqlDB, err := drv.Open()
	if err != nil {
		return -1, err
	}
	defer dbutil.CloseOrWarn(sqlDB)

	if err := markAppliedMigrations(drv, sqlDB, results); err != nil {
		return -1, err
	}

	missing, err := appliedMigrationsWithoutFile(drv, sqlDB, results)
	if err != nil {
		return -1, err
	}

	type statusLine struct {
		version string
		text    string
	}
	lines := make([]statusLine, 0, len(results)+len(missing))

	var totalApplied, totalPending int
	for _, res := range results {
		if res.Applied {
			lines = append(lines, statusLine{res.Version, fmt.Sprintf("[X] %s", res.FileName)})
			totalApplied++
		} else {
			lines = append(lines, statusLine{res.Version, fmt.Sprintf("[ ] %s", res.FileName)})
			totalPending++
		}
	}
	for _, version := range missing {
		lines = append(lines, statusLine{version, fmt.Sprintf("[?] %s (file not found)", version)})
		totalApplied++
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].version < lines[j].version })

	if !quiet {
		for _, line := range lines {
			fmt.Fprintln(db.Log, line.text)
		}
		fmt.Fprintln(db.Log)
		fmt.Fprintf(db.Log, "Applied: %d\n", totalApplied)
		fmt.Fprintf(db.Log, "Pending: %d\n", totalPending)
	}

	if db.Strict && len(missing) > 0 {
		noun := "migration"
		if len(missing) > 1 {
			noun = "migrations"
		}
		return totalPending, fmt.Errorf(
			"%w for applied %s `%s` in --strict mode",
			ErrMigrationNotFound,
			noun,
			strings.Join(missing, "`, `"),
		)
	}

	return totalPending, nil
}

// appliedMigrationsWithoutFile returns the sorted versions recorded in the
// migrations table that have no matching migration file
func appliedMigrationsWithoutFile(drv Driver, sqlDB *sql.DB, migrations []Migration) ([]string, error) {
	exists, err := drv.MigrationsTableExists(sqlDB)
	if err != nil || !exists {
		return nil, err
	}

	applied, err := drv.SelectMigrations(sqlDB, -1)
	if err != nil {
		return nil, err
	}

	for _, migration := range migrations {
		delete(applied, migration.Version)
	}

	missing := make([]string, 0, len(applied))
	for version := range applied {
		missing = append(missing, version)
	}
	sort.Strings(missing)

	return missing, nil
}
