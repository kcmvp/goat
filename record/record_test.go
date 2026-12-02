package record_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/testdata/models"
)

type RecordSuite struct {
	suite.Suite
}

func TestRecordSuite(t *testing.T) {
	suite.Run(t, new(RecordSuite))
}

func (s *RecordSuite) TestRecordFromAttrsNoHardcodedNames() {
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
	s.Require().Len(got, len(wantKeys), "expected %d keys, got %d: %v", len(wantKeys), len(got), got)
	s.Assert().Equal(wantKeys, got)

	// FieldSpec type info comes from generated handle: CustomerID column resolved to snake_case
	custSpec, ok := spec.FieldSpec("CustomerID")
	s.Require().True(ok, "missing CustomerID spec (should auto-resolve snake)")
	s.Assert().Equal("customer_id", custSpec.Column(), "CustomerID column mismatch")

	tests := []struct {
		name string
		key  string
		want record.FieldKind
	}{
		{name: "CustomerID is KindString", key: "CustomerID", want: record.KindString},
		{name: "ID is KindString (Order.ID is string PK)", key: "id", want: record.KindString},
		{name: "CreatedAt is KindTime", key: "CreatedAt", want: record.KindTime},
		{name: "IsPaid is KindBool", key: "is_paid", want: record.KindBool},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs, ok := spec.FieldSpec(tt.key)
			s.Require().True(ok, "missing FieldSpec for %q", tt.key)
			s.Assert().Equal(tt.want, fs.Kind())
		})
	}
}

func (s *RecordSuite) TestValueRecordSetAndAccessors() {
	spec := record.New(models.OrderSch.ID, models.OrderSch.CustomerID, models.OrderSch.CreatedAt)
	spec.Set(models.OrderSch.ID, int64(101))
	spec.Set(models.OrderSch.CustomerID, "C-202")
	now := time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)
	spec.Set("created_at", now)

	tests := []struct {
		name  string
		check func()
	}{
		{
			name: "Int64 accessor reads ID",
			check: func() {
				id, ok := spec.Int64("ID").Get()
				s.Assert().True(ok, "ID should be present")
				s.Assert().Equal(int64(101), id)
			},
		},
		{
			name: "String accessor reads CustomerID",
			check: func() {
				cid, ok := spec.String("CustomerID").Get()
				s.Assert().True(ok, "CustomerID should be present")
				s.Assert().Equal("C-202", cid)
			},
		},
		{
			name: "Time accessor reads CreatedAt",
			check: func() {
				ca, ok := spec.Time("CreatedAt").Get()
				s.Assert().True(ok, "CreatedAt should be present")
				s.Assert().True(ca.Equal(now))
			},
		},
		{
			name: "MarshalJSON preserves snake keys",
			check: func() {
				b, err := spec.MarshalJSON()
				s.Require().NoError(err)
				str := string(b)
				for _, k := range []string{`"id"`, `"customer_id"`, `"created_at"`} {
					s.Assert().Contains(str, k, "MarshalJSON missing key %s: %s", k, str)
				}
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.check()
		})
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
