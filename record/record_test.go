package record_test

import (
	"testing"
	"time"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/testdata/models"
)

func TestRecordFromAttrs_NoHardcodedNames(t *testing.T) {
	// Use generated Attribute handles directly (NO "customer_id" hardcoding)
	spec := record.New(
		models.OrderSch.ID,
		models.OrderSch.CustomerID,
		models.OrderSch.Status,
		models.OrderSch.IsPaid,
		models.OrderSch.CreatedAt,
	)

	// Keys derived from attribute Name()→snake_case automatically
	wantKeys := []string{"id", "customer_id", "status", "is_paid", "created_at"}
	got := spec.Keys()
	if len(got) != len(wantKeys) {
		t.Fatalf("expected %d keys, got %d: %v", len(wantKeys), len(got), got)
	}
	for i, k := range wantKeys {
		if got[i] != k {
			t.Errorf("keys[%d] = %q, want %q", i, got[i], k)
		}
	}

	// FieldSpec type info comes from generated handle: Order.ID = string PK
	custSpec, ok := spec.FieldSpec("CustomerID")
	if !ok {
		t.Fatal("missing CustomerID spec (should auto-resolve snake)")
	}
	if custSpec.Column() != "customer_id" {
		t.Errorf("CustomerID column = %q, want customer_id", custSpec.Column())
	}
	if custSpec.Kind() != record.KindString {
		t.Errorf("CustomerID kind = %v, want KindString (Order.CustomerID is string)", custSpec.Kind())
	}
	// ID -> string PK in Order entity
	idSpec, _ := spec.FieldSpec("id")
	if idSpec.Kind() != record.KindString {
		t.Errorf("ID kind = %v, want KindString (Order.ID is string PK)", idSpec.Kind())
	}
	// CreatedAt -> KindTime
	caSpec, _ := spec.FieldSpec("CreatedAt")
	if caSpec.Kind() != record.KindTime {
		t.Errorf("CreatedAt kind = %v, want KindTime", caSpec.Kind())
	}
	// IsPaid -> KindBool
	ipSpec, _ := spec.FieldSpec("is_paid")
	if ipSpec.Kind() != record.KindBool {
		t.Errorf("IsPaid kind = %v, want KindBool", ipSpec.Kind())
	}
}

func TestValueRecord_SetAndAccessors(t *testing.T) {
	spec := record.New(models.OrderSch.ID, models.OrderSch.CustomerID, models.OrderSch.CreatedAt)
	spec.Set(models.OrderSch.ID, int64(101))
	spec.Set(models.OrderSch.CustomerID, "C-202")
	now := time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)
	spec.Set("created_at", now)

	id, ok := spec.Int64("ID").Get()
	if !ok || id != 101 {
		t.Errorf("ID = %v ok=%v; want 101 true", id, ok)
	}
	cid, ok := spec.String("CustomerID").Get()
	if !ok || cid != "C-202" {
		t.Errorf("CustomerID = %v ok=%v; want C-202 true", cid, ok)
	}
	ca, ok := spec.Time("CreatedAt").Get()
	if !ok || !ca.Equal(now) {
		t.Errorf("CreatedAt = %v ok=%v; want %v true", ca, ok, now)
	}
	// Marshal JSON: snake keys preserved
	b, err := spec.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON err %v", err)
	}
	s := string(b)
	for _, k := range []string{`"id"`, `"customer_id"`, `"created_at"`} {
		if !contains(s, k) {
			t.Errorf("MarshalJSON missing key %s: %s", k, s)
		}
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// attributeToSelectCol extracts the SelectCol from Attribute for other tests if needed.
var _ dsl.SelectCol = models.OrderSch.ID
