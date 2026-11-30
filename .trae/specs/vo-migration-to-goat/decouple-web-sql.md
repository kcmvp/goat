# Web 与 SQL 层解耦 + 校验逻辑共用 —— 设计文档 + 文件级改法清单

> 范围：设计 + 改法清单（本轮不写代码）。
> 目标：① 让外部层 `web` 不再依赖 SQL 层（`dsl` / `sqlx`）；② 让 `web` 的 L1 校验与 `sqlx` 的 `PO.Validate` 共用同一份「元数据 → 校验器」构造逻辑。
> 前提：`dsl` 的生成器零改动（`_sch` 结构体、`dsl.Of` / `dsl.RegisterAttributeMeta` 文本不变）。

> **变更记录（实现落地后）**：为了让胶水/适配层「对库使用者完全透明」，中立元数据包 `meta` 与桥接包 `bridge` 一并移入 `internal/`（即 `internal/meta`、`internal/bridge`）。包名不变，仅路径位于 `internal/` 下：模块内（`dsl`/`web`/`sqlx`/测试/e2e）仍可 import；外部使用者无法 import，但仍可通过 `dsl` 的别名/转发正常使用元数据（已用一个外部 module 实测验证编译通过）。下文出现的 `meta` / `bridge` 均按此路径理解。
>
> **变更记录（web 包文件归并后）**：`web` 包源码由 9 个文件归并为 2 个（按业务语义命名）：[schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go)（`Schema` 契约 + `Validate`/`ValidateRequest` 管线 + `OverrideFunc`/`SchemaFor`/`ValidationError` + 字段契约 `ViewField` 与实现 `field[T]`/`AttrField`/`Field`/复合构造器/解码/校验辅助）、[value_object.go](file:///Users/kcmvp/sandbox/goat/web/value_object.go)（`ValueObject`/`VO` + 类型化取值 + `VOFromAttrs`）。测试同步归并为 [schema_test.go](file:///Users/kcmvp/sandbox/goat/web/schema_test.go) / [field_test.go](file:///Users/kcmvp/sandbox/goat/web/field_test.go) / [value_object_test.go](file:///Users/kcmvp/sandbox/goat/web/value_object_test.go)。故本文 §1/§5 出现的旧路径按「`web/view_field.go` / `web/helpers.go` / 其后的 `web/field.go` → `web/schema.go`；`web/schema_for.go` → `web/schema.go`；`web/vo.go` / `web/bridge.go` → `web/value_object.go`；`web/schema_for_test.go` / `web/validate_request_test.go` → `web/schema_test.go`；`web/bridge_test.go` / `web/vo_test.go` → `internal/bridge/bridge_test.go`（随 Step 3 桥接抽取一并迁出 web）」理解，其行号锚点已因归并失效。同时三个符号降为包内私有：`VOFrom` → `voFrom`、`Schema.Fields()` → `fieldList()`、`ValueObject.Fields()` → `fields()`。

---

## 0. 一句话结论

现在「字段元数据」被错误地放在了 SQL 语义包 `dsl` 里，导致纯元数据（`Name/Column/Type`）与 SQL 语义（`SelectSQL/selectSourceIDs`…）绑在同一个类型上，外部层 `web` 因此被迫依赖 `dsl`。解法是**把元数据下沉到一个中立包**（本方案取名 `meta`），`dsl` 用「类型别名 + 转发函数」保持公开名不变；**校验器构造逻辑下沉到 `validator`**，`web` 与 `sqlx` 共用；最后把返回 `*sqlx.PO` 的桥接函数移到独立 `bridge` 包，彻底摘掉 `web → sqlx`。

三个 Step 互相独立，可分批落地；Step 1+2 是纯内部重构（对外行为不变），Step 3 有公开 API 位置变更。

---

## 1. 现状（重构前的实测证据）

### 1.1 当前 import 图（`go list -f '...' ./web ./sqlx ./dsl ./validator ./entity`）

```
web    → dsl, entity, sqlx, utils, validator, web/internal, samber/mo, tidwall/gjson
sqlx   → dsl, entity, internal/adapter, persistent, record, validator
dsl    → entity, persistent
validator → (仅 stdlib)
entity → (空)
```

- `go list -deps ./web` 的 goat 子集：`entity, persistent, dsl, internal/adapter, utils, record, validator, sqlx, web/internal, web`。
- 即 **`web → sqlx → dsl`**，且 **`web → dsl` 直接存在**。SQL 层（`dsl`、`sqlx`）被整体拖进外部层。

### 1.2 问题 1：web 为什么被迫依赖 `dsl`（传传递赖之外还有直接依赖）

`web` 直接引用 `dsl` 的位置（均为**纯元数据**用途）：

| 文件 | 引用 | 用途 |
|---|---|---|
| [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go)（原 `view_field.go`） | `attr dsl.Attribute[T]` | 取 `attr()` 的 Name / Type |
| [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go)（原 `schema_for.go`） | `dsl.Attribute[T]`、`dsl.AttrsOf[T]` | Override 句柄类型 + 遍历实体字段 |
| [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go)（原 `schema_for.go`） | `dsl.Attribute[T]` | 由属性派生 ViewField |
| [value_object.go](file:///Users/kcmvp/sandbox/goat/web/value_object.go)（原 `bridge.go`） | `dsl.Attribute[T]`、`dsl.AttrsOf[T]` | VOFromAttrs / POFromValueObject |
| [value_object.go](file:///Users/kcmvp/sandbox/goat/web/value_object.go)（原 `vo.go`） | `dsl.AttrsOf[T]`、`dsl.Attribute[T]` | 遗留 `ToPO` |

web 引用 `sqlx` 的位置：仅 [value_object.go](file:///Users/kcmvp/sandbox/goat/web/value_object.go)（`POFromValueObject` → `*sqlx.PO`，原 `bridge.go`）与同文件（`ToPO` → `*sqlx.PO`，原 `vo.go`）。

关键事实：`web` 需要的只是 **`Name() / Column() / Type()` 三个元数据**，却因为 `dsl.Attribute[T]`（= `func() Mapping[T]`）与「SQL 列语义」写在同一个包里，被迫 import 整个 SQL DSL。

### 1.3 问题 2：L1 校验逻辑两处重复（web 一份、sqlx 一份）

| 能力 | web 实现 | sqlx 实现 | 是否可收敛 |
|---|---|---|---|
| 实体类型名 | [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go) `typeName[T]` | [po_validate.go#L16](file:///Users/kcmvp/sandbox/goat/sqlx/po_validate.go#L16) `typeName[T]` | 100% 收敛 |
| 类型擦除校验器 | [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go) `erasedValidator{name,fn}` | [po_validate.go#L24](file:///Users/kcmvp/sandbox/goat/sqlx/po_validate.go#L24) `erasedPOValidator{name,fn}` | 结构完全一致，100% 收敛 |
| L1 约束 → 校验器 | [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go) `maxLengthErased` / `decimalErased` / `injectL1` | [po_validate.go#L32-L93](file:///Users/kcmvp/sandbox/goat/sqlx/po_validate.go#L32-L93) `poValidatorsFor` | 逻辑等价，100% 收敛 |
| L2 用户校验器擦除 | [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go) `eraseValidators[V]` | 无（PO 只需 L1） | 归 validator，web 调用 |
| 去重（C-7-2） | [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go) `mergeValidators` | 无 | 归 validator，web 调用 |

两处唯一真源相同：`validator.GlobalConstraintsFor(entityTypeName, fieldName)` → `FieldConstraints{Required,MaxLength,Precision,Scale}`（[constraint_provider.go](file:///Users/kcmvp/sandbox/goat/validator/constraint_provider.go)）。分叉的只是「把 `FieldConstraints` 变成可执行校验器」这一步。

---

## 2. 根因

- **问题 1 根因**：`Attribute[T]` / `Mapping[T]` / 属性注册表 / `AttributeMeta` 都是**纯字段元数据**，却被定义在 `dsl`（一个承载 SQL 语义的包）里。外部层要复用元数据，就只能 import SQL 包。
- **问题 2 根因**：`FieldConstraints → 校验器` 的构造逻辑没有单一实现，`web` 与 `sqlx` 各写一份；`typeName` 也各写一份。

---

## 3. Go 语言机制约束（决定了方案形态，不可绕过）

这两条硬约束决定「不能只用 type alias 一把梭」：

1. **不能给别的包定义的类型（含 alias 目标）在本包声明方法。**
   若 `type Attribute[T] = meta.Attribute[T]`，则 `dsl` 无法再定义 `func (a Attribute[T]) SelectSQL()`。而 `dsl` 的 `SelectCol` / `ColOf` 接口要求 `Attribute[T]` 具备这些方法，所以 **`dsl.Attribute[T]` 必须是在 `dsl` 中定义的具名类型（不能是 alias）**。

2. **接口中的未导出方法是「包限定」的。**
   `dsl.SelectCol` 含 `selectSourceIDs() []sourceID`、`seal()`、`isAggregate()` 等未导出方法；这些方法只有 `dsl` 内的类型能实现。所以 **承载这些方法的类型（`Attribute` / `Ref` / `aggregateFunc` / 各 builder）必须留在 `dsl`**。

由此得到的设计约束：

- `Mapping[T]` 可以搬去中立包（其唯一实现 `mapping[T]` 一起搬，`seal()` 才自洽）。
- `Attribute[T]` 保留在 `dsl` 作为**具名类型**（`type Attribute[T entity.Entity] meta.Attribute[T]`），SQL 方法继续写在 `dsl`。
- **`web` 不接收具体的 `dsl.Attribute[T]`，而是接收一个「导出方法接口」**——由中立包定义、由 `dsl.Attribute[T]` 和 `meta.Mapping[T]` 共同实现的 `meta.Field`：

  ```go
  // meta 包
  type Field interface {   // 注意：非泛型
      Name() string
      Column() string
      Type() reflect.Type
  }
  ```

  在 `dsl.Attribute[T]` 上补 3 个导出方法（`Name/Column/Type`，转发到 `a()`）即可让它自动满足 `meta.Field`。调用点仍然写 `orders.OrderSch.CustomerID`（无需 `()`），无需转换。

3. **Go 类型推导无法从「具体泛型类型」推导到「参数化接口类型」的参数**（实现期实测确认，`cannot infer T`）。
   例如 `func Opt[T entity.Entity](f Field[T])`（`Field[T]` 为参数化接口）在 `Opt(a)`（`a` 为 `Attr[Ord]`）处编译失败；而把形参改为**非泛型接口** `interface{ Name() string }` 即通过（实测 BUILD_OK）。

   推论（关键修正）：`meta.Field` **必须是非泛型接口**。因此下列「不显式传类型参数」的 helper 形参只能用 `meta.Field`，且它们**不能再带 `T` 类型参数**（`T` 无法被推导）：
   - `web.OptionalAttr / RequiredAttr / WithoutAllValidators(attr meta.Field) OverrideFunc`（原 `T` 去掉；`T` 原本也只是从 `attr` 推导，无额外约束力）；
   - `web.WithValidatorsOf[V validator.FieldType](attr meta.Field, vfs ...validator.Validator[V])`（去掉 `T`，只留可推导的 `V`）；
   - `web.VOFromAttrs[T entity.Entity](attrs ...meta.Field)`（`T` 仅用于无参时回退注册表，保留为显式类型参数，调用点已写 `VOFromAttrs[models.Order](...)`）。
   显式传类型参数的调用（`AttrField[models.Order, string](...)`、`WithValidatorsOf[string](...)`、`meta.AttrsOf[T]()`、`SchemaFor[T]()`）不受影响。

   同时，`overrideOnAttr` / `WithValidatorsOf` 的匹配**不能再用 `attrAny.(dsl.Attribute[T])` + `reflect.DeepEqual`**（无法拿到 `T`，且 dynamic type 不同），改为断言到 `meta.Field` 并按 `Name()+Column()+Type()` 比较（与原 `Mapping` 值比较等价）。

---

## 4. 目标架构

```
                ┌──────────────┐
                │   entity     │  TableName() 契约（不动）
                └──────┬───────┘
                       │
                ┌──────▼───────┐        ┌──────────────┐
                │    meta      │◄───────│  validator   │  两个中立/叶子包
                │ Mapping      │        │ FieldConstraints
                │ Attribute    │        │ Erased/L1/Merge/Erase
                │ Field(接口)  │        │ （均不依赖 dsl/web/sqlx）
                │ 注册表        │        └──────┬───────┘
                │ AttributeMeta│               │
                └───┬──────┬───┘               │
                    │      │                   │
          ┌─────────▼──┐   │        ┌──────────▼─────────┐
          │    dsl     │   └───────►│        web         │
          │ Attribute  │            │ meta + validator   │
          │ SelectCol  │            │ utils + gjson + mo │
          │ Source/Ref │            │ ✗ dsl  ✗ sqlx      │
          └─────┬──────┘            └─────────┬──────────┘
                │                             │
          ┌─────▼──────┐              ┌───────▼────────┐
          │    sqlx    │              │    bridge      │ 仅此包同时依赖 web+sqlx
          │ dsl+validator│            │ web+dsl+sqlx   │
          └────────────┘              └────────────────┘
```

目标依赖（单向，无环）：

| 包 | 允许依赖 | 明确禁止 |
|---|---|---|
| `entity` | — | 全部 |
| `meta`（新） | `entity` + stdlib(reflect/sync) | dsl / validator / web / sqlx |
| `validator` | stdlib（不变） | dsl / web / sqlx |
| `dsl` | `entity` + `persistent` + `meta` | validator / web / sqlx |
| `sqlx` | `dsl` + `entity` + `meta` + `persistent` + `record` + `validator` + internal/adapter | web / cmd / generator |
| `web` | `entity` + `meta` + `validator` + `utils` + gjson + mo + web/internal | **dsl / sqlx** / cmd / generator |
| `bridge`（新） | `web` + `dsl` + `sqlx` + `entity` + `utils` | cmd / generator |

> 与 spec NFR-1 的差异：把「web 可依赖 dsl/sqlx」收紧为「web 不得依赖 dsl/sqlx」，并新增中立包 `meta`。这属于 spec 的**加强**，需要同步更新 NFR-1 与 AC-8 措辞。

---

## 5. 改动方案（文件级清单）

### Step 1 —— 抽中立元数据包 `meta`（纯内部重构，公开行为不变）

**新增 `meta/attribute.go`**（内容基本是现 `dsl` 的搬迁 + 一个导出接口）：

```go
package meta

type Mapping[T entity.Entity] interface {   // 原样搬自 dsl.Mapping（含 seal）
    Name() string
    Column() string
    Type() reflect.Type
    seal()
}

// Field 是外部层（web）使用的导出方法视图（非泛型，见 §3 约束 3）。
type Field interface {
    Name() string
    Column() string
    Type() reflect.Type
}

// Attribute 是生成代码持有的列句柄（原始函数类型；SQL 语义方法留在 dsl）。
type Attribute[T entity.Entity] func() Mapping[T]

func (a Attribute[T]) Name() string       { return a().Name() }
func (a Attribute[T]) Column() string     { return a().Column() }
func (a Attribute[T]) Type() reflect.Type { return a().Type() }

func Of[T entity.Entity](name, column string, typ reflect.Type) Attribute[T] { /* 原 dsl.Of */ }
func AttrsOf[T entity.Entity]() ([]Attribute[T], bool)                       { /* 原 dsl.AttrsOf */ }
func TypeName[T entity.Entity]() string                                      { /* 原 typeName */ }

// 私有：mapping[T]、attrSet、attrRegistry、registerAttribute、attrsOf（整体搬自 dsl_impl.go）
```

**新增 `meta/attribute_meta.go`**：整体搬 [attribute_meta.go](file:///Users/kcmvp/sandbox/goat/dsl/attribute_meta.go)（`AttributeMeta` / `RegisterAttributeMeta` / `AttributeMetaOf` / `PrimaryKeysOf` / `UniqueAttrsOf`），类型由 `dsl.Attribute[T]` 换成 `meta.Attribute[T]`。

**改 [dsl/dsl.go](file:///Users/kcmvp/sandbox/goat/dsl/dsl.go)**（L17-L50 一带）：

```go
type Mapping[T entity.Entity] = meta.Mapping[T]

// 具名类型（不能是 alias，见 §3）；SQL 方法继续写在 dsl
type Attribute[T entity.Entity] meta.Attribute[T]

func (a Attribute[T]) Name() string       { return a().Name() }
func (a Attribute[T]) Column() string     { return a().Column() }
func (a Attribute[T]) Type() reflect.Type { return a().Type() }

func Of[T entity.Entity](name, column string, typ reflect.Type) Attribute[T] {
    return Attribute[T](meta.Of[T](name, column, typ))
}
func AttrsOf[T entity.Entity]() ([]Attribute[T], bool) {
    as, ok := meta.AttrsOf[T]()
    if !ok { return nil, false }
    out := make([]Attribute[T], len(as))
    for i, a := range as { out[i] = Attribute[T](a) }
    return out, true
}
```

保留不动：`Source` / `Ref` / `Bind` / `ColOf` / `SelectCol` / `SelectSQL` / `Builder` / `Cols` / `ResultType` 及全部聚合、条件、JOIN 函数。

**改 [dsl/dsl_impl.go](file:///Users/kcmvp/sandbox/goat/dsl/dsl_impl.go)**：删除 `attrSet` / `attrRegistry(Mu)` / `registerAttribute` / `attrsOf`（[L18-L83](file:///Users/kcmvp/sandbox/goat/dsl/dsl_impl.go#L18-L83)）与 `mapping[T]`（[L276-L294](file:///Users/kcmvp/sandbox/goat/dsl/dsl_impl.go#L276-L294)）。`Attribute[T]` 的各 SQL 方法（[L129-L147](file:///Users/kcmvp/sandbox/goat/dsl/dsl_impl.go#L129-L147)、[L296](file:///Users/kcmvp/sandbox/goat/dsl/dsl_impl.go#L296)）中 `a()` 返回值类型不变（`meta.Mapping[T]` == `dsl.Mapping[T]`），无需改动。

**改 [dsl/attribute_meta.go](file:///Users/kcmvp/sandbox/goat/dsl/attribute_meta.go)**：改为薄转发 + 别名，保持生成器文本不变：

```go
type AttributeMeta = meta.AttributeMeta

func RegisterAttributeMeta[T entity.Entity](attr Attribute[T], m AttributeMeta) {
    meta.RegisterAttributeMeta[T](meta.Attribute[T](attr), m)
}
func AttributeMetaOf[T entity.Entity](attr Attribute[T]) (AttributeMeta, bool) {
    return meta.AttributeMetaOf[T](meta.Attribute[T](attr))
}
func PrimaryKeysOf[T entity.Entity]() []Attribute[T] { /* 转 meta.PrimaryKeysOf 结果 */ }
func UniqueAttrsOf[T entity.Entity]() []Attribute[T]  { /* 转 meta.UniqueAttrsOf 结果 */ }
```

> 注意 `metaKey.attrType = reflect.TypeOf(attr)`：注册与查询都经 `meta` 用同一类型 `meta.Attribute[T]`，一致性成立；`dsl` 侧在两个方向做转换即可。

**改 `web`（全面去 `dsl`）**：

| 文件 | 改动 |
|---|---|
| [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go)（原 `helpers.go`） | 删 `typeName` / `erasedValidator` / `mergeValidators` / `eraseValidators` / `maxLengthErased` / `decimalErased` / `injectL1`（Step 2 收敛）；保留 `fieldValueType` / `typedJson` / `typedNumber` / `typedString` |
| [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go)（原 `view_field.go`） | `field.validators` 改为 `[]validator.Erased`；`AttrField[T,V](attr meta.Field, vfs ...any)`；用 `attr.Name()/attr.Type()` 取代 `attr()`；L1 改 `validator.L1Validators(meta.TypeName[T](), name, want)`；合并改 `validator.MergeValidators` |
| [schema.go](file:///Users/kcmvp/sandbox/goat/web/schema.go)（原 `schema_for.go`） | `OverrideFunc` 参数语义不变；`OptionalAttr/RequiredAttr/WithoutAllValidators(attr meta.Field)`、`WithValidatorsOf[V](attr meta.Field, ...)`（去掉 `T`，见 §3 约束 3）；匹配由 `attrAny.(dsl.Attribute[T])` 改为 `attrAny.(meta.Field)`，比较 `Name()+Column()+Type()`；`SchemaFor` 改 `meta.AttrsOf[T]()`；`schemaFieldFor[T](attr meta.Attribute[T])` |
| [value_object.go](file:///Users/kcmvp/sandbox/goat/web/value_object.go)（原 `bridge.go`） | `VOFromAttrs[T](attrs ...meta.Field) VO` 保留在 web；`POFromValueObject` **移出**（见 Step 3） |
| [value_object.go](file:///Users/kcmvp/sandbox/goat/web/value_object.go)（原 `vo.go`） | `ToPO` **移出**（见 Step 3）；`voFrom` / `Put` / `VO` / `Attribute`(Name-only) / `Name` 保留 |
| `web/*_test.go` | [schema_test.go](file:///Users/kcmvp/sandbox/goat/web/schema_test.go) 的 `dsl.Of` / `dsl.AttrsOf` → `meta.Of` / `meta.AttrsOf`（`dsl.Of` 是 `meta.Of` 的转发，注册表同一份，等价） |

**改 `sqlx`（元数据来源切换）**：

| 文件 | 改动 |
|---|---|
| [po.go](file:///Users/kcmvp/sandbox/goat/sqlx/po.go#L18-L59) | `poField.validators` 改 `[]validator.Erased`；`validators:` 改 `validator.L1Validators(meta.TypeName[T](), m.Name(), m.Type())` |
| [po_validate.go](file:///Users/kcmvp/sandbox/goat/sqlx/po_validate.go) | 删 `typeName` / `erasedPOValidator` / `poValidatorsFor`；`PO.Validate` 改遍历 `[]validator.Erased`；`POValidationError` 保留 |

> `sqlx` 的 PO 公开 API 仍用 `dsl.Attribute[T]`（sqlx 属于 SQL 层，允许依赖 dsl），无需改动其调用面。

**Step 1 产出校验**：`go list -deps ./web` 不再包含 `dsl`、`sqlx`（此时 bridge 尚未建，需先做 Step 3 才彻底摘掉 sqlx；若单独先做 Step 1，可验证「web 不再直接引用 dsl」但仍有 sqlx→dsl 传递依赖）。

---

### Step 2 —— 校验构造逻辑下沉 `validator`（与 Step 1 可同时做）

**新增 `validator/erased.go`**：

```go
package validator

type Erased struct {
    Name string
    Fn   func(any) error
}

// L1Validators 把 DDL 约束编译成类型擦除校验器（原 web.injectL1 + sqlx.poValidatorsFor 的唯一实现）。
// 约束形状与 Go 字段类型不匹配属配置期错误 → panic（统一消息，去掉 web./sqlx. 前缀）。
func L1Validators(entityTypeName, fieldName string, typ reflect.Type) []Erased

// MergeValidators 按 Name() 严格去重（C-7-2），重名 panic（保留中文提示语）。
func MergeValidators(field string, groups ...[]Erased) []Erased

// Erase 把 Validator[V] / ValidateFunc[V] 擦除为 Erased（原 web.eraseValidators）。
func Erase[V FieldType](vfs ...any) []Erased
```

**删除的重复**：`web.injectL1/maxLengthErased/decimalErased/eraseValidators/mergeValidators/erasedValidator`、`sqlx.poValidatorsFor/erasedPOValidator`、两处 `typeName`（改 `meta.TypeName[T]()`）。

**保持独立**（不同语义，不合并）：`web.ValidationError`（按请求 JSONKey 路径聚合）与 `sqlx.POValidationError`（按字段逻辑名聚合）。

**等价性核对**：
- web 原 `injectL1[V]` 用 `fieldValueType[V]()` 判定 string/float；统一后改用属性 `Type()`。因 `AttrField` 已先断言 `attr.Type() == fieldValueType[V]()`，二者等价。
- sqlx 原 `poValidatorsFor` 用 `typ`，签名一致，直接替换。
- panic 文案统一（去掉包前缀），需同步更新 [po_test.go](file:///Users/kcmvp/sandbox/goat/sqlx/po_test.go) / web 测试中若断言了具体文案。

---

### Step 3 —— 摘掉 `web → sqlx`（公开 API 位置变更，可选分期）

**新增 `bridge/bridge.go`**（唯一同时依赖 web + sqlx 的胶水包）：

```go
package bridge

// 原 web.POFromValueObject
func POFromValueObject[T entity.Entity](vo web.ValueObject, attrs ...dsl.Attribute[T]) (*sqlx.PO[T], error)

// 原 web.ToPO
func ToPO[T entity.Entity](vo web.VO, ignores ...web.Attribute) (*sqlx.PO[T], error)
```

**调用点变更**（仅 2 处生产代码 + 1 处 e2e）：

| 调用点 | 现值 | 改为 |
|---|---|---|
| [e2e/e2e_usage_test.go#L115](file:///Users/kcmvp/sandbox/goat/e2e/e2e_usage_test.go#L115) | `web.POFromValueObject` | `bridge.POFromValueObject` |
| 原 `web/bridge_test.go` → [internal/bridge/bridge_test.go](file:///Users/kcmvp/sandbox/goat/internal/bridge/bridge_test.go) | `POFromValueObject`（同包） | 移到 `bridge` 包，测试一并迁移 |
| 原 `web/vo_test.go`（`ToPO`） | 同包 `ToPO` | 迁移到 [internal/bridge/bridge_test.go](file:///Users/kcmvp/sandbox/goat/internal/bridge/bridge_test.go) |

**`web` 侧连带删除**：原 `bridge.go` 中 `POFromValueObject`（`VOFromAttrs` 保留在 [value_object.go](file:///Users/kcmvp/sandbox/goat/web/value_object.go)）、原 `vo.go` 中 `ToPO`，并去掉 `dsl`/`sqlx` import。

> 备选：若希望 `web` 侧完全不出现「桥」概念，也可把 `bridge` 命名为 `sqlweb` / `wire`；命名待定（见 §8）。

---

## 6. 兼容性与风险

| 项 | 结论 |
|---|---|
| **生成器 diff = 0** | 成立。生成器只输出 `dsl.Of` / `dsl.Source` / `dsl.Ref` / `dsl.Bind` / `dsl.SourceOf` / `dsl.As` / `dsl.RegisterAttributeMeta` / `dsl.AttributeMeta` / `dsl.Attribute[...]`，这些名字全部保留（部分改为 alias/转发）。[schema.tmpl](file:///Users/kcmvp/sandbox/goat/internal/generator/schema.tmpl) 与 [strsql_gen.go](file:///Users/kcmvp/sandbox/goat/testdata/models/strsql_gen.go) 不变。 |
| **AC-9「dsl.Mapping 4 方法不变」** | 契约不变（`dsl.Mapping` 仍是 4 方法的 `Name/Column/Type/seal`），但**接口定义位置**从 `dsl/dsl.go` 移到 `meta`，`dsl` 仅 alias。若 AC-9 以「dsl.go 内出现该 interface 定义」为证据，需把措辞改为「`dsl.Mapping` 为 `meta.Mapping` 的别名，4 方法契约不变」。 |
| **用户调用点变化** | Step 1/2：日常调用（`dsl.Eq(OrderSch.ID,…)`、`web.AttrField[Order,string](OrderSch.CustomerID)`、`SchemaFor`、`OptionalAttr[Order](OrderSch.Status)`）**零变化**。Step 3：`web.POFromValueObject` / `web.ToPO` 改名为 `bridge.*`（import 路径变化）。 |
| **公开 API 增删** | Step 1 新增 `meta` 包（新公开面）；`dsl.Attribute[T]` 新增 3 个导出方法（附加，非破坏）；其余签名不变。 |
| **`web` 变「更纯」** | 达成「framework-agnostic + SQL-agnostic」；[schema_test.go](file:///Users/kcmvp/sandbox/goat/web/schema_test.go) 的框架无关扫描可顺带扩展到断言 `web` 不 import `dsl`/`sqlx`。 |
| **spec 影响** | 需同步更新 spec.md：NFR-1 分层表（web 禁 dsl/sqlx；新增 meta 行）、FR-6.1/6.3（函数迁移到 `bridge`）、AC-7（e2e 调用改 `bridge.`）、AC-8（分层断言）、AC-9（Mapping 位置）。tasks.md Task 3/6 的 `web.POFromValueObject` 引用需改。 |
| **风险点** | ① `meta` 与 `dsl` 双 `Attribute` 概念需在文档/注释讲清（`dsl.Attribute`=具名扩展类型，`meta.Attribute`=原始句柄）；② `PrimaryKeysOf/UniqueAttrsOf` 空结果需保持返回 `nil`（不要变成空切片）以兼容既有测试；③ `metaKey.attrType` 依赖注册/查询同一类型，务必只经 `meta` 注册与查询。 |

---

## 7. 验证计划

落地后依次执行：

1. `go build ./...`、`go vet ./...`；
2. `go test ./... -race -count=1`（含 `e2e`）；
3. 分层依赖断言（脚本化，对应 AC-8 强化版）：
   - `go list -deps ./web` 不含 `github.com/kcmvp/goat/dsl`、`.../sqlx`；
   - `go list -deps ./meta` 不含 `dsl/sqlx/web/validator`；
   - `go list -deps ./dsl` 不含 `validator/web/sqlx`；
   - `go list -deps ./sqlx` 不含 `web`；
   - `go list -deps ./validator` 不含业务包；
4. 生成器零改动：`git diff --stat internal/generator cmd/strsql testdata/models/strsql_gen.go` 为空；
5. 行为等价：现有 `web`（Schema.Validate 覆盖率 ≥85%）、`sqlx`（PO 校验）、`e2e`（stub driver 全链路）测试全绿即视为等价。

---

## 8. 决策点与选项权衡（本轮只做 review，不写代码）

> 本节把上一轮提出的三个问题展开为「选项 × 优点 × 缺点 × 影响面」。每个决策点附「倾向项」仅代表文档作者意见，**最终由本轮 review 决定**，决定后再进入实现。

### 决策点 A —— 中立元数据包取名

背景：新包承载 `Mapping` / `Attribute` / 注册表 / `AttributeMeta`，被 `dsl`、`web`、`sqlx` 共用（§5 Step 1）。命名要同时满足：① 语义贴切；② 不与既有标识符冲突；③ 未来可扩展（可能还要放 `TypeName` 之类）。

| 选项 | 优点 | 缺点 / 风险 | 影响面 |
|---|---|---|---|
| **`meta`**（倾向） | 语义准确（实体元数据）；与 `dsl.Mapping`、`web.field[T]`、`web.Schema` 均不撞名；短、好读 | 「meta」偏抽象，初次阅读需要一句注释解释边界 | 新增 `meta/`；`dsl`/`web`/`sqlx` 改 import |
| **`field`** | 最贴「字段」直觉；`field.Attribute` / `field.Mapping` 读起来自然 | 与 `web/schema.go` 内私有类型 `field[T]` **同名**，两处 `field` 混用易误读；若将来把 ViewField 也下沉更冲突 | 新增 `field/`；web 内需注意 `field` 包名 vs 私有类型名 |
| **`schema`** | 贴「schema 元数据」；DDL 语境下自然 | 与 `web.Schema`（请求校验蓝图）**概念高度撞车**，二者都叫 schema 但语义不同，最容易误解 | 新增 `schema/`；文档/注释需反复区分两类 schema |
| **`model`** | 口语化「底层模型元数据」，贴近用户原话「底层模型的元数据」 | 与 `entity`（用户定义的实体模型）语义重叠，边界模糊；`model.Attribute` 略绕 | 新增 `model/` |

作者意见：**`meta` 优于其余三者**——它是唯一对既有标识符（`field[T]`、`Schema`、`entity`）零冲突的命名，命名冲突的成本高于「抽象」的成本。

### 决策点 B —— 本轮实现范围（是否包含 Step 3）

背景：Step 1（抽 `meta`）+ Step 2（校验下沉 `validator`）是纯内部重构；Step 3（把返回 `*sqlx.PO` 的桥接函数移出 `web`）会变更公开 API 的 import 路径。两种范围都可行，区别在「解耦是否彻底」与「公开 API 是否动」。

| 选项 | 优点 | 缺点 / 风险 | 解耦效果 |
|---|---|---|---|
| **仅 Step 1+2** | 改动面最小；**公开 API 零位置变化**（`web.POFromValueObject` / `web.ToPO` 原地保留）；可独立验证、易回滚；`web` 不再**直接** import `dsl` | `web` 仍 import `sqlx`，而 `sqlx → dsl`，故 `go list -deps ./web` **仍含 `dsl`**（传递依赖）；未达成「外部层与 SQL 层不依赖」的最终目标；`web` 仍是「半解耦」中间态 | 只去掉 `web → dsl` 直接依赖 |
| **Step 1+2+3**（倾向） | 彻底解耦：`web` 的 `go list -deps` **完全不含 `dsl` / `sqlx`**；`web` 成为真正 SQL-agnostic 的外部层；依赖图干净、可长期锁定（配 AC-8 断言） | **公开 API 位置变更**：`POFromValueObject` / `ToPO` 迁到 `bridge` 包，需改 e2e、`web` 测试、spec FR-6.1/6.3；**新增第三个包**（概念/维护成本）；`bridge` 本身是「必须存在的耦合点」，需接受它只做 VO→PO 搬运 | `web` 与 SQL 层完全无依赖 |

补充：Step 3 的「桥接包」命名（若选此范围）：

| 选项 | 优点 | 缺点 |
|---|---|---|
| **`bridge`**（倾向） | 直白表达「桥接 web 与 sqlx」；与既有 web 桥接概念（原 `web/bridge.go`，现 `web/value_object.go`）延续 | 「bridge」略通用 |
| **`sqlweb`** | 一眼看出它连接 sql 与 web | 名字偏拙；不像库该有的包名 |
| **`wire`** | 短；有「装配/接线」含义 | 与 `google/wire` 之类既有库联想，易混淆 |

作者意见：**选 Step 1+2+3**。用户原始诉求明确是「外部层与 SQL 层不能有依赖」，仅 Step 1+2 无法满足；且 `POFromValueObject` / `ToPO` 的调用点极少（生产 0 处 + e2e 1 处 + 测试 2 处），迁移成本低。

### 决策点 C —— 是否同步修订 spec（NFR-1 / FR-6 / AC-7~9）

背景：本方案相对 spec 现状有「加强 + 迁移」两类偏差：① NFR-1 原允许 `web` 依赖 `dsl`、`sqlx`；② `web.POFromValueObject` / `web.ToPO` 位置迁移；③ `dsl.Mapping` 定义位置从 `dsl.go` 移到 `meta`（AC-9 证据形态变化）。

| 选项 | 优点 | 缺点 / 风险 |
|---|---|---|
| **同步修订**（倾向） | spec 与实际一致，AC 可执行、可断言；后续 reviewer 不被误导；AC-8/AC-9 的验收证据与真实代码对得上 | 需改动 spec 多节（NFR-1 分层表、FR-6.1/6.3、AC-7~9、tasks.md Task 3/6 引用）；若实现阶段还有微调，需再回填一次 |
| **暂不动 spec** | 本轮零 spec 改动，先聚焦设计/代码；避免过早改文档 | spec 与代码漂移；AC-8（分层依赖）、AC-9（Mapping 4 方法）会**误判**：按旧措辞「web 可依赖 dsl/sqlx」「dsl.go 内含 Mapping 定义」去验收会与实现冲突；后续补文档时容易遗漏 |

作者意见：**同步修订**。本方案的改动恰恰落在了 NFR-1 与 AC-8/AC-9 的判定口径上，不改 spec 会让这两条 AC 失去意义；建议随实现同批提交 spec 修订。

### 决策点 D（次要）—— `web.Attribute`（Name-only 遗留接口）是否与 `meta.Field[T]` 合并

| 选项 | 优点 | 缺点 |
|---|---|---|
| **保留不动**（倾向） | 不扩大改动面；仅被遗留 `voFrom` / `Put` / `ToPO` 使用，与本方案主线无关 | 项目内出现「两个 Attribute 概念」（`web.Attribute`、`meta.Attribute`），需注释区分 |
| 合并/废弃 | 概念更统一 | 触及遗留 API，超出本次解耦范围，风险大于收益 |

作者意见：**保留不动**，仅在设计文档与代码注释里标明二者边界，留待后续独立清理。

---

### 8.1 决策矩阵（供 review 勾选）

| 决策点 | 选项 | review 结论（待填） |
|---|---|---|
| A. 中立包命名 | `meta` / `field` / `schema` / `model` | |
| B. 实现范围 | Step 1+2 / **Step 1+2+3** | |
| B'. 桥接包命名（若选 B=1+2+3） | `bridge` / `sqlweb` / `wire` | |
| C. 同步修订 spec | 修订 / 暂不动 | |
| D. `web.Attribute` 处置 | 保留 / 合并 | |
