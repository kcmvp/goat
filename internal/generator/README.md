# Generator — schema code & DDL

`strsch` reads your entity structs and derives everything else: the typed column
handles your Go code imports, and the `CREATE TABLE` DDL your database runs.

> **The entity struct is the single source of truth (SSOT).** In the common case
> you write no tags at all — the generator applies defaults that already meet
> production standards. The occasional edge case is handled with three small
> tags; the genuinely custom DDL goes into `extra.sql`.

## TL;DR

```go
package entity

import "time"

type Order struct {
	ID         int64
	CustomerID string
	Status     int
	UnitPrice  float64
	CreatedAt  time.Time
}

func (Order) TableName() string { return "orders" }
```

Run the generator:

```bash
strsch gen ./entity            # writes entity/strsch_gen.go (typed column handles)
strsch schema dump ./entity    # prints the CREATE TABLE DDL
```

And you get:

```sql
CREATE TABLE `orders` (
    `id`          BIGINT       NOT NULL PRIMARY KEY,
    `customer_id` VARCHAR(255) NOT NULL,
    `status`      BIGINT       NOT NULL,
    `unit_price`  DOUBLE       NOT NULL,
    `created_at`  DATETIME(3)  NOT NULL
);
-- a single-column index on customer_id is added automatically
```

## The three tags

| Tag | Controls | Example |
|---|---|---|
| `db:"col"` | the column name (snake_case); rarely needed | `db:"customer_id"` |
| `ddl:"..."` | comma-separated structural options (the eight below) | `ddl:"unique,varchar(32)"` |
| `comment:"..."` | the column comment | `comment:"customer external order id"` |

The tags carry **structural DDL only** — never business validation. Each tag key
has exactly one job, so they never overlap.

### The eight `ddl` options

| Option | Meaning | Default when omitted |
|---|---|---|
| `pk` | `PRIMARY KEY` (single column) | the first field named `ID` becomes the pk |
| `unique` | `UNIQUE` (single column) | not added — write it explicitly |
| `nullable` | allow `NULL` | every column is `NOT NULL` by default |
| `json` | `JSON` / `JSONB` / `TEXT` | automatic for struct / map / `interface{}` fields |
| `blob` | `LONGBLOB` / `BYTEA` / `BLOB` | automatic for `[]byte` |
| `varchar(N)` | override the default `VARCHAR(255)` | `string` → `VARCHAR(255)` |
| `decimal(P,S)` | override the default float type | `float` → `FLOAT` / `DOUBLE` |
| `index` | `CREATE INDEX` (single column) | automatic for fields whose name ends in `ID` / `Id` |

Conflicts are resolved predictably:

| Scenario | Result |
|---|---|
| `json` and `blob` on one field | `json` wins, `blob` is ignored (with a warning) |
| `varchar(64)` and `decimal` on one field | no conflict — they apply to different types |
| a duplicated option (`pk,pk`) | duplicates are ignored |
| an unknown option | silently ignored |

### Putting it together

```go
package entity

import "time"

type Order struct {
	ID         int64     `ddl:"pk"                 comment:"Order primary key"`
	OrderNo    string    `ddl:"unique,varchar(32)" comment:"Order number"`
	CustomerID int64     `                        comment:"Customer id"`
	Amount     float64   `ddl:"decimal(10,2)"      comment:"Order total (CNY)"`
	Extra      string    `ddl:"json"`
	Payload    []byte    `ddl:"blob"`
	CreatedAt  time.Time `ddl:"nullable"           comment:"Creation time"`
	Remark     string
}
```

## Default rules

When you write no `db` / `ddl` tag, the generator derives:

| # | Rule | Example |
|---|---|---|
| 0 | **Column name** — each uppercase run is one abbreviation | `CustomerID` → `customer_id`, `HTTPClientIP` → `http_client_ip` |
| 1 | **Primary key** | the first field named `ID` becomes `PRIMARY KEY` |
| 2 | **NotNull** | everything is `NOT NULL` unless you write `ddl:"nullable"` |
| 3 | **String length** | `string` → `VARCHAR(255)` (MySQL / Postgres), `TEXT` (SQLite) |
| 4 | **Float type** | `float32` → `FLOAT`, `float64` → `DOUBLE`; override with `decimal(P,S)` |
| 5 | **Relation index** | a field ending in `ID` / `Id` that is not the pk gets a single-column index |
| 6 | **Auto JSON** | struct / map / `interface{}` (not `time.Time`, not `[]byte`) → JSON column |
| 7 | **Auto BLOB** | `[]byte` / `[]uint8` → BLOB column |
| 8 | **Empty comment** | no `comment` tag → no SQL comment |

Rule 0 in detail:

| Go field | Column |
|---|---|
| `CustomerID` | `customer_id` |
| `HTTPClientIP` | `http_client_ip` |
| `UserUUID` | `user_uuid` |
| `SKUCode` | `sku_code` |
| `HTTPStatusCode` | `http_status_code` |
| `OrderItemID` | `order_item_id` |
| `APITokenV2` | `api_token_v2` |
| `X509CertDER` | `x509_cert_der` |

When a default does not fit, write a `db` tag for that one field — you never have
to spell out the rest.

## Deliberately not generated → put it in `extra.sql`

These are out of scope by design; write them by hand in `extra.sql` (the SSOT 2
segment, which the tool appends verbatim and never edits):

