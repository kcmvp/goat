package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func projectRoot(t *testing.T) string {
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

func loadModels(t *testing.T) []ModelInfo {
	t.Helper()
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")
	models, _, err := ParseModels(modelsDir)
	if err != nil {
		t.Fatalf("ParseModels(%s) error = %v", modelsDir, err)
	}
	if len(models) == 0 {
		t.Fatalf("ParseModels returned 0 models from %s", modelsDir)
	}
	return models
}

func mergeExtraSSOT(t *testing.T, ssot1, extraRelPath string) string {
	t.Helper()
	root := projectRoot(t)
	readPath := strings.TrimPrefix(extraRelPath, "./")
	data, err := os.ReadFile(filepath.Join(root, readPath))
	if err != nil {
		t.Fatalf("ReadFile extra SQL %s (resolved %s) error = %v", extraRelPath, readPath, err)
	}
	var sb strings.Builder
	sb.WriteString(ssot1)
	sb.WriteString("\n\n-- ============================================================\n")
	sb.WriteString("-- SSOT 2: Business Extra DDL (User-maintained, DO NOT EDIT by tool)\n")
	sb.WriteString(fmt.Sprintf("-- Source: %s\n", extraRelPath))
	sb.WriteString("-- ============================================================\n")
	sb.WriteString(strings.TrimRight(string(data), "\n"))
	sb.WriteString("\n")
	return sb.String()
}

func assertEqualGolden(t *testing.T, got, goldenRelPath string) {
	t.Helper()
	root := projectRoot(t)
	wantBytes, err := os.ReadFile(filepath.Join(root, goldenRelPath))
	if err != nil {
		t.Fatalf("ReadFile golden %s error = %v", goldenRelPath, err)
	}
	want := string(wantBytes)
	if got == want {
		return
	}
	gotLines := strings.Split(got, "\n")
	wantLines := strings.Split(want, "\n")
	max := len(gotLines)
	if len(wantLines) > max {
		max = len(wantLines)
	}
	var diff strings.Builder
	diff.WriteString(fmt.Sprintf("rendered DDL differs from golden %s (got %d lines, want %d lines):\n",
		goldenRelPath, len(gotLines), len(wantLines)))
	for i := 0; i < max; i++ {
		var g, w string
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		marker := " "
		if g != w {
			marker = "*"
		}
		diff.WriteString(fmt.Sprintf("%s L%03d | GOT  %s\n", marker, i+1, g))
		if g != w {
			diff.WriteString(fmt.Sprintf("    L%03d | WANT %s\n", i+1, w))
		}
	}
	t.Fatal(diff.String())
}

func TestRenderSchemaDDL_MySQL(t *testing.T) {
	models := loadModels(t)
	got, err := RenderSchemaDDL(models, "mysql")
	if err != nil {
		t.Fatalf("RenderSchemaDDL(mysql) error = %v", err)
	}
	assertEqualGolden(t, got, filepath.Join("testdata", "golden", "mysql.sql"))
}

func TestRenderSchemaDDL_Postgres(t *testing.T) {
	models := loadModels(t)
	got, err := RenderSchemaDDL(models, "postgres")
	if err != nil {
		t.Fatalf("RenderSchemaDDL(postgres) error = %v", err)
	}
	assertEqualGolden(t, got, filepath.Join("testdata", "golden", "postgres.sql"))
}

func TestRenderSchemaDDL_SQLite(t *testing.T) {
	models := loadModels(t)
	got, err := RenderSchemaDDL(models, "sqlite")
	if err != nil {
		t.Fatalf("RenderSchemaDDL(sqlite) error = %v", err)
	}
	assertEqualGolden(t, got, filepath.Join("testdata", "golden", "sqlite.sql"))
}

func TestRenderSchemaDDL_MySQL_WithExtra(t *testing.T) {
	models := loadModels(t)
	ssot1, err := RenderSchemaDDL(models, "mysql")
	if err != nil {
		t.Fatalf("RenderSchemaDDL(mysql) error = %v", err)
	}
	got := mergeExtraSSOT(t, ssot1, "./testdata/business_extra_test.sql")
	assertEqualGolden(t, got, filepath.Join("testdata", "golden", "mysql_with_extra.sql"))
}
