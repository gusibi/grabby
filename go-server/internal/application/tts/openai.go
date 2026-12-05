package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OpenAIRequest describes a synthesis call to an OpenAI-compatible /audio/speech endpoint.
type OpenAIRequest struct {
	BaseURL string
	APIKey  string
	Model   string
	Voice   string
	Text    string
}

// OpenAIClient calls OpenAI-compatible /audio/speech TTS endpoints.
type OpenAIClient struct {
	HTTPClient *http.Client
}

// NewOpenAIClient creates an OpenAIClient.
func NewOpenAIClient() *OpenAIClient {
	return &OpenAIClient{
		HTTPClient: &http.Client{Timeout: 3 * time.Minute},
	}
}

// SynthesizeChunk calls POST {BaseURL}/audio/speech and returns MP3 bytes.
func (c *OpenAIClient) SynthesizeChunk(ctx context.Context, req OpenAIRequest) ([]byte, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	endpoint := baseURL + "/audio/speech"

	payload := map[string]any{
		"model":           req.Model,
		"input":           req.Text,
		"voice":           req.Voice,
		"response_format": "mp3",
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal openai TTS request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("build openai TTS request: %w", err)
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
		return nil, fmt.Errorf("openai TTS HTTP error: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read openai TTS response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openai TTS returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	if len(respBytes) == 0 {
		return nil, fmt.Errorf("openai TTS returned empty audio")
	}
	return respBytes, nil
}
