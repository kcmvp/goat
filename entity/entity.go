package entity

// Entity is the minimal contract that user-defined models must implement.
// It exposes the table name used by the SQL builder and generator.
type Entity interface {
	TableName() string
}
