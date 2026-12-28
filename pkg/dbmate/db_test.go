package dbmate_test

import (
	"bytes"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	"github.com/amacneil/dbmate/v2/pkg/dbtest"
	"github.com/amacneil/dbmate/v2/pkg/dbutil"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/mysql"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/postgres"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/sqlite"

	"github.com/stretchr/testify/require"
	"github.com/zenizh/go-capturer"
)

var rootDir string

func sqliteTestURL(t *testing.T) *url.URL {
	return dbtest.MustParseURL(t, "sqlite:dbmate_test.sqlite3")
}

func sqliteBrokenTestURL(t *testing.T) *url.URL {
	return dbtest.MustParseURL(t, "sqlite:/doesnotexist/dbmate_test.sqlite3")
}

func mysqlTestURL(t *testing.T) *url.URL {
	u := dbtest.GetenvURLOrSkip(t, "MYSQL_TEST_URL")
	return dbtest.MustParseURL(t, u.String())
}

func postgresTestURL(t *testing.T) *url.URL {
	u := dbtest.GetenvURLOrSkip(t, "POSTGRES_TEST_URL")
	return dbtest.MustParseURL(t, u.String())
}

func newTestDB(t *testing.T, u *url.URL) *dbmate.DB {
	var err error

	// find root directory relative to current directory
	if rootDir == "" {
		rootDir, err = filepath.Abs("../..")
		require.NoError(t, err)
	}

	t.Chdir(rootDir + "/testdata")

	db := dbmate.New(u)
	db.AutoDumpSchema = false

	return db
}

func TestNew(t *testing.T) {
	db := dbmate.New(dbtest.MustParseURL(t, "foo:test"))
	require.True(t, db.AutoDumpSchema)
	require.Equal(t, "foo:test", db.DatabaseURL.String())
	require.Equal(t, []string{"./db/migrations"}, db.MigrationsDir)
	require.Equal(t, "schema_migrations", db.MigrationsTableName)
	require.Equal(t, "./db/schema.sql", db.SchemaFile)
	require.False(t, db.WaitBefore)
	require.Equal(t, time.Second, db.WaitInterval)
	require.Equal(t, 60*time.Second, db.WaitTimeout)
	require.Empty(t, db.DriverName)
	require.False(t, db.UseMigrationLock)
	require.Equal(t, 5*time.Minute, db.MigrationLockTimeout)
	require.False(t, db.MigrationApplicationName)
}

func TestGetDriver(t *testing.T) {
	t.Run("missing URL", func(t *testing.T) {
		db := dbmate.New(nil)
		drv, err := db.Driver()
		require.Nil(t, drv)
		require.EqualError(t, err, "invalid url, have you set your --url flag or DATABASE_URL environment variable?")
	})

	t.Run("missing schema", func(t *testing.T) {
		db := dbmate.New(dbtest.MustParseURL(t, "//hi"))
		drv, err := db.Driver()
		require.Nil(t, drv)
		require.EqualError(t, err, "invalid url, have you set your --url flag or DATABASE_URL environment variable?")
	})

	t.Run("invalid driver", func(t *testing.T) {
		db := dbmate.New(dbtest.MustParseURL(t, "foo://bar"))
		drv, err := db.Driver()
		require.EqualError(t, err, "unsupported driver: foo")
		require.Nil(t, drv)
	})

	t.Run("driver name override", func(t *testing.T) {
		// URL has invalid scheme "foo", but we force "sqlite" via DriverName
		db := dbmate.New(dbtest.MustParseURL(t, "foo:dbmate_test.sqlite3"))
		db.DriverName = "sqlite"

		drv, err := db.Driver()
		require.NoError(t, err)
		require.NotNil(t, drv)
		// Verify actual scheme is not changed
		require.Equal(t, db.DatabaseURL.Scheme, "foo")
	})

	t.Run("driver name override with invalid driver", func(t *testing.T) {
		// URL is valid sqlite, but we force a non-existent driver
		db := dbmate.New(dbtest.MustParseURL(t, "sqlite:dbmate_test.sqlite3"))
		db.DriverName = "notadriver"

		drv, err := db.Driver()
		require.EqualError(t, err, "unsupported driver: notadriver")
		require.Nil(t, drv)
	})
}

func TestWait(t *testing.T) {
	db := newTestDB(t, sqliteTestURL(t))

	// speed up retry loop for testing
	db.WaitInterval = time.Millisecond
	db.WaitTimeout = 5 * time.Millisecond

	t.Run("valid connection", func(t *testing.T) {
		err := db.Wait()
		require.NoError(t, err)
	})

	t.Run("invalid connection", func(t *testing.T) {
		db.DatabaseURL = sqliteBrokenTestURL(t)

		err := db.Wait()
		require.Error(t, err)
		require.Contains(t, err.Error(), "unable to connect to database: unable to open database file:")
	})
}

func TestDumpSchema(t *testing.T) {
	db := newTestDB(t, sqliteTestURL(t))

	// create custom schema file directory
	dir := t.TempDir()

	// create schema.sql in subdirectory to test creating directory
	db.SchemaFile = filepath.Join(dir, "/schema/schema.sql")

	// drop database
	err := db.Drop()
	require.NoError(t, err)

	// create and migrate
	err = db.CreateAndMigrate()
	require.NoError(t, err)

	// schema.sql should not exist
	_, err = os.Stat(db.SchemaFile)
	require.True(t, os.IsNotExist(err))

	// dump schema
	err = db.DumpSchema()
	require.NoError(t, err)

	// verify schema
	schema, err := os.ReadFile(db.SchemaFile)
	require.NoError(t, err)
	require.Contains(t, string(schema), "-- Dbmate schema migrations")
}

// TestDumpSchemaExtraArgs test that extra arguments are received by DumpSchema by passing undefined arguments
func TestDumpSchemaExtraArgs(t *testing.T) {
	t.Run("MySQL", func(t *testing.T) {
		db := newTestDB(t, mysqlTestURL(t))

		// drop database
		err := db.Drop()
		require.NoError(t, err)

		// create and migrate
		err = db.CreateAndMigrate()
		require.NoError(t, err)

		// Dump schema passing the undefined extra args
		db.Args = []string{"--non-existing-argument"}
		err = db.DumpSchema()

		// assert error is returned and contains the invalid argument
		require.Error(t, err)
		require.Contains(t, err.Error(), "unknown option '--non-existing-argument'")
	})
	t.Run("PostgresSQL", func(t *testing.T) {
		db := newTestDB(t, postgresTestURL(t))

		// drop database
		err := db.Drop()
		require.NoError(t, err)

		// create and migrate
		err = db.CreateAndMigrate()
		require.NoError(t, err)

		// Dump schema passing the undefined extra args
		db.Args = []string{"--non-existing-argument"}
		err = db.DumpSchema()

		// assert error is returned and contains the invalid argument
		require.Error(t, err)
		require.Contains(t, err.Error(), "unrecognized option '--non-existing-argument'")
	})
}

