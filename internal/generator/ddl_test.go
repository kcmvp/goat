package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

type DDLSsuite struct {
	suite.Suite
}

func TestDDLSsuite(t *testing.T) {
	suite.Run(t, new(DDLSsuite))
}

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
	fmt.Fprintf(&sb, "-- Source: %s\n", extraRelPath)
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
	fmt.Fprintf(&diff, "rendered DDL differs from golden %s (got %d lines, want %d lines):\n",
		goldenRelPath, len(gotLines), len(wantLines))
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
		fmt.Fprintf(&diff, "%s L%03d | GOT  %s\n", marker, i+1, g)
		if g != w {
			fmt.Fprintf(&diff, "    L%03d | WANT %s\n", i+1, w)
		}
	}
	t.Fatal(diff.String())
}

func (s *DDLSsuite) TestRenderSchemaDDL() {
	tests := []struct {
		name    string
		dialect string
		golden  string
		extra   string
	}{
		{name: "mysql", dialect: "mysql", golden: filepath.Join("testdata", "golden", "mysql.sql")},
		{name: "postgres", dialect: "postgres", golden: filepath.Join("testdata", "golden", "postgres.sql")},
		{name: "sqlite", dialect: "sqlite", golden: filepath.Join("testdata", "golden", "sqlite.sql")},
		{name: "mysql_with_extra", dialect: "mysql", golden: filepath.Join("testdata", "golden", "mysql_with_extra.sql"), extra: "./testdata/business_extra_test.sql"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			models := loadModels(s.T())
			got, err := RenderSchemaDDL(models, tt.dialect)
			s.Require().NoError(err, "RenderSchemaDDL(%s)", tt.dialect)
			if tt.extra != "" {
				got = mergeExtraSSOT(s.T(), got, tt.extra)
			}
			assertEqualGolden(s.T(), got, tt.golden)
		})
	}
}

// TestDefaultColType exercises every branch of defaultColType's type/dialect switch.
func (s *DDLSsuite) TestDefaultColType() {
	type customStruct struct{ X int }
	tests := []struct {
		name     string
		goType   reflect.Type
		mysql    string
		postgres string
		sqlite   string
	}{
		{name: "nil", goType: nil, mysql: "TEXT", postgres: "TEXT", sqlite: "TEXT"},
		{name: "string", goType: reflect.TypeOf(""), mysql: "VARCHAR(255)", postgres: "VARCHAR(255)", sqlite: "TEXT"},
		{name: "bool", goType: reflect.TypeOf(false), mysql: "TINYINT(1)", postgres: "BOOLEAN", sqlite: "INTEGER"},
		{name: "int", goType: reflect.TypeOf(0), mysql: "BIGINT", postgres: "BIGINT", sqlite: "INTEGER"},
		{name: "int8", goType: reflect.TypeOf(int8(0)), mysql: "TINYINT", postgres: "SMALLINT", sqlite: "INTEGER"},
		{name: "int16", goType: reflect.TypeOf(int16(0)), mysql: "SMALLINT", postgres: "SMALLINT", sqlite: "INTEGER"},
		{name: "int32", goType: reflect.TypeOf(int32(0)), mysql: "INT", postgres: "INTEGER", sqlite: "INTEGER"},
		{name: "int64", goType: reflect.TypeOf(int64(0)), mysql: "BIGINT", postgres: "BIGINT", sqlite: "INTEGER"},
		{name: "uint", goType: reflect.TypeOf(uint(0)), mysql: "BIGINT UNSIGNED", postgres: "BIGINT", sqlite: "BIGINT"},
		{name: "uint8", goType: reflect.TypeOf(uint8(0)), mysql: "TINYINT UNSIGNED", postgres: "SMALLINT", sqlite: "INTEGER"},
		{name: "uint16", goType: reflect.TypeOf(uint16(0)), mysql: "SMALLINT UNSIGNED", postgres: "INTEGER", sqlite: "INTEGER"},
		{name: "uint32", goType: reflect.TypeOf(uint32(0)), mysql: "INT UNSIGNED", postgres: "BIGINT", sqlite: "BIGINT"},
		{name: "uint64", goType: reflect.TypeOf(uint64(0)), mysql: "BIGINT UNSIGNED", postgres: "NUMERIC(20)", sqlite: "INTEGER"},
		{name: "float32", goType: reflect.TypeOf(float32(0)), mysql: "FLOAT", postgres: "REAL", sqlite: "REAL"},
		{name: "float64", goType: reflect.TypeOf(float64(0)), mysql: "DOUBLE", postgres: "DOUBLE PRECISION", sqlite: "REAL"},
		{name: "time.Time", goType: reflect.TypeOf(time.Time{}), mysql: "DATETIME(3)", postgres: "TIMESTAMPTZ", sqlite: "TEXT"},
		{name: "[]byte", goType: reflect.TypeOf([]byte{}), mysql: "LONGBLOB", postgres: "BYTEA", sqlite: "BLOB"},
		{name: "[]int (non-byte slice)", goType: reflect.TypeOf([]int{}), mysql: "TEXT", postgres: "TEXT", sqlite: "TEXT"},
		{name: "struct", goType: reflect.TypeOf(customStruct{}), mysql: "TEXT", postgres: "TEXT", sqlite: "TEXT"},
		{name: "map", goType: reflect.TypeOf(map[string]int{}), mysql: "TEXT", postgres: "TEXT", sqlite: "TEXT"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.mysql, defaultColType(tt.goType, "mysql"), "mysql")
			s.Equal(tt.postgres, defaultColType(tt.goType, "postgres"), "postgres")
			s.Equal(tt.sqlite, defaultColType(tt.goType, "sqlite"), "sqlite")
		})
	}
}

func (s *DDLSsuite) TestDefaultForMissingGoType() {
	s.Equal("TEXT", defaultForMissingGoType("mysql"))
	s.Equal("TEXT", defaultForMissingGoType("postgres"))
	s.Equal("TEXT", defaultForMissingGoType("sqlite"))
	s.Equal("TEXT", defaultForMissingGoType("oracle"))
}

func (s *DDLSsuite) TestQuoteSQLString() {
	tests := []struct {
		name  string
		in    string
		quote rune
		want  string
	}{
		{name: "plain double", in: "hello", quote: '"', want: `"hello"`},
		{name: "plain backtick", in: "hello", quote: '`', want: "`hello`"},
		{name: "interior double quotes", in: `say "hi"`, quote: '"', want: `"say ""hi"""`},
		{name: "interior backticks", in: "a`b", quote: '`', want: "`a``b`"},
		{name: "empty", in: "", quote: '"', want: `""`},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, quoteSQLString(tt.in, tt.quote))
		})
	}
}
