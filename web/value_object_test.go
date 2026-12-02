package web

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/testdata/models"
)

type ValueObjectSuite struct {
	suite.Suite
}

func TestValueObjectSuite(t *testing.T) {
	suite.Run(t, new(ValueObjectSuite))
}

func (s *ValueObjectSuite) TestValueObjectNestedDotPathAndArray() {
	tests := []struct {
		name string
	}{
		{name: "nested dot paths and array indices resolve"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			inner := WithFields(ObjectField("Name", WithFields(Field[string]("First"))))
			sch := WithFields(
				ObjectField("User", inner),
				ArrayOfObjectField("Items", WithFields(Field[string]("Id"))),
			)

			res := sch.Validate(`{"user":{"name":{"first":"Bob"}},"items":[{"id":"a"},{"id":"b"}]}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()

			s.Require().Equal("Bob", vo.MustString("user.name.first"))
			s.Require().Equal("a", vo.MustString("items.0.id"))
			s.Require().Equal("b", vo.MustString("items.1.id"))

			v, ok := vo.Get("items")
			s.Require().True(ok, "Get(items) = missing, want present")
			arr, ok := v.([]any)
			s.Require().True(ok, "Get(items) = %#v, want a 2-element slice", v)
			s.Require().Len(arr, 2)
		})
	}
}

func (s *ValueObjectSuite) TestValueObjectTypeMismatchOptionAndMust() {
	tests := []struct {
		name string
	}{
		{name: "type mismatch and missing keys yield None, Must forms panic"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Name"))
			res := sch.Validate(`{"name":"x"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()

			// A stored string is not an int: the Option is None.
			s.Require().False(vo.Int("name").IsPresent(), "Int(name) = %v, want None", vo.Int("name"))
			// A missing key yields None for every accessor.
			s.Require().False(vo.String("missing").IsPresent(), "String(missing) = %v, want None", vo.String("missing"))

			assertPanics(s.T(), `no int value at "name"`, func() { vo.MustInt("name") })
			assertPanics(s.T(), `no string value at "missing"`, func() { vo.MustString("missing") })
		})
	}
}

func (s *ValueObjectSuite) TestValueObjectMarshalFlattensQualifiedName() {
	tests := []struct {
		name string
	}{
		{name: "marshal flattens the QualifiedName prefix"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Order](models.OrderSch.CustomerID)

			res := sch.Validate(`{"customer_id":"C-1"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()

			// AC-4 / FR-3.4: the QualifiedName "orders.CustomerID" is reachable ...
			s.Require().Equal("C-1", vo.MustString("orders.CustomerID"))

			b, err := json.Marshal(vo)
			s.Require().NoError(err)
			marshaled := string(b)
			// ... but the JSON output must be flat: no table-name prefix leaks into keys.
			s.Require().NotContains(marshaled, "orders.")
			s.Require().Contains(marshaled, `"customer_id":"C-1"`)
		})
	}
}

func (s *ValueObjectSuite) TestValueObjectToRecord() {
	tests := []struct {
		name string
		json string
	}{
		{name: "validated values materialize into a JSON-keyed record", json: `{"customer_id":"C-1"}`},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Order](models.OrderSch.CustomerID)
			res := sch.Validate(tt.json)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())

			rec := res.MustGet().ToRecord()
			s.Require().NotNil(rec)

			// Stored under the JSON key "customer_id"; the Go name still resolves.
			v, ok := rec.Any("CustomerID")
			s.Require().True(ok, "record missing CustomerID; keys=%v", rec.Keys())
			s.Assert().Equal("C-1", v)
		})
	}
}

func (s *ValueObjectSuite) TestValueObjectFieldsSorted() {
	tests := []struct {
		name string
		want []string
	}{
		{name: "fields are sorted", want: []string{"address.city", "name"}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(
				ObjectField("Address", WithFields(Field[string]("City"))),
				Field[string]("Name"),
			)
			res := sch.Validate(`{"address":{"city":"NYC"},"name":"n"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())

			fields := res.MustGet().fields()
			s.Require().Equal(tt.want, fields)
		})
	}
}
