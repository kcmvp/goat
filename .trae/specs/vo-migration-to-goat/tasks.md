# Tasks: VO / Value Object / Validator 体系迁移到 goat（v3.1，用户决策更新：仅 S1+S2、生成器跳过、JSON 平铺）

> 依赖拓扑（从上到下）：
> Task 1 → Task 2 → Task 3(A) → Task 3(B) → Task 4(A) → (Task 5 + Task 6[A]) 并行 → Task 4(B) → Task 6(B) → Task 6(C) → Task 7(可选) → Task 8(全量回归)
> Task P2: 生成器自动产约束表（已决策本阶段不执行；仅作为下一阶段预案保留）
> S3 场景：用户确认为口误，本 spec 仅保留 S1+S2 两大场景；Task 6(C) 中原本标记 [S3 待确认] 的 POFromRow 反向校验段落已移除。

---

## Task 1：validator 通用模块 + L1 ConstraintProvider 落地（FR-0 全部，FR-5 的依赖）

### 1.1 内容清单
- 新建 `goat/validator/` 顶层包，对应 xql `field.go` + `constraint.go` + `validator/validator.go` 合并功能：
  - types.go：
    - `type Validator[T any] interface { Name() string; Validate(v T) error }`（核心接口，C-7-2 dedup 依赖 `Name()` snake_case 字符串）；
    - `type ValidateFunc[T any] func(v T) error`（闭包自定义扩展，对应 C-7-1 不在最小集合内的验证一律走这个）；
    - Number/FieldType 约束、sentinel errors（ErrRequired / ErrDecimalPrecision / OverflowError）；
  - **string_validators.go（严格对齐 C-7-1 B 类最小集合 4 项的字符串部分，不引入 CharSet 全家桶）**：
    - `MinLength(n int) Validator[string]` / `MaxLength(n int) Validator[string]`（成对，MinLength 是 B 类纯业务语义，MaxLength 同时被 A 类 Provider 注入和 B 类显式使用）；
    - `Email() Validator[string]` / `URL() Validator[string]` / `UUID() Validator[string]`（字符串格式三件套，正则参考社区通用实现）；
    - 其他（ExactLength / LengthBetween / CharSetOnly / Match 等）**不在本 Task 实现**，用户需要一律通过 `ValidateFunc[string](func(v string) error {...})` 闭包自定义扩展；
  - **compare_validators.go（严格对齐 C-7-1 B 类最小集合 4 项的数值部分）**：
    - OneOf / OneOfInt / OneOfTime：`OneOf[T comparable](allowed ...T) Validator[T]`；
    - 数值比较七件套：`Gt / Gte / Lt / Lte / Between / Positive / Negative`（分别支持 int / int64 / float64 / time.Time，用泛型或接口统一调度）；
    - DecimalString + Decimal[T]：配合 FieldConstraints.Precision / Scale（A 类 Provider 来源）；
  - bool_validators.go：BeTrue / BeFalse（最小化保留）；
  - parse.go：ParseStringTo[T] + isGreaterThan / isLessThan / allDigits（与原设计一致）；
  - **constraint_provider.go（核心，S1/S2 共用 — A 类最终锁定版）**：
    - `type FieldConstraints struct { Required bool; MaxLength int; Precision int; Scale int }`：
      - **数值字段统一用 0 表示无约束**（不用 *int，避免判空代码）；
      - Required 真假 = ConstraintProvider 声明的 DDL NOT NULL 无 DEFAULT 结果，AttrField 内部再结合 AttributeMeta(PK autoincrement 等) + Override 最终合并。
    - ConstraintProvider 接口 + NoOpConstraintProvider + MapConstraintProvider（map 复合 key = "EntityType|FieldLogicalName"）
    - 包级全局 `var globalProvider ConstraintProvider = NoOpConstraintProvider{}`
    - `SetGlobalConstraintProvider(p ConstraintProvider)` / `GlobalConstraintsFor(e, f) (FieldConstraints, bool)` 读写封装
  - **attribute_meta.go（可选：可以放在 validator 包或独立 dslmeta 包；Task 内部按实现方便择一）**：
    - `type AttributeMeta struct { IsPrimaryKey bool; IsUnique bool; IsJSON bool; IsBLOB bool }`（A 类最小集合极限压缩到 4 项，Default/Comment/DBType 不塞进 runtime）
    - `RegisterAttributeMeta[T](attr, meta)` / `AttributeMetaOf[T](attr)` / `PrimaryKeysOf[T]()` / `UniqueAttrsOf[T]()` 包级访问
- 新增验证器命名字段 `Name() string`（去重 L1↔L2 的核心字段），每类验证器都返回固定小写 snake name（如 `max_length` / `required` / `email`）。

### 1.1.1 📋 附录：xql → goat validator 代码逻辑复用清单（Implement 阶段复制粘贴参考，优先级高）

> **说明**：以下清单按「xql 源文件绝对路径 + 行号」精确对应，确保 Implement 阶段执行者能直接 Ctrl+点击跳转，不需要重新推导算法。逻辑复用率 ≈ 99% 的部分（仅改包名/import，不用改算法）优先做。

**🔴 第一级：99% 算法级直接复制（仅改 package / import / 包名）**

