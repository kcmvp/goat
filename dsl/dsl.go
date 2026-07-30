package dsl

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/samber/mo"

	"github.com/kcmvp/goat/entity"
)

// Generated Schema Metadata

// Of declares generated column metadata for an entity attribute.
// It is primarily intended for code generation output rather than handwritten query code.
// Generated model packages typically expose entity fields by calling this helper once per column.
// Most end users consume the returned `Attribute` values indirectly through generated variables.
func Of[T entity.Entity](name, column string, typ reflect.Type) Attribute[T] {
	attr := func() Mapping[T] {
		return mapping[T]{
			name:   name,
			column: column,
			typ:    typ,
		}
	}
	registerAttribute[T](name, column, attr)
	return attr
}

func AttrsOf[T entity.Entity]() ([]Attribute[T], bool) {
	return attrsOf[T]()
}

// Mapping describes the stable metadata attached to one entity field.
// It records the Go-side field name, the SQL column name, and the value type used for fail-fast validation.
// The interface is part of the public contract, but concrete implementations are expected to come from generated code.
// It is not an external extension point.
type Mapping[T entity.Entity] interface {
	// Name returns the logical field name used by generated code.
	Name() string
	// Column returns the SQL column name rendered into queries.
	Column() string
	// Type returns the Go value type expected for this column.
	Type() reflect.Type
	seal()
}

// Attribute is the generated column handle for one entity field.
// In single-table queries it can be selected, filtered, grouped, ordered, and updated directly.
// In JOIN queries it must first be bound to a concrete `Source` by calling `Bind`.
type Attribute[T entity.Entity] func() Mapping[T]

// Source & Reference Contracts

// Source identifies one concrete entity source inside a query.
// It carries the table name, entity type, and optional alias used when rendering JOIN SQL.
// Single-entity builders infer their source automatically; explicit sources are mainly for JOIN scenarios.

type Source[T entity.Entity] struct {
	meta querySource
}

// SourceOf returns an unaliased query source for an entity.
// Use it when the query only needs the table name and does not require a custom alias.
func SourceOf[T entity.Entity]() Source[T] {
	model := *new(T)
	return Source[T]{
		meta: querySource{
			id:         sourceID(nextSourceID.Add(1)),
			table:      model.TableName(),
			entityType: reflect.TypeOf(model),
		},
	}
}

// As returns an aliased query source for an entity.
// Aliases are typically used in JOIN queries to disambiguate repeated sources or improve SQL readability.
// The function fails fast if the alias is empty, following the package fail-fast style.
func As[T entity.Entity](alias string) Source[T] {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		panic("Fail-Fast: alias must not be empty")
	}
	validateAlias(alias)
	src := SourceOf[T]()
	src.meta.alias = alias
	return src
}

// Ref is a source-bound column reference.
// It pairs one `Attribute` with one concrete `Source`, producing a selectable and filterable expression like `o.id`.
// JOIN predicates, JOIN selections, and JOIN group/order operations should generally use `Ref` rather than bare `Attribute`.
type Ref[T entity.Entity] struct {
	src  querySource
	attr Attribute[T]
}

// Bind binds an attribute to a concrete source so it can be used in JOIN queries.
// This is the standard bridge from generated column metadata to source-aware SQL expressions.
// Example: `Bind(As[Order]("o"), OrderID)` produces a reference that renders as `o.id`.
func Bind[T entity.Entity](src Source[T], attr Attribute[T]) Ref[T] {
	return Ref[T]{
		src:  src.source(),
		attr: attr,
	}
}

// ColOf represents a typed column or column-like expression that still belongs to entity `T`.
// Both `Attribute[T]` and `Ref[T]` satisfy this contract.
// The extra type information lets helpers such as `Eq`, `Set`, and `Sum` validate usage at build time or fail fast.
// It is a public typing contract, not an external extension point.
type ColOf[T entity.Entity] interface {
	SelectCol
	colMeta() Mapping[T]
	colOf() *T
}

