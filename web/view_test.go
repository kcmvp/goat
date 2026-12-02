package web

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
)

func mustValidateError(t *testing.T, res interface {
	IsError() bool
	Error() error
}) *ValidationError {
	t.Helper()
	if !res.IsError() {
		t.Fatalf("expected a validation error, got none")
	}
	ve, ok := res.Error().(*ValidationError)
	if !ok {
		t.Fatalf("error type = %T, want *ValidationError", res.Error())
	}
	return ve
}

func assertPanics(t *testing.T, want string, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatalf("expected panic containing %q, got none", want)
		}
		if msg := fmt.Sprint(r); !strings.Contains(msg, want) {
			t.Fatalf("panic message %q does not contain %q", msg, want)
		}
	}()
	fn()
}

// useProvider installs a test-scoped ConstraintProvider and clears it afterwards.
// No other test in this package depends on the generated L1 defaults, so resetting
// to the NoOp provider keeps tests order-independent.
func useProvider(t *testing.T, p validator.ConstraintProvider) {
	t.Helper()
	validator.SetGlobalConstraintProvider(p)
	t.Cleanup(func() { validator.SetGlobalConstraintProvider(nil) })
}

type ViewSuite struct {
	suite.Suite
}

func TestViewSuite(t *testing.T) {
	suite.Run(t, new(ViewSuite))
}

func (s *ViewSuite) TestViewValidateInvalidJSON() {
	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{name: "malformed json is rejected", raw: `{"name":`, wantErr: true},
		{name: "well-formed json passes", raw: `{"name":"ok"}`, wantErr: false},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Name"))
			res := sch.Validate(tt.raw)
			if tt.wantErr {
				s.Require().True(res.IsError(), "invalid json: expected error")
				return
			}
			s.Require().False(res.IsError(), "valid json: unexpected error %v", res.Error())
		})
	}
}

func (s *ViewSuite) TestViewRequiredMissing() {
	tests := []struct {
		name        string
		raw         string
		wantMissing bool
		wantName    string
	}{
		{name: "missing required field is reported", raw: `{}`, wantMissing: true},
		{name: "present required field validates", raw: `{"name":"ok"}`, wantName: "ok"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Name"))
			if tt.wantMissing {
				ve := mustValidateError(s.T(), sch.Validate(tt.raw))
				msg := ve.Fields["name"]
				s.Require().NotNil(msg, "name error = %v, want required", msg)
				s.Require().Contains(msg.Error(), "is required but not found")
				return
			}
			res := sch.Validate(tt.raw)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			s.Require().Equal(tt.wantName, res.MustGet().MustString("name"))
		})
	}
}

func (s *ViewSuite) TestViewOptionalFieldMayBeMissing() {
	tests := []struct {
		name string
	}{
		{name: "optional field may be missing"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Name").Optional())
			res := sch.Validate(`{}`)
			s.Require().False(res.IsError(), "optional field missing: unexpected error %v", res.Error())
		})
	}
}

func (s *ViewSuite) TestViewURLParamFillsField() {
	tests := []struct {
		name     string
		raw      string
		url      map[string]string
		wantName string
	}{
		{name: "url parameter fills a declared field", raw: ``, url: map[string]string{"name": "from-url"}, wantName: "from-url"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Name"))
			res := sch.Validate(tt.raw, tt.url)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			s.Require().Equal(tt.wantName, res.MustGet().MustString("name"))
		})
	}
}

func (s *ViewSuite) TestViewEmbeddedObject() {
	tests := []struct {
		name string
	}{
		{name: "embedded object is validated under its prefixed path"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			inner := WithFields(Field[string]("City"))
			sch := WithFields(ObjectField("Address", inner), Field[string]("Name"))

			res := sch.Validate(`{"name":"n","address":{"city":"NYC"}}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			s.Require().Equal("NYC", res.MustGet().MustString("address.city"))

			// An unknown nested key is rejected under the prefixed request path. Key-level
			// conflicts fail fast, so this short-circuits before per-field checks.
			ve := mustValidateError(s.T(), sch.Validate(`{"name":"n","address":{"zip":"x"}}`))
			_, ok := ve.Fields["address.zip"]
			s.Require().True(ok, "errors = %v, want key address.zip", ve.Fields)

			// A missing required nested key is reported under the prefixed request path.
			ve = mustValidateError(s.T(), sch.Validate(`{"name":"n","address":{}}`))
			_, ok = ve.Fields["address.city"]
			s.Require().True(ok, "errors = %v, want key address.city (required)", ve.Fields)
		})
	}
}

func (s *ViewSuite) TestViewObjectArray() {
	tests := []struct {
		name string
	}{
		{name: "array of objects is decoded by index"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			item := WithFields(Field[string]("Id"), Field[int]("Qty"))
			sch := WithFields(ArrayOfObjectField("Items", item))

			res := sch.Validate(`{"items":[{"id":"a","qty":1},{"id":"b","qty":2}]}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()
			s.Require().Equal("a", vo.MustString("items.0.id"))
			s.Require().Equal(2, vo.MustInt("items.1.qty"))

			ve := mustValidateError(s.T(), sch.Validate(`{"items":[{"id":"a"}]}`))
			_, ok := ve.Fields["items[0].qty"]
			s.Require().True(ok, "errors = %v, want key items[0].qty", ve.Fields)
		})
	}
}