func TestAutoDumpSchema(t *testing.T) {
	db := newTestDB(t, sqliteTestURL(t))
	db.AutoDumpSchema = true

	// create custom schema file directory
	dir := t.TempDir()

	// create schema.sql in subdirectory to test creating directory
	db.SchemaFile = filepath.Join(dir, "/schema/schema.sql")

	// drop database
	err := db.Drop()
	require.NoError(t, err)

	// schema.sql should not exist
	_, err = os.Stat(db.SchemaFile)
	require.True(t, os.IsNotExist(err))

	// create and migrate
	err = db.CreateAndMigrate()
	require.NoError(t, err)

	// verify schema
	schema, err := os.ReadFile(db.SchemaFile)
	require.NoError(t, err)
	require.Contains(t, string(schema), "-- Dbmate schema migrations")

	// remove schema
	err = os.Remove(db.SchemaFile)
	require.NoError(t, err)

	// rollback
	err = db.Rollback()
	require.NoError(t, err)

	// schema should be recreated
	schema, err = os.ReadFile(db.SchemaFile)
	require.NoError(t, err)
	require.Contains(t, string(schema), "-- Dbmate schema migrations")
}

func TestLoadSchema(t *testing.T) {
	db := newTestDB(t, sqliteTestURL(t))
	drv, err := db.Driver()
	require.NoError(t, err)

	// create custom schema file directory
	dir := t.TempDir()

	// create schema.sql in subdirectory to test creating directory
	db.SchemaFile = filepath.Join(dir, "/schema/schema.sql")

	// prepare database state
	err = db.Drop()
	require.NoError(t, err)
	err = db.CreateAndMigrate()
	require.NoError(t, err)

	// schema.sql should not exist
	_, err = os.Stat(db.SchemaFile)
	require.True(t, os.IsNotExist(err))

	// load schema should return error
	err = db.LoadSchema()
	require.Error(t, err)
	require.Regexp(t, "(no such file or directory|system cannot find the path specified)", err.Error())

	// create schema file
	err = db.DumpSchema()
	require.NoError(t, err)

	// schema.sql should exist
	_, err = os.Stat(db.SchemaFile)
	require.NoError(t, err)

	// drop and create database
	err = db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	// load schema.sql into database
	err = db.LoadSchema()
	require.NoError(t, err)

	// verify result
	sqlDB, err := drv.Open()
	require.NoError(t, err)
	defer dbutil.MustClose(sqlDB)

	// check applied migrations
	appliedMigrations, err := drv.SelectMigrations(sqlDB, -1)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"20200227231541": true, "20151129054053": true}, appliedMigrations)

	// users and posts tables have been created
	var count int
	err = sqlDB.QueryRow("select count(*) from users").Scan(&count)
	require.NoError(t, err)
	err = sqlDB.QueryRow("select count(*) from posts").Scan(&count)
	require.NoError(t, err)
}

func checkWaitCalled(t *testing.T, db *dbmate.DB, command func() error) {
	oldDatabaseURL := db.DatabaseURL
	db.DatabaseURL = sqliteBrokenTestURL(t)

	err := command()
	require.Error(t, err)
	require.Contains(t, err.Error(), "unable to connect to database: unable to open database file:")

	db.DatabaseURL = oldDatabaseURL
}

func testWaitBefore(t *testing.T, verbose bool) {
	u := sqliteTestURL(t)
	db := newTestDB(t, u)
	db.Verbose = verbose
	db.WaitBefore = true

	// so that checkWaitCalled returns quickly
	db.WaitInterval = time.Millisecond
	db.WaitTimeout = 5 * time.Millisecond

	// drop database
	err := db.Drop()
	require.NoError(t, err)
	checkWaitCalled(t, db, db.Drop)

	// create
	err = db.Create()
	require.NoError(t, err)
	checkWaitCalled(t, db, db.Create)

	// create and migrate
	err = db.CreateAndMigrate()
	require.NoError(t, err)
	checkWaitCalled(t, db, db.CreateAndMigrate)

	// migrate
	err = db.Migrate()
	require.NoError(t, err)
	checkWaitCalled(t, db, db.Migrate)

	// rollback
	err = db.Rollback()
	require.NoError(t, err)
	checkWaitCalled(t, db, db.Rollback)

	// dump
	err = db.DumpSchema()
	require.NoError(t, err)
	checkWaitCalled(t, db, db.DumpSchema)

	// drop and recreate database before load
	err = db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	// load
	err = db.LoadSchema()
	require.NoError(t, err)
	checkWaitCalled(t, db, db.LoadSchema)
}

func TestWaitBefore(t *testing.T) {
	testWaitBefore(t, false)
}

func TestWaitBeforeVerbose(t *testing.T) {
	output := capturer.CaptureOutput(func() {
		testWaitBefore(t, true)
	})
	re := regexp.MustCompile(`((Applied|Rolled back): .* in) ([\w.,µ]+)`)
	maskedOutput := re.ReplaceAllString(output, "$1 ELAPSED")
	require.Contains(t, maskedOutput,
		`Applying: 20151129054053_test_migration.sql
Last insert ID: 1
Rows affected: 1
Applied: 20151129054053_test_migration.sql in ELAPSED
Applying: 20200227231541_test_posts.sql
Last insert ID: 1
Rows affected: 1
Applied: 20200227231541_test_posts.sql in ELAPSED`)
	require.Contains(t, maskedOutput,
		`Rolling back: 20200227231541_test_posts.sql
Last insert ID: 0
Rows affected: 0
Rolled back: 20200227231541_test_posts.sql in ELAPSED`)
}

func testEachURL(t *testing.T, fn func(*testing.T, *url.URL)) {
	t.Run("sqlite", func(t *testing.T) {
		fn(t, sqliteTestURL(t))
	})

	optionalTestURLs := []string{"MYSQL_TEST_URL", "POSTGRES_TEST_URL"}
	for _, varname := range optionalTestURLs {
		// split on underscore and take first part
		testname := strings.ToLower(strings.Split(varname, "_")[0])
		t.Run(testname, func(t *testing.T) {
			u := dbtest.GetenvURLOrSkip(t, varname)
			fn(t, u)
		})
	}
}

