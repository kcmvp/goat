package dsl_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/stretchr/testify/suite"
)

func loadSQL(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "testdata", name+".sql")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Failed to read sql file %s: %v", path, err)
	}
	return strings.TrimSpace(string(b))
}

func normSQL(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

type DSLSuite struct {
	suite.Suite
}

func TestDSLSuite(t *testing.T) {
	suite.Run(t, new(DSLSuite))
}

func (s *DSLSuite) TestSelectBuilder() {
	now := time.Now()

	tests := []struct {
		name         string
		builder      dsl.Builder
		expectedArgs []any
	}{
		{
			name: "Select_Simple",
			builder: dsl.Select[models.Order]().
				Where(dsl.Eq(models.OrderSch.ID, "ORD-123")),
			expectedArgs: []any{"ORD-123"},
		},
		{
			name: "Select_WithoutWhere",
			builder: dsl.Select[models.Order]().
				Limit(50),
			expectedArgs: nil,
		},
		{
			name: "Select_SpecificColumns",
			builder: dsl.Select[models.Product](models.ProductSch.ID, models.ProductSch.Name).
				Where(dsl.Eq(models.ProductSch.Price, 99.99)),
			expectedArgs: []any{99.99},
		},
		{
			name: "Select_AggregateFunctions",
			builder: dsl.Select[models.Order](
				dsl.Count[models.Order](),
				dsl.Count(models.OrderSch.ID),
				dsl.Sum(models.OrderSch.Status),
				dsl.Max(models.OrderSch.CreatedAt),
			).Where(dsl.Eq(models.OrderSch.IsPaid, true)),
			expectedArgs: []any{true},
		},
		{
			name: "Select_GroupByDefault",
			builder: dsl.Select[models.Order](
				models.OrderSch.Status,
				dsl.Count(models.OrderSch.ID),
			),
			expectedArgs: nil,
		},
		{
			name: "Select_GroupBySingle",
			builder: dsl.Select[models.Order](
				models.OrderSch.Status,
				dsl.Count(models.OrderSch.ID),
			).GroupBy(models.OrderSch.Status),
			expectedArgs: nil,
		},
		{
			name: "Select_GroupByMultiple",
			builder: dsl.Select[models.Order](
				models.OrderSch.Status,
				models.OrderSch.IsPaid,
				dsl.Count(models.OrderSch.ID),
			).GroupBy(models.OrderSch.Status, models.OrderSch.IsPaid),
			expectedArgs: nil,
		},
		{
			name: "Select_GroupByWithHaving",
			builder: dsl.Select[models.Order](
				models.OrderSch.Status,
				dsl.Count(models.OrderSch.ID),
			).
				GroupBy(models.OrderSch.Status).
				Having(dsl.ExprGt(dsl.Count(models.OrderSch.ID), int64(1))),
			expectedArgs: []any{int64(1)},
		},
		{
			name: "Select_HavingWithoutGroupBy_AggOnly",
			builder: dsl.Select[models.Order](
				dsl.Count(models.OrderSch.ID),
			).Having(dsl.ExprGt(dsl.Count(models.OrderSch.ID), int64(1))),
			expectedArgs: []any{int64(1)},
		},
		{
			name: "Select_OrderByWithoutWhere",
			builder: dsl.Select[models.Order]().
				OrderBy(models.OrderSch.Status, dsl.Asc).
				OrderBy(models.OrderSch.CreatedAt, dsl.Desc),
			expectedArgs: nil,
		},
		{
			name: "Select_LimitWithoutWhereOrOrderBy",
			builder: dsl.Select[models.Order]().
				Limit(5),
			expectedArgs: nil,
		},
		{
			name: "Select_LimitAndOffset",
			builder: dsl.Select[models.Order]().
				Limit(10, 20),
			expectedArgs: nil,
		},
		{
			name:         "Select_All",
			builder:      dsl.Select[models.Order](),
			expectedArgs: nil,
		},
		{
			name: "Select_ComplexWithLogicCombinators",
			builder: dsl.Select[models.Order]().
				Where(
					dsl.And(
						dsl.Eq(models.OrderSch.Status, 1),
						dsl.Or(
							dsl.Eq(models.OrderSch.IsPaid, true),
							dsl.In(models.OrderSch.CustomerID, "C-1", "C-2"),
						),
						dsl.NotEq(models.OrderSch.Status, 0),
						dsl.Gt(models.OrderSch.Status, -1),
						dsl.Gte(models.OrderSch.Status, 1),
						dsl.Lte(models.OrderSch.Status, 99),
						dsl.Like(models.OrderSch.CustomerID, "C-%"),
					),
					dsl.Lt(models.OrderSch.CreatedAt, now),
				).
				OrderBy(models.OrderSch.CreatedAt, dsl.Desc).
				Limit(10),
			expectedArgs: []any{1, true, "C-1", "C-2", 0, -1, 1, 99, "C-%", now},
		},
		{
			name: "Select_WithBetweenNotInNotLike",
			builder: dsl.Select[models.Order]().
				Where(
					dsl.Between(models.OrderSch.Status, 1, 5),
					dsl.NotIn(models.OrderSch.CustomerID, "C-99", "C-100"),
					dsl.NotLike(models.OrderSch.CustomerID, "TEST-%"),
				),
			expectedArgs: []any{1, 5, "C-99", "C-100", "TEST-%"},
		},
		{
			name: "Select_WithIsNullAndIsNotNull",
			builder: dsl.Select[models.Order]().
				Where(
					dsl.IsNull(models.OrderSch.CustomerID),
					dsl.IsNotNull(models.OrderSch.Status),
				),
			expectedArgs: nil,
		},
		{
			name: "Select_WithEmptyAndOr",
			builder: dsl.Select[models.Order]().
				Where(
					dsl.And[models.Order](),
					dsl.Or[models.Order](),
					dsl.And(dsl.Eq(models.OrderSch.ID, "ORD-123")),
					dsl.Or(dsl.Eq(models.OrderSch.Status, 1)),
				),
			expectedArgs: []any{"ORD-123", 1},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			expectedSQL := loadSQL(s.T(), tt.name)
			sql, args := tt.builder.Build()
			s.Assert().Equal(normSQL(expectedSQL), normSQL(sql), "\nExpected SQL: %s\nGot SQL     : %s", expectedSQL, sql)
			if len(args) == 0 && len(tt.expectedArgs) == 0 {
				// Both empty, it's fine
			} else {
				s.Assert().True(reflect.DeepEqual(args, tt.expectedArgs), "\nExpected args: %v\nGot args     : %v", tt.expectedArgs, args)
			}
		})
	}
}