// SelectCol is the common contract for anything that can appear in a SELECT list.
// It includes plain attributes, source-bound refs, and aggregate expressions.
// The extra hidden methods let the DSL validate entity ownership, aggregation rules, and JOIN source connectivity.
// It is a public typing contract, not an external extension point.
type SelectCol interface {
	// SelectSQL returns the SQL fragment used for this selection.
	SelectSQL() string
	selectEntityType() reflect.Type
	selectSourceIDs() []sourceID
	isAggregate() bool
	seal()
}

// SelectSQL returns the plain column name for a single-entity attribute.
func (a Attribute[T]) SelectSQL() string {
	return a().Column()
}

// SelectSQL returns the qualified column reference for a bound source, such as `o.id`.
func (r Ref[T]) SelectSQL() string {
	return fmt.Sprintf("%s.%s", r.src.name(), r.attr().Column())
}

// Expression Contracts

// SQLFragment is the internal public value shape used by predicates, assignments, and JOIN expressions.
// `Query` stores the SQL template and `Args` stores the positional parameters that belong to that fragment.
// It is exposed because several public value types are defined as composable fragment builders.
type SQLFragment struct {
	// Query is the SQL text for the fragment, using `?` placeholders where needed.
	Query string
	// Args contains the positional values referenced by `Query`.
	Args []any
}

// Predicate is a reusable WHERE/HAVING condition for a single entity.
// Instances are normally created by helpers such as `Eq`, `In`, `Between`, `And`, and `Or`.
// The generic type parameter keeps predicates tied to one entity in non-JOIN builders.
type Predicate[T entity.Entity] struct {
	buildFn   func() SQLFragment
	sourceIDs []sourceID
}

// Assignment is a reusable SET clause fragment for UPDATE statements.
// Instances are created by helpers such as `Set`, `IncrNum`, and `DecrNum`.
// The generic type parameter keeps assignments tied to the updated entity.
type Assignment[T entity.Entity] struct {
	buildFn   func() SQLFragment
	sourceIDs []sourceID
}

// OnExpr is a JOIN ON expression.
// It tracks both the rendered SQL and the participating sources so the DSL can verify that each join connects into the existing graph.
// Most code builds it through helpers like `OnEq`.
type OnExpr struct {
	buildFn   func() SQLFragment
	sourceIDs []sourceID
	sources   []querySource
}

// OrderDir is the SQL direction used by ORDER BY clauses.
type OrderDir string

const (
	// Asc renders ascending order.
	Asc OrderDir = "ASC"
	// Desc renders descending order.
	Desc OrderDir = "DESC"
)

// Builder Contracts

// Builder is the minimal executable contract shared by all query builders in this package.
// It renders the final SQL string together with the positional argument list.
// Execution adapters such as `sqlx` only depend on this interface.
// It is part of the public API surface, but it is not intended for external implementation.
type Builder interface {
	// Build renders the final SQL string and its ordered arguments.
	Build() (string, []any)
	seal()
}

// Builder Metadata Helper

// Cols exposes selected-column metadata for adapters such as `sqlx` and result materialization.
// Most application code should not need to call it directly.
func Cols(b Builder) ([]SelectCol, bool) {
	if b == nil {
		return nil, false
	}
	p, ok := b.(interface{ selectCols() []SelectCol })
	if !ok {
		return nil, false
	}
	return p.selectCols(), true
}

// ResultType returns the declared Go result type for a selected expression.
// It is primarily used by adapters (e.g. `sqlx`) to scan database values into the expected concrete types.
func ResultType(col SelectCol) (reflect.Type, bool) {
	if col == nil {
		return nil, false
	}
	p, ok := col.(interface{ resultType() reflect.Type })
	if !ok {
		return nil, false
	}
	typ := p.resultType()
	return typ, typ != nil
}

// JoinOrderByTrait represents the JOIN SELECT stage where ORDER BY, LIMIT, and build/execution are available.
// Like the other fluent traits, it is a public contract for typing and composition rather than an external extension point.
type JoinOrderByTrait interface {
	// OrderBy appends one ordering expression for the JOIN query.
	OrderBy(col SelectCol, dir OrderDir) JoinOrderByTrait
	Builder
	// Limit applies LIMIT and optional OFFSET to the JOIN query.
	Limit(limit int, offset ...int) Builder
}

