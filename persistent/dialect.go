package persistent

type Dialect string

const (
	UnknownDialect  Dialect = ""
	MySQLDialect    Dialect = "mysql"
	PostgresDialect Dialect = "postgres"
	SQLiteDialect   Dialect = "sqlite"
)
