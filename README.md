# Dbmate

[![Release](https://img.shields.io/github/release/amacneil/dbmate.svg)](https://github.com/amacneil/dbmate/releases)
[![Go Report](https://goreportcard.com/badge/github.com/amacneil/dbmate)](https://goreportcard.com/report/github.com/amacneil/dbmate)
[![Reference](https://img.shields.io/badge/go.dev-reference-blue?logo=go&logoColor=white)](https://pkg.go.dev/github.com/amacneil/dbmate/v2/pkg/dbmate)

Dbmate is a database migration tool that will keep your database schema in sync across multiple developers and your production servers.

It is a standalone command line tool that can be used with Go, Node.js, Python, Ruby, PHP, Rust, C++, or any other language or framework you are using to write database-backed applications. This is especially helpful if you are writing multiple services in different languages, and want to maintain some sanity with consistent development tools.

For a comparison between dbmate and other popular database schema migration tools, please see [Alternatives](#alternatives).

## Table of Contents

- [Features](#features)
- [Installation](#installation)
- [Commands](#commands)
  - [Command Line Options](#command-line-options)
- [Usage](#usage)
  - [Environment Variables](#environment-variables)
  - [Connecting to the Database](#connecting-to-the-database)
    - [PostgreSQL](#postgresql)
    - [MySQL](#mysql)
    - [MariaDB](#mariadb)
    - [SQLite](#sqlite)
    - [ClickHouse](#clickhouse)
    - [BigQuery](#bigquery)
    - [Spanner](#spanner)
  - [Creating Migrations](#creating-migrations)
    - [Multiple Migrations in a Single File (Not Recommended)](#multiple-migrations-in-a-single-file-not-recommended)
  - [Running Migrations](#running-migrations)
  - [Rolling Back Migrations](#rolling-back-migrations)
  - [Checking Migration Status](#checking-migration-status)
  - [Migration Options](#migration-options)
  - [Waiting For The Database](#waiting-for-the-database)
  - [Exporting Schema File](#exporting-schema-file)
- [Library](#library)
  - [Use dbmate as a library](#use-dbmate-as-a-library)
  - [Embedding migrations](#embedding-migrations)
- [Concepts](#concepts)
  - [Migration files](#migration-files)
  - [Schema file](#schema-file)
  - [Schema migrations table](#schema-migrations-table)
- [Alternatives](#alternatives)
- [Contributing](#contributing)

## Features

- Supports MySQL, MariaDB, PostgreSQL, SQLite, and ClickHouse
- Uses plain SQL for writing schema migrations
- Migrations are timestamp-versioned, to avoid version number conflicts with multiple developers
- Migrations are run atomically inside a transaction, except for migrations with `transaction:false`, databases without transactions (such as ClickHouse), statements the database commits implicitly (such as DDL on MySQL), and files with [multiple migrations](#multiple-migrations-in-a-single-file-not-recommended)
- Supports creating and dropping databases (handy in development/test)
- Supports saving a `schema.sql` file to easily diff schema changes in git
- Database connection URL is defined using an environment variable (`DATABASE_URL` by default), or specified on the command line
- Built-in support for reading environment variables from your `.env` file
- Easy to distribute, single self-contained binary
- Doesn't try to upsell you on a SaaS service

## Installation

**NPM**

Install using [NPM](https://www.npmjs.com/):

```sh
npm install --save-dev dbmate
npx dbmate --help
```

**macOS**

Install using [Homebrew](https://brew.sh/):

```sh
brew install dbmate
dbmate --help
```

**Linux**

Install the binary directly:

```sh
sudo curl -fsSL -o /usr/local/bin/dbmate https://github.com/amacneil/dbmate/releases/latest/download/dbmate-linux-amd64
sudo chmod +x /usr/local/bin/dbmate
/usr/local/bin/dbmate --help
```

**Windows**

Install using [Scoop](https://scoop.sh)

```pwsh
scoop install dbmate
dbmate --help
```

**Docker**

Docker images are published to GitHub Container Registry ([`ghcr.io/amacneil/dbmate`](https://ghcr.io/amacneil/dbmate)).

Remember to set `--network=host` or see [this comment](https://github.com/amacneil/dbmate/issues/128#issuecomment-615924611) for more tips on using dbmate with docker networking:

```sh
docker run --rm -it --network=host ghcr.io/amacneil/dbmate --help
```

If you wish to create or apply migrations, you will need to use Docker's [bind mount](https://docs.docker.com/storage/bind-mounts/) feature to make your local working directory (`pwd`) available inside the dbmate container:

```sh
docker run --rm -it --network=host -v "$(pwd)/db:/db" ghcr.io/amacneil/dbmate new create_users_table
```

## Commands

```sh
dbmate --help         # print usage help
dbmate new            # generate a new migration file
dbmate up             # create the database (if it does not already exist) and run any pending migrations
dbmate create         # create the database
dbmate drop           # drop the database
dbmate migrate        # run any pending migrations
dbmate rollback       # roll back the most recent migration
dbmate down           # alias for rollback
dbmate status         # show the status of all migrations (supports --exit-code, --quiet and --strict)
dbmate dump           # write the database schema.sql file
dbmate dump -- [...]  # optionally pass additional arguments directly to mysqldump or pg_dump
dbmate load           # load schema.sql file to the database
dbmate wait           # wait for the database server to become available
```

### Command Line Options

The following options are available with all commands. You must use command line arguments in the order `dbmate [global options] command [command options]`. Most options can also be configured via environment variables (and loaded from your `.env` file, which is helpful to share configuration between team members).

- `--url, -u "protocol://host:port/dbname"` - specify the database url directly. _(env: `DATABASE_URL`)_
- `--driver "driver_name"` - specify the driver to use (if empty, the driver is derived from database URL scheme). _(env: `DBMATE_DRIVER`)_
- `--env, -e "DATABASE_URL"` - specify an environment variable to read the database connection URL from.
- `--env-file ".env"` - specify an alternate environment variables file(s) to load.
- `--migrations-dir, -d "./db/migrations"` - where to keep the migration files. _(env: `DBMATE_MIGRATIONS_DIR`)_
  Migration version prefixes must be unique across all specified directories.
- `--migrations-table "schema_migrations"` - database table to record migrations in. _(env: `DBMATE_MIGRATIONS_TABLE`)_
- `--schema-file, -s "./db/schema.sql"` - a path to keep the schema.sql file. _(env: `DBMATE_SCHEMA_FILE`)_
- `--no-dump-schema` - don't auto-update the schema.sql file on migrate/rollback _(env: `DBMATE_NO_DUMP_SCHEMA`)_
- `--dump-include-privileges` - include PostgreSQL privileges in manual and automatic schema dumps _(env: `DBMATE_DUMP_INCLUDE_PRIVILEGES`)_
- `--wait` - wait for the db to become available before executing the subsequent command _(env: `DBMATE_WAIT`)_
- `--wait-timeout 60s` - timeout for --wait flag _(env: `DBMATE_WAIT_TIMEOUT`)_
- `--wait-interval 1s` - time to wait between connection attempts for --wait flag _(env: `DBMATE_WAIT_INTERVAL`)_
- `--migration-lock` - hold a database lock while migrating so that concurrent dbmate instances wait for each other (PostgreSQL only) _(env: `DBMATE_MIGRATION_LOCK`)_
- `--migration-lock-timeout 5m` - maximum time to wait for the migration lock, 0 to wait indefinitely _(env: `DBMATE_MIGRATION_LOCK_TIMEOUT`)_
- `--migration-application-name` - record the migration version in application_name during execution (PostgreSQL only) _(env: `DBMATE_MIGRATION_APPLICATION_NAME`)_

The following options belong to individual commands and go after the command name, for example `dbmate up --strict`:

- `--strict` - fail if migrations would be applied out of order (on `up` and `migrate`), or (on `rollback`) if the most recently applied migration file is missing, or (on `status`) if any applied migration file is missing _(env: `DBMATE_STRICT`)_
- `--verbose, -v` - print the result of each statement execution (on `up`, `migrate` and `rollback`) _(env: `DBMATE_VERBOSE`)_

## Usage

### Environment Variables

Most dbmate settings can be configured with environment variables in addition to command line flags. This is useful for twelve-factor style deployments and for sharing local configuration via a `.env` file.

#### Which settings use which environment variables

| Setting | Environment variable | Notes |
| --- | --- | --- |
| Database URL | `DATABASE_URL` (default) | Overridden by `--url` / `-u`. Use `--env` / `-e` to read the URL from a different variable (for example `TEST_DATABASE_URL`). |
| Driver | `DBMATE_DRIVER` | Used when `--driver` is not set. |
| Migrations directory | `DBMATE_MIGRATIONS_DIR` | Corresponds to `--migrations-dir` / `-d`. |
| Migrations table | `DBMATE_MIGRATIONS_TABLE` | Corresponds to `--migrations-table`. |
| Schema file | `DBMATE_SCHEMA_FILE` | Corresponds to `--schema-file` / `-s`. |
| Disable schema dump | `DBMATE_NO_DUMP_SCHEMA` | Corresponds to `--no-dump-schema`. |
| Include PostgreSQL privileges in schema dumps | `DBMATE_DUMP_INCLUDE_PRIVILEGES` | Corresponds to `--dump-include-privileges`. |
| Wait for database | `DBMATE_WAIT` | Corresponds to `--wait`. |
| Wait timeout | `DBMATE_WAIT_TIMEOUT` | Corresponds to `--wait-timeout`. |
| Wait interval | `DBMATE_WAIT_INTERVAL` | Corresponds to `--wait-interval`. |
| Migration lock | `DBMATE_MIGRATION_LOCK` | Corresponds to `--migration-lock`. |
| Migration lock timeout | `DBMATE_MIGRATION_LOCK_TIMEOUT` | Corresponds to `--migration-lock-timeout`. |
| Migration application name | `DBMATE_MIGRATION_APPLICATION_NAME` | Corresponds to `--migration-application-name`. |
| Strict migrations | `DBMATE_STRICT` | Corresponds to `--strict` on `up` / `migrate` / `rollback` / `status`. |
| Verbose SQL output | `DBMATE_VERBOSE` | Corresponds to `--verbose` / `-v` on `up` / `migrate` / `rollback`. |

`--env` and `--env-file` are CLI-only options (they are not themselves read from environment variables).

#### Loading `.env` files

By default, dbmate loads environment variables from a `.env` file in the current working directory (if present). Missing files are ignored; an invalid dotenv file causes dbmate to exit with an error.

To load one or more alternate dotenv files, pass `--env-file` (repeatable). When any `--env-file` is given, only the listed files are loaded - the default `.env` is not included unless you specify it:

```sh
dbmate --env-file .env.development up
dbmate --env-file .env --env-file .env.local up
```

Files are loaded in the order given.

#### Variable precedence

From highest to lowest priority:

1. **Command line flags** (for example `--url`, `--driver`, `--migrations-dir`)
2. **Environment variables already set in the calling process**
3. **Values from dotenv files** (`.env` or files passed with `--env-file`)
4. **Built-in defaults**

Dotenv files never overwrite variables that are already set in the process environment. For the database URL specifically, `--url` / `-u` takes precedence over the environment variable named by `--env` / `-e` (default `DATABASE_URL`).

### Connecting to the Database

Dbmate locates your database using the `DATABASE_URL` environment variable by default. If you are writing a [twelve-factor app](http://12factor.net/), you should be storing all connection strings in environment variables.

To make this easy in development, dbmate looks for a `.env` file in the current directory, and treats any variables listed there as if they were specified in the current environment (existing environment variables take preference, however). See [Environment Variables](#environment-variables) for details on `--env-file` and precedence.

If you do not already have a `.env` file, create one and add your database connection URL:

```sh
$ cat .env
DATABASE_URL="postgres://postgres@127.0.0.1:5432/myapp_development?sslmode=disable"
```

`DATABASE_URL` should be specified in the following format:

```
protocol://username:password@host:port/database_name?options
```

- `protocol` must be one of `mysql`, `postgres`, `postgresql`, `sqlite`, `sqlite3`, `clickhouse`
- `username` and `password` must be URL encoded (you will get an error if you use special characters)
- `host` can be either a hostname or IP address
- `options` are driver-specific (refer to the underlying Go SQL drivers if you wish to use these)

Dbmate can also load the connection URL from a different environment variable. For example, before running your test suite, you may wish to drop and recreate the test database. One easy way to do this is to store your test database connection URL in the `TEST_DATABASE_URL` environment variable:

```sh
$ cat .env
DATABASE_URL="postgres://postgres@127.0.0.1:5432/myapp_dev?sslmode=disable"
TEST_DATABASE_URL="postgres://postgres@127.0.0.1:5432/myapp_test?sslmode=disable"
```

You can then specify this environment variable in your test script (Makefile or similar):

```sh
$ dbmate -e TEST_DATABASE_URL drop
Dropping: myapp_test
$ dbmate -e TEST_DATABASE_URL --no-dump-schema up
Creating: myapp_test
Applying: 20151127184807_create_users_table.sql
Applied: 20151127184807_create_users_table.sql in 123µs
```

Alternatively, you can specify the url directly on the command line:

```sh
$ dbmate -u "postgres://postgres@127.0.0.1:5432/myapp_test?sslmode=disable" up
```

The only advantage of using `dbmate -e TEST_DATABASE_URL` over `dbmate -u $TEST_DATABASE_URL` is that the former takes advantage of dbmate's automatic `.env` file loading.

#### PostgreSQL

When connecting to Postgres, you may need to add the `sslmode=disable` option to your connection string, as dbmate by default requires a TLS connection (some other frameworks/languages allow unencrypted connections by default).

```sh
DATABASE_URL="postgres://username:password@127.0.0.1:5432/database_name?sslmode=disable"
```

A `socket` or `host` parameter can be specified to connect through a unix socket (note: specify the directory only):

```sh
DATABASE_URL="postgres://username:password@/database_name?socket=/var/run/postgresql"
```

For passwordless authentication such as PostgreSQL [peer auth](https://www.postgresql.org/docs/current/auth-pg-hba-conf.html), the password can be omitted (note the `@` is still required):

```sh
DATABASE_URL="postgres://username@/database_name?socket=/var/run/postgresql"
```

If the username is also omitted, it defaults to the `PGUSER` environment variable if set, otherwise the OS username (via `lib/pq`, matching `libpq` behavior):

```sh
DATABASE_URL="postgres:///database_name?socket=/var/run/postgresql"
```

A `search_path` parameter can be used to specify the [current schema](https://www.postgresql.org/docs/13/ddl-schemas.html#DDL-SCHEMAS-PATH) while applying migrations, as well as for dbmate's `schema_migrations` table.
If the schema does not exist, it will be created automatically. If multiple comma-separated schemas are passed, the first will be used for the `schema_migrations` table.

```sh
DATABASE_URL="postgres://username:password@127.0.0.1:5432/database_name?search_path=myschema"
```

```sh
DATABASE_URL="postgres://username:password@127.0.0.1:5432/database_name?search_path=myschema,public"
```

#### MySQL

```sh
DATABASE_URL="mysql://username:password@127.0.0.1:3306/database_name"
```

A `socket` parameter can be specified to connect through a unix socket:

```sh
DATABASE_URL="mysql://username:password@/database_name?socket=/var/run/mysqld/mysqld.sock"
```

#### MariaDB

MariaDB is supported using the same `mysql://` connection URLs as MySQL. The Docker image includes `mariadb-client` for schema dumps; `mariadb-dump` is used when available.

#### SQLite

SQLite databases are stored on the filesystem, so you do not need to specify a host. By default, files are relative to the current directory. For example, the following will create a database at `./db/database.sqlite3`:

```sh
DATABASE_URL="sqlite:db/database.sqlite3"
```

To specify an absolute path, add a forward slash to the path. The following will create a database at `/tmp/database.sqlite3`:

```sh
DATABASE_URL="sqlite:/tmp/database.sqlite3"
```

Note that for some common [settings](https://sqlite.org/pragma.html) like `journal_mode` to improve performance, transactions need to be disabled for that migration file, e.g.

```sql
-- migrate:up transaction:false
PRAGMA journal_mode = WAL;
```

Otherwise the migration will fail with "Error: cannot change into wal mode from within a transaction".

#### ClickHouse

Dbmate supports connecting to ClickHouse using native TCP (default) or HTTP/HTTPS.

##### Native (TCP)

By default, the `clickhouse://` scheme uses the native protocol on port `9000`.

```sh
DATABASE_URL="clickhouse://username:password@127.0.0.1:9000/database_name"
```

##### HTTP / HTTPS

You can use `clickhouse+http://` (default port 8123) or `clickhouse+https://` (default port 8443).

```sh
# HTTP (Defaults to port 8123)
DATABASE_URL="clickhouse+http://username:password@127.0.0.1:8123/database_name"

# HTTPS (Defaults to port 8443)
DATABASE_URL="clickhouse+https://username:password@127.0.0.1:8443/database_name"
```

##### Using the --driver flag

You can use the ClickHouse driver with a standard http/https/tcp URL by providing the --driver flag

```sh
# Connect via HTTP using generic URL syntax
dbmate --driver clickhouse --url "http://username:password@127.0.0.1:8123/database_name" status

dbmate --driver clickhouse --url "https://username:password@127.0.0.1:8443/database_name" status

# Better to rely on the standard clickhouse:// scheme, but this is supported
dbmate --driver clickhouse --url "tcp://username:password@127.0.0.1:9000/database_name" status
```

To work with ClickHouse cluster, there are connection query parameters that can be supplied:

- `on_cluster` - Indication to use cluster statements and replicated migration table. (default: `false`) If this parameter is not supplied, other cluster related query parameters are ignored (except `replicated`). Mutually exclusive with `replicated`.

```sh
DATABASE_URL="clickhouse://username:password@127.0.0.1:9000/database_name?on_cluster"

DATABASE_URL="clickhouse://username:password@127.0.0.1:9000/database_name?on_cluster=true"
```

- `cluster_macro` (Optional) - Macro value to be used for ON CLUSTER statements and for the replicated migration table engine zookeeper path. (default: `{cluster}`)

```sh
DATABASE_URL="clickhouse://username:password@127.0.0.1:9000/database_name?on_cluster&cluster_macro={my_cluster}"
```

- `replica_macro` (Optional) - Macro value to be used for the replica name in the replicated migration table engine. (default: `{replica}`)

```sh
DATABASE_URL="clickhouse://username:password@127.0.0.1:9000/database_name?on_cluster&replica_macro={my_replica}"
```

- `zoo_path` (Optional) - The path to the table migration in ClickHouse/ZooKeeper. With `on_cluster`, defaults to `/clickhouse/tables/<cluster_macro>/{table}`. With `replicated`, if omitted the engine uses the server default path (`ReplicatedReplacingMergeTree(ts)`), which follows `default_replica_path` and server macros such as `{shard}` / `{replica}`.

```sh
DATABASE_URL="clickhouse://username:password@127.0.0.1:9000/database_name?on_cluster&zoo_path=/zk/path/tables"
```

- `replicated` - Use `ReplicatedReplacingMergeTree` for the migrations table without `ON CLUSTER`. (default: `false`) Mutually exclusive with `on_cluster`.

  Requires a database that already uses the [Replicated database engine](https://clickhouse.com/docs/reference/engines/database-engines/replicated) (`CREATE DATABASE ... ENGINE = Replicated(...)`) or the Shared database engine on ClickHouse Cloud. `dbmate create` cannot create that database (it issues a bare `CREATE DATABASE`, which yields Atomic by default); create the database yourself first, then point dbmate at it with `replicated`.

```sh
DATABASE_URL="clickhouse://username:password@127.0.0.1:9000/database_name?replicated"

DATABASE_URL="clickhouse://username:password@127.0.0.1:9000/database_name?replicated&zoo_path=/clickhouse/tables/{uuid}/{shard}"
```

[See other supported connection options](https://github.com/ClickHouse/clickhouse-go#dsn).

#### BigQuery

Follow the following format for `DATABASE_URL` when connecting to actual BigQuery in GCP:

```
bigquery://projectid/location/dataset
```

`projectid` (mandatory) - Project ID

`dataset` (mandatory) - Dataset name within the Project

`location` (optional) - Where Dataset is created

_NOTE: Follow [this doc](https://cloud.google.com/docs/authentication/provide-credentials-adc) on how to set `GOOGLE_APPLICATION_CREDENTIALS` environment variable for proper Authentication_

Follow the following format if trying to connect to a custom endpoint e.g. [BigQuery Emulator](https://github.com/goccy/bigquery-emulator)

```
bigquery://host:port/projectid/location/dataset?disable_auth=true
```

`disable_auth` (optional) - Pass `true` to skip Authentication, use only for testing and connecting to emulator.

#### Spanner

Spanner support is currently limited to databases using the [PostgreSQL Dialect](https://cloud.google.com/spanner/docs/postgresql-interface), which must be chosen during database creation. For future Spanner with GoogleSQL support, see [this discussion](https://github.com/amacneil/dbmate/discussions/369).

Spanner with the Postgres interface requires that the [PGAdapter](https://cloud.google.com/spanner/docs/pgadapter) is running. Use the following format for `DATABASE_URL`, with the host and port set to where the PGAdapter is running:

```shell
DATABASE_URL="spanner-postgres://127.0.0.1:5432/database_name?sslmode=disable"
```

Note that specifying a username and password is not necessary, as authentication is handled by the PGAdapter (they will be ignored by the PGAdapter if specified).

Other options of the [postgres driver](#postgresql) are supported.

Spanner also doesn't allow DDL to be executed inside explicit transactions. You must therefore specify `transaction:false` on migrations that include DDL:

```sql
-- migrate:up transaction:false
CREATE TABLE ...

-- migrate:down transaction:false
DROP TABLE ...
```

Schema dumps are not currently supported, as `pg_dump` uses functions that are not provided by Spanner.

### Creating Migrations

To create a new migration, run `dbmate new create_users_table`. You can name the migration anything you like. This will create a file `db/migrations/20151127184807_create_users_table.sql` in the current directory:

```sql
-- migrate:up

-- migrate:down
```

To write a migration, simply add your SQL to the `migrate:up` section:

```sql
-- migrate:up
create table users (
  id integer,
  name varchar(255),
  email varchar(255) not null
);

-- migrate:down
```

#### Multiple Migrations in a Single File (Not Recommended)

It is possible to include multiple migrations in a single file using additional `migrate:up` and `migrate:down` sections, but this is **not recommended**, and support for it may be removed in dbmate v3. Put each migration in its own file instead.

```sql
-- migrate:up
CREATE TABLE users (id SERIAL PRIMARY KEY);

-- migrate:down
DROP TABLE users;

-- migrate:up
ALTER TABLE users ADD COLUMN email VARCHAR;

-- migrate:down
ALTER TABLE users DROP COLUMN email;
```

A migration file with multiple sections does **not** succeed or fail as a whole. Each section runs in its own transaction (or without one, when it uses `transaction:false` or the database does not support transactions, such as ClickHouse), and dbmate records the migration as applied only after the last section succeeds. That leads to these pitfalls:

- If a `migrate:up` section fails, the sections before it stay applied, but the migration is not recorded as applied, so `dbmate status` still shows it as pending.
- Running `dbmate up` again runs those earlier sections a second time. Depending on the SQL, that fails (for example, a `CREATE TABLE` without `IF NOT EXISTS`) or silently applies the change twice (for example, an `INSERT` adds a duplicate row).
- `dbmate rollback` cannot undo the sections that were applied. It rolls back the most recent migration that _is_ recorded as applied, such as an earlier migration file, or fails with "no migrations have been applied" if there is none.
- If a `migrate:down` section fails, the sections after it in the file have already been rolled back, but the migration is still recorded as applied. Running `dbmate rollback` again runs those `migrate:down` sections a second time.
- dbmate does not record which sections of a file have been applied, so it cannot tell you how far a failed migration got. You have to inspect the database and repair it by hand before retrying.

With one migration per file, dbmate records each migration as part of applying it (in the same transaction, where the database supports it), so a failure never leaves an earlier, successful migration unrecorded.

> Note: Migration files are named in the format `[version]_[description].sql`. Only the version (defined as all leading numeric characters in the file name) is recorded in the database, so you can safely rename a migration file without having any effect on its current application state.

### Running Migrations

Run `dbmate up` to run any pending migrations.

```sh
$ dbmate up
Creating: myapp_development
Applying: 20151127184807_create_users_table.sql
Applied: 20151127184807_create_users_table.sql in 123µs
Writing: ./db/schema.sql
```

> Note: `dbmate up` will create the database if it does not already exist (assuming the current user has permission to create databases). If you want to run migrations without creating the database, run `dbmate migrate`.

Pending migrations are always applied in numerical order. However, dbmate does not prevent migrations from being applied out of order if they are committed independently (for example: if a developer has been working on a branch for a long time, and commits a migration which has a lower version number than other already-applied migrations, dbmate will simply apply the pending migration). See [#159](https://github.com/amacneil/dbmate/issues/159) for a more detailed explanation.

Dbmate can reuse a database connection across migrations within a single run. Session state such as MySQL user-defined variables can then carry over to later migrations, even across transactions. Initialize session state in each migration that relies on it, and reset state that should be local to a single migration.

If several instances of your application may run `dbmate up` at the same time (for example, replicas starting simultaneously), pass `--migration-lock` to hold an exclusive lock for the duration of the run. Concurrent instances then wait for the lock, and find nothing left to apply once they acquire it, instead of racing to apply the same migrations. The wait is bounded by `--migration-lock-timeout` (default 5 minutes). The lock is released automatically when the holding connection closes, so a crashed or killed instance never leaves a stale lock behind. If that connection is lost mid-run, the run fails rather than carrying on without the lock.

A few limitations are worth knowing about:

- The migration lock is currently supported for PostgreSQL only. Redshift and `spanner-postgres` use the same driver, but are not supported.
- The lock is held for the duration of a session, so it needs a direct connection or a session-pooling proxy. A transaction-pooling proxy such as PgBouncer in transaction mode will not hold it.
- The lock covers migrations only. Concurrent instances creating the database itself (`dbmate up` where the database does not exist yet) can still race, with or without this flag.
- The lock is released when the server sees the connection close. A host failure or a network partition can leave it held until the server detects the dead connection, so other instances keep waiting, and may reach `--migration-lock-timeout` before it is released.

Pass `--migration-application-name` to update PostgreSQL's `application_name` session setting with the version of the running migration (for example, in `pg_stat_activity`). The setting takes the format `<application_name>[<version>]`, or `dbmate[<version>]` if no application name was configured on the connection. Because this is set locally within the transaction, it only applies to migrations run inside a transaction; migrations configured with `transaction:false` (such as `CREATE INDEX CONCURRENTLY`) keep the normal name. This option is supported for PostgreSQL only, and is skipped on Redshift and `spanner-postgres`.

### Rolling Back Migrations

By default, dbmate doesn't know how to roll back a migration. In development, it's often useful to be able to revert your database to a previous state. To accomplish this, implement the `migrate:down` section:

```sql
-- migrate:up
create table users (
  id integer,
  name varchar(255),
  email varchar(255) not null
);

-- migrate:down
drop table users;
```

Run `dbmate rollback` to roll back the most recent migration:

```sh
$ dbmate rollback
Rolling back: 20151127184807_create_users_table.sql
Rolled back: 20151127184807_create_users_table.sql in 123µs
Writing: ./db/schema.sql
```

### Checking Migration Status

Run `dbmate status` to list applied (`[X]`) and pending (`[ ]`) migrations. A migration that is recorded as applied but has no file (for example, after deploying an older release) is shown as `[?] <version> (file not found)` and is still counted in `Applied:`:

```sh
$ dbmate status
[X] 20151127184807_create_users_table.sql
[?] 20151130120000 (file not found)
[ ] 20151201093000_create_posts_table.sql

Applied: 2
Pending: 1
```

`--exit-code` returns 1 only when there are pending migrations. Pass `--strict` to also fail when an applied migration file is missing.

### Migration Options

dbmate supports options passed to a migration block in the form of `key:value` pairs. List of supported options:

- `transaction`

**transaction**

`transaction` is useful if you do not want to run SQL inside a transaction:

```sql
-- migrate:up transaction:false
ALTER TYPE colors ADD VALUE 'orange' AFTER 'red';
```

`transaction` will default to `true` if your database supports it.

### Waiting For The Database

If you use a Docker development environment for your project, you may encounter issues with the database not being immediately ready when running migrations or unit tests. This can be due to the database server having only just started.

In general, your application should be resilient to not having a working database connection on startup. However, for the purpose of running migrations or unit tests, this is not practical. The `wait` command avoids this situation by allowing you to pause a script or other application until the database is available. Dbmate will attempt a connection to the database server every second, up to a maximum of 60 seconds.

If the database is available, `wait` will return no output:

```sh
$ dbmate wait
```

If the database is unavailable, `wait` will block until the database becomes available:

```sh
$ dbmate wait
Waiting for database....
```

You can also use the `--wait` flag with other commands if you sometimes see failures caused by the database not yet being ready:

```sh
$ dbmate --wait up
Waiting for database....
Creating: myapp_development
```

You can customize the timeout using `--wait-timeout` (default 60s). If the database is still not available, the command will return an error:

```sh
$ dbmate --wait-timeout=5s wait
Waiting for database.....
Error: unable to connect to database: dial tcp 127.0.0.1:5432: connect: connection refused
```

Please note that the `wait` command does not verify whether your specified database exists, only that the server is available and ready (so it will return success if the database server is available, but your database has not yet been created).

### Exporting Schema File

When you run the `up`, `migrate`, or `rollback` commands, dbmate will automatically create a `./db/schema.sql` file containing a complete representation of your database schema. Dbmate keeps this file up to date for you, so you should not manually edit it.

It is recommended to check this file into source control, so that you can easily review changes to the schema in commits or pull requests. It's also possible to use this file when you want to quickly load a database schema, without running each migration sequentially (for example in your test harness). However, if you do not wish to save this file, you could add it to your `.gitignore`, or pass the `--no-dump-schema` command line option.

To dump the `schema.sql` file without performing any other actions, run `dbmate dump`. Unlike other dbmate actions, this command relies on the respective `pg_dump`, `mysqldump`, or `sqlite3` commands being available in your PATH. If these tools are not available, dbmate will silently skip the schema dump step during `up`, `migrate`, or `rollback` actions. You can diagnose the issue by running `dbmate dump` and looking at the output:
```sh
$ dbmate dump
exec: "pg_dump": executable file not found in $PATH
```
On Ubuntu or Debian systems, you can fix this by installing `postgresql-client`, `mysql-client`, or `sqlite3` respectively. Ensure that the package version you install is greater than or equal to the version running on your database server.

Use `dbmate --dump-include-privileges dump` to include PostgreSQL grants and revocations in the schema file. Object ownership is still omitted, but `ALTER DEFAULT PRIVILEGES FOR ROLE <role>` names the role whose defaults are being changed. The resulting schema file can differ between environments where migrations run as different roles.

Create all roles referenced in the dump before running `dbmate load`, including in CI or test databases. If a referenced role is missing, `dbmate load` fails and none of the schema changes from the dump are applied.

It is possible to pass additional arguments directly to mysqldump or pg_dump:
```sh
$ dbmate dump -- --flag1 --flag2
$ dbmate --url="..." dump -- --restrict-key=restrict_key
```
for mysqldump:
```sh
mysqldump [default_options] [your_arguments_go_here] dbname
```
for pg_dump:
```sh
pg_dump [default_options] [your_arguments_go_here] dbname
``` 

> Note: The `schema.sql` file will contain a complete schema for your database, even if some tables or columns were created outside of dbmate migrations.

## Library

### Use dbmate as a library

Dbmate is designed to be used as a CLI with any language or framework, but it can also be used as a library in a Go application.

Here is a simple example. Remember to import the driver you need!

```go
package main

import (
	"net/url"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/sqlite"
)

func main() {
	u, _ := url.Parse("sqlite:foo.sqlite3")
	db := dbmate.New(u)

	err := db.CreateAndMigrate()
	if err != nil {
		panic(err)
	}
}
```

See the [reference documentation](https://pkg.go.dev/github.com/amacneil/dbmate/v2/pkg/dbmate) for more options.

### Embedding migrations

Migrations can be embedded into your application binary using Go's [embed](https://pkg.go.dev/embed) functionality.

Use `db.FS` to specify the filesystem used for reading migrations:

```go
package main

import (
	"embed"
	"fmt"
	"net/url"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/sqlite"
)

//go:embed db/migrations/*.sql
var fs embed.FS

func main() {
	u, _ := url.Parse("sqlite:foo.sqlite3")
	db := dbmate.New(u)
	db.FS = fs

	fmt.Println("Migrations:")
	migrations, err := db.FindMigrations()
	if err != nil {
		panic(err)
	}
	for _, m := range migrations {
		fmt.Println(m.Version, m.FilePath)
	}

	fmt.Println("\nApplying...")
	err = db.CreateAndMigrate()
	if err != nil {
		panic(err)
	}
}
```

## Concepts

### Migration files

Migration files are very simple, and are stored in `./db/migrations` by default. You can create a new migration file named `[date]_create_users.sql` by running `dbmate new create_users`.
Here is an example:

```sql
-- migrate:up
create table users (
  id integer,
  name varchar(255)
);

-- migrate:down
drop table if exists users;
```

Both up and down migrations are stored in the same file, for ease of editing. Both up and down directives are required, even if you choose not to implement the down migration.

Migration files are sent to the database byte for byte, without converting their character encoding, so save them in the encoding your database connection uses (normally UTF-8). A UTF-8 byte order mark at the start of a file is ignored. UTF-16 and UTF-32 files are not supported, and dbmate's error message says when a migration looks like one. Windows PowerShell 5.1 writes UTF-16 with `>` and `Out-File` by default, so use `Out-File -Encoding UTF8` there instead.

To convert a file that starts with a byte order mark to UTF-8, replacing it in place:

```sh
# Linux and macOS: use -f UTF-16 or -f UTF-32, matching dbmate's error message
iconv -f UTF-16 -t UTF-8 db/migrations/20240101000000_example.sql > example.sql && mv example.sql db/migrations/20240101000000_example.sql
```

```powershell
# Windows PowerShell: UTF-16 and UTF-32 are detected from the byte order mark
$file = "$PWD/db/migrations/20240101000000_example.sql"
[IO.File]::WriteAllText($file, [IO.File]::ReadAllText($file))
```

For a file without a byte order mark, name the encoding from dbmate's error message, for example `iconv -f UTF-16LE`, or `[IO.File]::ReadAllText($file, [Text.Encoding]::Unicode)` for UTF-16LE in PowerShell.

When you apply a migration dbmate only stores the version number, not the contents, so you should always rollback a migration before modifying its contents. For this reason, you can safely rename a migration file without affecting its applied status, as long as you keep the version number intact.

### Schema file

The schema file is written to `./db/schema.sql` by default. It is a complete dump of your database schema, including any applied migrations, and any other modifications you have made.

This file should be checked in to source control, so that you can easily compare the diff of a migration. You can use the schema file to quickly restore your database without needing to run all migrations.

### Schema migrations table

Dbmate stores a record of each applied migration in a table named `schema_migrations`. This table will be created for you automatically if it does not already exist.

The table is very simple:

```sql
CREATE TABLE IF NOT EXISTS schema_migrations (
  version VARCHAR(255) PRIMARY KEY
)
```

You can customize the name of this table using the `--migrations-table` flag or `DBMATE_MIGRATIONS_TABLE` environment variable.

## Alternatives

Why another database schema migration tool? Dbmate was inspired by many other tools, primarily [Active Record Migrations](http://guides.rubyonrails.org/active_record_migrations.html), with the goals of being trivial to configure, and language & framework independent. Here is a comparison between dbmate and other popular migration tools.

|                                                              | [dbmate](https://github.com/amacneil/dbmate) | [goose](https://github.com/pressly/goose) | [sql-migrate](https://github.com/rubenv/sql-migrate) | [golang-migrate](https://github.com/golang-migrate/migrate) | [activerecord](http://guides.rubyonrails.org/active_record_migrations.html) | [sequelize](http://docs.sequelizejs.com/manual/tutorial/migrations.html) | [flyway](https://flywaydb.org/) | [sqitch](https://sqitch.org/) |
| ------------------------------------------------------------ | :------------------------------------------: | :---------------------------------------: | :--------------------------------------------------: | :---------------------------------------------------------: | :-------------------------------------------------------------------------: | :----------------------------------------------------------------------: | :-----------------------------: | :---------------------------: |
| **Features**                                                 |
| Plain SQL migration files                                    |              :white_check_mark:              |            :white_check_mark:             |                  :white_check_mark:                  |                     :white_check_mark:                      |                                                                             |                                                                          |       :white_check_mark:        |      :white_check_mark:       |
| Support for creating and dropping databases                  |              :white_check_mark:              |                                           |                                                      |                                                             |                             :white_check_mark:                              |                                                                          |                                 |
| Support for saving schema dump files                         |              :white_check_mark:              |                                           |                                                      |                                                             |                             :white_check_mark:                              |                                                                          |                                 |
| Timestamp-versioned migration files                          |              :white_check_mark:              |            :white_check_mark:             |                                                      |                     :white_check_mark:                      |                             :white_check_mark:                              |                            :white_check_mark:                            |                                 |
| Custom schema migrations table                               |              :white_check_mark:              |                                           |                  :white_check_mark:                  |                                                             |                                                                             |                            :white_check_mark:                            |       :white_check_mark:        |
| Ability to wait for database to become ready                 |              :white_check_mark:              |                                           |                                                      |                                                             |                                                                             |                                                                          |                                 |
| Database connection string loaded from environment variables |              :white_check_mark:              |                                           |                                                      |                                                             |                                                                             |                                                                          |       :white_check_mark:        |
| Automatically load .env file                                 |              :white_check_mark:              |                                           |                                                      |                                                             |                                                                             |                                                                          |                                 |
| No separate configuration file                               |              :white_check_mark:              |            :white_check_mark:             |                                                      |                     :white_check_mark:                      |                             :white_check_mark:                              |                            :white_check_mark:                            |                                 |
| Language/framework independent                               |              :white_check_mark:              |            :white_check_mark:             |                                                      |                     :white_check_mark:                      |                                                                             |                                                                          |       :white_check_mark:        |      :white_check_mark:       |
| **Drivers**                                                  |
| PostgreSQL                                                   |              :white_check_mark:              |            :white_check_mark:             |                  :white_check_mark:                  |                     :white_check_mark:                      |                             :white_check_mark:                              |                            :white_check_mark:                            |       :white_check_mark:        |      :white_check_mark:       |
| MySQL                                                        |              :white_check_mark:              |            :white_check_mark:             |                  :white_check_mark:                  |                     :white_check_mark:                      |                             :white_check_mark:                              |                            :white_check_mark:                            |       :white_check_mark:        |      :white_check_mark:       |
| SQLite                                                       |              :white_check_mark:              |            :white_check_mark:             |                  :white_check_mark:                  |                     :white_check_mark:                      |                             :white_check_mark:                              |                            :white_check_mark:                            |       :white_check_mark:        |      :white_check_mark:       |
| ClickHouse                                                   |              :white_check_mark:              |                                           |                                                      |                     :white_check_mark:                      |                             :white_check_mark:                              |                            :white_check_mark:                            |                                 |

_If you notice any inaccuracies in this table, please [propose a change](https://github.com/amacneil/dbmate/edit/main/README.md)._

## Contributing

Dbmate is written in Go, pull requests are welcome.

Tests are run against a real database using docker compose. To build a docker image and run the tests:

```sh
$ make docker-all
```

To start a development shell:

```sh
$ make docker-sh
```
