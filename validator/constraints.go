package validator

// FieldConstraints carries the schema-level limits a field must satisfy. The
// zero value means "no constraints".
type FieldConstraints struct {
	Required  bool
	MaxLength int
	Precision int
	Scale     int
}

// ConstraintProvider looks up the constraints declared for one entity field. It
// reports false when the field has no registered constraints.
type ConstraintProvider interface {
	For(entityTypeName string, fieldLogicalName string) (FieldConstraints, bool)
}

// NoOpConstraintProvider reports "no constraints" for every field. It is the
// default provider before any other is installed.
type NoOpConstraintProvider struct{}

// For always reports no constraints.
func (NoOpConstraintProvider) For(string, string) (FieldConstraints, bool) {
	return FieldConstraints{}, false
}

// MapConstraintProvider looks constraints up in a map keyed by
// "entityTypeName|fieldLogicalName".
type MapConstraintProvider map[string]FieldConstraints

// For returns the constraints stored under "entityTypeName|fieldLogicalName".
func (m MapConstraintProvider) For(entityTypeName string, fieldLogicalName string) (FieldConstraints, bool) {
	key := entityTypeName + "|" + fieldLogicalName
	v, ok := m[key]
	return v, ok
}

// SetGlobalConstraintProvider installs the process-wide constraint provider. A
// nil provider restores the NoOp default.
func SetGlobalConstraintProvider(p ConstraintProvider) {
	if p == nil {
		globalProvider = NoOpConstraintProvider{}
		return
	}
	globalProvider = p
}

// GlobalConstraintsFor looks up constraints for one field through the
// process-wide provider.
func GlobalConstraintsFor(entityTypeName string, fieldLogicalName string) (FieldConstraints, bool) {
	return globalProvider.For(entityTypeName, fieldLogicalName)
}

// Unexported helpers.

// globalProvider is the process-wide provider used by GlobalConstraintsFor.
var globalProvider ConstraintProvider = NoOpConstraintProvider{}
