package sqlx

import (
	"context"
	"database/sql"
	"reflect"
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
	"github.com/stretchr/testify/suite"
)

type fakeResult struct{}

func (fakeResult) LastInsertId() (int64, error) { return 0, nil }
func (fakeResult) RowsAffected() (int64, error) { return 0, nil }

type fakeRunner struct {
	query           string
	args            []any
	execCalledCount int
}

func (r *fakeRunner) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	r.execCalledCount++
	r.query = query
	r.args = append([]any(nil), args...)
	return fakeResult{}, nil
}

func (r *fakeRunner) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	panic("not used")
}

func (r *fakeRunner) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	panic("not used")
}

type POSuite struct {
	suite.Suite
}

func TestPOSuite(t *testing.T) {
	suite.Run(t, new(POSuite))
}

func (s *POSuite) SetupTest() {
	sqlxStub.reset()
}

func (s *POSuite) TestPOFromMapBindsByNameAndBuildInsert() {
	tests := []struct {
		name      string
		m         map[string]any
		wantQuery string
		wantArgs  []any
	}{
		{
			name:      "binds by name and builds insert",
			m:         map[string]any{"ID": "ORD-1", "CustomerID": "C-1"},
			wantQuery: "INSERT INTO orders (id, customer_id) VALUES (?, ?)",
			wantArgs:  []any{"ORD-1", "C-1"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			po, err := POFromMap[models.Order](tt.m, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)

			query, args, err := buildInsert(persistent.MySQLDialect, po)
			s.Require().NoError(err)
			s.Assert().Equal(tt.wantQuery, query)
			s.Assert().Equal(tt.wantArgs, args)
		})
	}
}

func (s *POSuite) TestPOFromMapTypeMismatch() {
	tests := []struct {
		name string
		m    map[string]any
	}{
		{
			name: "type mismatch",
			m:    map[string]any{"CustomerID": 123},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, err := POFromMap[models.Order](tt.m, models.OrderSch.CustomerID)
			s.Require().Error(err)
		})
	}
}

func (s *POSuite) TestPOFromRowStrictMissingIsError() {
	tests := []struct {
		name string
	}{
		{
			name: "strict missing is error",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			row := record.New(models.OrderSch.ID)
			row.Set(models.OrderSch.ID, "ORD-1")
			_, err := POFromRow[models.Order](row, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().Error(err)
		})
	}
}

func (s *POSuite) TestPOFromRowAcceptsLogicalNameAndColumn() {
	tests := []struct {
		name string
		row  *record.ValueRecord
	}{
		{
			name: "logical name",
			row:  record.FromValues(map[string]any{"ID": "ORD-1"}),
		},
		{
			name: "database column",
			row:  record.FromValues(map[string]any{"id": "ORD-2"}),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			po, err := POFromRow[models.Order](tt.row, models.OrderSch.ID)
			s.Require().NoError(err)
			s.Assert().NotNil(po)
		})
	}
}

func (s *POSuite) TestPOFromRecordResolvesLeafValuesAndBuildInsert() {
	tests := []struct {
		name      string
		rec       *record.ValueRecord
		wantQuery string
		wantArgs  []any
	}{
		{
			// JSON keys ("customer_id") resolve for attrs addressed by Go name ("CustomerID").
			name:      "record keys resolve by name and column",
			rec:       record.FromValues(map[string]any{"id": "ORD-1", "customer_id": "C-1"}),
			wantQuery: "INSERT INTO orders (id, customer_id) VALUES (?, ?)",
			wantArgs:  []any{"ORD-1", "C-1"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			po, err := POFromRecord[models.Order](tt.rec, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)

			query, args, err := buildInsert(persistent.MySQLDialect, po)
			s.Require().NoError(err)
			s.Assert().Equal(tt.wantQuery, query)
			s.Assert().Equal(tt.wantArgs, args)
		})
	}
}

func (s *POSuite) TestPOFromRecordUsesRegisteredAttributes() {
	tests := []struct {
		name string
		rec  *record.ValueRecord
	}{
		{
			name: "uses registered attributes when none are supplied",
			rec:  record.FromValues(map[string]any{"id": "ORD-1"}),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			po, err := POFromRecord[models.Order](tt.rec)
			s.Require().NoError(err)
			got, ok := po.Get(models.OrderSch.ID)
			s.Require().True(ok)
			s.Assert().Equal("ORD-1", got)
		})
	}
}

