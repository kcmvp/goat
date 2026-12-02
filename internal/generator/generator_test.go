package generator

import (
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kcmvp/goat/validator"
	"github.com/stretchr/testify/suite"
)

type GeneratorSuite struct {
	suite.Suite
}

func TestGeneratorSuite(t *testing.T) {
	suite.Run(t, new(GeneratorSuite))
}

func projectRootForTest(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller(0) failed")
	}
	dir := filepath.Dir(file)
	for i := 0; i < 5; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatalf("cannot locate go.mod starting from %s", file)
	return ""
}

func (s *GeneratorSuite) TestGenerateSchemaUsesSharedEntityTypeCache() {
	dir := s.T().TempDir()

	err := GenerateSchema(dir, "models", []ModelInfo{
		{
			Name: "Product",
			Fields: []FieldInfo{
				{Name: "ID", Column: "id", Index: 0},
				{Name: "Price", Column: "price", Index: 1},
			},
		},
	})
	s.Require().NoError(err)

	got, err := os.ReadFile(filepath.Join(dir, "strsch_gen.go"))
	s.Require().NoError(err)

	content := string(got)
	tests := []struct {
		name       string
		contains   []string
		absent     []string
		maxReflect int
	}{
		{
			name: "generated Product schema uses shared type cache and name-based lookup",
			contains: []string{
				`var _ProductType = typeOf[Product]()`,
				`fieldType(_ProductType, "ID")`,
				`fieldType(_ProductType, "Price")`,
			},
			absent:     []string{`.Field(`},
			maxReflect: 1,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().LessOrEqual(strings.Count(content, "reflect.TypeOf(*new(Product))"), tt.maxReflect,
				"generated code still repeats Product reflect.Type lookup:\n%s", content)
			for _, needle := range tt.contains {
				s.Assert().Contains(content, needle, "generated code missing expected fragment:\n%s", content)
			}
			for _, needle := range tt.absent {
				s.Assert().NotContains(content, needle, "generated code still uses index-based field lookup:\n%s", content)
			}
		})
	}
}

func (s *GeneratorSuite) TestGenerateSchemaWithDDLDefaults() {
	root := projectRootForTest(s.T())
	modelsDir := filepath.Join(root, "testdata", "models")
	models, pkgName, err := ParseModels(modelsDir)
	s.Require().NoError(err, "ParseModels(%s)", modelsDir)
	s.Require().Len(models, 3, "ParseModels must return Product/Order/OrderItem")

	dir := s.T().TempDir()
	s.Require().NoError(GenerateSchema(dir, pkgName, models))
	got, err := os.ReadFile(filepath.Join(dir, "strsch_gen.go"))
	s.Require().NoError(err, "ReadFile strsch_gen.go")

	tests := []struct {
		name               string
		contains           []string
		wantRequired       int
		wantRegisterMeta   int
		wantPrimaryKeyMeta int
		absent             []string
	}{
		{
			name: "registers L1 constraints without cyclic goat imports",
			contains: []string{
				`var _strschGenValidatorSentinel = validator.FieldConstraints{}`,
				`dsl.RegisterAttributeMeta[Product](`,
				`dsl.RegisterAttributeMeta[Order](`,
				`dsl.RegisterAttributeMeta[OrderItem](`,
				`_strschGenProvider["Product|Name"] = validator.FieldConstraints{Required: true}`,
				`_strschGenProvider["Order|CustomerID"] = validator.FieldConstraints{Required: true}`,
				`_strschGenProvider["OrderItem|Quantity"] = validator.FieldConstraints{Required: true}`,
				`validator.SetGlobalConstraintProvider(_strschGenProvider)`,
			},
			wantRequired:       14,
			wantRegisterMeta:   3,
			wantPrimaryKeyMeta: 3,
			absent: []string{
				`"github.com/kcmvp/goat/sqlx"`,
				`"github.com/kcmvp/goat/web"`,
				`"github.com/kcmvp/goat/entity"`,
				`"github.com/kcmvp/goat/persistent"`,
				`"github.com/kcmvp/goat/cmd`,
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			content := string(got)
			assertContainsAll(s.T(), content, tt.contains...)
			s.Assert().Equal(tt.wantRequired, strings.Count(content, `Required: true`),
				"Expected 14 Required:true entries (Product=4, Order=5, OrderItem=5)")
			s.Assert().Equal(tt.wantRegisterMeta, countOccurrences(content, `dsl.RegisterAttributeMeta[`),
				"Expected 3 RegisterAttributeMeta calls (1 PK per entity)")
			s.Assert().Equal(tt.wantPrimaryKeyMeta, countOccurrences(content, `dsl.AttributeMeta{IsPrimaryKey: true}`),
				"Expected 3 AttributeMeta{IsPrimaryKey: true} literals")
			for _, bad := range tt.absent {
				s.Assert().NotContains(content, bad, "Generated code must NOT import %s (cyclic-depend risk)", bad)
			}
		})
	}
}

