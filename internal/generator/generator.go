package generator

import (
	"bytes"
	"embed"
	"fmt"
	"go/ast"
	"go/format"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/samber/lo"
	"golang.org/x/tools/go/packages"
)

//go:embed schema.tmpl
var schemaTemplate string

var _ embed.FS

// ModelInfo holds parsed struct information.
type ModelInfo struct {
	Name   string
	Fields []FieldInfo
}

// FieldInfo holds parsed struct field information.
type FieldInfo struct {
	Name   string
	Column string
	Index  int
}

// parseTag parses the target attribute from a struct tag (default target is "db").
func parseTag(tag string, targetTagName string) string {
	if tag == "" {
		return ""
	}
	// Strip backticks.
	tag = strings.Trim(tag, "`")

	// A simple parse that looks for targetTagName:"xxx".
	prefix := targetTagName + ":"
	for p := range strings.FieldsSeq(tag) {
		if val, ok := strings.CutPrefix(p, prefix); ok {
			val = strings.Trim(val, `"`)
			return val
		}
	}
	return ""
}

// ParseModels parses Go files under the given directory and finds structs that implement entity.Entity.
// In v1 it filters to exported structs and then applies a strict interface check with a fallback method-name check.
func ParseModels(dir string, tagName string) ([]ModelInfo, string, error) {
	cfg := &packages.Config{
		Mode:  packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:   dir,
		Tests: false, // Ignore test files.
	}

	pkgs, err := packages.Load(cfg, ".")
	if err != nil {
		return nil, "", fmt.Errorf("packages.Load failed: %w", err)
	}

	if packages.PrintErrors(pkgs) > 0 {
		return nil, "", fmt.Errorf("packages contains errors")
	}

	if len(pkgs) == 0 {
		return nil, "", fmt.Errorf("no packages found in %s", dir)
	}

	pkg := pkgs[0] // We typically only parse the main package under the target directory.
	pkgName := pkg.Name

	// Strict check: whether the type implements entity.Entity.
	var modelInterface *types.Interface
	entityPkgPath := "github.com/kcmvp/goat/entity"

	// 1) Try to locate Entity in imported packages.
	for _, importedPkg := range pkg.Imports {
		if importedPkg.PkgPath == entityPkgPath {
			obj := importedPkg.Types.Scope().Lookup("Entity")
			if obj != nil {
				if iface, ok := obj.Type().Underlying().(*types.Interface); ok {
					modelInterface = iface
					break
				}
			}
		}
	}

	// 2) If not found and the current package is the target package, lookup from current scope.
	if modelInterface == nil && pkg.PkgPath == entityPkgPath {
		obj := pkg.Types.Scope().Lookup("Entity")
		if obj != nil {
			if iface, ok := obj.Type().Underlying().(*types.Interface); ok {
				modelInterface = iface
			}
		}
	}

	var models []ModelInfo

	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			// Find type declarations.
			typeSpec, ok := n.(*ast.TypeSpec)
			if !ok || !typeSpec.Name.IsExported() {
				return true
			}

			// Must be a struct.
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				return true
			}

			// Strict check: whether it implements entity.Entity.
			// Fallback: if types.Implements fails (e.g. due to incomplete import graph in some test fixtures),
			// we fall back to a method-name check on "TableName".

			obj := pkg.TypesInfo.Defs[typeSpec.Name]
			if obj != nil {
				t := obj.Type()
				ptrType := types.NewPointer(t)

				hasMethod := false
				if modelInterface != nil {
					if types.Implements(t, modelInterface) || types.Implements(ptrType, modelInterface) {
						hasMethod = true
					}
				}

				// Fallback: if the struct has a "TableName" method, treat it as Entity.
				// go/packages may not build a complete import graph for certain partial test directories.
				if !hasMethod {
					mset := types.NewMethodSet(t)
					pmset := types.NewMethodSet(ptrType)
					for method := range mset.Methods() {
						if method.Obj().Name() == "TableName" {
							hasMethod = true
						}
					}
					for method := range pmset.Methods() {
						if method.Obj().Name() == "TableName" {
							hasMethod = true
						}
					}
				}

				if !hasMethod {
					return true // Not an entity, skip.
				}
			}

			model := ModelInfo{
				Name: typeSpec.Name.Name,
			}

			fieldIndex := 0
			for _, field := range structType.Fields.List {
				// Ignore unexported fields and anonymous embedding.
				if len(field.Names) == 0 || !field.Names[0].IsExported() {
					fieldIndex++
					continue
				}

				fieldName := field.Names[0].Name
				columnName := ""

				// Try parsing from tag.
				if field.Tag != nil {
					columnName = parseTag(field.Tag.Value, tagName)
				}

				// If the tag does not specify the target attribute, use snake_case as default.
				if columnName == "" {
					columnName = lo.SnakeCase(fieldName)
				}

				model.Fields = append(model.Fields, FieldInfo{
					Name:   fieldName,
					Column: columnName,
					Index:  fieldIndex,
				})
				fieldIndex++
			}

			// Only collect structs that actually have fields.
			if len(model.Fields) > 0 {
				models = append(models, model)
			}

			return true
		})
	}

	return models, pkgName, nil
}

type TemplateData struct {
	PkgName string
	Models  []ModelInfo
}

// GenerateSchema generates code based on the parsed models.
func GenerateSchema(dir string, pkgName string, models []ModelInfo) error {
	tmpl, err := template.New("schema").Parse(schemaTemplate)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	data := TemplateData{
		PkgName: pkgName,
		Models:  models,
	}

	if execErr := tmpl.Execute(&buf, data); execErr != nil {
		return execErr
	}

	// Format generated code (equivalent to gofmt).
	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		// If formatting fails, still write the raw output for easier debugging.
		outPath := filepath.Join(dir, "strsql_gen.go")
		_ = os.WriteFile(outPath, buf.Bytes(), 0644)
		return fmt.Errorf("failed to format generated code: %w", err)
	}

	outPath := filepath.Join(dir, "strsql_gen.go")
	return os.WriteFile(outPath, formatted, 0644)
}