func (s *POSuite) TestPOFromRecordSkipsAbsentFields() {
	tests := []struct {
		name      string
		rec       *record.ValueRecord
		wantQuery string
		wantArgs  []any
	}{
		{
			name:      "absent attribute is skipped, letting DB defaults apply",
			rec:       record.FromValues(map[string]any{"customer_id": "C-1"}),
			wantQuery: "INSERT INTO orders (customer_id) VALUES (?)",
			wantArgs:  []any{"C-1"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			po, err := POFromRecord[models.Order](tt.rec, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)

			_, ok := po.Get(models.OrderSch.ID)
			s.Assert().False(ok, "ID should stay absent")

			query, args, err := buildInsert(persistent.MySQLDialect, po)
			s.Require().NoError(err)
			s.Assert().Equal(tt.wantQuery, query)
			s.Assert().Equal(tt.wantArgs, args)
		})
	}
}

func (s *POSuite) TestPOFromRecordTypeMismatchReturnsError() {
	tests := []struct {
		name string
		rec  *record.ValueRecord
	}{
		{
			// Status is an int attribute; the record carries it as a string.
			name: "type mismatch returns error",
			rec:  record.FromValues(map[string]any{"status": "not-an-int"}),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, err := POFromRecord[models.Order](tt.rec, models.OrderSch.Status)
			s.Require().Error(err)
		})
	}
}

func (s *POSuite) TestAssignmentsFromRecordBuildsUpdate() {
	tests := []struct {
		name      string
		rec       *record.ValueRecord
		wantQuery string
		wantArgs  []any
	}{
		{
			name:      "only present attributes yield assignments",
			rec:       record.FromValues(map[string]any{"customer_id": "C-2"}),
			wantQuery: "UPDATE orders SET customer_id = ? WHERE id = ?",
			wantArgs:  []any{"C-2", "ORD-1"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			as, err := AssignmentsFromRecord[models.Order](tt.rec, models.OrderSch.CustomerID, models.OrderSch.Status)
			s.Require().NoError(err)
			s.Require().Len(as, 1, "only the present attribute should yield an assignment")

			query, args := dsl.Update[models.Order]().
				Set(as...).
				Where(dsl.Eq(models.OrderSch.ID, "ORD-1")).
				Build()
			s.Assert().Equal(tt.wantQuery, query)
			s.Assert().Equal(tt.wantArgs, args)
		})
	}
}

func (s *POSuite) TestAssignmentsFromRecordUsesRegisteredAttributes() {
	tests := []struct {
		name string
		rec  *record.ValueRecord
	}{
		{
			name: "uses registered attributes when none are supplied",
			rec:  record.FromValues(map[string]any{"status": 2}),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			assignments, err := AssignmentsFromRecord[models.Order](tt.rec)
			s.Require().NoError(err)
			s.Require().Len(assignments, 1)
			query, args := dsl.Update[models.Order]().Set(assignments...).
				Where(dsl.Eq(models.OrderSch.ID, "ORD-1")).Build()
			s.Assert().Equal("UPDATE orders SET status = ? WHERE id = ?", query)
			s.Assert().Equal([]any{2, "ORD-1"}, args)
		})
	}
}

func (s *POSuite) TestSaveContextRewritesPostgresPlaceholders() {
	tests := []struct {
		name      string
		m         map[string]any
		wantQuery string
		wantArgs  []any
	}{
		{
			name:      "rewrites postgres placeholders",
			m:         map[string]any{"ID": "ORD-1"},
			wantQuery: "INSERT INTO orders (id) VALUES ($1)",
			wantArgs:  []any{"ORD-1"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			runner := &fakeRunner{}
			sess := &Session{
				dialect: persistent.PostgresDialect,
				runner:  runner,
			}
			ctx := WithSession(context.Background(), sess)

			po, err := POFromMap[models.Order](tt.m, models.OrderSch.ID)
			s.Require().NoError(err)

			_, err = SaveContext(ctx, po)
			s.Require().NoError(err)

			s.Assert().Equal(tt.wantQuery, runner.query)
			s.Assert().Equal(tt.wantArgs, runner.args)
		})
	}
}