func (s *ViewSuite) TestViewPrimitiveArray() {
	tests := []struct {
		name string
	}{
		{name: "primitive array is decoded and validated per element"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(ArrayField[int]("Nums"))

			res := sch.Validate(`{"nums":[1,2,3]}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			got := res.MustGet().MustIntArray("nums")
			s.Require().Len(got, 3)
			s.Require().Equal(1, got[0])
			s.Require().Equal(3, got[2])

			ve := mustValidateError(s.T(), sch.Validate(`{"nums":[1,"x"]}`))
			_, ok := ve.Fields["nums[1]"]
			s.Require().True(ok, "errors = %v, want key nums[1]", ve.Fields)

			ve = mustValidateError(s.T(), sch.Validate(`{"nums":"nope"}`))
			_, ok = ve.Fields["nums"]
			s.Require().True(ok, "errors = %v, want key nums", ve.Fields)
		})
	}
}

func (s *ViewSuite) TestViewJSONURLDuplicate() {
	tests := []struct {
		name string
	}{
		{name: "a key present in both json and url is rejected"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Name"))
			res := sch.Validate(`{"name":"x"}`, map[string]string{"name": "y"})
			s.Require().True(res.IsError(), "duplicate key: expected error")
		})
	}
}

func (s *ViewSuite) TestViewAllowUnknownFields() {
	tests := []struct {
		name string
	}{
		{name: "strict by default and relaxed on a copy"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Order](models.OrderSch.CustomerID)

			ve := mustValidateError(s.T(), sch.Validate(`{"customer_id":"x","extra":1}`))
			_, ok := ve.Fields["extra"]
			s.Require().True(ok, "errors = %v, want unknown json field extra", ve.Fields)

			ve = mustValidateError(s.T(), sch.Validate(`{"customer_id":"x"}`, map[string]string{"extra": "1"}))
			_, ok = ve.Fields["extra"]
			s.Require().True(ok, "errors = %v, want unknown url parameter extra", ve.Fields)

			relaxed := sch.AllowUnknownFields()
			res := relaxed.Validate(`{"customer_id":"x","extra":1}`)
			s.Require().False(res.IsError(), "relaxed json: unexpected error %v", res.Error())

			res = relaxed.Validate(`{"customer_id":"x"}`, map[string]string{"extra": "1"})
			s.Require().False(res.IsError(), "relaxed url: unexpected error %v", res.Error())
			s.Require().Equal("1", res.MustGet().MustString("extra"))

			// The original view must stay strict (immutable).
			s.Require().False(sch.allowUnknownFields, "original view mutated by AllowUnknownFields")
		})
	}
}

func (s *ViewSuite) TestViewAllowUnknownFieldsPropagatesToNested() {
	tests := []struct {
		name string
	}{
		{name: "outer AllowUnknownFields also relaxes embedded objects and object arrays"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			obj := ViewFor[models.Order](models.OrderSch.CustomerID).
				Extend(WithFields(ObjectField("Address", WithFields(Field[string]("City")))))

			// Strict: the nested unknown key is rejected under the prefixed request path.
			ve := mustValidateError(s.T(), obj.Validate(`{"customer_id":"x","address":{"city":"NYC","zip":"z"}}`))
			_, ok := ve.Fields["address.zip"]
			s.Require().True(ok, "strict errors = %v, want address.zip", ve.Fields)

			// Relaxed: the outer policy propagates into the embedded object.
			res := obj.AllowUnknownFields().Validate(`{"customer_id":"x","address":{"city":"NYC","zip":"z"}}`)
			s.Require().False(res.IsError(), "relaxed errors = %v", res.Error())
			s.Require().Equal("NYC", res.MustGet().MustString("address.city"))

			arr := ViewFor[models.Order](models.OrderSch.CustomerID).
				Extend(WithFields(ArrayOfObjectField("Items", WithFields(Field[string]("Id")))))

			ve = mustValidateError(s.T(), arr.Validate(`{"customer_id":"x","items":[{"id":"a","extra":1}]}`))
			_, ok = ve.Fields["items[0].extra"]
			s.Require().True(ok, "strict errors = %v, want items[0].extra", ve.Fields)

			res = arr.AllowUnknownFields().Validate(`{"customer_id":"x","items":[{"id":"a","extra":1}]}`)
			s.Require().False(res.IsError(), "relaxed errors = %v", res.Error())
		})
	}
}

func (s *ViewSuite) TestViewDuplicateJSONKey() {
	tests := []struct {
		name string
	}{
		{name: "a key repeated inside the json body is rejected"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Name"))
			ve := mustValidateError(s.T(), sch.Validate(`{"name":"a","name":"b"}`))
			msg, ok := ve.Fields["name"]
			s.Require().True(ok, "errors = %v, want duplicate key name", ve.Fields)
			s.Require().Contains(msg.Error(), "duplicate json field")
		})
	}
}

func (s *ViewSuite) TestViewAggregatesAllValidatorErrors() {
	tests := []struct {
		name string
	}{
		{name: "every validator error of a single field is kept"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Code", validator.MinLength(5), validator.Email()))
			ve := mustValidateError(s.T(), sch.Validate(`{"code":"abc"}`))
			msg, ok := ve.Fields["code"]
			s.Require().True(ok, "errors = %v, want key code", ve.Fields)
			s.Require().Contains(msg.Error(), "min_length")
			s.Require().Contains(msg.Error(), "email")
		})
	}
}

func (s *ViewSuite) TestViewURLParamOnEmbeddedRejected() {
	tests := []struct {
		name string
	}{
		{name: "url parameter mapped to an embedded field is rejected"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(ObjectField("Address", WithFields(Field[string]("City"))))
			ve := mustValidateError(s.T(), sch.Validate(``, map[string]string{"address": "x"}))
			_, ok := ve.Fields["address"]
			s.Require().True(ok, "errors = %v, want key address", ve.Fields)
		})
	}
}

func (s *ViewSuite) TestViewValidatorErrorIsTraceable() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true, MaxLength: 5},
	})

	tests := []struct {
		name string
	}{
		{name: "validator errors are traceable to their validator name"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Order](models.OrderSch.CustomerID)

			ve := mustValidateError(s.T(), sch.Validate(`{"customer_id":"longstring"}`))
			msg := ve.Fields["customer_id"]
			s.Require().NotNil(msg, "errors = %v, want key customer_id", ve.Fields)
			s.Require().Contains(msg.Error(), "(validator=max_length)")

			res := sch.Validate(`{"customer_id":"ok"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()
			// AC-4: the ValueObject is reachable through its QualifiedName.
			s.Require().Equal("ok", vo.MustString("orders.CustomerID"))
		})
	}
}

func (s *ViewSuite) TestWithFieldsDuplicateNamePanics() {
	tests := []struct {
		name string
		fn   func()
	}{
		{name: "duplicate field name panics", fn: func() {
			WithFields(Field[string]("Name"), Field[string]("Name"))
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), "duplicate field name", tt.fn)
		})
	}
}

