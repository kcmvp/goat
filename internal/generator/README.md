# Generator Contract & Supported Attributes

> **User-facing document**
> **Core principle, stated up front, chapter by chapter:**
> **The Entity struct itself = the single source of truth (SSOT) for the database DDL.**
> 80% of the time you write nothing at all; the generator applies default rules to directly produce a schema that meets basic production standards. The 20% of edge cases are controlled precisely with the 3 tags, writing the minimal amount. The remaining 1% of business DDL goes in extra.sql.
>
> The three tags are strictly split by key, carry only purely structural DDL semantics, and never mix in business validation!

---

## 0. TL;DR · 30 seconds to get started

```go
package entity

import "time"

// Minimal usage: write nothing at all
type Order struct {
    ID         int64
    CustomerID string     // generator auto-derives column name customer_id + auto index
    Status     int       // you write no db/ddl/comment → all default rules apply
    UnitPrice  float64
    CreatedAt  time.Time
}

func (Order) TableName() string { return "orders" }
```

> For the code above, the generator will directly export:

```sql
CREATE TABLE orders (
    `id` BIGINT NOT NULL PRIMARY KEY,
    `customer_id` VARCHAR(255) NOT NULL,
    `status` BIGINT NOT NULL,
    `unit_price` DOUBLE NOT NULL,
    `created_at` DATETIME(3) NOT NULL
);
-- A single-column index is automatically added on customer_id.
```

---

## 1. Precise control with the three tags (minimal set, only needed in the 20% case)

There are three tags, each doing its own job, never overlapping:

| Tag key | What it controls | Example |
|---|---|---|
| `db:"col"` | A single value: the column name (snake_case). Use it to customize the column name. | `db:"customer_id"`. Default: not used |
| `ddl:"a,b,c..."` | Comma-separated enum (only the minimal set of the 8 options below) | see the table below |
| `comment:"..."` | A single value: the column comment | `comment:"customer external order id"` |

---

### 1.1 The 8 enum options supported by `ddl` (minimal set, never expanded)

| Enum option | Semantics | Equivalent default rule when omitted (when `ddl` is not written) |
|---|---|---|
| `pk` | PRIMARY KEY (single-column primary key) | **Default rule 1: when the field name is ID/Id and it is the first field, it is auto pk; writing it forces pk.** |
| `unique` | UNIQUE (single-column unique) | Not added by default; must be written explicitly (business semantics, cannot be guessed) |
| `nullable` | Allow NULL | Default rule 2: do not add NOT NULL; writing `nullable` → NULL |
| `json` | Column type JSON/JSONB/TEXT | Default rule 6: Go struct/slice/interface → auto IsJSON |
| `blob` | Column type LONGBLOB/BYTEA/BLOB | Auto []byte → auto IsBLOB; writing it forces blob |
| `varchar(N)` | Overrides the default string length VARCHAR(255) → VARCHAR(N) | See default rule 3: string without it → VARCHAR(255) |
| `decimal(P,S)` | Overrides the default float type → DECIMAL(P,S) | float without it defaults to float |
| `index` | Single-column index CREATE INDEX | Default rule 5: name ending in ID/Id and not PK → auto index |

---

### 1.2 `ddl` enum mutual-exclusion and conflict handling

| Conflict scenario | Handling |
|---|---|
| `json` + `blob` written together in `ddl` | warn: json takes effect, blob ignored |
| `varchar(64)` + `decimal` written in `ddl` | No conflict; they apply to different types of fields |
| Duplicate items on the same `ddl` (e.g. `pk` duplicated, or `nullable` + `varchar` duplicated) | Ignore duplicates, process only one |
| Unknown enum value (a non-existent option) | Silently ignored, no panic |

---

### 1.3 Example with the three tags