func (s *POSuite) TestBuildInsertMany() {
	tests := []struct {
		name      string
		m1        map[string]any
		m2        map[string]any
		wantQuery string
		wantArgs  []any
	}{
		{
			name:      "build insert many",
			m1:        map[string]any{"ID": "ORD-1", "CustomerID": "C-1"},
			m2:        map[string]any{"ID": "ORD-2", "CustomerID": "C-2"},
			wantQuery: "INSERT INTO orders (id, customer_id) VALUES (?, ?), (?, ?)",
			wantArgs:  []any{"ORD-1", "C-1", "ORD-2", "C-2"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			po1, err := POFromMap[models.Order](tt.m1, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)
			po2, err := POFromMap[models.Order](tt.m2, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)

			query, args, err := buildInsertMany(persistent.MySQLDialect, po1, po2)
			s.Require().NoError(err)
			s.Assert().Equal(tt.wantQuery, query)
			s.Assert().Equal(tt.wantArgs, args)
		})
	}
}

func (s *POSuite) TestBuildInsertManyRequiresExactColumnAlignment() {
	tests := []struct {
		name string
		m1   map[string]any
		m2   map[string]any
	}{
		{
			name: "requires exact column alignment",
			m1:   map[string]any{"ID": "ORD-1", "CustomerID": "C-1"},
			m2:   map[string]any{"ID": "ORD-2"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			po1, err := POFromMap[models.Order](tt.m1, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)
			po2, err := POFromMap[models.Order](tt.m2, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)

			_, _, err = buildInsertMany(persistent.MySQLDialect, po1, po2)
			s.Require().Error(err)
		})
	}
}

func (s *POSuite) TestBuildInsertManyRequiresSameTable() {
	tests := []struct {
		name string
		m1   map[string]any
		m2   map[string]any
	}{
		{
			name: "requires same table",
			m1:   map[string]any{"ID": "ORD-1"},
			m2:   map[string]any{"ID": "P-1"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			po1, err := POFromMap[models.Order](tt.m1, models.OrderSch.ID)
			s.Require().NoError(err)
			po2, err := POFromMap[models.Product](tt.m2, models.ProductSch.ID)
			s.Require().NoError(err)

			_, _, err = buildInsertMany(persistent.MySQLDialect, po1, po2)
			s.Require().Error(err)
		})
	}
}

func (s *POSuite) TestSaveAllContextRewritesPostgresPlaceholders() {
	tests := []struct {
		name      string
		m1        map[string]any
		m2        map[string]any
		wantQuery string
		wantArgs  []any
	}{
		{
			name:      "rewrites postgres placeholders",
			m1:        map[string]any{"ID": "ORD-1", "CustomerID": "C-1"},
			m2:        map[string]any{"ID": "ORD-2", "CustomerID": "C-2"},
			wantQuery: "INSERT INTO orders (id, customer_id) VALUES ($1, $2), ($3, $4)",
			wantArgs:  []any{"ORD-1", "C-1", "ORD-2", "C-2"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			runner := &fakeRunner{}
			sess := &Session{
				dialect: persistent.PostgresDialect,
				runner:  runner,
			}
			ctx := WithSession(context.Background(), sess)

			po1, err := POFromMap[models.Order](tt.m1, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)
			po2, err := POFromMap[models.Order](tt.m2, models.OrderSch.ID, models.OrderSch.CustomerID)
			s.Require().NoError(err)

			_, err = SaveAllContext(ctx, po1, po2)
			s.Require().NoError(err)

			s.Assert().Equal(tt.wantQuery, runner.query)
			s.Assert().Equal(tt.wantArgs, runner.args)
		})
	}
}

// poValidateModel is a local entity used to exercise Task 6(B) validation without
// touching the constraints registered for the shared testdata models.
type poValidateModel struct {
	ID   string
	Name string
}

func (poValidateModel) TableName() string { return "po_validate_models" }

var poValidateSch = struct {
	ID   dsl.Attribute[poValidateModel]
	Name dsl.Attribute[poValidateModel]
}{
	ID:   dsl.Of[poValidateModel]("ID", "id", reflect.TypeOf("")),
	Name: dsl.Of[poValidateModel]("Name", "name", reflect.TypeOf("")),
}

