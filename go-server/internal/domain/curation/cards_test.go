package curation

import (
	"strings"
	"testing"
)

func TestSplitAndJoinThreadCards(t *testing.T) {
	raw := "1/ 第一条钩子\n\n2/ 第二条要点\n补充一行\n\n3/ 第三条收尾"
	cards := SplitDraftCards("Title", raw, "X", "article")
	if len(cards) != 3 {
		t.Fatalf("expected 3 thread cards, got %d: %+v", len(cards), cards)
	}
	if cards[0].Heading != "1/3" || cards[1].Body != "第二条要点\n补充一行" {
		t.Fatalf("unexpected cards: %+v", cards)
	}
	joined := JoinDraftCards(cards, "X", "article")
	if joined != raw {
		t.Fatalf("roundtrip mismatch:\ngot:  %q\nwant: %q", joined, raw)
	}
}

func TestSplitAndJoinXHSCards(t *testing.T) {
	raw := "## P1 封面标题\n副标题\n\n## 第一条\n内容一\n\n## 第二条\n内容二\n\n#AI #工具"
	cards := SplitDraftCards("封面标题", raw, "小红书", "post")
	if len(cards) != 3 {
		t.Fatalf("expected 3 XHS cards, got %d: %+v", len(cards), cards)
	}
	joined := JoinDraftCards(cards, "小红书", "post")
	if !strings.Contains(joined, "内容一") || !strings.Contains(joined, "#AI #工具") {
		t.Fatalf("unexpected joined XHS draft: %q", joined)
	}
}

func TestCheckDraftQuality(t *testing.T) {
	issues := CheckDraftQuality("这是一个明显超过二十个汉字长度限制的小红书测试标题", "正文没有标签，而且包含证据说明：未独立核验。", "小红书", "post")
	if len(issues) < 3 {
		t.Fatalf("expected >=3 issues (title len, missing tag, meta phrase), got %v", issues)
	}
	threadIssues := CheckDraftQuality("", "1/ "+strings.Repeat("测", 140)+"\n\n2/ 正常长度", "X", "article")
	if len(threadIssues) != 1 || !strings.Contains(threadIssues[0], "第 1 条") {
		t.Fatalf("expected thread card 1 overflow warning, got %v", threadIssues)
	}
}
