package dsl

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/utils"
	"github.com/samber/mo"
)

type sourceID int64

var nextSourceID atomic.Int64

type attrSet struct {
	order        []string
	byName       map[string]any
	columnByName map[string]string
	nameByColumn map[string]string
}

var attrRegistryMu sync.RWMutex
var attrRegistry = map[reflect.Type]*attrSet{}

func registerAttribute[T entity.Entity](name, column string, attr Attribute[T]) {
	typ := reflect.TypeOf(*new(T))

	attrRegistryMu.Lock()
	defer attrRegistryMu.Unlock()

	s := attrRegistry[typ]
	if s == nil {
		s = &attrSet{
			order:        make([]string, 0, 16),
			byName:       map[string]any{},
			columnByName: map[string]string{},
			nameByColumn: map[string]string{},
		}
		attrRegistry[typ] = s
	}

	if prevCol, ok := s.columnByName[name]; ok {
		if prevCol != column {
			panic(fmt.Sprintf("Fail-Fast: duplicate attribute name %q with different columns (%q vs %q)", name, prevCol, column))
		}
		return
	}

	if prevName, ok := s.nameByColumn[column]; ok {
		panic(fmt.Sprintf("Fail-Fast: duplicate attribute column %q with different names (%q vs %q)", column, prevName, name))
	}

	s.order = append(s.order, name)
	s.byName[name] = attr
	s.columnByName[name] = column
	s.nameByColumn[column] = name
}

func attrsOf[T entity.Entity]() ([]Attribute[T], bool) {
	typ := reflect.TypeOf(*new(T))

	attrRegistryMu.RLock()
	s := attrRegistry[typ]
	attrRegistryMu.RUnlock()

	if s == nil {
		return nil, false
	}

	out := make([]Attribute[T], 0, len(s.order))
	for _, name := range s.order {
		v := s.byName[name]
		a, ok := v.(Attribute[T])
		if !ok {
			return nil, false
		}
		out = append(out, a)
	}
	return out, true
}

type querySource struct {
	id         sourceID
	table      string
	alias      string
	entityType reflect.Type
}

func (s querySource) name() string {
	if s.alias != "" {
		return s.alias
	}
	return s.table
}

func (s querySource) fromSQL() string {
	if s.alias != "" {
		return fmt.Sprintf("%s AS %s", s.table, s.alias)
	}
	return s.table
}

func validateAlias(alias string) {
	if alias == "" {
		panic("Fail-Fast: alias must not be empty")
	}
	for i := range len(alias) {
		b := alias[i]
		if i == 0 {
			if b == '_' || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') {
				continue
			}
			panic("Fail-Fast: alias must be a valid identifier")
		}
		if b == '_' || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') {
			continue
		}
		panic("Fail-Fast: alias must be a valid identifier")
	}
}

func (s Source[T]) source() querySource {
	return s.meta
}

func (a Attribute[T]) selectEntityType() reflect.Type {
	return reflect.TypeOf(*new(T))
}

func (a Attribute[T]) selectSourceIDs() []sourceID {
	return nil
}

func (a Attribute[T]) isAggregate() bool {
	return false
}

func (a Attribute[T]) colMeta() Mapping[T] {
	return a()
}

func (a Attribute[T]) colOf() *T {
	return nil
}

func (r Ref[T]) selectEntityType() reflect.Type {
	return reflect.TypeOf(*new(T))
}

func (r Ref[T]) selectSourceIDs() []sourceID {
	return []sourceID{r.src.id}
}

func (r Ref[T]) isAggregate() bool {
	return false
}

func (r Ref[T]) colMeta() Mapping[T] {
	return r.attr()
}

func (r Ref[T]) colOf() *T {
	return nil
}

func (p Predicate[T]) build() SQLFragment {
	if p.buildFn == nil {
		return SQLFragment{}
	}
	return p.buildFn()
}

func (p Predicate[T]) sources() []sourceID {
	return p.sourceIDs
}

func (a Assignment[T]) build() SQLFragment {
	if a.buildFn == nil {
		return SQLFragment{}
	}
	return a.buildFn()
}

func (o OnExpr) build() SQLFragment {
	if o.buildFn == nil {
		return SQLFragment{}
	}
	return o.buildFn()
}

type columnMeta interface {
	Column() string
	Type() reflect.Type
}

type validator func(meta columnMeta, vals ...any)

type anyPredicate interface {
	build() SQLFragment
	sources() []sourceID
}

type aggregateFunc struct {
	expr       string
	entityType reflect.Type
	sourceIDs  []sourceID
	resultTyp  reflect.Type
}

func (a aggregateFunc) seal() {}

func (a aggregateFunc) SelectSQL() string {
	return a.expr
}

func (a aggregateFunc) selectEntityType() reflect.Type {
	return a.entityType
}

func (a aggregateFunc) selectSourceIDs() []sourceID {
	return a.sourceIDs
}

func (a aggregateFunc) isAggregate() bool {
	return true
}

type mapping[T entity.Entity] struct {
	name   string
	column string
	typ    reflect.Type
}

func (m mapping[T]) Column() string {
	return m.column
}

func (m mapping[T]) Name() string {
	return m.name
}

func (m mapping[T]) Type() reflect.Type {
	return m.typ
}

func (m mapping[T]) seal() {}

func (a Attribute[T]) seal() {}

func (r Ref[T]) seal() {}

type selectColMeta struct {
	column string
	typ    reflect.Type
}