// withValidateConstraints installs a ConstraintProvider for the duration of a test.
func withValidateConstraints(t *testing.T, provider validator.MapConstraintProvider) {
	t.Helper()
	validator.SetGlobalConstraintProvider(provider)
	t.Cleanup(func() { validator.SetGlobalConstraintProvider(nil) })
}

func (s *POSuite) TestInheritValidatorsCompilesDecimalTypes() {
	tests := []struct {
		name string
		typ  reflect.Type
		good any
		bad  any
	}{
		{
			name: "decimal string",
			typ:  reflect.TypeOf(""),
			good: "12.34",
			bad:  "12.345",
		},
		{
			name: "float32",
			typ:  reflect.TypeOf(float32(0)),
			good: float32(12.34),
			bad:  float32(12.345),
		},
		{
			name: "float64",
			typ:  reflect.TypeOf(float64(0)),
			good: float64(12.34),
			bad:  float64(12.345),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			withValidateConstraints(s.T(), validator.MapConstraintProvider{
				"poValidateModel|Amount": {Precision: 5, Scale: 2},
			})
			validators := inheritValidators("poValidateModel", "Amount", tt.typ)
			s.Require().Len(validators, 1)
			s.Assert().NoError(validators[0].fn(tt.good))
			s.Assert().ErrorIs(validators[0].fn(tt.bad), validator.ErrDecimalPrecision)
			s.Assert().ErrorIs(validators[0].fn(123), validator.ErrTypeMismatch)
		})
	}
}

func (s *POSuite) TestInheritValidatorsRejectsIncompatibleConstraints() {
	tests := []struct {
		name     string
		provider validator.MapConstraintProvider
		typ      reflect.Type
	}{
		{
			name:     "max length on non-string",
			provider: validator.MapConstraintProvider{"poValidateModel|Amount": {MaxLength: 5}},
			typ:      reflect.TypeOf(1),
		},
		{
			name:     "max length on nil type",
			provider: validator.MapConstraintProvider{"poValidateModel|Amount": {MaxLength: 5}},
		},
		{
			name:     "decimal on unsupported type",
			provider: validator.MapConstraintProvider{"poValidateModel|Amount": {Precision: 5, Scale: 2}},
			typ:      reflect.TypeOf(1),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			withValidateConstraints(s.T(), tt.provider)
			s.Panics(func() {
				inheritValidators("poValidateModel", "Amount", tt.typ)
			})
		})
	}
}

func (s *POSuite) TestPOValidateProviderInjectedMaxLength() {
	tests := []struct {
		name       string
		provider   validator.MapConstraintProvider
		value      string
		wantField  string
		wantSubstr string
	}{
		{
			name:       "provider injected max length",
			provider:   validator.MapConstraintProvider{"poValidateModel|Name": {Required: true, MaxLength: 5}},
			value:      "abcdef",
			wantField:  "Name",
			wantSubstr: "max_length",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			withValidateConstraints(s.T(), tt.provider)

			po := POOf[poValidateModel](poValidateSch.Name)
			s.Require().NoError(po.Set(poValidateSch.Name, tt.value))

			err := po.Validate()
			s.Require().Error(err)

			var verr *POValidationError
			s.Require().ErrorAs(err, &verr)
			_, ok := verr.Fields[tt.wantField]
			s.Assert().True(ok)
			s.Assert().Contains(err.Error(), tt.wantSubstr)
		})
	}
}

func (s *POSuite) TestPOValidatePartialAttrsOnlyValidatesRequestedColumn() {
	tests := []struct {
		name        string
		provider    validator.MapConstraintProvider
		wantPresent string
		wantAbsent  string
	}{
		{
			name:        "partial attrs only validate requested column",
			provider:    validator.MapConstraintProvider{"poValidateModel|ID": {MaxLength: 5}, "poValidateModel|Name": {MaxLength: 5}},
			wantPresent: "Name",
			wantAbsent:  "ID",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			withValidateConstraints(s.T(), tt.provider)

			po := POOf[poValidateModel](poValidateSch.ID, poValidateSch.Name)
			s.Require().NoError(po.Set(poValidateSch.ID, "abcdefg"))
			s.Require().NoError(po.Set(poValidateSch.Name, "abcdefg"))

			err := po.Validate(poValidateSch.Name)
			s.Require().Error(err)
			var verr *POValidationError
			s.Require().ErrorAs(err, &verr)
			_, ok := verr.Fields[tt.wantPresent]
			s.Assert().True(ok)
			_, ok = verr.Fields[tt.wantAbsent]
			s.Assert().False(ok)
		})
	}
}