func TestMigrate(t *testing.T) {
	testEachURL(t, func(t *testing.T, u *url.URL) {
		db := newTestDB(t, u)
		drv, err := db.Driver()
		require.NoError(t, err)

		// drop and recreate database
		err = db.Drop()
		require.NoError(t, err)
		err = db.Create()
		require.NoError(t, err)

		// migrate
		err = db.Migrate()
		require.NoError(t, err)

		// verify results
		sqlDB, err := drv.Open()
		require.NoError(t, err)
		defer dbutil.MustClose(sqlDB)

		// check applied migrations
		appliedMigrations, err := drv.SelectMigrations(sqlDB, -1)
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"20200227231541": true, "20151129054053": true}, appliedMigrations)

		// users table have records
		count := 0
		err = sqlDB.QueryRow("select count(*) from users").Scan(&count)
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})
}

func TestUp(t *testing.T) {
	testEachURL(t, func(t *testing.T, u *url.URL) {
		db := newTestDB(t, u)
		drv, err := db.Driver()
		require.NoError(t, err)

		// drop database
		err = db.Drop()
		require.NoError(t, err)

		// create and migrate
		err = db.CreateAndMigrate()
		require.NoError(t, err)

		// verify results
		sqlDB, err := drv.Open()
		require.NoError(t, err)
		defer dbutil.MustClose(sqlDB)

		// check applied migrations
		appliedMigrations, err := drv.SelectMigrations(sqlDB, -1)
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"20200227231541": true, "20151129054053": true}, appliedMigrations)

		// users table have records
		count := 0
		err = sqlDB.QueryRow("select count(*) from users").Scan(&count)
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})
}

func TestMigrateMultipleSectionsInSingleFile(t *testing.T) {
	// Regression test for #820: a migration file with more than one
	// migrate:up section must record its version exactly once. Previously the
	// version was inserted once per section, so the second section failed with
	// a duplicate schema_migrations primary key and its changes were lost.
	mapFS := fstest.MapFS{
		"db/migrations/001_multi_section.sql": {
			Data: []byte(`-- migrate:up
create table users (id integer);
-- migrate:down
drop table users;
-- migrate:up
create table posts (id integer);
-- migrate:down
drop table posts;
`),
		},
	}

	db := newTestDB(t, sqliteTestURL(t))
	db.FS = mapFS

	drv, err := db.Driver()
	require.NoError(t, err)

	err = db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	// migrate must not fail with a duplicate schema_migrations key
	err = db.Migrate()
	require.NoError(t, err)

	sqlDB, err := drv.Open()
	require.NoError(t, err)
	defer dbutil.MustClose(sqlDB)

	// both sections were applied
	var count int
	err = sqlDB.QueryRow("select count(*) from users").Scan(&count)
	require.NoError(t, err)
	err = sqlDB.QueryRow("select count(*) from posts").Scan(&count)
	require.NoError(t, err)

	// the migration version was recorded exactly once
	err = sqlDB.QueryRow("select count(*) from schema_migrations").Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	// rollback removes the record exactly once and drops both objects
	err = db.Rollback()
	require.NoError(t, err)

	err = sqlDB.QueryRow("select count(*) from schema_migrations").Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 0, count)

	err = sqlDB.QueryRow("select count(*) from users").Scan(&count)
	require.Error(t, err)
	err = sqlDB.QueryRow("select count(*) from posts").Scan(&count)
	require.Error(t, err)
}

func TestRollback(t *testing.T) {
	testEachURL(t, func(t *testing.T, u *url.URL) {
		db := newTestDB(t, u)
		drv, err := db.Driver()
		require.NoError(t, err)

		// drop and create database
		err = db.Drop()
		require.NoError(t, err)
		err = db.Create()
		require.NoError(t, err)

		// rollback should return error
		err = db.Rollback()
		require.Error(t, err)
		require.ErrorContains(t, err, "can't rollback: no migrations have been applied")

		// migrate database
		err = db.Migrate()
		require.NoError(t, err)

		// verify migration
		sqlDB, err := drv.Open()
		require.NoError(t, err)
		defer dbutil.MustClose(sqlDB)

		// check applied migrations
		appliedMigrations, err := drv.SelectMigrations(sqlDB, -1)
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"20200227231541": true, "20151129054053": true}, appliedMigrations)

		// users and posts tables have been created
		var count int
		err = sqlDB.QueryRow("select count(*) from users").Scan(&count)
		require.NoError(t, err)
		err = sqlDB.QueryRow("select count(*) from posts").Scan(&count)
		require.NoError(t, err)

		// rollback second migration
		err = db.Rollback()
		require.NoError(t, err)

		// one migration remaining
		err = sqlDB.QueryRow("select count(*) from schema_migrations").Scan(&count)
		require.NoError(t, err)
		require.Equal(t, 1, count)

		// posts table was deleted
		err = sqlDB.QueryRow("select count(*) from posts").Scan(&count)
		require.NotNil(t, err)
		require.Regexp(t, "(does not exist|doesn't exist|no such table)", err.Error())

		// users table still exists
		err = sqlDB.QueryRow("select count(*) from users").Scan(&count)
		require.Nil(t, err)

		// rollback first migration
		err = db.Rollback()
		require.NoError(t, err)

		// no migrations remaining
		err = sqlDB.QueryRow("select count(*) from schema_migrations").Scan(&count)
		require.NoError(t, err)
		require.Equal(t, 0, count)

		// posts table was deleted
		err = sqlDB.QueryRow("select count(*) from posts").Scan(&count)
		require.NotNil(t, err)
		require.Regexp(t, "(does not exist|doesn't exist|no such table)", err.Error())

		// users table was deleted
		err = sqlDB.QueryRow("select count(*) from users").Scan(&count)
		require.NotNil(t, err)
		require.Regexp(t, "(does not exist|doesn't exist|no such table)", err.Error())
	})
}

func TestFindMigrations(t *testing.T) {
	testEachURL(t, func(t *testing.T, u *url.URL) {
		db := newTestDB(t, u)
		drv, err := db.Driver()
		require.NoError(t, err)

		// drop, recreate, and migrate database
		err = db.Drop()
		require.NoError(t, err)
		err = db.Create()
		require.NoError(t, err)

		// verify migration
		sqlDB, err := drv.Open()
		require.NoError(t, err)
		defer dbutil.MustClose(sqlDB)

		// two pending
		results, err := db.FindMigrations()
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.False(t, results[0].Applied)
		require.False(t, results[1].Applied)
		migrationsTableExists, err := drv.MigrationsTableExists(sqlDB)
		require.NoError(t, err)
		require.False(t, migrationsTableExists)

		// run migrations
		err = db.Migrate()
		require.NoError(t, err)

		// two applied
		results, err = db.FindMigrations()
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.True(t, results[0].Applied)
		require.True(t, results[1].Applied)

		// rollback last migration
		err = db.Rollback()
		require.NoError(t, err)

		// one applied, one pending
		results, err = db.FindMigrations()
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.True(t, results[0].Applied)
		require.False(t, results[1].Applied)
	})
}

