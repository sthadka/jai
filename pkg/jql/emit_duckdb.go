package jql

import (
	"fmt"
	"strings"
)

// duckdbEmitter produces the DuckDB leaf spellings. The dashboard ATTACHes the
// SQLite file under the `jai` alias, so the physical table is `jai.issues`.
// Columns are read as VARCHAR (sqlite_all_varchar), so date/number predicates
// cast explicitly (design §8.8, §16.3).
type duckdbEmitter struct{}

// tableName returns the ATTACH-qualified issues table.
func (duckdbEmitter) tableName() string { return "jai.issues" }

// numericCompare casts the column to DOUBLE for an ordered numeric comparison.
func (duckdbEmitter) numericCompare(col, op, num string) string {
	return fmt.Sprintf("TRY_CAST(%s AS DOUBLE) %s %s", col, op, num)
}

// dateCompareRelative compares a timestamp column against engine-side date math,
// e.g. `TRY_CAST(created AS TIMESTAMP) < (CURRENT_TIMESTAMP - INTERVAL 90 DAY)`.
func (duckdbEmitter) dateCompareRelative(col, op string, ds *DateSpec) string {
	amt, unit, _ := intervalUnit(ds.Unit, ds.Amount)
	rhs := fmt.Sprintf("(CURRENT_TIMESTAMP %s INTERVAL %d %s)", intervalSign(ds), amt, unit)
	return fmt.Sprintf("TRY_CAST(%s AS TIMESTAMP) %s %s", col, op, rhs)
}

// dateCompareLiteral compares a timestamp column against a concrete timestamp
// literal (resolved now()/startOf* anchor or an absolute date).
func (duckdbEmitter) dateCompareLiteral(col, op, ts string) string {
	return fmt.Sprintf("TRY_CAST(%s AS TIMESTAMP) %s TIMESTAMP %s", col, op, quote(ts))
}

// textContains renders a case-insensitive substring match via ILIKE.
func (duckdbEmitter) textContains(col, pat string, negate bool) string {
	like := "ILIKE"
	if negate {
		like = "NOT ILIKE"
	}
	return fmt.Sprintf("%s %s %s", col, like, quote("%"+pat+"%"))
}

// arrayContains tests membership in a JSON-array column by casting it to a
// VARCHAR list and using list_contains.
func (duckdbEmitter) arrayContains(col, val string) string {
	return fmt.Sprintf("list_contains(CAST(%s AS JSON)::VARCHAR[], %s)", col, quote(val))
}

// arrayContainsAny tests membership against a list of values in DuckDB.
func (e duckdbEmitter) arrayContainsAny(col string, vals []string) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = e.arrayContains(col, v)
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

// priorityRankExpr orders the priority column by the synced Jira rank from the
// attached jai.priorities table. TRY_CAST because sqlite_all_varchar scans the
// rank column as VARCHAR; MIN() keeps the scalar subquery unconditionally
// single-row even if duplicate priority names ever appear; values absent from
// the table yield NULL, which the ORDER BY positions with NULLS LAST.
func (duckdbEmitter) priorityRankExpr(col string) string {
	return fmt.Sprintf("(SELECT MIN(TRY_CAST(p.rank AS BIGINT)) FROM jai.priorities p WHERE p.name = %s)", col)
}
