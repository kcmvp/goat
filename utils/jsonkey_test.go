package utils

import "testing"

func TestJSONKey_AbbreviationSnakeCase(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"CustomerID", "customer_id"},
		{"HTTPClientIP", "http_client_ip"},
		{"SKUCode", "sku_code"},
		{"UserUUIDHex", "user_uuid_hex"},
		{"HTTPStatusCode", "http_status_code"},
		{"OrderItemID", "order_item_id"},
		{"APITokenV2", "api_token_v2"},
		{"Status", "status"},
		{"CustomerName", "customer_name"},
	}
	for _, c := range cases {
		got := JSONKey(c.in)
		if got != c.want {
			t.Errorf("JSONKey(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestJSONKey_EmptyTrim(t *testing.T) {
	if JSONKey("") != "" {
		t.Errorf("JSONKey(empty) must be empty")
	}
	if JSONKey("   CustomerID   ") != "customer_id" {
		t.Errorf("JSONKey whitespace must be trimmed before snake")
	}
}
