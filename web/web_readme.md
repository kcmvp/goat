# Web Layer Conventions (VO)

This folder represents the Web boundary: HTTP handlers, JSON codecs, and request/response shaping.
It is intentionally decoupled from SQL rendering and database execution.

## Primary Goal

- Accept and emit JSON without forcing the application to define dedicated Go structs for every payload.
- Keep the dependency direction clean:
  - `web` owns VO (View Object).
  - `sqlx` owns PO (Persist Object).
  - `dsl` owns query/result contracts (`Builder`, `Row`, column handles, etc.).

## VO (View Object)

VO is the web-facing object used to represent JSON payloads.

- A VO is untrusted input/output.
- Keys are string keys as they appear in JSON.
- Presence matters:
  - missing field (key not present) means "not provided"
  - JSON `null` means "provided as null"

VO must never be used to generate SQL directly.
It must be validated and bound into a PO before persistence.

## Recommended JSON Key Strategy

Use `snake_case(Mapping.Name())` as JSON keys.

Examples:

- `ID` -> `id`
- `CustomerID` -> `customer_id`

- Stable for frontend contracts
- Independent from database naming and quoting rules

## Binding (VO -> PO)

Binding must live in the persistence adapter (`sqlx`) and must be explicit:

- Allowlist is mandatory:
  - Web must explicitly declare which fields are accepted for persistence.
- Type validation is mandatory:
  - Values must be validated against the schema metadata (`Mapping.Type()`).
- Presence must be preserved:
  - missing vs present-null vs present-value

## Output Strategy (Row -> JSON)

If the service returns `dsl.Row` or `[]dsl.Row`, the web layer should prefer encoding them directly:

- `dsl.Row` implements `MarshalJSON()`
- This avoids unnecessary conversion steps

Convert `Row -> VO` only when the response must be reshaped:

- renaming fields
- hiding internal columns
- merging multiple sources
- emitting nested JSON structures

## Security Notes

- Never treat user-provided strings as SQL identifiers (table/column/alias).
- Any user-provided identifier-like input must be validated or rejected.
- Value parameters must always be passed via driver placeholders (args), never concatenated into SQL strings.