func TestDuplicateMigrationVersionsFailBeforeOpeningDatabase(t *testing.T) {
	tests := []struct {
		name        string
		dirs        []string
		files       fstest.MapFS
		strict      bool
		expectedErr string
	}{
		{
			name: "single directory",
			dirs: []string{"db/migrations"},
			files: fstest.MapFS{
				"db/migrations/20260528_first.sql":  {},
				"db/migrations/20260528_second.sql": {},
			},
			expectedErr: "duplicate migration version `20260528` in `db/migrations/20260528_first.sql` and `db/migrations/20260528_second.sql`",
		},
		{
			name: "across directories",
			dirs: []string{"one", "two"},
			files: fstest.MapFS{
				"one/20260528_first.sql":  {},
				"two/20260528_second.sql": {},
			},
			strict:      true,
			expectedErr: "duplicate migration version `20260528` in `one/20260528_first.sql` and `two/20260528_second.sql`",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			database := filepath.Join(t.TempDir(), "duplicate.sqlite3")
			db := dbmate.New(dbtest.MustParseURL(t, "sqlite:"+database))
			db.MigrationsDir = tc.dirs
			db.FS = tc.files
			db.Strict = tc.strict

			checkError := func(err error) {
				t.Helper()
				require.EqualError(t, err, tc.expectedErr)
			}
			checkError(db.CreateAndMigrate())
			checkError(db.CreateAndMigrate()) // Retrying must fail without creating the database.
			checkError(db.Migrate())
			checkError(db.Rollback())
			_, err := db.FindMigrations()
			checkError(err)
			_, err = db.Status(false)
			checkError(err)
			require.NoFileExists(t, database)
		})
	}
}

func TestNewMigrationVersionAlreadyUsed(t *testing.T) {
	// The version is the timestamp in seconds, so a migration created within the
	// same second as another one would get the same version. Use the next few
	// seconds too, so that the test does not depend on when the clock ticks.
	usedVersions := func() []string {
		now := time.Now().UTC()
		versions := []string{}
		for i := range 3 {
			versions = append(versions, now.Add(time.Duration(i)*time.Second).Format("20060102150405"))
		}
		return versions
	}

	t.Run("in the same directory", func(t *testing.T) {
		dir := t.TempDir()
		for _, version := range usedVersions() {
			require.NoError(t, os.WriteFile(filepath.Join(dir, version+"_first.sql"), nil, 0o644))
		}

		db := dbmate.New(nil)
		db.Log = &bytes.Buffer{}
		db.MigrationsDir = []string{dir}

		err := db.NewMigration("second")
		require.ErrorIs(t, err, dbmate.ErrMigrationAlreadyExist)
		require.Contains(t, err.Error(), "_first.sql")

		files, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Len(t, files, 3)
	})

	t.Run("in another migrations directory", func(t *testing.T) {
		dir, otherDir := t.TempDir(), t.TempDir()
		for _, version := range usedVersions() {
			require.NoError(t, os.WriteFile(filepath.Join(otherDir, version+"_first.sql"), nil, 0o644))
		}

		db := dbmate.New(nil)
		db.Log = &bytes.Buffer{}
		db.MigrationsDir = []string{dir, otherDir}

		err := db.NewMigration("second")
		require.ErrorIs(t, err, dbmate.ErrMigrationAlreadyExist)

		files, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Empty(t, files)
	})

	t.Run("other files and missing directories are ignored", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "migrations")
		otherDir := t.TempDir()
		for _, version := range usedVersions() {
			require.NoError(t, os.WriteFile(filepath.Join(otherDir, version+"_notes.txt"), nil, 0o644))
			require.NoError(t, os.Mkdir(filepath.Join(otherDir, version+"_old.sql"), 0o755))
		}
		require.NoError(t, os.WriteFile(filepath.Join(otherDir, "20151129054053_older.sql"), nil, 0o644))

		db := dbmate.New(nil)
		db.Log = &bytes.Buffer{}
		db.MigrationsDir = []string{dir, otherDir, filepath.Join(otherDir, "missing")}

		require.NoError(t, db.NewMigration("second"))

		files, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Len(t, files, 1)
		require.Regexp(t, `^\d{14}_second\.sql$`, files[0].Name())
	})
}

func TestFindMigrationsAbsolute(t *testing.T) {
	t.Run("relative path", func(t *testing.T) {
		db := newTestDB(t, sqliteTestURL(t))
		db.MigrationsDir = []string{"db/migrations"}

		migrations, err := db.FindMigrations()
		require.NoError(t, err)

		require.Equal(t, "db/migrations/20151129054053_test_migration.sql", migrations[0].FilePath)
	})

	t.Run("absolute path", func(t *testing.T) {
		dir := t.TempDir()
		require.True(t, filepath.IsAbs(dir))

		file, err := os.Create(filepath.Join(dir, "1234_example.sql"))
		require.NoError(t, err)
		defer file.Close()

		db := newTestDB(t, sqliteTestURL(t))
		db.MigrationsDir = []string{dir}
		require.Nil(t, db.FS)

		migrations, err := db.FindMigrations()
		require.NoError(t, err)
		require.Len(t, migrations, 1)
		require.Equal(t, dir+"/1234_example.sql", migrations[0].FilePath)
		require.True(t, filepath.IsAbs(migrations[0].FilePath))
		require.Nil(t, migrations[0].FS)
		require.Equal(t, "1234_example.sql", migrations[0].FileName)
		require.Equal(t, "1234", migrations[0].Version)
		require.False(t, migrations[0].Applied)
	})
}