// JoinHavingTrait represents the JOIN SELECT stage after `HAVING` is available.
// It allows additional HAVING predicates, ordering, limiting, or direct build/execution.
// It is not intended for external implementation.
type JoinHavingTrait interface {
	// Having appends additional HAVING predicates to the JOIN query.
	Having(preds ...anyPredicate) JoinHavingTrait
	JoinOrderByTrait
}

// JoinGroupByTrait represents the JOIN SELECT stage where GROUP BY may still be extended.
// After grouping, the builder may continue with HAVING, ORDER BY, LIMIT, or direct build/execution.
// It is not intended for external implementation.
type JoinGroupByTrait interface {
	// GroupBy appends GROUP BY expressions to the JOIN query.
	GroupBy(cols ...SelectCol) JoinGroupByTrait
	// Having appends HAVING predicates after grouping.
	Having(preds ...anyPredicate) JoinHavingTrait
	JoinOrderByTrait
}

// JoinSelectBuilder is the entry trait for JOIN-based SELECT queries.
// It starts with `Select` and then moves into the grouping / filtering / ordering stages.
// It is not intended for external implementation.
type JoinSelectBuilder interface {
	// Select appends selected expressions for the JOIN query.
	Select(cols ...SelectCol) JoinSelectBuilder
	// Where appends WHERE predicates that may reference any joined source.
	Where(preds ...anyPredicate) JoinGroupByTrait
	JoinGroupByTrait
}

// LimitTrait is the terminal single-entity stage that still allows LIMIT/OFFSET before execution.
// It is not intended for external implementation.
type LimitTrait[T entity.Entity] interface {
	// Limit applies LIMIT and optional OFFSET to the query.
	Limit(limit int, offset ...int) Builder
	Builder
}

// OrderByTrait represents the single-entity SELECT stage after ORDER BY is available.
// It is not intended for external implementation.
type OrderByTrait[T entity.Entity] interface {
	// OrderBy appends one ordering column for a single-entity SELECT.
	OrderBy(attr Attribute[T], dir OrderDir) OrderByTrait[T]
	LimitTrait[T]
}

// HavingTrait represents the single-entity SELECT stage after HAVING is available.
// It is not intended for external implementation.
type HavingTrait[T entity.Entity] interface {
	// Having appends HAVING predicates after grouping or aggregate selection.
	Having(preds ...anyPredicate) HavingTrait[T]
	OrderByTrait[T]
}

// GroupByTrait represents the single-entity SELECT stage where GROUP BY can be extended.
// It is not intended for external implementation.
type GroupByTrait[T entity.Entity] interface {
	// GroupBy appends GROUP BY attributes for a single-entity SELECT.
	GroupBy(attrs ...Attribute[T]) GroupByTrait[T]
	// Having appends HAVING predicates after grouping.
	Having(preds ...anyPredicate) HavingTrait[T]
	OrderByTrait[T]
}

// SelectBuilder is the entry trait for single-entity SELECT queries.
// It supports WHERE first and then continues into grouping, ordering, limiting, and execution.
// It is not intended for external implementation.
type SelectBuilder[T entity.Entity] interface {
	// Where appends WHERE predicates for the selected entity.
	Where(preds ...Predicate[T]) GroupByTrait[T]
	GroupByTrait[T]
}

// UpdateWhereTrait represents the UPDATE stage after at least one assignment has been provided.
// It is not intended for external implementation.
type UpdateWhereTrait[T entity.Entity] interface {
	// Where appends WHERE predicates to limit the updated rows.
	Where(preds ...Predicate[T]) Builder
	Builder
}

// UpdateBuilder is the entry trait for single-entity UPDATE queries.
// It is not intended for external implementation.
type UpdateBuilder[T entity.Entity] interface {
	// Set appends one or more assignments to the UPDATE statement.
	Set(assignments ...Assignment[T]) UpdateWhereTrait[T]
}

// DeleteBuilder is the entry trait for single-entity DELETE queries.
// It is not intended for external implementation.
type DeleteBuilder[T entity.Entity] interface {
	// Where appends WHERE predicates to limit the deleted rows.
	Where(preds ...Predicate[T]) Builder
	Builder
}

