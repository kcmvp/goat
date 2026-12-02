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
	"reflect"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/kcmvp/goat/validator"
	"github.com/samber/lo"
	"golang.org/x/tools/go/packages"
)

// AttributeMeta mirrors dsl.AttributeMeta (4-field minimal set, C-5-2).
// Kept as a self-contained copy here to avoid generator depending on the dsl package.
type AttributeMeta struct {
	IsPrimaryKey bool
	IsUnique     bool
	IsJSON       bool
	IsBLOB       bool
}

// ModelInfo holds parsed struct information.
type ModelInfo struct {
	Name      string
	TableName string
	Fields    []FieldInfo
}

// FieldInfo holds parsed struct field information.
// GoType / Constraints / Meta / Comment / DDLIndex are primarily used by `strsch schema dump`;
// `strsch gen` only reads Name / Column / Index.
type FieldInfo struct {
	Name             string
	Column           string
	Index            int
	GoType           reflect.Type
	Comment          string
	Constraints      validator.FieldConstraints
	Meta             AttributeMeta
	DDLIndex         bool
	ExplicitNullable bool // true when user explicitly wrote ddl:"nullable" (NOT NULL → NULL override).
}

// ParseModels parses Go files under the given directory and finds structs that implement entity.Entity.
// Tag contract (fixed, not configurable): db / ddl / comment (see README.md §1).
// Default rules (README.md §2) are applied to each model after tag parsing: explicit user intent
// (db/ddl/comment tags) always wins over defaults.
func ParseModels(dir string) ([]ModelInfo, string, error) {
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

			tableName := ""
			if obj != nil {
				tableName = resolveTableName(pkg, obj.Type())
			}
			if tableName == "" {
				tableName = lo.SnakeCase(typeSpec.Name.Name)
			}

			model := ModelInfo{
				Name:      typeSpec.Name.Name,
				TableName: tableName,
			}

			fieldIndex := 0
			for _, field := range structType.Fields.List {
				if len(field.Names) == 0 || !field.Names[0].IsExported() {
					fieldIndex++
					continue
				}

				fieldName := field.Names[0].Name
				columnName := ""
				var goType reflect.Type

				if pkg.TypesInfo != nil && field.Names[0].Obj != nil {
					if def, ok := pkg.TypesInfo.Defs[field.Names[0]]; ok && def != nil {
						goType = typesTypeToReflect(def.Type())
					}
				}

				var tagValue string
				if field.Tag != nil {
					tagValue = strings.Trim(field.Tag.Value, "`")
					columnName = parseTag(tagValue, "db")
				}

				// Note: columnName is deliberately NOT derived toSnakeCase here.
				// Default rule ★0 is applied inside applyDefaultsToModel pass below so that
				// explicit db:"..." tags always win, and the toSnakeCase conversion is
				// centralized in one place.

				constraints := validator.FieldConstraints{}
				meta := AttributeMeta{}
				comment := ""
				isIndex := false
				nullableExplicit := false
				if tagValue != "" {
					isIndex, nullableExplicit = parseDDLTag(parseTag(tagValue, "ddl"), &meta, &constraints)
					comment = parseTag(tagValue, "comment")
				}

				model.Fields = append(model.Fields, FieldInfo{
					Name:             fieldName,
					Column:           columnName,
					Index:            fieldIndex,
					GoType:           goType,
					Comment:          comment,
					Constraints:      constraints,
					Meta:             meta,
					DDLIndex:         isIndex,
					ExplicitNullable: nullableExplicit,
				})
				fieldIndex++
			}

			// Only collect structs that actually have fields.
			if len(model.Fields) > 0 {
				applyDefaultsToModel(&model)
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
		outPath := filepath.Join(dir, "strsch_gen.go")
		_ = os.WriteFile(outPath, buf.Bytes(), 0644)
		return fmt.Errorf("failed to format generated code: %w", err)
	}

	outPath := filepath.Join(dir, "strsch_gen.go")
	return os.WriteFile(outPath, formatted, 0644)
}