func TestFindMigrationsFS(t *testing.T) {
	mapFS := fstest.MapFS{
		"db/migrations/20151129054053_test_migration.sql": {},
		"db/migrations/001_test_migration.sql": {
			Data: []byte(`-- migrate:up
create table users (id serial, name text);
-- migrate:down
drop table users;
`),
		},
		"db/migrations/002_test_migration.sql":                {},
		"db/migrations/003_not_sql.txt":                       {},
		"db/migrations/missing_version.sql":                   {},
		"db/not_migrations/20151129054053_test_migration.sql": {},
	}

	db := newTestDB(t, sqliteTestURL(t))
	db.FS = mapFS

	// drop and recreate database
	err := db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	actual, err := db.FindMigrations()
	require.NoError(t, err)

	// test migrations are correct and in order
	require.Equal(t, "001_test_migration.sql", actual[0].FileName)
	require.Equal(t, "db/migrations/001_test_migration.sql", actual[0].FilePath)
	require.Equal(t, "001", actual[0].Version)
	require.Equal(t, false, actual[0].Applied)

	require.Equal(t, "002_test_migration.sql", actual[1].FileName)
	require.Equal(t, "db/migrations/002_test_migration.sql", actual[1].FilePath)
	require.Equal(t, "002", actual[1].Version)
	require.Equal(t, false, actual[1].Applied)

	require.Equal(t, "20151129054053_test_migration.sql", actual[2].FileName)
	require.Equal(t, "db/migrations/20151129054053_test_migration.sql", actual[2].FilePath)
	require.Equal(t, "20151129054053", actual[2].Version)
	require.Equal(t, false, actual[2].Applied)

	// test parsing first migration
	parsedSections, err := actual[0].Parse()
	require.Nil(t, err)

	parsed := parsedSections[0]
	require.Equal(t, "-- migrate:up\ncreate table users (id serial, name text);\n", parsed.Up)
	require.True(t, parsed.UpOptions.Transaction())
	require.Equal(t, "-- migrate:down\ndrop table users;\n", parsed.Down)
	require.True(t, parsed.DownOptions.Transaction())
}

func TestFindMigrationsFSMultipleDirs(t *testing.T) {
	mapFS := fstest.MapFS{
		"db/migrations_a/001_test_migration_a.sql": {},
		"db/migrations_a/005_test_migration_a.sql": {},
		"db/migrations_b/003_test_migration_b.sql": {},
		"db/migrations_b/004_test_migration_b.sql": {},
		"db/migrations_c/002_test_migration_c.sql": {},
		"db/migrations_c/006_test_migration_c.sql": {},
	}

	db := newTestDB(t, sqliteTestURL(t))
	db.FS = mapFS
	db.MigrationsDir = []string{"./db/migrations_a", "./db/migrations_b", "./db/migrations_c"}

	// drop and recreate database
	err := db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	actual, err := db.FindMigrations()
	require.NoError(t, err)

	// test migrations are correct and in order
	require.Equal(t, "db/migrations_a/001_test_migration_a.sql", actual[0].FilePath)
	require.Equal(t, "db/migrations_c/002_test_migration_c.sql", actual[1].FilePath)
	require.Equal(t, "db/migrations_b/003_test_migration_b.sql", actual[2].FilePath)
	require.Equal(t, "db/migrations_b/004_test_migration_b.sql", actual[3].FilePath)
	require.Equal(t, "db/migrations_a/005_test_migration_a.sql", actual[4].FilePath)
	require.Equal(t, "db/migrations_c/006_test_migration_c.sql", actual[5].FilePath)
}

func TestMigrateWithLock(t *testing.T) {
	db := newTestDB(t, postgresTestURL(t))
	db.UseMigrationLock = true
	drv, err := db.Driver()
	require.NoError(t, err)

	// drop and recreate database
	err = db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	// migrate
	err = db.Migrate()
	require.NoError(t, err)

	// verify results
	sqlDB, err := drv.Open()
	require.NoError(t, err)
	defer dbutil.MustClose(sqlDB)

	// check applied migrations
	appliedMigrations, err := drv.SelectMigrations(sqlDB, -1)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"20200227231541": true, "20151129054053": true}, appliedMigrations)

	// lock has been released: the server does so as the session ends, which can be
	// a moment after Migrate has closed its connection
	require.Eventually(t, func() bool {
		count := 0
		err := sqlDB.QueryRow("select count(*) from pg_locks where locktype = 'advisory' " +
			"and database = (select oid from pg_database where datname = current_database())").Scan(&count)
		return err == nil && count == 0
	}, 5*time.Second, 10*time.Millisecond)

	// another instance holding the lock makes migrate wait, then fail once the timeout elapses
	other, err := drv.Open()
	require.NoError(t, err)
	defer dbutil.MustClose(other)
	other.SetMaxOpenConns(1)
	_, err = other.Exec("select pg_advisory_lock(48372615)")
	require.NoError(t, err)

	db.MigrationLockTimeout = 200 * time.Millisecond
	err = db.Migrate()
	require.ErrorContains(t, err, "timed out after 200ms waiting for migration lock")

	// released: migrate succeeds with nothing pending
	_, err = other.Exec("select pg_advisory_unlock_all()")
	require.NoError(t, err)
	err = db.Migrate()
	require.NoError(t, err)
}

func TestMigrateWithLockUnsupported(t *testing.T) {
	db := newTestDB(t, sqliteTestURL(t))
	db.UseMigrationLock = true

	err := db.Migrate()
	require.ErrorIs(t, err, dbmate.ErrMigrationLockUnsupported)
}

func TestMigrateWithApplicationNameUnsupported(t *testing.T) {
	db := newTestDB(t, sqliteTestURL(t))
	db.MigrationApplicationName = true

	err := db.Migrate()
	require.ErrorIs(t, err, dbmate.ErrMigrationApplicationNameUnsupported)

	err = db.Rollback()
	require.ErrorIs(t, err, dbmate.ErrMigrationApplicationNameUnsupported)
}

func TestMigrateUnrestrictedOrder(t *testing.T) {
	emptyMigration := []byte("-- migrate:up\n-- migrate:down")

	// initialize database
	db := newTestDB(t, sqliteTestURL(t))

	err := db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	// test to apply new migrations on empty database
	db.FS = fstest.MapFS{
		"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
		"db/migrations/100_test_migration_b.sql": {Data: emptyMigration},
	}

	err = db.Migrate()
	require.NoError(t, err)

	// test to apply an out of order migration
	db.FS = fstest.MapFS{
		"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
		"db/migrations/100_test_migration_b.sql": {Data: emptyMigration},
		"db/migrations/010_test_migration_c.sql": {Data: emptyMigration},
	}

	err = db.Migrate()
	require.NoError(t, err)
}

