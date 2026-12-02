package meta

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/entity"
)

// testEntity is a dedicated entity type used only by meta tests so its
// attribute registrations never collide with real generated models.
type testEntity struct{}

func (testEntity) TableName() string { return "test_entities" }

// Each test below uses its own entity type to avoid global registry collisions.
type dupNameEntity struct{}
type dupColEntity struct{}
type sameEntity struct{}
type metaEntity struct{}
type noMetaEntity struct{}
type pkEntity struct{}
type noPKEntity struct{}
type uniqEntity struct{}
type noUniqEntity struct{}
type unknownEntity struct{}

func (dupNameEntity) TableName() string { return "t" }
func (dupColEntity) TableName() string  { return "t" }
func (sameEntity) TableName() string    { return "t" }
func (metaEntity) TableName() string    { return "t" }
func (noMetaEntity) TableName() string  { return "t" }
func (pkEntity) TableName() string      { return "t" }
func (noPKEntity) TableName() string    { return "t" }
func (uniqEntity) TableName() string    { return "t" }
func (noUniqEntity) TableName() string  { return "t" }
func (unknownEntity) TableName() string { return "t" }

var (
	_ entity.Entity = testEntity{}
	_ entity.Entity = dupNameEntity{}
	_ entity.Entity = dupColEntity{}
	_ entity.Entity = sameEntity{}
	_ entity.Entity = metaEntity{}
	_ entity.Entity = noMetaEntity{}
	_ entity.Entity = pkEntity{}
	_ entity.Entity = noPKEntity{}
	_ entity.Entity = uniqEntity{}
	_ entity.Entity = noUniqEntity{}
	_ entity.Entity = unknownEntity{}
)

// attrNames maps attributes to their logical names for table-driven comparison.
// A nil input stays nil so unregistered lookups can be compared as empty.
func attrNames[T entity.Entity](attrs []Attribute[T]) []string {
	if attrs == nil {
		return nil
	}
	names := make([]string, 0, len(attrs))
	for _, a := range attrs {
		names = append(names, a.Name())
	}
	return names
}

type AttributeSuite struct {
	suite.Suite
}

func TestAttributeSuite(t *testing.T) {
	suite.Run(t, new(AttributeSuite))
}

func (s *AttributeSuite) TestOfRegistersAttribute() {
	attr := Of[testEntity]("ID", "id", reflect.TypeOf(""))

	s.Equal("ID", attr.Name())
	s.Equal("id", attr.Column())
	s.Equal(reflect.TypeOf(""), attr.Type())
}

func (s *AttributeSuite) TestAttrsOf() {
	Of[testEntity]("ID", "id", reflect.TypeOf(""))

	tests := []struct {
		name string
		got  func() ([]string, bool)
		want []string
		ok   bool
	}{
		{
			name: "registered entity returns its attributes in declaration order",
			got: func() ([]string, bool) {
				attrs, ok := AttrsOf[testEntity]()
				return attrNames(attrs), ok
			},
			want: []string{"ID"},
			ok:   true,
		},
		{
			name: "unknown entity reports false",
			got: func() ([]string, bool) {
				attrs, ok := AttrsOf[unknownEntity]()
				return attrNames(attrs), ok
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, ok := tt.got()
			s.Require().Equal(tt.ok, ok)
			s.Equal(tt.want, got)
		})
	}
}

func (s *AttributeSuite) TestOfRegistrationCollisions() {
	tests := []struct {
		name         string
		register     func(name, column string)
		secondName   string
		secondColumn string
		panics       bool
	}{
		{
			name:         "same name with a different column panics",
			register:     func(name, column string) { Of[dupNameEntity](name, column, reflect.TypeOf("")) },
			secondName:   "Name",
			secondColumn: "other_name",
			panics:       true,
		},
		{
			name:         "same column with a different name panics",
			register:     func(name, column string) { Of[dupColEntity](name, column, reflect.TypeOf("")) },
			secondName:   "Other",
			secondColumn: "name",
			panics:       true,
		},
		{
			name:         "re-registering the same name and column is a no-op",
			register:     func(name, column string) { Of[sameEntity](name, column, reflect.TypeOf("")) },
			secondName:   "Name",
			secondColumn: "name",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.register("Name", "name")
			if tt.panics {
				s.Panics(func() { tt.register(tt.secondName, tt.secondColumn) })
				return
			}
			s.NotPanics(func() { tt.register(tt.secondName, tt.secondColumn) })
		})
	}
}

func (s *AttributeSuite) TestAttributeMetaOf() {
	want := AttributeMeta{IsPrimaryKey: true, IsUnique: true}
	registered := Of[metaEntity]("ID", "id", reflect.TypeOf(int64(0)))
	RegisterAttributeMeta[metaEntity](registered, want)

	unregistered := Of[noMetaEntity]("ID", "id", reflect.TypeOf(int64(0)))

	tests := []struct {
		name string
		got  func() (AttributeMeta, bool)
		want AttributeMeta
		ok   bool
	}{
		{
			name: "round-trips the meta registered for an attribute",
			got:  func() (AttributeMeta, bool) { return AttributeMetaOf[metaEntity](registered) },
			want: want,
			ok:   true,
		},
		{
			name: "unregistered attribute reports false",
			got:  func() (AttributeMeta, bool) { return AttributeMetaOf[noMetaEntity](unregistered) },
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, ok := tt.got()
			s.Require().Equal(tt.ok, ok)
			s.Equal(tt.want, got)
		})
	}
}

func (s *AttributeSuite) TestPrimaryKeysOf() {
	idAttr := Of[pkEntity]("ID", "id", reflect.TypeOf(int64(0)))
	nameAttr := Of[pkEntity]("Name", "name", reflect.TypeOf(""))
	RegisterAttributeMeta[pkEntity](idAttr, AttributeMeta{IsPrimaryKey: true})
	RegisterAttributeMeta[pkEntity](nameAttr, AttributeMeta{})

	Of[noPKEntity]("ID", "id", reflect.TypeOf(int64(0)))

	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "returns only the attributes flagged as primary key",
			got:  attrNames(PrimaryKeysOf[pkEntity]()),
			want: []string{"ID"},
		},
		{
			name: "none flagged returns nil",
			got:  attrNames(PrimaryKeysOf[noPKEntity]()),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, tt.got)
		})
	}
}

func (s *AttributeSuite) TestUniqueAttrsOf() {
	codeAttr := Of[uniqEntity]("Code", "code", reflect.TypeOf(""))
	Of[uniqEntity]("Name", "name", reflect.TypeOf(""))
	RegisterAttributeMeta[uniqEntity](codeAttr, AttributeMeta{IsUnique: true})

	Of[noUniqEntity]("Name", "name", reflect.TypeOf(""))

	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "returns only the attributes flagged as unique",
			got:  attrNames(UniqueAttrsOf[uniqEntity]()),
			want: []string{"Code"},
		},
		{
			name: "none flagged returns nil",
			got:  attrNames(UniqueAttrsOf[noUniqEntity]()),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, tt.got)
		})
	}
}

func (s *AttributeSuite) TestTypeName() {
	s.Equal("testEntity", TypeName[testEntity]())
}
