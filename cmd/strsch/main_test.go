package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func projectRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	require.NoError(t, err)
	dir := wd
	for i := 0; i < 10; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatalf("cannot locate go.mod from %s", wd)
	return ""
}

// runStrsch executes the root command with the given args in-process.
// It captures stdout and returns it. stderr (log output) is discarded.
func runStrsch(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runStrschRaw(t, args...)
	require.NoError(t, err, "strsch %v failed", args)
	return out
}

// runStrschRaw is like runStrsch but returns the execution error instead of
// failing the test, so callers can assert on error paths.
func runStrschRaw(t *testing.T, args ...string) (string, error) {
	t.Helper()
	// Reset package-level flag vars so they don't leak between tests.
	dialect = "mysql"
	outPath = ""
	extraSQL = ""
	ssot1Only = false

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	// Capture log output (stderr) to avoid polluting test output.
	oldStderr := os.Stderr
	devNull, err := os.Open(os.DevNull)
	require.NoError(t, err)
	os.Stderr = devNull

	rootCmd.SetArgs(args)
	execErr := rootCmd.Execute()

	// Restore stdout/stderr.
	_ = w.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr
	_ = devNull.Close()

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()

	return buf.String(), execErr
}

func TestCLIGen(t *testing.T) {
	root := projectRoot(t)
	dir := t.TempDir()

	goMod := "module testmodels\n\ngo 1.27\n\nrequire github.com/kcmvp/goat v0.0.0\n\nreplace github.com/kcmvp/goat => " + root + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644))

	entitySrc, err := os.ReadFile(filepath.Join(root, "testdata", "models", "entity.go"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "entity.go"), entitySrc, 0644))

	runStrsch(t, "gen", dir)

	_, err = os.Stat(filepath.Join(dir, "strsch_gen.go"))
	require.NoError(t, err, "strsch_gen.go should be generated")

	content, err := os.ReadFile(filepath.Join(dir, "strsch_gen.go"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "ProductSchema")
	assert.Contains(t, string(content), "OrderSchema")
}

func TestCLISchemaDumpStdout(t *testing.T) {
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")

	for _, dialect := range []string{"mysql", "postgres", "sqlite"} {
		t.Run(dialect, func(t *testing.T) {
			out := runStrsch(t, "schema", "dump", "--dialect", dialect, modelsDir)
			assert.Contains(t, out, "CREATE TABLE")
		})
	}
}

func TestCLISchemaDumpToFile(t *testing.T) {
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")
	outPath := filepath.Join(t.TempDir(), "schema.sql")

	runStrsch(t, "schema", "dump", "--dialect", "mysql", "--out", outPath, modelsDir)

	data, err := os.ReadFile(outPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), "CREATE TABLE")
}

func TestCLISchemaDumpWithExtraSQL(t *testing.T) {
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")
	extraSQL := filepath.Join(root, "testdata", "business_extra_test.sql")

	out := runStrsch(t, "schema", "dump", "--dialect", "mysql", "--extra-sql", extraSQL, modelsDir)
	assert.Contains(t, out, "SSOT 2")
	assert.Contains(t, out, "Business Extra DDL")
}

func TestCLISchemaDumpSSOT1Only(t *testing.T) {
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")
	extraSQL := filepath.Join(root, "testdata", "business_extra_test.sql")

	out := runStrsch(t, "schema", "dump", "--dialect", "mysql", "--extra-sql", extraSQL, "--ssot1-only", modelsDir)
	assert.NotContains(t, out, "SSOT 2")
}

func TestCLISchemaDumpDefaultDir(t *testing.T) {
	// No dir arg → defaults to "." — run from the models dir.
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")

	oldWd, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(modelsDir))
	defer func() { _ = os.Chdir(oldWd) }()

	out := runStrsch(t, "schema", "dump", "--dialect", "mysql")
	assert.Contains(t, out, "CREATE TABLE")
}

func TestCLIRootHelp(t *testing.T) {
	out := runStrsch(t, "--help")
	assert.True(t, strings.Contains(out, "strsch") || strings.Contains(out, "gen"))
}

