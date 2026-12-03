<p align="center">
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

<p align="center">
  <strong>goat is a Model-Driven paradigm</strong> — the model is the source; everything else is derived.
</p>

## Declarative and functional by design

One struct unlocks every layer — the DDL, the schema mappings, the web
contract, and the SQL. The same declaration is the source of truth across
them all, so a change in one place is a change everywhere. No hand-written
DTOs, no separate migration files, no drift.

## Modules & Layers

| Layer | Package | Responsibility |
|---|---|---|
| Web | [`web`](./web/README.md) | `View` / `ValueObject` — JSON validation for gin / echo / fiber. |
| Validation | [`validator`](./validator) | Data for views and model. |
| Data access | [`dsl`](./dsl/README.md) / [`sqlx`](./sqlx/README.md) | `dsl` — Select / Update / Delete; `sqlx` — Insert + execute |
| Carrier (DTO) | [`record`](./record) | Neutral `ValueRecord` bridging web and SQL. |
| Model | [`entity`](./entity) | The `Entity` interface (`TableName() string`). |
| Generator | [`internal/generator`](./internal/generator/README.md) | `strsch gen` schema code + `strsch schema dump` DDL rendering. |
| CLI | [`cmd/strsch`](./cmd/strsch) | The `strsch` command-line entry point. |

## Highlights

- **Flexible and safe** — a functional, immutable builder: `dsl.And` / `dsl.Or`
  make precedence explicit, `Update[T]()` cannot `Build()` without `Set(...)`,
  and source-bound JOINs (`OrderSch.As("o")`) render as `o.id`.
- **DDL from the single source of truth** — `strsch schema dump` emits
  `CREATE TABLE` for MySQL / Postgres / SQLite from the same struct.
- **Generated schema metadata** — all column handles are emitted into
  `strsch_gen.go`; no runtime reflection to resolve column names or types.
- **Driver-agnostic core** — `dsl` outputs `(string, []any)`. Use the bundled
  `sqlx` adapter or feed the result into any executor.
- **Out-of-the-box framework integration** — gin / echo / fiber adapters that
  erase the framework differences behind one `View` / `ValueObject` API.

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
	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/sqlx"
	"github.com/kcmvp/goat/web"
)

db, _ := sqlx.Open("mysql", dsn)

// ── Write: VO → Record → PO → SQL ──
view := web.ViewFor[models.Order](
	models.OrderSch.ID,
	models.OrderSch.Status,
	models.OrderSch.IsPaid,
)
vo := view.Validate(`{"id":"ORD-1","status":1,"is_paid":true}`).MustGet()

// INSERT
po, _ := sqlx.POFromRecord[models.Order](vo.ToRecord())
db.SaveContext(ctx, po)

// UPDATE — SET is driven by the record; WHERE is written explicitly.
as, _ := sqlx.AssignmentsFromRecord[models.Order](vo.ToRecord())
db.ExecContext(ctx, dsl.Update[models.Order]().
	Set(as...).
	Where(dsl.Eq(models.OrderSch.ID, "ORD-1")))

// ── Read: SQL → Record → JSON response ──
rows, _ := db.QueryRowsContext(ctx, dsl.Select[models.Order](
	models.OrderSch.ID, models.OrderSch.Status,
).Where(dsl.Eq(models.OrderSch.IsPaid, true)).
	OrderBy(models.OrderSch.CreatedAt, dsl.Desc).
	Limit(10))

// rows encode straight to a snake_case JSON array — record.ValueRecord
// implements json.Marshaler, so a handler can return them as-is.
```

### 4. Serve it with Echo

The generated schema plugs straight into an Echo route: `vom.Bind` validates the
request body plus path/query parameters against the schema, answers `400` on
failure, and hands the handler a `ValueObject`. Paste this into `main.go`
(together with the entity from step 1 and the schema from step 2) and it runs
as-is:

```go
package main

import (
	"log"
	"net/http"

	"github.com/labstack/echo/v5"

	"github.com/kcmvp/goat/web/echo/vom"

	"yourapp/models"
)

func main() {
	e := echo.New()

	e.POST("/orders", createOrder,
		vom.Bind[models.Order](
			models.OrderSch.ID,
			models.OrderSch.Status,
			models.OrderSch.IsPaid,
			models.OrderSch.CreatedAt,
		))

	log.Fatal(e.Start(":8080"))
}

// createOrder runs only after the request has been validated.
func createOrder(c *echo.Context) error {
	vo := vom.ValueObject(c)
	// vo.ToRecord() -> sqlx.POFromRecord -> sqlx.SaveContext persists it.
	return c.JSON(http.StatusCreated, vo)
}
```

## Documents

Detailed contracts per module:

- [`dsl/README.md`](./dsl/README.md) — SQL builder, predicates, JOINs, aggregates, GROUP BY / HAVING.
- [`sqlx/README.md`](./sqlx/README.md) — sessions, dialects, PO insert, row scanning, placeholder rewriting.
- [`web/README.md`](./web/README.md) — `View` / `ValueObject`, validators, gin / echo / fiber middleware.
- [`internal/generator/README.md`](./internal/generator/README.md) — the three-tag contract (`db`/`ddl`/`comment`), default rules, `strsch schema dump` output.