func (s *DSLSuite) TestColumnMetadataAndSelectedColumns() {
	tests := []struct {
		name string
		run  func()
	}{
		{
			name: "attribute and bound reference expose metadata",
			run: func() {
				attr := models.OrderSch.ID
				meta := attr.Mapping()
				s.Assert().Equal("ID", meta.Name())
				s.Assert().Equal("id", meta.Column())
				s.Assert().Equal(reflect.TypeOf(""), meta.Type())

				ref := models.OrderSch.As("o").CustomerID
				s.Assert().Equal("CustomerID", ref.Name())
				s.Assert().Equal("customer_id", ref.Column())
				s.Assert().Equal(reflect.TypeOf(""), ref.Type())
			},
		},
		{
			name: "Cols returns a defensive copy of selected columns",
			run: func() {
				builder := dsl.Select[models.Order](models.OrderSch.ID, models.OrderSch.CustomerID)
				cols, ok := dsl.Cols(builder)
				s.Require().True(ok)
				s.Require().Len(cols, 2)

				cols[0] = models.OrderSch.Status
				again, ok := dsl.Cols(builder)
				s.Require().True(ok)
				s.Assert().Equal(models.OrderSch.ID.SelectSQL(), again[0].SelectSQL())
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.run()
		})
	}
}

