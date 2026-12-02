# dsl — the SQL builder

`dsl` is the pure SQL-building layer of goat. It turns generated column handles
(`OrderSch.ID`, ...) into `(sql string, args []any)` pairs. It has no
`database/sql` dependency and knows nothing about drivers — execution lives in
[`sqlx`](../sqlx/README.md).

## Entry points

| Statement | Entry | Notes |
|---|---|---|
| Single-table SELECT | `dsl.Select[T](cols...)` | `cols` defaults to `SELECT *`; aggregates allowed |
| JOIN SELECT | `dsl.WithJoins(joins...)` | source-bound refs only |
| UPDATE | `dsl.Update[T]()` | `Set(...)` is required before `Build()` |
| DELETE | `dsl.Delete[T]()` | |
| JOIN UPDATE | `dsl.WithJoinsUpdate[T](joins...)` | dialect-aware rendering |
| JOIN DELETE | `dsl.WithJoinsDelete[T](joins...)` | dialect-aware rendering |

Every builder ends in `Build() (string, []any)`.

## Columns & aggregates

Plain columns are generated `Attribute[T]` values from `strsch gen` output
(`models.OrderSch.ID`). Aggregates take a `ColOf[T]` (an `Attribute[T]` or a
source-bound `Ref[T]`):

| Function | SQL |
|---|---|
| `Count[T](attr?)` | `COUNT(*)` or `COUNT(col)` |
| `Sum[T](attr)` | `SUM(col)` — numeric only |
| `Max[T](attr)` / `Min[T](attr)` | |
| `Avg[T](attr)` | `AVG(col)` — numeric only |

## Predicates & combinators

`Eq`, `NotEq`, `Gt`, `Gte`, `Lt`, `Lte`, `Like`, `NotLike`, `In`, `NotIn`,
`Between`, `IsNull`, `IsNotNull`. Each takes a `ColOf[T]` and a value whose
matching the column type.

`And` / `Or` combine predicates with explicit grouping:

```go
dsl.Select[Order]().Where(
    dsl.Or(
        dsl.Eq(OrderSch.ID, "O-A"),
        dsl.And(
            dsl.NotEq(OrderSch.ID, "O-B"),
            dsl.Like(OrderSch.ID, "%O-C%"),
        ),
    ),
)
```

For HAVING-style expression comparisons, use the `Expr*` family (`ExprEq`, `ExprGt`,
...) which accept any `SelectCol` (including aggregates).

## GROUP BY & HAVING

- Without an explicit `GroupBy(...)`, a SELECT mixing aggregate and non-aggregate columns
  auto-groups by all selected non-aggregate columns.
- With an explicit `GroupBy(...)`, every selected non-aggregate column must be
  included, otherwise the builder fails fast.
- `Having(exprPreds...)` accepts `Expr*` predicates so aggregates can be reused directly.

## JOIN

JOIN queries use source-bound refs. `Attribute[T]` is schema-level and has no
query-local identity; bind it to a `Source[T]`:

```go
oi := OrderItemSch.As("oi")   // ProductRefs{ID, OrderID, ProductID, Quantity, UnitPrice}
p := ProductSch.As("p")

sql, args := dsl.WithJoins(
    dsl.InnerJoin(p.Source(), dsl.OnEq(oi.ProductID, p.ID)),
).Select(oi.OrderID, oi.Quantity).
    Select(p.Name).
    Select(dsl.Sum(oi.Quantity)).
    Having(dsl.ExprGt(dsl.Sum(oi.Quantity), 10)).
    Build()
```

`Refs are created via generated methods on the `<Entity>Schema`:

- `<Entity>Sch.Refs()` — unaliased source.
- `<Entity>Sch.As("alias")` — aliased source; required when the same entity appears
  more than once (fail-fast otherwise).

**Rules (fail-fast):**

- Each `Select(...)` call must not mix multiple sources, nor mix aggregate and
  non-aggregate expressions.
- JOIN `GroupBy`/`Having` require source-bound columns.
- Every referenced source must be connected in the join graph.
- `COUNT(*)` is allowed in SELECT but not in JOIN `Having` (no source metadata).

`InnerJoin` / `LeftJoin` build `JoinSpec` values; `OnEq(left, right)` builds the
ON expression.

## Dialect-aware JOIN UPDATE/DELETE

`WithJoinsUpdate` / `WithJoinsDelete` produce one DSL surface; the rendered SQL
varies by dialect (MySQL `UPDATE ... JOIN` vs Postgres `UPDATE ... FROM`, etc.).
Recommended execution path is through `sqlx`, which reads the dialect from the
session and calls `BuildDialect(dialect)` when the builder supports it, falling
back to `Build()`.

## Fail-fast style

Constraint violations panic at build time with actionable messages:

- type mismatch between a value and its column
- empty alias or non-unique alias
- disconnected JOIN ON graph
- invalid GROUP BY / HAVING usage
- `Set` required before `Update.Build()`

## Internal conventions (for contributors)

- `dsl.go` is the public contract file — entry functions, traits, and value types
  only. No private implementation.
- `dsl_impl.go` holds all concrete builder types, rendering, and validation.
- Every exported interface includes an unexported `seal()` method — they are typing
  contracts, not extension points. Instances come only from `dsl` entry
  functions.
- `Of[T]` declares generated column metadata; application code consumes the returned
  `Attribute[T]` values, it does not call `Of` directly.
- `Cols(b Builder)` and `ResultType(col)` expose selected-column metadata for
  adapters (`sqlx`); application code rarely needs them.
