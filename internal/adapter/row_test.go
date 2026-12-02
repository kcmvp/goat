package adapter

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/suite"
)

type RowSuite struct {
	suite.Suite
}

func TestRowSuite(t *testing.T) {
	suite.Run(t, new(RowSuite))
}

// fakeRow is a minimal non-wrapped Row used to prove IsWrapped rejects other
// implementations.
type fakeRow struct{}

func (fakeRow) Next() bool                              { return false }
func (fakeRow) Scan(...any) error                       { return nil }
func (fakeRow) Columns() ([]string, error)              { return nil, nil }
func (fakeRow) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (fakeRow) Err() error                              { return nil }
func (fakeRow) Close() error                            { return nil }

func (s *RowSuite) TestWrapReturnsRow() {
	// *sql.Rows zero-value pointer is enough for the type-assertion logic;
	// we never call methods on it.
	var r *sql.Rows
	s.NotNil(Wrap(r))
}

func (s *RowSuite) TestIsWrapped() {
	var r *sql.Rows

	tests := []struct {
		name string
		row  Row
		want bool
	}{
		{name: "wrapped rows are detected", row: Wrap(r), want: true},
		{name: "nil is not wrapped", row: nil, want: false},
		{name: "non-wrapped Row is rejected", row: fakeRow{}, want: false},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, IsWrapped(tt.row))
		})
	}
}