func (m selectColMeta) Column() string {
	return m.column
}

func (m selectColMeta) Type() reflect.Type {
	return m.typ
}

func metaOfSelectCol(col SelectCol) columnMeta {
	p, ok := col.(interface{ resultType() reflect.Type })
	if !ok {
		panic("Fail-Fast: expression does not provide result type metadata")
	}
	typ := p.resultType()
	if typ == nil {
		panic("Fail-Fast: expression does not provide result type metadata")
	}
	return selectColMeta{column: col.SelectSQL(), typ: typ}
}

func wrapExprOp(
	expr SelectCol,
	queryFn func(column string) string,
	vals []any,
	validators ...validator,
) anyPredicate {
	meta := metaOfSelectCol(expr)
	for _, validate := range validators {
		validate(meta, vals...)
	}
	return Predicate[entity.Entity]{
		buildFn: func() SQLFragment {
			return SQLFragment{
				Query: queryFn(expr.SelectSQL()),
				Args:  vals,
			}
		},
		sourceIDs: expr.selectSourceIDs(),
	}
}

type selectStatement[T entity.Entity] struct {
	cols     []SelectCol
	wheres   []SQLFragment
	groupBys []Attribute[T]
	havings  []anyPredicate
	orders   []string
	limit    int
	offset   int
}

type joinSelectStatement struct {
	joins    []JoinSpec
	cols     []SelectCol
	wheres   []anyPredicate
	groupBys []SelectCol
	havings  []anyPredicate
	orders   []string
	limit    int
	offset   int
}

func (s *selectStatement[T]) seal() {}

func (s *joinSelectStatement) seal() {}

func (s *selectStatement[T]) Where(preds ...Predicate[T]) GroupByTrait[T] {
	for _, p := range preds {
		frag := p.build()
		if frag.Query != "" {
			s.wheres = append(s.wheres, frag)
		}
	}
	return s
}

func (s *selectStatement[T]) GroupBy(attrs ...Attribute[T]) GroupByTrait[T] {
	s.groupBys = append(s.groupBys, attrs...)
	return s
}

func (s *selectStatement[T]) Having(preds ...anyPredicate) HavingTrait[T] {
	s.havings = append(s.havings, preds...)
	return s
}

func (s *selectStatement[T]) OrderBy(attr Attribute[T], dir OrderDir) OrderByTrait[T] {
	meta := attr()
	s.orders = append(s.orders, fmt.Sprintf("%s %s", meta.Column(), dir))
	return s
}

func (s *joinSelectStatement) Select(cols ...SelectCol) JoinSelectBuilder {
	validateJoinSelectCols(cols)
	s.cols = append(s.cols, cols...)
	return s
}

func (s *joinSelectStatement) Where(preds ...anyPredicate) JoinGroupByTrait {
	for _, p := range preds {
		if len(p.sources()) == 0 {
			panic("Fail-Fast: JOIN WHERE requires source-bound Ref columns; bare Attribute is not allowed")
		}
		s.wheres = append(s.wheres, p)
	}
	return s
}

func (s *joinSelectStatement) GroupBy(cols ...SelectCol) JoinGroupByTrait {
	for _, col := range cols {
		if col.isAggregate() {
			panic("Fail-Fast: GROUP BY does not accept aggregate expressions")
		}
		ids := uniqueSourceIDs(col.selectSourceIDs())
		if len(ids) != 1 {
			panic("Fail-Fast: JOIN GROUP BY requires source-bound Ref columns; bare Attribute is not allowed")
		}
	}
	s.groupBys = append(s.groupBys, cols...)
	return s
}

func (s *joinSelectStatement) Having(preds ...anyPredicate) JoinHavingTrait {
	for _, p := range preds {
		if len(p.sources()) == 0 {
			panic("Fail-Fast: JOIN HAVING requires source-bound expressions; bare Attribute or COUNT(*) is not allowed")
		}
		s.havings = append(s.havings, p)
	}
	return s
}

func (s *joinSelectStatement) OrderBy(col SelectCol, dir OrderDir) JoinOrderByTrait {
	if col.isAggregate() {
		panic("Fail-Fast: JOIN ORDER BY does not accept aggregate expressions in v1")
	}
	ids := uniqueSourceIDs(col.selectSourceIDs())
	if len(ids) != 1 {
		panic("Fail-Fast: JOIN ORDER BY requires a source-bound Ref column; bare Attribute is not allowed")
	}
	s.orders = append(s.orders, fmt.Sprintf("%s %s", col.SelectSQL(), dir))
	return s
}

func (s *joinSelectStatement) Limit(limit int, offset ...int) Builder {
	s.limit = limit
	if len(offset) > 0 {
		s.offset = offset[0]
	}
	return s
}

func (s *selectStatement[T]) Limit(limit int, offset ...int) Builder {
	s.limit = limit
	if len(offset) > 0 {
		s.offset = offset[0]
	}
	return s
}

