package internal

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type DataSuite struct {
	suite.Suite
}

func TestDataSuite(t *testing.T) {
	suite.Run(t, new(DataSuite))
}

func (s *DataSuite) TestPutGetRoundTrip() {
	tests := []struct {
		name    string
		putKey  string
		putVal  any
		getKey  string
		wantVal any
		wantOK  bool
	}{
		{
			name:    "stored value is returned at the same path",
			putKey:  "a.b.c",
			putVal:  42,
			getKey:  "a.b.c",
			wantVal: 42,
			wantOK:  true,
		},
		{
			name:    "missing leaf is not found",
			putKey:  "a.b.c",
			putVal:  42,
			getKey:  "a.b.missing",
			wantVal: nil,
			wantOK:  false,
		},
		{
			name:    "descending past a scalar is not found",
			putKey:  "a.b.c",
			putVal:  42,
			getKey:  "a.b.c.d",
			wantVal: nil,
			wantOK:  false,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			d := New()
			d.Put(tt.putKey, tt.putVal)

			got, ok := d.Get(tt.getKey)
			s.Require().Equal(tt.wantOK, ok)
			if tt.wantOK {
				s.Require().Equal(tt.wantVal, got)
			}
		})
	}
}

func (s *DataSuite) TestPutArrayIndex() {
	tests := []struct {
		name   string
		key    string
		want   any
		wantOK bool
	}{
		{
			name:   "array indices build a slice of objects",
			key:    "items",
			want:   []any{map[string]any{"id": 1}, map[string]any{"id": 2}},
			wantOK: true,
		},
		{
			name:   "indexed element is retrievable",
			key:    "items.1.id",
			want:   2,
			wantOK: true,
		},
		{
			name:   "out-of-range index is missing",
			key:    "items.2.id",
			want:   nil,
			wantOK: false,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			d := New()
			d.Put("items.0.id", 1)
			d.Put("items.1.id", 2)

			got, ok := d.Get(tt.key)
			s.Require().Equal(tt.wantOK, ok)
			if tt.wantOK {
				s.Require().Equal(tt.want, got)
			}
		})
	}
}

func (s *DataSuite) TestFieldsSorted() {
	tests := []struct {
		name string
		want []string
	}{
		{
			name: "fields are returned in sorted order",
			want: []string{"a.b.c", "items.0.id", "items.1.id"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			d := New()
			d.Put("items.1.id", 2)
			d.Put("a.b.c", "x")
			d.Put("items.0.id", 1)

			s.Require().Equal(tt.want, d.Fields())
		})
	}
}
