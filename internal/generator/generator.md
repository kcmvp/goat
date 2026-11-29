# Generator Contract & Supported Attributes

> **面向使用者的文档（User-Facing）  
> **核心原则：写在前面，具体章节——**
> **Entity struct 本身 = 数据库 DDL 的唯一来源（SSOT）。  
> 80% 情况下你什么都不用写，generator 自动用默认规则直接生成一份符合生产基本规范的 schema；20% 边界场景用 3 个 tag 精确控制最少量写，剩下的 1% 业务 DDL，写 extra.sql。
>
> 三 tag 严格分键、全是纯结构型 DDL 语义，绝不混入业务校验！

---

## 0. TL;DR · 30 秒上手

```go
package entity

import "time"

// ✅ 最小用法：什么都不用写
type Order struct {
    ID         int64
    CustomerID string     // generator 自动推导列名 customer_id + 自动索引
    Status     int       // 你不写 db/ddl/comment → 默认规则全用
    UnitPrice  float64
    CreatedAt  time.Time
}

func (Order) TableName() string { return "orders" }
```

> 上面这段代码，generator 会直接导出：
- `CREATE TABLE orders (
    `id` BIGINT NOT NULL PRIMARY KEY,
    `customer_id` VARCHAR(255) NOT NULL,
    `status` BIGINT NOT NULL,
    `unit_price` DOUBLE NOT NULL,
    `created_at` DATETIME(3) NOT NULL
);
-- 单列索引自动加在 customer_id 上。

如果你需要特殊处理需要索引在 "
需要的：
```

```
如果你有需要再追加需要

## 1. 三 tag 精确控制（最小集合（只在 20% 场景才要手写）

tag 三个，各司其职、绝不重叠：

| Tag 键 | 管什么 | 例子 |
|---|---|---|
| `db:"col" | 只一个值：列名（snake_case。想自定义列名。 | `db:"customer_id"`。不用 |
| `ddl:"a,b,c..." | 逗号分隔枚举（只支持下列 8 项最小集合枚举 | 见下表 |
| `comment:"中文或英文注释"` | 一个值：列注释 | `comment:"客户外部订单客户"` |

---

### 1.1 `ddl 支持的 8 个枚举（最小集合，绝不增加）

| 枚举选项 | 语义 | 自动推导对应默认（不写 ddl 时的等价规则 |
|---|---|---|
| `pk` | PRIMARY KEY（单列主键） | **默认规则 2：字段名 ID/Id 且是第一个字段时自动 pk，写了就强制指定 pk。
| `unique` | UNIQUE（单列唯一） | 默认不加，必须显式写（业务语义，猜不到）
| `nullable` | 允许 NULL | 默认规则 3：不加 NOT NULL，写 nullable → NULL）
| `json` | 列类型 JSON/JSONB/TEXT | 默认规则 6：Go struct/切片/接口→ 自动 IsJSON |
| `blob` | 列类型 LONGBLOB/BYTEA/BLOB | 自动 []byte → 自动 IsBLOB 写了强制 blob）
| `varchar(N)` | 覆盖 string 默认长度 VARCHAR(255) → VARCHAR(N) | 见默认规则 4：string 不写 → VARCHAR(255)
| `decimal(P,S)` | 覆盖 float 默认类型 → DECIMAL(P,S) | float 不写默认 float。
| `index` | 单列索引 CREATE INDEX | 默认规则 5：结尾 ID/Id 且非 PK 自动索引

---

### 1.2 ddl 枚举互斥与冲突处理

| 冲突场景 | 处理方式 |
|---|---|
| ddl 里同时写 `json` + `blob` | warn：json 生效，blob 忽略 |
| ddl 写 `varchar(64) + ddl 写 decimal 不冲突。不同类型字段：字段 | - |
| ddl 同一个 ddlpk 唯一 + nullable + varchar 上有重复 | 忽略重复项，只处理一个 |
| 未知枚举值（写了个不存在的选项） | 静默忽略，不 panic |

---

### 1.3 三个 tag 的示例

```go
package entity