func (s *selectStatement[T]) Build() (string, []any) {
	var queryBuilder strings.Builder
	var finalArgs []any

	model := *new(T)

	if len(s.cols) == 0 {
		if len(s.groupBys) > 0 || len(s.havings) > 0 {
			panic("Fail-Fast: GROUP BY / HAVING requires explicit select columns; SELECT * is not supported")
		}
	}

	var (
		hasAgg           bool
		selectedNonAgg   []string
		selectedNonAggIn = map[string]struct{}{}
	)
	for _, col := range s.cols {
		if col.isAggregate() {
			hasAgg = true
			continue
		}
		key := col.SelectSQL()
		if _, ok := selectedNonAggIn[key]; ok {
			continue
		}
		selectedNonAggIn[key] = struct{}{}
		selectedNonAgg = append(selectedNonAgg, key)
	}

	var groupBySQL []string
	if len(s.groupBys) > 0 {
		groupSet := map[string]struct{}{}
		for _, a := range s.groupBys {
			key := a.SelectSQL()
			if _, ok := groupSet[key]; ok {
				continue
			}
			groupSet[key] = struct{}{}
			groupBySQL = append(groupBySQL, key)
		}
		if hasAgg {
			for _, key := range selectedNonAgg {
				if _, ok := groupSet[key]; !ok {
					panic("Fail-Fast: GROUP BY must include all non-aggregate selected columns")
				}
			}
		}
	} else if hasAgg && len(selectedNonAgg) > 0 {
		groupBySQL = append(groupBySQL, selectedNonAgg...)
	}

	if len(s.cols) == 0 {
		fmt.Fprintf(&queryBuilder, "SELECT * FROM %s", model.TableName())
	} else {
		var colNames []string
		for _, col := range s.cols {
			colNames = append(colNames, col.SelectSQL())
		}
		fmt.Fprintf(&queryBuilder, "SELECT %s FROM %s", strings.Join(colNames, ", "), model.TableName())
	}

	if len(s.wheres) > 0 {
		queryBuilder.WriteString(" WHERE ")
		var whereQueries []string
		for _, w := range s.wheres {
			whereQueries = append(whereQueries, w.Query)
			finalArgs = append(finalArgs, w.Args...)
		}
		queryBuilder.WriteString(strings.Join(whereQueries, " AND "))
	}

	if len(groupBySQL) > 0 {
		queryBuilder.WriteString(" GROUP BY ")
		queryBuilder.WriteString(strings.Join(groupBySQL, ", "))
	}

	if len(s.havings) > 0 {
		if !hasAgg && len(groupBySQL) == 0 {
			panic("Fail-Fast: HAVING requires GROUP BY or aggregate selections")
		}
		var havingQueries []string
		for _, p := range s.havings {
			frag := p.build()
			if frag.Query == "" {
				continue
			}
			havingQueries = append(havingQueries, frag.Query)
			finalArgs = append(finalArgs, frag.Args...)
		}
		if len(havingQueries) > 0 {
			queryBuilder.WriteString(" HAVING ")
			queryBuilder.WriteString(strings.Join(havingQueries, " AND "))
		}
	}

	if len(s.orders) > 0 {
		queryBuilder.WriteString(" ORDER BY ")
		queryBuilder.WriteString(strings.Join(s.orders, ", "))
	}

	if s.limit > 0 {
		fmt.Fprintf(&queryBuilder, " LIMIT %d", s.limit)
		if s.offset > 0 {
			fmt.Fprintf(&queryBuilder, " OFFSET %d", s.offset)
		}
	}

	return queryBuilder.String(), finalArgs
}

func (s *selectStatement[T]) selectCols() []SelectCol {
	return append([]SelectCol(nil), s.cols...)
}

type updateStatement[T entity.Entity] struct {
	sets   []SQLFragment
	wheres []SQLFragment
}

func (u *updateStatement[T]) Set(assignments ...Assignment[T]) UpdateWhereTrait[T] {
	for _, a := range assignments {
		u.sets = append(u.sets, a.build())
	}
	return u
}

func (u *updateStatement[T]) Where(preds ...Predicate[T]) Builder {
	for _, p := range preds {
		frag := p.build()
		if frag.Query != "" {
			u.wheres = append(u.wheres, frag)
		}
	}
	return u
}

func (u *updateStatement[T]) Build() (string, []any) {
	var queryBuilder strings.Builder
	var finalArgs []any

	model := *new(T)
	fmt.Fprintf(&queryBuilder, "UPDATE %s SET ", model.TableName())

	var setQueries []string
	for _, s := range u.sets {
		setQueries = append(setQueries, s.Query)
		finalArgs = append(finalArgs, s.Args...)
	}
	queryBuilder.WriteString(strings.Join(setQueries, ", "))

	if len(u.wheres) > 0 {
		queryBuilder.WriteString(" WHERE ")
		var whereQueries []string
		for _, w := range u.wheres {
			whereQueries = append(whereQueries, w.Query)
			finalArgs = append(finalArgs, w.Args...)
		}
		queryBuilder.WriteString(strings.Join(whereQueries, " AND "))
	}

	return queryBuilder.String(), finalArgs
}

type deleteStatement[T entity.Entity] struct {
	wheres []SQLFragment
}

func (u *updateStatement[T]) seal() {}

func (d *deleteStatement[T]) seal() {}

func (d *deleteStatement[T]) Where(preds ...Predicate[T]) Builder {
	for _, p := range preds {
		frag := p.build()
		if frag.Query != "" {
			d.wheres = append(d.wheres, frag)
		}
	}
	return d
}

func (d *deleteStatement[T]) Build() (string, []any) {
	var queryBuilder strings.Builder
	var finalArgs []any

	model := *new(T)
	fmt.Fprintf(&queryBuilder, "DELETE FROM %s", model.TableName())

	if len(d.wheres) > 0 {
		queryBuilder.WriteString(" WHERE ")
		var whereQueries []string
		for _, w := range d.wheres {
			whereQueries = append(whereQueries, w.Query)
			finalArgs = append(finalArgs, w.Args...)
		}
		queryBuilder.WriteString(strings.Join(whereQueries, " AND "))
	}

	return queryBuilder.String(), finalArgs
}