func TestMigrateStrictOrder(t *testing.T) {
	emptyMigration := []byte("-- migrate:up\n-- migrate:down")

	// initialize database
	db := newTestDB(t, sqliteTestURL(t))
	db.Strict = true

	err := db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	// test to apply new migrations on empty database
	db.FS = fstest.MapFS{
		"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
		"db/migrations/010_test_migration_b.sql": {Data: emptyMigration},
	}

	err = db.Migrate()
	require.NoError(t, err)

	// test to apply an in order migration
	db.FS = fstest.MapFS{
		"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
		"db/migrations/010_test_migration_b.sql": {Data: emptyMigration},
		"db/migrations/100_test_migration_c.sql": {Data: emptyMigration},
	}

	err = db.Migrate()
	require.NoError(t, err)

	// test to apply an out of order migration
	db.FS = fstest.MapFS{
		"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
		"db/migrations/010_test_migration_b.sql": {Data: emptyMigration},
		"db/migrations/100_test_migration_c.sql": {Data: emptyMigration},
		"db/migrations/050_test_migration_d.sql": {Data: emptyMigration},
	}

	err = db.Migrate()
	require.ErrorContains(t, err, "applied migration `100` in --strict mode")
}

func appliedVersions(t *testing.T, db *dbmate.DB) map[string]bool {
	t.Helper()
	drv, err := db.Driver()
	require.NoError(t, err)
	sqlDB, err := drv.Open()
	require.NoError(t, err)
	defer dbutil.MustClose(sqlDB)
	applied, err := drv.SelectMigrations(sqlDB, -1)
	require.NoError(t, err)
	return applied
}

func TestMigrateStrictOrderMissingAppliedFile(t *testing.T) {
	emptyMigration := []byte("-- migrate:up\n-- migrate:down")

	// 010 is applied, then its file disappears (e.g. it came from another branch)
	setup := func(t *testing.T, pending string) *dbmate.DB {
		t.Helper()
		db := newTestDB(t, sqliteTestURL(t))
		require.NoError(t, db.Drop())
		require.NoError(t, db.Create())
		db.FS = fstest.MapFS{
			"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
			"db/migrations/010_test_migration_b.sql": {Data: emptyMigration},
		}
		require.NoError(t, db.Migrate())
		db.FS = fstest.MapFS{
			"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
			"db/migrations/" + pending:               {Data: emptyMigration},
		}
		return db
	}

	t.Run("strict rejects a migration older than the missing one", func(t *testing.T) {
		db := setup(t, "005_test_migration_c.sql")
		db.Strict = true

		err := db.Migrate()
		require.ErrorContains(t, err, "migration `005` is out of order")
		require.ErrorContains(t, err, "applied migration `010` (file not found) in --strict mode")
		require.Equal(t, map[string]bool{"001": true, "010": true}, appliedVersions(t, db))
	})

	t.Run("strict applies a migration newer than the missing one", func(t *testing.T) {
		db := setup(t, "020_test_migration_c.sql")
		db.Strict = true

		require.NoError(t, db.Migrate())
		require.Equal(t, map[string]bool{"001": true, "010": true, "020": true}, appliedVersions(t, db))
	})

	t.Run("without strict keeps the current behavior", func(t *testing.T) {
		db := setup(t, "005_test_migration_c.sql")

		require.NoError(t, db.Migrate())
		require.Equal(t, map[string]bool{"001": true, "005": true, "010": true}, appliedVersions(t, db))
	})
}

func TestRollbackMissingLatestMigrationFile(t *testing.T) {
	emptyMigration := []byte("-- migrate:up\n-- migrate:down")
	bothFiles := fstest.MapFS{
		"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
		"db/migrations/010_test_migration_b.sql": {Data: emptyMigration},
	}
	onlyFirstFile := fstest.MapFS{
		"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
	}

	setup := func(t *testing.T) *dbmate.DB {
		t.Helper()
		db := newTestDB(t, sqliteTestURL(t))
		require.NoError(t, db.Drop())
		require.NoError(t, db.Create())
		db.FS = bothFiles
		require.NoError(t, db.Migrate())
		db.FS = onlyFirstFile
		return db
	}

	t.Run("strict", func(t *testing.T) {
		db := setup(t)
		db.Strict = true

		err := db.Rollback()
		require.ErrorIs(t, err, dbmate.ErrMigrationNotFound)
		require.ErrorContains(t, err, "010")
		require.Equal(t, map[string]bool{"001": true, "010": true}, appliedVersions(t, db))
	})

	t.Run("without strict keeps the current behavior", func(t *testing.T) {
		db := setup(t)

		err := db.Rollback()
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"010": true}, appliedVersions(t, db))
	})
}

func TestStatusMissingMigrationFile(t *testing.T) {
	emptyMigration := []byte("-- migrate:up\n-- migrate:down")

	setup := func(t *testing.T) (*dbmate.DB, *bytes.Buffer) {
		t.Helper()
		db := newTestDB(t, sqliteTestURL(t))
		require.NoError(t, db.Drop())
		require.NoError(t, db.Create())
		db.FS = fstest.MapFS{
			"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
			"db/migrations/010_test_migration_b.sql": {Data: emptyMigration},
			"db/migrations/020_test_migration_c.sql": {Data: emptyMigration},
		}
		require.NoError(t, db.Migrate())
		db.FS = fstest.MapFS{
			"db/migrations/001_test_migration_a.sql": {Data: emptyMigration},
			"db/migrations/020_test_migration_c.sql": {Data: emptyMigration},
			"db/migrations/030_test_migration_d.sql": {Data: emptyMigration},
		}
		var logBuf bytes.Buffer
		db.Log = &logBuf
		return db, &logBuf
	}

	expected := "[X] 001_test_migration_a.sql\n" +
		"[?] 010 (file not found)\n" +
		"[X] 020_test_migration_c.sql\n" +
		"[ ] 030_test_migration_d.sql\n" +
		"\n" +
		"Applied: 3\n" +
		"Pending: 1\n"

	t.Run("default", func(t *testing.T) {
		db, logBuf := setup(t)

		pending, err := db.Status(false)
		require.NoError(t, err)
		require.Equal(t, 1, pending)
		require.Equal(t, expected, logBuf.String())
	})

	t.Run("strict", func(t *testing.T) {
		db, logBuf := setup(t)
		db.Strict = true

		pending, err := db.Status(false)
		require.ErrorIs(t, err, dbmate.ErrMigrationNotFound)
		require.ErrorContains(t, err, "010")
		require.Equal(t, 1, pending)
		require.Equal(t, expected, logBuf.String())
	})
}