func (s *ViewSuite) TestWithFieldsRejectsEntityFieldPanics() {
	tests := []struct {
		name string
		fn   func()
	}{
		{name: "entity-backed field panics", fn: func() {
			WithFields(AttrField[models.Order, string](models.OrderSch.CustomerID))
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), "backed by an entity", tt.fn)
		})
	}
}

func (s *ViewSuite) TestViewExtend() {
	tests := []struct {
		name string
	}{
		{name: "Extend adds view-only fields to an entity view and rejects duplicates"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := ViewFor[models.Order](models.OrderSch.ID)
			b := WithFields(Field[string]("Trace"))
			ext := a.Extend(b)

			res := ext.Validate(`{"id":"ORD-1","trace":"t"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()
			s.Require().Equal("ORD-1", vo.MustString("id"))
			s.Require().Equal("t", vo.MustString("trace"))

			assertPanics(s.T(), "duplicate field name", func() {
				a.Extend(WithFields(Field[string]("ID")))
			})
		})
	}
}

// viewForUnsupported carries a pointer field so ViewFor must reject it.
type viewForUnsupported struct {
	Ref *string `db:"ref"`
}

func (viewForUnsupported) TableName() string { return "view_for_unsupported" }

var _ = meta.Of[viewForUnsupported]("Ref", "ref", reflect.TypeOf((*string)(nil)))

func (s *ViewSuite) TestViewForFieldCountMatchesAttrs() {
	tests := []struct {
		name string
	}{
		{name: "ViewFor registers one field per generated attribute"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			attrs, ok := meta.AttrsOf[models.Order]()
			s.Require().True(ok, "no attributes registered for models.Order")
			sch := ViewFor[models.Order]()
			s.Require().Equal(len(attrs), len(sch.fieldList()))
		})
	}
}

func (s *ViewSuite) TestViewMixDerivedKey() {
	tests := []struct {
		name    string
		build   func() *View
		wantKey string
		array   bool
	}{
		{
			name:    "object mix uses snake_case(TypeName)",
			build:   func() *View { return ViewFor[models.Order]().Mix(ViewFor[models.OrderItem]()) },
			wantKey: "order_item",
		},
		{
			name:    "array mix appends s to snake_case(TypeName)",
			build:   func() *View { return ViewFor[models.Order]().Mix(ViewFor[models.OrderItem]().AsArray()) },
			wantKey: "order_items",
			array:   true,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			var mixed *field[string]
			for _, f := range tt.build().fieldList() {
				if f.JSONKey() == tt.wantKey {
					var ok bool
					mixed, ok = f.(*field[string])
					s.Require().True(ok, "mixed field %q is %T", tt.wantKey, f)
				}
			}
			s.Require().NotNil(mixed, "mixed field %q not found", tt.wantKey)
			s.Require().Equal(tt.array, mixed.IsArray())
			s.Require().True(mixed.IsObject())
		})
	}
}

func (s *ViewSuite) TestViewMixArrayValidatesElements() {
	tests := []struct {
		name string
	}{
		{name: "a mixed array view validates its elements"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			order := ViewFor[models.Order]().Mix(ViewFor[models.OrderItem]().AsArray())
			body := `{"id":"ORD-1","customer_id":"C-1","status":1,"is_paid":true,` +
				`"created_at":"2026-01-02T15:04:05Z",` +
				`"order_items":[{"id":1,"order_id":"ORD-1","product_id":"P-1","quantity":2,"unit_price":9.5}]}`
			res := order.Validate(body)
			s.Require().False(res.IsError(), "mixed array view rejected a valid body: %v", res.Error())
		})
	}
}

func (s *ViewSuite) TestViewForOptional() {
	tests := []struct {
		name string
	}{
		{name: "all-optional whitelist accepts an empty body"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Product](
				Optional[models.Product](models.ProductSch.ID),
				Optional[models.Product](models.ProductSch.Name),
				Optional[models.Product](models.ProductSch.Price),
				Optional[models.Product](models.ProductSch.Stock),
			)
			res := sch.Validate(`{}`)
			s.Require().False(res.IsError(), "all-optional view rejected missing fields: %v", res.Error())
		})
	}
}

func (s *ViewSuite) TestViewForRequired() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Product|Name": {Required: false},
	})

	tests := []struct {
		name string
	}{
		{name: "Required forces a whitelisted field to be required"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Product](Required[models.Product](models.ProductSch.Name))
			ve := mustValidateError(s.T(), sch.Validate(`{}`))
			_, ok := ve.Fields["name"]
			s.Require().True(ok, "errors = %v, want name (required)", ve.Fields)
		})
	}
}

func (s *ViewSuite) TestViewForWithValidators() {
	tests := []struct {
		name string
	}{
		{name: "WithValidators adds an explicit validator to a whitelisted field"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Product](WithValidators[models.Product, string](models.ProductSch.Name, validator.Email()))

			ve := mustValidateError(s.T(), sch.Validate(`{"name":"nope"}`))
			msg := ve.Fields["name"]
			s.Require().NotNil(msg, "name error = %v, want not valid email", msg)
			s.Require().Contains(msg.Error(), "not valid email")
		})
	}
}

func (s *ViewSuite) TestViewForEraseInherited() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Product|Name": {Required: true, MaxLength: 3},
	})

	tests := []struct {
		name string
	}{
		{name: "EraseInherited drops the L1 constraints of one attr but keeps explicit L2"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			strict := ViewFor[models.Product]()
			ve := mustValidateError(s.T(), strict.Validate(`{"id":"x","name":"toolong","price":1.5,"stock":3}`))
			_, ok := ve.Fields["name"]
			s.Require().True(ok, "strict errors = %v, want name (max_length)", ve.Fields)

			erased := ViewFor[models.Product](EraseInherited[models.Product](models.ProductSch.Name))
			res := erased.Validate(`{"name":"toolong"}`)
			s.Require().False(res.IsError(), "erased validators still rejected name: %v", res.Error())

			// Only L1 is dropped: an explicit L2 validator still applies.
			withL2 := ViewFor[models.Product](
				WithValidators[models.Product, string](
					EraseInherited[models.Product](models.ProductSch.Name),
					validator.Email(),
				),
			)
			ve2 := mustValidateError(s.T(), withL2.Validate(`{"name":"toolong"}`))
			s.Require().Contains(ve2.Fields["name"].Error(), "not valid email")
		})
	}
}

func (s *ViewSuite) TestViewForEraseInheritedByName() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Product|Name": {MaxLength: 3, Precision: 4, Scale: 2},
	})

	tests := []struct {
		name string
	}{
		{name: "erasing only the inherited max_length keeps the inherited decimal constraint"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			v := ViewFor[models.Product](
				EraseInherited[models.Product](models.ProductSch.Name, validator.MaxLength(0)),
			)
			// max_length is gone, but decimal_string still rejects too many integer digits.
			ve := mustValidateError(s.T(), v.Validate(`{"name":"12345.6"}`))
			s.Require().Contains(ve.Fields["name"].Error(), "decimal")

			// A short value with a valid scale passes now that max_length is erased.
			res := v.Validate(`{"name":"1.23"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
		})
	}
}

func (s *ViewSuite) TestViewForUnsupportedTypePanics() {
	tests := []struct {
		name string
		fn   func()
	}{
		{name: "ViewFor rejects an unsupported attribute type", fn: func() {
			ViewFor[viewForUnsupported]()
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), "unsupported type", tt.fn)
		})
	}
}