// JoinUpdateWhereTrait represents the JOIN UPDATE stage after assignments have been provided.
// The final SQL rendering may vary by dialect even though the builder surface stays the same.
// It is not intended for external implementation.
type JoinUpdateWhereTrait[T entity.Entity] interface {
	// Where appends WHERE predicates that may reference any joined source.
	Where(preds ...anyPredicate) Builder
	Builder
}

// JoinUpdateBuilder is the entry trait for JOIN-based UPDATE queries.
// It is intended for dialect-aware UPDATE ... JOIN / UPDATE ... FROM style rendering.
// It is not intended for external implementation.
type JoinUpdateBuilder[T entity.Entity] interface {
	// Set appends one or more assignments to the JOIN UPDATE statement.
	Set(assignments ...Assignment[T]) JoinUpdateWhereTrait[T]
}

// JoinDeleteBuilder is the entry trait for JOIN-based DELETE queries.
// It renders dialect-specific SQL while keeping one unified DSL surface.
// It is not intended for external implementation.
type JoinDeleteBuilder[T entity.Entity] interface {
	// Where appends WHERE predicates that may reference any joined source.
	Where(preds ...anyPredicate) Builder
	Builder
}

// Builder Entry Functions

// Select starts a single-entity SELECT builder.
// All selected expressions must belong to the same entity `T`.
// Use it for ordinary non-JOIN reads where the base table is implied by the entity type.
func Select[T entity.Entity](cols ...SelectCol) SelectBuilder[T] {
	entityType := reflect.TypeOf(*new(T))
	for _, col := range cols {
		ensureSelectColEntity(entityType, col)
	}
	return &selectStatement[T]{cols: cols}
}

// Update starts a single-entity UPDATE builder.
// The returned builder accepts assignments created for the same entity `T`.
func Update[T entity.Entity]() UpdateBuilder[T] {
	return &updateStatement[T]{}
}

// Delete starts a single-entity DELETE builder.
// Predicates attached to the builder must target the same entity `T`.
func Delete[T entity.Entity]() DeleteBuilder[T] {
	return &deleteStatement[T]{}
}

// WithJoins starts a JOIN-based SELECT builder.
// The supplied join specs define the join graph first; selected columns and predicates are added afterwards.
func WithJoins(joins ...JoinSpec) JoinSelectBuilder {
	return &joinSelectStatement{joins: joins}
}

// WithJoinsUpdate starts a dialect-aware JOIN UPDATE builder.
// The final SQL varies by dialect, for example MySQL `UPDATE ... JOIN` versus Postgres `UPDATE ... FROM`.
func WithJoinsUpdate[T entity.Entity](joins ...JoinSpec) JoinUpdateBuilder[T] {
	return &joinUpdateStatement[T]{joins: joins}
}

// WithJoinsDelete starts a dialect-aware JOIN DELETE builder.
// The final SQL varies by dialect, for example MySQL multi-table DELETE versus `USING` / `EXISTS` forms.
func WithJoinsDelete[T entity.Entity](joins ...JoinSpec) JoinDeleteBuilder[T] {
	return &joinDeleteStatement[T]{joins: joins}
}

// Aggregate Functions

// Count builds a COUNT aggregate expression.
// With no arguments it renders `COUNT(*)`.
// With one column it renders `COUNT(column)` and carries that column's source information for JOIN validation.
func Count[T entity.Entity](attrs ...ColOf[T]) SelectCol {
	entityType := reflect.TypeOf(*new(T))
	if len(attrs) == 0 {
		return aggregateFunc{
			expr:       "COUNT(*)",
			entityType: entityType,
			resultTyp:  reflect.TypeOf(int64(0)),
		}
	}
	if len(attrs) > 1 {
		panic("Fail-Fast: COUNT accepts at most one column")
	}
	return aggregateFunc{
		expr:       fmt.Sprintf("COUNT(%s)", attrs[0].SelectSQL()),
		entityType: entityType,
		sourceIDs:  attrs[0].selectSourceIDs(),
		resultTyp:  reflect.TypeOf(int64(0)),
	}
}

