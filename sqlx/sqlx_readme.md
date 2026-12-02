# sqlx Package Conventions (Execution / Persistence Adapter)

`sqlx` is the adapter layer that connects the pure DSL (`dsl`) with `database/sql`.

It is responsible for:

- carrying dialect metadata through execution context (`Session`)
- executing DSL builders (`Builder`) through `database/sql`
- materializing results as `dsl.Row`
- handling driver-specific details that must not leak into `dsl`

## Design Principles

- Keep `dsl` pure (no `database/sql`, no driver-specific placeholder rules).
- Keep execution and persistence concerns here.
- Prefer explicit, minimal entry points and avoid exposing "wrap" APIs that encourage bypassing conventions.

## Dialect Handling

- Dialects are represented by `persistent.Dialect`.
- `sqlx.DetectDialect(driverName)` maps a driver name into a coarse dialect.

`Session` carries:

- the inferred dialect
- the original driver name (best-effort)
- a `runner` (either `*sql.DB` or `*sql.Tx`)

## Placeholders (Postgres)

DSL renders value placeholders as `?`.

Some Postgres drivers require `$1..$n` numbered placeholders.

`sqlx` rewrites placeholders only when:

- dialect is `persistent.PostgresDialect`, and
- the query contains `?`

The rewrite is conservative and skips `?` that appear inside:

- single-quoted strings: `'...'` (including `''` escapes)
- double-quoted identifiers: `"..."` (including `""` escapes)
- line comments: `-- ... \n`
- block comments: `/* ... */`
- dollar-quoted strings: `$$...$$` and `$tag$...$tag$`

## Result Materialization

`sqlx` materializes `database/sql` rows into `dsl.Row`:

- The builder must expose selected column metadata via `dsl.Cols(b)`.
- `sqlx` uses `dsl.ResultType(col)` to choose typed scan targets when possible.

This reduces runtime type conversion during result access:

- `CellValue` readers (`String/Int/Time/...`) can be strict and return errors instead of performing implicit conversions.

## Raw Access

`QueryContext` returns `*sql.Rows` and is an escape hatch for:

- streaming large result sets
- custom scanning logic

Most application code should prefer:

- `QueryRowsContext` (returns `[]dsl.Row`)
- `QueryRowContext` (returns `dsl.Row`)

## Planned: VO / PO Pipeline (Insert)

This repository is moving toward a clear boundary:

- VO (View Object) belongs to `web` (JSON boundary)
- PO (Persist Object) belongs to `sqlx` (persistence boundary)

Insert support is expected to consume a PO that preserves presence semantics:

- missing (omit column, allow DB defaults)
- present-null (insert NULL)
- present-value

Binding (VO -> PO) must be explicit and allowlist-driven.

## JSON Key Boundary

`sqlx` does not define or own JSON key naming.

- JSON key normalization belongs to the `web` layer.
- The current project-wide JSON convention is `snake_case`.
- Schema metadata in `dsl` still uses logical attribute names such as `ID` and `CustomerID`.

That means the boundary works as follows:

- `web` accepts JSON keys such as `id` and `customer_id`
- `web.ValueObject.ToRecord()` hands those values to the SQL layer as a neutral `record.ValueRecord`
- `sqlx.POFromRecord()` maps each record entry back to a DSL attribute (probing `Name()` then `Column()`)
- `sqlx.POFromMap()` only consumes DSL logical names (`Mapping.Name()`), not raw JSON keys

This keeps persistence logic independent from HTTP / JSON conventions.

## Row JSON Output

`sqlx` materializes query results as `dsl.Row`, and `dsl.Row` implements `MarshalJSON()`.

- When a row is encoded to JSON, its output keys follow the same project-wide `snake_case` convention
- Plain selected attributes use `snake_case(Mapping.Name())`
- JOIN-disambiguated keys such as `o_ID` become `o_id`
- Aggregate keys such as `count_id` remain `count_id`

Applications should rely on this behavior when returning `dsl.Row` directly from web handlers.
If a response needs reshaping, renaming, hiding fields, or nesting, the web layer should convert `Row -> VO` explicitly before encoding.
