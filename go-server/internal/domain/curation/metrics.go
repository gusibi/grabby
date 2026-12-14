package curation

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

type Metrics struct {
	Known                                               uint8 `json:",omitempty"`
	Platform, Author                                    string
	Views, Likes, Saves, Replies, Score, Shares, Quotes int
}

func metric(raw any) int {
	if n, ok := raw.(float64); ok {
		return int(n)
	}
	s, _ := raw.(string)
	s = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), ",", ""))
	factor := 1
	for k, n := range map[string]int{"万": 10000, "千": 1000, "k": 1000, "m": 1000000} {
		if strings.HasSuffix(s, k) {
			factor = n
			s = strings.TrimSuffix(s, k)
			break
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int(n * float64(factor))
}

func PublicMetrics(raw string) string {
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return ""
	}
	var out Metrics
	out.Platform, _ = m["platform"].(string)
	out.Author, _ = m["author"].(string)
	if _, ok := m["tweet_id"]; ok {
		out.Platform = "twitter"
	}
	if _, ok := m["channel_id"]; ok {
		out.Platform = "youtube"
		out.Author, _ = m["channel"].(string)
	}
	out.Views = metric(m["view_count"])
	out.Likes = max(metric(m["like_count"]), metric(m["liked_count"]), metric(m["favorite_count"]))
	out.Saves = max(metric(m["collected_count"]), metric(m["bookmark_count"]))
	out.Shares = max(metric(m["retweet_count"]), metric(m["share_count"]))
	out.Quotes = metric(m["quote_count"])
	out.Score = metric(m["score"])
	out.Replies = max(metric(m["reply_count"]), metric(m["comment_count"]), metric(m["num_comments"]))
	for index, keys := range [][]string{{"view_count"}, {"like_count", "liked_count", "favorite_count"}, {"reply_count", "comment_count", "num_comments"}, {"collected_count", "bookmark_count"}, {"retweet_count", "share_count", "quote_count"}} {
		for _, key := range keys {
			if m[key] != nil && m[key] != "" {
				out.Known |= 1 << index
				break
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}
func ReadMetrics(raw, link string) Metrics {
	var m Metrics
	_ = json.Unmarshal([]byte(raw), &m)
	u, err := url.Parse(link)
	if err == nil {
		h := strings.ToLower(u.Hostname())
		for host, p := range map[string]string{"x.com": "twitter", "twitter.com": "twitter", "youtu.be": "youtube", "youtube.com": "youtube", "tiktok.com": "tiktok", "reddit.com": "reddit", "xiaohongshu.com": "xiaohongshu", "douyin.com": "douyin"} {
			if h == host || strings.HasSuffix(h, "."+host) {
				m.Platform = p
				break
			}
		}
	}
	switch strings.ToLower(m.Platform) {
	case "twitter", "x":
		m.Platform = "X"
	case "youtube":
		m.Platform = "YouTube"
	case "reddit":
		m.Platform = "Reddit"
	case "tiktok":
		m.Platform = "TikTok"
	case "xiaohongshu", "xhs":
		m.Platform = "小红书"
	case "douyin":
		m.Platform = "抖音"
	default:
		m.Platform = "Web"
	}
	return m
}