func (s *joinSelectStatement) selectCols() []SelectCol {
	return append([]SelectCol(nil), s.cols...)
}

func (s *joinSelectStatement) Build() (string, []any) {
	if len(s.joins) == 0 {
		panic("Fail-Fast: WithJoins requires at least one join")
	}
	if len(s.cols) == 0 {
		panic("Fail-Fast: JOIN SELECT requires at least one Select call")
	}

	base := inferBaseSource(s.joins)
	allSources := collectJoinSources(s.joins)
	validateJoinAliases(allSources)

	registered := map[sourceID]querySource{
		base.id: base,
	}

	var queryBuilder strings.Builder
	var selectSQL []string
	var finalArgs []any

	for _, col := range s.cols {
		for _, sid := range col.selectSourceIDs() {
			if _, ok := allSources[sid]; !ok {
				panic("Fail-Fast: selected column references an unknown source")
			}
		}
		selectSQL = append(selectSQL, col.SelectSQL())
	}

	fmt.Fprintf(&queryBuilder, "SELECT %s FROM %s", strings.Join(selectSQL, ", "), base.fromSQL())

	for _, join := range s.joins {
		if _, ok := registered[join.target.id]; ok {
			panic(fmt.Sprintf("Fail-Fast: source '%s' is already registered in the JOIN graph", join.target.name()))
		}

		onIDs := uniqueSourceIDs(join.on.sourceIDs)
		if len(onIDs) < 2 {
			panic("Fail-Fast: JOIN ON must reference the target source and one existing source")
		}
		if !containsSourceID(onIDs, join.target.id) {
			panic(fmt.Sprintf("Fail-Fast: JOIN ON must reference target source '%s'", join.target.name()))
		}

		connected := false
		for _, sid := range onIDs {
			if sid == join.target.id {
				continue
			}
			if _, ok := registered[sid]; ok {
				connected = true
				continue
			}
			panic("Fail-Fast: JOIN ON references a source that is not yet connected")
		}
		if !connected {
			panic("Fail-Fast: JOIN ON must connect the target source to the existing join graph")
		}

		frag := join.on.build()
		fmt.Fprintf(&queryBuilder, " %s %s ON %s", join.kind, join.target.fromSQL(), frag.Query)
		registered[join.target.id] = join.target
	}

	if len(s.wheres) > 0 {
		var whereQueries []string
		for _, p := range s.wheres {
			for _, sid := range p.sources() {
				if _, ok := allSources[sid]; !ok {
					panic("Fail-Fast: WHERE references an unknown source")
				}
			}
			frag := p.build()
			if frag.Query == "" {
				continue
			}
			whereQueries = append(whereQueries, frag.Query)
			finalArgs = append(finalArgs, frag.Args...)
		}
		if len(whereQueries) > 0 {
			queryBuilder.WriteString(" WHERE ")
			queryBuilder.WriteString(strings.Join(whereQueries, " AND "))
		}
	}

	var (
		hasAgg              bool
		requiredNonAgg      []SelectCol
		requiredNonAggByCol = map[string]struct{}{}
	)
	for _, col := range s.cols {
		if col.isAggregate() {
			hasAgg = true
			continue
		}
		id := resultColID(col)
		if _, ok := requiredNonAggByCol[id]; ok {
			continue
		}
		requiredNonAggByCol[id] = struct{}{}
		requiredNonAgg = append(requiredNonAgg, col)
	}

	var groupBySQL []string
	if len(s.groupBys) > 0 {
		groupSet := map[string]struct{}{}
		for _, col := range s.groupBys {
			for _, sid := range col.selectSourceIDs() {
				if _, ok := allSources[sid]; !ok {
					panic("Fail-Fast: GROUP BY references an unknown source")
				}
			}
			id := resultColID(col)
			if _, ok := groupSet[id]; ok {
				continue
			}
			groupSet[id] = struct{}{}
			groupBySQL = append(groupBySQL, col.SelectSQL())
		}
		if hasAgg {
			for id := range requiredNonAggByCol {
				if _, ok := groupSet[id]; !ok {
					panic("Fail-Fast: GROUP BY must include all non-aggregate selected columns")
				}
			}
		}
	} else if hasAgg && len(requiredNonAgg) > 0 {
		for _, col := range requiredNonAgg {
			groupBySQL = append(groupBySQL, col.SelectSQL())
		}
	}

	if len(groupBySQL) > 0 {
		queryBuilder.WriteString(" GROUP BY ")
		queryBuilder.WriteString(strings.Join(groupBySQL, ", "))
	}

	if len(s.havings) > 0 {
		if !hasAgg && len(groupBySQL) == 0 {
			panic("Fail-Fast: HAVING requires GROUP BY or aggregate selections")
		}
		var havingQueries []string
		for _, p := range s.havings {
			for _, sid := range p.sources() {
				if _, ok := allSources[sid]; !ok {
					panic("Fail-Fast: HAVING references an unknown source")
				}
			}
			frag := p.build()
			if frag.Query == "" {
				continue
			}
			havingQueries = append(havingQueries, frag.Query)
			finalArgs = append(finalArgs, frag.Args...)
		}
		if len(havingQueries) > 0 {
			queryBuilder.WriteString(" HAVING ")
			queryBuilder.WriteString(strings.Join(havingQueries, " AND "))
		}
	}

	if len(s.orders) > 0 {
		queryBuilder.WriteString(" ORDER BY ")
		queryBuilder.WriteString(strings.Join(s.orders, ", "))
	}

	if s.limit > 0 {
		fmt.Fprintf(&queryBuilder, " LIMIT %d", s.limit)
		if s.offset > 0 {
			fmt.Fprintf(&queryBuilder, " OFFSET %d", s.offset)
		}
	}

	return queryBuilder.String(), finalArgs
}