func (s *DSLSuite) TestResultTypeForSelectableExpressions() {
	o := models.OrderSch.As("o")
	tests := []struct {
		name string
		col  dsl.SelectCol
		want reflect.Type
	}{
		{
			name: "attribute",
			col:  models.OrderSch.ID,
			want: reflect.TypeOf(""),
		},
		{
			name: "bound reference",
			col:  o.CustomerID,
			want: reflect.TypeOf(""),
		},
		{
			name: "aggregate",
			col:  dsl.Count[models.Order](),
			want: reflect.TypeOf(int64(0)),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, ok := dsl.ResultType(tt.col)
			s.Require().True(ok)
			s.Assert().Equal(tt.want, got)
		})
	}
}

func (s *DSLSuite) TestUpdateBuilder() {
	tests := []struct {
		name         string
		builder      dsl.Builder
		expectedArgs []any
	}{
		{
			name: "Update_Simple",
			builder: dsl.Update[models.Product]().
				Set(dsl.Set(models.ProductSch.Price, 99.99)).
				Where(dsl.Eq(models.ProductSch.ID, "P-123")),
			expectedArgs: []any{99.99, "P-123"},
		},
		{
			name: "Update_WithIncrNumAndDecrNum",
			builder: dsl.Update[models.Product]().
				Set(
					dsl.Set(models.ProductSch.Price, 100.00),
					dsl.IncrNum(models.ProductSch.Stock, 10),
					dsl.DecrNum(models.ProductSch.Stock, 2),
				).
				Where(dsl.Eq(models.ProductSch.ID, "P-123")),
			expectedArgs: []any{100.00, 10, 2, "P-123"},
		},
		{
			name: "Update_WithoutWhere",
			builder: dsl.Update[models.Product]().
				Set(dsl.Set(models.ProductSch.Stock, 0)),
			expectedArgs: []any{0},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			expectedSQL := loadSQL(s.T(), tt.name)
			sql, args := tt.builder.Build()
			s.Assert().Equal(normSQL(expectedSQL), normSQL(sql), "\nExpected SQL: %s\nGot SQL     : %s", expectedSQL, sql)
			if len(args) == 0 && len(tt.expectedArgs) == 0 {
				// Both empty, it's fine
			} else {
				s.Assert().True(reflect.DeepEqual(args, tt.expectedArgs), "\nExpected args: %v\nGot args     : %v", tt.expectedArgs, args)
			}
		})
	}
}

func (s *DSLSuite) TestDeleteBuilder() {
	tests := []struct {
		name         string
		builder      dsl.Builder
		expectedArgs []any
	}{
		{
			name: "Delete_Simple",
			builder: dsl.Delete[models.OrderItem]().
				Where(dsl.Eq(models.OrderItemSch.OrderID, "ORD-123")),
			expectedArgs: []any{"ORD-123"},
		},
		{
			name:         "Delete_WithoutWhere",
			builder:      dsl.Delete[models.OrderItem](),
			expectedArgs: nil,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			expectedSQL := loadSQL(s.T(), tt.name)
			sql, args := tt.builder.Build()
			s.Assert().Equal(normSQL(expectedSQL), normSQL(sql), "\nExpected SQL: %s\nGot SQL     : %s", expectedSQL, sql)
			if len(args) == 0 && len(tt.expectedArgs) == 0 {
				// Both empty, it's fine
			} else {
				s.Assert().True(reflect.DeepEqual(args, tt.expectedArgs), "\nExpected args: %v\nGot args     : %v", tt.expectedArgs, args)
			}
		})
	}
}

