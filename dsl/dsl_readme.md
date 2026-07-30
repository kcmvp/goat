# DSL Package Conventions (contract / impl)

## File Responsibilities

- `dsl/dsl.go`
  - Public API only (contracts + entry functions + helpers)
  - Intended to be the single contract file end users read to understand the DSL surface
  - Must not contain any private implementation details (private types/functions, rendering logic, validation logic, result materialization internals, etc.)
- `dsl/dsl_impl.go`
  - All private implementations and runtime fail-fast validation
  - Concrete builder implementation types (e.g. `selectStatement` / `joinSelectStatement` / `updateStatement` / `deleteStatement` / `joinUpdateStatement` / `joinDeleteStatement`)
  - Private helpers, renderers, JOIN graph validation, and concrete `Row`/`CellValue` implementations

## Interface Rule: Everything Is Sealed

All exported interfaces in `dsl` are public contracts used for:

- Type constraints and fluent DSL composition (trait/state machine)
- The minimal surface required by adapters/executors (e.g. `sqlx`)
- Controlled result access through `Row` / `CellValue`

They are not external extension points. Therefore:

- Every exported interface must include an unexported method `seal()`
- The corresponding implementation types in `dsl_impl.go` must implement `seal()`
- Consumers must not implement these interfaces outside the package; instances are obtained only via `dsl` entry functions

## Generator-Oriented API

- `Of[T]`: declares field metadata produced by code generation (name / column / type)
  - Intended for generator output
  - Application code typically does not call `Of` manually

## Result Layer & Metadata

- `Cols(b Builder)`: exposes selected-column metadata
  - Mainly used by adapters and result materialization (`sqlx`, `RowFrom`, `RowsFrom`, etc.)
  - Application code typically does not call it directly

## Dialect-Aware JOIN UPDATE/DELETE Rendering

- JOIN UPDATE/DELETE requires dialect-aware SQL rendering
- Dialects are unified under `persistent.Dialect`
- Recommended execution path is through `sqlx`:
  - `sqlx` reads the dialect from the session and prefers calling `BuildDialect(dialect)` when available
  - If the builder does not support `BuildDialect`, it falls back to `Build()`

## Fail-Fast Style

- Violations of DSL constraints fail fast via panic
  - Examples: empty alias, type mismatch, disconnected JOIN ON graph, invalid GROUP BY / HAVING usage, etc.
- All constraint/validation logic must live in `dsl_impl.go`; `dsl.go` only expresses the contracts and entry points