// Sum builds a SUM aggregate expression for a numeric column.
// It fails fast if the referenced column is not numeric.
func Sum[T entity.Entity](attr ColOf[T]) SelectCol {
	validateNumeric(attr.colMeta(), nil)
	return aggregateFunc{
		expr:       fmt.Sprintf("SUM(%s)", attr.SelectSQL()),
		entityType: reflect.TypeOf(*new(T)),
		sourceIDs:  attr.selectSourceIDs(),
		resultTyp:  attr.colMeta().Type(),
	}
}

// Max builds a MAX aggregate expression.
// The result type matches the referenced column type.
func Max[T entity.Entity](attr ColOf[T]) SelectCol {
	return aggregateFunc{
		expr:       fmt.Sprintf("MAX(%s)", attr.SelectSQL()),
		entityType: reflect.TypeOf(*new(T)),
		sourceIDs:  attr.selectSourceIDs(),
		resultTyp:  attr.colMeta().Type(),
	}
}

// Min builds a MIN aggregate expression.
// The result type matches the referenced column type.
func Min[T entity.Entity](attr ColOf[T]) SelectCol {
	return aggregateFunc{
		expr:       fmt.Sprintf("MIN(%s)", attr.SelectSQL()),
		entityType: reflect.TypeOf(*new(T)),
		sourceIDs:  attr.selectSourceIDs(),
		resultTyp:  attr.colMeta().Type(),
	}
}

// Avg builds an AVG aggregate expression for a numeric column.
// It fails fast if the referenced column is not numeric and returns a float64-typed result expression.
func Avg[T entity.Entity](attr ColOf[T]) SelectCol {
	validateNumeric(attr.colMeta(), nil)
	return aggregateFunc{
		expr:       fmt.Sprintf("AVG(%s)", attr.SelectSQL()),
		entityType: reflect.TypeOf(*new(T)),
		sourceIDs:  attr.selectSourceIDs(),
		resultTyp:  reflect.TypeOf(float64(0)),
	}
}

// Assignment Functions

// Set builds a direct assignment like `col = ?`.
// The provided value is checked against the column type before the builder is rendered.
func Set[T entity.Entity](attr ColOf[T], val any) Assignment[T] {
	return wrapAssignmentOp(attr, func(col string) string {
		return fmt.Sprintf("%s = ?", col)
	}, []any{val}, validateType)
}

// IncrNum builds a numeric increment assignment like `col = col + ?`.
// It only accepts numeric columns and validates the assigned value type up front.
func IncrNum[T entity.Entity](attr ColOf[T], val any) Assignment[T] {
	return wrapAssignmentOp(attr, func(col string) string {
		return fmt.Sprintf("%s = %s + ?", col, col)
	}, []any{val}, validateType, validateNumeric)
}

// DecrNum builds a numeric decrement assignment like `col = col - ?`.
// It only accepts numeric columns and validates the assigned value type up front.
func DecrNum[T entity.Entity](attr ColOf[T], val any) Assignment[T] {
	return wrapAssignmentOp(attr, func(col string) string {
		return fmt.Sprintf("%s = %s - ?", col, col)
	}, []any{val}, validateType, validateNumeric)
}

// Predicate Functions

// Eq builds an equality predicate.
// The supplied value must match the column type.
func Eq[T entity.Entity](attr ColOf[T], val any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s = ?", col)
	}, []any{val}, validateType)
}

// NotEq builds a non-equality predicate.
// The supplied value must match the column type.
func NotEq[T entity.Entity](attr ColOf[T], val any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s <> ?", col)
	}, []any{val}, validateType)
}

// Gt builds a greater-than predicate.
// The supplied value must match the column type.
func Gt[T entity.Entity](attr ColOf[T], val any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s > ?", col)
	}, []any{val}, validateType)
}

// Gte builds a greater-than-or-equal predicate.
// The supplied value must match the column type.
func Gte[T entity.Entity](attr ColOf[T], val any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s >= ?", col)
	}, []any{val}, validateType)
}

// Lt builds a less-than predicate.
// The supplied value must match the column type.
func Lt[T entity.Entity](attr ColOf[T], val any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s < ?", col)
	}, []any{val}, validateType)
}

// Lte builds a less-than-or-equal predicate.
// The supplied value must match the column type.
func Lte[T entity.Entity](attr ColOf[T], val any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s <= ?", col)
	}, []any{val}, validateType)
}