| xql 源位置 | 内容 | 山羊 goat 落点 |
|---|---|---|
| [validator/validator.go#L21-L28](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L21-L28) | `type Number interface{}` / `type FieldType interface{}`（14 个类型约束完全一致） | validator/types.go 直接复制 |
| [validator/validator.go#L47-L72](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L47-L72) | 全部 16 个 sentinel errors（ErrRequired/ErrLengthMin/ErrLengthMax/...）+ [constraint.go#L64](file:///Users/kcmvp/sandbox/xql/constraint.go#L64) `ErrDecimalPrecision` | validator/types.go errors 块合并复制（总共 17 条错误文本直接抄） |
| [validator/validator.go#L92-L108](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L92-L108) | `MinLength(n int) ValidateFunc[string]` + `MaxLength(n int) ValidateFunc[string]`（字符串长度检查） | validator/string_validators.go：把 `func()(string, Validator)` 工厂模式换成 `struct{ n int }` 实现 `Name() string; Validate(v string) error` 接口，逻辑 100% 不变 |
| [validator/validator.go#L213-L230](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L213-L230) | `Email()` 用 `mail.ParseAddress` / `URL()` 用 `url.Parse` 检查 Scheme+Host 非空 | validator/string_validators.go：同上接口包装，逻辑 100% 不变 |
| [validator/validator.go#L235-L244](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L235-L244) | `OneOf[T FieldType](allowed ...T) ValidateFunc[T]` 用 `lo.Contains` | validator/compare_validators.go：`lo.Contains` 或换成原生 `for range` 都行，逻辑 100% 不变 |
| [validator/validator.go#L246-L288](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L246-L288) | Gt/Gte/Lt/Lte/Between 数值比较五件套（调用 `isGreaterThan`/`isLessThan` helper） | validator/compare_validators.go：同上接口包装，逻辑 100% 不变（Positive/Negative 约 20 行需要新增，= Gt(0) / Lt(0) 的语法糖） |
| [validator/validator.go#L292-L307](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L292-L307) | BeTrue / BeFalse（布尔验证） | validator/bool_validators.go 直接复制 |
| [validator/validator.go#L310-L378](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L310-L378) | `isGreaterThan[T]` + `isLessThan[T]` 两个 helper（覆盖 14 个 Number + time.Time switch 分支，无 default 兜底，精确边界） | validator/helpers.go 直接复制（注意 xql 已有两处完全相同的实现，选 validator/ 下面那份就行） |
| [validator/validator.go#L386-L439](file:///Users/kcmvp/sandbox/xql/validator/validator.go#L386-L439) | `ParseStringTo[T]`（含 OverflowInt / OverflowUint 精确溢出检测，覆盖 string/bool/int×5/uint×5/float×2/time.Time 共 16 种 switch） | validator/parse.go 直接复制（同样 constraint.go#L473-L526 是重复实现，任选一份） |
| [constraint.go#L385-L424](file:///Users/kcmvp/sandbox/xql/constraint.go#L385-L424) | `DecimalString(precision, scale int) ValidateFunc[string]`（±号支持、科学计数法禁用、前导零省略 `.12` 兼容、整数部分位数=precision-scale 判定） | validator/compare_validators.go：接口包装，逻辑 100% 不变 |
| [constraint.go#L430-L456](file:///Users/kcmvp/sandbox/xql/constraint.go#L430-L456) | `Decimal[T float32\|float64](precision, scale int) ValidateFunc[T]`（NaN/Inf 排除、intDigits ≤ precision-scale 用 `math.Pow10` 判定、分数位用 epsilon 1e-9 判定整数） | 同上，直接复制 |
| [constraint.go#L459-L469](file:///Users/kcmvp/sandbox/xql/constraint.go#L459-L469) | `allDigits(s string) bool` helper | validator/helpers.go 直接复制 |

**🟡 第二级：结构 95% 同构（只需把数据源从 xql.PersistentField[T] 换成 dsl.Attribute[T]，循环 switch case 完全一样）**

| xql 源位置 | 内容 | goat 落点 + 改造点 |
|---|---|---|
| [view/vo.go#L293-L389](file:///Users/kcmvp/sandbox/xql/view/vo.go#L293-L389) | `typedJson[T]` 反射 switch（gjson.Result → T 的 14 种类型转换，int×5/uint×5 溢出用 strconv 精确还原比较，不依赖 gjson 静默 Number 截断） | goat web/schema.go typedJson[T]：switch 14 个类型 case 完全同构，只是接收方从 JSONField[T] → field[T] 或 AttrField 的类型参数，溢出检测算法原封不动 |
| [view/vo.go#L175-L195](file:///Users/kcmvp/sandbox/xql/view/vo.go#L175-L195) | `validateRaw` + `typedString[T]` 代理 ParseStringTo（URL 参数转 T） | 同上 web/schema.go，直接套 |
| [view/vo.go#L715-L811](file:///Users/kcmvp/sandbox/xql/view/vo.go#L715-L811) | Schema.Validate 完整七步管线（gjson.Valid 预检查 → URL 参数与 JSON 重键合并 → unknown 字段拦截 → 对象嵌套递归 → 对象数组递归 → 原始数组递归 → 错误聚合 errors.As 嵌套合并 + sort keys） | goat web/schema.go Validate 方法：7 步流程 100% 同构，只是字段遍历来源从 `f.Constraints()` / `f.Validators()` → `AttrField.validators` 切片，错误存 Data 的键从 3 段 QualifiedName → 2 段（TableName + Go 逻辑名） |
| [view/vo.go#L466-L516](file:///Users/kcmvp/sandbox/xql/view/vo.go#L466-L516) | PersistentField[T] + view 层 validator 合并去重 dedup（name 冲突 panic 提示文案），C-7-2 完全一致的思路 | goat validator `MergeValidators(field string, groups ...[]Erased) []Erased`（web/schema.go 调用）：for 循环 + map[name]struct{} 去重，panic 错误文案直接改包名前缀即可 |
| [view/vo.go#L842-L876](file:///Users/kcmvp/sandbox/xql/view/vo.go#L842-L876) | WithXQLFields 14 个类型断言（int8/int16/int32/int64/int/uint8/.../float32/float64/string/bool/time.Time 共 14 个分支） | goat SchemaFor[T] 内部 14 种类型 switch：case 列表顺序和数量完全同构，只是分支体从 `PersistentField → JSONField` 改成 `dsl.Attribute[T] → AttrField` 构造 |

**❌ 第三级：完全不能复用（必须重写，因为架构绑定 xql 生成器字段体系）**

| xql 源位置 | 内容 | goat 替代方案 |
|---|---|---|
| [field.go#L45-L203](file:///Users/kcmvp/sandbox/xql/field.go#L45-L203) 全部 | Field sealed 接口（Scope()/QualifiedName 3 段/View()/Alias()）+ PersistentField[T] struct（table/column/view 三段元数据）+ NewField 工厂 | 完全废弃；goat 字段元数据来源是 `dsl.Attribute[T]() → Mapping[T]{Name, Column, Type}` + `TableName()` 拼出 2 段 QualifiedName，见 Task 3A |
| [view/vo.go#L156-L173](file:///Users/kcmvp/sandbox/xql/view/vo.go#L156-L173) JSONField.Optional() / Required() | 是 mutable 写法（原地改 `f.required=true/false` 再 return f，有副作用） | goat 改成 C-7-4 immutable：内部 `clone f`、操作 clone、return clone，原对象 slice 长度不变 |
| [view/vo.go#L647-L649](file:///Users/kcmvp/sandbox/xql/view/vo.go#L647-L649) JSON 反序列化展开 QualifiedName 3 段键（table.column.view） | 改成 goat 2 段键：`TableName().GoLogicalName`，JSONKey snake_case 保持不变，Data 容器内部点路径分隔符一致 |

**🧩 第三方包取舍决策（本 Task 1.1 内决定）**：
- `samber/lo`（xql validator 大量用 lo.Ternary/lo.Contains/lo.Assertf）：goat 目前无此依赖 → **建议不引入**，lo.Ternary → 原生 `if cond { a } else { b }`，lo.Contains → 原生 `for range` 判等，减少 go.sum 体积。
- `samber/mo`（xql Email/URL 验证器内部用 `mo.TupleToResult` 包装 net/mail 错误）：**建议不引入**，直接 `if err != nil { return ... }` 原生写法。
- `tidwall/gjson` + `tidwall/match`：D-3 用户明确已允许，Task 2 单独 go get。

### 1.2 测试要求 (TR / rubric)
- **rule**：`go test ./validator/... -race` 全绿；
- **rule**：每个字符串/比较/布尔验证器至少 1 正例 + 1 反例；OneOf 覆盖 int/string/time；Decimal 至少包含 precision/scale 边界反例；
- **rule**：ParseStringTo 覆盖 int8 溢出/uint 负数/非法 bool / 非法 time / 正常 int/float/bool/time；
- **rule**：MapConstraintProvider 命中 + NoOp 默认 miss；SetGlobalProvider 后 GlobalConstraintsFor 全局生效；
- **rubric threshold ≥ 2**：Test coverage ≥ 80%（2 分）、60-79（1 分）、<60（0 分）。

### 1.3 依赖：无（本 spec 基础包）
### 1.4 对应 AC：AC-1

---

## Task 2：依赖注入 + 工具链确认（D-2 / D-3）

### 2.1 内容清单
- `cd goat && go get tidwall/gjson && go get tidwall/match` 并 `go mod tidy`；
- 检查 `goat/utils/jsonkey.go` 是否对 Unicode / 大写连续字母 / ID 缩写（如 userID → user_id）行为符合预期，必要时补充 UT（不修改源码，只加单测锁死行为）。

### 2.2 TR
- **rule**：`go build ./...` 通过；tidwall 两个包在 go.sum 中；
- **rule**：jsonkey 覆盖 `CustomerId → customer_id` / `OrderID → order_id` / `HTTPSPort → https_port` 等 3 个边界 UT。

### 2.3 依赖：Task 1（可与 Task 1 并行执行）
### 2.4 对应 AC：AC-8（分层依赖的一部分）、NFR-3（确定性）

---

## Task 3(A)：web.ViewField sealed 体系 + AttrField 三层注入（FR-1 全部）

### 3A.1 内容清单
- 在 `goat/web/schema.go` 中落地字段层（原计划的 view_field.go / constructors.go / helpers.go 先合并为 `field.go`，后又整体并入 `schema.go`，不再单独存在 `field.go`）：
  - ViewField sealed 体系 + 私有 `field[T]`：
    - sealed interface `ViewField`（含 seal 方法 + Name/QualifiedName/JSONKey/Required/Validators 等只读方法）
    - 私有泛型 `field[T validator.FieldType]` 实现（含 scope/attr mapping/vfs 合并/typedJson/typedString 等方法）
    - **构造器 `AttrField[T entity.Entity, V validator.FieldType](attr meta.Field, vfs ...any) *field[V]`（核心；`meta.Field` 为非泛型元数据接口）**：
      - QualifiedName = `new(T).TableName() + "." + Name()`（保留 Go 逻辑名大小写 2 段）
      - JSONKey = `utils.JSONKey(Name())`
      - **L1 自动注入**：`GlobalConstraintsFor(typeName[T], Name())` → Required 覆盖默认 true；MaxLength → MaxLength validator；Precision+Scale → Decimal/DecimalString validator；Extra 追加（签名不匹配 panic）
      - **L2 合并 + 去重 panic（C-7-2）**：合并 Provider 注入的 validators 和用户 vfs，validator.Name() 重复 → panic（含 field name + duplicate validator name + 建议「请调用 WithoutAllValidators() 全抹除后重新逐个显式指定全部验证器」）
      - **L3 链式 override 实现**：
        - `.Optional()` / `.Required()`：修改 Required 标记（Optional 同时清除 internal required validator，Required 若 Provider 原来为 false 则追加 required 验证器；若已经为 true 则不变）；
        - `.WithoutAllValidators() *field[T]`（C-7-3 全有或全无，核心）：**全新对象返回，不 mutate 原对象** — clone 当前 field 的全部基础属性，validators slice 置空（完全清空 Provider+L2 注入的所有验证器），返回新独立对象；
        - `.WithValidatorsOf(vfs ...Validator[T]) *field[T]`：**全新对象返回，不 mutate 原对象** — clone validators slice 后 append 传入的验证器，append 阶段仍做 dedup panic（与 L2 同策略）；
        - `.AsArray()` / `.AsObject(nested *Schema)`（后两个本 Task 先 stub，具体分支逻辑在 Task 4 补）；
      - **immutable 纯函数统一约束（C-7-4）**：**所有上面链式方法都必须返回全新 field 对象，内部 validators slice 每次都先做 clone 深拷贝再改，绝对不 mutate 原 slice**，保证 A 链式调用产生 B 后，A 的 validators 数量、顺序、内容完全不变。
  - 构造器：
    - `Field[V validator.FieldType](name string, vfs ...validator.ValidateFunc[V]) *field[V]`（纯视图，无 scope，不经过 ConstraintProvider）
    - 复合字段构造器：`ArrayField[V]` / `ObjectField` / `ArrayOfObjectField`（stub，实现在 Task 4）
  - 辅助：typedJson / typedString / validator 去重辅助 / `typeName[T]() string`
- Fail-fast：字段名含 `.` 或 `#` → panic；AttrField 中 Type() ≠ reflect.TypeOf(*new(V)) → panic。

### 3A.2 TR
- **rule**：AttrField 的 QualifiedName 2 段策略 + JSONKey snake 策略 单测各 1；
- **rule**：Provider 注入 MaxLength(5) + 用户手动再加 MaxLength(10) → panic，消息包含 "duplicate validator name max_length on field X"；
- **rule**：Provider 注入 Required=true 后，链式 .Optional() 最终 Required=false；
- **rule**：fail-fast 全部 panic 点至少 1 条用例（非法字符、类型 mismatch、重名 validator）。

### 3A.3 依赖：Task 1（validator + Provider）、Task 2（gjson + jsonkey 验证）
### 3A.4 对应 AC：AC-2

---

## Task 3(B)：validation error 聚合 + internal.Data 点路径数据容器（FR-2.5 + FR-3 内部数据结构）

### 3B.1 内容清单
- `ValidationError` 并入 `goat/web/schema.go`（原计划 `validation_error.go`）：`type ValidationError struct { Fields map[string]error }`；实现 error，`Error()` 输出按 key sort；提供 `add(field, err)` 方法；
- 新建 `goat/web/internal/data.go`：Data 结构支持：
  - `Put(path string, value any)`（path 带 `.` 时自动创建嵌套 map；数组下标 `items.0.id` 自动创建 `[]any`）
  - `Get(path string) (any, bool)`（点路径 + 数组下标查找）
  - `Fields() []string`（返回所有叶子节点的完整 QualifiedName 路径，排序后输出）

### 3B.2 TR
- **rule**：ValidationError Fields 按 key sort（keys 字母序）；add 同一字段多次会合并（后写覆盖前写，或保留首错，在实现里明确定一个策略后锁死 UT）；
- **rule**：Data.Put("a.b.c", v) / Get("a.b.c") 往返；Data.Put("items.0.id", 1) / Put("items.1.id", 2) → Get("items") 得到长度为 2 的数组；Fields 返回的路径包含 `a.b.c` / `items.0.id` / `items.1.id` 三条且排序。

### 3B.3 依赖：Task 1（错误类型引用）
### 3B.4 对应 AC：AC-3（错误聚合的子部分）、AC-4（点路径取值基础）

---

## Task 4(A)：web.Schema + Validate 管线（FR-2 除 ValidateRequest 外）

### 4A.1 内容清单
- 新建 `goat/web/schema.go`：
  - `WithFields(fields ...ViewField) *Schema`：Name/QualifiedName 唯一性校验；
  - 链式 `.AllowUnknownFields()` / `.Extend(other *Schema)`；Extend 合并后重跑唯一性校验；
  - **`(s *Schema) Validate(json string, urlParams ...map[string]string) mo.Result[ValueObject]`（S1 核心校验）**：
    1. gjson.Valid 预检查；
    2. JSON 键 vs urlParams 键 vs Schema.JSONKey 集合做去重 & 未知键拦截（AllowUnknownFields=false 时）；
    3. 每个 ViewField 分支：
       - JSON 不存在 → 查 URL params；都不存在且 Required → add ErrRequired
       - **Primitive 分支**：用 typedJson[T] / typedString[T] 跑 validators（失败 add 对应错误）
       - **AsObject(nested) 分支**：递归 s.nested.Validate(object json)，ValueObject 嵌套写入父 Data；
       - **AsArray + primitive 分支**：每个元素跑 typedJson[T] + validators；
       - **AsArray + AsObject 分支**：递归 nested.Validate 每个元素。
    4. 聚合 0 错 → `Ok(valueObject)`；否则 `Err(*ValidationError)`。
- 注：ValueObject 类型在 Task 5 才实现，本 Task 先在 Validate 尾部用临时 struct stub 返回，等 Task 5 再连起来（保持两个 Task 并行可解耦）。

### 4A.2 TR
- **rule**：全部 7 大分支（非法 JSON / 必选缺失 / 对象嵌套 / 对象数组 / 原始数组 / JSON+URL 重键 / AllowUnknownFields 真假）每类至少 1 正 1 反；
- **rule**：Validator 错误内容包含 validator.Name() 的字段标识（如 `length must be at most 100 (validator=max_length)` 或等价，保证错误可追溯）；
- **rubric threshold ≥ 2**：Schema.Validate 覆盖率 ≥ 85%（2 分）。

### 4A.3 依赖：Task 3(A)（ViewField 构造 + L1 注入）、Task 3(B)（Data 容器 + ValidationError）
### 4A.4 对应 AC：AC-3

---

## Task 4(B)：ValidateRequest[T] 一行入口（FR-2.4，S1 "自动发生"的核心）

### 4B.1 内容清单
- `ValidateRequest[T entity.Entity](json string, urlParams map[string]string, overrides ...OverrideFunc) (ValueObject, error)`：
  - 内部 = `SchemaFor[T](overrides...).Validate(json, urlParams)`（SchemaFor 在 Task 6 再落地，本 Task 先写接口框架 + 用 WithFields 手写 Schema 跑通 UT）
  - 返回值：mo.Result → 拆成 (ValueObject, error)，error 类型统一为 `*ValidationError`
- 不依赖任何 HTTP 框架（framework-agnostic）。

### 4B.2 TR
- **rule**：正例：ValidateRequest 返回值 (非 nil VO, nil error)；反例：body 缺必填 → error 是 `*ValidationError` 且 Fields 包含对应字段；
- **rule**：`import "net/http"` / `import "github.com/gin-gonic/gin"` 等字符串在 web 包源码中 **绝对不存在**（framework-agnostic 验证，可用 grep 锁死）。

### 4B.3 依赖：Task 4(A)（Schema.Validate）+ Task 6 部分（SchemaFor）
### 4B.4 对应 AC：AC-3

---

## Task 5：sealed ValueObject 类型化取值（FR-3 全部）+ 与 Task 4(A) 对接

### 5.1 内容清单
- 新建 `goat/web/value_object.go`：
  - sealed interface `ValueObject`（unexported seal）；
  - 私有实现 `valueObject struct { data *internal.Data }`（直接使用 Task 3B 的 Data 容器）；
  - 单层 + 点路径 + 数组下标的取值方法（每类都 Option 形态 + Must 形态）：
    - String / Int / Int64 / Float64 / Bool / Time
    - StringArray / IntArray / Int64Array / Float64Array / BoolArray
  - `fields() []string`（包内）+ `Get(name string) (any, bool)` 直接代理给 Data；
  - **json.Marshaler 关键解耦（FR-3.4）**：
    - 输入：Data 的 QualifiedName 键集合（如 orders.CustomerId / orders.TotalAmount / user.name.first）
    - 输出：严格按 JSONKey snake_case + 嵌套对象展开
    - 算法：把所有存储键按 `.` 分割成段；每段用 QualifiedName 中对应 Attribute 的 Name 去 utils.JSONKey 转换为 snake；最后用 nested map 组装出正确的 JSON 结构（**不出现任何 `"orders.CustomerId"` 这种含点的字符串 key**）；
- 把 Task 4(A) Schema.Validate 的尾部返回从 stub 改为真实 `valueObject{data}`。

### 5.2 TR
- **rule**：点路径 3 层嵌套 + 数组 items.0.id 取值正确；
- **rule**：类型 mismatch → MustXxx panic / Xxx Option 返回 None；
- **rule**：存储键为 `orders.CustomerId` → `json.Marshal(vo)` 输出中 **不出现** orders.CustomerId 字符串，出现 `customer_id` 或其所在嵌套对象；用 `strings.Contains(marshaledBytes, "orders.")` 检查必须为 false；
- **rule**：`fields()` 返回 QualifiedName 列表（内部存储态），排序正确。

### 5.3 依赖：Task 3(B)（Data 容器）、Task 4(A)（Validate 输出对接）
### 5.4 可并行：与 Task 6(A)（SchemaFor）同时开工
### 5.5 对应 AC：AC-4

---

## Task 6(A)：OverrideFunc 抽象 + SchemaFor[T] 一键派生（FR-4 全部）

### 6A.1 内容清单
- 在 `goat/web/schema.go` 追加（原计划 `schema_for.go`）：
  - `type OverrideFunc func(attr any, f ViewField) (applied bool)`（**泛型擦除形态 = C-7-4 决策方式**：第一个参数 `attr any` 接收用户传的 `dsl.Attribute[T]` 句柄，内部断言为 `meta.Field` 并按 `Name()+Column()+Type()` 精确匹配（等价于原 `reflect.DeepEqual(attr())` 但无需具体类型参数 `T`），不用字符串 QualifiedName 匹配；避免用户拼错字符串导致静默不生效）
  - **typed helpers（显式写全 C-7-3/C-7-4 要求的全部 4 个，不引入 WithoutValidatorByName / predicate 版本）**：
    - `OptionalAttr(attr meta.Field) OverrideFunc`：命中 → 调用 ViewField 的 `.Optional()` 返回新对象（immutable）
    - `RequiredAttr(attr meta.Field) OverrideFunc`：命中 → 调用 `.Required()` 返回新对象
    - **`WithoutAllValidators(attr meta.Field) OverrideFunc`（C-7-3 核心全有或全无 API）**：命中 → 调用 `.WithoutAllValidators()` 清空该字段全部验证器，返回全新对象（immutable，原对象不变）
    - **`WithValidatorsOf[V validator.FieldType](attr meta.Field, vfs ...validator.Validator[V]) OverrideFunc`（对应 3.2 新增场景）**：命中 → 调用 `.WithValidatorsOf(vfs...)`，追加阶段若出现 validator.Name 同名 → 仍走 C-7-2 dedup panic 策略，强制用户先加 `WithoutAllValidators` 再显式重写全部
  - **`SchemaFor[T entity.Entity](overrides ...OverrideFunc) *Schema`**：
    - `meta.AttrsOf[T]()` 取全部 Attribute（`dsl.AttrsOf` 为转发），对每个：
      - switch reflect.Kind/reflect.Type → 选择 string / *string / int / int8/16/32/64 / uint* / float32/64 / bool / time.Time / *time.Time / DecimalString 等 14+ 种具体类型
      - 不支持的 Kind（例如 interface / chan / func / ptr 非上述 time/string 情况）→ panic，消息包含字段名 + reflect.Type 字符串 + 建议；
      - 每种类型对应调 `AttrField[T, concreteType](attr)`；
    - 遍历所有 Attribute 产出 ViewField 数组后，**对每个 ViewField 依次跑 ALL overrides（不是 applied=true 就停，多个 overrides 可以叠加在同一字段上：比如 WithoutAllValidators(attrX) + WithValidatorsOf(attrX, ...) 两个 override 连续命中同一个字段，链式叠加生效）**；每个 override 若命中，用其返回的全新 ViewField 替换数组中的旧引用（因为 immutable，每次都产生新对象）；
    - `WithFields(...)` 组装最终 Schema；
    - 空 overrides 场景 + 无其他 L1 命中情况下，可加一个 `sync.Map[reflect.Type, *Schema]` 做缓存（热路径加速，非必须，有则 UT 覆盖两次调用得到同一 Schema 指针或相等结构）。

### 6A.2 TR
- **rule**：基于 testdata/models（例：models.Order + models.Customer），SchemaFor[T] 字段数 = AttrsOf[T] 支持类型数（排除不支持的 ptr 等）；
- **rule**：OptionalAttr 命中后 Schema 对应字段 Required=false（Validate 缺失不报错）；RequiredAttr 命中则 Required=true；
- **rule**：WithValidatorsOf 命中后 validators 追加（失败 UT：输入非法 Email 错误包含 email name）；
- **rule**：不支持类型 → panic，panic 消息包含字段名（可 grep 字段名是否出现）。

### 6A.3 依赖：Task 3(A)（AttrField）
### 6A.4 可并行：与 Task 5（ValueObject）同时开工
### 6A.5 对应 AC：AC-5

---

## Task 6(B)：PO.Validate + Save 内置校验钩子（FR-5，S2 "自动发生"核心 ⭐）

### 6B.1 内容清单（这是 v3 相对 v2 新增的重点）
- 修改 `goat/sqlx/po.go`：
  - 扩展 `poField` 结构体，新增 `validators []validator.ValidateFunc[any]` + `fieldType reflect.Type` 两个字段；
  - `POOf[T](attrs ...dsl.Attribute[T])` 构造时，对每个 Attribute[i]：
    1. 从 `validator.GlobalConstraintsFor(typeName[T], attr.Name())` 取 FieldConstraints；
    2. 按 Attribute.Type()（string / float64 / DecimalString 等）把 MaxLength / Precision / Scale 转成对应泛型 validator 实例 → 类型擦除成 `ValidateFunc[any]` 存进 `validators`；
  - **新增 `(po *PO[T]) Validate(attrs ...dsl.Attribute[T]) error`**：
    - 无参 attrs = 遍历所有 present=true 字段；有参 attrs = 仅遍历对应列；
    - 对每个 present=true 且 val != nil 的字段：
      - 断言 val 的类型与 fieldType 匹配 → 转成 T → 调用 validators[i]；
      - 错误聚合为 `*POValidationError`（web 包已有或 sqlx 内自定义一份等价的 POValidationError，注意避免 sqlx→web 循环依赖，优先在 validator 包加一个公共的 AggregateError，web 和 sqlx 都用）；
  - **在 `Save[T](ctx, db, po)` 入口首行加自动校验**：
    ```go
    if db.validationEnabled { // 默认 true
        if err := po.Validate(); err != nil { return nil, err }
    }
    ```
  - 新增 `type DBConfig` / `(db *DB) SetValidationEnabled(bool)` + 全局开关；或提供 `SaveWithoutValidation[T]` 免校验版本（两者都实现更灵活）。
- 若 Insert / Upsert / Update 等 Save 变体存在 → 同样应用钩子。

### 6B.2 TR
- **rule**：PO.Validate 单测：Provider 注入 varchar(5) MaxLength(5) → po.Set(attr, "abcdef") → Validate 返回 error，且 error 包含字段名 + max_length 标识；
- **rule**：Save 自动钩子：mock db 记录 SQL 发送次数；脏数据 Save → error 非空，且 mock db 的 execCalledCount = 0（无 SQL 发送）；
- **rule**：SetValidationEnabled(false) 后 → 相同脏数据 Save 能走到 mock db（execCalledCount = 1，模拟 DB 抛错或成功，不做 DB 真实断言）；
- **rule**：局部 attrs 参数：PO 两个字段都脏，Validate 仅传 attrs = [field1] → error 仅包含 field1 的错，field2 不在 error.Fields 里。

### 6B.3 依赖：Task 1（validator + ConstraintProvider）、Task 6(A)（可略过，直接基于现有 PO 代码改）
### 6B.4 对应 AC：AC-6

---

## Task 6(C)：web ↔ sqlx 打通（FR-6）

### 6C.1 内容清单
- 迁移并保留 `internal/bridge.ToPO[T]`（原 `web.ToPO`）现有签名：snake_case JSONKey → Attribute Name 匹配；缺失字段保持 present=false；不做任何验证（Save 钩子会自动校验）；
- 新增 `web.VOFromAttrs[T](attrs ...meta.Field) VO`（保留在 `web`，`T` 仅用于无参回退注册表）；
- 迁移并保留 **`internal/bridge.POFromValueObject[T](vo ValueObject, attrs ...dsl.Attribute[T]) (*sqlx.PO[T], error)`**（原 `web.POFromValueObject`；`web` 不再依赖 `sqlx`）：
  - 对每个 attr[i]：取 QualifiedName = `TableName.Name` 在 vo.Get(qualifiedName) 中查找 → 找不到尝试仅 Name；找到则 `po.Set(attr, v)`；
  - 类型不匹配返回 error。

### 6C.2 TR
- **rule**：`bridge.POFromValueObject` 端到端：构造 ValueObject（含 orders.CustomerId 键）→ 成功生成 PO；po.Get(attr) == 期望值；
- **rule**：类型不匹配（VO 里是 string，attr.Type 是 int）→ 返回 error，不 panic。

### 6C.3 依赖：Task 5（ValueObject）、Task 6(B)（Save 钩子）
### 6C.4 对应 AC：AC-7（链路打通）

---

## Task 7（可选 / 推荐做一个最小样本）：端到端示例打通

### 7.1 内容清单（不强制必须，推荐做至少一个 handler + service 伪代码示例，方便使用方快速上手）
- 在 testdata 下新增 `e2e_usage_test.go`（纯 Go 单测，不依赖真实 DB/HTTP）：
  1. 手写 MapConstraintProvider（模拟生成器产出的约束表）+ SetGlobalConstraintProvider；
  2. `ValidateRequest[models.Order](jsonBody, urlQueryParams)` → 拿到 ValueObject；
  3. `bridge.POFromValueObject[models.Order](vo, dsl.AttrsOf[models.Order]()...)` → 拿到 PO；
  4. `Save(mockDB, po)` 自动触发 Validate → mock DB 收到 SQL，断言调用链一次完整通过。
- 错误路径：jsonBody 中 email 非法 → ValidateRequest 返回 ValidationError。

### 7.2 TR
- **rule**：成功路径 + 失败路径各 1 条 UT；ValidateRequest / POFromValueObject / Save 三个函数都被调用（可通过 mock count 断言）。

### 7.3 依赖：Task 4B + Task 5 + Task 6B + Task 6C
### 7.4 对应 AC：AC-7（加强）

---

## Task 8：全量回归 + 分层依赖审查 + 生成器零改造确认（必做，最后一关）

### 8.1 内容清单
- `cd goat && go test ./... -race -cover` 全量跑通；
- 分层依赖审查（对应 AC-8 rubric）：
  - `go list -deps ./validator` 输出不应包含 dsl / meta / web / sqlx / cmd / internal/generator 包路径；
  - `go list -deps ./internal/meta` 输出不应包含 dsl / validator / web / sqlx；
  - `go list -deps ./dsl` 输出不应包含 validator / web / sqlx（允许 internal/meta）；
  - `go list -deps ./web` 输出不应包含 dsl / sqlx / cmd / internal/generator（允许 internal/meta / validator）；
  - `go list -deps ./sqlx` 输出不应包含 web / cmd / internal/generator（允许 dsl / internal/meta / validator 单向引用）；
  - `go list -deps ./internal/bridge` 允许同时包含 web + dsl + sqlx（唯一胶水层）；
- git diff 对比 Mapping 接口 + 生成器：
  - `dsl.Mapping` 为 `meta.Mapping` 别名，接口签名（4 方法）diff = 0；
  - `internal/generator/**` + `cmd/strsql/**` diff = 0（本阶段零修改）。

### 8.2 TR
- **rule**：`go test ./... -race` 0 FAIL；
- **rule**：以上 5 条分层依赖全部 pass（用 grep / go list 断言，脚本化输出）；
- **rule**：Mapping 接口 + 生成器代码 diff = 0（用 `git diff --stat` 人工断言）。

### 8.3 依赖：Task 1 → Task 7 全部
### 8.4 对应 AC：AC-1~9 全覆盖

---

## Task P2（下一阶段预案，用户已确认本阶段不执行）：strsql gen 自动产出 *_constraints_gen.go

> 用户已决策：本阶段手写 `MapConstraintProvider` 过渡，Task P2 仅作为下一阶段预案保留，不纳入本次实施周期。

### P2.1 内容清单（下一阶段执行时参考）
- 修改 `internal/generator/generator.go`：在分析 Entity struct tag 时，额外收集 `len`、`precision`、`scale`、`nullable`、`default` 等 DDL 约束信息（或从 xql 项目的字段 adapter 数据对齐，取决于最终信息来源）；
- 新增 `constraints.tmpl`：输出 `*_constraints_gen.go` 文件，包含 `var ConstraintsFor[T] validator.MapConstraintProvider = validator.MapConstraintProvider{"Entity|Field": {Required: true, MaxLength: &5}}` 字面量；
- 应用启动时 `validator.SetGlobalConstraintProvider(yourpkg.ConstraintsForAllEntities)`。

### P2.2 TR（下一阶段执行时参考）
- **rule**：`cd goat && go run ./cmd/strsql ./testdata/models -out ./testdata/models/strsql_gen.go` 后，新生成的 *_constraints_gen.go 内容长度 > 0，包含 Required/MaxLength 字段；
- **rule**：手动验证 1 个 varchar(32) 字段 → 生成文件中对应字段 MaxLength = &32。

### P2.3 对应 AC：OI-2 后续单独纳入 spec 后再新增 AC（当前未纳入本 spec AC 列表）。

---

## Phase 2 预案（不纳入本次实施周期，spec 已锁定边界 C-6）

> 与 spec C-6 约束一一对应：C-6-2 / C-6-3 / C-6-4 三条命令的落地。
> 只有当本 spec Phase 1（Task 1-8 完成 + AC-1~9 通过）+ 用户明确触发 Phase 2 启动时才执行。当前不纳入 AC、不承诺时间线。

---

## Task 0（Phase 0 前置，已完成）：DDL 三 tag SSOT 管线 + AttributeMeta/FieldConstraints 自动注册

> **实际执行时间：2026-09-16（用户显式把 DDL 基础工具链优先级调到 VO 主线之前完成）**
> 原本 Task P2 标记为「下阶段预案」+ Task 9 标 Phase 2，用户在 9/16 拍板把 DDL 生成基础版提前到 Phase 0 先落地，生成器层面已经把 P2 的 AttributeMeta+Constraints 自动生成和 Task 9 的 schema dump（基础版）做完。本 Task 0 作为实际执行的追踪记录。

### 0.1 已完成内容清单

#### 0.1.1 三 tag SSOT + 9 条默认规则（generator.md 文档）
- 在 [generator.md](file:///Users/kcmvp/sandbox/goat/internal/generator/generator.md) 从使用者视角写 7 节文档：
  1. TL;DR 30s 上手脚本；
  2. 三 tag（`db`/`ddl`/`comment`）定义 + ddl 8 枚举（pk / unique / nullable / json / blob / varchar(N) / decimal(P,S) / index）+ 冲突处理；
  3. 9 条默认规则表：包括 ★0 缩写识别 SnakeCase（CustomerID→customer_id、HTTPClientIP→http_client_ip、SKUCode→sku_code 等 8 条场景）、首字段 ID/Id 自动 PK、默认 NOT NULL、结尾 ID 非 PK 自动单列索引、struct/map 自动 JSON、[]byte 自动 BLOB。
  4. 显式不支持 10 项硬边界（DEFAULT / FK / 多列 PK-UNIQUE-INDEX / CHECK / ENUM / CharSet 等一律推 SSOT 2 `business_extra.sql`）；
  5. GoType → 三方言 15×3 列类型映射表；
  6. `schema dump` CLI 用法 + SSOT 双段输出示例；
  7. `strsql gen` init() 两段自动注册 + L1/L2/L3 三层验证边界。

#### 0.1.2 ParseModels 单参签名重构（三 tag 固定识别）
- [generator.go](file:///Users/kcmvp/sandbox/goat/internal/generator/generator.go)：`ParseModels` 改为 `(dir string)` 单参，不再接受 tagName 参数；三 tag 键固定 `db` / `ddl` / `comment`，原 constraint/sql 两键彻底废弃（用户方向纠正：Entity 层绝不出现业务语义 required/email 等词）。
- 新增 `FieldInfo.ExplicitNullable`、`FieldInfo.DDLIndex`、`FieldInfo.Comment` 三字段，承载 ddl tag 结果。
- 新增 `parseDDLTag(ddl string, meta, constraints) → (isIndex, nullableExplicit bool)`：**parseDDLTag 内部不再设置 Required**，Required 三态决策（PK=true / 显式 nullable=false / 其他=true）统一到 `applyDefaultsToModel` 中央 pass，避免 ddl 空串时 Required=零值 false 导致全列 NULL 的 bug。
- 新增 `toSnakeCase` 状态机：连续大写段缩写识别（两条件加下划线：前小写/数字；或前大写+后小写），覆盖 CustomerID/HTTPClientIP/SKUCode/HTTPStatusCode/APITokenV2/X509CertDER 8 条。
- 新增 `goTypeIsJSONCandidate`：struct/map/interface{}→自动 IsJSON，排除 time.Time、[]byte。
- 新增 `applyDefaultsToModel` 九规则合并 pass：统一执行列名推导→自动 PK→Required 三态→ID 尾自动索引→自动 JSON→自动 BLOB。显式 tag 优先（tag 已设置的字段 `if !X { set default }`）。
- 修复 `resolveTableName` AST 查找 Receiver 类型匹配：找到 TableName FuncDecl 后必须解 `*ast.StarExpr`→`ident`→`pkg.TypesInfo.ObjectOf(ident).Type().String()` 与传入 `t.String()` 比对，**解决 Order/OrderItem 表名全是 products + 索引归属挂错表的根因 bug**。
- 修复 `typesTypeToReflect` Named 特判：在 switch Underlying 之前新增 `if named, ok := t.(*types.Named); ok { 判 pkg.Path=="time" && Name=="Time" }`，**解决 time.Time CreatedAt 输出 TEXT 的根因 bug**。

#### 0.1.3 DDL 渲染器（三方言：MySQL/Postgres/SQLite）
- 新建 [ddl.go](file:///Users/kcmvp/sandbox/goat/internal/generator/ddl.go)：`RenderSchemaDDL(models, dialect)` 三方言 switch。
- MySQL：反引号 `` ` `` + 列级 `COMMENT '...'`（转义 quoteSQLString）+ ENGINE=InnoDB DEFAULT CHARSET=utf8mb4。
- Postgres：双引号 `"` + `COMMENT ON COLUMN ... IS '...'` 末尾集中段（commentStmts 数组）。
- SQLite：双引号 `"` + `--` 行注释 + `CHECK(length(col)<=N)` 实现 VARCHAR(255) 语义（SQLite 本身只认 TEXT/INTEGER/REAL）。
- 单列索引渲染在 SSOT1 段首（按 TableName+Column 稳定排序），DDLIndex=true 生成 `CREATE INDEX idx_<table>_<col> ON table(col)`。
- `defaultColType` 15 GoType × 3 方言完全映射（string→VARCHAR(255)/VARCHAR(255)/TEXT；bool→TINYINT(1)/BOOLEAN/INTEGER；int64→BIGINT/BIGINT/INTEGER；float64→DOUBLE/DOUBLE PRECISION/REAL；time.Time→DATETIME(3)/TIMESTAMPTZ/TEXT 等）。
- 所有模型按 TableName 稳定 `sorted` 排序，输出确定性适合 Golden file snapshot。

#### 0.1.4 schema.tmpl 扩展：init() 两段 L1 自动装配
- [schema.tmpl](file:///Users/kcmvp/sandbox/goat/internal/generator/schema.tmpl)：新增 validator import + `_strsqlGenValidatorSentinel = validator.FieldConstraints{}` 防 import 未使用。
- 新增 init() 两段：
  - **段 1（AttributeMeta）**：遍历 Model.Fields，若 Meta 任意 bool 为 true 则生成 `dsl.RegisterAttributeMeta[T](Sch.Field, dsl.AttributeMeta{...})`，空 Meta 不输出任何行。
  - **段 2（FieldConstraints）**：构造 `validator.MapConstraintProvider{}`，key=`"ModelName|FieldGoName"`，存在 Required 或 MaxLength>0 或 Precision>0 时输出字面量赋值；最后 len>0 时 `validator.SetGlobalConstraintProvider`。
- **避免循环依赖**：generator 包本身不直接 import dsl/validator，template 里的 import 只在生成的 Go 代码中出现，由用户方代码编译时解析。

#### 0.1.5 CLI 重写：gen + schema dump 双子命令
- [main.go](file:///Users/kcmvp/sandbox/goat/cmd/strsql/main.go) 全文重写 cobra：
  - `gen [dir]`：ParseModels → GenerateSchema，输出 strsql_gen.go 到目标 dir；
  - `schema dump [dir]` 4 flag：`-d/--dialect`（mysql 默认 / postgres / sqlite）、`-o/--out`、`-e/--extra-sql`、`--ssot1-only`。
  - **移除原 `-t/--tag` flag**（方向纠正后三 tag 固定，不允许自定义）。
  - extra.sql 合并：以注释块 `-- SSOT 2: Business Extra DDL (User-maintained, DO NOT EDIT by tool) -- Source: <path>` 分隔符追加，`--ssot1-only` 跳过合并。

#### 0.1.6 DDL 快照 UT（T5 4 类 Golden file）
- Fixture：[testdata/business_extra_test.sql](file:///Users/kcmvp/sandbox/goat/testdata/business_extra_test.sql)（FK / CHECK / 联合 UNIQUE 三条，代表 SSOT 2 全部场景）。
- Golden：[golden/](file:///Users/kcmvp/sandbox/goat/testdata/golden) 4 份：mysql.sql / postgres.sql / sqlite.sql / mysql_with_extra.sql。
- 新增 [ddl_test.go](file:///Users/kcmvp/sandbox/goat/internal/generator/ddl_test.go)：
  - `projectRoot()` 按 go.mod 定位项目根；
  - `mergeExtraSSOT()` 模拟 CLI 的 SSOT 1+2 合并；
  - `assertEqualGolden()` 按行 diff，差异行标 `*` 方便肉眼定位；
  - 4 条用例 `TestRenderSchemaDDL_MySQL/Postgres/SQLite/MySQL_WithExtra` 全 PASS。

### 0.2 TR 完成证据（rule 全部 PASS）

| TR | 证据 |
|---|---|
| **rule：缩写 SnakeCase 正确** | CustomerID→customer_id、HTTPClientIP→http_client_ip 等 8 条全部命中，toSnakeCase 与默认规则列名推导一致 |
| **rule：冒烟 3 bug 修复** | `go run ./cmd/strsql schema dump ./testdata/models -d {mysql,postgres,sqlite}` × 3 次：表名正确（products/orders/order_items，不再重复 products 三次）；索引归属正确；非 PK 列全 NOT NULL；CreatedAt MySQL DATETIME(3) / Postgres TIMESTAMPTZ / SQLite TEXT 正确 |
| **rule：extra.sql 双段合并正确** | 输出包含 `-- SSOT 1:` header 和 `-- SSOT 2: -- Source: <path>` 分隔注释，extra.sql 原样拼接不解析 |
| **rule：Golden file 对比 4 类全 PASS** | `go test ./internal/generator -run TestRenderSchemaDDL -v` 全 4 PASS |
| **rule：strsql gen 生成代码 go vet + go build PASS** | `go vet ./testdata/models/... && go build ./testdata/models/...` → exit 0，strsql_gen.go 的 init() RegisterAttributeMeta 3 处 + MapConstraintProvider 14 字段（全部 Required: true）声明正确，SetGlobalConstraintProvider 调用存在 |
| **rule：整包 go build/test/diagnostics PASS** | `go build ./...` exit 0；`go test ./...` dsl/generator/sqlx/validator/web 5 包全 PASS；GetDiagnostics 0 error |
| **rubric：分层依赖隔离 ≥ 2 分** | generator 仅 import validator/dsl（通过生成代码间接使用）；cmd/strsql 只 import internal/generator；validator 不依赖 dsl/web/sqlx/cmd；符合 C-8 分层要求 |

### 0.3 依赖：无（作为 Phase 1-12 前置基础设施）
### 0.4 对 AC 的补充覆盖：AC-1 的 L1 ConstraintProvider 运行时自动装配 + AC-8 分层依赖 + AC-9 确定性（sorted 输出 + Golden file 稳定）

---

## Task 9（Phase 2）：cmd/strsql schema dump 子命令（C-6-2 落地）

### 9.1 内容清单
- 扩展 `goat/cmd/strsql/main.go`：新增顶级子命令 `schema`，下挂 `dump <pkg-path>`：
  - CLI 签名：`strsql schema dump <package-path> -out <output.sql> -dialect <mysql|postgres|sqlite> [-tables a,b,c] [-extra-sql ./migrations/business_extra.sql]`
  - 工作流：
    1. 用 `golang.org/x/tools/go/packages` 加载 `<pkg-path>`（比如 `./myapp/models`），找到所有实现了 `entity.Entity` 的 struct 类型 T；
    2. 对每个 T 执行编译期初始化拿到 `AttrsOf[T]()`、`PrimaryKeysOf[T]()`、`UniqueAttrsOf[T]()` + 每个 Attribute 的 `AttributeMetaOf[T](attr)`；
    3. 基于 `-dialect`（默认 mysql）渲染 **SSOT 1 部分** DDL（不含业务 SQL）：
       - 列名 = `attr().Column()`；Go 类型 → 对应 DB 类型（int→INT / string→VARCHAR(255) 默认 + Provider 有 MaxLength 时用 VARCHAR(N) / *time.Time→DATETIME(3) / bool→TINYINT(1) / float64→DECIMAL(P,S) from Provider / json type→JSON if AttributeMeta.IsJSON = true / blob type→LONGBLOB / BYTEA 随 dialect 变）；
       - PK 声明：`PRIMARY KEY (col1, col2...)`（列顺序 = PrimaryKeysOf 返回顺序）；
       - UNIQUE 列级约束：每个 `UniqueAttrsOf[T]` 返回的单列 → `UNIQUE KEY <table>_<col>_unique (col)` 或方言等价语法；
       - FieldConstraints.MaxLength 拼在 VARCHAR(N) 的 N 处；Precision/Scale 拼在 DECIMAL(P,S)；
       - 有完整 DBType 字符串时按完整 DBType 渲染（下一阶段与 xql adapter 打通后再做，本阶段按类型映射推断）。
    4. **SSOT 2 合并**：如果传了 `-extra-sql`（默认 `./migrations/business_extra.sql`），将该文件的内容（联合索引、联合 UNIQUE、FK、CHECK、分区等业务 DDL）**追加到最终输出**的末尾，用 `-- ===== SSOT 2: business_extra.sql (user-maintained) =====` 注释分隔，明确区分「代码生成部分」和「手改业务部分」。
    5. 输出到 `-out` 指定的 SQL 文件（默认 `./migrations/schema.sql`）；开头写 `-- DO NOT EDIT SSOT 1 SECTION: generated by strsql schema dump` 标记，仅 SSOT 2 分隔线以下允许人手改。
- **单独输出 SSOT 1 纯净版**：额外输出一个 `schema_ssot1_only.sql`（或 `-out-ssot1` flag），只包含 SSOT 1 不带业务 SQL，供 Task 12 Atlas diff 做精细化对比时使用（避免业务 SQL 干扰列级 diff）。
- 本阶段 INDEX / FOREIGN KEY / CHECK 自动输出范围：SSOT 1 中只输出 A 类最小集合涉及的（单列 UNIQUE、PK）；联合索引/联合 FK/CHECK 一律归入 SSOT 2 业务 SQL。

### 9.2 TR
- **rule**：`strsql schema dump ./testdata/models -out /tmp/schema_test.sql -dialect mysql` 跑完后文件中：
  - 至少包含 `CREATE TABLE products (... PRIMARY KEY (id) ...)` 这样一段 CREATE TABLE（来自 testdata/models 里的 Product struct）；
  - 若 Product 某个 Attribute 在 AttributeMetaOf 中 IsUnique=true → 生成 SQL 中出现 `UNIQUE KEY` 对应列；
  - 若 FieldConstraints.MaxLength>0 on string 列 → `VARCHAR(N)` 的 N 为对应值。
- **rule**：生成的文件首行包含 `-- DO NOT EDIT: generated by strsql schema dump` 标记。
- **rule**：dialect=postgres 时 bool 列输出 `BOOLEAN`（不是 TINYINT(1)），dialect=sqlite 时 bool 列输出 `INTEGER`；证明 dialect 分支生效。

### 9.3 依赖：Task P2 要先执行完 AttributeMeta 自动注入（或本 Task 允许用户手写 RegisterAttributeMeta 测试）
### 9.4 对应 spec 约束：C-6-2

---

## Task 10（Phase 2）：cmd/strsql migrate 极简 runner（C-6-3 落地，格式兼容 golang-migrate 100%）

### 10.1 内容清单
- 在 `cmd/strsql/` 下新建子包 `migrate`（或并入 main.go 直接挂子命令），实现 `strsql migrate <subcmd>` 顶级命令，**仅实现 4 个子命令 + 2 个全局 flag，极简不扩展**：
  ```
  strsql migrate up         [-path ./migrations] [-database $DSN]          全部 apply 到最新
  strsql migrate down 1     [-path ./migrations] [-database $DSN]          回滚 1 个版本（不支持 down N，只支持 down 1 / down，默认 down 1）
  strsql migrate force V    [-path ./migrations] [-database $DSN]          强制把版本号写为 V 并清除 dirty 标记（处理执行失败后脏状态）
  strsql migrate version    [-path ./migrations] [-database $DSN]          打印当前版本 + dirty 状态
  Global flags:
     -path      默认 ./migrations，目录格式与 golang-migrate 完全一致：<6位数字>_<name>.{up,down}.sql
     -database  DSN，形如 "user:pass@tcp(127.0.0.1:3306)/db?multiStatements=true"；内部仅用 `database/sql` Open + Driver 自动识别（mysql/postgres/sqlite3 三种，按 DSN 前缀或一个 `-driver` 可选 flag）
  ```
- 目录格式要求（golang-migrate 兼容）：
  ```
  migrations/
    000001_init.up.sql        -- 第一次建表
    000001_init.down.sql      -- 回滚：DROP TABLE
    000002_add_email_unique.up.sql
    000002_add_email_unique.down.sql
  ```
- DB 内部状态表（golang-migrate 完全兼容，未来可无缝切到 golang-migrate CLI）：
  ```sql
  CREATE TABLE schema_migrations (
      version BIGINT NOT NULL PRIMARY KEY,
      dirty   TINYINT(1) NOT NULL DEFAULT 0   -- MySQL；PG/SQLite 会用 BOOLEAN / INTEGER，按 dialect 自适应
  );
  ```
- 执行逻辑：
  1. `up`：按版本号升序扫 migrations/，找出版本号 > 当前 schema_migrations.version 的所有 up.sql；逐个 apply：
     - 每个 up.sql 单独开启一个事务（dialect 支持事务 DDL 才开，MySQL 大多数 DDL 是隐式提交所以事务无效，但逻辑上仍统一用事务包裹）；
     - apply 成功：`UPDATE schema_migrations SET version = V, dirty = 0`；
     - apply 失败：`UPDATE schema_migrations SET dirty = 1`（保留当前版本号作为 dirty 标记）→ 立即退出，error 包含版本号 + SQL 原始错误。
  2. `down 1`：找当前版本 V 的 down.sql → 执行 → `UPDATE schema_migrations SET version = V-1（或最近一个已 apply 的版本）, dirty = 0`。若当前 dirty=1 则拒绝执行，提示用户先 `migrate force V`。
  3. `force V`：`UPDATE schema_migrations SET version = V, dirty = 0`，不管当前 dirty 状态是什么（让用户手动修复脏状态）。
  4. `version`：SELECT 打印 version + dirty。
- **不做的事（故意不实现，边界锁定）**：
  - 不做 `goto V`、`step N`、`drop` 等 golang-migrate 中更复杂的子命令（用户有需求直接改切到 golang-migrate CLI）；
  - 不做 migration 文件模板生成（`create` 子命令），用户自己写 sql；
  - 不做 S3 / GCS / GitHub 等远程 source，只支持本地 `-path` 文件系统。

### 10.2 TR
- **rule**：创建空目录 /tmp/mig_test，写入 2 个版本的 up/down.sql；用 SQLite 内存 DSN `strsql migrate up -path /tmp/mig_test -database 'file::memory:?cache=shared' -driver sqlite3` 后：
  - DB 中 `schema_migrations.version = 2`，`dirty = 0`；
  - `strsql migrate version` 输出 `version=2 dirty=false`。
- **rule**：在 up.sql 里故意写语法错误的 SQL（比如 `CREATE TABLExxx`）→ migrate up 失败，错误输出包含 `version=1 dirty=true`；`strsql migrate force 0` 后 version=0；继续 `migrate up` 修正好的 SQL 能重新走到 version=2。
- **rule**：`migrate down 1` 后 version=1，dirty=0；再 `down 1` 后 version=0；证明 down 逻辑工作。
- **rule（兼容性验证）**：把同一个目录下的同样 migration 文件交给 `golang-migrate` 官方 CLI 跑一遍 → 最终 schema_migrations.version 与我们的 runner 结果完全一致，dirty 状态一致。证明格式 100% 兼容。

### 10.3 依赖：无（不依赖 validator / web / sqlx 包；只用 database/sql + 三个 DB driver）
### 10.4 对应 spec 约束：C-6-3

---

## Task 11（Phase 2，**备选替代方案**，优先级低于 Task 12）：cmd/strsql migrate atlas-diff wrapper（C-6-7 落地）

> **⚠️ 优先级说明**：用户已决策 ALTER diff 主路径为 **Task 12 的 Atlas Go SDK 方案**。本 Task 11 仅作为「不想引入 Atlas Go SDK 依赖时」的备选退路，若无特殊需求可直接跳过不实现，优先做 Task 12。

### 11.1 内容清单（备选可跳过，非主路径）
- 在 `cmd/strsql migrate` 下新增子命令 `atlas-diff <name>`：仅作为**纯 wrapper**，不引入任何 Atlas Go 包，内部直接 `os/exec` 调用用户本机的 `atlas` 可执行文件：
  ```
  strsql migrate atlas-diff add_email_unique \
     --schema ./migrations/schema.sql    \   # 我们 Task 9 生成的 SSOT schema.sql（C-6-2）
     --dev-url 'docker://mysql/8/dev'    \   # Atlas 要求的临时 dev DB（用户提供，或从环境变量 ATLAS_DEV_URL）
     --migrations-dir ./migrations           # 输出增量文件的目录
  ```
- 内部等价于调用：
  ```
  atlas migrate diff <name> --to file://migrations/schema.sql --dev-url <dev-url> --dir file://migrations
  ```
- 如果本机未安装 `atlas` → 命令失败并打印安装指引（`brew install ariga/tap/atlas` 或官方 curl 脚本），不 panic。
- 生成的 migration 文件直接落到 `--migrations-dir`，格式为 Atlas 默认的 `20260916100000_<name>.sql`（或通过 flag `--format golang-migrate` 让我们自动转成 `000014_<name>.up.sql` + `000014_<name>.down.sql`，方便 Task 10 runner 直接消费）。

### 11.2 TR
- **rule**：本机无 atlas 时命令错误提示包含安装 Atlas 的字样；exit code ≠ 0。
- **rule（可选 e2e）**：本机已装 atlas + docker，跑一条 atlas-diff 命令后 migrations/ 下出现新生成的 `<timestamp>_name.sql` 或 golang-migrate 格式的文件（具体按 --format flag）。

### 11.3 依赖：Task 9（schema dump）输出了 schema.sql
### 11.4 对应 spec 约束：C-6-7（原 C-6-4 降级为备选）

---

## Task 12（Phase 2，**主路径强需求**）：cmd/strsql migrate diff 子命令 — Atlas Go SDK 纯内存 ALTER 引擎（C-6-4 / C-6-5 落地，用户最终方案：git worktree + 纯内存 diff，不用 SQLite）

> **✅ 优先级最高**：用户已明确「ALTER 自动生成是强需求」，本 Task 是官方主路径，优先于 Task 11 的 CLI wrapper 方案。
> **核心设计点（用户最终拍板）**：旧态 = `--from-git <ref>` 自动 git worktree 隔离检出 + 内存渲染 Atlas schema；新态 = 当前 HEAD 内存渲染 Atlas schema；两端**完全走纯内存 Atlas schema 对象 diff，不导入 SQLite、不创建临时 DB、不启动 Docker**（用户最终决策：零临时文件、零 DB 依赖、最轻量方案）。

### 12.1 内容清单
- **引入依赖**：`go get ariga.io/atlas@latest（仅 `cmd/strsql` 主程序 go.mod，不污染 goat 核心包 validator/web/sqlx 等 runtime 依赖，核心包保持零 Atlas 依赖；用户业务代码也不强制依赖 Atlas）。
- 在 `cmd/strsql migrate` 下新增子命令 `diff <name>`，**这是官方唯一 ALTER 自动生成入口**：
  ```
  strsql migrate diff add_customer_phone \
     --pkg ./myapp/models                           # SSOT 1: entity 包路径，等价于 schema dump 输入（旧态和新态用同一个包相对路径）\
     --extra-sql ./migrations/business_extra.sql    # SSOT 2: 业务 SQL（C-6-2，旧态和新态都读这个相对路径）\
     --dialect mysql \
     --from-git v1.2.3                              # 旧态来源 1（推荐）：git ref（支持 tag/commit/HEAD~N，对应 C-6-5 Step 1 worktree）\
     # 或 from-version N： ./migrations/snapshots/schema_snapshot_v000013.sql（对应 spec C-6-7 up 自动快照 fallback
     # 或二选一 fallback：--dev-url 'mysql://user:pass@tcp(127.0.0.1:3306)/dev_db'（连已有 dev DB inspect）\
     # 或三选一 fallback：--from file://./migrations/old_schema.sql（用户手动旧 schema 文件 + Atlas sqlparser 解析）\
     # 或四选一 fallback：--prod-url 'mysql://readonly:pass@tcp(prod)/db'（线上只读，必须 --yes-i-know-production）\
     --out ./migrations                              # 输出目录，默认 ./migrations
  ```
- **核心工作流（严格对应 spec C-6-5 的 7 步）**：
  1. **Step 0 — 安全检查（C-6-10）**：
     - 未显式传 `--allow-dirty` 时，执行 `git status --porcelain`；
     - 若输出非空（当前 working tree 有未提交改动）→ error 退出，错误消息包含「请先提交或 stash 未提交改动，再执行 diff；或显式加 `--allow-dirty` 强制跳过检查（风险自负）」。
  2. **Step 1 — 旧态 git 隔离检出（C-6-5 Step 1）**：
     - 走推荐路径 `--from-git <ref>` 时：`tmpdir, _ := os.MkdirTemp("", "strsql-diff-worktree-*")` → `os/exec` 执行 `git worktree add --detach <tmpdir> <ref>`；
     - `defer os/exec git worktree remove -f <tmpdir>`（diff 结束后立即清理，不残留临时 worktree）；
     - 走 fallback 路径时（`--from-version` / `--dev-url` / `--from file://` / `--prod-url`）：跳过此 Step，Step 4 直接用对应来源方式加载旧态 schema。
  3. **Step 2 — 旧态 SSOT 1 内存渲染（C-6-5 Step 2，完全不写文件）**：
     - **走 from-git 路径**：把 `<tmpdir>` 下 `--pkg` 的相对路径拼接好 → 用 `golang.org/x/tools/go/packages` 在 tmpdir 下加载旧版本 entity 包；
     - 调 Task 9 内部的 `renderSchemaToAtlasObject(pkg, dialect) (*schema.Schema, error)`（把 Task 9 的 schema dump 渲染逻辑抽成内部公共函数，不要写文件，直接返回 Atlas `schema.Schema` 内存对象），得到「旧态 SSOT 1 Atlas schema」；
     - **走 from-version 路径**：读 `./migrations/snapshots/schema_snapshot_v0000NN.sql` → Atlas sqlparser 解析 → Atlas schema 对象；
     - **走 dev-url/prod-url 路径**：Atlas driver.Open + InspectSchema → 旧态 schema 对象。
  4. **Step 3 — 旧态 SSOT 2 业务 SQL 加载（C-6-5 Step 3）**：
     - 路径拼接（from-git：`<tmpdir>/<extra-sql-relative-path>` / 其他路径：当前目录下 `<extra-sql>`）；
     - 文件存在则 Atlas `sqlparse.Parse(extraSQLBytes, dialect)` → 旧态 SSOT 2 Atlas schema；不存在则跳过（不报错）。
  5. **Step 4 — 旧态双源合并（C-6-5 Step 4）**：
     - 旧态 SSOT 1 + 旧态 SSOT 2 按表名 union：同名列以 SSOT 1 的列类型/长度为准，SSOT 2 只允许追加索引/FK/CHECK 等「列外约束」；
     - 若 SSOT 2 中出现 `ALTER TABLE ... MODIFY COLUMN ...` 或任何试图改变 SSOT 1 已有列类型/长度的语句 → error 退出，错误消息包含「<extra-sql 文件名>：试图修改已由 entity.go 定义的列 X 的类型，请在对应版本的 entity.go 中修改」。
  6. **Step 5 — 新态 SSOT 1 + SSOT 2 内存渲染 + 合并（C-6-5 Step 5，完全对称于 Step 2-4）**：
     - 在当前 HEAD 工作目录下加载 `--pkg` 包 → `renderSchemaToAtlasObject` → 新态 SSOT 1 Atlas schema；
     - 当前目录下 `<extra-sql>` 文件读 → Atlas sqlparser → 新态 SSOT 2 schema；
     - 同 Step 4 合并规则合并 → 新态合并 schema。
  7. **Step 6 — 方言归一化（C-6-5 Step 6）**：
     - 用 Atlas dialect handler 的 HCL/sql 归一化接口对旧态、新态 schema 各做一次 normalize（比如 MySQL 的 `TINYINT(1)` 和 PG 的 `BOOLEAN` 都归一化到 Atlas 内部的 bool type）；
     - 避免方言等价类型被误判为差异，产生多余的 ALTER。
  8. **Step 7 — 纯内存 diff + 输出版本化文件（C-6-5 Step 7）**：
     - `diff.SchemaDiff(oldMem, newMem) → []schema.Change`（纯内存操作，两端都是 Atlas schema.Schema 对象）；
     - `dialect.ChangesToSQL(changes, ...opts)` 格式化为目标方言 ALTER SQL 字符串；
     - 输出文件：
       - 扫描 `--out` 目录 `*.up.sql`，用正则 `^(\d{6})_` 找最大版本号 N；目录为空则 N=0；新版本号 = fmt.Sprintf("%06d", N+1)；
       - `NNNNNN_<name>.up.sql`：写入 `-- strsql migrate diff generated from <from-ref> -> HEAD (dialect=<dialect>)` 头注释 + 升序 ALTER SQL；
       - `NNNNNN_<name>.down.sql`：反向 `diff.SchemaDiff(newMem, oldMem) → []schema.Change → ALTER SQL`，保证 `migrate down 1` 能回滚；
- **边界约束 & 不做的事**：
  - 不做数据迁移（INSERT/UPDATE 移动数据的语句不生成，只处理结构变更；数据迁移让用户在生成的 up.sql 里手动追加）；
  - 不做 rename column 自动识别（Atlas 默认会识别重命名，diff 时显式传 `diff.DropAndRename(false)` 关掉，强制用户手动改，防止误删列）；
  - 不做多 schema（只做单 database 内的表变更，跨库/外部对象不处理）。

### 12.2 TR
- **rule（git worktree 主路径 + 纯内存 diff）**：准备一个临时 git repo，在 tag v1.0 处 entity 只有 Product(id, name)；在 HEAD 处 entity 加了 Product.phone string + FieldConstraints.MaxLength(32)；跑 `strsql migrate diff add_phone --pkg ./testmodels --dialect mysql --from-git v1.0` 后：
  - diff 过程中 `git worktree list` 能看到临时 worktree；diff 跑完后 `git worktree list` 看不到临时 worktree（证明已自动清理）；
  - `./migrations/` 下生成 `000001_add_phone.up.sql` 含 `ALTER TABLE products ADD COLUMN phone VARCHAR(32) NOT NULL`（或方言等价，取决于 Provider 注入）；
  - 同时生成 `000001_add_phone.down.sql` 含 `ALTER TABLE products DROP COLUMN phone`；
  - up.sql 首行注释包含 `from v1.0 -> HEAD` 来源标记。
- **rule（SSOT 2 联合索引生效）**：旧态 business_extra.sql 空；HEAD 下 `business_extra.sql` 里写了 `CREATE UNIQUE INDEX idx_orders_customer_time ON orders(customer_id, created_at)` → diff 后 up.sql 里出现这条 CREATE INDEX，down.sql 里出现 DROP INDEX 对应语句。
- **rule（SSOT 2 防覆盖）**：当前 HEAD 下 business_extra.sql 里写了 `ALTER TABLE products MODIFY COLUMN name VARCHAR(100)`（试图覆盖 SSOT 1 的列类型）→ 命令直接 error 退出，错误消息包含「business_extra.sql 试图修改 entity 已定义的列 name」字样。
- **rule（方言归一化）**：同一张表两端都有 bool 列，但旧态 schema 渲染时为 TINYINT(1)（MySQL 方言）→ diff 结果**不出现** ALTER ... MODIFY COLUMN ... INTEGER / BOOLEAN 这种多余 ALTER。
- **rule（安全检查 C-6-10）**：在一个有未提交改动的目录跑 diff（不传 --allow-dirty）→ error 退出，exit code ≠ 0，错误包含「请先提交或 stash 未提交改动」；传 --allow-dirty 后可以继续执行。
- **rule（fallback 路径 --from file://）**：准备一个手写的旧 schema.v1.sql 文件 → `migrate diff add_phone --from file://./old_schema.sql` 路径同样能正常生成 up/down.sql（不触发 git worktree 逻辑）。

### 12.3 依赖：Task 9（内部复用 renderSchemaToAtlasObject 渲染逻辑）+ Task 10（runner 消费生成的 migration 文件，同时 C-6-7 要求 runner up 成功后自动存 snapshots/，供 --from-version fallback 使用）
### 12.4 对应 spec 约束：C-6-4（Atlas Go SDK 引擎 + 纯内存不用 SQLite）、C-6-5（7 步管线）、C-6-6（fallback 旧态来源）、C-6-10（git 工作区干净检查）