```go
package entity

import "time"

type Order struct {
    ID          int64     `ddl:"pk"                          comment:"Order primary key, auto-increment"`   // pk: no db tag needed; column name id; auto pk from ID/Id
    OrderNo     string    `ddl:"unique,varchar(32)"        comment:"Order number, business-unique"`       // unique + varchar overrides 255→32
    CustomerID  int64     `                                comment:"Customer ID (auto + default)"`         // name ending in ID → default rule auto index; by default no null → NOT NULL; writing nullable → NULL; no ddl tag → auto index customer_id VARCHAR(255)
    Amount      float64   `ddl:"decimal(10,2)"             comment:"Order total amount (CNY)"`            // decimal(10,2)
    Extra       string    `ddl:"json"`                                                                    // json type auto override
    Payload     []byte    `ddl:"blob"`                                                                    // blob type override
    CreatedAt   time.Time `ddl:"nullable"                  comment:"Creation time"`                       // nullable
    Remark      string                                                                                    // no tag → remark all default: NOT NULL, VARCHAR(255)
}
```

---

## 2. Default rules (80% case: write no tags at all) ★ the most important section

**When `db` / `ddl` are not written, the generator derives in the following order:**

| # | Rule | Trigger condition | Effect | Example Go code | SQL effect |
|---|---|---|---|---|---|
| **★0 Column name (most important!)** | No `db` tag → column name algorithm: consecutive uppercase segments are recognized as a whole | Whole all-uppercase runs are recognized as one abbreviation and converted together (all supported) | `CustomerID` → `customer_id`, `HTTPClientIP` → `http_client_ip`, `SKUCode` → `sku_code`, `UserUUIDHex` → `user_uuid_hex`, `HTTPStatusCode` → `http_status_code` | `CustomerID` | column `customer_id` |
| 1 | **Auto primary key** | Struct's 1st field Go name == `ID`, or auto `ddl:"pk"` | `Product{ID string}` → `id` is pk | `Product{ID string}` | 1st field `ID` auto PRIMARY KEY |
| 2 | Nullability control | No `ddl:"nullable"` → auto NOT NULL; explicit `nullable` → NULL | `Product.Name string` → NOT NULL; with `ddl:"nullable"` → NULL | `Product.Name string` | NOT NULL for the whole table by default (a DB design best practice) |
| 3 | **string length** | `string` type without `ddl:varchar(N)` → VARCHAR(255) (MySQL/PG) / TEXT (SQLite) | `Product.Name` → VARCHAR(255) | `Product.Name` | VARCHAR(255) |
| 4 | **float precision** | `float32`/`float64` without `ddl:decimal` → FLOAT/DOUBLE/REAL; writing `decimal` overrides | `float32` → FLOAT, `float64` → DOUBLE | `float64` | overridden by `decimal(P,S)` |
| 5 | **Auto relation index ★** | Field Go name ends in `ID`/`Id` and is not this table's PK → auto single-column CREATE INDEX | `Order.CustomerID`, `OrderItem.OrderID`, `OrderItem.ProductID` | `Order.CustomerID` | `idx_orders_customer_id` auto-added; business FKs are almost always queried, so defaulting is convenient |
| 6 | **Type override: auto JSON** | Go type is a map-like `Map`/`Struct`/`interface{}` (not `time.Time`, not `[]byte`) → auto `Meta.IsJSON=true` + column type JSON/JSONB/TEXT | `type Metadata map[string]interface{}` | `type Metadata map[string]interface{}` | `Metadata` column auto becomes JSON type |
| 7 | **`[]byte` auto BLOB** | Go type `[]byte` / `[]uint8` → `Meta.IsBLOB=true` + LONGBLOB/BYTEA/BLOB | `Payload []byte` → BLOB type | `Payload []byte` | BLOB type |
| 8 | **Column comment empty by default** | No `comment` tag → empty comment | No extra SQL comment is generated | — | no SQL comment |

### 2.1 ID abbreviation recognition coverage table (★0 focus!)

| Go field name you write | Resulting DB column name |
|---|---|
| `CustomerID` | `customer_id` ✓ |
| `HTTPClientIP` | `http_client_ip` ✓ |
| `UserUUID` | `user_uuid` ✓ |
| `SKUCode` | `sku_code` ✓ |
| `HTTPStatusCode` | `http_status_code` ✓ |
| `OrderItemID` | `order_item_id` ✓ |
| `APITokenV2` | `api_token_v2` ✓ |
| `X509CertDER` | `x509_cert_der` ✓ |

