package queryexec

import (
	"time"

	"metagraph-db/lib/query"
)

// One profile belongs to one read snapshot. Timings and work are inclusive
// of child operations, as the executor pushes each row through callbacks.
type profileOperator uint8

const (
	profileTotal profileOperator = iota
	profilePrepare
	profileRead
	profileSource
	profileMatch
	profileFilter
	profileSort
	profileAggregate
	profileProject
	profileAttribute
	profileCount
)

var profileNames = [profileCount]string{
	profileTotal: "Query", profilePrepare: "Prepare", profileRead: "ReadRows", profileSource: "Source", profileMatch: "Match", profileFilter: "Filter", profileSort: "Sort",
	profileAggregate: "AggregateOrDistinct", profileProject: "ProjectCell", profileAttribute: "LoadAttribute",
}

type operatorProfile struct {
	calls, rows, work int
	elapsed           time.Duration
	peakBytes         int
}

type queryProfile [profileCount]operatorProfile

func (e *execution) measure(op profileOperator) func() {
	start, work := time.Now(), e.work
	stats := &e.profile[op]
	stats.calls++
	return func() {
		stats.elapsed += time.Since(start)
		stats.work += e.work - work
	}
}

func (e *execution) countOutput(op profileOperator, yield func(bindings) error) func(bindings) error {
	return func(row bindings) error {
		e.profile[op].rows++
		return yield(row)
	}
}

func (e *execution) executeProfile(plan *query.Plan) (Result, error) {
	// Preparation is already complete. Include it in the top-level totals
	// once, without charging again when collecting the report.
	e.profile[profileTotal].elapsed = e.profile[profilePrepare].elapsed
	e.profile[profileTotal].work = e.profile[profilePrepare].work
	finish := e.measure(profileTotal)
	result, err := e.execute(plan)
	finish()
	if err != nil {
		return Result{}, err
	}
	e.profile[profileTotal].rows = len(result.Rows)
	for _, row := range result.Rows {
		if err := e.ctx.Err(); err != nil {
			return Result{}, err
		}
		e.profile[profileTotal].peakBytes += 2 + 4*len(row)
		for _, c := range row {
			e.profile[profileTotal].peakBytes += c.payloadBytes()
			if c.Path != nil {
				e.profile[profileTotal].peakBytes += c.Path.minBytes()
			}
		}
	}
	physical := plan.ExplainWithOrderedEntityKeys(e.db.HasOrderedEntityKeys()).Physical
	report := Result{Columns: []string{"operator", "calls", "rows", "work", "elapsed_ns", "bytes", "physical_plan"}}
	number := func(i int) Cell { return Cell{Type: query.TYPE_INTEGER, Int64: int64(i)} }
	for i, op := range e.profile {
		if op.calls == 0 {
			continue
		}
		bytes, details := Cell{Type: query.TYPE_NULL, Null: true}, Cell{Type: query.TYPE_NULL, Null: true}
		switch profileOperator(i) {
		case profileTotal:
			details = Cell{Type: query.TYPE_STRING, String: physical}
			bytes = number(op.peakBytes)
		case profileAggregate, profileSort:
			bytes = number(op.peakBytes)
		}
		report.Rows = append(report.Rows, []Cell{
			{Type: query.TYPE_STRING, String: profileNames[i]}, number(op.calls), number(op.rows), number(op.work),
			{Type: query.TYPE_INTEGER, Int64: op.elapsed.Nanoseconds()}, bytes, details,
		})
	}
	return report, nil
}
