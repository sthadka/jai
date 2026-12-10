package sync

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sthadka/jai/v7/pkg/jira"
	db "github.com/sthadka/jai/v7/pkg/store"
)

func benchmarkFieldMapAndIssue() (map[string]*db.FieldMapping, *jira.Issue) {
	fieldMap := make(map[string]*db.FieldMapping, 200)
	fieldsJSONMap := map[string]any{
		"summary": "Fix performance bottleneck in query engine",
		"description": map[string]any{
			"type": "doc", "version": 1,
			"content": []any{map[string]any{
				"type":    "paragraph",
				"content": []any{map[string]any{"type": "text", "text": "Detailed issue description with multiple sentences explaining the regression and reproduction steps."}},
			}},
		},
		"project":   map[string]any{"key": "ENG"},
		"issuetype": map[string]any{"name": "Bug"},
		"status":    map[string]any{"name": "In Progress", "statusCategory": map[string]any{"name": "In Progress"}},
		"priority":  map[string]any{"name": "High"},
		"assignee":  map[string]any{"displayName": "Jane Doe", "emailAddress": "jane@example.com"},
		"reporter":  map[string]any{"displayName": "John Smith"},
		"created":   "2025-01-10T12:00:00.000+0000",
		"updated":   "2025-02-15T15:30:00.000+0000",
		"labels":    []string{"perf", "backend", "sqlite"},
		"components": []any{
			map[string]any{"name": "storage"},
			map[string]any{"name": "sync"},
		},
		"issuelinks": []any{
			map[string]any{
				"id":   "1001",
				"type": map[string]any{"inward": "is blocked by", "outward": "blocks"},
				"outwardIssue": map[string]any{
					"key":    "ENG-999",
					"fields": map[string]any{"summary": "Upstream task", "status": map[string]any{"name": "Open"}},
				},
			},
		},
		"comment": map[string]any{
			"comments": []any{
				map[string]any{
					"id":      "c1",
					"author":  map[string]any{"displayName": "Jane Doe", "emailAddress": "jane@example.com"},
					"body":    map[string]any{"type": "doc", "version": 1, "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "Investigating query plan and SQLite index coverage."}}}}},
					"created": "2025-02-01T10:00:00.000+0000",
					"updated": "2025-02-01T10:00:00.000+0000",
				},
			},
		},
		"attachment": []any{
			map[string]any{
				"id": 5001, "filename": "profile.pprof", "size": 42000,
				"mimeType": "application/octet-stream",
				"author":   map[string]any{"displayName": "Jane Doe"},
				"created":  "2025-02-02T10:00:00.000+0000",
				"content":  "https://example.atlassian.net/att/5001",
			},
		},
		"customfield_10020": []any{map[string]any{"id": 42, "name": "Sprint 42", "state": "active"}},
	}
	for i := range 200 {
		id := fmt.Sprintf("customfield_%d", 10100+i)
		fieldMap[id] = &db.FieldMapping{
			JiraID:   id,
			JiraName: fmt.Sprintf("Custom Field %d", i),
			Name:     fmt.Sprintf("custom_%d", i),
			Type:     "text",
			IsCustom: true,
		}
		if i < 40 {
			fieldsJSONMap[id] = fmt.Sprintf("value-%d", i)
		}
	}
	fieldsBytes, err := json.Marshal(fieldsJSONMap)
	if err != nil {
		panic(err)
	}
	return fieldMap, &jira.Issue{ID: "12345", Key: "ENG-123", Fields: fieldsBytes}
}

func BenchmarkDenormalizeBundle(b *testing.B) {
	fieldMap, apiIssue := benchmarkFieldMapAndIssue()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		rawBytes, err := json.Marshal(apiIssue)
		if err != nil {
			b.Fatal(err)
		}
		if _, _, err := Denormalize(rawBytes, fieldMap); err != nil {
			b.Fatal(err)
		}
		_ = ExtractIssueLinks(apiIssue.Key, rawBytes)
		if _, err := ExtractComments(apiIssue.Key, rawBytes); err != nil {
			b.Fatal(err)
		}
		if _, err := ExtractAttachments(apiIssue.Key, rawBytes); err != nil {
			b.Fatal(err)
		}
	}
}
