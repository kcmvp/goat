package dsl_test

import (
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/testdata/models"
)

func requireTrue(t *testing.T, cond bool, msg string, args ...any) {
	t.Helper()
	if !cond {
		t.Fatalf(msg, args...)
	}
}

func TestAttributeMeta_Register_Of(t *testing.T) {
	// Overwrite ProductSch.ID meta: init() registered it as {IsPrimaryKey: true}.
	// Here we augment with IsUnique=true to verify that RegisterAttributeMeta
	// replaces any previously-registered value (last-write-wins semantics).
	dsl.RegisterAttributeMeta[models.Product](models.ProductSch.ID, dsl.AttributeMeta{
		IsPrimaryKey: true,
		IsUnique:     true,
	})
	dsl.RegisterAttributeMeta[models.Product](models.ProductSch.Name, dsl.AttributeMeta{
		IsUnique: true,
	})
	dsl.RegisterAttributeMeta[models.Order](models.OrderSch.CreatedAt, dsl.AttributeMeta{
		IsBLOB: false,
		IsJSON: false,
	})

	meta, ok := dsl.AttributeMetaOf[models.Product](models.ProductSch.ID)
	requireTrue(t, ok, "ProductSch.ID should hit")
	requireTrue(t, meta.IsPrimaryKey, "expected PK=true")
	requireTrue(t, meta.IsUnique, "expected Unique=true")

	nameMeta, ok := dsl.AttributeMetaOf[models.Product](models.ProductSch.Name)
	requireTrue(t, ok, "ProductSch.Name should hit")
	requireTrue(t, !nameMeta.IsPrimaryKey && nameMeta.IsUnique, "Name not PK but Unique")

	_, ok = dsl.AttributeMetaOf[models.Product](models.ProductSch.Price)
	requireTrue(t, !ok, "Price should miss")

	// OrderSch.ID is registered by strsql_gen.go init() as PK (default rule).
	// So AttributeMetaOf MUST hit here; verify that the init()-registered value
	// carries IsPrimaryKey=true and does NOT leak IsUnique.
	orderIDMeta, ok := dsl.AttributeMetaOf[models.Order](models.OrderSch.ID)
	requireTrue(t, ok, "OrderSch.ID should hit (auto-registered by gen init())")
	requireTrue(t, orderIDMeta.IsPrimaryKey, "OrderSch.ID init()-registered IsPrimaryKey=true")
	requireTrue(t, !orderIDMeta.IsUnique, "OrderSch.ID init()-registered has IsUnique=false")
}

func TestAttributeMeta_PrimaryKeysOf(t *testing.T) {
	// OrderSch.ID is registered as PK by init() of strsql_gen.go.
	// Verify PrimaryKeysOf sees it without any explicit Register call.
	pks := dsl.PrimaryKeysOf[models.Order]()
	requireTrue(t, len(pks) == 1, "expected 1 PK for Order (auto-registered), got %d", len(pks))
	if pks[0]() != nil && pks[0]().Name() != "ID" {
		t.Fatalf("expected PK Name=ID, got %v", pks[0]().Name())
	}

	// Also Product: PK auto-registered. Register again to also set IsUnique,
	// confirm PrimaryKeysOf still returns ID as PK (unique flag does not
	// affect PK detection).
	dsl.RegisterAttributeMeta[models.Product](models.ProductSch.ID, dsl.AttributeMeta{
		IsPrimaryKey: true,
		IsUnique:     true,
	})
	pks2 := dsl.PrimaryKeysOf[models.Product]()
	requireTrue(t, len(pks2) >= 1, "expected at least 1 PK for Product, got %d", len(pks2))

	// OrderItem also auto-registered PK via init(). This is the new default
	// behaviour (首字段 ID/Id → auto PK), so confirm ≥ 1 PK is present.
	orderItemPKs := dsl.PrimaryKeysOf[models.OrderItem]()
	requireTrue(t, len(orderItemPKs) == 1,
		"expected 1 PK for OrderItem (init()-auto-registered ID PK), got %d", len(orderItemPKs))
}

func TestAttributeMeta_UniqueAttrsOf(t *testing.T) {
	// Seed Product with 2 unique attrs.
	dsl.RegisterAttributeMeta[models.Product](models.ProductSch.ID, dsl.AttributeMeta{
		IsPrimaryKey: true,
		IsUnique:     true,
	})
	dsl.RegisterAttributeMeta[models.Product](models.ProductSch.Name, dsl.AttributeMeta{
		IsUnique: true,
	})
	uniques := dsl.UniqueAttrsOf[models.Product]()
	requireTrue(t, len(uniques) >= 2, "expected at least 2 uniques for Product, got %d", len(uniques))

	// OrderItem only has ID auto-registered as PK (not UNIQUE).
	// UniqueAttrsOf therefore returns 0 for OrderItem in absence of any
	// explicit ddl:"unique" tag, which matches generator.md §1.2 defaults.
	none := dsl.UniqueAttrsOf[models.OrderItem]()
	requireTrue(t, len(none) == 0, "expected 0 unique for OrderItem (ID marked PK not Unique), got %d", len(none))
}
