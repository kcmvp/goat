package generator

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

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

func TestGenerateSchemaUsesSharedEntityTypeCache(t *testing.T) {
	dir := t.TempDir()

	err := GenerateSchema(dir, "models", []ModelInfo{
		{
			Name: "Product",
			Fields: []FieldInfo{
				{Name: "ID", Column: "id", Index: 0},
				{Name: "Price", Column: "price", Index: 1},
			},
		},
	})
	if err != nil {
		t.Fatalf("GenerateSchema() error = %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "strsql_gen.go"))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	content := string(got)
	if strings.Count(content, "reflect.TypeOf(*new(Product))") > 1 {
		t.Fatalf("generated code still repeats Product reflect.Type lookup:\n%s", content)
	}
	if !strings.Contains(content, `var _ProductType = typeOf[Product]()`) {
		t.Fatalf("generated code missing shared Product type cache:\n%s", content)
	}
	if strings.Contains(content, `.Field(`) {
		t.Fatalf("generated code still uses index-based field lookup:\n%s", content)
	}
	if !strings.Contains(content, `fieldType(_ProductType, "ID")`) {
		t.Fatalf("generated code missing name-based field type lookup for Product.ID:\n%s", content)
	}
	if !strings.Contains(content, `fieldType(_ProductType, "Price")`) {
		t.Fatalf("generated code missing name-based field type lookup for Product.Price:\n%s", content)
	}
}

func TestGenerateSchema_WithDDLDefaults(t *testing.T) {
	root := projectRootForTest(t)
	modelsDir := filepath.Join(root, "testdata", "models")
	models, pkgName, err := ParseModels(modelsDir)
	if err != nil {
		t.Fatalf("ParseModels(%s) error = %v", modelsDir, err)
	}
	if len(models) != 3 {
		t.Fatalf("ParseModels returned %d models, want 3 (Product/Order/OrderItem)", len(models))
	}

	dir := t.TempDir()
	if err := GenerateSchema(dir, pkgName, models); err != nil {
		t.Fatalf("GenerateSchema() error = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "strsql_gen.go"))
	if err != nil {
		t.Fatalf("ReadFile strsql_gen.go error = %v", err)
	}
	content := string(got)

	assertContainsAll(t, content,
		`var _strsqlGenValidatorSentinel = validator.FieldConstraints{}`,
		`dsl.RegisterAttributeMeta[Product](`,
		`dsl.RegisterAttributeMeta[Order](`,
		`dsl.RegisterAttributeMeta[OrderItem](`,
		`_strsqlGenProvider["Product|Name"] = validator.FieldConstraints{Required: true}`,
		`_strsqlGenProvider["Order|CustomerID"] = validator.FieldConstraints{Required: true}`,
		`_strsqlGenProvider["OrderItem|Quantity"] = validator.FieldConstraints{Required: true}`,
		`validator.SetGlobalConstraintProvider(_strsqlGenProvider)`,
	)

	totalRequired := strings.Count(content, `Required: true`)
	if totalRequired != 14 {
		t.Fatalf("Expected 14 Required:true entries (Product=4, Order=5, OrderItem=5), got %d", totalRequired)
	}

	uniqueMeta := countOccurrences(content, `dsl.RegisterAttributeMeta[`)
	if uniqueMeta != 3 {
		t.Fatalf("Expected 3 RegisterAttributeMeta calls (1 PK per entity), got %d", uniqueMeta)
	}
	pkMetaCount := countOccurrences(content, `dsl.AttributeMeta{IsPrimaryKey: true}`)
	if pkMetaCount != 3 {
		t.Fatalf("Expected 3 AttributeMeta{IsPrimaryKey: true} literals, got %d", pkMetaCount)
	}

	// Guard against accidental generator → dsl/web/sqlx import (cyclic dep).
	// Only validator/dsl should appear as imports from goat core packages.
	for _, bad := range []string{`"github.com/kcmvp/goat/sqlx"`, `"github.com/kcmvp/goat/web"`, `"github.com/kcmvp/goat/entity"`, `"github.com/kcmvp/goat/persistent"`, `"github.com/kcmvp/goat/cmd`} {
		if strings.Contains(content, bad) {
			t.Fatalf("Generated code must NOT import %s (cyclic-depend risk)\n%s", bad, content)
		}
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