func validateType(meta columnMeta, vals ...any) {
	for _, val := range vals {
		valType := reflect.TypeOf(val)
		if valType != meta.Type() {
			panic(fmt.Sprintf("Fail-Fast: Type mismatch for column '%s'. Expected %s, but got %T", meta.Column(), meta.Type(), val))
		}
	}
}

func validateNumeric(meta columnMeta, vals ...any) {
	typ := meta.Type()
	kind := typ.Kind()

	if kind == reflect.Pointer {
		kind = typ.Elem().Kind()
	}

	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return
	default:
		panic(fmt.Sprintf("Fail-Fast: Mathematical operations (IncrNum/DecrNum) are only allowed on numeric types. Column '%s' is of type %s", meta.Column(), typ))
	}
}

func validateNotEmpty(meta columnMeta, vals ...any) {
	if len(vals) == 0 {
		panic(fmt.Sprintf("Fail-Fast: condition for column '%s' requires at least one value", meta.Column()))
	}
}

func ensureSelectColEntity(entityType reflect.Type, col SelectCol) {
	if col.selectEntityType() != entityType {
		panic(fmt.Sprintf(
			"Fail-Fast: selected expression belongs to entity %s, but SELECT targets %s",
			col.selectEntityType(),
			entityType,
		))
	}
}

func wrapOp[T entity.Entity](
	attr ColOf[T],
	queryFn func(column string) string,
	vals []any,
	validators ...validator,
) Predicate[T] {
	meta := attr.colMeta()

	for _, validate := range validators {
		validate(meta, vals...)
	}

	return Predicate[T]{
		buildFn: func() SQLFragment {
			return SQLFragment{
				Query: queryFn(attr.SelectSQL()),
				Args:  vals,
			}
		},
		sourceIDs: attr.selectSourceIDs(),
	}
}

func wrapAssignmentOp[T entity.Entity](
	attr ColOf[T],
	queryFn func(column string) string,
	vals []any,
	validators ...validator,
) Assignment[T] {
	meta := attr.colMeta()

	for _, validate := range validators {
		validate(meta, vals...)
	}

	return Assignment[T]{
		buildFn: func() SQLFragment {
			return SQLFragment{
				Query: queryFn(attr.SelectSQL()),
				Args:  vals,
			}
		},
		sourceIDs: attr.selectSourceIDs(),
	}
}

func collectPredicateSourceIDs[T entity.Entity](preds []Predicate[T]) []sourceID {
	var ids []sourceID
	for _, pred := range preds {
		ids = appendUniqueSourceIDs(ids, pred.sourceIDs...)
	}
	return ids
}

func appendUniqueSourceIDs(dst []sourceID, src ...sourceID) []sourceID {
	for _, id := range src {
		if !containsSourceID(dst, id) {
			dst = append(dst, id)
		}
	}
	return dst
}

func uniqueSourceIDs(ids []sourceID) []sourceID {
	return appendUniqueSourceIDs(nil, ids...)
}

func containsSourceID(ids []sourceID, target sourceID) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func validateJoinSelectCols(cols []SelectCol) {
	if len(cols) == 0 {
		return
	}

	var (
		hasAgg    bool
		hasNonAgg bool
		sourceIDs []sourceID
	)

	for _, col := range cols {
		if col.isAggregate() {
			hasAgg = true
			continue
		}
		hasNonAgg = true
		ids := uniqueSourceIDs(col.selectSourceIDs())
		if len(ids) != 1 {
			panic("Fail-Fast: JOIN Select requires source-bound Ref columns; bare Attribute is not allowed")
		}
		sourceIDs = appendUniqueSourceIDs(sourceIDs, ids...)
	}

	if hasAgg && hasNonAgg {
		panic("Fail-Fast: a single JOIN Select call must contain either aggregate expressions or columns from one source")
	}
	if hasNonAgg && len(sourceIDs) > 1 {
		panic("Fail-Fast: a single JOIN Select call cannot mix columns from different sources")
	}
}

func inferBaseSource(joins []JoinSpec) querySource {
	allSources := map[sourceID]querySource{}
	targets := map[sourceID]struct{}{}

	for _, join := range joins {
		allSources[join.target.id] = join.target
		targets[join.target.id] = struct{}{}
		for _, src := range join.on.sources {
			allSources[src.id] = src
		}
	}

	var bases []querySource
	for id, src := range allSources {
		if _, ok := targets[id]; !ok {
			bases = append(bases, src)
		}
	}

	if len(bases) != 1 {
		panic("Fail-Fast: cannot infer a unique base source for the JOIN graph")
	}
	return bases[0]
}

func collectJoinSources(joins []JoinSpec) map[sourceID]querySource {
	allSources := map[sourceID]querySource{}
	for _, join := range joins {
		allSources[join.target.id] = join.target
		for _, src := range join.on.sources {
			allSources[src.id] = src
		}
	}
	return allSources
}