func countOccurrences(s, substr string) int {
	if substr == "" {
		return 0
	}
	n := 0
	for {
		i := strings.Index(s, substr)
		if i < 0 {
			return n
		}
		n++
		s = s[i+len(substr):]
	}
}

func assertContainsAll(t *testing.T, content string, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if !strings.Contains(content, n) {
			t.Fatalf("generated strsch_gen.go missing expected fragment: %s\n--- content tail ---\n%s", n, tail(content, 1500))
		}
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// TestParseTag covers parseTag: an empty / ddl-only tag, the db and comment
// targets, multi-word comment values, and tags wrapped in backticks.
func (s *GeneratorSuite) TestParseTag() {
	tests := []struct {
		name string
		tag  string
		want string
	}{
		{name: "empty", tag: "", want: ""},
		{name: "db only", tag: `db:"user_id"`, want: "user_id"},
		{name: "db with ddl", tag: `db:"user_id" ddl:"pk"`, want: "user_id"},
		{name: "ddl only", tag: `ddl:"pk,varchar(32)"`, want: ""},
		{name: "comment single word", tag: `comment:"hello"`, want: "hello"},
		{name: "comment multi-word splits on whitespace", tag: `comment:"hello world"`, want: "hello"},
		{name: "with backticks", tag: "`db:\"x\"`", want: "x"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			target := "db"
			if strings.Contains(tt.name, "comment") {
				target = "comment"
			}
			s.Equal(tt.want, parseTag(tt.tag, target))
		})
	}
}

func (s *GeneratorSuite) TestParseDDLTag() {
	tests := []struct {
		name          string
		ddl           string
		wantPK        bool
		wantUnique    bool
		wantJSON      bool
		wantBLOB      bool
		wantIndex     bool
		wantNullable  bool
		wantMaxLen    int
		wantPrecision int
		wantScale     int
	}{
		{name: "empty", ddl: ""},
		{name: "pk", ddl: "pk", wantPK: true},
		{name: "unique", ddl: "unique", wantUnique: true},
		{name: "nullable", ddl: "nullable", wantNullable: true},
		{name: "json", ddl: "json", wantJSON: true},
		{name: "blob", ddl: "blob", wantBLOB: true},
		{name: "index", ddl: "index", wantIndex: true},
		{name: "varchar(32)", ddl: "varchar(32)", wantMaxLen: 32},
		{name: "varchar(0) ignored", ddl: "varchar(0)"},
		{name: "decimal(10,2)", ddl: "decimal(10,2)", wantPrecision: 10, wantScale: 2},
		{name: "decimal invalid", ddl: "decimal(abc)"},
		{name: "unknown token ignored", ddl: "foobar"},
		{name: "combo", ddl: "pk,unique,varchar(64),nullable", wantPK: true, wantUnique: true, wantMaxLen: 64, wantNullable: true},
		{name: "whitespace tokens", ddl: " pk , unique ", wantPK: true, wantUnique: true},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			var meta AttributeMeta
			var constraints validator.FieldConstraints
			isIndex, nullable := parseDDLTag(tt.ddl, &meta, &constraints)
			s.Equal(tt.wantPK, meta.IsPrimaryKey, "IsPrimaryKey")
			s.Equal(tt.wantUnique, meta.IsUnique, "IsUnique")
			s.Equal(tt.wantJSON, meta.IsJSON, "IsJSON")
			s.Equal(tt.wantBLOB, meta.IsBLOB, "IsBLOB")
			s.Equal(tt.wantIndex, isIndex, "isIndex")
			s.Equal(tt.wantNullable, nullable, "nullableExplicit")
			s.Equal(tt.wantMaxLen, constraints.MaxLength, "MaxLength")
			s.Equal(tt.wantPrecision, constraints.Precision, "Precision")
			s.Equal(tt.wantScale, constraints.Scale, "Scale")
		})
	}
}

func (s *GeneratorSuite) TestToSnakeCase() {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "CustomerID", in: "CustomerID", want: "customer_id"},
		{name: "HTTPClientIP", in: "HTTPClientIP", want: "http_client_ip"},
		{name: "SKUCode", in: "SKUCode", want: "sku_code"},
		{name: "UserUUIDHex", in: "UserUUIDHex", want: "user_uuid_hex"},
		{name: "HTTPStatusCode", in: "HTTPStatusCode", want: "http_status_code"},
		{name: "OrderItemID", in: "OrderItemID", want: "order_item_id"},
		{name: "APITokenV2", in: "APITokenV2", want: "api_token_v2"},
		{name: "X509CertDER", in: "X509CertDER", want: "x509_cert_der"},
		{name: "simple", in: "Name", want: "name"},
		{name: "already_snake", in: "user_id", want: "user_id"},
		{name: "lowercase", in: "name", want: "name"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, toSnakeCase(tt.in))
		})
	}
}