// Like builds a LIKE predicate.
// It is typically used with string-typed columns.
func Like[T entity.Entity](attr ColOf[T], val any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s LIKE ?", col)
	}, []any{val}, validateType)
}

// NotLike builds a NOT LIKE predicate.
// It is typically used with string-typed columns.
func NotLike[T entity.Entity](attr ColOf[T], val any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s NOT LIKE ?", col)
	}, []any{val}, validateType)
}

// IsNull builds an IS NULL predicate.
// It does not accept any argument values.
func IsNull[T entity.Entity](attr ColOf[T]) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s IS NULL", col)
	}, nil)
}

// IsNotNull builds an IS NOT NULL predicate.
// It does not accept any argument values.
func IsNotNull[T entity.Entity](attr ColOf[T]) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s IS NOT NULL", col)
	}, nil)
}

// In builds an IN predicate.
// At least one value must be supplied and each value must match the column type.
func In[T entity.Entity](attr ColOf[T], vals ...any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		placeholders := make([]string, len(vals))
		for i := range placeholders {
			placeholders[i] = "?"
		}
		return fmt.Sprintf("%s IN (%s)", col, strings.Join(placeholders, ", "))
	}, vals, validateNotEmpty, validateType)
}

// NotIn builds a NOT IN predicate.
// At least one value must be supplied and each value must match the column type.
func NotIn[T entity.Entity](attr ColOf[T], vals ...any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		placeholders := make([]string, len(vals))
		for i := range placeholders {
			placeholders[i] = "?"
		}
		return fmt.Sprintf("%s NOT IN (%s)", col, strings.Join(placeholders, ", "))
	}, vals, validateNotEmpty, validateType)
}

// Between builds a BETWEEN predicate.
// Both boundary values must match the column type.
func Between[T entity.Entity](attr ColOf[T], start, end any) Predicate[T] {
	return wrapOp(attr, func(col string) string {
		return fmt.Sprintf("%s BETWEEN ? AND ?", col)
	}, []any{start, end}, validateType)
}

// ExprEq builds an equality predicate against a selected expression.
// It is mainly useful for aggregate expressions or JOIN-select expressions used in HAVING-style logic.
func ExprEq(expr SelectCol, val any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s = ?", col)
	}, []any{val}, validateType)
}

// ExprNotEq builds a non-equality predicate against a selected expression.
func ExprNotEq(expr SelectCol, val any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s <> ?", col)
	}, []any{val}, validateType)
}

// ExprGt builds a greater-than predicate against a selected expression.
func ExprGt(expr SelectCol, val any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s > ?", col)
	}, []any{val}, validateType)
}

// ExprGte builds a greater-than-or-equal predicate against a selected expression.
func ExprGte(expr SelectCol, val any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s >= ?", col)
	}, []any{val}, validateType)
}

// ExprLt builds a less-than predicate against a selected expression.
func ExprLt(expr SelectCol, val any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s < ?", col)
	}, []any{val}, validateType)
}

// ExprLte builds a less-than-or-equal predicate against a selected expression.
func ExprLte(expr SelectCol, val any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s <= ?", col)
	}, []any{val}, validateType)
}

// ExprLike builds a LIKE predicate against a selected expression.
func ExprLike(expr SelectCol, val any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s LIKE ?", col)
	}, []any{val}, validateType)
}

// ExprNotLike builds a NOT LIKE predicate against a selected expression.
func ExprNotLike(expr SelectCol, val any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s NOT LIKE ?", col)
	}, []any{val}, validateType)
}

// ExprIsNull builds an IS NULL predicate against a selected expression.
func ExprIsNull(expr SelectCol) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s IS NULL", col)
	}, nil)
}

// ExprIsNotNull builds an IS NOT NULL predicate against a selected expression.
func ExprIsNotNull(expr SelectCol) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s IS NOT NULL", col)
	}, nil)
}

// ExprIn builds an IN predicate against a selected expression.
func ExprIn(expr SelectCol, vals ...any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		placeholders := make([]string, len(vals))
		for i := range placeholders {
			placeholders[i] = "?"
		}
		return fmt.Sprintf("%s IN (%s)", col, strings.Join(placeholders, ", "))
	}, vals, validateNotEmpty, validateType)
}