> ✗ Do not write everything by hand; when the default does not fit, write a `db` tag yourself.

---

## 3. Not supported (minimal boundary hard constraint — put in extra.sql)

The following 10 items are **never auto-generated** by the generator; for the 1% business scenarios write them in extra.sql (SSOT 2):

| # | Unsupported item | Reason / writing example |
|---|---|---|
| 1 | Multi-column PRIMARY KEY | extra.sql: `ALTER TABLE ... ADD PRIMARY KEY (a,b)` |
| 2 | Multi-column UNIQUE / INDEX (composite index) | extra.sql: `CREATE UNIQUE INDEX ... ON (a,b)` |
| 3 | FOREIGN KEY | extra.sql: `ALTER TABLE ... ADD CONSTRAINT ... FOREIGN KEY ...` |
| 4 | CHECK constraint (e.g. amount > 0) | extra.sql CHECK; business-semantic validation goes to the VO-layer validator Type B (Between/Positive, etc.) |
| 5 | PARTITION / TABLESPACE | write in extra.sql |
| 6 | DEFAULT value (default CURRENT_TIMESTAMP / default 0 / default '') | extra.sql `ALTER COLUMN ... SET DEFAULT ''`; the generator does not guess business defaults |
| 7 | Fully custom DBType (MySQL ENUM, Postgres custom DOMAIN type) | extra.sql |
| 8 | CharSet / Collation | extra.sql; the business charset utf8mb4 is set at the table level, per-column is business |
| 9 | Business-semantic validation rules (Email/MinLength/Between/OneOf/Positive/MinLength/) | Write in the VO-layer L2 explicit chained validators; the Entity SSOT stays purely structural and writes no business logic |
| 10 | ExactLength/Match/CharSet full set (business-semantic validation) | Custom `ValidateFunc` in the validator; do not put it into the generator |

---

## 4. Go → SQL column type default mapping table (three dialects)

14 core types + string + bool + time.Time: minimal set (can be overridden by the `ddl` tag json/blob/decimal/varchar)

| # | Go type | MySQL | Postgres | SQLite | Overridable ddl options |
|---|---|---|---|---|---|
| 1 | string | VARCHAR(255) | VARCHAR(255) | TEXT | `varchar(N)` / `json` / `blob` |
| 2 | bool | TINYINT(1) | BOOLEAN | INTEGER | — |
| 3 | int | BIGINT | BIGINT | INTEGER | — |
| 4~7 | int8/16/32/64 | TINYINT/SMALLINT/INT/BIGINT | SMALLINT/SMALLINT/INTEGER/BIGINT | INTEGER/INTEGER/INTEGER/INTEGER | — |
| 8~12 | uint/8/16/32/64 | BIGINT UNSIGNED / TINYINT UNSIGNED / SMALLINT UNSIGNED / INT UNSIGNED / BIGINT UNSIGNED | BIGINT / SMALLINT / INTEGER / BIGINT / NUMERIC(20) | INTEGER/INTEGER/INTEGER/INTEGER/INTEGER | — |
| 13 | float32 | FLOAT | REAL | REAL | `decimal(P,S)` |
| 14 | float64 | DOUBLE | DOUBLE PRECISION | REAL | `decimal(P,S)` |
| 15 | time.Time | DATETIME(3) | TIMESTAMPTZ | TEXT | — |
| — | struct / map[string]T / interface{} (★rule 6 auto JSON) | JSON | JSONB | TEXT | `json` option: no need, it is hit automatically |
| — | []byte / []uint8 (★rule 7 auto BLOB) | LONGBLOB | BYTEA | BLOB | `blob` option: hit automatically |
| — | decimal(P,S) (special note) | DECIMAL(P,S) | DECIMAL(P,S) | REAL (precision validation is delegated to the validator) | Only overrides the float default above when `Precision>0` |