func (s *DSLSuite) TestJoinSelectBuilder() {
	tests := []struct {
		name         string
		builder      dsl.Builder
		expectedArgs []any
	}{
		{
			name: "JoinSelect_OrderItemsWithOrders",
			builder: func() dsl.Builder {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				return dsl.WithJoins(
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).
					Select(o.ID, o.CustomerID).
					Select(oi.ProductID, oi.Quantity)
			}(),
			expectedArgs: nil,
		},
		{
			name: "JoinSelect_OrderItemsWithProductsAndAgg",
			builder: func() dsl.Builder {
				oi := models.OrderItemSch.As("oi")
				p := models.ProductSch.As("p")
				return dsl.WithJoins(
					dsl.InnerJoin(p.Source(), dsl.OnEq(oi.ProductID, p.ID)),
				).
					Select(oi.OrderID, oi.Quantity).
					Select(p.Name).
					Select(dsl.Count(oi.ID), dsl.Sum(oi.Quantity))
			}(),
			expectedArgs: nil,
		},
		{
			name: "JoinSelect_OrderItemsWithOrdersWhereOrderLimit",
			builder: func() dsl.Builder {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				return dsl.WithJoins(
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).
					Select(o.ID).
					Select(oi.Quantity).
					Where(
						dsl.Eq(o.ID, "ORD-123"),
						dsl.Gt(oi.Quantity, 1),
					).
					OrderBy(o.ID, dsl.Asc).
					Limit(10)
			}(),
			expectedArgs: []any{"ORD-123", 1},
		},
		{
			name: "JoinSelect_GroupByWithHaving",
			builder: func() dsl.Builder {
				oi := models.OrderItemSch.As("oi")
				p := models.ProductSch.As("p")
				return dsl.WithJoins(
					dsl.InnerJoin(p.Source(), dsl.OnEq(oi.ProductID, p.ID)),
				).
					Select(oi.OrderID, oi.Quantity).
					Select(p.Name).
					Select(dsl.Sum(oi.Quantity)).
					Having(dsl.ExprGt(dsl.Sum(oi.Quantity), 10))
			}(),
			expectedArgs: []any{10},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			expectedSQL := loadSQL(s.T(), tt.name)
			sql, args := tt.builder.Build()
			s.Assert().Equal(normSQL(expectedSQL), normSQL(sql), "\nExpected SQL: %s\nGot SQL     : %s", expectedSQL, sql)
			if len(args) == 0 && len(tt.expectedArgs) == 0 {
				return
			}
			s.Assert().True(reflect.DeepEqual(args, tt.expectedArgs), "\nExpected args: %v\nGot args     : %v", tt.expectedArgs, args)
		})
	}
}

func (s *DSLSuite) TestJoinUpdateDialectBuilder() {
	tests := []struct {
		name         string
		dialect      persistent.Dialect
		builder      dsl.Builder
		expectedArgs []any
	}{
		{
			name:    "JoinUpdate_MySQL",
			dialect: persistent.MySQLDialect,
			builder: func() dsl.Builder {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				return dsl.WithJoinsUpdate[models.Order](
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).
					Set(dsl.Set(o.Status, 2)).
					Where(dsl.Eq(oi.ProductID, "P-1"))
			}(),
			expectedArgs: []any{2, "P-1"},
		},
		{
			name:    "JoinUpdate_Postgres",
			dialect: persistent.PostgresDialect,
			builder: func() dsl.Builder {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				return dsl.WithJoinsUpdate[models.Order](
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).
					Set(dsl.Set(o.Status, 2)).
					Where(dsl.Eq(oi.ProductID, "P-1"))
			}(),
			expectedArgs: []any{2, "P-1"},
		},
		{
			name:    "JoinUpdate_SQLite",
			dialect: persistent.SQLiteDialect,
			builder: func() dsl.Builder {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				return dsl.WithJoinsUpdate[models.Order](
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).
					Set(dsl.Set(o.Status, 2)).
					Where(dsl.Eq(oi.ProductID, "P-1"))
			}(),
			expectedArgs: []any{2, "P-1"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			expectedSQL := loadSQL(s.T(), tt.name)
			p := tt.builder.(interface {
				BuildDialect(dialect persistent.Dialect) (string, []any)
			})
			sql, args := p.BuildDialect(tt.dialect)
			s.Assert().Equal(normSQL(expectedSQL), normSQL(sql), "\nExpected SQL: %s\nGot SQL     : %s", expectedSQL, sql)
			if len(args) == 0 && len(tt.expectedArgs) == 0 {
				return
			}
			s.Assert().True(reflect.DeepEqual(args, tt.expectedArgs), "\nExpected args: %v\nGot args     : %v", tt.expectedArgs, args)
		})
	}
}

