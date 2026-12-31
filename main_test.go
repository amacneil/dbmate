package main

import (
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
)

func TestGetDatabaseUrl(t *testing.T) {
	// set environment variables
	t.Setenv("DATABASE_URL", "foo://example.org/one")
	t.Setenv("CUSTOM_URL", "foo://example.org/two")

	app := NewApp()
	flagset := flag.NewFlagSet(app.Name, flag.ContinueOnError)
	for _, f := range app.Flags {
		require.NoError(t, f.Apply(flagset))
	}
	ctx := cli.NewContext(app, flagset, nil)

	// no flags defaults to DATABASE_URL
	u, err := getDatabaseURL(ctx)
	require.NoError(t, err)
	require.Equal(t, "foo://example.org/one", u.String())

	// --env overwrites DATABASE_URL
	require.NoError(t, ctx.Set("env", "CUSTOM_URL"))
	u, err = getDatabaseURL(ctx)
	require.NoError(t, err)
	require.Equal(t, "foo://example.org/two", u.String())

	// --url takes precedence over preceding two options
	require.NoError(t, ctx.Set("url", "foo://example.org/three"))
	u, err = getDatabaseURL(ctx)
	require.NoError(t, err)
	require.Equal(t, "foo://example.org/three", u.String())
}

func TestGetDatabaseUrlRedactsPassword(t *testing.T) {
	notEncoded := "unable to parse database url, special characters in the username, password or options must be URL encoded"

	examples := []struct {
		url      string
		expected string
	}{
		// special characters in the password
		{"postgres://user:abc?def@host:5432/db", notEncoded},
		{"postgres://user:abc#def@host:5432/db", notEncoded},
		{"postgres://user:abc/def@host:5432/db", notEncoded},
		{"postgres://user:abc def@host:5432/db", notEncoded},
		{"postgres://user:abc%xyz@host:5432/db?sslmode=disable", notEncoded},
		{"postgres://:abc^def@host:5432/db", notEncoded},
		{`postgres://user:oRAND44@W)£+$\$r{5F?#x:$A\y^9\;&pzIS1&b_k@1.1.1.1:5432/db`, notEncoded},
		// a problem elsewhere is still described
		{"postgres://user:abcdef@host:54x2/db",
			`parse "postgres://user:********@host:54x2/db": invalid port ":54x2" after host`},
		{"postgres://user:abc?def@host:54x2/db",
			`parse "postgres://user:********@host:54x2/db": invalid port ":54x2" after host`},
		{"postgres://us er:abcdef@host:5432/db",
			`parse "postgres://us er:********@host:5432/db": net/url: invalid userinfo`},
		{"postgres://user:abcdef@host:5432/db\n",
			`parse "postgres://user:********@host:5432/db\n": net/url: invalid control character in URL`},
		// no password
		{"postgres://host:54x2/db",
			`parse "postgres://host:54x2/db": invalid port ":54x2" after host`},
		{"postgres://us er@host:5432/db",
			`parse "postgres://us er@host:5432/db": net/url: invalid userinfo`},
		{"://host/db", `parse "://host/db": missing protocol scheme`},
	}

	app := NewApp()
	flagset := flag.NewFlagSet(app.Name, flag.ContinueOnError)
	for _, f := range app.Flags {
		require.NoError(t, f.Apply(flagset))
	}
	ctx := cli.NewContext(app, flagset, nil)

	for _, ex := range examples {
		t.Run(ex.url, func(t *testing.T) {
			require.NoError(t, ctx.Set("url", ex.url))
			_, err := getDatabaseURL(ctx)
			require.EqualError(t, err, ex.expected)
		})
	}
}

func TestConfigureDumpIncludePrivileges(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/example")
	t.Setenv("DBMATE_DUMP_INCLUDE_PRIVILEGES", "")

	app := NewApp()
	flagset := flag.NewFlagSet(app.Name, flag.ContinueOnError)
	for _, f := range app.Flags {
		require.NoError(t, f.Apply(flagset))
	}
	ctx := cli.NewContext(app, flagset, nil)

	db, err := configureDB(ctx)
	require.NoError(t, err)
	require.False(t, db.DumpIncludePrivileges)

	require.NoError(t, ctx.Set("dump-include-privileges", "true"))
	db, err = configureDB(ctx)
	require.NoError(t, err)
	require.True(t, db.DumpIncludePrivileges)
}