// ExprNotIn builds a NOT IN predicate against a selected expression.
func ExprNotIn(expr SelectCol, vals ...any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		placeholders := make([]string, len(vals))
		for i := range placeholders {
			placeholders[i] = "?"
		}
		return fmt.Sprintf("%s NOT IN (%s)", col, strings.Join(placeholders, ", "))
	}, vals, validateNotEmpty, validateType)
}

// ExprBetween builds a BETWEEN predicate against a selected expression.
func ExprBetween(expr SelectCol, start, end any) anyPredicate {
	return wrapExprOp(expr, func(col string) string {
		return fmt.Sprintf("%s BETWEEN ? AND ?", col)
	}, []any{start, end}, validateType)
}

// And combines predicates with logical AND.
// Empty child predicates are ignored; multiple children are wrapped in parentheses.
func And[T entity.Entity](preds ...Predicate[T]) Predicate[T] {
	return Predicate[T]{
		buildFn: func() SQLFragment {
			if len(preds) == 0 {
				return SQLFragment{}
			}

			var queries []string
			var args []any

			for _, p := range preds {
				frag := p.build()
				if frag.Query != "" {
					queries = append(queries, frag.Query)
					args = append(args, frag.Args...)
				}
			}

			if len(queries) == 1 {
				return SQLFragment{Query: queries[0], Args: args}
			}

			return SQLFragment{
				Query: fmt.Sprintf("(%s)", strings.Join(queries, " AND ")),
				Args:  args,
			}
		},
		sourceIDs: collectPredicateSourceIDs(preds),
	}
}

// Or combines predicates with logical OR.
// Empty child predicates are ignored; multiple children are wrapped in parentheses.
func Or[T entity.Entity](preds ...Predicate[T]) Predicate[T] {
	return Predicate[T]{
		buildFn: func() SQLFragment {
			if len(preds) == 0 {
				return SQLFragment{}
			}

			var queries []string
			var args []any

			for _, p := range preds {
				frag := p.build()
				if frag.Query != "" {
					queries = append(queries, frag.Query)
					args = append(args, frag.Args...)
				}
			}

			if len(queries) == 1 {
				return SQLFragment{Query: queries[0], Args: args}
			}

			return SQLFragment{
				Query: fmt.Sprintf("(%s)", strings.Join(queries, " OR ")),
				Args:  args,
			}
		},
		sourceIDs: collectPredicateSourceIDs(preds),
	}
}

// JOIN Contracts

// JoinKind identifies the SQL join operator used in a `JoinSpec`.
type JoinKind string

const (
	// InnerJoinKind renders `INNER JOIN`.
	InnerJoinKind JoinKind = "INNER JOIN"
	// LeftJoinKind renders `LEFT JOIN`.
	LeftJoinKind JoinKind = "LEFT JOIN"
)

// JoinSpec declares one edge in the JOIN graph.
// It contains the join kind, the newly introduced target source, and the ON expression that connects it.
// Most code constructs values of this type through `InnerJoin` or `LeftJoin`.
type JoinSpec struct {
	kind   JoinKind
	target querySource
	on     OnExpr
}

// InnerJoin declares an INNER JOIN against a target source.
// The ON expression must reference the target source and at least one already-connected source.
func InnerJoin[T entity.Entity](target Source[T], on OnExpr) JoinSpec {
	return JoinSpec{kind: InnerJoinKind, target: target.source(), on: on}
}

// LeftJoin declares a LEFT JOIN against a target source.
// The ON expression must reference the target source and at least one already-connected source.
func LeftJoin[T entity.Entity](target Source[T], on OnExpr) JoinSpec {
	return JoinSpec{kind: LeftJoinKind, target: target.source(), on: on}
}

