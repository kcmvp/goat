# Spec: 将 xql 的 View Object / Value Object / Validator 定义体系迁移到 goat（v3，含三层验证 + PO 自动验证）

## 0. 核心设计一句话总结

**把 xql 的四层（validator + field/constraints + schema/validate + valueobject/persistence binding）整体迁入 goat，
让 DDL 约束 100% 来自 `strsql gen`（本阶段先手写 provider、下一阶段自动生成约束表），
三个典型场景的验证（Web 入参 VO / Service 落库 PO / 可选补充场景 3）全部自动触发，不依赖用户手写校验代码。**

---

## 1. 背景与问题 (Problem)

当前项目拆分为两个 Go module：

- **xql** ([field.go](file:///Users/kcmvp/sandbox/xql/field.go), [view/vo.go](file:///Users/kcmvp/sandbox/xql/view/vo.go), [validator/validator.go](file:///Users/kcmvp/sandbox/xql/validator/validator.go), [constraint.go](file:///Users/kcmvp/sandbox/xql/constraint.go))：提供一整套「PersistentField[T] 持久化字段 + 验证器工厂全家桶 + Schema.Validate() + ValueObject 类型化取值」体系，但它描述字段元数据的方式是 `NewField[E,T](column, view, validators...)`，与 goat 已有的 Attribute 体系彼此独立。
- **goat** ([dsl/dsl.go](file:///Users/kcmvp/sandbox/goat/dsl/dsl.go), [web/value_object.go](file:///Users/kcmvp/sandbox/goat/web/value_object.go), [sqlx/po.go](file:///Users/kcmvp/sandbox/goat/sqlx/po.go), [sqlx/save.go](file:///Users/kcmvp/sandbox/goat/sqlx/save.go))：已实现 `strsql gen` 从 struct 生成 `Attribute[T]`（通过 `dsl.Of[T]` 注册到全局注册表）、极简 web.VO / sqlx.PO / Save 流程，但**缺少**：
  - 结构化的 validator 工厂；
  - Web 入参 Schema 蓝图 + 自动验证；
  - PO 落库前的自动验证（含 DDL 约束 + 业务约束）。

**核心痛点：元数据双轨 + 验证靠人肉**
- xql `NewField[E,T](column, view, validators...)` 与 goat `dsl.Of[T](name, column, typ)` 描述同一套字段，信息重复、难以对齐；
- goat 没有通用 validator 模块，用户只能在 handler / service 层手写 if-else 校验，不符合 fail-fast 哲学；
- **更重要的是（您明确指出的）**：本项目存在三个验证驱动场景，尤其 PO 落库前验证必须自动发生，而目前完全缺失；
- `Save[T](ctx, po)` 只能做 present/type 检查，不检查 varchar 长度、decimal 精度、业务枚举合法等，导致脏数据只能靠 DB 层抛错。

**设计目标（Goals）**：
1. **迁移 xql 的四层能力到 goat 并合并为统一的 attribute 元数据来源**：PersistentField 消亡，所有字段元数据（逻辑名/列名/Go 类型 + DDL 约束 + 业务约束）都围绕 goat 已生成的 `Attribute[T]` 组装，不再二次定义。
2. **独立的 validator 通用模块**：字符串/数值/小数/布尔/URL/Email/字符集/匹配/OneOf 等验证器工厂全家桶，与 xql 等价对齐。
3. **两个验证场景落地，全部必须"自动发生"（用户要求）**：
   - **场景 1：Web 层接收 HTTP 数据 → 自动触发 Schema.Validate**（handler 代码零校验，直接拿到类型安全的 ValueObject）
   - **场景 2：Service 层 Save / Insert / Update 前 → 自动触发 PO.Validate**（Save 方法内置校验钩子，脏数据不落到 DB）
4. **约束可配置但默认值手写过渡 + 下一阶段生成器接入**：DDL 级约束（MaxLength/Nullable/Decimal P,S/Required）本阶段由手写 `MapConstraintProvider` 提供；下一阶段接入 `strsql gen` 自动生成 provider 替换，web/sqlx 代码零变更。
5. **ValueObject JSON Marshal 平铺策略（用户已决策）**：对外 JSON 输出忽略 TableName 前缀，只取 Name → JSONKey snake_case，同名字段冲突由调用方规避。
6. **dsl.Mapping 接口零改造**（不扩 Name/Column/Type 三字段）、`*_sch 结构体的 Attribute 字段零改造`，迁移对现有生成代码透明。
7. **ValueObject 双命名策略（内部 QualifiedName vs 对外 JSONKey snake_case）**，与您确认的方案一致。
8. **SchemaFor[T] 默认 Required=true 但自动根据 DDL Nullable 降级为 Optional**（通过 L1 ConstraintProvider 的 Required 字段生效）。

**非目标（Non-Goals）**：
- ❌ 不迁移 xql 的 SQL Schema 生成（CREATE TABLE + Index）→ 继续由 xql/cmd/gob/xql 负责；
- ❌ 本阶段不实现 gin/echo/fiber 的 framework middleware；提供 framework-agnostic 的 helper，让中间件可以一行调用；
- ❌ 本阶段不强制改造 `internal/generator.go` 自动产约束表（可先手写 MapConstraintProvider 过渡；Task 拆分到 Phase 2）；
- ❌ 不扩 dsl.Mapping 接口（Name/Column/Type 三字段保持不变）。

---

## 2. 干系人与两大验证场景 (Users + Scenarios)

| 角色 | 关注场景 |
|------|----------|
| Web 层开发者（核心） | 场景 1：Handler 里一句话拿到校验后的 VO，拒绝手搓 if-else |
| Service 层开发者（核心） | 场景 2：`Save(ctx, po)` 内置校验，不担心脏数据落库 |
| 生成器维护者 | 下一阶段把 DDL 约束信息自动注入 generator，替换手写 MapConstraintProvider |

### 两大验证场景的精确定义（用户明确 S1 + S2）

| 场景 | 触发时机 | 执行入口（自动发生） | 校验规则来源 |
|------|----------|----------------------|--------------|
| **S1 Web 入参 Schema 校验** | HTTP handler 读取 body+query 之后、调用业务之前 | `web.ValidateRequest[T](jsonBody, urlParams, overrides...) (ValueObject, error)` 或 framework middleware 内部调它 | L1（DDL 约束 Provider）+ L2（SchemaFor 时的 WithValidatorsOf override）+ L3（Optional/Required 覆盖）|
| **S2 Save 前 PO 校验** | 调用 `sqlx.Save(ctx, po)` / Insert / Upsert / UpdateAny 之前，内置钩子 | `sqlx.Save[T](ctx, po)` 方法内部自动调 `po.Validate(attrs...)` | **复用 S1 的同一份 validators**：从 ConstraintProvider 读 DDL 约束，再叠加 Save 特有的 FK/乐观锁等校验 |

---

## 3. 功能需求 (Functional Requirements)

### FR-0：validator 通用模块（等价迁移 xql validator + constraint.go）

goat 内新增独立子包 `validator`：

- FR-0.1：类型约束 `Number` / `FieldType`；核心别名 `Validator[T]` / `ValidateFunc[T]`。
- FR-0.2：字符串验证器 13 个：MinLength / MaxLength / ExactLength / LengthBetween / CharSetOnly / CharSetAny / CharSetAll / CharSetNo / Match / Email / URL。
- FR-0.3：比较验证器：OneOf / Gt / Gte / Lt / Lte / Between（Number | time.Time）+ DecimalString / Decimal[T float32|float64]。
- FR-0.4：布尔验证器 BeTrue / BeFalse；字符集 charSet 枚举 + sentinel errors（含 ErrDecimalPrecision）。
- FR-0.5：解析工具 `ParseStringTo[T](s string) (T, error)`；比较辅助 isGreaterThan/isLessThan；小数辅助 allDigits；OverflowError。
- FR-0.6 **三层验证架构的 L1 DDL 约束 Provider**：
  ```go
  // FieldConstraints: 仅放验证层实际执行所必需的结构型约束（L1 DDL 派生）
  // A 类最小集合确认（最终锁定，不再变更）：Required + MaxLength + Decimal(P,S)
  // 所有数值字段采用 0 表示"无约束"，不需要判空的 *int。
  type FieldConstraints struct {
      Required  bool // 最终验证是否需要该字段（= DDL NOT NULL 且无 DEFAULT；若 AttributeMeta 有 Default，则此值自动为 false）
      MaxLength int  // 0=无约束；>0=string 的 varchar(N) 长度限制
      Precision int  // 0=无约束；>0=decimal P 总位数（结合 Scale）
      Scale     int  // 0=无约束；Precision>0 时才读取，= decimal S 小数位数
  }
  ```
  > 注：剩余 DDL 元数据（PK / Unique / IsJSON / IsBLOB）不在 FieldConstraints 里，见下面 AttributeMeta 结构体（仅元数据，不参与纯 value 校验）。

- FR-0.7 **DDL 列级元数据（AttributeMeta）**：与验证解耦，仅承载 4 项（A 类最终锁定最小集合 — 用户决策：极限压缩）。
  ```go
  package dsl // 或独立包 dslmeta（本阶段放 dsl 即可）
  type AttributeMeta struct {
      IsPrimaryKey bool // 列级 PK，复合 PK 多列皆 true
      IsUnique     bool // 列级 UNIQUE（联合 UNIQUE 不在这里表达）
      IsJSON       bool // DBType 是否 JSON/JSONB（序列化时特殊处理）
      IsBLOB       bool // DBType 是否 BLOB/BYTEA/LONGBLOB（序列化时特殊处理）
  }
  ```
  包级 registry 访问器（strsql gen 下一阶段自动注入；本阶段手写 Set 或默认零值）：
  ```go
  func RegisterAttributeMeta[T entity.Entity](attr Attribute[T], meta AttributeMeta)
  func AttributeMetaOf[T entity.Entity](attr Attribute[T]) (AttributeMeta, bool)
  func PrimaryKeysOf[T entity.Entity]() []Attribute[T] // 复合 PK len>1；单 PK len=1；无 PK len=0 panic
  func UniqueAttrsOf[T entity.Entity]() []Attribute[T]
  ```
  > 说明：Default 值 / 列级 Comment / 完整 DBType 字符串三项不塞进 goat runtime。这些信息仅在生成 DDL/Swagger 文档时使用，继续由 xql 侧的生成器维护，避免 goat 验证层与文档化元数据耦合。

- FR-0.8 **ConstraintProvider 接口（L1 DDL 约束源）**：不变；S1 / S2 校验都从这里取 FieldConstraints：
  ```go
  type ConstraintProvider interface {
      For(entityTypeName string, fieldLogicalName string) (FieldConstraints, bool)
  }
  type NoOpConstraintProvider struct{}                                         // 默认返回 (零值 FieldConstraints, false)
  type MapConstraintProvider map[string]FieldConstraints                        // 手写过渡；复合 key="EntityType|FieldLogicalName"
  func SetGlobalConstraintProvider(p ConstraintProvider)
  func GlobalConstraintsFor(entityTypeName, fieldName string) (FieldConstraints, bool)
  ```
  - **Required 的真值推导（不在 Provider 里强制，在 AttrField 里动态合并）**：
    - L1 起点 = `provider.For(...).Required`
    - 若 `AttributeMetaOf(attr)` 命中 IsPrimaryKey 且是 autoincrement DBType（下一阶段能判断）→ Required 自动为 false（让 DB 自己填）
    - L2 / L3 永远可以覆盖（`.Optional()` / `.Required()`），优先级最高。

  - 设计意图：`MapConstraintProvider` 是 S1/S2 校验规则的**单一事实来源入口**；下一阶段由 strsql gen 自动产出，本阶段手写即可。

### FR-1：web 层 ViewField 体系（替换 xql PersistentField + JSONField）

在 goat `web` 包内新增 sealed interface `ViewField`、泛型实现 `field[T validator.FieldType]`、与核心构造器：

- FR-1.1 **`AttrField[T entity.Entity, V validator.FieldType](attr meta.Field, vfs ...any) *field[V]`**（核心构造器）：
  - 从 `attr` 取 `Name()` / `Type()` 元数据；`Type()` ≠ reflect.TypeOf(*new(V)) → panic fail-fast；
  - **QualifiedName（ValueObject 内部存储键）2 段命名 = `TableName().Name()`，保留 Go 逻辑名大小写**（如 `orders.CustomerId`，非 snake）；
  - **JSONKey（HTTP 入参匹配 + 对外 JSON 序列化键）= snake_case(Name())**，双命名严格解耦；
  - **L1 ConstraintProvider + AttributeMeta 合并（Required 真值推导）**：
    - 起点：`GlobalConstraintsFor(typeName[T], Name()).Required`（Provider 里的 DDL 声明）
    - 再叠加：若下一阶段生成器能判定 `AttributeMetaOf(attr).IsPrimaryKey` 且属于 INTEGER AUTOINCREMENT/BIGSERIAL → **自动 Required=false**（让 DB 自己生成）；本阶段无生成器注入时此分支不触发。
    - Provider 的 `MaxLength>0` → `MaxLength(MaxLength)` validator 注入；
    - Provider 的 `Precision>0` → 按字段 T 类型注入 `Decimal[T](Precision, Scale)` 或 `DecimalString(Precision, Scale)` validator；
    - Provider 注入的 validators 走统一命名去重，name 重复 panic（fail-fast）。
  - **L2 用户显式 validators 合并**（在 L1 之后），validator name 重复（L1↔L2 或 L2↔L2）→ panic。
  - **L3 链式 override 实现**：`.Optional()` / `.Required()` / `.AsArray()` / `.AsObject(nested *Schema)`（L3 优先级永远最高，覆盖 L1 推导的 Required 真假）；
- FR-1.2 `Field[V](name string, vfs ...)` 纯视图字段（scope 空、qualifiedName = name、不经过 Provider、用于 query string 等非持久字段）。
- FR-1.3 复合字段构造器：`ArrayField[V]` / `ObjectField(name, nested)` / `ArrayOfObjectField(name, nested)`。
- FR-1.4 fail-fast 规则：字段名含 `.` 或 `#` → panic；Schema 构造时 Name 或 QualifiedName 重复 → panic；validator name 合并时重复 → panic。
- FR-1.5 私有 helper：`typedJson[T](gjson.Result) mo.Result[T]` / `typedString[T](s string) mo.Result[T]` / `fieldValueType[V]()`；「实体类型名」与「去重 validator name」已下沉到中性包 `meta.TypeName[T]()` 与 `validator.MergeValidators`。

### FR-2：Schema 蓝图 + Validate 管线（S1 Web 自动校验入口）

- FR-2.1 `WithFields(fields ...ViewField) *Schema` 唯一入口，做 Name/QualifiedName 唯一性校验。
- FR-2.2 链式 `.AllowUnknownFields()` / `.Extend(another)`：Extend 合并后重跑唯一性校验。
- FR-2.3 **`Schema.Validate(json string, urlParams ...map[string]string) mo.Result[ValueObject]`（S1 自动校验核心）**：
  1. gjson.Valid 预检查；
  2. JSON 与 url params 键去重 + 未知键拦截；
  3. 对每个 ViewField：
     - JSON 不存在 → 查 URL → 都无且 Required=true → 聚合 ErrRequired
     - 走 AsObject / AsArray+Object / AsArray+Primitive / Primitive 四条分支（含递归 Validate）
  4. 成功 → 按 `QualifiedName`（2 段 Go 逻辑名）作为存储键写入 ValueObject，嵌套 `.` 路径创建内部 Data 子 map，数组下标支持。
- FR-2.4 **`ValidateRequest[T entity.Entity](json string, urlParams map[string]string, overrides ...OverrideFunc) (ValueObject, error)`**（**S1 "自动发生"的入口**）：
  - 内部直接 `SchemaFor[T](overrides...).Validate(...)`，一行代码拿到验证过的 VO；
  - 出错返回的 error 类型统一为 `*ValidationError`，方便框架转 HTTP 400。
- FR-2.5 `type ValidationError struct { Fields map[string]error }`：实现 error，输出按 key 排序的结构化消息。

### FR-3：ValueObject 类型化取值（sealed，防止外部实现）

- FR-3.1 sealed interface `ValueObject`（unexported seal()）。
- FR-3.2 单层/嵌套取值 String / Int / Int64 / Float64 / Bool / Time（每类 Option 形态 + Must 形态），支持 `.` 点路径 + `items.0.id` 下标数组。
- FR-3.3 数组取值 StringArray / IntArray / Int64Array / Float64Array / BoolArray（同样 Option + Must 双形态）。
- FR-3.4 **对外 JSON 序列化解耦（平铺忽略 TableName，只取 Name snake）**：`json.Marshaler` 实现中，对每个 QualifiedName 取最后一段 Name() → 应用 JSONKey snake_case → **直接作为顶层 JSON 键**，不再按 TableName 层嵌套（如 `orders.CustomerId` → `"customer_id"`，平铺输出）；嵌套 Schema（对象/数组）的点路径正常递归展开为嵌套 JSON 对象；同名字段冲突由调用方规避。
- FR-3.5 `fields() []string`（包内）+ `Get(name string) (any, bool)`。

### FR-4：SchemaFor[T] 一键构造（批量派生 + L3 override）

- FR-4.1 `OverrideFunc` 抽象 + typed helpers：
  - `OptionalAttr(attr meta.Field)` / `RequiredAttr(attr meta.Field)` / `WithoutAllValidators(attr meta.Field)`：按 Attribute 元数据（Name/Column/Type）命中后覆盖；
  - `WithValidatorsOf[V validator.FieldType](attr meta.Field, vfs ...validator.Validator[V])`：类型安全追加 validators，重名 panic。
  - 说明：`meta.Field` 为**非泛型**导出接口（`Name/Column/Type`），因为 Go 无法从「具体泛型类型」`dsl.Attribute[T]` 推导「参数化接口」的类型参数；故这些 helper 不再携带 `T` 类型参数（`T` 原本也只由 `attr` 推导，无额外约束力）。
- FR-4.2 **`SchemaFor[T](overrides ...OverrideFunc) *Schema`**：
  - 从 `meta.AttrsOf[T]()` 取全部 Attribute（`dsl.AttrsOf` 为 `meta.AttrsOf` 的转发，注册表同一份），switch reflect.Kind/Type → 逐个调对应 `AttrField[T, concreteType](attr)`；
  - 不支持的 Kind（Ptr 等非 time.Time struct）→ panic 说明字段名 + 建议；
  - 应用 overrides 后 `WithFields(...)` 组装；空 overrides 场景可按 T 做一次生成后 sync.Map 缓存（热路径加速）。
- FR-4.3 SchemaFor 的 Required 行为：默认 true，但 Provider 返回的 Required=false（DDL 里是 nullable/default）时自动为 Optional，正好对应「默认 true + 读取 DDL nullable」策略。

### FR-5：PO 层自动验证 + Save 内置钩子（S2 Service 自动校验核心）⭐ 新增核心

对现有 [sqlx.PO[T]](file:///Users/kcmvp/sandbox/goat/sqlx/po.go#L12) 进行扩展：

- FR-5.1 **为每个 PO 实例携带允许的 validators**：在 `POOf[T](attrs...)` 时，对每个 Attribute：
  1. 从 `validator.GlobalConstraintsFor(typeName[T], Name())` 取 L1 DDL 约束 → 生成对应 validators 缓存到 `po.byColumn[col].validators`；
  2. 不做类型擦除；存储为 `[]validator.ValidateFunc[any]` + 对应 T 信息，实际 `Validate()` 执行时反射断言后调用。
- FR-5.2 **`(po *PO[T]) Validate(attrs ...dsl.Attribute[T]) error`**：对 present=true 的每个字段逐一跑 validators：
  - 若 `val != nil`，调用 validators[i].ConvertFor[T] → 执行；
  - 若任意一个 validator 失败 → 把错误聚合成 `*POValidationError` 返回，字段名为 QualifiedName 的最后一段 Name 或 Column（可配置，默认 Name）。
  - 参数 attrs 若为空 → 默认全部 present 字段都校验；若传部分 attrs → 只校验那部分（Update 局部场景）。
- FR-5.3 **`Save[T](ctx context.Context, db *DB, po *PO[T]) (sql.Result, error)` 内置自动调用 Validate**（关键自动发生机制）：
  - 进入 Save 方法的第一步：`if err := po.Validate(); err != nil { return nil, err }`；
  - 确保**任何一条 SQL INSERT/UPDATE 之前都有一次 DDL 约束 + 业务约束校验**，不需要用户手写；
  - 对 `Insert` / `Upsert` / `Update` / 相关 Save 变体（若有）统一应用此钩子。
- FR-5.4 可选择性关闭校验（测试场景等）：`SaveWithoutValidation[T]` 或 `db.SetValidationEnabled(false)` 全局开关，但默认开启。

### FR-6：web ↔ sqlx 打通（VO → PO 互转 + ValueObject → PO）

> 解耦后：`web` 不再持有任何返回 `*sqlx.PO` 的函数（`web` 严禁依赖 `sqlx`）。以下转换统一由 `internal/bridge` 包（唯一同时依赖 web + sqlx 的胶水层；置于 `internal/` 下，对库使用者完全不可见）提供。

- FR-6.1 迁移并保留 `bridge.ToPO[T](vo VO, ignores ...Attribute)`（原 `web.ToPO`）：
  - 生成的 PO 在落库时会自动走 S2 Validate，所以 ToPO 只负责键匹配，不负责校验；
  - snake_case JSONKey → Attribute Name 匹配；缺失字段保持 present=false，让 DB 默认值接管。
- FR-6.2 新增 `web.VOFromAttrs[T](attrs ...meta.Field) VO`（保留在 `web`；`T` 仅用于无参时回退注册表）。
- FR-6.3 迁移并保留 **`bridge.POFromValueObject[T](vo ValueObject, attrs ...dsl.Attribute[T]) (*sqlx.PO[T], error)`**（原 `web.POFromValueObject`）：
  - 用 QualifiedName `"orders.CustomerId"` 或最后一段 Name 在 VO 内部查找 → 找到后 `po.Set(attr, v)`；
  - 方便 SchemaFor → Validate → PO → Save 一条链无缝调用。

---

## 4. 非功能需求 (Non-Functional Requirements)

### NFR-1 分层依赖方向（严格，不变）

| 包 | 可依赖 | 禁止依赖 |
|----|--------|----------|
| `entity` | stdlib | 全部 |
| `internal/meta`（新增，中立字段元数据包；对库使用者不可见） | entity + stdlib(reflect/sync) | dsl / validator / web / sqlx |
| `validator` | stdlib + samber/lo/mo + tidwall/match（已批准引入） | 绝对禁止 dsl / web / sqlx / cmd |
| `dsl` | stdlib + entity + internal/meta | 禁止 validator / web / sqlx / database/sql |
| `web` | entity + internal/meta + validator + utils + samber + tidwall/gjson | 禁止 dsl / sqlx / cmd / internal/generator |
| `sqlx` | dsl + entity + internal/meta + validator(只用于 PO.Validate，需打破原 NFR 表中"禁止 validator" 的旧规，本 spec 修正) + persistent + database/sql | 禁止 web / cmd / internal/generator |
| `internal/bridge`（新增，唯一同时依赖 web + sqlx 的胶水包；对库使用者不可见） | web + dsl + sqlx + entity + utils | 禁止 cmd / internal/generator |
| `internal/generator` | dsl + entity + 模板 | 禁止 validator / web / sqlx（本阶段不修改生成器，故不会出现依赖） |

> ⚠️ 本 spec 修正：① 为达成「外部层与 SQL 层解耦」，字段元数据（`Mapping` / `Attribute` 原始句柄 / 注册表 / `AttributeMeta`）下沉到中立包 `internal/meta`，`web` 改为**只依赖 `internal/meta`**、**不再依赖 `dsl` / `sqlx`**（原表允许的 `web → dsl/sqlx` 收紧为禁止）；返回 `*sqlx.PO` 的 `POFromValueObject` / `ToPO` 迁移到 `internal/bridge` 包（唯一同时依赖 web + sqlx 的胶水层）。二者均置于 `internal/` 下，属实现细节，对库使用者完全透明（用户仍通过 `dsl` 的别名/转发访问元数据，无需 import `internal/meta` 或 `internal/bridge`）。② sqlx 为了实现 PO.Validate/Save 钩子，**允许引入 `validator` 只读包**，调用 `validator.GlobalConstraintsFor` 和 validators 执行；禁止反向 `validator → sqlx`。

### NFR-2 Fail-Fast 边界

- 构造期 / 配置期错误（字段重名、validator 重名、泛型不匹配、空 alias）→ **panic**；
- 运行时用户输入错误（JSON 类型、长度、范围、必填缺失）→ 返回 `*ValidationError` / `*POValidationError`，**永远不 panic**。

### NFR-3 确定性 / 幂等

- Schema 字段顺序 = 传入顺序；
- 错误输出按 key sort；
- SchemaFor[T] 空 overrides 场景缓存后，多次调用返回的 Schema 对象字段顺序稳定一致。

### NFR-4 性能 SLO（rubric）

- Web Validate：10KB JSON，50 字段以内 ≤ 3ms（Apple M1 单 go 程）；
- PO.Validate + Save 钩子 overhead ≤ 校验器本身执行时间的 10%（不显著拖慢 Save 本身）；
- `GlobalConstraintsFor` 查询用 O(1) map 查找，不反射。

---

## 5. 约束、依赖、假设、待确认项 (Constraints / Dependencies / Assumptions / Open Items)

### 约束 (Constraints)

- **C-1 Mapping 接口零改造 + _sch 结构体零改造**：`dsl.Mapping` 为 `meta.Mapping` 的类型别名，保持 Name/Column/Type/seal 四方法；`dsl.Attribute[T]` 为携带 SQL 方法的具名类型（`type Attribute[T] meta.Attribute[T]`）；Attribute 注册仍走 `dsl.Of`（转发到 `meta.Of`，注册表同一份）。
- **C-2 entity.Entity 契约零改造**：TableName() 是唯一持久化身份派生来源。
- **C-3 QualifiedName 固定 2 段（TableName + Go 逻辑名）**，对外 JSON 用 JSONKey snake_case（您已决策）。
- **C-4 SchemaFor 默认 Required=true，但会被 L1 Provider 返回的 Required=false 自动覆盖**（您已决策）。
- **C-5 A 类结构型约束最小集合锁定（不再反复变更）**：
  - C-5-1 验证层 `validator.FieldConstraints` 只有 4 字段：`Required bool` / `MaxLength int`（0=无约束）/ `Precision int`（0=无约束）/ `Scale int`；全部用 0 值语义，**不用 `*int` 指针**。
  - C-5-2 DDL 列元数据 `dsl.AttributeMeta` **极限压缩到 4 字段**：`IsPrimaryKey bool` / `IsUnique bool` / `IsJSON bool` / `IsBLOB bool`。**Default 值 / 列级 Comment / 完整 DBType 字符串三项不塞进 goat runtime**；这些仅在生成 DDL/Swagger 时使用，继续由 xql 侧生成器维护，避免与验证层耦合。
  - C-5-3 AttributeMeta 的访问器固定：`RegisterAttributeMeta[T]` / `AttributeMetaOf[T]` / `PrimaryKeysOf[T]` / `UniqueAttrsOf[T]`；strsql gen 下一阶段自动注入，本阶段手写或零值默认。
- **C-6 Migration 与社区工具边界固定（不再反复变更）**：
  - C-6-1 Go 源代码永远是**唯一 SSOT 基底**。切换到任何社区迁移工具（golang-migrate / goose / Atlas / Flyway / Liquibase...）**都绝不要求用户手写改动 Go 源代码**（包括 struct tag、_sch 结构体、validator 配置等）；切换成本仅表现为「不同 exporter 的命令行参数不同」，代码 0 改。
  - C-6-2 SSOT 组合 = **双源合并**（新增，用户已决策）：
    - **SSOT 1**：entity struct + goat dsl Attribute 注册表（Go 源代码，strsql gen 生成 + C-5 AttributeMeta 注入），负责「表结构本身」（列、类型、NOT NULL、PK、单列 UNIQUE、VARCHAR(N) 长度、DECIMAL(P,S)）；
    - **SSOT 2**：**一个纯 SQL 文件**（不是 Go 声明文件，不写 extra.go），用户/DBA 手动维护，负责「与业务相关的 DDL」（联合索引、联合 UNIQUE、外键、CHECK、分区、表级 COMMENT、触发器、存储过程引用等）。约定默认路径为 `./migrations/business_extra.sql`，可通过 CLI flag 覆盖。
  - C-6-3 代码 → DDL 导出器只有**一个官方入口**：`cmd/strsql schema dump <pkg> -out <file.sql>` — 产出一份纯 SQL `schema.sql`，作为「当前代码元数据对应的理想 DB schema 快照（仅 SSOT 1 部分）」。格式是 100% 通用 SQL，所有主流迁移工具都可直接消费。
  - C-6-4 **ALTER 自动生成引擎固定为 Atlas Go SDK（Route α，用户已决策）+ 纯内存 diff（最终拍板：不用 SQLite 临时库）**：
    - 直接引入 `ariga.io/atlas` Go 包（不是调用 CLI wrapper），把「SSOT 1 渲染结果 + SSOT 2 业务 SQL 解析结果」合并成 Atlas 内存 schema 对象；
    - **两端（旧态 + 新态）完全走纯内存 Atlas schema 对象，不导入 SQLite、不创建临时 DB、不启动 Docker**（用户最终决策：零临时文件、零 DB 依赖、最轻量方案）；
    - 调用 Atlas `sql/diff.SchemaDiff(oldMem, newMem)` 算出 `[]schema.Change`，再按 `-dialect` 格式化输出 ALTER SQL；
    - 这是**强需求官方路径**，不再作为可选；原来的 Atlas CLI wrapper 降级为「备选替代方案」（见 C-6-8）。
  - C-6-5 ALTER 生成的完整管线（固定 7 步，用户最终拍板：旧态来源 = git tag/commit 自动检出 worktree）：
    1. **Step 1 — 旧态 git 隔离检出**：根据 flag `--from-git <ref>`（支持 tag `v1.2.3`、commit `a1b2c3d`、相对 `HEAD~5`），调用 `git worktree add --detach <tmpdir> <ref>`（自动创建临时目录，不污染用户当前 working tree；diff 完成后自动 `git worktree remove` 清理）；如 flag 传 `--from-version <N>` 则转换为内部 tag 名 `schema/v000013` 或用户约定格式。
    2. **Step 2 — 旧态 SSOT 1 内存渲染**：在临时 worktree 内，用 `golang.org/x/tools/go/packages` 加载旧版本 entity 包 → 调 Task 9 内部 schema dump 渲染逻辑（**内存中直接输出 Atlas schema.Schema 对象，不写任何文件**），得到「旧态 SSOT 1 Atlas schema 对象」。
    3. **Step 3 — 旧态 SSOT 2 业务 SQL 加载**：从临时 worktree 的 `./migrations/business_extra.sql`（或 `--extra-sql` flag 指定路径）读旧版本的业务 SQL → Atlas sqlparser 解析为 Atlas schema 对象；文件不存在则跳过。
    4. **Step 4 — 旧态双源合并**：旧态 SSOT 1 + 旧态 SSOT 2 按表名 union，**旧态 SSOT 2 试图覆盖 SSOT 1 已有列类型时 error 退出**（与新态同策略，防业务 SQL 改列类型绕过 entity），得到「旧态合并后 Atlas schema 对象 oldMem」。
    5. **Step 5 — 新态 SSOT 1 + SSOT 2 内存渲染（完全对称于 Step 2-4）**：在当前 HEAD 工作目录，同样调 Task 9 内存渲染逻辑 + 读当前 business_extra.sql → 合并，得到「新态合并后 Atlas schema 对象 newMem」。
    6. **Step 6 — 方言归一化**（用户决策 Atlas sqlparser 做方言转换）：若 `--dialect != sqlite`，两端都用 Atlas dialect handler 把 MySQL/PG 特有类型归一化为 Atlas 内部通用类型再 diff，避免方言特有语法导致 diff 出无用的 ALTER（如 MySQL 的 TINYINT(1) 与 SQLite 的 INTEGER 的等价性不被误判为差异）。
    7. **Step 7 — 纯内存 diff + 输出版本化文件**：`diff.SchemaDiff(oldMem, newMem) → []schema.Change` → 方言格式化 → 扫描 `./migrations/` 现有最大版本号 N → 写 `NNNNNN_<name>.up.sql`（升序 ALTER）+ `NNNNNN_<name>.down.sql`（反向 `diff.SchemaDiff(newMem, oldMem)` 生成的回滚 SQL），文件头加 `-- strsql migrate diff generated from <from-git-ref> -> HEAD` 来源标记。
  - C-6-6 **其他旧态来源 fallback（git 不可用时兜底）**：保留三选一 flag：① `--dev-url <DSN>`（连已有 dev DB，Atlas driver inspect → 当前态 schema 对象）；② `--from file://old_schema.sql`（用户手动准备的旧版 schema SQL，Atlas sqlparser 解析 → schema 对象）；③ `--prod-url <DSN>`（连线上只读账号，必须传 `--yes-i-know-production` 二次确认才执行）。这三种与 git worktree 互斥，用户只需选一个。
  - C-6-7 我们自己内建一个**极简版本化 migration runner**（不再引入 golang-migrate/goose 作为外部二进制依赖），并入 `cmd/strsql migrate` 子命令：
    - 仅实现 `up` / `down 1` / `force <version>` / `version` 4 个命令；
    - **`up` 成功 apply 完版本 N 后，自动把当前最终 schema dump 一份快照存到 `./migrations/snapshots/schema_snapshot_v0000NNNNNN.sql`**（配合 fallback `--from-version N` 或用户手动 diff 时参考），文件头标记 `-- snapshot for version N, DO NOT EDIT`；
    - 目录格式 / schema_migrations 表结构 / 版本号规则 **与 golang-migrate 100% 兼容**（`000013_xxx.up.sql` / `000013_xxx.down.sql` + `schema_migrations(version BIGINT PK, dirty BOOL)`），未来若您改主意要切到 golang-migrate / goose，**现有 migration 文件 + DB 状态都不用改**，直接切换 CLI 即可（符合 C-6-1 的 0 改 Go 源代码承诺）。
  - C-6-8 备选替代方案（非主路径，可跳过不实现）：`cmd/strsql migrate atlas-diff <name>` 纯 wrapper，内部 `os/exec` 调用用户本机 `atlas` 可执行文件。**此方案优先级低于 C-6-4 的 Atlas Go SDK 主路径**，只有当用户不想引入 Atlas Go SDK 依赖时才启用；没装 atlas 时提示安装。
  - C-6-9 **禁止全量覆盖跑 schema.sql 到生产**：`strsql migrate up` 永远只 apply 版本化增量文件；schema.sql 只作「SSOT 快照 + Atlas diff 输入 + 人眼参考」，在生产环境禁止直接 `source schema.sql` 全量覆盖，此约束写入文档并在 CLI 里做风险提示（dev 环境可用独立 flag 强制全量）。
  - C-6-10 **git worktree 安全约束**：diff 命令只能在 `git status --porcelain` 为空时启动（当前 working tree 干净），若有未提交改动 → error 退出并提示「请先提交或 stash 未提交改动，否则 git worktree add 可能失败；或手动加 `--allow-dirty` flag 强制跳过检查（风险自负）」。
- **C-7 B 类业务语义验证最小集合 + dedup 策略锁定（不再反复变更）**：
  - C-7-1 B 类最小集合**4 项必须全部进 validator 核心包**，其他验证一律走自定义 `ValidateFunc` 闭包扩展：
    1. **字符串格式三件套**：`Email` / `URL` / `UUID`（正则匹配标准格式）；
    2. **OneOf / Enum**：值必须属于某个常量集合（`OneOf("CREATED","PAID")` / `OneOfInt(1,2,3)`）；
    3. **数值比较七件套**：`Gt` / `Gte` / `Lt` / `Lte` / `Between` / `Positive` / `Negative`（支持 int/int64/float64/time.Time）；
    4. **MinLength + MaxLength 成对**：A 类 MaxLength 来自 DDL（结构型），B 类新增 MinLength 纯业务语义（不体现在 DDL，如密码至少 8 位），两者 API 成对提供。
  - C-7-2 同名字段验证器**重复判定 = panic on duplicate name（fail-fast，您已决策）**：
    - 按 `validator.Name`（snake_case 字符串，如 `"max_length"` / `"email"` / `"between"`）**严格判重**；
    - 触发时机：`AttrField` 构造时合并 L1（Provider）→ L2（业务显式链式）→ L3（SchemaFor Override）的 **append 阶段**；
    - 同名**立即 panic**（启动期，不是运行期），error 消息包含：字段名 + duplicate validator name + 建议「请调用 WithoutAllValidators() 全抹除后再重新逐个显式指定你需要的全部验证器」；
    - 无静默覆盖、无自动 merge 交集，强制用户显式决策。
  - C-7-3 字段级验证器**抹除策略 = 全有或全无（不支持部分抹除，您已决策「简单原则」**：
    - **不提供** WithoutValidatorByName(name) 按 name 抹除单个；
    - **不提供** WithoutValidator(predicate) 按条件 filter 抹除部分；
    - **只提供一个** WithoutAllValidators() **字段级全抹除：把该字段当前所有 validator 全部清空，再让用户在 VO 定义/SchemaFor 中**重新显式逐个写全**需要的全部验证器；
    - 配套 API：
      - ViewField 链式：`Field(OrderCustomerId).WithoutAllValidators().Required().Email().MaxLength(100)`（清空 Provider 注入的所有默认验证，重新显式指定三个）；
      - SchemaFor OverrideFunc 里：`WithoutAllValidators(OrderCustomerId)` + WithValidatorsOf(OrderCustomerId, Required(), Email(), MaxLength(100))`。
  - C-7-4 纯函数语义 + Override 匹配方式锁定：
    - **纯函数 immutable**：所有 `WithValidatorsOf` / `WithoutAllValidators` / `Optional` / `Required` 全部返回**全新 ViewField 对象**（内部 clone validators slice，不 mutate 原对象，全局无副作用，共享默认 Schema 实例被多处引用时互不污染）；
    - **SchemaFor OverrideFunc 匹配方式 = Attribute 句柄泛型擦除匹配**：在 `SchemaFor[Order](func(o *OrderSchema, Overrides(
      OptionalAttr(OrderRemark),                          // 把 L1 Required=true 改 Optional（抹除 Required 验证，其余保留
      WithoutAllValidators(OrderCustomerId),             // 全抹 OrderCustomerId 的全部验证
      WithValidatorsOf(OrderCustomerId, Required(), Email(), MaxLength(100)),  // 重新显式全写全需要的
    ))`；内部用 `reflect.TypeOf(attr) == attr().Type()` 匹配 Attribute 句柄匹配（编译期不保证类型安全，但与 dsl 层风格一致）。

### 依赖 (Dependencies)

- D-1：dsl.Of / registerAttribute / AttrsOf 全局注册表；
- D-2：utils.JSONKey snake_case 归一化；
- D-3（您已决策）：允许引入 `tidwall/gjson` + `tidwall/match`（对齐 xql 依赖）。

### 假设 (Assumptions)

- A-1：strsql gen 在业务启动前已跑，`AttrsOf[T]()` 永远非空；
- A-2：time.Time 格式仍为 RFC3339 / RFC3339Nano / 两个短格式；
- A-3：生成器自动产约束表（下一阶段改造 generator.go）**不阻碍本阶段验收**，本阶段只需要 MapConstraintProvider 手写提供。

### 已决策关闭项（之前开放，现在锁死）

- ~~OI-1~~：原猜测 S3 场景不存在（用户确认为口误），本 spec 仅保留 S1+S2 两个场景；
- ~~OI-2~~：生成器改造范围本阶段不纳入必做（用户确认「生成器先跳过，手写 provider」）；已在 Goals-4 + Task P2 作为下一阶段预案保留；
- OI-3（保留）：Save 钩子对 UpdateAny / DeleteBy 等非 PO 路径的校验范围？本 spec 默认只覆盖 `Save[T](ctx, po)` 这类 PO 全量路径，UpdateAny 等 DSL 构造的非 PO 路径不自动校验（超出本 VO 迁移范围）。

---

## 6. 验收标准 (Acceptance Criteria)

### AC-1 validator 模块 + ConstraintProvider 落地 (rule)
证据: `go test ./validator/...` 全过
- **B 类最小集合 4 项核心全验证**：
  1. 字符串格式三件套：Email / URL / UUID 每类至少 1 正 1 反（含边界反例，如缺 @ 的 email、非 http(s) 的 URL）；
  2. OneOf / Enum：`OneOf("CREATED","PAID")` 命中 + 未命中；`OneOfInt(1,2,3)` 同；
  3. 数值比较七件套：Gt / Gte / Lt / Lte / Between / Positive / Negative 对 int / int64 / float64 / time.Time 四种类型全覆盖；
  4. MinLength + MaxLength 成对：A 类 MaxLength（Provider 来源）+ B 类 MinLength（业务显式）各自正反例；
- ParseStringTo 正例 + int8 溢出 + uint 负数 + 非法 bool/time；
- `SetGlobalConstraintProvider(MapConstraintProvider{"X|Y": {Required:true}})` 后，`GlobalConstraintsFor("X","Y")` 返回 Required=true, ok=true；
- 默认 NoOp 返回 ok=false；
- 每类验证器都实现 `Name() string`（snake_case，如 `"email"` / `"between"` / `"positive"`），C-7-2 dedup panic 依赖此字段。

### AC-2 web.AttrField 三层验证注入生效 + 全抹除重写 + immutable (rule)
证据: field_test.go 单测
- QualifiedName 形式为 `orders.CustomerId`（保留 Go 大小写非 snake），JSONKey = `customer_id`；
- Provider 注入 MaxLength(100) 后，AttrField(X) 无 vfs 时 Validate 超长字符报 "length must be at most 100"；
- L1↔L2 同 validator name MaxLength → panic，error 包含 "duplicate validator name max_length" + 建议「请调用 WithoutAllValidators() 全抹除后再重新逐个显式指定全部验证器」；
- `.Optional()` 覆盖 L1.Required：Provider 给 Required=true，链式 Optional 后 Validate 缺失不报 ErrRequired；
- **C-7-3 全抹除重写行为**：Provider 注入 Required+MaxLength(255)+Email 三个验证器 → 调用 `.WithoutAllValidators().Required().MinLength(8).MaxLength(50)` → 最终只剩 3 个验证器（Required + MinLength(8) + MaxLength(50)，旧 Email 和旧 MaxLength(255) 已被抹除完全消失）；
- **C-7-4 immutable 纯函数**：原 AttrField 对象 A 上链式调用 `.WithoutAllValidators()` 得到 B → A 的 validators slice 长度完全不变（未被 mutate），B 是全新独立对象，slice 深拷贝独立。

### AC-3 Schema.Validate 完整管线 + ValidateRequest 自动触发 (rule)
证据: schema_test.go 全覆盖
- 非法 JSON / 必选缺失 / 对象嵌套 / 对象数组 / 原始数组 / JSON+URL 重键 / AllowUnknownFields 真假 全部 1 正 1 反；
- 错误聚合中按 field key 排序；
- `ValidateRequest[Order](body, query)` 一行返回 (ValueObject, nil) 或 `*web.ValidationError`（可被 handler 转 400）。

### AC-4 ValueObject 双命名解耦 + JSON 平铺 + 类型化取值 (rule)
证据: value_object_test.go
- 点路径 "a.b.c" 三层嵌套 + 数组 `items.0.id` 取值正确；
- 类型不匹配 → MustXxx panic / Xxx 返回 None；
- ValueObject 存储键 QualifiedName "orders.CustomerId" 的 MustString 正确；
- **JSON 平铺（关键断言）**：存储键包含 `orders.CustomerId` / `orders.TotalAmount` 的 ValueObject，`json.Marshal(vo)` 输出中：
  - 不得出现包含 `"orders.` 前缀的字符串键（`strings.Contains` 必须为 false）；
  - 必须出现 `"customer_id"` 和 `"total_amount"` 作为顶层键；
  - 不出现 `{"orders":{...}}` 这一层嵌套（平铺，非按表名分组）。

### AC-5 SchemaFor[T] 派生 + Override (rule)
证据: 基于 testdata/models
- 空 overrides 下，SchemaFor[T] 字段数 = AttrsOf[T] 支持类型数量；
- OptionalAttr 覆盖后，DDL Provider Required=true 的字段缺失也不报错；
- RequiredAttr 覆盖 Optional 后，缺失 → ErrRequired；
- WithValidatorsOf(Email, Email()) 输入非 email → 错误含 "not valid email"。

### AC-6 PO.Validate + Save 内置自动钩子 (S2 核心 ⭐) (rule)
证据: po_test.go / sql_test.go + 现有 Save 路径改造
- 未调用 Provider，但字段是 varchar(5)，在手写 MapConstraintProvider 注入 MaxLength(5) → 存入 "longstring" 后 `Save(ctx, po)` 直接返回 error，**无 SQL 发送到 DB**；
- Save 正常场景下，PO.Validate 返回 nil → 最终发送 SQL，影响行数正确；
- 关闭全局校验开关后，相同脏数据 Save 能发送 SQL（由 DB 抛错），说明开关生效；
- PO.Validate 对局部 attrs 传参：只校验那几列，其他 present 字段即使脏也不报错（Update 局部校验用例）。

### AC-7 web ↔ sqlx 打通链路 (rule)
证据: 端到端一条链测试
- `ValidateRequest[Order]()` 成功 → `bridge.POFromValueObject[Order](vo, AttrsOf[Order]()...)` → `Save(ctx, po)` 全流程通过一次（不需要真实 DB，可用 mock，但三个函数必须都被调用且不报错）。

### AC-8 分层依赖不违规 (rubric, 0-2, threshold ≥ 2)
证据: 手工 import 审查 + go list -deps
- Score 2: validator 零业务包；dsl 零 validator/web/sqlx；**web 零 dsl/sqlx（只依赖 meta/validator）**；sqlx 仅依赖 validator 的 accessor，不形成循环依赖。
- Score 1: 存在一处轻微的循环依赖风险但已显式说明规避。
- Score 0: ≥ 2 处违规。

### AC-9 dsl.Mapping 接口 + *_sch 结构体零改造 (rule)
证据: git diff
- `dsl.Mapping` 为 `meta.Mapping` 的类型别名，接口签名 4 方法（Name/Column/Type/seal）不变；接口定义实体从 `dsl/dsl.go` 迁至中立包 `internal/meta/attribute.go`；
- `internal/generator/*.go` + `schema.tmpl` 本阶段不做任何变更（下一阶段自动生成约束表可在后续 spec 中单独安排）。

---

## 7. 术语表（已对齐）

| 术语 | 定义 |
|------|------|
| VO (View Object) | HTTP 边界 map[string]any，键 snake_case JSONKey；goat 已存在 [web.VO](file:///Users/kcmvp/sandbox/goat/web/value_object.go#L417) |
| PO (Persist Object) | 持久化对象，present/null/omit 语义；扩展 FR-5 后新增 validators 缓存 + Validate 方法 |
| Attribute[T] | 字段列句柄。原始句柄 `meta.Attribute[T]`（`func() Mapping[T]`）位于中立包 `internal/meta`；`dsl.Attribute[T]` 是在其上附加 SQL 方法的具名类型 |
| Mapping[T] | 三字段元数据接口 `Name/Column/Type`（+ `seal`）；定义实体在 `internal/meta`（`dsl.Mapping` 为其别名） |
| meta.Field | 中立包 `internal/meta` 的**非泛型**导出接口 `Name()/Column()/Type()`，供 `web` 等外部层读取字段元数据而不依赖 SQL 包 |
| internal/bridge | 唯一同时依赖 `web` + `dsl` + `sqlx` 的胶水包（`POFromValueObject` / `ToPO`），置于 `internal/` 下对库使用者不可见 |
| QualifiedName | ValueObject 内部存储键：TableName + Go 逻辑名（2 段，保留大小写） |
| JSONKey | snake_case(Name())，JSON 输入/输出 统一使用 |
| ConstraintProvider | L1 DDL 约束来源抽象接口，本阶段默认 MapConstraintProvider 手写 |
| OverrideFunc | SchemaFor 的 L3 覆写函数（OptionalAttr / RequiredAttr / WithValidatorsOf）|
| S1 / S2 / S3 | 三大验证场景：Web 入参 / Save 前 / （候选 DB→PO 反向） |