func TestRedactLogString(t *testing.T) {
	examples := []struct {
		in       string
		expected string
	}{
		{"normal string",
			"normal string"},
		// malformed URL example (note forward slash in password)
		{"parse \"mysql://username:otS33+tb/e4=@localhost:3306/database\": invalid",
			"parse \"mysql://username:********@localhost:3306/database\": invalid"},
		// invalid port, but probably not a password since there is no @
		{"parse \"mysql://localhost:abc/database\": invalid",
			"parse \"mysql://localhost:abc/database\": invalid"},
		// password containing @ sign - should redact entire password
		{"parse \"postgres://username:oRAND44@W)£+@1.1.1.1:5432/db_name\": invalid",
			"parse \"postgres://username:********@1.1.1.1:5432/db_name\": invalid"},
		// @ signs in query values are not part of the password
		{"parse \"postgresql://user:password@host:5432/mydb?foo=b@r\": invalid",
			"parse \"postgresql://user:********@host:5432/mydb?foo=b@r\": invalid"},
	}

	for _, ex := range examples {
		require.Equal(t, ex.expected, redactLogString(ex.in))
	}
}

func TestLoadEnvFiles(t *testing.T) {
	setup := func(t *testing.T) {
		env := os.Environ()

		// t.Chdir automatically restores the original directory when the test completes
		t.Chdir("fixtures/loadEnvFiles")

		// Clear environment after t.Chdir because t.Chdir sets PWD
		os.Clearenv()

		// Restore environment variables when test completes
		t.Cleanup(func() {
			os.Clearenv()

			for _, e := range env {
				pair := strings.SplitN(e, "=", 2)
				t.Setenv(pair[0], pair[1])
			}
		})
	}

	t.Run("default file is .env", func(t *testing.T) {
		setup(t)

		err := loadEnvFiles([]string{})
		require.NoError(t, err)

		require.Equal(t, 1, len(os.Environ()))
		require.Equal(t, "default", os.Getenv("TEST_DOTENV"))
	})

	for _, args := range [][]string{
		{"--env-file", "first.txt"},
		{"--env-file=first.txt"},
		{"-env-file", "first.txt"},
		{"-env-file=first.txt"},
	} {
		t.Run("valid file with "+strings.Join(args, " "), func(t *testing.T) {
			setup(t)

			err := loadEnvFiles(args)
			require.NoError(t, err)
			require.Equal(t, 1, len(os.Environ()))
			require.Equal(t, "one", os.Getenv("FIRST"))
		})
	}

	t.Run("two valid files", func(t *testing.T) {
		setup(t)

		err := loadEnvFiles([]string{"--env-file", "first.txt", "--env-file", "second.txt"})
		require.NoError(t, err)
		require.Equal(t, 2, len(os.Environ()))
		require.Equal(t, "one", os.Getenv("FIRST"))
		require.Equal(t, "two", os.Getenv("SECOND"))
	})

	t.Run("nonexistent file", func(t *testing.T) {
		setup(t)

		err := loadEnvFiles([]string{"--env-file", "nonexistent.txt"})
		require.NoError(t, err)
		require.Equal(t, 0, len(os.Environ()))
	})

	t.Run("no overload", func(t *testing.T) {
		setup(t)

		// we do not load values over existing values
		t.Setenv("FIRST", "not one")

		err := loadEnvFiles([]string{"--env-file", "first.txt"})
		require.NoError(t, err)
		require.Equal(t, 1, len(os.Environ()))
		require.Equal(t, "not one", os.Getenv("FIRST"))
	})

	t.Run("invalid file", func(t *testing.T) {
		setup(t)

		err := loadEnvFiles([]string{"--env-file", "invalid.txt"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "unexpected character \"\\n\" in variable name near \"INVALID ENV FILE\\n\"")
		require.Equal(t, 0, len(os.Environ()))
	})

	t.Run("invalid file followed by a valid file", func(t *testing.T) {
		setup(t)

		err := loadEnvFiles([]string{"--env-file", "invalid.txt", "--env-file", "first.txt"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "unexpected character \"\\n\" in variable name near \"INVALID ENV FILE\\n\"")
		require.Equal(t, 0, len(os.Environ()))
	})

	t.Run("valid file followed by an invalid file", func(t *testing.T) {
		setup(t)

		err := loadEnvFiles([]string{"--env-file", "first.txt", "--env-file", "invalid.txt"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "unexpected character \"\\n\" in variable name near \"INVALID ENV FILE\\n\"")
		require.Equal(t, 1, len(os.Environ()))
		require.Equal(t, "one", os.Getenv("FIRST"))
	})

	t.Run("valid file followed by an invalid file followed by a valid file", func(t *testing.T) {
		setup(t)

		err := loadEnvFiles([]string{"--env-file", "first.txt", "--env-file", "invalid.txt", "--env-file", "second.txt"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "unexpected character \"\\n\" in variable name near \"INVALID ENV FILE\\n\"")
		// files after an invalid file should not get loaded
		require.Equal(t, 1, len(os.Environ()))
		require.Equal(t, "one", os.Getenv("FIRST"))
	})
}

func TestConfigureDB_Driver(t *testing.T) {
	var configuredDB *dbmate.DB

	app := NewApp()
	app.Commands = []*cli.Command{
		{
			Name: "test-config",
			Action: func(c *cli.Context) error {
				var err error
				configuredDB, err = configureDB(c)
				return err
			},
		},
	}

	t.Run("default is empty", func(t *testing.T) {
		configuredDB = nil
		err := app.Run([]string{"dbmate", "test-config"})
		require.NoError(t, err)
		require.Empty(t, configuredDB.DriverName)
	})

	t.Run("from env variable", func(t *testing.T) {
		configuredDB = nil
		t.Setenv("DBMATE_DRIVER", "postgres")

		err := app.Run([]string{"dbmate", "test-config"})
		require.NoError(t, err)
		require.Equal(t, "postgres", configuredDB.DriverName)
	})

	t.Run("flag overrides env variable", func(t *testing.T) {
		configuredDB = nil
		t.Setenv("DBMATE_DRIVER", "postgres")

		err := app.Run([]string{"dbmate", "--driver", "clickhouse", "test-config"})
		require.NoError(t, err)
		require.Equal(t, "clickhouse", configuredDB.DriverName)
	})
}

func TestConfigureDB_WaitInterval(t *testing.T) {
	var configuredDB *dbmate.DB

	app := NewApp()
	app.Commands = []*cli.Command{
		{
			Name: "test-config",
			Action: func(c *cli.Context) error {
				var err error
				configuredDB, err = configureDB(c)
				return err
			},
		},
	}

	t.Run("default", func(t *testing.T) {
		configuredDB = nil
		err := app.Run([]string{"dbmate", "test-config"})
		require.NoError(t, err)
		require.Equal(t, time.Second, configuredDB.WaitInterval)
	})

	t.Run("from env variable", func(t *testing.T) {
		configuredDB = nil
		t.Setenv("DBMATE_WAIT_INTERVAL", "2s")

		err := app.Run([]string{"dbmate", "test-config"})
		require.NoError(t, err)
		require.Equal(t, 2*time.Second, configuredDB.WaitInterval)
	})

	t.Run("flag overrides env variable", func(t *testing.T) {
		configuredDB = nil
		t.Setenv("DBMATE_WAIT_INTERVAL", "2s")

		err := app.Run([]string{"dbmate", "--wait-interval", "3s", "test-config"})
		require.NoError(t, err)
		require.Equal(t, 3*time.Second, configuredDB.WaitInterval)
	})
}

func TestConfigureDB_MigrationApplicationName(t *testing.T) {
	var configuredDB *dbmate.DB

	app := NewApp()
	app.Commands = []*cli.Command{
		{
			Name: "test-config",
			Action: func(c *cli.Context) error {
				var err error
				configuredDB, err = configureDB(c)
				return err
			},
		},
	}

	t.Run("default", func(t *testing.T) {
		configuredDB = nil
		err := app.Run([]string{"dbmate", "test-config"})
		require.NoError(t, err)
		require.False(t, configuredDB.MigrationApplicationName)
	})

	t.Run("from env variable", func(t *testing.T) {
		configuredDB = nil
		t.Setenv("DBMATE_MIGRATION_APPLICATION_NAME", "true")

		err := app.Run([]string{"dbmate", "test-config"})
		require.NoError(t, err)
		require.True(t, configuredDB.MigrationApplicationName)
	})

	t.Run("flag overrides env variable", func(t *testing.T) {
		configuredDB = nil
		t.Setenv("DBMATE_MIGRATION_APPLICATION_NAME", "false")

		err := app.Run([]string{"dbmate", "--migration-application-name", "test-config"})
		require.NoError(t, err)
		require.True(t, configuredDB.MigrationApplicationName)
	})
}
