package tts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domainai "go-server/internal/domain/ai"
)

func TestSplitTextForTTS(t *testing.T) {
	text := "第一段内容很短。\n\n第二段内容也很短。\n\n第三段包含多句话。这是第二句话！这是第三句话？"
	chunks := splitTextForTTS(text, 18)
	if len(chunks) < 3 {
		t.Fatalf("expected at least 3 chunks, got %d: %#v", len(chunks), chunks)
	}
	for i, c := range chunks {
		if len([]rune(c)) > 18 {
			t.Errorf("chunk %d exceeds maxRunes: %q (%d)", i, c, len([]rune(c)))
		}
	}
}

func TestXiaomiClientSynthesizeChunk(t *testing.T) {
	wantAudio := []byte("fake-mp3-bytes-from-mimo")
	var gotAuth string
	var gotReq xiaomiChatRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			t.Fatalf("decode req: %v", err)
		}
		resp := map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"role": "assistant",
						"audio": map[string]any{
							"id":   "aud-1",
							"data": base64.StdEncoding.EncodeToString(wantAudio),
						},
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	synth := NewSynthesizer()
	synth.xiaomi.HTTPClient = srv.Client()

	res, err := synth.Synthesize(context.Background(), domainai.AISettings{
		TTSProvider:    "auto",
		TTSBaseURL:     srv.URL + "/v1",
		TTSAPIKey:      "test-mimo-key",
		TTSModel:       "mimo-v2.5-tts",
		TTSVoice:       "冰糖",
		TTSStylePrompt: "温和播报",
	}, "欢迎收听今日 Grabby 日报。")
	if err != nil {
		t.Fatalf("Synthesize failed: %v", err)
	}
	if res.Provider != "xiaomi" {
		t.Errorf("expected provider xiaomi, got %s", res.Provider)
	}
	if res.Voice != "冰糖" {
		t.Errorf("expected voice 冰糖, got %s", res.Voice)
	}
	if string(res.Audio) != string(wantAudio) {
		t.Errorf("audio mismatch: got %q, want %q", res.Audio, wantAudio)
	}
	if gotAuth != "Bearer test-mimo-key" {
		t.Errorf("unexpected auth header: %q", gotAuth)
	}
	if gotReq.Model != "mimo-v2.5-tts" || gotReq.Audio.Format != "mp3" || gotReq.Audio.Voice != "冰糖" {
		t.Errorf("unexpected xiaomi request payload: %+v", gotReq)
	}
	if len(gotReq.Messages) != 2 || gotReq.Messages[0].Role != "user" || gotReq.Messages[1].Role != "assistant" {
		t.Errorf("unexpected messages: %+v", gotReq.Messages)
	}
}

func TestAutoSynthesisPreservesBothProviderErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"no audio"}}]}`))
	}))
	defer server.Close()
	synth := NewSynthesizer()
	synth.xiaomi.HTTPClient = server.Client()
	synth.edge.Dialer.Proxy = nil
	synth.edge.Dialer.NetDialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("fixture: Edge connection refused")
	}

	_, err := synth.Synthesize(context.Background(), domainai.AISettings{
		TTSProvider: "auto", TTSBaseURL: server.URL, TTSAPIKey: "test-key",
	}, "Grabby test")
	if err == nil {
		t.Fatal("expected both providers to fail")
	}
	for _, want := range []string{
		"HTTP 200 but omitted choices[0].message.audio",
		"Edge WebSocket: connection failed: fixture: Edge connection refused",
		"Edge CLI: exec:",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error did not retain %q: %v", want, err)
		}
	}
}

func TestTTSErrorRedactsRequestCredentials(t *testing.T) {
	msg := safeTTSError("POST https://user:pass@example.com/api?token=query-secret: Bearer header-secret invalid key configured-secret", "configured-secret")
	for _, secret := range []string{"user:pass", "query-secret", "header-secret", "configured-secret"} {
		if strings.Contains(msg, secret) {
			t.Errorf("credential leaked: %q", secret)
		}
	}
	if !strings.Contains(msg, "https://example.com") || !strings.Contains(msg, "invalid key") {
		t.Errorf("error lost diagnostic text: %s", msg)
	}
}

func TestOpenAIClientSynthesizeChunk(t *testing.T) {
	wantAudio := []byte("fake-openai-mp3")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(wantAudio)
	}))
	defer srv.Close()

	synth := NewSynthesizer()
	synth.openai.HTTPClient = srv.Client()

	res, err := synth.Synthesize(context.Background(), domainai.AISettings{
		TTSProvider: "openai",
		TTSBaseURL:  srv.URL + "/v1",
		TTSAPIKey:   "sk-test",
		TTSModel:    "tts-1",
		TTSVoice:    "nova",
	}, "Hello podcast world.")
	if err != nil {
		t.Fatalf("Synthesize failed: %v", err)
	}
	if res.Provider != "openai" || string(res.Audio) != string(wantAudio) {
		t.Errorf("unexpected result: %+v", res)
	}
}

func TestGenerateSecMSGEC(t *testing.T) {
	token := generateSecMSGEC(time.Date(2026, 12, 5, 12, 3, 0, 0, time.UTC))
	if len(token) != 64 || strings.ToUpper(token) != token {
		t.Fatalf("expected 64-char uppercase hex SHA-256 token, got %q", token)
	}
	// Within the same 5-minute bucket, token must be identical.
	token2 := generateSecMSGEC(time.Date(2026, 12, 5, 12, 4, 59, 0, time.UTC))
	if token != token2 {
		t.Fatalf("expected identical token within 5m bucket: %q vs %q", token, token2)
	}
}
