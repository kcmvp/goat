package generator

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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

	got, err := os.ReadFile(filepath.Join(dir, "strsql_gen.go"))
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
	got, err := os.ReadFile(filepath.Join(dir, "strsql_gen.go"))
	s.Require().NoError(err, "ReadFile strsql_gen.go")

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
				`var _strsqlGenValidatorSentinel = validator.FieldConstraints{}`,
				`dsl.RegisterAttributeMeta[Product](`,
				`dsl.RegisterAttributeMeta[Order](`,
				`dsl.RegisterAttributeMeta[OrderItem](`,
				`_strsqlGenProvider["Product|Name"] = validator.FieldConstraints{Required: true}`,
				`_strsqlGenProvider["Order|CustomerID"] = validator.FieldConstraints{Required: true}`,
				`_strsqlGenProvider["OrderItem|Quantity"] = validator.FieldConstraints{Required: true}`,
				`validator.SetGlobalConstraintProvider(_strsqlGenProvider)`,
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
			t.Fatalf("generated strsql_gen.go missing expected fragment: %s\n--- content tail ---\n%s", n, tail(content, 1500))
		}
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