func (s *GeneratorSuite) TestGoTypeIsJSONCandidate() {
	type customStruct struct{ X int }
	tests := []struct {
		name string
		t    reflect.Type
		want bool
	}{
		{name: "nil", t: nil, want: false},
		{name: "string", t: reflect.TypeOf(""), want: false},
		{name: "int", t: reflect.TypeOf(0), want: false},
		{name: "bool", t: reflect.TypeOf(false), want: false},
		{name: "time.Time", t: reflect.TypeOf(time.Time{}), want: false},
		{name: "struct", t: reflect.TypeOf(customStruct{}), want: true},
		{name: "map", t: reflect.TypeOf(map[string]int{}), want: true},
		{name: "interface", t: reflect.TypeOf((*interface{})(nil)).Elem(), want: true},
		{name: "[]byte", t: reflect.TypeOf([]byte{}), want: false},
		{name: "[]int", t: reflect.TypeOf([]int{}), want: false},
		{name: "[4]byte", t: reflect.TypeOf([4]byte{}), want: false},
		{name: "pointer to struct", t: reflect.TypeOf(&customStruct{}), want: true},
		{name: "pointer to string", t: reflect.TypeOf(new(string)), want: false},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, goTypeIsJSONCandidate(tt.t))
		})
	}
}

// TestTypesTypeToReflect covers nil, basic types, pointer unwrap, named type,
// and the time.Time named-type fast path.
func (s *GeneratorSuite) TestTypesTypeToReflect() {
	s.Run("nil returns nil", func() {
		s.Nil(typesTypeToReflect(nil))
	})

	basicCases := []struct {
		name string
		in   types.Type
		want reflect.Type
	}{
		{name: "string", in: types.Typ[types.String], want: reflect.TypeOf("")},
		{name: "bool", in: types.Typ[types.Bool], want: reflect.TypeOf(false)},
		{name: "int", in: types.Typ[types.Int], want: reflect.TypeOf(int(0))},
		{name: "int8", in: types.Typ[types.Int8], want: reflect.TypeOf(int8(0))},
		{name: "int16", in: types.Typ[types.Int16], want: reflect.TypeOf(int16(0))},
		{name: "int32", in: types.Typ[types.Int32], want: reflect.TypeOf(int32(0))},
		{name: "int64", in: types.Typ[types.Int64], want: reflect.TypeOf(int64(0))},
		{name: "uint", in: types.Typ[types.Uint], want: reflect.TypeOf(uint(0))},
		{name: "uint8", in: types.Typ[types.Uint8], want: reflect.TypeOf(uint8(0))},
		{name: "uint16", in: types.Typ[types.Uint16], want: reflect.TypeOf(uint16(0))},
		{name: "uint32", in: types.Typ[types.Uint32], want: reflect.TypeOf(uint32(0))},
		{name: "uint64", in: types.Typ[types.Uint64], want: reflect.TypeOf(uint64(0))},
		{name: "float32", in: types.Typ[types.Float32], want: reflect.TypeOf(float32(0))},
		{name: "float64", in: types.Typ[types.Float64], want: reflect.TypeOf(float64(0))},
	}
	for _, tt := range basicCases {
		s.Run(tt.name, func() {
			s.Equal(tt.want, typesTypeToReflect(tt.in))
		})
	}

	s.Run("pointer unwraps to elem", func() {
		pt := types.NewPointer(types.Typ[types.Int])
		s.Equal(reflect.TypeOf(int(0)), typesTypeToReflect(pt))
	})

	s.Run("named non-time falls back to underlying", func() {
		pkg := types.NewPackage("example.com/p", "p")
		named := types.NewNamed(types.NewTypeName(0, pkg, "MyInt", nil), types.Typ[types.Int], nil)
		s.Equal(reflect.TypeOf(int(0)), typesTypeToReflect(named))
	})

	s.Run("named time.Time returns time.Time", func() {
		pkg := types.NewPackage("time", "time")
		named := types.NewNamed(types.NewTypeName(0, pkg, "Time", nil), types.Typ[types.Int], nil)
		s.Equal(reflect.TypeOf(time.Time{}), typesTypeToReflect(named))
	})

	s.Run("unsupported underlying returns nil", func() {
		// A map type has no case in the switch, so it returns nil.
		mt := types.NewMap(types.Typ[types.String], types.Typ[types.Int])
		s.Nil(typesTypeToReflect(mt))
	})
}