func (s *POSuite) TestSaveContextAutoValidateBlocksDirtyData() {
	tests := []struct {
		name           string
		provider       validator.MapConstraintProvider
		value          string
		wantExecCalled int
	}{
		{
			name:           "auto validate blocks dirty data",
			provider:       validator.MapConstraintProvider{"poValidateModel|Name": {MaxLength: 5}},
			value:          "abcdef",
			wantExecCalled: 0,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			withValidateConstraints(s.T(), tt.provider)

			po := POOf[poValidateModel](poValidateSch.Name)
			s.Require().NoError(po.Set(poValidateSch.Name, tt.value))

			runner := &fakeRunner{}
			sess := &Session{dialect: persistent.MySQLDialect, runner: runner}
			ctx := WithSession(context.Background(), sess)

			_, err := SaveContext(ctx, po)
			s.Require().Error(err)
			s.Assert().Equal(tt.wantExecCalled, runner.execCalledCount)
		})
	}
}

func (s *POSuite) TestSaveContextValidationDisabledReachesRunner() {
	tests := []struct {
		name           string
		provider       validator.MapConstraintProvider
		value          string
		wantExecCalled int
	}{
		{
			name:           "validation disabled reaches runner",
			provider:       validator.MapConstraintProvider{"poValidateModel|Name": {MaxLength: 5}},
			value:          "abcdef",
			wantExecCalled: 1,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			withValidateConstraints(s.T(), tt.provider)

			po := POOf[poValidateModel](poValidateSch.Name)
			s.Require().NoError(po.Set(poValidateSch.Name, tt.value))

			runner := &fakeRunner{}
			sess := &Session{dialect: persistent.MySQLDialect, runner: runner}
			sess.SetValidationEnabled(false)
			ctx := WithSession(context.Background(), sess)

			_, err := SaveContext(ctx, po)
			s.Require().NoError(err)
			s.Assert().Equal(tt.wantExecCalled, runner.execCalledCount)
		})
	}
}

func (s *POSuite) TestSetByName() {
	po, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-1",
		"CustomerID": "C-1",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	s.Require().NoError(err)

	// Set an existing field by Go name.
	s.Require().NoError(po.SetByName("CustomerID", "C-2"))
	val, ok := po.Get(models.OrderSch.CustomerID)
	s.Require().True(ok)
	s.Assert().Equal("C-2", val)

	// Unknown field name returns error.
	err = po.SetByName("NonExistent", "x")
	s.Require().Error(err)
	s.Assert().Contains(err.Error(), "field not allowed")

	// Type mismatch returns error.
	err = po.SetByName("CustomerID", 123)
	s.Require().Error(err)
	s.Assert().Contains(err.Error(), "type mismatch")
}

func (s *POSuite) TestOmit() {
	po, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-1",
		"CustomerID": "C-1",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	s.Require().NoError(err)

	// Omit removes the field from the insert set.
	s.Require().NoError(po.Omit(models.OrderSch.CustomerID))
	_, ok := po.Get(models.OrderSch.CustomerID)
	s.Assert().False(ok, "omitted field should not be present")

	// After omit, buildInsert should only include ID.
	query, args, err := buildInsert(persistent.MySQLDialect, po)
	s.Require().NoError(err)
	s.Assert().Equal("INSERT INTO orders (id) VALUES (?)", query)
	s.Assert().Equal([]any{"ORD-1"}, args)
}

func (s *POSuite) TestNull() {
	po, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-1",
		"CustomerID": "C-1",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	s.Require().NoError(err)

	// Null sets the field to nil (present but NULL).
	s.Require().NoError(po.Null(models.OrderSch.CustomerID))
	val, ok := po.Get(models.OrderSch.CustomerID)
	s.Require().True(ok)
	s.Assert().Nil(val)
}

