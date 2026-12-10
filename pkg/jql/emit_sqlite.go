package jql

import (
	"fmt"
	"strings"
)

// sqliteEmitter produces the SQLite leaf spellings used by the `jai query` CLI.
// SQLite runs directly against jai.db, so the table is the unqualified `issues`.
// SQLite's typing is lax (CAST AS REAL), LIKE is case-insensitive for ASCII by
// default, and JSON arrays are walked with json_each (design §8.3, §16.3).
type sqliteEmitter struct{}

// tableName returns the unqualified issues table.
func (sqliteEmitter) tableName() string { return "issues" }

// numericCompare emits a direct numeric comparison so SQLite can use B-tree
// indexes on numeric columns (REAL/INTEGER) without defeating them via CAST.
func (sqliteEmitter) numericCompare(col, op, num string) string {
	return fmt.Sprintf("%s %s %s", col, op, num)
}

// dateCompareRelative compares the column against SQLite's datetime() date math,
// e.g. `created < datetime('now','-90 day')`. SQLite stores ISO-8601 text, so a
// direct lexical comparison is correct.
func (sqliteEmitter) dateCompareRelative(col, op string, ds *DateSpec) string {
	amt, _, unit := intervalUnit(ds.Unit, ds.Amount)
	modifier := fmt.Sprintf("%s%d %s", intervalSign(ds), amt, unit)
	return fmt.Sprintf("%s %s datetime('now',%s)", col, op, quote(modifier))
}

// dateCompareLiteral compares the column against a concrete timestamp literal
// (resolved now()/startOf* anchor or an absolute date).
func (sqliteEmitter) dateCompareLiteral(col, op, ts string) string {
	return fmt.Sprintf("%s %s %s", col, op, quote(ts))
}

// textContains renders a substring match via LIKE (case-insensitive for ASCII).
func (sqliteEmitter) textContains(col, pat string, negate bool) string {
	like := "LIKE"
	if negate {
		like = "NOT LIKE"
	}
	return fmt.Sprintf("%s %s %s", col, like, quote("%"+pat+"%"))
}

// arrayContains tests membership in a JSON-array column by walking it with
// json_each.
func (sqliteEmitter) arrayContains(col, val string) string {
	return fmt.Sprintf("EXISTS (SELECT 1 FROM json_each(%s) WHERE value = %s)", col, quote(val))
}

// arrayContainsAny tests membership against a list of values in a single
// json_each pass over col.
func (sqliteEmitter) arrayContainsAny(col string, vals []string) string {
	if len(vals) == 1 {
		return fmt.Sprintf("EXISTS (SELECT 1 FROM json_each(%s) WHERE value = %s)", col, quote(vals[0]))
	}
	quoted := make([]string, len(vals))
	for i, v := range vals {
		quoted[i] = quote(v)
	}
	return fmt.Sprintf("EXISTS (SELECT 1 FROM json_each(%s) WHERE value IN (%s))", col, strings.Join(quoted, ","))
}

// priorityRankExpr orders the priority column by the synced Jira rank from the
// local priorities table. MIN() keeps the scalar subquery unconditionally
// single-row even if duplicate priority names ever appear; values absent from
// the table yield NULL, which the ORDER BY positions with NULLS LAST.
func (sqliteEmitter) priorityRankExpr(col string) string {
	return fmt.Sprintf("(SELECT MIN(p.rank) FROM priorities p WHERE p.name = %s)", col)
}