func (s *ViewSuite) TestValidateRequestSuccess() {
	tests := []struct {
		name string
		get  func(ValueObject) any
		want any
	}{
		{name: "id is decoded from url parameters", get: func(vo ValueObject) any { return vo.MustString("id") }, want: "x"},
		{name: "price is decoded from url parameters", get: func(vo ValueObject) any { return vo.MustFloat64("price") }, want: 1.5},
		{name: "stock is decoded from url parameters", get: func(vo ValueObject) any { return vo.MustInt("stock") }, want: 3},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			vo, err := ValidateRequest[models.Product]("", map[string]string{
				"id": "x", "name": "n", "price": "1.5", "stock": "3",
			})
			s.Require().NoError(err)
			s.Require().Equal(tt.want, tt.get(vo))
		})
	}
}

func (s *ViewSuite) TestValidateRequestMissingRequiredIsValidationError() {
	tests := []struct {
		name string
	}{
		{name: "missing required field yields a *ValidationError"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, err := ValidateRequest[models.Product](`{"id":"x"}`, nil)
			s.Require().Error(err)
			var ve *ValidationError
			s.Require().ErrorAs(err, &ve)
			_, ok := ve.Fields["name"]
			s.Require().True(ok, "fields = %v, want name (required)", ve.Fields)
		})
	}
}