func (s *POSuite) TestNilPOReceivers() {
	tests := []struct {
		name string
	}{
		{name: "nil receiver methods report errors or absence"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			var po *PO[models.Order]
			s.Assert().Error(po.Set(models.OrderSch.ID, "ORD-1"))
			value, ok := po.Get(models.OrderSch.ID)
			s.Assert().False(ok)
			s.Assert().Nil(value)
			s.Assert().Error(po.SetByName("ID", "ORD-1"))
			s.Assert().Error(po.Omit(models.OrderSch.ID))
			s.Assert().Error(po.Validate())
			_, err := po.fieldsForInsert()
			s.Assert().Error(err)
		})
	}
}

func (s *POSuite) TestSaveContextExecutesInsert() {
	po, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-1",
		"CustomerID": "C-1",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	s.Require().NoError(err)

	runner := &fakeRunner{}
	sess := &Session{dialect: persistent.MySQLDialect, runner: runner}
	sess.SetValidationEnabled(false)
	ctx := WithSession(context.Background(), sess)

	result, err := SaveContext(ctx, po)
	s.Require().NoError(err)
	s.Assert().NotNil(result)
	s.Assert().Equal("INSERT INTO orders (id, customer_id) VALUES (?, ?)", runner.query)
	s.Assert().Equal([]any{"ORD-1", "C-1"}, runner.args)
}

func (s *POSuite) TestSaveAllContextBulkInsert() {
	po1, err := POFromMap[models.Order](map[string]any{
		"ID": "ORD-1", "CustomerID": "C-1",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	s.Require().NoError(err)

	po2, err := POFromMap[models.Order](map[string]any{
		"ID": "ORD-2", "CustomerID": "C-2",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	s.Require().NoError(err)

	runner := &fakeRunner{}
	sess := &Session{dialect: persistent.MySQLDialect, runner: runner}
	sess.SetValidationEnabled(false)
	ctx := WithSession(context.Background(), sess)

	result, err := SaveAllContext(ctx, po1, po2)
	s.Require().NoError(err)
	s.Assert().NotNil(result)
	s.Assert().Equal("INSERT INTO orders (id, customer_id) VALUES (?, ?), (?, ?)", runner.query)
	s.Assert().Equal([]any{"ORD-1", "C-1", "ORD-2", "C-2"}, runner.args)
}

// ---- DB / Tx save entry points --------------------------------------------
// The stub driver and its fixtures (openStubDB / stubOrderPO) are shared with
// SQLSuite and live in sql_test.go.

func (s *POSuite) TestDBSaveContext() {
	db := openStubDB(s.T())
	db.SetValidationEnabled(false)

	result, err := db.SaveContext(context.Background(), stubOrderPO(s.T(), "ORD-1", "C-1"))
	s.Require().NoError(err)
	s.Assert().NotNil(result)
	s.Assert().Equal("INSERT INTO orders (id, customer_id) VALUES (?, ?)", sqlxStub.lastQuery)
}

func (s *POSuite) TestDBSaveAllContext() {
	db := openStubDB(s.T())
	db.SetValidationEnabled(false)

	result, err := db.SaveAllContext(context.Background(),
		stubOrderPO(s.T(), "ORD-1", "C-1"), stubOrderPO(s.T(), "ORD-2", "C-2"))
	s.Require().NoError(err)
	s.Assert().NotNil(result)
	s.Assert().Equal("INSERT INTO orders (id, customer_id) VALUES (?, ?), (?, ?)", sqlxStub.lastQuery)
}

func (s *POSuite) TestTxSaveContext() {
	db := openStubDB(s.T())
	db.SetValidationEnabled(false)

	tx, err := db.BeginTx(context.Background(), nil)
	s.Require().NoError(err)

	result, err := tx.SaveContext(context.Background(), stubOrderPO(s.T(), "ORD-1", "C-1"))
	s.Require().NoError(err)
	s.Assert().NotNil(result)
	s.Assert().Equal("INSERT INTO orders (id, customer_id) VALUES (?, ?)", sqlxStub.lastQuery)
	s.Require().NoError(tx.Commit())
}

func (s *POSuite) TestDBSessionNilReturnsNil() {
	var db *DB
	s.Nil(db.Session())
	s.Equal(persistent.UnknownDialect, db.Dialect())
}
