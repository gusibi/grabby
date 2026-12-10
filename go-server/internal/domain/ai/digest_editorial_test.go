package ai

import "testing"

func TestStripDigestPersonalization(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"政策可能影响投资。你近期点赞国乒赛事，本条与体育兴趣无直接关系。行业关注细则。", "政策可能影响投资。行业关注细则。"},
		{"这是宏观政策信号，影响资本市场预期；与您近期关注的国乒赛事无直接关系，但会影响投资与就业。", "这是宏观政策信号，影响资本市场预期；会影响投资与就业。"},
		{"与您近期点赞的赛事直接相关，且提供赛事价值与奥运设项的权威定调。", "提供赛事价值与奥运设项的权威定调。"},
		{"研究提供运动机制的新证据，和您对体育竞技的关注存在弱关联；但样本规模有限。", "研究提供运动机制的新证据，样本规模有限。"},
		{"企业可能调整投资；与您的乒乓球兴趣关联很低。", "企业可能调整投资。"},
		{"该平台允许用户点赞与收藏。读者可订阅行业更新。用户的关注度上升。", "该平台允许用户点赞与收藏。读者可订阅行业更新。用户的关注度上升。"},
	} {
		if got := StripDigestPersonalization(tc.input); got != tc.want {
			t.Errorf("StripDigestPersonalization(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
