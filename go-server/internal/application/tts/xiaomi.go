package tts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// XiaomiRequest describes one synthesis call to Xiaomi MiMo-V2.5-TTS.
type XiaomiRequest struct {
	BaseURL     string
	APIKey      string
	Model       string
	Voice       string
	StylePrompt string
	Text        string
}

// XiaomiClient calls Xiaomi MiMo-V2.5-TTS via its OpenAI-compatible /v1/chat/completions endpoint.
type XiaomiClient struct {
	HTTPClient *http.Client
}

// NewXiaomiClient returns a XiaomiClient with sensible timeouts.
func NewXiaomiClient() *XiaomiClient {
	return &XiaomiClient{
		HTTPClient: &http.Client{Timeout: 3 * time.Minute},
	}
}

type xiaomiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type xiaomiAudioConfig struct {
	Voice  string `json:"voice"`
	Format string `json:"format"`
}

type xiaomiChatRequest struct {
	Model    string            `json:"model"`
	Messages []xiaomiMessage   `json:"messages"`
	Audio    xiaomiAudioConfig `json:"audio"`
}

type xiaomiChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
			Audio   *struct {
				ID         string `json:"id"`
				Data       string `json:"data"`
				Transcript string `json:"transcript"`
			} `json:"audio"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// SynthesizeChunk calls Xiaomi MiMo-V2.5-TTS and returns decoded MP3 audio bytes.
func (c *XiaomiClient) SynthesizeChunk(ctx context.Context, req XiaomiRequest) ([]byte, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.xiaomimimo.com/v1"
	}
	endpoint := baseURL + "/chat/completions"

	messages := make([]xiaomiMessage, 0, 2)
	if strings.TrimSpace(req.StylePrompt) != "" {
		messages = append(messages, xiaomiMessage{
			Role:    "user",
			Content: strings.TrimSpace(req.StylePrompt),
		})
	}
	messages = append(messages, xiaomiMessage{
		Role:    "assistant",
		Content: req.Text,
	})

	payload := xiaomiChatRequest{
		Model:    req.Model,
		Messages: messages,
		Audio: xiaomiAudioConfig{
			Voice:  req.Voice,
			Format: "mp3",
		},
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal xiaomi TTS request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("build xiaomi TTS request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if req.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+req.APIKey)
	}

	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("xiaomi TTS HTTP error: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read xiaomi TTS response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xiaomi TTS returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed xiaomiChatResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode xiaomi TTS JSON: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return nil, fmt.Errorf("xiaomi TTS API error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 || parsed.Choices[0].Message.Audio == nil || parsed.Choices[0].Message.Audio.Data == "" {
		return nil, fmt.Errorf("xiaomi TTS response contained no audio data")
	}

	audioBytes, err := base64.StdEncoding.DecodeString(parsed.Choices[0].Message.Audio.Data)
	if err != nil {
		return nil, fmt.Errorf("decode xiaomi TTS base64 audio: %w", err)
	}
	if len(audioBytes) == 0 {
		return nil, fmt.Errorf("xiaomi TTS decoded audio is empty")
	}
	return audioBytes, nil
}
