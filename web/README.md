# Web Layer User Guide — View & ValueObject

> **User-facing document.**
> **Core principle:** the entity struct is the single source of truth (SSOT). The generated
> attribute handles (`models.OrderSch.ID`, ...) are the only field declarations; a `View`
> references them directly, so a payload contract can never drift from the model — and
> mixing attributes from different entities is a **compile error**, not a runtime surprise.

The `web` package accepts and emits JSON without forcing you to define a Go struct for every
payload. You declare a **View** (the contract), validate a request against it, and read the
result through a **ValueObject**. The package is deliberately SQL-agnostic: it never imports
`dsl` or `sqlx`, so persistence stays in its own layer (see [§8](#8-persisting-web--sql)).

---

## 0. TL;DR — 30 seconds

```go
import (
    "github.com/kcmvp/goat/web"
    "github.com/kcmvp/goat/validator"
    "your/app/testdata/models"
)

// 1) Declare: an Order payload that accepts only three fields, Status forced required.
orderView := web.ViewFor[models.Order](
    models.OrderSch.ID,
    models.OrderSch.CustomerID,
    web.Required[models.Order](models.OrderSch.Status),
)

// 2) Validate: JSON body (plus optional URL params) -> ValueObject.
res := orderView.Validate(`{"id":"ORD-1","customer_id":"C-1","status":1}`)
if res.IsError() {
    // res.Error() is a *web.ValidationError
}

// 3) Read: both the JSON key form and the QualifiedName form resolve to the same value.
vo := res.MustGet()
id := vo.MustString("id")                    // JSON key form
cust := vo.MustString("orders.CustomerID")   // QualifiedName form
```

---

## 1. Mental model: what a View is

A View is a declarative contract for one request or response payload. It owns four things:

- **Allow-list** — only declared fields are accepted; unknown keys are rejected by default.
- **Presence rules** — each field is *required* or *optional*.
- **Validation** — validators run against already-decoded values.
- **Typed decoding** — JSON (and URL params) are decoded into typed values and read back via
  `ValueObject`.

There are two kinds of blueprint, deliberately kept as two separate types:

| | Typesafe View | Raw View |
|---|---|---|
| Built with | `web.ViewFor[T](...)` | `web.WithFields(...)` |
| Go type | `*web.View` | `*web.RawView` |
| Backed by | generated entity attributes | standalone `web.Field[...]` |
| Methods | `Validate`, `Mix`, `Extend`, `AsArray`, `AllowUnknownFields` | `Validate` only |

A Raw View is intentionally minimal: a payload that maps to entity columns belongs in a
`View` (build it with `ViewFor`), so a `RawView` carries no entity identity and offers none
of the `View` methods. Both satisfy the tiny `web.Blueprint` interface — just `Validate` —
which is what framework middlewares accept.

Views and fields are **immutable**: every transformation returns a new value; the receiver is
never mutated.

---

## 2. Building from an entity (recommended)

```go
func ViewFor[T entity.Entity](attrs ...AttrOf[T]) *View
```

- **No attributes** → the whole entity (every generated attribute of `T`).
- **With attributes** → exactly that allow-list, in the given order.

### 2.1 Whole entity

```go
view := web.ViewFor[models.Order]() // every registered attribute of models.Order
```

This panics at construction time if `T` has no registered attributes, so a typo or a missing
generator run fails fast instead of silently accepting nothing.

### 2.2 Allow-list

```go
view := web.ViewFor[models.Order](models.OrderSch.ID, models.OrderSch.CustomerID)
```

The arguments are an **allow-list**, not "the whole entity with one field tweaked":

```go
// Accepts ONLY "status" — every other Order field becomes an unknown key.
view := web.ViewFor[models.Order](web.Optional[models.Order](models.OrderSch.Status))
```

### 2.3 The compile-time lock

`AttrOf[T]` is the interface a `ViewFor` argument must satisfy. Besides the field metadata it
requires `Mapping() meta.Mapping[T]` — a method whose signature carries `T`. Because that type
parameter cannot be inferred across entities, passing an `OrderItem` attribute to
`ViewFor[models.Order]` simply does not compile:

```go
web.ViewFor[models.Order](models.OrderItemSch.ProductID) // compile error
```

A generated attribute (`dsl.Attribute[T]`) already satisfies `AttrOf[T]`, so you pass it
directly.

---

## 3. Field state & validation

Wrap an attribute to change a single field before handing it to `ViewFor`:

```go
web.Optional[models.Order](models.OrderSch.Status)             // not required
web.Required[models.Order](models.OrderSch.Status)             // required
web.EraseInherited[models.Order](models.OrderSch.Status)       // drop the model-inherited (L1) validators
web.WithValidators[models.Order, int](models.OrderSch.Status, validator.OneOf(1, 2, 3))
```

> **Why the explicit `[T]`?** Go cannot infer a type parameter from a parameterized interface
> held in a concrete generic value, so `Optional` / `Required` / `EraseInherited` /
> `WithValidators` always spell out `T` (and `V` for `WithValidators`). The verbosity is the
> price of the compile-time lock.

### 3.1 Where validators come from

Effective validators for a field are merged from three layers, in order:

| Layer | Source | Example |
|---|---|---|
| **L1** | DDL constraints from the generated constraint provider | `Required`, `MaxLength`, `Decimal` |
| **L2** | Explicit validators you pass | `validator.Email()`, `validator.MinLength(3)` |
| **L3** | Chainable overrides | `Optional` / `Required` / `EraseInherited` |

A **typesafe field is required by default**; `Optional` turns that off. `EraseInherited` drops
only the validators inherited from the model's DDL constraints (L1) and keeps every validator
you supply explicitly (L2). With no argument it clears the whole inherited layer; pass one or
more validators to clear just those by name, which is how you relax a single inherited
constraint:

```go
web.EraseInherited[models.Order](models.OrderSch.CustomerID)                         // drop every inherited validator
web.EraseInherited[models.Order](models.OrderSch.CustomerID, validator.MaxLength(0)) // drop only the inherited max_length
```

Duplicate validator names panic, so combine `EraseInherited` with `WithValidators` when
rewriting an inherited validator under the same name:

```go
web.WithValidators[models.Order, string](
    web.EraseInherited[models.Order](models.OrderSch.CustomerID),
    validator.UUID(),
)
```

Built-in validators include: `MinLength`, `MaxLength`, `Email`, `URL`, `UUID`, `OneOf`, `Gt`,
`Gte`, `Lt`, `Lte`, `Between`, `Positive`, `Negative`, `Decimal`, `BeTrue`, `BeFalse`.

---

## 4. Raw Views (no entity)

When a payload is backed by no entity at all, declare it standalone:

```go
view := web.WithFields(
    web.Field[string]("name", validator.MinLength(1)),
    web.Field[int]("price").Optional(),
    web.ObjectField("address", web.WithFields(web.Field[string]("city"))),
    web.ArrayOfObjectField("items", web.WithFields(web.Field[string]("id"))),
)
```

`WithFields` returns a `*RawView`, whose only method is `Validate`. It is always strict
(unknown keys are rejected) and cannot be mixed or extended. Passing an entity-backed
`AttrField` to `WithFields` panics — a field that maps to entity columns belongs in `ViewFor`.

Constructors:

- `web.Field[V](name, vfs...)` — a scalar field.
- `web.ArrayField[V](name, vfs...)` — an array of scalars.
- `web.ObjectField(name, nested)` — an embedded object.
- `web.ArrayOfObjectField(name, nested)` — an array of embedded objects.

`nested` is a `web.Blueprint`, so it accepts either a `*RawView` or a `*View`.

### Field-level chainable transforms

```go
web.Field[int]("price").Optional()                       // drop "required"
web.Field[string]("tag").AsArray()                       // scalar array
web.Field[string]("addr").AsObject(nested)               // embedded object
web.Field[string]("tag").EraseInherited()                // no-op: view-only fields inherit nothing
web.Field[string]("tag").WithValidatorsOf(validator.UUID())
```

---

## 5. Nesting & arrays

- Use `ObjectField` / `ArrayOfObjectField` for explicit, hand-written nesting.
- Use `Mix` to nest an entire `ViewFor` view. The JSON key is derived from the entity name:

| Nesting | Key | Example (`OrderItem`) |
|---|---|---|
| object | `snake_case(TypeName)` | `order_item` |
| array (`.AsArray()`) | `snake_case(TypeName) + "s"` | `order_items` |

```go
view := web.ViewFor[models.Order]().
    Mix(web.ViewFor[models.OrderItem]().AsArray())
// The payload now carries an embedded "order_items" array, validated element by element.
```

`Mix` takes another `*View` (built by `ViewFor`). A `*RawView` is a different type, so mixing
one is a compile error rather than a runtime panic.

To add extra view-only fields to an entity view, use `Extend` with a `RawView`:

```go
view := web.ViewFor[models.Order](models.OrderSch.ID).
    Extend(web.WithFields(web.Field[string]("coupon_code")))
```

`Extend` re-runs the uniqueness check, so a collision with an entity field panics at
construction time.

---

## 6. Validating & reading values

```go
// Framework-agnostic, view-first (both *View and *RawView satisfy web.Blueprint):
func (v *View) Validate(rawJSON string, urlParams ...map[string]string) mo.Result[ValueObject]
func (v *RawView) Validate(rawJSON string, urlParams ...map[string]string) mo.Result[ValueObject]

// Framework-agnostic, entity-first convenience:
func ValidateRequest[T entity.Entity](rawJSON string, urlParams map[string]string, attrs ...AttrOf[T]) (ValueObject, error)
```

- A missing required field is reported under its JSON key.
- A whole-body failure (e.g. malformed JSON) is reported under the synthetic key `"_body"`.
- The error type is always `*web.ValidationError`, whose `Fields map[string]error` lets an HTTP
  layer render per-field messages:

```go
var ve *web.ValidationError
if errors.As(err, &ve) {
    for field, ferr := range ve.Fields { /* ... */ }
}
```

`ValueObject` getters come in an `Option` form (returns `None` on miss/type mismatch) and a
`Must` form (panics):

```go
vo.String("id"); vo.MustString("id")
vo.Int("status"); vo.MustInt("status")
vo.Float64("price"); vo.MustFloat64("price")
vo.IntArray("nums"); vo.MustIntArray("nums")
vo.Get("items")          // raw value (any, bool)
json.Marshal(vo)         // flat snake_case JSON, no table-name prefix
```

Lookups accept either spelling, so these are equivalent:

```go
vo.MustString("customer_id")      // JSON key
vo.MustString("orders.CustomerID") // QualifiedName
```

### URL parameters

`Validate` merges URL path/query parameters with the JSON body:

- A key present in **both** JSON and URL is an error.
- With the default (allow-list) behavior, an unknown URL key is rejected.
- URL parameters cannot target embedded object/array fields.

---

## 7. Framework middleware

Each adapter is self-contained (it pulls in exactly one web-framework dependency) and lives in
`web/{gin,echo,fiber}/vom`:

```go
func Bind[T entity.Entity](attrs ...web.AttrOf[T]) <framework handler>
func BindView(view web.Blueprint) <framework handler>
func ValueObject(c <ctx>) web.ValueObject
```

`Bind` derives the view once, validates the body plus URL params on every request, and stashes
the `ValueObject` in the request context. On failure it responds `400` with
`{"error","fields"}` and stops the handler chain.

```go
r.POST("/orders",
    vom.Bind[models.Order](models.OrderSch.ID, models.OrderSch.Status),
    func(c *gin.Context) {
        vo := vom.ValueObject(c)
        _ = vo.MustString("id")
    },
)
```

### Request id

`WithRequestID` is a separate, global middleware: mount it on the router so **every** request
carries an id, not only the routes that use `Bind`.

```go
r := gin.New()
r.Use(vom.WithRequestID()) // X-Request-ID in, X-Request-ID out, for every request
```

- The id is reused from an inbound `X-Request-ID`; otherwise from the `traceparent` trace-id;
  otherwise generated (32 lowercase hex chars). It is echoed on the `X-Request-ID` response
  header, so even a `Bind` 400 is traceable.
- Read it in a handler with the framework accessor `vom.RequestID(c)`, or the framework-agnostic
  `web.RequestID(c.Request.Context())` for gin/echo (fiber keeps it in the request locals).
- It is request metadata: it never appears in a `View`/`ValueObject`.

### URL parameters in context

`WithURLParams` merges the request's path and query parameters into one `map[string]string`
and stores it in the request context, so a handler reads a parameter without knowing the web
framework:

```go
// gin / echo: mount globally or per route (path params are resolved before the chain).
r.Use(vom.WithURLParams())

// fiber: mount it per route — fiber resolves path params only once a route matches.
app.Get("/orders/:order_id", vom.WithURLParams(), handler)
```

Read it framework-agnostically:

```go
params := web.URLParams(c.Request.Context()) // gin / echo
// fiber: params := web.URLParams(c)          // a Fiber Ctx is itself a context.Context
```

- The map merges **path and query**; a repeated query parameter or a path/query name clash
  answers `400` with `{"error","fields"}`, the same shape `Bind` returns.
- Each adapter also exposes a local shortcut, `vom.URLParams(c)`.
- When the middleware did not run, `web.URLParams` returns `nil`.

---

## 8. Persisting (web -> SQL)

The web layer never generates SQL. A validated `ValueObject` materializes into a neutral
`record.ValueRecord` via `ToRecord()`, and the SQL layer turns that record into persistence
input (insert) or a SET clause (update):

```go
rec := vo.ToRecord() // neutral carrier keyed by JSON key path

// INSERT
po, err := sqlx.POFromRecord[models.Order](rec) // value lookup by Name() then Column()
if err != nil { /* type mismatch */ }
_, err = sqlx.SaveContext(ctx, po)

// UPDATE (SET driven by the record; WHERE is written by the caller)
as, err := sqlx.AssignmentsFromRecord[models.Order](rec)
b := dsl.Update[models.Order]().Set(as...).Where(dsl.Eq(models.OrderSch.ID, id))
_, err = sqlx.ExecContext(ctx, b)
```

Attributes with no matching value are skipped, letting database defaults apply.

---

## 9. JSON key & security rules

- **JSON key = `snake_case(Name)`**: `ID` -> `id`, `CustomerID` -> `customer_id`. It is stable
  for frontend contracts and independent of database naming/quoting.
- A `ValueObject` also resolves the **QualifiedName** (`orders.CustomerID`).
- Output via `ValueObject.MarshalJSON` is **flat**: values are stored under JSON key paths, so
  no table-name prefix leaks into the response.
- Never treat user-provided strings as SQL identifiers (table/column/alias); pass values only
  through driver placeholders, never concatenated into SQL.