// OnEq builds a JOIN ON expression using equality between two bound references.
// Both referenced columns must have the same type; otherwise the function fails fast.
func OnEq[L entity.Entity, R entity.Entity](left Ref[L], right Ref[R]) OnExpr {
	leftMeta := left.colMeta()
	rightMeta := right.colMeta()
	if leftMeta.Type() != rightMeta.Type() {
		panic(fmt.Sprintf(
			"Fail-Fast: JOIN ON type mismatch between '%s' (%s) and '%s' (%s)",
			left.SelectSQL(),
			leftMeta.Type(),
			right.SelectSQL(),
			rightMeta.Type(),
		))
	}
	return OnExpr{
		buildFn: func() SQLFragment {
			return SQLFragment{
				Query: fmt.Sprintf("%s = %s", left.SelectSQL(), right.SelectSQL()),
			}
		},
		sourceIDs: []sourceID{left.src.id, right.src.id},
		sources:   []querySource{left.src, right.src},
	}
}

// Result Contracts

// Row is a materialized result record addressed by selected columns.
// Values are retrieved through the original `SelectCol` handles instead of raw string column names.
// This keeps result access aligned with the typed DSL surface.
// It is a public result contract, not an external extension point.
type Row interface {
	// Get returns the cell associated with one selected column or expression.
	Get(col SelectCol) mo.Result[CellValue]
	MstGet(col SelectCol) CellValue
	// MarshalJSON encodes the row as a JSON object using snake_case output keys.
	// Keys are derived from `Mapping.Name()` for plain columns and refs, and from normalized expression keys for aggregates.
	MarshalJSON() ([]byte, error)
	seal()
}

// CellValue is a typed cell accessor returned from Row.Get.
// It provides typed accessors for the most common scalar result kinds.
// It is a public result contract, not an external extension point.
type CellValue interface {
	// String returns the string value when the underlying value is a string.
	String() mo.Result[string]
	MstString() string
	// Float returns the float64 value when the underlying value is a float64.
	Float() mo.Result[float64]
	MstFloat() float64
	// Int returns the int value when the underlying value is an int.
	Int() mo.Result[int]
	MstInt() int
	// Int64 returns the int64 value when the underlying value is an int64.
	Int64() mo.Result[int64]
	MstInt64() int64
	// Bool returns the bool value when the underlying value is a bool.
	Bool() mo.Result[bool]
	MstBool() bool
	// Time returns the time.Time value when the underlying value is a time.Time.
	Time() mo.Result[time.Time]
	MstTime() time.Time
	seal()
}

// Result Materialization

// RowFrom materializes a single row from a builder and scanned values.
// It uses the builder's selected-column metadata to attach each raw value to the correct `SelectCol`.
func RowFrom(b Builder, vals ...any) Row {
	cols, ok := Cols(b)
	if !ok {
		panic("Fail-Fast: builder does not provide selected columns metadata")
	}
	return NewRow(cols, vals...)
}

// RowsFrom materializes multiple rows from a builder and scanned values.
// It is a convenience wrapper around repeated `RowFrom` calls.
func RowsFrom(b Builder, rows ...[]any) []Row {
	out := make([]Row, 0, len(rows))
	for _, vals := range rows {
		out = append(out, RowFrom(b, vals...))
	}
	return out
}

// NewRow materializes a row directly from selected columns and values.
// It is lower-level than `RowFrom` and is mainly useful when the caller already has the selected columns on hand.
// Duplicate unqualified keys are rejected unless the selected expressions carry enough source information to disambiguate them.
func NewRow(cols []SelectCol, vals ...any) Row {
	if len(cols) != len(vals) {
		panic("Fail-Fast: result values length must match selected columns length")
	}

	baseCounts := map[string]int{}
	colInfos := make([]resultColInfo, 0, len(cols))

	for _, col := range cols {
		info := getResultColInfo(col)
		baseCounts[info.base]++
		colInfos = append(colInfos, info)
	}

	res := &row{
		values:  map[string]rowValue{},
		byColID: map[string]string{},
	}

	for i, info := range colInfos {
		key := info.base
		if baseCounts[info.base] > 1 {
			if info.qualified == "" {
				panic("Fail-Fast: duplicate row key without a qualified name")
			}
			key = info.qualified
		}

		if _, ok := res.values[key]; ok {
			panic("Fail-Fast: duplicate row key")
		}

		res.values[key] = rowValue{typ: info.typ, val: vals[i]}
		res.byColID[info.colID] = key
	}

	return res
}