// TestCLISchemaDumpUnknownDialect exercises the unknown -dialect error path.
func TestCLISchemaDumpUnknownDialect(t *testing.T) {
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")

	_, err := runStrschRaw(t, "schema", "dump", "--dialect", "oracle", modelsDir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown -dialect")
}

// TestCLISchemaDumpParseError exercises the ParseModels error path by pointing
// at a directory that does not exist.
func TestCLISchemaDumpParseError(t *testing.T) {
	_, err := runStrschRaw(t, "schema", "dump", "--dialect", "mysql", "/nonexistent/dir/for/strsch/test")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse failed")
}

// TestCLIGenParseError exercises the gen command ParseModels error path.
func TestCLIGenParseError(t *testing.T) {
	_, err := runStrschRaw(t, "gen", "/nonexistent/dir/for/strsch/test")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse failed")
}

// TestCLISchemaDumpNoModels exercises the "no Entity models found" path by
// pointing at a directory that contains a Go package but no entity structs.
func TestCLISchemaDumpNoModels(t *testing.T) {
	root := projectRoot(t)
	dir := t.TempDir()

	goMod := "module testmodels\n\ngo 1.27\n\nrequire github.com/kcmvp/goat v0.0.0\n\nreplace github.com/kcmvp/goat => " + root + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plain.go"), []byte("package testmodels\n\ntype Plain struct{ Name string }\n"), 0644))

	_, err := runStrschRaw(t, "schema", "dump", "--dialect", "mysql", dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no Entity models found")
}

// TestCLIGenNoModels exercises the gen command "no suitable models" path
// (non-fatal: logs and returns nil).
func TestCLIGenNoModels(t *testing.T) {
	root := projectRoot(t)
	dir := t.TempDir()

	goMod := "module testmodels\n\ngo 1.27\n\nrequire github.com/kcmvp/goat v0.0.0\n\nreplace github.com/kcmvp/goat => " + root + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plain.go"), []byte("package testmodels\n\ntype Plain struct{ Name string }\n"), 0644))

	out, err := runStrschRaw(t, "gen", dir)
	require.NoError(t, err)
	_ = out
	// No strsch_gen.go should be produced.
	_, statErr := os.Stat(filepath.Join(dir, "strsch_gen.go"))
	assert.True(t, os.IsNotExist(statErr), "strsch_gen.go should not be generated for empty dir")
}

// TestCLISchemaDumpMissingExtraSQL exercises the read -extra-sql error path.
func TestCLISchemaDumpMissingExtraSQL(t *testing.T) {
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")

	_, err := runStrschRaw(t, "schema", "dump", "--dialect", "mysql",
		"--extra-sql", filepath.Join(t.TempDir(), "does_not_exist.sql"), modelsDir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to read -extra-sql")
}

// TestCLISchemaDumpUnwritableOut exercises the write-file error path by pointing
// -out at a path whose parent is a regular file (MkdirAll on a file fails).
func TestCLISchemaDumpUnwritableOut(t *testing.T) {
	root := projectRoot(t)
	modelsDir := filepath.Join(root, "testdata", "models")

	// Create a regular file, then try to use it as a directory component.
	blocker := filepath.Join(t.TempDir(), "blocker")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0644))
	badOut := filepath.Join(blocker, "schema.sql")

	_, err := runStrschRaw(t, "schema", "dump", "--dialect", "mysql", "--out", badOut, modelsDir)
	require.Error(t, err)
}

// TestMainFunc exercises the main() entry point with --help so Execute returns
// nil and main returns cleanly.
func TestMainFunc(t *testing.T) {
	oldArgs := os.Args
	os.Args = []string{"strsch", "--help"}
	defer func() { os.Args = oldArgs }()

	// Ensure cobra uses os.Args rather than stale SetArgs state.
	rootCmd.SetArgs(nil)

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	oldStderr := os.Stderr
	devNull, err := os.Open(os.DevNull)
	require.NoError(t, err)
	os.Stderr = devNull

	main()

	_ = w.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr
	_ = devNull.Close()

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()

	assert.True(t, strings.Contains(buf.String(), "strsch") || strings.Contains(buf.String(), "gen"))
}
