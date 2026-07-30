# Join Design (Draft)

This document captures the agreed design decisions for adding JOIN capability to `strsql`.
It is intentionally implementation-oriented and focuses on strict correctness, fail-fast validation, and minimal user mental overhead.

## Goals

- Keep current single-table DSL intact (`Select[T]`, `Update[T]`, `Delete[T]`).
- Provide JOIN for `SELECT/UPDATE/DELETE` without coupling to any DB driver/executor.
- Preserve explicitness: no silent guessing when SQL would be ambiguous.
- Maintain strong compile-time constraints where possible, and use runtime fail-fast where Go cannot encode constraints (notably `source` identity).

## Key Concepts

### Entity (existing)

- Business entity type, mapped to a DB table via:
  - `type Entity interface { TableName() string }`

### Source (new)

`Source` represents a query-local table instance (i.e., a table occurrence in a query). This is different from `Entity`:

- Multiple `Source` instances can point to the same `Entity`:
  - self-join
  - joining the same table multiple times with different roles

Alias is optional, but required when ambiguity would occur (fail-fast).

### SourceID (new, internal)

- A query-local, private unique ID (e.g., incremental integer).
- Identity is not derived from alias.
- Alias is only for SQL rendering / disambiguation.

Rationale:

- `Entity` cannot distinguish multiple sources of the same table.
- `alias` is optional and should not be forced into identity.

### Attribute[T] (existing)

- Schema-level metadata for a column (no source binding).
- Valid for single-table DSL.

### Ref[T] (new)

- A source-bound column reference for JOIN DSL.
- Produced by binding a `Source[T]` with an `Attribute[T]`.
- Carries `sourceID` (private) + column metadata.

Intended usage:

- Single-table: `ProductSch.ID`
- JOIN: `p := ProductSch.As("p"); p.ID` where `p.ID` is `Ref[Product]`

### ColOf[T] (new)

Minimal compile-time bridge so that existing predicate builders (`Eq/Gt/Lt/...`) can accept both:

- `Attribute[T]` (single-table)
- `Ref[T]` (join-table)

Shape:

```go
type Col interface {
    SQLCol() string
    ColType() reflect.Type
    colSeal() seal
}

type ColOf[T Entity] interface {
    Col
    colMeta() Mapping[T]
}
```

Notes:

- `colMeta() Mapping[T]` carries the entity-typed column metadata used by helpers for type validation.
- Both `Attribute[T]` and `Ref[T]` implement `ColOf[T]`.

### SelectCol (existing)

`SelectCol` remains the only public concept for SELECT projections:

- normal columns (`Attribute[T]` / `Ref[T]`)
- aggregate expressions (`Count/Sum/...`)

No additional public concept like `Projection` is introduced.

## Alias Rules (Fail-Fast)

Alias is optional by default.

Fail-fast is triggered when alias is required for correctness:

- If a query contains multiple sources of the same `Entity` / table:
  - each such `Source` must have an explicit alias via `As("...")`
  - otherwise fail-fast with actionable guidance:
    - suggest `p := ProductSch.As("p")`, `gp := ProductSch.As("gp")`

Alias uniqueness:

- within one statement, aliases must be unique (fail-fast).

## Join ON Condition

JOIN `ON` is not modeled as `Where` predicate. It has its own minimal expression type.

### OnExpr (new, narrow)

- A narrow type dedicated to JOIN `ON`.
- Kept separate from future `Expr` for `HAVING` to avoid premature unification.

### OnEq (new)

Minimal v1 API:

```go
func OnEq[T1, T2 Entity](left Ref[T1], right Ref[T2]) OnExpr
```

Fail-fast rules:

- left and right must belong to different `sourceID` (no accidental self-reference without alias).
- type compatibility is validated (using column reflect.Type).

## JoinSpec (new, value object)

JOINs are expressed as pure values and attached to statements.

```go
type JoinKind uint8

const (
    InnerJoinKind JoinKind = iota + 1
    LeftJoinKind
)

type JoinSpec struct {
    kind JoinKind
    to   anySource
    on   OnExpr
}
```

Constructor functions:

```go
func InnerJoin[T Entity](to Source[T], on OnExpr) JoinSpec
func LeftJoin[T Entity](to Source[T], on OnExpr) JoinSpec
```

Notes:

- No `RightJoin` (can be expressed by swapping sources); v1 keeps API minimal.
- No alias is forced unless ambiguity arises (see Alias Rules).

## Join Attachment: WithJoins(...)

JOIN is attached to a statement via `WithJoins(joins ...JoinSpec)`.

This preserves consistency with current DSL style: statement entry points remain `Select/Update/Delete`.

## Join SELECT Builder

JOIN SELECT uses `Ref[T]` for columns and keeps `SelectCol` for projections.

### Select Rules (Agreed)

In JOIN mode:

- `Select(cols ...SelectCol)` can be called multiple times.
- **A single Select call must not mix sources** (fail-fast).

Allowed forms for one `Select(...)` call:

- All are non-aggregate `Ref[...]` with the same `sourceID`
- OR all are aggregate expressions (e.g., `Count()`, `Sum(...)`)

Disallowed (v1):

- mixing multiple sources in one `Select(...)` call
- mixing non-aggregate columns and aggregate expressions in one `Select(...)` call
- using bare `Attribute[T]` (source-less) inside JOIN mode

Example:

```go
WithJoins(
    InnerJoin(oi, OnEq(o.ID, oi.OrderID)),
).
    Select(o.ID, o.CustomerID).
    Select(oi.Quantity).
    Select(Count())
```

Fail-fast example (mixed source in one Select):

```go
Select(o.ID, oi.Quantity) // panic: mixes columns from multiple sources
```

## Join WHERE / Predicates

Existing predicate builders remain (e.g., `Eq/Gt/Lt/In/Like/...`).

Key requirement:

- In JOIN mode, predicates must carry private `sourceIDs()` metadata for source registry validation.
- `sourceIDs()` is private (package-internal), not part of the public DSL surface.

Validation:

- When building SQL, ensure every referenced `sourceID` has been registered in the join graph.

## Join GROUP BY / HAVING

### GROUP BY

JOIN `GROUP BY` accepts only source-bound non-aggregate columns:

- allowed:
  - `Ref[T]`

- disallowed:
  - aggregate expressions
  - bare `Attribute[T]`

Reason:

- JOIN validation depends on `sourceID`
- bare `Attribute[T]` has no query-local source identity

### Automatic GROUP BY inference

If a JOIN `SELECT` contains both:

- non-aggregate columns
- aggregate expressions

and the user does not call `GroupBy(...)`, the builder automatically groups by all selected non-aggregate columns.

If the user does call `GroupBy(...)`, it must include all selected non-aggregate columns; otherwise fail-fast.

This keeps the DSL concise while still preserving explicit override behavior.

### HAVING

HAVING is modeled as expression comparison, not as a separate aggregate-specific API family.

Agreed direction:

- reuse the comparison vocabulary (`Eq/Gt/Lt/...`)
- introduce expression-aware helpers for `SelectCol` expressions

Current API shape:

```go
func ExprEq(expr SelectCol, val any) anyPredicate
func ExprNotEq(expr SelectCol, val any) anyPredicate
func ExprGt(expr SelectCol, val any) anyPredicate
func ExprGte(expr SelectCol, val any) anyPredicate
func ExprLt(expr SelectCol, val any) anyPredicate
func ExprLte(expr SelectCol, val any) anyPredicate
```

Examples:

```go
WithJoins(
    InnerJoin(p.Source(), OnEq(oi.ProductID, p.ID)),
).
    Select(oi.OrderID).
    Select(Sum(oi.Quantity)).
    Having(ExprGt(Sum(oi.Quantity), 10))
```

Validation rules:

- HAVING requires either aggregate selections or an effective `GROUP BY`
- every referenced `sourceID` in HAVING must exist in the join graph
- source-less expressions are rejected in JOIN HAVING

Implication:

- `COUNT(*)` is valid in SELECT
- but `COUNT(*)` is rejected in JOIN HAVING because it does not carry source metadata

## Join UPDATE / DELETE

We keep current entry points and add `WithJoins(...)`.

### Target inference (Agreed)

For `Update[T]()` / `Delete[T]()` with joins:

- Attempt to infer the target source from the join graph.
- If `T` appears as a single source in the statement: proceed.
- If `T` appears as multiple sources: fail-fast (ambiguous target) and suggest using `As(...)` to make sources explicit.

Example ambiguity:

- joining `products` twice (`p` and `gp`) and calling `Update[Product]()` is ambiguous and must fail-fast.

Dialect note:

- JOIN UPDATE SQL shape differs across sqlite/mysql/pg; the core builder should produce a statement structure, and SQL rendering may depend on dialect.

## Aggregate Aliases

- Aggregate expressions may support optional `.As(name)` (output alias only).
- Do not depend on SELECT alias resolution for semantics (`HAVING/ORDER BY` should reference expressions, not aliases) to keep cross-dialect behavior stable.

## Expected Developer Checklist (Implementation)

- Introduce `Source[T]`, internal `sourceID`, and `Ref[T]`.
- Extend generator template to provide `Sch.As(alias)` returning a view of `Ref[T]`.
- Add `ColOf[T]` bridge and adapt predicate builders to accept `ColOf[T]` (Attribute/Ref).
- Implement `OnExpr` and `OnEq`.
- Implement `JoinSpec` + `WithJoins(...)` for statements.
- Implement JOIN SELECT projection rules (no mixed source per Select call).
- Add fail-fast errors with actionable messages (suggest `As(...)`).