func validateJoinAliases(sources map[sourceID]querySource) {
	tableGroups := map[string][]querySource{}
	aliasGroups := map[string][]querySource{}

	for _, src := range sources {
		tableGroups[src.table] = append(tableGroups[src.table], src)
		if src.alias != "" {
			aliasGroups[src.alias] = append(aliasGroups[src.alias], src)
		}
	}

	for alias, group := range aliasGroups {
		if len(group) > 1 {
			panic(fmt.Sprintf("Fail-Fast: alias '%s' is duplicated in JOIN graph", alias))
		}
	}

	for table, group := range tableGroups {
		if len(group) <= 1 {
			continue
		}
		for _, src := range group {
			if src.alias == "" {
				panic(fmt.Sprintf(
					"Fail-Fast: table '%s' appears multiple times in JOIN graph; use As(...) to create explicit aliases",
					table,
				))
			}
		}
	}
}

type joinUpdateStatement[T entity.Entity] struct {
	joins  []JoinSpec
	sets   []Assignment[T]
	wheres []anyPredicate
}

func (s *joinUpdateStatement[T]) seal() {}

func (s *joinUpdateStatement[T]) Set(assignments ...Assignment[T]) JoinUpdateWhereTrait[T] {
	s.sets = append(s.sets, assignments...)
	return s
}

func (s *joinUpdateStatement[T]) Where(preds ...anyPredicate) Builder {
	s.wheres = append(s.wheres, preds...)
	return s
}

func (s *joinUpdateStatement[T]) Build() (string, []any) {
	panic("Fail-Fast: JOIN UPDATE requires dialect; use sqlx execution or BuildDialect")
}

func (s *joinUpdateStatement[T]) BuildDialect(dialect persistent.Dialect) (string, []any) {
	if dialect == persistent.UnknownDialect {
		panic("Fail-Fast: dialect is unknown")
	}
	if len(s.joins) == 0 {
		panic("Fail-Fast: WithJoinsUpdate requires at least one join")
	}
	if len(s.sets) == 0 {
		panic("Fail-Fast: JOIN UPDATE requires at least one assignment")
	}

	base := inferBaseSource(s.joins)
	expect := reflect.TypeOf(*new(T))
	if base.entityType != expect {
		panic(fmt.Sprintf("Fail-Fast: JOIN UPDATE targets %s, but inferred base source is %s", expect, base.entityType))
	}

	allSources := collectJoinSources(s.joins)
	validateJoinAliases(allSources)

	setSQL, setArgs := renderJoinUpdateSets(base, s.sets)
	joinConds, joinArgs := renderJoinOnConds(s.joins)
	whereSQL, whereArgs := renderJoinWhere(base, allSources, s.wheres)

	switch dialect {
	case persistent.MySQLDialect:
		joinSQL, args := renderMySQLJoinChain(base, s.joins)
		args = append(args, setArgs...)
		args = append(args, whereArgs...)

		query := fmt.Sprintf("UPDATE %s %s SET %s", base.fromSQL(), joinSQL, strings.Join(setSQL, ", "))
		if whereSQL != "" {
			query += " WHERE " + whereSQL
		}
		return query, args

	case persistent.PostgresDialect:
		fromSQL := renderNonBaseSources(base, s.joins)
		conds, args := mergeCondArgs(joinConds, joinArgs, whereSQL, whereArgs)

		query := fmt.Sprintf("UPDATE %s SET %s FROM %s WHERE %s", base.fromSQL(), strings.Join(setSQL, ", "), fromSQL, conds)
		return query, append(setArgs, args...)

	case persistent.SQLiteDialect:
		fromSQL := renderNonBaseSources(base, s.joins)
		conds, args := mergeCondArgs(joinConds, joinArgs, whereSQL, whereArgs)
		query := fmt.Sprintf(
			"UPDATE %s SET %s WHERE EXISTS (SELECT 1 FROM %s WHERE %s)",
			base.fromSQL(),
			strings.Join(setSQL, ", "),
			fromSQL,
			conds,
		)
		return query, append(setArgs, args...)

	default:
		panic("Fail-Fast: unsupported dialect")
	}
}

type joinDeleteStatement[T entity.Entity] struct {
	joins  []JoinSpec
	wheres []anyPredicate
}

func (s *joinDeleteStatement[T]) seal() {}

func (s *joinDeleteStatement[T]) Where(preds ...anyPredicate) Builder {
	s.wheres = append(s.wheres, preds...)
	return s
}

func (s *joinDeleteStatement[T]) Build() (string, []any) {
	panic("Fail-Fast: JOIN DELETE requires dialect; use sqlx execution or BuildDialect")
}