func (s *ViewSuite) TestValidateRequestMalformedJSONIsValidationError() {
	tests := []struct {
		name string
	}{
		{name: "malformed json yields a *ValidationError under the body key"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, err := ValidateRequest[models.Product](`{"id":`, nil)
			var ve *ValidationError
			s.Require().ErrorAs(err, &ve)
			_, ok := ve.Fields[bodyErrorKey]
			s.Require().True(ok, "fields = %v, want body key %q", ve.Fields, bodyErrorKey)
		})
	}
}

// TestWebPackageIsFrameworkAgnostic locks the "no HTTP framework" rule (Task 4B.2 TR)
// and the "web is SQL-agnostic" rule (web must not import dsl/sqlx/database/sql) by
// scanning every source file of the web package for those imports.
func (s *ViewSuite) TestWebPackageIsFrameworkAgnostic() {
	const self = "view_test.go" // holds the forbidden literals, so skip it
	forbidden := []string{
		`"net/http"`,
		"gin-gonic",
		`"github.com/kcmvp/goat/dsl"`,
		`"github.com/kcmvp/goat/sqlx"`,
		`"database/sql"`,
	}
	tests := []struct {
		name string
	}{
		{name: "web package stays framework- and SQL-agnostic"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			files, err := filepath.Glob("*.go")
			s.Require().NoError(err)
			s.Require().NotEmpty(files, "no go source files found in web package")
			for _, f := range files {
				if filepath.Base(f) == self {
					continue
				}
				b, err := os.ReadFile(f)
				s.Require().NoError(err)
				src := string(b)
				for _, bad := range forbidden {
					if strings.Contains(src, bad) {
						s.Failf("web must stay framework- and SQL-agnostic", "%s contains %s", f, bad)
					}
				}
			}
		})
	}
}

func (s *ViewSuite) TestValidationErrorAddKeepsFirstError() {
	tests := []struct {
		name string
	}{
		{name: "add keeps the first error and ignores nils"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			e := newValidationError()
			first := errors.New("first")
			second := errors.New("second")

			e.add("orders.customer_id", first)
			e.add("orders.customer_id", second)
			e.add("orders.id", nil) // nil errors are ignored

			s.Require().Len(e.Fields, 1)
			s.Require().Equal(first, e.Fields["orders.customer_id"])
		})
	}
}

func (s *ViewSuite) TestValidationErrorSortedOutput() {
	tests := []struct {
		name string
		want string
	}{
		{
			name: "fields are rendered in ascending key order",
			want: "validation failed: items.0.quantity: bad quantity; orders.customer_id: bad customer; orders.status: bad status",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			e := newValidationError()
			e.add("orders.status", errors.New("bad status"))
			e.add("orders.customer_id", errors.New("bad customer"))
			e.add("items.0.quantity", errors.New("bad quantity"))

			s.Require().Equal(tt.want, e.Error())
		})
	}
}

