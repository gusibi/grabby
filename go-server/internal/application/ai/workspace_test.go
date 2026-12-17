package ai

import (
	"strings"
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
)

func TestWorkspaceEvidence(t *testing.T) {
	refs := []curation.Evidence{{ID: 42}}
	for _, ids := range []string{"[]", "[0]", "[1,2]", "[-1]"} {
		if _, err := parseWorkspace(`{"title":"A","reason":"B","draft":"C","citations":`+ids+"}", refs); err == nil {
			t.Errorf("accepted %s", ids)
		}
	}
	r, err := parseWorkspace(`{"title":"A","reason":"B","draft":"C","citations":[1,1]}`, refs)
	if err != nil || len(r.Evidence) != 1 || r.Evidence[0].ID != 42 {
		t.Fatal("citation mapping failed")
	}
}

func TestCleanMaterialText(t *testing.T) {
	raw := "<p>第一段 &amp; 测试</p>\n<p>[\n\n](https://x.com/foo/media/123)</p>\n\n\n\n<div>第二段<br/>换行</div>"
	got := cleanMaterialText(raw)
	if strings.Contains(got, "<p>") || strings.Contains(got, "](https://") {
		t.Fatalf("noise remained: %q", got)
	}
	if !strings.Contains(got, "第一段 & 测试") || !strings.Contains(got, "第二段\n换行") {
		t.Fatalf("unexpected cleaned text: %q", got)
	}
}

func TestAllocateMaterialBudgets(t *testing.T) {
	// One short summary (400) + one long X article (17000): the long article
	// should receive the full 16000 single-item cap instead of being capped at 4000.
	got := allocateMaterialBudgets([]int{400, 17000}, 24000)
	if len(got) != 2 || got[0] != 400 || got[1] != 16000 {
		t.Fatalf("unexpected budgets: %v", got)
	}
}

func TestBuildDraftMaterialsIncludesMetadata(t *testing.T) {
	pub := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	items := []*item.ScrapedItem{{
		ID:           10,
		Title:        "Pixel art guide",
		OriginSource: "X · @kalasoo",
		URL:          "https://x.com/kalasoo/status/1",
		Content:      "<p>Hello world</p>",
		PublishedAt:  &pub,
		Metadata:     `{"author":"kalasoo","author_name":"Ming Yin","view_count":33771,"favorite_count":286,"media":["https://pbs.twimg.com/media/a.jpg"]}`,
	}}
	mats, refs, total := buildDraftMaterials(items)
	if len(mats) != 1 || len(refs) != 1 || total == 0 {
		t.Fatalf("unexpected outputs: mats=%d refs=%d total=%d", len(mats), len(refs), total)
	}
	if mats[0]["author"] != "Ming Yin (@kalasoo)" {
		t.Fatalf("expected formatted author, got %v", mats[0]["author"])
	}
	if stats, _ := mats[0]["stats"].(string); !strings.Contains(stats, "阅读 33771") {
		t.Fatalf("expected readable stats, got %q", stats)
	}
	if media, _ := mats[0]["media"].([]string); len(media) != 1 {
		t.Fatalf("expected media url, got %v", mats[0]["media"])
	}
}

func TestParseWorkspaceDraftAndFallbacks(t *testing.T) {
	refs := []curation.Evidence{{ID: 1, Title: "T1", URL: "https://example.com/1"}}
	brief := &factBrief{Unverified: []string{"核实“一天做出”"}, Citations: []int{1}}
	raw := `{"title":"主标题","title_options":["主标题","备选一","备选二","备选一"],"reason":"角度","draft":"正文内容","checks":[],"citations":[]}`
	r, err := parseWorkspaceDraft(raw, refs, brief)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(r.TitleOptions) != 3 {
		t.Fatalf("expected deduped 3 title options, got %v", r.TitleOptions)
	}
	if len(r.Checks) != 1 || r.Checks[0] != "核实“一天做出”" {
		t.Fatalf("expected brief unverified fallback, got %v", r.Checks)
	}
	if len(r.Evidence) != 1 || r.Evidence[0].ID != 1 {
		t.Fatalf("expected brief citation fallback, got %v", r.Evidence)
	}
}

func TestResolveRewritePreset(t *testing.T) {
	cur := curation.Result{Platform: "X", Format: "post"}
	p, f, instr := resolveRewritePreset(curation.RewriteRequest{Instruction: "to_xhs"}, cur)
	if p != "小红书" || f != "post" || !strings.Contains(instr, "小红书") {
		t.Fatalf("unexpected preset result: %s %s %s", p, f, instr)
	}
	p, f, _ = resolveRewritePreset(curation.RewriteRequest{Instruction: "to_x_thread"}, cur)
	if p != "X" || f != "article" {
		t.Fatalf("expected X thread, got %s %s", p, f)
	}
	p, f, _ = resolveRewritePreset(curation.RewriteRequest{Instruction: "to_wechat"}, cur)
	if p != "公众号" || f != "article" {
		t.Fatalf("expected 公众号 article, got %s %s", p, f)
	}
}
