package dsl_test

import (
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/stretchr/testify/suite"
)

type AttributeMetaSuite struct {
	suite.Suite
}

func TestAttributeMetaSuite(t *testing.T) {
	suite.Run(t, new(AttributeMetaSuite))
}

func requireTrue(t *testing.T, cond bool, msg string, args ...any) {
	t.Helper()
	if !cond {
		t.Fatalf(msg, args...)
	}
}

func (s *AttributeMetaSuite) TestAttributeMetaRegisterOf() {
	tests := []struct {
		name string
	}{
		{name: "register and lookup attribute meta"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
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
			requireTrue(s.T(), ok, "ProductSch.ID should hit")
			requireTrue(s.T(), meta.IsPrimaryKey, "expected PK=true")
			requireTrue(s.T(), meta.IsUnique, "expected Unique=true")

			nameMeta, ok := dsl.AttributeMetaOf[models.Product](models.ProductSch.Name)
			requireTrue(s.T(), ok, "ProductSch.Name should hit")
			requireTrue(s.T(), !nameMeta.IsPrimaryKey && nameMeta.IsUnique, "Name not PK but Unique")

			_, ok = dsl.AttributeMetaOf[models.Product](models.ProductSch.Price)
			requireTrue(s.T(), !ok, "Price should miss")

			// OrderSch.ID is registered by strsql_gen.go init() as PK (default rule).
			// So AttributeMetaOf MUST hit here; verify that the init()-registered value
			// carries IsPrimaryKey=true and does NOT leak IsUnique.
			orderIDMeta, ok := dsl.AttributeMetaOf[models.Order](models.OrderSch.ID)
			requireTrue(s.T(), ok, "OrderSch.ID should hit (auto-registered by gen init())")
			requireTrue(s.T(), orderIDMeta.IsPrimaryKey, "OrderSch.ID init()-registered IsPrimaryKey=true")
			requireTrue(s.T(), !orderIDMeta.IsUnique, "OrderSch.ID init()-registered has IsUnique=false")
		})
	}
}

func (s *AttributeMetaSuite) TestAttributeMetaPrimaryKeysOf() {
	tests := []struct {
		name string
	}{
		{name: "primary keys of auto-registered entities"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			// OrderSch.ID is registered as PK by init() of strsql_gen.go.
			// Verify PrimaryKeysOf sees it without any explicit Register call.
			pks := dsl.PrimaryKeysOf[models.Order]()
			requireTrue(s.T(), len(pks) == 1, "expected 1 PK for Order (auto-registered), got %d", len(pks))
			pk := pks[0]
			if pk() != nil {
				requireTrue(s.T(), pk().Name() == "ID", "expected PK Name=ID, got %v", pk().Name())
			}

			// Also Product: PK auto-registered. Register again to also set IsUnique,
			// confirm PrimaryKeysOf still returns ID as PK (unique flag does not
			// affect PK detection).
			dsl.RegisterAttributeMeta[models.Product](models.ProductSch.ID, dsl.AttributeMeta{
				IsPrimaryKey: true,
				IsUnique:     true,
			})
			pks2 := dsl.PrimaryKeysOf[models.Product]()
			requireTrue(s.T(), len(pks2) >= 1, "expected at least 1 PK for Product, got %d", len(pks2))

			// OrderItem also auto-registered PK via init(). This is the new default
			// behaviour (first field ID/Id → auto PK), so confirm ≥ 1 PK is present.
			orderItemPKs := dsl.PrimaryKeysOf[models.OrderItem]()
			requireTrue(s.T(), len(orderItemPKs) == 1,
				"expected 1 PK for OrderItem (init()-auto-registered ID PK), got %d", len(orderItemPKs))
		})
	}
}

func (s *AttributeMetaSuite) TestAttributeMetaUniqueAttrsOf() {
	tests := []struct {
		name string
	}{
		{name: "unique attributes of auto-registered entities"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			// Seed Product with 2 unique attrs.
			dsl.RegisterAttributeMeta[models.Product](models.ProductSch.ID, dsl.AttributeMeta{
				IsPrimaryKey: true,
				IsUnique:     true,
			})
			dsl.RegisterAttributeMeta[models.Product](models.ProductSch.Name, dsl.AttributeMeta{
				IsUnique: true,
			})
			uniques := dsl.UniqueAttrsOf[models.Product]()
			requireTrue(s.T(), len(uniques) >= 2, "expected at least 2 uniques for Product, got %d", len(uniques))

			// OrderItem only has ID auto-registered as PK (not UNIQUE).
			// UniqueAttrsOf therefore returns 0 for OrderItem in absence of any
			// explicit ddl:"unique" tag, which matches generator.md §1.2 defaults.
			none := dsl.UniqueAttrsOf[models.OrderItem]()
			requireTrue(s.T(), len(none) == 0, "expected 0 unique for OrderItem (ID marked PK not Unique), got %d", len(none))
		})
	}
}
