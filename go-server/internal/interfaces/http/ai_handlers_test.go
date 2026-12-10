package httpiface

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"go-server/internal/infrastructure/sqlite"
)

func TestHandleDailyReturnsStructuredContentWithoutReportWrapper(t *testing.T) {
	db, err := sqlite.NewDatabase(":memory:")
	if err != nil {
		t.Fatalf("NewDatabase returned error: %v", err)
	}
	defer db.Close()

	generatedAt := time.Date(2026, 6, 13, 1, 0, 0, 0, time.UTC)
	report := sqlite.AIDailyReport{
		ReportDate:        "2026-06-13",
		ReportType:        "morning",
		Title:             "Morning Report",
		Content:           `{"title":"Grabby AI 日报","date":"2026-06-13","editor":"Agnes","sections":{"headline":{"title":"今日头条","items":[{"title":"News","summary":"Summary","source":"Source","link":"https://example.com"}]}}}`,
		TotalItems:        10,
		QualityItems:      3,
		CategoriesSummary: `{"AI":3}`,
		ModelUsed:         "custom/agnes",
		GeneratedAt:       generatedAt,
	}
	if err := db.InsertAIDailyReport(report); err != nil {
		t.Fatalf("InsertAIDailyReport returned error: %v", err)
	}

	handler := NewAIHandlers(db, nil, nil, nil, nil, zap.NewNop())
	req := httptest.NewRequest(http.MethodGet, "/open/api/ai/daily?date=2026-06-13&type=morning", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)

	if err := handler.HandleDaily(c); err != nil {
		t.Fatalf("HandleDaily returned error: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}

	for _, key := range []string{"report", "html_content", "content"} {
		if _, ok := body[key]; ok {
			t.Fatalf("response should not include %q: %+v", key, body)
		}
	}
	if body["success"] != true {
		t.Fatalf("expected success=true, got %+v", body["success"])
	}
	if body["report_type"] != "morning" || body["model_used"] != "custom/agnes" {
		t.Fatalf("missing report metadata: %+v", body)
	}
	if generatedAtValue, ok := body["generated_at"].(string); !ok || generatedAtValue == "" {
		t.Fatalf("expected generated_at metadata, got %+v", body["generated_at"])
	}
	sections, ok := body["sections"].(map[string]any)
	if !ok {
		t.Fatalf("expected top-level sections object, got %+v", body["sections"])
	}
	headline, ok := sections["headline"].(map[string]any)
	if !ok || headline["title"] != "今日头条" {
		t.Fatalf("expected headline section, got %+v", sections["headline"])
	}
}

// Regression test: reports written as Markdown prose used to be rejected with
// a 500 ("Invalid daily report content") because the handler assumed JSON.
// They must come back as a markdown payload the UI can render.
func TestHandleDailyReturnsMarkdownReports(t *testing.T) {
	db, err := sqlite.NewDatabase(":memory:")
	if err != nil {
		t.Fatalf("NewDatabase returned error: %v", err)
	}
	defer db.Close()

	const markdown = "# Grabby AI 早报 · 2026-11-04\n\n本次时间范围内共抓取 271 条资讯。"
	if err := db.InsertAIDailyReport(sqlite.AIDailyReport{
		ReportDate:  "2026-11-04",
		ReportType:  "morning",
		Title:       "Grabby AI 早报 · 2026-11-04",
		Content:     markdown,
		TotalItems:  271,
		ModelUsed:   "system",
		GeneratedAt: time.Date(2026, 11, 4, 7, 20, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("InsertAIDailyReport returned error: %v", err)
	}

	handler := NewAIHandlers(db, nil, nil, nil, nil, zap.NewNop())
	req := httptest.NewRequest(http.MethodGet, "/open/api/ai/daily?date=2026-11-04&type=morning", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)

	if err := handler.HandleDaily(c); err != nil {
		t.Fatalf("HandleDaily returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if payload["format"] != "markdown" {
		t.Errorf("expected format=markdown, got %v", payload["format"])
	}
	if payload["content"] != markdown {
		t.Errorf("content mismatch: got %v", payload["content"])
	}
	if payload["success"] != true {
		t.Errorf("expected success=true, got %v", payload["success"])
	}
	if payload["total_items"] != float64(271) {
		t.Errorf("expected total_items=271, got %v", payload["total_items"])
	}
}

func TestTaskLogsFilterByDigest(t *testing.T) {
	db, err := sqlite.NewDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, row := range [][2]string{
		{"daily_report", "2026-12-08 · morning"},
		{"tts_podcast", "2026-12-08-morning"},
		{"r2_publish", "2026-12-08-morning"},
		{"r2_publish", "2026-12-08-evening"},
		{"tts_podcast", "2026-12-07-morning"},
	} {
		if _, err := db.StartTaskLog(row[0], row[1], "manual"); err != nil {
			t.Fatal(err)
		}
	}
	handler := NewAIHandlers(db, nil, nil, nil, nil, zap.NewNop())
	for _, tt := range []struct {
		query string
		want  int
	}{
		{"", 5},
		{"?date=2026-12-08&report_type=morning", 3},
		{"?date=2026-12-08&report_type=morning&type=r2_publish", 1},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/ai/task-logs"+tt.query, nil)
		rec := httptest.NewRecorder()
		if err := handler.HandleTaskLogs(echo.New().NewContext(req, rec)); err != nil {
			t.Fatal(err)
		}
		var body struct {
			Logs []sqlite.TaskLog `json:"logs"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusOK || len(body.Logs) != tt.want {
			t.Fatalf("%s: status %d, got %d logs, want %d", tt.query, rec.Code, len(body.Logs), tt.want)
		}
	}
}