import "time"

type Order struct {
    ID          int64     `ddl:"pk"                          comment:"订单主键，自增"`     //pk 不用 db tag 列名 id 自动 pk 自动 ID/Id"
    OrderNo     string    `ddl:"unique,varchar(32)"        comment:"订单号业务唯一"`   //unique + varchar 覆盖255→32
    CustomerID  int64     `                                comment:"客户 ID（自动 + 默认"    //结尾 ID 默认规则自动索引，默认不写 null→NOT NULL，写了 nullable，无 ddl tag 自动索引customer_id VARCHAR"(不用
    Amount      float64   `ddl:"decimal(10,2)             comment:"订单总金额（元）"`   // decimal(10,2
    Extra       string    `ddl:"json"`                                                  // json 类型自动覆盖
    Payload     []byte    `ddl:"blob"`                                                  // blob 类型覆盖
    CreatedAt   time.Time `ddl:"nullable"                  comment:"创建时间"`        // nullable
    Remark      string                                                                 // 不用 tag→remark 全默认 NOT NULL, VARCHAR(255)
}
```

---

## 2. 默认规则（80%情况不用写任何 tag）★最重要的一节

**不写 db / ddl 时生成器按顺序推导顺序如下：

| # | 规则 | 触发条件 | 效果 | 例子 Go 代码| SQL 效果 |
|---|---|---|---|---|---|
| **★0 列名（最重要！） | 无 db tag → 列名算法：「连续大写段整体识别 | 全支持全大写串做缩写整体转 | `CustomerID` → customer_id<br>`HTTPClientIP` → http_client_ip<br>`SKUCode` → sku_code<br>`UserUUIDHex` → user_uuid_hex<br>`HTTPStatusCode` → http_status_code | `CustomerID` 列名 customer_id |
| 1 | **自动主键** | struct 第 1 个字段 Go 名 == ID 或 == 自动 ddl:"pk" | `Product{ID string}` → id 是 pk | 1 字段 ID 自动 PRIMARY KEY |
| 2 | 空值控制 | 无 ddl:"nullable" → 自动 NOT NULL；显式写 nullable → NULL `Product.Name string`→ NOT NULL；写了 ddl nullable → NULL | 默认全表 NOT NULL 是 DB 设计最佳实践 |
| 3 | **string 长度 | string 类型无 ddl:varchar(N) → VARCHAR(255)（MySQL/PG） / TEXT SQLite | `Product.Name` → VARCHAR(255) |
| 4 | **float 精度 | float32/float64 无 ddl:decimal → FLOAT/DOUBLE/REAL；写 decimal 覆盖 | 85 |
| 5 | **自动关联索引★ | 字段 Go 名结尾 ID/Id 且不是本表 PK → 自动单列 CREATE INDEX | Order.CustomerID，OrderItem.OrderID， OrderItem.ProductID | idx_orders_customer_id（自动加）索引（业务 FK 几乎都要查询，默认方便 |
| 6 | **类型覆盖自动 JSON** | Go 类型不是 14 Number + 字典型 Map/Struct/interface{}（不是 time.Time 不是 []byte） → 自动 Meta.IsJSON=true + 列类型 JSON/JSONB/TEXT | type Metadata map[string]interface{} | Metadata 列自动 JSON 类型 JSON |
| 7 | **[]byte自动 BLOB** | Go 类型 []byte / []uint8 → Meta.IsBLOB=true + LONGBLOB/BYTEA/BLOB | `Payload []byte` → BLOB 类型 |
| 8 | **列注释默认空** | 无 comment tag → 空注释 | 不用额外生成 SQL 注释 |

### 2.1 ID 缩写识别覆盖测试表（★0 重点！）  | 你写的 Go 字段名 | 得到的 DB 列名✓ | CustomerID → customer_id✓ HTTPClientIP → http_client_ip ✓ UserUUID → user_uuid ✓ SKUCode → sku_code ✓ HTTPStatusCode → http_status_code ✓ OrderItemID → order_item_id ✓ APITokenV2 → api_token_v2 ✓ X509CertDER → x509_cert_der ✗ 不要写全用写就 db 客户自写 自写 db tag |
---

## 3. 不支持（最小边界硬约束（写在哪放 extra.sql）

以下 10 项 generator **绝不自动生成**，1% 业务场景写 extra.sql（SSOT 2）：
| # | 不支持项 | 理由 / 写法例子 |
|---|---|---|
| 1 | 多列 PRIMARY KEY | extra.sql：`ALTER TABLE ... ADD PRIMARY KEY (a,b)` |
| 2 | 多列 UNIQUE / INDEX（联合索引） | extra.sql：`CREATE UNIQUE INDEX ... ON (a,b)` |
| 3 | FOREIGN KEY（外键） | extra.sql：`ALTER TABLE ... ADD CONSTRAINT ... FOREIGN KEY ...` |
| 4 | CHECK 约束（例如：金额>0） | extra.sql CHECK；业务语义校验 VO 层 validator B 类（Between/Positive 等）|
| 5 | PARTITION / TABLESPACE 分区表空间 | extra.sql 写 |
| 6 | DEFAULT 值（默认 CURRENT_TIMESTAMP / 默认 0 / 默认 ''） | extra.sql ALTER COLUMN ... SET DEFAULT ''; generator 不猜业务默认值 |
| 7 | 完整自定义 DBType（MySQL ENUM，Postgres 自定义 DOMAIN 类型） | extra.sql |
| 8 | CharSet / Collation 字符集排序规则 | extra.sql；业务字符集 utf8mb4 放在建表级别，列级别业务 |
| 9 | 业务语义校验规则（Email/MinLength/Between/OneOf/Positive/MinLength/） | VO 层 L2 显式链式 validator 写，Entity SSOT 纯结构不写业务 |
| 10 | ExactLength/Match/CharSet 全家桶 业务语义校验 | validator 自定义 ValidateFunc，别进 generator |
---

## 4. Go → SQL 列类型默认映射表（三方言）
14 核心类型 + string + bool + time.Time：最小集合（可被 ddl tag 覆盖 json/blob/decimal/varchar）

| # | Go 类型 | MySQL | Postgres | SQLite | 可覆盖的 ddl 覆盖选项 |
|---|---|---|---|---|---|
| 1 | string | VARCHAR(255) | VARCHAR(255) | TEXT | `varchar(N)` / `json` / `blob` |
| 2 | bool | TINYINT(1) | BOOLEAN | INTEGER | — |
| 3 | int | BIGINT | BIGINT | INTEGER | — |
| 4~7 | int8/16/32/64 | TINYINT/SMALLINT/INT/BIGINT | SMALLINT/SMALLINT/INTEGER/BIGINT | INTEGER/INTEGER/INTEGER/INTEGER | — |
| 8~12 | uint/8/16/32/64 | BIGINT UNSIGNED / TINYINT UNSIGNED / SMALLINT UNSIGNED / INT UNSIGNED / BIGINT UNSIGNED | BIGINT / SMALLINT / INTEGER / BIGINT / NUMERIC(20) | INTEGER/INTEGER/INTEGER/INTEGER/INTEGER | — |
| 13 | float32 | FLOAT | REAL | REAL | `decimal(P,S)` |
| 14 | float64 | DOUBLE | DOUBLE PRECISION | REAL | `decimal(P,S)` |
| 15 | time.Time | DATETIME(3) | TIMESTAMPTZ | TEXT | — |
| — | struct / map[string]T / interface{}（★规则 6 自动 JSON | JSON | JSONB | TEXT | ddl 选项 json 不用自动命中 |
| — | []byte / []uint8（★规则 7 自动 BLOB） | LONGBLOB | BYTEA | BLOB | ddl blob 选项自动命中 |
| 特别说明 decimal(P,S) | DECIMAL(P,S) | DECIMAL(P,S) | REAL（精度校验交给 validator） | 只有 Precision>0 时覆盖上表 float 默认类型） |

---

## 5. Schema Dump 输出格式

### 5.1 CLI 调用

```bash
# 最简单用法（最少 flag）
strsql schema dump ./internal/entity \
    -dialect mysql \                           # mysql | postgres | sqlite (默认 mysql）
    -out ./migrations/schema.sql \
    -extra-sql ./migrations/business_extra.sql