func (s *ViewSuite) TestValidationErrorEmptyOutput() {
	tests := []struct {
		name string
	}{
		{name: "empty and nil ValidationError render the same message"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			e := newValidationError()
			s.Require().Equal("validation failed", e.Error())
			var nilErr *ValidationError
			s.Require().Equal("validation failed", nilErr.Error())
		})
	}
}

type FieldSuite struct {
	suite.Suite
}

func TestFieldSuite(t *testing.T) {
	suite.Run(t, new(FieldSuite))
}

func (s *FieldSuite) TestAttrFieldQualifiedNameAndJSONKey() {
	// Requiredness is driven entirely by the ConstraintProvider (the DDL source); install
	// one explicitly so the assertion does not depend on test order.
	useProvider(s.T(), validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true},
	})

	tests := []struct {
		name          string
		field         *field[string]
		wantName      string
		wantQualified string
		wantJSONKey   string
		wantRequired  bool
	}{
		{
			name:          "generated order customer id attribute",
			field:         AttrField[models.Order, string](models.OrderSch.CustomerID),
			wantName:      "CustomerID",
			wantQualified: "orders.CustomerID",
			wantJSONKey:   "customer_id",
			wantRequired:  true,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.wantName, tt.field.Name())
			s.Require().Equal(tt.wantQualified, tt.field.QualifiedName())
			s.Require().Equal(tt.wantJSONKey, tt.field.JSONKey())
			// With the provider reporting the column NOT NULL, the entity field is required.
			s.Require().Equal(tt.wantRequired, tt.field.IsRequired())
		})
	}
}

func (s *FieldSuite) TestAttrFieldTypeMismatchPanics() {
	tests := []struct {
		name string
		fn   func()
	}{
		{name: "int attribute on a string field panics", fn: func() {
			AttrField[models.Order, int](models.OrderSch.CustomerID)
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), "type mismatch", tt.fn)
		})
	}
}

func (s *FieldSuite) TestFieldRejectsIllegalName() {
	tests := []struct {
		name  string
		input string
	}{
		{name: "dot is illegal", input: "customer.id"},
		{name: "hash is illegal", input: "customer#id"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), "must not contain '.' or '#'", func() {
				Field[string](tt.input)
			})
		})
	}
}

func (s *FieldSuite) TestAttrFieldL1MaxLengthInjected() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true, MaxLength: 5},
	})

	f := AttrField[models.Order, string](models.OrderSch.CustomerID)
	s.Require().Equal([]string{"max_length"}, f.ValidatorNames())

	tests := []struct {
		name       string
		value      string
		wantErrs   int
		wantErrMsg string
	}{
		{
			name:       "value longer than max length is rejected",
			value:      "longstring",
			wantErrs:   1,
			wantErrMsg: "length must be at most 5",
		},
		{
			name:     "value within max length passes",
			value:    "ok",
			wantErrs: 0,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			errs := f.validate(tt.value)
			s.Require().Len(errs, tt.wantErrs)
			if tt.wantErrMsg != "" {
				s.Require().Contains(errs[0].Error(), tt.wantErrMsg)
			}
		})
	}
}

func (s *FieldSuite) TestAttrFieldDuplicateValidatorNamePanics() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true, MaxLength: 5},
	})

	tests := []struct {
		name string
		want string
		fn   func()
	}{
		{
			name: "L1 and L2 duplicate max_length panics",
			want: "duplicate validator name max_length on field CustomerID",
			fn: func() {
				AttrField[models.Order, string](models.OrderSch.CustomerID, validator.MaxLength(10))
			},
		},
		{
			name: "duplicate max_length tells the caller how to erase the inherited layer",
			want: "call EraseInherited() to drop the constraints inherited from the model",
			fn: func() {
				AttrField[models.Order, string](models.OrderSch.CustomerID, validator.MaxLength(10))
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), tt.want, tt.fn)
		})
	}
}

func (s *FieldSuite) TestAttrFieldL2DuplicatePanics() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true},
	})

	tests := []struct {
		name string
		fn   func()
	}{
		{name: "two email validators panic", fn: func() {
			AttrField[models.Order, string](models.OrderSch.CustomerID, validator.Email(), validator.Email())
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), "duplicate validator name email on field CustomerID", tt.fn)
		})
	}
}

func (s *FieldSuite) TestAttrFieldOptionalOverridesL1Required() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true},
	})

	tests := []struct {
		name string
	}{
		{name: "Optional overrides L1 required without mutating the original"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			l1 := AttrField[models.Order, string](models.OrderSch.CustomerID)
			s.Require().True(l1.IsRequired(), "L1 IsRequired = false, want true")

			overridden := l1.Optional()
			s.Require().False(overridden.IsRequired(), "Optional() IsRequired = true, want false")
			// C-7-4: the original object must not be mutated.
			s.Require().True(l1.IsRequired(), "original IsRequired = false after Optional(), want true (immutable)")
		})
	}
}