func TestStatusStrictWithoutMissingFiles(t *testing.T) {
	db := newTestDB(t, sqliteTestURL(t))
	require.NoError(t, db.Drop())
	require.NoError(t, db.Create())
	db.FS = fstest.MapFS{
		"db/migrations/001_test_migration_a.sql": {Data: []byte("-- migrate:up\n-- migrate:down")},
	}
	db.Strict = true

	pending, err := db.Status(true)
	require.NoError(t, err)
	require.Equal(t, 1, pending)

	require.NoError(t, db.Migrate())
	pending, err = db.Status(true)
	require.NoError(t, err)
	require.Equal(t, 0, pending)
}

func TestMigrateQueryErrorMessage(t *testing.T) {
	db := newTestDB(t, sqliteTestURL(t))

	err := db.Drop()
	require.NoError(t, err)
	err = db.Create()
	require.NoError(t, err)

	t.Run("ASCII SQL, error in migrate up", func(t *testing.T) {
		db.FS = fstest.MapFS{
			"db/migrations/001_ascii_error_up.sql": {
				Data: []byte("-- migrate:up\n-- line 2\nnot_valid_sql_ascii_up;\n-- migrate:down"),
			},
		}

		err = db.Migrate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "near \"not_valid_sql_ascii_up\": syntax error")
	})

	t.Run("ASCII SQL, error in migrate down", func(t *testing.T) {
		db.FS = fstest.MapFS{
			"db/migrations/002_ascii_error_down.sql": {
				Data: []byte("-- migrate:up\n--migrate:down\n  not_valid_sql_ascii_down; -- indented"),
			},
		}

		err = db.Migrate()
		require.NoError(t, err)

		err = db.Rollback()
		require.Error(t, err)
		require.Contains(t, err.Error(), "near \"not_valid_sql_ascii_down\": syntax error")
	})

	t.Run("UTF-8 SQL, error in migrate up", func(t *testing.T) {
		db.FS = fstest.MapFS{
			"db/migrations/003_utf8_error_up.sql": {
				Data: []byte("-- migrate:up\n-- line 2\n/* สวัสดี hello */ not_valid_sql_utf8_up;\n--migrate:down"),
			},
		}

		err = db.Migrate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "near \"not_valid_sql_utf8_up\": syntax error")
	})

	t.Run("UTF-8 SQL, error in migrate down", func(t *testing.T) {
		db.FS = fstest.MapFS{
			"db/migrations/004_utf8_error_up.sql": {
				Data: []byte("-- migrate:up\n-- migrate:down\n/* สวัสดี hello */ not_valid_sql_utf8_down;"),
			},
		}

		err = db.Migrate()
		require.NoError(t, err)

		err = db.Rollback()
		require.Error(t, err)
		require.Contains(t, err.Error(), "near \"not_valid_sql_utf8_down\": syntax error")
	})

	t.Run("correctly count with CR-LF line endings present", func(t *testing.T) {
		db.FS = fstest.MapFS{
			"db/migrations/005_cr_lf_line_endings.sql": {
				Data: []byte("-- migrate:up\r\n-- line 2\r\n  not_valid_sql_crlf_up; -- indented\r\n-- migrate:down"),
			},
		}

		err = db.Migrate()
		require.Error(t, err)
		require.Contains(t, err.Error(), "near \"not_valid_sql_crlf_up\": syntax error")
	})
}

func TestMigrationContents(t *testing.T) {
	// ensure Windows CR/LF line endings in migration files work
	testEachURL(t, func(t *testing.T, u *url.URL) {
		db := newTestDB(t, u)
		drv, err := db.Driver()
		require.NoError(t, err)

		err = db.Drop()
		require.NoError(t, err)
		err = db.Create()
		require.NoError(t, err)

		sqlDB, err := drv.Open()
		require.NoError(t, err)
		defer dbutil.MustClose(sqlDB)

		db.FS = fstest.MapFS{
			"db/migrations/001_win_crlf_migration_empty.sql": {
				Data: []byte("-- migrate:up\r\n-- migrate:down\r\n"),
			},
			"db/migrations/002_win_crlf_migration_basic.sql": {
				Data: []byte("-- migrate:up\r\ncreate table test_win_crlf_basic (\r\n  id integer,\r\n  name varchar(255)\r\n);\r\n-- migrate:down\r\ndrop table test_win_crlf_basic;\r\n"),
			},
			"db/migrations/003_win_crlf_migration_options.sql": {
				Data: []byte("-- migrate:up transaction:true\r\ncreate table test_win_crlf_options (\r\n  id integer,\r\n  name varchar(255)\r\n);\r\n-- migrate:down transaction:true\r\ndrop table test_win_crlf_options;\r\n"),
			},
		}

		// run migrations
		err = db.Migrate()
		require.NoError(t, err)

		// rollback last migration
		err = db.Rollback()
		require.NoError(t, err)
	})
}

func TestMultipleMigrationSections(t *testing.T) {
	testEachURL(t, func(t *testing.T, u *url.URL) {
		db := newTestDB(t, u)
		drv, err := db.Driver()
		require.NoError(t, err)

		err = db.Drop()
		require.NoError(t, err)
		err = db.Create()
		require.NoError(t, err)

		sqlDB, err := drv.Open()
		require.NoError(t, err)
		defer dbutil.MustClose(sqlDB)

		var logBuf bytes.Buffer
		db.Log = &logBuf

		db.FS = fstest.MapFS{
			"db/migrations/20261014120000_multi_section.sql": {
				Data: []byte(`-- migrate:up
create table t1 (
  id integer primary key,
  col_a text
);

-- migrate:down
drop table t1;

-- migrate:up
create table t2 (
  id integer primary key,
  t1_id integer references t1(id),
  col_b text
);

-- migrate:down
drop table t2;
`),
			},
		}

		// 1. Run migration
		err = db.Migrate()
		require.NoError(t, err)

		// Verify both tables were created
		_, err = sqlDB.Exec("insert into t1 (id, col_a) values (1, 'hello')")
		require.NoError(t, err)
		_, err = sqlDB.Exec("insert into t2 (id, t1_id, col_b) values (10, 1, 'world')")
		require.NoError(t, err)

		// Verify schema_migrations has exactly one record
		migrations, err := drv.SelectMigrations(sqlDB, -1)
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"20261014120000": true}, migrations)

		// Verify status
		pending, err := db.Status(true)
		require.NoError(t, err)
		require.Equal(t, 0, pending)

		// Verify log output only prints "Applied:" once
		appliedCount := strings.Count(logBuf.String(), "Applied: 20261014120000_multi_section.sql")
		require.Equal(t, 1, appliedCount)

		// 2. Rollback migration
		logBuf.Reset()
		err = db.Rollback()
		require.NoError(t, err)

		// Verify reverse rollback succeeded (t2 dropped before t1)
		_, err = sqlDB.Exec("select * from t2")
		require.Error(t, err)
		_, err = sqlDB.Exec("select * from t1")
		require.Error(t, err)

		// Verify schema_migrations has 0 records
		migrations, err = drv.SelectMigrations(sqlDB, -1)
		require.NoError(t, err)
		require.Empty(t, migrations)

		// Verify status
		pending, err = db.Status(true)
		require.NoError(t, err)
		require.Equal(t, 1, pending)

		// Verify log output only prints "Rolled back:" once
		rolledBackCount := strings.Count(logBuf.String(), "Rolled back: 20261014120000_multi_section.sql")
		require.Equal(t, 1, rolledBackCount)
	})
}

