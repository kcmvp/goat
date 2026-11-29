package validator

type FieldConstraints struct {
	Required  bool
	MaxLength int
	Precision int
	Scale     int
}

type ConstraintProvider interface {
	For(entityTypeName string, fieldLogicalName string) (FieldConstraints, bool)
}

type NoOpConstraintProvider struct{}

func (NoOpConstraintProvider) For(string, string) (FieldConstraints, bool) {
	return FieldConstraints{}, false
}

type MapConstraintProvider map[string]FieldConstraints

func (m MapConstraintProvider) For(entityTypeName string, fieldLogicalName string) (FieldConstraints, bool) {
	key := entityTypeName + "|" + fieldLogicalName
	v, ok := m[key]
	return v, ok
}

var globalProvider ConstraintProvider = NoOpConstraintProvider{}

func SetGlobalConstraintProvider(p ConstraintProvider) {
	if p == nil {
		globalProvider = NoOpConstraintProvider{}
		return
	}
	globalProvider = p
}

func GlobalConstraintsFor(entityTypeName string, fieldLogicalName string) (FieldConstraints, bool) {
	return globalProvider.For(entityTypeName, fieldLogicalName)
}
