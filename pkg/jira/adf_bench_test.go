package jira

import (
	"encoding/json"
	"testing"
)

var benchADFDoc = json.RawMessage(`{
	"type": "doc",
	"version": 1,
	"content": [
		{"type": "heading", "attrs": {"level": 2}, "content": [{"type": "text", "text": "Performance Investigation"}]},
		{"type": "paragraph", "content": [
			{"type": "text", "text": "Observed elevated latency in "},
			{"type": "text", "text": "UpsertIssueBundleTx", "marks": [{"type": "code"}]},
			{"type": "text", "text": " and "},
			{"type": "text", "text": "cfdProvider.Compute", "marks": [{"type": "strong"}]},
			{"type": "text", "text": " under 50k issue cohorts."}
		]},
		{"type": "bulletList", "content": [
			{"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "First item with details and context."}]}]},
			{"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "Second item with nested measurements."}]}]},
			{"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "Third item referencing SQLite WAL checkpoints."}]}]}
		]},
		{"type": "codeBlock", "attrs": {"language": "sql"}, "content": [{"type": "text", "text": "SELECT key, summary FROM issues WHERE project = 'ENG' ORDER BY updated DESC LIMIT 50;"}]}
	]
}`)

const benchMarkdown = `## Performance Investigation

Observed elevated latency in ` + "`UpsertIssueBundleTx`" + ` and **cfdProvider.Compute** under 50k issue cohorts.

- First item with details and context.
- Second item with nested measurements.
- Third item referencing SQLite WAL checkpoints.

` + "```sql\nSELECT key, summary FROM issues WHERE project = 'ENG' ORDER BY updated DESC LIMIT 50;\n```"

var benchIssueJSON = []byte(`{"id":"123456","key":"ENG-4242","fields":{"summary":"Optimize query engine","status":{"name":"In Progress","statusCategory":{"name":"In Progress"}},"priority":{"name":"High"},"labels":["perf","backend"],"updated":"2025-02-15T15:30:00.000+0000"}}`)

func BenchmarkADFToPlaintext(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if s := ADFToPlaintext(benchADFDoc); s == "" {
			b.Fatal("empty plaintext")
		}
	}
}

func BenchmarkADFToMarkdown(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if s := ADFToMarkdown(benchADFDoc); s == "" {
			b.Fatal("empty markdown")
		}
	}
}

func BenchmarkMarkdownToADF(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if doc := MarkdownToADF(benchMarkdown); doc == nil {
			b.Fatal("nil ADF doc")
		}
	}
}

func BenchmarkIssueUnmarshal(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		var iss Issue
		if err := json.Unmarshal(benchIssueJSON, &iss); err != nil {
			b.Fatal(err)
		}
	}
}

func TestFlexIDDecodeAndDeepADFDepthGuard(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want FlexID
	}{
		{`{"id":"12345","key":"K-1"}`, "12345"},
		{`{"id":12345,"key":"K-2"}`, "12345"},
		{`{"id":null,"key":"K-3"}`, ""},
	} {
		var iss Issue
		if err := json.Unmarshal([]byte(tc.raw), &iss); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.raw, err)
		}
		if iss.ID != tc.want {
			t.Errorf("unmarshal %s: ID = %q, want %q", tc.raw, iss.ID, tc.want)
		}
	}

	// Build 100-level nested ADF (> maxADFDepth=64): must return without stack overflow.
	var b []byte
	for range 100 {
		b = append(b, `{"type":"blockquote","content":[`...)
	}
	b = append(b, `{"type":"text","text":"deep"}`...)
	for range 100 {
		b = append(b, `]}`...)
	}
	_ = ADFToPlaintext(json.RawMessage(b))
	_ = ADFToMarkdown(json.RawMessage(b))
}
