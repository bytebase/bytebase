package db

import (
	"strings"

	odriver "github.com/bytebase/omni/driver"
	"github.com/pkg/errors"
)

// Prober is a driver's probe: the statement a rule runs to read the engine's
// plan or dry run, in a transaction the driver rolls back.
type Prober = odriver.Prober

// ProbePlan is result read as one JSON plan: every text cell of every row, in
// order, for an engine that splits its plan across rows.
func ProbePlan(result *odriver.Result) (string, error) {
	var plan strings.Builder
	cells := 0
	if result != nil {
		for _, row := range result.Rows {
			for _, cell := range row {
				switch cell.Kind {
				case odriver.String:
					plan.WriteString(cell.String)
				case odriver.Bytes:
					plan.Write(cell.Bytes)
				default:
					continue
				}
				cells++
			}
		}
	}
	if cells == 0 {
		return "", errors.New("the probe result has no cell to read as a plan")
	}
	return plan.String(), nil
}

// RowEstimator is a driver's planner estimate of the rows a change modifies.
type RowEstimator = odriver.RowEstimator

// ColumnExtraLookup is a driver's read of one column's catalog extra.
type ColumnExtraLookup = odriver.ColumnExtraLookup

// ProberOf returns the driver's probe, or nil when the driver has none.
func ProberOf(driver Driver) Prober {
	prober, ok := As[Prober](driver)
	if !ok {
		return nil
	}
	return prober
}

// As returns v as a T, looking also through the values v's Unwrap() []any
// returns. A driver that adapts another names the capabilities it has that way,
// so a capability is asked for with As rather than a type assertion.
func As[T any](v any) (T, bool) {
	if t, ok := v.(T); ok {
		return t, true
	}
	if u, ok := v.(interface{ Unwrap() []any }); ok {
		for _, inner := range u.Unwrap() {
			if t, ok := inner.(T); ok {
				return t, true
			}
		}
	}
	var zero T
	return zero, false
}
