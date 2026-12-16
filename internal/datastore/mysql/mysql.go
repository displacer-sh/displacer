// Package mysql holds the MySQL and MariaDB engines. They differ only in
// details (the variables an image reads, the client tools it ships), so they
// share one Admin that runs the image's own mysql and mysqldump (or mariadb
// and mariadb-dump) in the server's container.
//
// A worktree gets a database beside the base's. A copy is mysqldump
// --single-transaction piped into mysql inside the container, so the base's
// clients are never locked and no data passes through displacer.
//
// The Admin logs in as root with the password the server service's
// environment gives (MYSQL_ROOT_PASSWORD or MARIADB_ROOT_PASSWORD, or none
// when it allows an empty one), then as root with the password in the
// container's own environment, which covers what the service's environment
// alone doesn't show (an env_file). It falls back to the app's user from the
// Config. Only root can create databases, so when root is used the new
// database is granted to the app user, who has rights on nothing but its own
// database otherwise.
//
// Wait is done only when the server answers over TCP with networking on. The
// throwaway server an image runs while it sets up (the official images'
// run with --skip-networking) never does, so it can't be taken for the real
// one.
//
// HostEnv gives DATABASE_URL as a mysql:// URL for both engines: nearly
// every MySQL client and ORM takes that scheme, and a few don't know
// mariadb://, which MariaDB's own drivers read as well as mysql://.
// Rewrite understands both, and the SQLAlchemy and JDBC forms.
package mysql

import (
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// maxName is the longest database name MySQL and MariaDB take.
const maxName = 64

// Engine is MySQL, including the Bitnami and Percona images.
type Engine struct{ common }

// MariaDB is MariaDB. It is a separate engine because its image reads
// MARIADB_* variables as well as MYSQL_*, newer tags ship mariadb and
// mariadb-dump instead of the mysql tools, and it has its own images.
type MariaDB struct{ common }

// Info implements datastore.Engine.
func (Engine) Info() datastore.Info {
	return datastore.Info{
		Name: "mysql", Title: "MySQL", Kind: datastore.KindSQL,
		Images: []string{"mysql", "bitnami/mysql", "bitnamilegacy/mysql", "percona/percona-server",
			"mysql/mysql-server", "mysql/community-server"},
		Port: 3306, Unit: "database",
		Modes: []string{datastore.ModeCopy, datastore.ModeFresh},
		Env:   appEnv("MYSQL_DATABASE"),
	}
}

// Info implements datastore.Engine.
func (MariaDB) Info() datastore.Info {
	return datastore.Info{
		Name: "mariadb", Title: "MariaDB", Kind: datastore.KindSQL,
		Images: []string{"mariadb", "bitnami/mariadb", "bitnamilegacy/mariadb"},
		Port:   3306, Unit: "database",
		Modes: []string{datastore.ModeCopy, datastore.ModeFresh},
		Env:   appEnv("MARIADB_DATABASE", "MYSQL_DATABASE"),
	}
}

// appEnv is the variables that name a database in an app's environment: the
// image's own, Laravel's DB_DATABASE, DATABASE_URL, Spring's JDBC URL.
func appEnv(image ...string) []string {
	return append(image, "DB_DATABASE", "DB_NAME", "MYSQL_DB", "DATABASE_URL", "SPRING_DATASOURCE_URL")
}

// Defaults reads MYSQL_DATABASE, MYSQL_USER and MYSQL_PASSWORD. Without a
// MYSQL_USER the config is root's, with MYSQL_ROOT_PASSWORD.
func (Engine) Defaults(env, _ datastore.Env) datastore.Config {
	return defaults(env, "MYSQL")
}

// Defaults reads the MARIADB_* variables, then the MYSQL_* ones the image
// still accepts.
func (MariaDB) Defaults(env, _ datastore.Env) datastore.Config {
	return defaults(env, "MARIADB", "MYSQL")
}

// HostEnv is DATABASE_URL, a mysql:// URL.
func (common) HostEnv(c datastore.Config, port int, ref string) []string {
	return []string{"DATABASE_URL=" + datastore.LocalURL("mysql", c, port, ref)}
}

// defaults is the image's own config from the first of prefixes that sets
// each variable.
func defaults(env datastore.Env, prefixes ...string) datastore.Config {
	get := func(suffix string) string {
		for _, p := range prefixes {
			if v := env(p + "_" + suffix); v != "" {
				return v
			}
		}
		return ""
	}
	c := datastore.Config{Name: get("DATABASE"), User: get("USER"), Password: get("PASSWORD")}
	if c.User == "" || c.User == "root" {
		c.User, c.Password = "root", get("ROOT_PASSWORD")
	}
	return c
}

// common is what every engine here shares.
type common struct{}

// OverlayName is "<base>__<instance>", cut to 64 bytes with a hash.
func (common) OverlayName(base, instance string) string {
	return datastore.Joined(base, instance, "_", maxName)
}

// Owns reports whether name is a worktree's database of base. The server's
// own databases are never "<base>__x", unless the base is called so.
func (common) Owns(base, name string) bool {
	return !system[strings.ToLower(name)] && datastore.OwnsJoined(base, name, "_", maxName)
}

// system is the server's own databases, which no worktree ever has.
var system = map[string]bool{
	"mysql": true, "information_schema": true, "performance_schema": true, "sys": true,
}

// Admin runs the image's client tools in the server's container.
func (common) Admin(s datastore.Server) datastore.Admin { return &admin{s: s} }
