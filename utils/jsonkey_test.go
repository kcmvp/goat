package utils

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type JSONKeySuite struct {
	suite.Suite
}

func TestJSONKeySuite(t *testing.T) {
	suite.Run(t, new(JSONKeySuite))
}

func (s *JSONKeySuite) TestJSONKeyAbbreviationSnakeCase() {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "CustomerID", in: "CustomerID", want: "customer_id"},
		{name: "HTTPClientIP", in: "HTTPClientIP", want: "http_client_ip"},
		{name: "SKUCode", in: "SKUCode", want: "sku_code"},
		{name: "UserUUIDHex", in: "UserUUIDHex", want: "user_uuid_hex"},
		{name: "HTTPStatusCode", in: "HTTPStatusCode", want: "http_status_code"},
		{name: "OrderItemID", in: "OrderItemID", want: "order_item_id"},
		{name: "APITokenV2", in: "APITokenV2", want: "api_token_v2"},
		{name: "Status", in: "Status", want: "status"},
		{name: "CustomerName", in: "CustomerName", want: "customer_name"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Equal(tt.want, JSONKey(tt.in))
		})
	}
}

func (s *JSONKeySuite) TestJSONKeyEmptyTrim() {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "whitespace trimmed", in: "   CustomerID   ", want: "customer_id"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Equal(tt.want, JSONKey(tt.in))
		})
	}
}