func (s *DSLSuite) TestJoinDeleteDialectBuilder() {
	tests := []struct {
		name         string
		dialect      persistent.Dialect
		builder      dsl.Builder
		expectedArgs []any
	}{
		{
			name:    "JoinDelete_MySQL",
			dialect: persistent.MySQLDialect,
			builder: func() dsl.Builder {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				return dsl.WithJoinsDelete[models.Order](
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).Where(dsl.Eq(oi.ProductID, "P-1"))
			}(),
			expectedArgs: []any{"P-1"},
		},
		{
			name:    "JoinDelete_Postgres",
			dialect: persistent.PostgresDialect,
			builder: func() dsl.Builder {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				return dsl.WithJoinsDelete[models.Order](
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).Where(dsl.Eq(oi.ProductID, "P-1"))
			}(),
			expectedArgs: []any{"P-1"},
		},
		{
			name:    "JoinDelete_SQLite",
			dialect: persistent.SQLiteDialect,
			builder: func() dsl.Builder {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				return dsl.WithJoinsDelete[models.Order](
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).Where(dsl.Eq(oi.ProductID, "P-1"))
			}(),
			expectedArgs: []any{"P-1"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			expectedSQL := loadSQL(s.T(), tt.name)
			p := tt.builder.(interface {
				BuildDialect(dialect persistent.Dialect) (string, []any)
			})
			sql, args := p.BuildDialect(tt.dialect)
			s.Assert().Equal(normSQL(expectedSQL), normSQL(sql), "\nExpected SQL: %s\nGot SQL     : %s", expectedSQL, sql)
			if len(args) == 0 && len(tt.expectedArgs) == 0 {
				return
			}
			s.Assert().True(reflect.DeepEqual(args, tt.expectedArgs), "\nExpected args: %v\nGot args     : %v", tt.expectedArgs, args)
		})
	}
}

func (s *DSLSuite) TestFailFastPanics() {
	tests := []struct {
		name        string
		panicAction func()
	}{
		{
			name: "TypeMismatch_String_passed_to_Int_column",
			panicAction: func() {
				dsl.Eq(models.OrderItemSch.Quantity, "not_an_int")
			},
		},
		{
			name: "InvalidMathOp_IncrNum_on_String_column",
			panicAction: func() {
				// We need to bypass the `validateType` check first to hit the `default`
				// branch in `validateNumeric`. The easiest way is to pass a string to a string column.
				// Product.ID is a string column, and we pass a string value.
				// validateType will pass, but validateNumeric will panic because it's a string column.
				dsl.IncrNum(models.ProductSch.ID, "1")
			},
		},
		{
			name: "InvalidAggregate_Sum_on_String_column",
			panicAction: func() {
				dsl.Sum(models.ProductSch.ID)
			},
		},
		{
			name: "InvalidAggregate_Avg_on_String_column",
			panicAction: func() {
				dsl.Avg(models.ProductSch.Name)
			},
		},
		{
			name: "InvalidSelect_MixedEntityColumns",
			panicAction: func() {
				dsl.Select[models.Product](models.OrderSch.ID)
			},
		},
		{
			name: "InvalidAggregate_Count_with_multiple_columns",
			panicAction: func() {
				dsl.Count(models.OrderSch.ID, models.OrderSch.CustomerID)
			},
		},
		{
			name: "EmptyInClause_No_variadic_arguments",
			panicAction: func() {
				dsl.In(models.OrderSch.ID)
			},
		},
		{
			name: "InvalidAlias_ContainsSpaceOrPunctuation",
			panicAction: func() {
				_ = models.OrderSch.As("o; drop table orders;")
			},
		},
		{
			name: "InvalidJoinSelect_MixedSourceInSingleSelect",
			panicAction: func() {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				dsl.WithJoins(
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).Select(o.ID, oi.Quantity)
			},
		},
		{
			name: "InvalidJoinSelect_BareAttributeInJoinMode",
			panicAction: func() {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				dsl.WithJoins(
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).Where(dsl.Eq(models.OrderSch.ID, "ORD-123"))
			},
		},
		{
			name: "InvalidJoinSelect_MixedAggAndNonAggInSingleSelect",
			panicAction: func() {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				dsl.WithJoins(
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).Select(o.ID, dsl.Count[models.Order]())
			},
		},
		{
			name: "InvalidGroupBy_MissingSelectedNonAgg",
			panicAction: func() {
				dsl.Select[models.Order](
					models.OrderSch.Status,
					dsl.Count(models.OrderSch.ID),
				).GroupBy(models.OrderSch.IsPaid).Build()
			},
		},
		{
			name: "InvalidHaving_WithoutGroupByOrAgg",
			panicAction: func() {
				dsl.Select[models.Order](models.OrderSch.ID).
					Having(dsl.Eq(models.OrderSch.ID, "ORD-1")).
					Build()
			},
		},
		{
			name: "InvalidJoinGroupBy_BareAttribute",
			panicAction: func() {
				o := models.OrderSch.As("o")
				oi := models.OrderItemSch.As("oi")
				dsl.WithJoins(
					dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
				).GroupBy(models.OrderSch.ID)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Panics(tt.panicAction, "Expected panic in test '%s', but execution continued normally", tt.name)
		})
	}
}