# 只输出 SSOT 纯净版，不合并 extra.sql
strsql schema dump ./internal/entity -o ./migrations/schema_ssot1_only.sql --ssot1-only

# stdout，不传 -out
strsql schema dump ./internal/entity -d postgres
```

### 5.2 输出文件结构（双段 SSOT1+SSOT2）

```sql
-- ================================
-- SSOT 1: Entity Struct 自动导出（Generated by strsql schema dump）
-- Dialect: mysql
-- ================================

-- 单列索引（来自★规则 5 自动 ID/Id 结尾字段）
CREATE INDEX idx_orders_customer_id ON orders(customer_id);
CREATE INDEX idx_order_items_order_id ON order_items(order_id);
CREATE INDEX idx_order_items_product_id ON order_items(product_id);

CREATE TABLE `orders` (
    `id`          BIGINT        NOT NULL PRIMARY KEY COMMENT '订单主键',
    `customer_id` VARCHAR(255)    NOT NULL              COMMENT '客户ID',
    ...
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- ================================
-- SSOT 2: Business Extra DDL（用户手工维护，工具绝不编辑本段
-- Source: ./migrations/business_extra.sql
-- ================================
-- DEFAULT / FK / 联合索引 / 联合 UNIQUE / CHECK / 分区 / 注释 业务 DDL
ALTER TABLE orders ALTER COLUMN remark SET DEFAULT '';
ALTER TABLE orders ADD CONSTRAINT fk_orders_customer FOREIGN KEY (customer_id) REFERENCES customers(id);
```
- Postgres 方言：Column comments 段尾追加 `COMMENT ON COLUMN orders.id IS '订单主键'; 语句
- SQLite方言：列注释为表后 `-- ` 行注释；VARCHAR(N)→TEXT，并自动附加 CHECK(length(col) <= N)
- `--ssot1-only`：纯净版只输出前半段

---

## 6. `strsql gen` 代码生成输出约定

除了 Attribute/Ref/三/别名四个生成文件：**自动生成 init() 两段代码（不用手写）

```go
// Code generated by strsql; DO NOT EDIT.

// ---- 自动第 1 段：L1 AttributeMeta 注册（从 ddl tag + 默认规则派生
dsl.RegisterAttributeMeta[entity.Order](entity.OrderSch.ID, dsl.AttributeMeta{
    IsPrimaryKey: true,
})
dsl.RegisterAttributeMeta[entity.Order](entity.OrderSch.Extra, dsl.AttributeMeta{
    IsJSON: true,
})

// ---- 自动第 2 段：L1 ConstraintProvider 全局注入（ddl tag + 默认规则派生
validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
    "entity.Order|ID":       {Required: true},
    "entity.Order|Amount": {Required: true, Precision: 10, Scale: 2},
})
```

---

## 7. 与 VO / Validator 体系边界

三层验证优先级（VO 层覆盖 L1）
- **L1 最弱：自动注入（Entity ddl 结构 tag + 默认规则）→ 注入 validator L1 层（DDL 结构层默认值）
- **L2：VO 显式链式层（业务 Email/MinLength/Between/OneOf） → 覆盖 L1**
- **L3 最高：SchemaFor OverrideFunc 四个 typed helpers（OptionalAttr/WithoutAllValidators 等）→ 最高优先级）

**generator 不依赖 dsl/validator 包（避免循环依赖），但 strsql gen 通过生成 init() 代码调用两者导出函数完成注册。entity + 两个导出函数（RegisterAttributeMeta / SetGlobalConstraintProvider）完成 L1 层装配，确保 Entity 是唯一 SSOT，运行时注册表是它的派生物（不是第二来源。