func TestMultipleMigrationSectionsFailure(t *testing.T) {
	testEachURL(t, func(t *testing.T, u *url.URL) {
		db := newTestDB(t, u)
		drv, err := db.Driver()
		require.NoError(t, err)

		err = db.Drop()
		require.NoError(t, err)
		err = db.Create()
		require.NoError(t, err)

		sqlDB, err := drv.Open()
		require.NoError(t, err)
		defer dbutil.MustClose(sqlDB)

		db.FS = fstest.MapFS{
			"db/migrations/20261014120001_fail_section.sql": {
				Data: []byte(`-- migrate:up
create table t_ok (
  id integer
);

-- migrate:down
drop table t_ok;

-- migrate:up
this is invalid sql that will cause a syntax error;

-- migrate:down
drop table t_never_created;
`),
			},
		}

		// Migration should fail on second section
		err = db.Migrate()
		require.Error(t, err)

		// schema_migrations should NOT record the migration as applied
		migrations, err := drv.SelectMigrations(sqlDB, -1)
		require.NoError(t, err)
		require.False(t, migrations["20261014120001"])

		pending, err := db.Status(true)
		require.NoError(t, err)
		require.Equal(t, 1, pending)
	})
}

func TestMultipleMigrationSectionsOptions(t *testing.T) {
	testEachURL(t, func(t *testing.T, u *url.URL) {
		db := newTestDB(t, u)
		drv, err := db.Driver()
		require.NoError(t, err)

		err = db.Drop()
		require.NoError(t, err)
		err = db.Create()
		require.NoError(t, err)

		sqlDB, err := drv.Open()
		require.NoError(t, err)
		defer dbutil.MustClose(sqlDB)

		db.FS = fstest.MapFS{
			"db/migrations/20261014120002_options.sql": {
				Data: []byte(`-- migrate:up transaction:false
create table t_opts1 (
  id integer
);

-- migrate:down transaction:false
drop table t_opts1;

-- migrate:up transaction:true
create table t_opts2 (
  id integer
);

-- migrate:down transaction:true
drop table t_opts2;
`),
			},
		}

		err = db.Migrate()
		require.NoError(t, err)

		migrations, err := drv.SelectMigrations(sqlDB, -1)
		require.NoError(t, err)
		require.True(t, migrations["20261014120002"])

		err = db.Rollback()
		require.NoError(t, err)

		migrations, err = drv.SelectMigrations(sqlDB, -1)
		require.NoError(t, err)
		require.False(t, migrations["20261014120002"])
	})
}

type contextTrackingDriver struct {
	dbmate.Driver
	migrationContexts []string
	contextErr        error
}

func (d *contextTrackingDriver) SetMigrationContext(_ dbutil.Transaction, version string) error {
	if d.contextErr != nil {
		return d.contextErr
	}
	d.migrationContexts = append(d.migrationContexts, version)
	return nil
}

func TestDriverMigrationContextLifecycle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test_context.sqlite3")
	testURL := dbtest.MustParseURL(t, "sqlite:"+dbPath)
	db := newTestDB(t, testURL)

	baseDrv, err := db.Driver()
	require.NoError(t, err)

	trackingDrv := &contextTrackingDriver{Driver: baseDrv}

	customScheme := "test-context-driver"
	dbmate.RegisterDriver(func(_ dbmate.DriverConfig) dbmate.Driver {
		return trackingDrv
	}, customScheme)

	db.DatabaseURL = dbtest.MustParseURL(t, customScheme+"://test")
	db.DriverName = customScheme

	sqlDB, err := baseDrv.Open()
	require.NoError(t, err)
	defer dbutil.MustClose(sqlDB)

	err = baseDrv.CreateMigrationsTable(sqlDB)
	require.NoError(t, err)

	db.FS = fstest.MapFS{
		"db/migrations/20251111103123_first.sql": {
			Data: []byte("-- migrate:up\ncreate table t1 (id int);\n-- migrate:down\ndrop table t1;\n"),
		},
		"db/migrations/20251111103124_notx.sql": {
			Data: []byte("-- migrate:up transaction:false\ncreate table t2 (id int);\n-- migrate:down transaction:false\ndrop table t2;\n"),
		},
		"db/migrations/20251111103125_second.sql": {
			Data: []byte("-- migrate:up\ncreate table t3 (id int);\n-- migrate:down\ndrop table t3;\n"),
		},
	}

	// When opt-in flag is disabled (default), SetMigrationContext is not called
	err = db.Migrate()
	require.NoError(t, err)
	require.Empty(t, trackingDrv.migrationContexts)

	err = db.Rollback()
	require.NoError(t, err)
	require.Empty(t, trackingDrv.migrationContexts)

	// When opt-in flag is enabled, only transactional migrations receive migration context (notx is skipped)
	db.MigrationApplicationName = true
	err = db.Migrate()
	require.NoError(t, err)
	require.Equal(t, []string{"20251111103125"}, trackingDrv.migrationContexts)

	trackingDrv.migrationContexts = nil
	err = db.Rollback()
	require.NoError(t, err)
	require.Equal(t, []string{"20251111103125"}, trackingDrv.migrationContexts)

	// Rolling back the transaction:false migration does not invoke SetMigrationContext
	trackingDrv.migrationContexts = nil
	err = db.Rollback()
	require.NoError(t, err)
	require.Empty(t, trackingDrv.migrationContexts)

	// Errors returned from SetMigrationContext are propagated
	trackingDrv.contextErr = errors.New("simulated context failure")
	err = db.Migrate()
	require.EqualError(t, err, "simulated context failure")

	// Rollback also propagates error from SetMigrationContext
	trackingDrv.contextErr = nil
	err = db.Migrate()
	require.NoError(t, err)
	trackingDrv.contextErr = errors.New("simulated rollback context failure")
	err = db.Rollback()
	require.EqualError(t, err, "simulated rollback context failure")
}
