package output

import (
	"fmt"
	"testing"
)

func makeBenchRows(n int) ([]string, [][]any) {
	cols := []string{"key", "summary", "status", "priority", "assignee", "story_points"}
	rows := make([][]any, n)
	for i := range n {
		rows[i] = []any{
			fmt.Sprintf("ENG-%d", i+1),
			"Implement performance optimization for query and export pipeline",
			"In Progress",
			"High",
			"Jane Doe",
			int64(i % 13),
		}
	}
	return cols, rows
}

func BenchmarkTable_10k(b *testing.B) {
	cols, rows := makeBenchRows(10000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if s := Table(cols, rows); len(s) == 0 {
			b.Fatal("empty table")
		}
	}
}

func BenchmarkCSV_10k(b *testing.B) {
	cols, rows := makeBenchRows(10000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if s := CSV(cols, rows); len(s) == 0 {
			b.Fatal("empty csv")
		}
	}
}

func BenchmarkOKQuery_10k(b *testing.B) {
	cols, rows := makeBenchRows(10000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if s := OKQuery(cols, rows, 0); len(s) == 0 {
			b.Fatal("empty json")
		}
	}
}