func (s *FieldSuite) TestAttrFieldRequiredOverridesL1Optional() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Order|CustomerID": {Required: false},
	})

	tests := []struct {
		name string
	}{
		{name: "Required overrides L1 optional without mutating the original"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			l1 := AttrField[models.Order, string](models.OrderSch.CustomerID)
			s.Require().False(l1.IsRequired(), "L1 IsRequired = true, want false")

			overridden := l1.Required()
			s.Require().True(overridden.IsRequired(), "Required() IsRequired = false, want true")
			s.Require().False(l1.IsRequired(), "original IsRequired = true after Required(), want false (immutable)")
		})
	}
}

func (s *FieldSuite) TestFieldEraseInheritedIsImmutable() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Product|Name": {MaxLength: 5},
	})

	tests := []struct {
		name string
	}{
		{name: "EraseInherited drops only the L1 layer, without mutating the source"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := AttrField[models.Product, string](models.ProductSch.Name, validator.Email())
			s.Require().Equal([]string{"max_length", "email"}, a.ValidatorNames())

			b := a.EraseInherited()
			// The inherited max_length is gone; the explicit email stays.
			s.Require().Equal([]string{"email"}, b.ValidatorNames())
			// C-7-4: the source field keeps its inherited validator untouched.
			s.Require().Equal([]string{"max_length", "email"}, a.ValidatorNames())

			// With the inherited layer erased, its name can be re-declared freely.
			c := a.EraseInherited().WithValidatorsOf(validator.MaxLength(50))
			s.Require().Equal([]string{"email", "max_length"}, c.ValidatorNames())
		})
	}
}

func (s *FieldSuite) TestFieldEraseInheritedClearsWholeLayerThenAdds() {
	useProvider(s.T(), validator.MapConstraintProvider{
		// Two inherited validators at once: max_length and decimal_string.
		"Product|Name": {MaxLength: 5, Precision: 4, Scale: 2},
	})

	tests := []struct {
		name string
	}{
		{name: "EraseInherited clears every inherited validator, freeing the field for new ones"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := AttrField[models.Product, string](models.ProductSch.Name)
			s.Require().Equal([]string{"max_length", "decimal_string"}, a.ValidatorNames())

			// The whole L1 layer goes in one call, leaving the field with no validator.
			b := a.EraseInherited()
			s.Require().Empty(b.ValidatorNames())

			// With L1 gone, brand-new validators can be attached; none of the old ones remain.
			c := b.WithValidatorsOf(validator.UUID(), validator.MinLength(3))
			s.Require().Equal([]string{"uuid", "min_length"}, c.ValidatorNames())
		})
	}
}

func (s *FieldSuite) TestFieldEraseInheritedTargetsByName() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Product|Name": {MaxLength: 5, Precision: 4, Scale: 2},
	})

	tests := []struct {
		name  string
		erase []validator.Validator[string]
		want  []string
	}{
		{
			name:  "erasing one inherited validator keeps the rest",
			erase: []validator.Validator[string]{validator.MaxLength(0)},
			want:  []string{"decimal_string"},
		},
		{
			name:  "erasing every inherited validator by name leaves none",
			erase: []validator.Validator[string]{validator.MaxLength(0), validator.DecimalString(0, 0)},
			want:  []string{},
		},
		{
			name:  "erasing a validator that was never inherited is a no-op",
			erase: []validator.Validator[string]{validator.UUID()},
			want:  []string{"max_length", "decimal_string"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := AttrField[models.Product, string](models.ProductSch.Name)
			s.Require().Equal([]string{"max_length", "decimal_string"}, a.ValidatorNames())

			b := a.EraseInherited(tt.erase...)
			s.Require().Equal(tt.want, b.ValidatorNames())
			// C-7-4: the source field is never mutated.
			s.Require().Equal([]string{"max_length", "decimal_string"}, a.ValidatorNames())
		})
	}
}

func (s *FieldSuite) TestEraseInheritedRejectsNamelessTarget() {
	tests := []struct {
		name string
		fn   func()
	}{
		{name: "a target without a validator name panics", fn: func() {
			EraseInherited[models.Product](models.ProductSch.Name, 42)
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), "has no validator name to erase", tt.fn)
		})
	}
}

func (s *FieldSuite) TestFieldEraseInheritedIsNoopForViewOnlyField() {
	tests := []struct {
		name string
	}{
		{name: "a view-only field inherits nothing, so EraseInherited is a no-op"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := Field[string]("Nick", validator.MinLength(2))
			s.Require().Equal([]string{"min_length"}, a.EraseInherited().ValidatorNames())
		})
	}
}