func (s *joinDeleteStatement[T]) BuildDialect(dialect persistent.Dialect) (string, []any) {
	if dialect == persistent.UnknownDialect {
		panic("Fail-Fast: dialect is unknown")
	}
	if len(s.joins) == 0 {
		panic("Fail-Fast: WithJoinsDelete requires at least one join")
	}

	base := inferBaseSource(s.joins)
	expect := reflect.TypeOf(*new(T))
	if base.entityType != expect {
		panic(fmt.Sprintf("Fail-Fast: JOIN DELETE targets %s, but inferred base source is %s", expect, base.entityType))
	}

	allSources := collectJoinSources(s.joins)
	validateJoinAliases(allSources)

	joinConds, joinArgs := renderJoinOnConds(s.joins)
	whereSQL, whereArgs := renderJoinWhere(base, allSources, s.wheres)

	switch dialect {
	case persistent.MySQLDialect:
		joinSQL, args := renderMySQLJoinChain(base, s.joins)
		args = append(args, whereArgs...)

		query := fmt.Sprintf("DELETE %s FROM %s %s", base.name(), base.fromSQL(), joinSQL)
		if whereSQL != "" {
			query += " WHERE " + whereSQL
		}
		return query, append(joinArgs, args...)

	case persistent.PostgresDialect:
		fromSQL := renderNonBaseSources(base, s.joins)
		conds, args := mergeCondArgs(joinConds, joinArgs, whereSQL, whereArgs)
		query := fmt.Sprintf("DELETE FROM %s USING %s WHERE %s", base.fromSQL(), fromSQL, conds)
		return query, args

	case persistent.SQLiteDialect:
		fromSQL := renderNonBaseSources(base, s.joins)
		conds, args := mergeCondArgs(joinConds, joinArgs, whereSQL, whereArgs)
		query := fmt.Sprintf("DELETE FROM %s WHERE EXISTS (SELECT 1 FROM %s WHERE %s)", base.fromSQL(), fromSQL, conds)
		return query, args

	default:
		panic("Fail-Fast: unsupported dialect")
	}
}

func renderJoinUpdateSets[T entity.Entity](base querySource, sets []Assignment[T]) ([]string, []any) {
	var (
		out  []string
		args []any
	)
	for _, a := range sets {
		ids := uniqueSourceIDs(a.sourceIDs)
		if len(ids) == 0 && base.alias != "" {
			panic("Fail-Fast: JOIN UPDATE assignments must use source-bound Ref columns when base is aliased")
		}
		if len(ids) > 0 && (len(ids) != 1 || ids[0] != base.id) {
			panic("Fail-Fast: JOIN UPDATE assignments must target the base source only")
		}

		frag := a.build()
		if frag.Query == "" {
			continue
		}
		out = append(out, frag.Query)
		args = append(args, frag.Args...)
	}
	if len(out) == 0 {
		panic("Fail-Fast: JOIN UPDATE requires at least one assignment")
	}
	return out, args
}

func renderJoinOnConds(joins []JoinSpec) ([]string, []any) {
	var (
		conds []string
		args  []any
	)
	for _, j := range joins {
		frag := j.on.build()
		if frag.Query == "" {
			panic("Fail-Fast: JOIN ON must not be empty")
		}
		conds = append(conds, frag.Query)
		args = append(args, frag.Args...)
	}
	return conds, args
}

func renderJoinWhere(base querySource, sources map[sourceID]querySource, preds []anyPredicate) (string, []any) {
	var (
		parts []string
		args  []any
	)
	for _, p := range preds {
		if p == nil {
			panic("Fail-Fast: predicate must not be nil")
		}
		if len(p.sources()) == 0 && base.alias != "" {
			panic("Fail-Fast: JOIN WHERE requires source-bound Ref columns when base is aliased")
		}
		for _, sid := range p.sources() {
			if _, ok := sources[sid]; !ok {
				panic("Fail-Fast: predicate references unknown source")
			}
		}
		frag := p.build()
		if frag.Query == "" {
			continue
		}
		parts = append(parts, frag.Query)
		args = append(args, frag.Args...)
	}
	return strings.Join(parts, " AND "), args
}

func mergeCondArgs(joinConds []string, joinArgs []any, whereSQL string, whereArgs []any) (string, []any) {
	var (
		conds []string
		args  []any
	)
	conds = append(conds, joinConds...)
	args = append(args, joinArgs...)
	if whereSQL != "" {
		conds = append(conds, whereSQL)
		args = append(args, whereArgs...)
	}
	return strings.Join(conds, " AND "), args
}

func renderNonBaseSources(base querySource, joins []JoinSpec) string {
	seen := map[sourceID]struct{}{}
	var parts []string
	for _, j := range joins {
		if j.target.id == base.id {
			continue
		}
		if _, ok := seen[j.target.id]; ok {
			continue
		}
		seen[j.target.id] = struct{}{}
		parts = append(parts, j.target.fromSQL())
	}
	if len(parts) == 0 {
		panic("Fail-Fast: JOIN graph has no non-base sources")
	}
	return strings.Join(parts, ", ")
}

func renderMySQLJoinChain(base querySource, joins []JoinSpec) (string, []any) {
	registered := map[sourceID]querySource{
		base.id: base,
	}

	var (
		parts []string
		args  []any
	)

	for _, j := range joins {
		if _, ok := registered[j.target.id]; ok {
			panic("Fail-Fast: duplicate join source")
		}
		onFrag := j.on.build()
		if onFrag.Query == "" {
			panic("Fail-Fast: JOIN ON must not be empty")
		}

		var (
			hasTarget     bool
			hasRegistered bool
		)
		for _, sid := range uniqueSourceIDs(j.on.sourceIDs) {
			if sid == j.target.id {
				hasTarget = true
				continue
			}
			if _, ok := registered[sid]; ok {
				hasRegistered = true
			}
		}
		if !hasTarget {
			panic("Fail-Fast: JOIN ON must reference the join target")
		}
		if !hasRegistered {
			panic("Fail-Fast: JOIN ON must reference at least one already-joined source")
		}

		for _, src := range j.on.sources {
			if src.id == j.target.id {
				continue
			}
			if _, ok := registered[src.id]; !ok {
				panic("Fail-Fast: JOIN ON references a source that is not connected yet")
			}
		}

		parts = append(parts, fmt.Sprintf("%s %s ON %s", j.kind, j.target.fromSQL(), onFrag.Query))
		args = append(args, onFrag.Args...)
		registered[j.target.id] = j.target
	}

	return strings.Join(parts, " "), args
}