// Unexported helpers.

//go:embed schema.tmpl
var schemaTemplate string

var _ embed.FS

// parseTag parses the target attribute from a struct tag value.
// tag is the full tag string (with or without surrounding backticks).
// targetTagName is one of "db", "ddl", "comment".
func parseTag(tag string, targetTagName string) string {
	if tag == "" {
		return ""
	}
	tag = strings.Trim(tag, "`")

	prefix := targetTagName + ":"
	for p := range strings.FieldsSeq(tag) {
		if val, ok := strings.CutPrefix(p, prefix); ok {
			val = strings.Trim(val, `"`)
			return val
		}
	}
	return ""
}

// splitDDLTokens splits a ddl tag value on commas that are NOT inside parentheses,
// so that decimal(10,2) stays as a single token instead of being torn apart.
func splitDDLTokens(s string) []string {
	var tokens []string
	depth := 0
	var cur strings.Builder
	for _, r := range s {
		switch r {
		case '(':
			depth++
			cur.WriteRune(r)
		case ')':
			depth--
			cur.WriteRune(r)
		case ',':
			if depth == 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			} else {
				cur.WriteRune(r)
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

// parseDDLTag parses the comma-separated list from `ddl:"..."` tag.
// Pure structural DDL semantics only (8 options minimal set), per README.md §1.2.
// Automatically derives FieldConstraints (MaxLength/Precision/Scale) + AttributeMeta.
//
// Unknown tokens are silently ignored (fail-soft, no panic).
//
// 🚨 IMPORTANT / DISTINCTION vs defaults:
//
//	parseDDLTag deliberately does NOT set Required. This allows applyDefaultsToModel
//	to distinguish the three cases correctly:
//	  1. Field has an explicit ddl:"nullable" → Required = false (structural NOT NULL off).
//	  2. Field has NO ddl tag at all (ddl == "") → Required = NOT SET by this function;
//	     applyDefaultsToModel rule 2 fills it as NOT NULL (best practice default).
//	  3. Field has some ddl options (e.g. ddl:"pk,varchar(32)") but no "nullable" →
//	     applyDefaultsToModel rule 2 fills Required = true (NOT NULL).
//
//	Any field explicitly written ddl:"nullable" marks the field as NULL in SQL and L1
//	validation Required = false.
func parseDDLTag(ddl string, meta *AttributeMeta, constraints *validator.FieldConstraints) (isIndex bool, nullableExplicit bool) {
	if ddl == "" {
		return false, false
	}
	tokens := splitDDLTokens(ddl)

	for _, raw := range tokens {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		low := strings.ToLower(tok)

		switch low {
		case "pk":
			meta.IsPrimaryKey = true
		case "unique":
			meta.IsUnique = true
		case "nullable":
			nullableExplicit = true
		case "json":
			meta.IsJSON = true
		case "blob":
			meta.IsBLOB = true
		case "index":
			isIndex = true
		default:
			switch {
			case strings.HasPrefix(low, "varchar(") && strings.HasSuffix(low, ")"):
				inner := low[len("varchar(") : len(low)-1]
				if n, err := strconv.Atoi(strings.TrimSpace(inner)); err == nil && n > 0 {
					constraints.MaxLength = n
				}
			case strings.HasPrefix(low, "decimal(") && strings.HasSuffix(low, ")"):
				inner := low[len("decimal(") : len(low)-1]
				parts := strings.Split(inner, ",")
				if len(parts) == 2 {
					p, errP := strconv.Atoi(strings.TrimSpace(parts[0]))
					s, errS := strconv.Atoi(strings.TrimSpace(parts[1]))
					if errP == nil && errS == nil && p > 0 && s >= 0 && p >= s {
						constraints.Precision = p
						constraints.Scale = s
					}
				}
			}
		}
	}

	return isIndex, nullableExplicit
}

// resolveTableName resolves the TableName() return value for the given type via the types info.
func resolveTableName(pkg *packages.Package, t types.Type) string {
	mset := types.NewMethodSet(t)
	pmset := types.NewMethodSet(types.NewPointer(t))
	var fn *types.Func
	for i := 0; i < mset.Len(); i++ {
		sel := mset.At(i)
		if sel.Obj().Name() == "TableName" {
			fn = sel.Obj().(*types.Func)
			break
		}
	}
	if fn == nil {
		for i := 0; i < pmset.Len(); i++ {
			sel := pmset.At(i)
			if sel.Obj().Name() == "TableName" {
				fn = sel.Obj().(*types.Func)
				break
			}
		}
	}
	if fn == nil {
		return ""
	}
	sig := fn.Type().(*types.Signature)
	if sig.Results().Len() != 1 {
		return ""
	}
	resType := sig.Results().At(0).Type()
	if basic, ok := resType.Underlying().(*types.Basic); !ok || basic.Kind() != types.String {
		return ""
	}

	// Try to find the actual return constant via AST search.
	// We must match the FuncDecl receiver type to the input `t`, otherwise
	// Order.TableName() returns Product's "products" because the first match wins.
	var targetTypeName string
	if ptr, ok := t.(*types.Pointer); ok {
		targetTypeName = ptr.Elem().String()
	} else {
		targetTypeName = t.String()
	}

	for _, file := range pkg.Syntax {
		var found string
		ast.Inspect(file, func(n ast.Node) bool {
			if found != "" {
				return false
			}
			fd, ok := n.(*ast.FuncDecl)
			if !ok {
				return true
			}
			if fd.Name.Name != "TableName" {
				return true
			}
			if fd.Recv == nil || len(fd.Recv.List) == 0 {
				return true
			}

			recvTypeExpr := fd.Recv.List[0].Type
			if star, ok := recvTypeExpr.(*ast.StarExpr); ok {
				recvTypeExpr = star.X
			}
			ident, ok := recvTypeExpr.(*ast.Ident)
			if !ok {
				return true
			}
			var recvTypeName string
			if obj := pkg.TypesInfo.ObjectOf(ident); obj != nil {
				recvTypeName = obj.Type().String()
			} else {
				recvTypeName = ident.Name
			}
			if recvTypeName != targetTypeName {
				return true
			}

			if fd.Body == nil || len(fd.Body.List) < 1 {
				return false
			}
			ret, ok := fd.Body.List[0].(*ast.ReturnStmt)
			if !ok || len(ret.Results) != 1 {
				return false
			}
			bl, ok := ret.Results[0].(*ast.BasicLit)
			if !ok || bl.Kind.String() != "STRING" {
				return false
			}
			unquoted, err := strconv.Unquote(bl.Value)
			if err == nil {
				found = unquoted
			}
			return false
		})
		if found != "" {
			return found
		}
	}

	return ""
}

// typesTypeToReflect converts a go/types.Type to reflect.Type as accurately as possible.
// Supports the 14 core Number types + string + bool + time.Time + pointer unwrap.
func typesTypeToReflect(t types.Type) reflect.Type {
	if t == nil {
		return nil
	}
	if named, ok := t.(*types.Named); ok {
		obj := named.Obj()
		if obj != nil {
			if pkg := obj.Pkg(); pkg != nil && pkg.Path() == "time" && obj.Name() == "Time" {
				return reflect.TypeOf(time.Time{})
			}
		}
	}
	switch v := t.Underlying().(type) {
	case *types.Basic:
		switch v.Kind() {
		case types.String:
			return reflect.TypeOf("")
		case types.Bool:
			return reflect.TypeOf(false)
		case types.Int:
			return reflect.TypeOf(int(0))
		case types.Int8:
			return reflect.TypeOf(int8(0))
		case types.Int16:
			return reflect.TypeOf(int16(0))
		case types.Int32:
			return reflect.TypeOf(int32(0))
		case types.Int64:
			return reflect.TypeOf(int64(0))
		case types.Uint:
			return reflect.TypeOf(uint(0))
		case types.Uint8:
			return reflect.TypeOf(uint8(0))
		case types.Uint16:
			return reflect.TypeOf(uint16(0))
		case types.Uint32:
			return reflect.TypeOf(uint32(0))
		case types.Uint64:
			return reflect.TypeOf(uint64(0))
		case types.Float32:
			return reflect.TypeOf(float32(0))
		case types.Float64:
			return reflect.TypeOf(float64(0))
		}
	case *types.Pointer:
		return typesTypeToReflect(v.Elem())
	case *types.Named:
		return typesTypeToReflect(v.Underlying())
	}
	return nil
}

// toSnakeCase converts a PascalCase Go field name to snake_case,
// treating consecutive uppercase ASCII letters as a single abbreviation/acronym segment.
// This avoids the classic CustomerID → customer_i_d bug of naive per-rune split.
//
// Coverage (see README.md §2.1):
//
//	CustomerID      → customer_id
//	HTTPClientIP    → http_client_ip
//	SKUCode         → sku_code
//	UserUUIDHex     → user_uuid_hex
//	HTTPStatusCode  → http_status_code
//	OrderItemID     → order_item_id
//	APITokenV2      → api_token_v2
//	X509CertDER     → x509_cert_der
func toSnakeCase(name string) string {
	if name == "" {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(name) + 4)

	runes := []rune(name)
	n := len(runes)
	for i := 0; i < n; i++ {
		r := runes[i]

		isUpper := r >= 'A' && r <= 'Z'
		isDigit := r >= '0' && r <= '9'

		switch {
		case isUpper:
			// Underscore before this uppercase rune when:
			//   - it's not the first rune, AND
			//   - the previous rune is NOT already an underscore separator, AND
			//   - either:
			//       a) previous rune is lowercase letter or digit (word boundary after CamelCase stem), OR
			//       b) previous rune is uppercase AND next rune exists AND is lowercase
			//          (the final uppercase letter of a leading acronym before the next CamelCase word,
			//           e.g. the 'C' in 'HTTPClient').
			if i > 0 {
				prev := runes[i-1]
				prevLower := prev >= 'a' && prev <= 'z'
				prevDigit := prev >= '0' && prev <= '9'
				prevUpper := prev >= 'A' && prev <= 'Z'
				nextLower := false
				if i+1 < n {
					nx := runes[i+1]
					nextLower = nx >= 'a' && nx <= 'z'
				}
				if (prevLower || prevDigit) || (prevUpper && nextLower) {
					sb.WriteByte('_')
				}
			}
			sb.WriteRune(r + ('a' - 'A'))
		case isDigit:
			// Underscore before a digit block only when the previous rune is a lowercase
			// letter. When the previous rune is uppercase (e.g. the 'V' in 'V2'), the
			// uppercase-letter rule already inserted the boundary underscore, so we must
			// not add another one — otherwise 'V2' becomes 'v_2' instead of 'v2'.
			if i > 0 {
				prev := runes[i-1]
				if prev >= 'a' && prev <= 'z' {
					sb.WriteByte('_')
				}
			}
			sb.WriteRune(r)
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// goTypeIsJSONCandidate reports whether the given Go reflect.Type should be treated as
// a JSON-marshalled column by default (rule 6 of README.md §2).
// Returns true for named/anonymous structs, maps, interfaces; false for 14 core
// Number types + string + bool + time.Time + []byte.
func goTypeIsJSONCandidate(t reflect.Type) bool {
	if t == nil {
		return false
	}
	// Unwrap pointer / named wrapper via underlying kind.
	k := t.Kind()
	switch k {
	case reflect.Pointer:
		return goTypeIsJSONCandidate(t.Elem())
	case reflect.Slice:
		// []byte → blob, not json
		if t.Elem().Kind() == reflect.Uint8 {
			return false
		}
		// Other slices fall through to "not JSON candidate by default" rule;
		// we only auto-mark maps / structs / interfaces as JSON.
		return false
	case reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return false
		}
		return false
	}

	switch k {
	case reflect.Struct:
		// time.Time → NOT a JSON candidate (it maps to DATETIME(3)/TIMESTAMPTZ/TEXT)
		if t == reflect.TypeOf(time.Time{}) {
			return false
		}
		return true
	case reflect.Map, reflect.Interface:
		return true
	}
	return false
}

// applyDefaultsToModel applies the 9 default rules (README.md §2) to a freshly parsed ModelInfo,
// mutating the fields' Column / Meta / Constraints / DDLIndex in place.
// Default rules never override an explicitly-set value coming from db/ddl/comment tags:
// explicit user intent always wins.
func applyDefaultsToModel(m *ModelInfo) {
	if m == nil || len(m.Fields) == 0 {
		return
	}

	// Rule ★0: if Column is empty (no explicit db tag), derive via toSnakeCase.
	for i := range m.Fields {
		f := &m.Fields[i]
		if f.Column == "" {
			f.Column = toSnakeCase(f.Name)
		}
	}

	// Rule 1: first field named ID / Id → IsPrimaryKey (if pk wasn't already set via ddl:"pk").
	first := &m.Fields[0]
	if !first.Meta.IsPrimaryKey && (first.Name == "ID" || first.Name == "Id") {
		first.Meta.IsPrimaryKey = true
	}

	// Determine which field (if any) is the PK for rule 5: *any* field with Meta.IsPrimaryKey.
	// Default rule 1 only sets it on the first field, but an explicit ddl:"pk" could be anywhere.
	pkFieldIdx := -1
	for i := range m.Fields {
		if m.Fields[i].Meta.IsPrimaryKey {
			pkFieldIdx = i
			break
		}
	}

	for i := range m.Fields {
		f := &m.Fields[i]

		// Rule 2 (NOT NULL default):
		//   - Primary key → always Required=true (NOT NULL).
		//   - Explicit ddl:"nullable" → Required=false (NULL).
		//   - Otherwise → Required=true (NOT NULL, DB best practice default).
		//
		// parseDDLTag does not touch Required anymore (keeps zero value). We set it
		// here centrally so both ddl-tag-present and ddl-tag-absent cases go through
		// the same decision path.
		switch {
		case f.Meta.IsPrimaryKey:
			f.Constraints.Required = true
		case f.ExplicitNullable:
			f.Constraints.Required = false
		default:
			f.Constraints.Required = true
		}

		// Rule 5: field Go name ends with "ID" or "Id" AND is not the PK column itself
		// → auto DDLIndex (when the user didn't explicitly set DDLIndex via tag).
		if i != pkFieldIdx {
			endsID := strings.HasSuffix(f.Name, "ID") || strings.HasSuffix(f.Name, "Id")
			if endsID && !f.DDLIndex {
				f.DDLIndex = true
			}
		}

		// Rule 6: not a core type → auto JSON.
		// Skip when user already made an explicit Meta.IsJSON / Meta.IsBLOB choice via ddl tag.
		if !f.Meta.IsJSON && !f.Meta.IsBLOB {
			if goTypeIsJSONCandidate(f.GoType) {
				f.Meta.IsJSON = true
			}
		}
		// Rule 7: []byte → Meta.IsBLOB auto when not explicitly chosen.
		// Covered inside defaultColType; but we ALSO want Meta.IsBLOB=true so that
		// AttributeMeta registrations downstream mark it as blob. Do it here for symmetry.
		if !f.Meta.IsJSON && !f.Meta.IsBLOB && f.GoType != nil {
			k := f.GoType.Kind()
			if (k == reflect.Slice || k == reflect.Array) && f.GoType.Elem().Kind() == reflect.Uint8 {
				f.Meta.IsBLOB = true
			}
		}
	}
}