---

## 5. Schema Dump output format

### 5.1 CLI usage

```bash
# Simplest usage (fewest flags)
strsch schema dump ./internal/entity \
    -dialect mysql \                           # mysql | postgres | sqlite (default mysql)
    -out ./migrations/schema.sql \
    -extra-sql ./migrations/business_extra.sql

# Output only the pure SSOT version, without merging extra.sql
strsch schema dump ./internal/entity -o ./migrations/schema_ssot1_only.sql --ssot1-only

# stdout, without passing -out
strsch schema dump ./internal/entity -d postgres
```

### 5.2 Output file structure (two-segment SSOT1 + SSOT2)

```sql
-- ================================
-- SSOT 1: Entity Struct auto-exported (Generated by strsch schema dump)
-- Dialect: mysql
-- ================================

-- Single-column index (from ★rule 5: fields ending in ID/Id)
CREATE INDEX idx_orders_customer_id ON orders(customer_id);
CREATE INDEX idx_order_items_order_id ON order_items(order_id);
CREATE INDEX idx_order_items_product_id ON order_items(product_id);

CREATE TABLE `orders` (
    `id`          BIGINT        NOT NULL PRIMARY KEY COMMENT 'Order primary key',
    `customer_id` VARCHAR(255)    NOT NULL              COMMENT 'Customer ID',
    ...
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- ================================
-- SSOT 2: Business Extra DDL (maintained by hand by the user; the tool never edits this segment)
-- Source: ./migrations/business_extra.sql
-- ================================
-- DEFAULT / FK / composite index / composite UNIQUE / CHECK / partition / comment business DDL
ALTER TABLE orders ALTER COLUMN remark SET DEFAULT '';
ALTER TABLE orders ADD CONSTRAINT fk_orders_customer FOREIGN KEY (customer_id) REFERENCES customers(id);
```
- Postgres dialect: column comments are appended at the end of the segment as `COMMENT ON COLUMN orders.id IS 'Order primary key';` statements
- SQLite dialect: column comments become `-- ` line comments after the table; VARCHAR(N)→TEXT, and a `CHECK(length(col) <= N)` is automatically appended
- `--ssot1-only`: the pure version outputs only the first segment

---

## 6. `strsch gen` code generation output conventions

Besides the four generated files Attribute / Ref / Triple / Alias: **two segments of `init()` code are auto-generated (no need to write them by hand)**

```go
// Code generated by strsch; DO NOT EDIT.

// ---- Auto segment 1: L1 AttributeMeta registration (derived from ddl tag + default rules)
dsl.RegisterAttributeMeta[entity.Order](entity.OrderSch.ID, dsl.AttributeMeta{
    IsPrimaryKey: true,
})
dsl.RegisterAttributeMeta[entity.Order](entity.OrderSch.Extra, dsl.AttributeMeta{
    IsJSON: true,
})

// ---- Auto segment 2: L1 ConstraintProvider global injection (derived from ddl tag + default rules)
validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
    "entity.Order|ID":       {Required: true},
    "entity.Order|Amount": {Required: true, Precision: 10, Scale: 2},
})
```

---

## 7. Boundary with the VO / Validator system

Three-layer validation priority (the VO layer overrides L1):
- **L1 weakest: auto-injection (Entity ddl structural tag + default rules) → injected into the validator L1 layer (DDL structural-layer defaults)**
- **L2: VO explicit chained layer (business Email/MinLength/Between/OneOf) → overrides L1**
- **L3 highest: SchemaFor OverrideFunc four typed helpers (OptionalAttr/WithoutAllValidators, etc.) → highest priority**

**The generator does not depend on the dsl/validator packages (to avoid circular dependencies), but `strsch gen` calls their exported functions through the generated `init()` code to complete registration. entity + the two exported functions (RegisterAttributeMeta / SetGlobalConstraintProvider) complete the L1-layer assembly, ensuring the Entity is the single SSOT and that the runtime registry is its derivative (not a second source).**