func (s *FieldSuite) TestAttrFieldInheritedMaxLengthOnNonStringPanics() {
	useProvider(s.T(), validator.MapConstraintProvider{
		"Order|Status": {MaxLength: 10},
	})

	tests := []struct {
		name string
		fn   func()
	}{
		{name: "max_length declared for an int field panics", fn: func() {
			AttrField[models.Order, int](models.OrderSch.Status)
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assertPanics(s.T(), "does not match field type", tt.fn)
		})
	}
}

func (s *FieldSuite) TestInheritedValidatorsBindsByFieldType() {
	tests := []struct {
		name    string
		fc      validator.FieldConstraints
		typ     string
		wantErr string
		checked bool
	}{
		{name: "no constraint yields no validator"},
		{name: "string decimal", fc: validator.FieldConstraints{Precision: 6, Scale: 2}, typ: "string", checked: true},
		{name: "float32 decimal", fc: validator.FieldConstraints{Precision: 6, Scale: 2}, typ: "float32", checked: true},
		{name: "float64 decimal", fc: validator.FieldConstraints{Precision: 6, Scale: 2}, typ: "float64", checked: true},
		{name: "unsupported decimal field panics", fc: validator.FieldConstraints{Precision: 6, Scale: 2}, typ: "int", wantErr: "unsupported field type"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			switch tt.typ {
			case "string":
				vs := inheritedValidators[string](tt.fc)
				s.Require().Len(vs, 1)
				s.Require().Equal("decimal_string", vs[0].Name())
				s.Require().NoError(vs[0].Validate("1234.56"))
				s.Require().Error(vs[0].Validate("123456.7"))
			case "float32":
				vs := inheritedValidators[float32](tt.fc)
				s.Require().Len(vs, 1)
				s.Require().Equal("decimal", vs[0].Name())
				s.Require().NoError(vs[0].Validate(float32(123.45)))
				s.Require().Error(vs[0].Validate(float32(12345.0)))
			case "float64":
				vs := inheritedValidators[float64](tt.fc)
				s.Require().Len(vs, 1)
				s.Require().Equal("decimal", vs[0].Name())
				s.Require().NoError(vs[0].Validate(1234.56))
				s.Require().Error(vs[0].Validate(123456.7))
			case "int":
				assertPanics(s.T(), tt.wantErr, func() {
					inheritedValidators[int](tt.fc)
				})
			default:
				s.Require().Empty(inheritedValidators[string](tt.fc))
				s.Require().Empty(inheritedValidators[int](tt.fc))
			}
			_ = tt.checked
		})
	}
}

func (s *FieldSuite) TestToValidatorsVariants() {
	tests := []struct {
		name string
		vfs  []any
		want []string
	}{
		{name: "named validator keeps its name", vfs: []any{validator.Email()}, want: []string{"email"}},
		{name: "anonymous ValidateFunc has no name", vfs: []any{validator.ValidateFunc[string](func(string) error { return nil })}, want: []string{""}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := toValidators[string](tt.vfs...)
			s.Require().Len(got, 1)
			s.Require().Equal(tt.want[0], got[0].Name())
		})
	}

	s.Run("unsupported validator panics", func() {
		assertPanics(s.T(), "unsupported validator", func() {
			toValidators[string]("not-a-validator")
		})
	})
}

func (s *FieldSuite) TestFieldWithValidatorsOfDedupPanics() {
	tests := []struct {
		name string
	}{
		{name: "WithValidatorsOf rejects a duplicate validator name"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := Field[string]("Nick", validator.MaxLength(10))
			assertPanics(s.T(), "duplicate validator name max_length on field Nick", func() {
				a.WithValidatorsOf(validator.MaxLength(50))
			})
		})
	}
}

func (s *FieldSuite) TestFieldArrayMarkingIsImmutable() {
	tests := []struct {
		name string
	}{
		{name: "AsArray marks a copy and leaves the source untouched"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := Field[string]("Tags")
			s.Require().False(a.IsArray(), "IsArray = true, want false")
			arr := a.AsArray()
			s.Require().True(arr.IsArray(), "AsArray().IsArray = false, want true")
			s.Require().False(a.IsArray(), "source IsArray = true after AsArray(), want false (immutable)")
		})
	}
}

func (s *FieldSuite) TestAttrFieldRejectsNonEntityAttributes() {
	tests := []struct {
		name          string
		field         *field[string]
		wantJSONKey   string
		wantQualified string
	}{
		{
			name:          "pure view field derives its keys from the provided name only",
			field:         Field[string]("CustomerID"),
			wantJSONKey:   "customer_id",
			wantQualified: "CustomerID",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().Equal(tt.wantJSONKey, tt.field.JSONKey())
			s.Require().Equal(tt.wantQualified, tt.field.QualifiedName())
		})
	}
}
