# sqlx — execution & persistence

`sqlx` connects the pure SQL builder [`dsl`](../dsl/README.md) to
`database/sql`: it runs builders, materializes rows, persists value objects, and
absorbs the driver differences — so your query code stays portable across MySQL,
Postgres, and SQLite.

When you have a `dsl` builder and want it to actually hit a database, this is the
package you reach for.

## Quick start

```go
db, err := sqlx.Open("mysql", dsn) // the driver name + DSN you'd pass to database/sql
if err != nil {
    return err
}

// INSERT — build a PO from a value record, then save it.
po, err := sqlx.POFromRecord[models.Order](rec)
res, err := db.SaveContext(ctx, po)

// UPDATE — SET is driven by the record; you supply the WHERE.
as, err := sqlx.AssignmentsFromRecord[models.Order](rec)
_, err = db.ExecContext(ctx, dsl.Update[models.Order]().Set(as...).
    Where(dsl.Eq(models.OrderSch.ID, id)))

// SELECT — rows come back as JSON-ready value records.
rows, err := db.QueryRowsContext(ctx, dsl.Select[models.Order](
    models.OrderSch.ID, models.OrderSch.Status,
).Where(dsl.Eq(models.OrderSch.IsPaid, true)))
```

## Running a statement

Every builder runs through one of three entry points:

| What you have | What to call |
|---|---|
| a `*sqlx.DB` | `db.ExecContext(ctx, b)`, `db.QueryRowsContext(ctx, b)`, ... |
| a `*sqlx.Tx` | the same methods on the transaction |
| a session carried in the `context` | the package-level `sqlx.ExecContext(ctx, b)`, `sqlx.QueryRowsContext(ctx, b)`, ... |

The package-level helpers read the session from the context, which makes them a
convenient way to thread dialect + connection through a call chain:

```go
ctx = sqlx.WithSession(ctx, db.Session())
rows, err := sqlx.QueryRowsContext(ctx, b)
```

If no session is bound, these helpers panic — bind one with `sqlx.WithSession`
first, or just call the method on `db` / `tx` directly.

## Transactions

```go
tx, err := db.BeginTx(ctx, nil)
if err != nil {
    return err
}
defer tx.Rollback() // a no-op once Commit has succeeded

if _, err := tx.SaveContext(ctx, po); err != nil {
    return err
}
return tx.Commit()
```

`db.Raw()` / `tx.Raw()` hand you the underlying `*sql.DB` / `*sql.Tx` when you
need to step outside the adapter.

## Reading rows

| Method | Returns | Use when |
|---|---|---|
| `QueryRowsContext` | `[]*record.ValueRecord` | the common case — a materialized result set |
| `QueryRowContext` | `*record.ValueRecord` | exactly one row |
| `QueryContext` | `*sql.Rows` | escape hatch: streaming a large result set or custom scanning |

Rows are materialized using the builder's selected-column metadata, so the typed
readers (`String` / `Int` / `Time` / ...) can be strict and return an error
instead of guessing at an implicit conversion. Prefer the materialized helpers,
and reach for `QueryContext` only when you truly want raw `database/sql`.

## Writing: the PO

A `PO` (persist object) is an ordered set of entity attributes, where each field
is in one of three states:

- **absent** — the column is omitted, so database defaults apply
- **present-NULL** — the column is written as `NULL`
- **present-value** — the column is written with its value

That is what lets one `PO` drive both a full `INSERT` and a partial `UPDATE`.

Build one from whichever shape you already have:

| From | Constructor |
|---|---|
| a `web` `ValueObject` (via `ToRecord()`) | `POFromRecord[T](rec, attrs...)` — probes `Name()` then `Column()`, and skips attributes the record does not carry |
| a plain map keyed by logical name | `POFromMap[T](m, attrs...)` |
| a database row | `POFromRow[T](row, attrs...)` — every attribute is required |
| nothing yet | `POOf[T](attrs...)`, then set fields yourself |

With no explicit `attrs`, `POFromRecord` and `AssignmentsFromRecord` use every
attribute registered for `T`.

Insert one row, or many in a single statement:

```go
res, err := db.SaveContext(ctx, po)          // single row
res, err = db.SaveAllContext(ctx, po1, po2)  // one multi-row statement
```

For an `UPDATE`, take the `SET` from the record and write the `WHERE` yourself —
an object can only drive the `SET` side:

```go
as, err := sqlx.AssignmentsFromRecord[models.Order](rec)
b := dsl.Update[models.Order]().Set(as...).Where(dsl.Eq(models.OrderSch.ID, id))
_, err = db.ExecContext(ctx, b)
```

## Dialects & placeholders

`sqlx.DetectDialect(driverName)` maps a driver name to a coarse dialect, and the
session carries that dialect (plus the original driver name) through execution.

`dsl` always renders value placeholders as `?`. When the dialect is Postgres,
`sqlx` rewrites them to `$1..$n` — but only the ones that are really
placeholders. It conservatively skips `?` inside:

- single-quoted strings: `'...'` (including `''` escapes)
- double-quoted identifiers: `"..."` (including `""` escapes)
- line comments: `-- ...`
- block comments: `/* ... */`
- dollar-quoted strings: `$$...$$` and `$tag$...$tag$`

## JSON output

`record.ValueRecord` implements `json.Marshaler`, so a query result encodes
straight to JSON:

- keys follow the project-wide `snake_case` convention
- a plain selected attribute uses `snake_case(Name())` — `ID` → `id`
- a JOIN-disambiguated column such as `o_ID` becomes `o_id`
- an aggregate such as `count_id` stays `count_id`

That means an HTTP handler can return `rows` directly. When a response needs
reshaping, renaming, hiding fields, or nesting, convert the record into a `web`
view object first, rather than reshaping it at the SQL layer.