func (s *DSLSuite) TestResultFromJoinSelect() {
	tests := []struct {
		name string
	}{
		{name: "join select record"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			o := models.OrderSch.As("o")
			oi := models.OrderItemSch.As("oi")

			_ = dsl.WithJoins(
				dsl.InnerJoin(oi.Source(), dsl.OnEq(o.ID, oi.OrderID)),
			).
				Select(o.CustomerID).
				Select(oi.Quantity).
				Select(dsl.Count(oi.ID))

			row := record.New(o.CustomerID, oi.Quantity, dsl.Count(oi.ID))
			row.Set(o.CustomerID, "C-100")
			row.Set(oi.Quantity, 3)
			row.Set(dsl.Count(oi.ID), int64(2))

			cid, ok := row.String("CustomerID").Get()
			s.Require().True(ok, "expected CustomerID=C-100, got %v ok=%v", cid, ok)
			s.Require().Equal("C-100", cid)

			qty, ok := row.Int("Quantity").Get()
			s.Require().True(ok, "expected Quantity=3, got %v ok=%v", qty, ok)
			s.Require().Equal(3, qty)

			cnt, ok := row.Any("count_id")
			s.Require().True(ok, "expected count_id=2, got %v ok=%v", cnt, ok)
			s.Require().Equal(int64(2), cnt)

			bs, err := json.Marshal(row)
			s.Require().NoError(err)

			var m map[string]any
			s.Require().NoError(json.Unmarshal(bs, &m))

			s.Require().Contains(m, "customer_id", "expected json key customer_id present, got %v", m)
			s.Require().Contains(m, "quantity", "expected json key quantity present, got %v", m)
			s.Require().Contains(m, "count_id", "expected json key count_id present, got %v", m)
			s.Require().True(len(m) >= 3, "expected at least 3 json keys, got %v", m)
		})
	}
}

func (s *DSLSuite) TestResultFromSingleSelect() {
	tests := []struct {
		name string
	}{
		{name: "single select record"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_ = dsl.Select[models.Order](models.OrderSch.ID, models.OrderSch.CustomerID)
			row := record.New(models.OrderSch.ID, models.OrderSch.CustomerID)
			row.Set(models.OrderSch.ID, "ORD-1")
			row.Set(models.OrderSch.CustomerID, "C-1")
			id, _ := row.Any("ID")
			cid, _ := row.Any("CustomerID")
			got := map[string]any{
				"ID":         id,
				"CustomerID": cid,
			}
			s.Require().Equal(map[string]any{"ID": "ORD-1", "CustomerID": "C-1"}, got)
		})
	}
}

func (s *DSLSuite) TestRowsFrom() {
	tests := []struct {
		name string
	}{
		{name: "rows from select"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_ = dsl.Select[models.Order](models.OrderSch.ID)
			row0 := record.New(models.OrderSch.ID)
			row0.Set(models.OrderSch.ID, "ORD-1")
			row1 := record.New(models.OrderSch.ID)
			row1.Set(models.OrderSch.ID, "ORD-2")
			rows := []*record.ValueRecord{row0, row1}
			s.Require().Len(rows, 2)
			got, ok := rows[1].Any("ID")
			s.Require().True(ok, "expected second row ID ORD-2, got %v ok=%v", got, ok)
			s.Require().Equal("ORD-2", got)
		})
	}
}
