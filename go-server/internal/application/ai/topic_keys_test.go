package ai

import (
	"testing"

	"go-server/internal/domain/curation"
)

func TestBuildTopicKeyNormalizesVersions(t *testing.T) {
	cases := []struct {
		name string
		in   topicLabel
		want string
	}{
		{
			name: "dots and spaces normalize",
			in:   topicLabel{ID: 1, Entity: "OpenAI", Subject: "GPT 6.3 Astra", Event: "launch", Specificity: 0.9},
			want: "openai:gpt-6-3-astra:release",
		},
		{
			name: "hyphenated version matches dotted version",
			in:   topicLabel{ID: 2, Entity: "openai", Subject: "gpt-6-3-astra", Event: "release", Specificity: 0.9},
			want: "openai:gpt-6-3-astra:release",
		},
		{
			name: "entity prefix is stripped",
			in:   topicLabel{ID: 3, Entity: "deepseek", Subject: "DeepSeek-V4.1-Flash-1214", Event: "release", Specificity: 0.95},
			want: "deepseek:4-1-flash-1214:release",
		},
		{
			name: "release date suffix is preserved",
			in:   topicLabel{ID: 4, Entity: "deepseek", Subject: "v4.1-flash-0115", Event: "release", Specificity: 0.95},
			want: "deepseek:4-1-flash-0115:release",
		},
		{
			name: "leading v is normalized",
			in:   topicLabel{ID: 5, Entity: "deepseek", Subject: "v4.1-flash-1214", Event: "release", Specificity: 0.95},
			want: "deepseek:4-1-flash-1214:release",
		},
		{
			name: "bare version is allowed under entity",
			in:   topicLabel{ID: 8, Entity: "deepseek", Subject: "4.1", Event: "release", Specificity: 0.8},
			want: "deepseek:4-1:release",
		},
		{
			name: "quantized variant stays separate",
			in:   topicLabel{ID: 6, Entity: "unsloth", Subject: "DeepSeek-V4.1-Flash-1214-GGUF", Event: "release", Specificity: 0.9},
			want: "unsloth:deepseek-4-1-flash-1214-gguf:release",
		},
		{
			name: "event alias maps news away from catch-all",
			in:   topicLabel{ID: 7, Entity: "openai", Subject: "gpt-6-3-astra", Event: "news", Specificity: 0.9},
			want: "openai:gpt-6-3-astra:other",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildTopicKey(tc.in.ID, tc.in)
			if got.Key != tc.want {
				t.Fatalf("key = %q, want %q", got.Key, tc.want)
			}
			if got.ParentKey == "" || got.Key[:len(got.ParentKey)] != got.ParentKey {
				t.Fatalf("parent = %q does not prefix key %q", got.ParentKey, got.Key)
			}
		})
	}
}

func TestBuildTopicKeyRejectsBroadSubjects(t *testing.T) {
	bad := []string{"", "model", "agent", "harness", "deepseek", "ai", "16", "v4"}
	for i, subject := range bad {
		got := buildTopicKey(int64(i+1), topicLabel{ID: int64(i + 1), Entity: "deepseek", Subject: subject, Event: "release", Specificity: 0.95})
		if got.Key != "misc:"+itoa(int64(i+1)) {
			t.Errorf("subject %q: key = %q, want misc sentinel", subject, got.Key)
		}
		if got.ParentKey != "" {
			t.Errorf("subject %q: parent = %q, want empty", subject, got.ParentKey)
		}
	}
	// Low specificity is rejected even with a named subject.
	got := buildTopicKey(99, topicLabel{ID: 99, Entity: "openai", Subject: "gpt-6-3-astra", Event: "release", Specificity: 0.3})
	if got.Key != "misc:99" {
		t.Fatalf("low specificity key = %q, want misc:99", got.Key)
	}
	// Missing specificity is inferred from the presence of a version digit.
	got = buildTopicKey(100, topicLabel{ID: 100, Entity: "openai", Subject: "gpt-6-3-astra", Event: "release"})
	if got.Key != "openai:gpt-6-3-astra:release" {
		t.Fatalf("inferred specificity key = %q", got.Key)
	}
}

func TestParseTopicLabelsSkipsUnknownAndDuplicateIDs(t *testing.T) {
	batch := []curation.Evidence{{ID: 1, Title: "a"}, {ID: 2, Title: "b"}}
	raw := `{"items":[
		{"id":1,"entity":"deepseek","subject":"V4.1-Flash-1214","event":"release","specificity":0.95},
		{"id":1,"entity":"openai","subject":"gpt-6.3-astra","event":"release","specificity":0.95},
		{"id":2,"entity":"openai","subject":"model","event":"release","specificity":0.95},
		{"id":3,"entity":"openai","subject":"gpt-6.3-astra","event":"release","specificity":0.95}
	]}`
	keys, err := parseTopicLabels(raw, batch)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 {
		t.Fatalf("got %d keys, want 2", len(keys))
	}
	if keys[1].Key != "deepseek:4-1-flash-1214:release" {
		t.Fatalf("id 1 key = %q", keys[1].Key)
	}
	if keys[2].Key != "misc:2" {
		t.Fatalf("id 2 key = %q, want misc:2", keys[2].Key)
	}
}

func TestApplyTopicAliasesPreservesEvent(t *testing.T) {
	keys := map[int64]curation.TopicKey{
		1: {Key: "openai:gpt-6-3-astra:release", ParentKey: "openai:gpt-6-3-astra"},
		2: {Key: "openai:gpt-6-3-astra:benchmark", ParentKey: "openai:gpt-6-3-astra"},
		3: {Key: "misc:3"},
	}
	got := applyTopicAliases(keys, map[string]string{"openai:gpt-6-3-astra": "openai:gpt-6-3-astra-2"})
	if got[1].Key != "openai:gpt-6-3-astra-2:release" || got[2].Key != "openai:gpt-6-3-astra-2:benchmark" {
		t.Fatalf("aliases not applied: %+v", got)
	}
	if got[3].Key != "misc:3" {
		t.Fatalf("misc key changed: %+v", got[3])
	}
}

func TestParseTopicAliasesRejectsUnsafeMerges(t *testing.T) {
	allowed := map[string]bool{
		"openai:a": true, "openai:b": true, "openai:c": true,
		"deepseek:x": true, "openai:y": true,
	}
	raw := `{"aliases":[
		{"from":"openai:a","to":"openai:b"},
		{"from":"openai:b","to":"openai:c"},
		{"from":"openai:a","to":"deepseek:x"},
		{"from":"openai:unknown","to":"openai:b"},
		{"from":"openai:c","to":"openai:c"}
	]}`
	got := parseTopicAliases(raw, allowed)
	if _, ok := got["openai:a"]; ok {
		t.Fatalf("chain alias should be rejected: %+v", got)
	}
	if got["openai:b"] != "openai:c" {
		t.Fatalf("valid one-hop alias openai:b -> openai:c should survive: %+v", got)
	}
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
