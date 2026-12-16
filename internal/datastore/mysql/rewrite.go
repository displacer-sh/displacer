package mysql

import (
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// schemes are the URL schemes apps use for MySQL and MariaDB: the plain
// ones, Rails', and SQLAlchemy's "mysql+driver" and "mariadb+driver".
var schemes = []string{
	"mysql", "mysql2", "mariadb",
	"mysql+pymysql", "mysql+mysqldb", "mysql+mysqlconnector", "mysql+aiomysql", "mysql+asyncmy", "mysql+oursql",
	"mariadb+pymysql", "mariadb+mysqldb", "mariadb+mariadbconnector", "mariadb+aiomysql", "mariadb+asyncmy",
}

// jdbcPrefixes come before a URL in Java's connection strings.
var jdbcPrefixes = []string{"jdbc:mysql:", "jdbc:mariadb:"}

// Rewrite points a mysql://, mariadb:// or jdbc:mysql:// URL's database at
// to.
func (common) Rewrite(value, from, to string) (string, bool) {
	lower := strings.ToLower(value)
	for _, p := range jdbcPrefixes {
		if strings.HasPrefix(lower, p) {
			inner := p[len("jdbc:"):] + value[len(p):]
			out, ok := datastore.RewriteURLPath(inner, schemes, from, to)
			if !ok {
				return value, false
			}
			return value[:len("jdbc:")] + out, true
		}
	}
	return datastore.RewriteURLPath(value, schemes, from, to)
}