| Not generated | Write it as |
|---|---|
| multi-column `PRIMARY KEY` | `ALTER TABLE ... ADD PRIMARY KEY (a,b)` |
| composite `UNIQUE` / `INDEX` | `CREATE UNIQUE INDEX ... ON (a,b)` |
| `FOREIGN KEY` | `ALTER TABLE ... ADD CONSTRAINT ... FOREIGN KEY ...` |
| `CHECK` constraints | `extra.sql` for structural checks; business rules belong in the validators |
| `PARTITION` / `TABLESPACE` | `extra.sql` |
| `DEFAULT` values | `extra.sql` — the generator never guesses business defaults |
| custom column types (`ENUM`, custom `DOMAIN`) | `extra.sql` |
| `CHARACTER SET` / `COLLATE` | `extra.sql` (table-level `utf8mb4` is the norm) |
| business validation rules (`Email`, `MinLength`, `Between`, `OneOf`, ...) | the VO-layer validators |

## Go → SQL type mapping

| Go type | MySQL | Postgres | SQLite |
|---|---|---|---|
| `string` | `VARCHAR(255)` | `VARCHAR(255)` | `TEXT` |
| `bool` | `TINYINT(1)` | `BOOLEAN` | `INTEGER` |
| `int` | `BIGINT` | `BIGINT` | `INTEGER` |
| `int8/16/32/64` | `TINYINT/SMALLINT/INT/BIGINT` | `SMALLINT/SMALLINT/INTEGER/BIGINT` | `INTEGER` |
| `uint/8/16/32/64` | `BIGINT UNSIGNED / TINYINT UNSIGNED / SMALLINT UNSIGNED / INT UNSIGNED / BIGINT UNSIGNED` | `BIGINT / SMALLINT / INTEGER / BIGINT / NUMERIC(20)` | `INTEGER` |
| `float32` | `FLOAT` | `REAL` | `REAL` |
| `float64` | `DOUBLE` | `DOUBLE PRECISION` | `REAL` |
| `time.Time` | `DATETIME(3)` | `TIMESTAMPTZ` | `TEXT` |
| struct / `map[string]T` / `interface{}` | `JSON` | `JSONB` | `TEXT` |
| `[]byte` / `[]uint8` | `LONGBLOB` | `BYTEA` | `BLOB` |

`ddl:"varchar(N)"`, `ddl:"json"`, `ddl:"blob"`, and `ddl:"decimal(P,S)"` override
the defaults above.

## CLI

```bash
# generate the typed column handles
strsch gen ./entity

# print the DDL for a dialect (default: mysql)
strsch schema dump ./entity -d postgres

# write it to a file, merging your hand-written extra.sql (SSOT 1 + SSOT 2)
strsch schema dump ./entity -o ./migrations/schema.sql -e ./migrations/business_extra.sql

# SSOT 1 only, without merging extra.sql
strsch schema dump ./entity -o ./migrations/schema_ssot1.sql --ssot1-only
```

`schema dump` flags:

| Flag | Short | Default | Meaning |
|---|---|---|---|
| `--dialect` | `-d` | `mysql` | `mysql` \| `postgres` \| `sqlite` |
| `--out` | `-o` | stdout | output file path |
| `--extra-sql` | `-e` | — | `extra.sql` to append verbatim (SSOT 2) |
| `--ssot1-only` | — | `false` | emit only the generated segment |

The output is two labelled segments:

```sql
-- SSOT 1: generated from the entity structs
CREATE INDEX idx_orders_customer_id ON orders(customer_id);

CREATE TABLE `orders` (
    `id`          BIGINT       NOT NULL PRIMARY KEY COMMENT 'Order primary key',
    `customer_id` VARCHAR(255) NOT NULL             COMMENT 'Customer id'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- SSOT 2: your hand-written business DDL, appended verbatim
ALTER TABLE orders ADD CONSTRAINT fk_orders_customer
    FOREIGN KEY (customer_id) REFERENCES customers(id);
```

- **Postgres** appends column comments as `COMMENT ON COLUMN ... IS '...';`
- **SQLite** renders comments as `-- ` lines and emits `VARCHAR(N)` as `TEXT`
  with a generated `CHECK(length(col) <= N)`

## What `strsch gen` writes

`strsch_gen.go` holds the typed handles (`Attribute` / `Ref` / alias) plus two
generated `init()` blocks that register the model at runtime — you never write
them by hand:

```go
// Code generated by strsch; DO NOT EDIT.
dsl.RegisterAttributeMeta[entity.Order](entity.OrderSch.ID, dsl.AttributeMeta{
    IsPrimaryKey: true,
})
validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
    "entity.Order|ID": {Required: true},
})
```

## How it feeds validation

The generated metadata is the **L1** (weakest) validation layer. The effective
validators for a field merge in this order, later layers winning:

1. **L1** — DDL constraints from the generated provider (`Required`, `MaxLength`, `Decimal`)
2. **L2** — explicit validators you pass (`validator.Email()`, ...)
3. **L3** — per-field overrides (`web.Optional`, `web.EraseInherited`)

The generator does not import `dsl` or `validator`; instead `strsch gen` calls
their exported registration functions from the generated `init()`. The entity
stays the single source of truth, and the runtime registry stays a derived
artifact rather than a second source.