type rowValue struct {
	typ reflect.Type
	val any
}

type row struct {
	values  map[string]rowValue
	byColID map[string]string
}

type cellValue struct {
	typ reflect.Type
	val any
}

func (r *row) seal() {}

func (r *row) Get(col SelectCol) mo.Result[CellValue] {
	key, ok := r.byColID[resultColID(col)]
	if !ok {
		return mo.Err[CellValue](errors.New("dsl: row column not found"))
	}
	v := r.values[key]
	return mo.Ok[CellValue](cellValue{typ: v.typ, val: v.val})
}

func (r *row) MstGet(col SelectCol) CellValue {
	return r.Get(col).MustGet()
}

func (r *row) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	for k, v := range r.values {
		m[utils.JSONKey(k)] = v.val
	}
	return json.Marshal(m)
}

func (c cellValue) seal() {}

func (c cellValue) String() mo.Result[string] {
	v, ok := c.val.(string)
	if !ok {
		return mo.Errf[string]("dsl: expected string, got %T", c.val)
	}
	return mo.Ok(v)
}

func (c cellValue) MstString() string {
	return c.String().MustGet()
}

func (c cellValue) Float() mo.Result[float64] {
	v, ok := c.val.(float64)
	if !ok {
		return mo.Errf[float64]("dsl: expected float64, got %T", c.val)
	}
	return mo.Ok(v)
}

func (c cellValue) MstFloat() float64 {
	return c.Float().MustGet()
}

func (c cellValue) Int() mo.Result[int] {
	v, ok := c.val.(int)
	if !ok {
		return mo.Errf[int]("dsl: expected int, got %T", c.val)
	}
	return mo.Ok(v)
}

func (c cellValue) MstInt() int {
	return c.Int().MustGet()
}

func (c cellValue) Int64() mo.Result[int64] {
	v, ok := c.val.(int64)
	if !ok {
		return mo.Errf[int64]("dsl: expected int64, got %T", c.val)
	}
	return mo.Ok(v)
}

func (c cellValue) MstInt64() int64 {
	return c.Int64().MustGet()
}

func (c cellValue) Bool() mo.Result[bool] {
	v, ok := c.val.(bool)
	if !ok {
		return mo.Errf[bool]("dsl: expected bool, got %T", c.val)
	}
	return mo.Ok(v)
}

func (c cellValue) MstBool() bool {
	return c.Bool().MustGet()
}

func (c cellValue) Time() mo.Result[time.Time] {
	v, ok := c.val.(time.Time)
	if !ok {
		return mo.Errf[time.Time]("dsl: expected time.Time, got %T", c.val)
	}
	return mo.Ok(v)
}

func (c cellValue) MstTime() time.Time {
	return c.Time().MustGet()
}

type resultColInfo struct {
	base      string
	qualified string
	typ       reflect.Type
	colID     string
}

func getResultColInfo(col SelectCol) resultColInfo {
	if c, ok := col.(interface {
		resultBaseName() string
		resultQualifiedName() string
		resultType() reflect.Type
	}); ok {
		return resultColInfo{
			base:      c.resultBaseName(),
			qualified: c.resultQualifiedName(),
			typ:       c.resultType(),
			colID:     resultColID(col),
		}
	}

	return resultColInfo{
		base:      normalizeAggKey(col.SelectSQL()),
		qualified: "",
		typ:       nil,
		colID:     resultColID(col),
	}
}

func resultColID(col SelectCol) string {
	var parts []string
	for _, sid := range col.selectSourceIDs() {
		parts = append(parts, strconv.FormatInt(int64(sid), 10))
	}
	return fmt.Sprintf("%t|%s|%s", col.isAggregate(), strings.Join(parts, ","), col.SelectSQL())
}

func (a Attribute[T]) resultBaseName() string {
	return a().Name()
}

func (a Attribute[T]) resultQualifiedName() string {
	return ""
}

func (a Attribute[T]) resultType() reflect.Type {
	return a().Type()
}

func (r Ref[T]) resultBaseName() string {
	return r.attr().Name()
}

func (r Ref[T]) resultQualifiedName() string {
	return fmt.Sprintf("%s_%s", r.src.name(), r.attr().Name())
}

func (r Ref[T]) resultType() reflect.Type {
	return r.attr().Type()
}

func (a aggregateFunc) resultBaseName() string {
	return normalizeAggKey(a.expr)
}

func (a aggregateFunc) resultQualifiedName() string {
	return normalizeAggKey(a.expr)
}

func (a aggregateFunc) resultType() reflect.Type {
	return a.resultTyp
}

func normalizeAggKey(expr string) string {
	e := strings.TrimSpace(expr)
	open := strings.IndexByte(e, '(')
	close := strings.LastIndexByte(e, ')')
	if open <= 0 || close <= open {
		return strings.ToLower(strings.ReplaceAll(e, " ", "_"))
	}

	fn := strings.ToLower(strings.TrimSpace(e[:open]))
	arg := strings.TrimSpace(e[open+1 : close])
	if arg == "*" || arg == "" {
		return fn
	}
	if dot := strings.LastIndexByte(arg, '.'); dot >= 0 {
		arg = arg[dot+1:]
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return fn
	}
	return fn + "_" + arg
}
