<p align="center">
  <strong>goat</strong> — the single source of truth for your model.
  <br/>
  <em>Define once, run it across every layer — web, validation, SQL, persistence.</em>
  <br/>
  <br/>
  <a href="https://github.com/kcmvp/goat/blob/main/LICENSE">
    <img alt="GitHub" src="https://img.shields.io/github/license/kcmvp/goat"/>
  </a>
  <a href="https://pkg.go.dev/github.com/kcmvp/goat">
    <img src="https://pkg.go.dev/badge/github.com/kcmvp/goat.svg" alt="Go Reference"/>
  </a>
  <a href="https://github.com/kcmvp/goat/blob/main/.github/workflows/ci.yml" rel="nofollow">
     <img src="https://img.shields.io/github/actions/workflow/status/kcmvp/goat/ci.yml?branch=main" alt="Build" />
  </a>
  <a href="https://app.codecov.io/gh/kcmvp/goat" ref="nofollow">
    <img src ="https://img.shields.io/codecov/c/github/kcmvp/goat" alt="coverage"/>
  </a>
</p>

# goat

**goat** turns your entity struct into the **single source of truth** that
runs across every layer of your application. Define it once — goat derives the
DDL, the schema mappings, the web request contract, and the SQL from that one
struct. The same definition flows from the HTTP boundary to the database row;
no magic strings, no duplicate DTOs, no drift between layers.

## Declarative by design

**You declare the model. goat derives the rest.**

One struct unlocks every layer — the DDL, the schema mappings, the web
contract, and the SQL. The same declaration is the source of truth across
them all, so a change in one place is a change everywhere. No hand-written
DTOs, no separate migration files, no drift.

goat gives you the freedom to project that single truth into whatever shape
each layer needs — a request payload, a query, a table — without ever
redefining the model.

## Modules

goat is a thin layered stack; each layer depends only on the one below it.

| Layer | Package | Responsibility |
|---|---|---|
| Web | [`web`](./web/README.md) | `View` / `ValueObject` — JSON validation for gin / echo / fiber. |
| Validation | [`validator`](./validator) | L1–L3 field validators merged into views. |
| Persistence | [`sqlx`](./sqlx/README.md) | `database/sql` adapter: sessions, dialects, PO INSERT, row scanning. |
| Query | [`dsl`](./dsl/README.md) | Functional SQL builder: `Select`/`Update`/`Delete`, predicates, JOINs, aggregates. |
| Carrier | [`record`](./record) | Neutral `ValueRecord` bridging web and SQL. |
| Model | [`entity`](./entity) | The `Entity` interface (`TableName() string`). |
| Generator | [`internal/generator`](./internal/generator/README.md) | `strsch gen` schema code + `strsch schema dump` DDL rendering. |
| CLI | [`cmd/strsch`](./cmd/strsch) | The `strsch` command-line entry point. |

## Quick start

### 1. Define an entity

```go
package models

import (
	"time"

	"github.com/kcmvp/goat/entity"
)

type Order struct {
	ID        string    `db:"id"`
	Status    int       `db:"status"`
	IsPaid    bool      `db:"is_paid"`
	CreatedAt time.Time `db:"created_at"`
}

func (Order) TableName() string { return "orders" }

var _ entity.Entity = Order{}
```

### 2. Generate DDL & schema

```bash
go install github.com/kcmvp/goat/cmd/strsch@latest

strsch gen ./models          # writes models/strsch_gen.go (column handles)
strsch schema dump ./models  # emits CREATE TABLE DDL
```

### 3. VO ↔ Record ↔ PO ↔ SQL

```go
import (
	"net/http"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/sqlx"
	"github.com/kcmvp/goat/web"
)

// ── Write: VO → Record → PO → SQL ──
view := web.ViewFor[models.Order](
	models.OrderSch.ID,
	models.OrderSch.Status,
	models.OrderSch.IsPaid,
)
vo := view.Validate(`{"id":"ORD-1","status":1,"is_paid":true}`).MustGet()

db, _ := sqlx.Open("mysql", dsn)

// INSERT
po, _ := sqlx.POFromRecord[models.Order](vo.ToRecord())
sqlx.SaveContext(ctx, po)

// UPDATE — SET is driven by the record; WHERE is written explicitly.
as, _ := sqlx.AssignmentsFromRecord[models.Order](vo.ToRecord())
sqlx.ExecContext(ctx, dsl.Update[models.Order]().
	Set(as...).
	Where(dsl.Eq(models.OrderSch.ID, "ORD-1")))

// ── Read: SQL → Record → JSON response ──
rows, _ := sqlx.QueryRowsContext(ctx, dsl.Select[models.Order](
	models.OrderSch.ID, models.OrderSch.Status,
).Where(dsl.Eq(models.OrderSch.IsPaid, true)).
	OrderBy(models.OrderSch.CreatedAt, dsl.Desc).
	Limit(10))

// record.ValueRecord implements json.Marshaler, so rows encode directly
// into a snake_case JSON array with no manual mapping.
_ = json.NewEncoder(w).Encode(rows) // 200 OK
```

## Highlights

- **Compile-time SQL lifecycle** — trait-based builder state machine encoded in
  the type system. `Update[T]()` cannot `Build()` without `Set(...)`.
- **Functional predicates** — `dsl.And` / `dsl.Or` make precedence explicit;
  views and records are immutable values.
- **Source-bound JOINs** — `OrderSch.As("o")` yields refs that render as
  `o.id`; mixing sources in one `Select` is rejected at build time.
- **DDL from the single source of truth** — `strsch schema dump` emits
  `CREATE TABLE` for MySQL / Postgres / SQLite from the same struct.
- **Generated schema metadata** — all column handles are emitted into
  `strsch_gen.go`; no runtime reflection to resolve column names or types.
- **Driver-agnostic core** — `dsl` outputs `(string, []any)`. Use the bundled
  `sqlx` adapter or feed the result into any executor.

## Documents

Detailed contracts per module:

- [`dsl/README.md`](./dsl/README.md) — SQL builder, predicates, JOINs, aggregates, GROUP BY / HAVING.
- [`sqlx/README.md`](./sqlx/README.md) — sessions, dialects, PO insert, row scanning, placeholder rewriting.
- [`web/README.md`](./web/README.md) — `View` / `ValueObject`, validators, gin / echo / fiber middleware.
- [`internal/generator/README.md`](./internal/generator/README.md) — the three-tag contract (`db`/`ddl`/`comment`), default rules, `strsch schema dump` output.
