package tts

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	domainai "go-server/internal/domain/ai"
)

// Result contains the synthesized MP3 audio bytes and metadata.
type Result struct {
	Audio           []byte
	Provider        string
	Voice           string
	DurationSeconds int
}

// Synthesizer converts podcast scripts into MP3 audio using configured providers.
type Synthesizer struct {
	xiaomi *XiaomiClient
	edge   *EdgeClient
	openai *OpenAIClient
}

// NewSynthesizer creates a Synthesizer with default HTTP/WebSocket clients.
func NewSynthesizer() *Synthesizer {
	return &Synthesizer{
		xiaomi: NewXiaomiClient(),
		edge:   NewEdgeClient(),
		openai: NewOpenAIClient(),
	}
}

// Synthesize converts text into MP3 audio according to settings.
//
// Provider priority:
//   - "auto": prefers Xiaomi MiMo-V2.5-TTS when TTSAPIKey is set; otherwise uses Edge TTS (free, no key needed).
//     If Xiaomi fails in auto mode, falls back to Edge TTS automatically.
//   - "xiaomi": uses Xiaomi MiMo-V2.5-TTS directly.
//   - "edge": uses Microsoft Edge Read Aloud TTS directly.
//   - "openai" / "custom": uses OpenAI-compatible /audio/speech endpoint.
func (s *Synthesizer) Synthesize(ctx context.Context, settings domainai.AISettings, text string) (*Result, error) {
	settings = domainai.NormalizeAISettings(settings)
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("tts input text is empty")
	}

	provider := settings.TTSProvider
	switch provider {
	case "xiaomi":
		if settings.TTSAPIKey == "" {
			return nil, fmt.Errorf("xiaomi TTS requires an API key (MIMO_API_KEY)")
		}
		return s.synthesizeXiaomi(ctx, settings, text)

	case "edge":
		return s.synthesizeEdge(ctx, settings, text)

	case "openai", "custom":
		if settings.TTSBaseURL == "" {
			return nil, fmt.Errorf("%s TTS requires a Base URL", provider)
		}
		return s.synthesizeOpenAI(ctx, settings, text)

	case "auto", "":
		if settings.TTSAPIKey != "" {
			res, err := s.synthesizeXiaomi(ctx, settings, text)
			if err == nil {
				return res, nil
			}
			// Fallback to free Edge TTS if Xiaomi fails in auto mode.
			edgeSettings := settings
			edgeSettings.TTSProvider = "edge"
			if !strings.Contains(edgeSettings.TTSVoice, "Neural") {
				edgeSettings.TTSVoice = "zh-CN-XiaoxiaoNeural"
			}
			fallbackRes, edgeErr := s.synthesizeEdge(ctx, edgeSettings, text)
			if edgeErr == nil {
				return fallbackRes, nil
			}
			return nil, fmt.Errorf("Xiaomi TTS: %w\nEdge TTS fallback: %w", err, edgeErr)
		}
		edgeSettings := settings
		edgeSettings.TTSProvider = "edge"
		if !strings.Contains(edgeSettings.TTSVoice, "Neural") {
			edgeSettings.TTSVoice = "zh-CN-XiaoxiaoNeural"
		}
		return s.synthesizeEdge(ctx, edgeSettings, text)

	default:
		return nil, fmt.Errorf("unsupported TTS provider %q", provider)
	}
}

func (s *Synthesizer) synthesizeXiaomi(ctx context.Context, settings domainai.AISettings, text string) (*Result, error) {
	chunks := splitTextForTTS(text, 800)
	var buf bytes.Buffer
	voice := settings.TTSVoice
	if voice == "" || strings.Contains(voice, "Neural") {
		voice = "mimo_default"
	}
	model := settings.TTSModel
	if model == "" {
		model = "mimo-v2.5-tts"
	}
	baseURL := settings.TTSBaseURL
	if baseURL == "" {
		baseURL = "https://api.xiaomimimo.com/v1"
	}
	stylePrompt := settings.TTSStylePrompt
	if stylePrompt == "" {
		stylePrompt = "用自然、清晰、温暖的中文播客主播口吻朗读以下每日科技资讯，语速适中，段落间略有停顿。"
	}

	for i, chunk := range chunks {
		audioBytes, err := s.xiaomi.SynthesizeChunk(ctx, XiaomiRequest{
			BaseURL:     baseURL,
			APIKey:      settings.TTSAPIKey,
			Model:       model,
			Voice:       voice,
			StylePrompt: stylePrompt,
			Text:        chunk,
		})
		if err != nil {
			return nil, fmt.Errorf("xiaomi TTS chunk %d/%d failed: %w", i+1, len(chunks), err)
		}
		buf.Write(stripID3Tag(audioBytes))
	}

	audio := buf.Bytes()
	return &Result{
		Audio:           audio,
		Provider:        "xiaomi",
		Voice:           voice,
		DurationSeconds: estimateMP3DurationSeconds(audio, len([]rune(text))),
	}, nil
}

func (s *Synthesizer) synthesizeEdge(ctx context.Context, settings domainai.AISettings, text string) (*Result, error) {
	chunks := splitTextForTTS(text, 1200)
	var buf bytes.Buffer
	voice := settings.TTSVoice
	if voice == "" || !strings.Contains(voice, "Neural") {
		voice = "zh-CN-XiaoxiaoNeural"
	}

	for i, chunk := range chunks {
		audioBytes, err := s.edge.SynthesizeChunk(ctx, voice, chunk)
		if err != nil {
			return nil, fmt.Errorf("edge TTS chunk %d/%d failed: %w", i+1, len(chunks), err)
		}
		buf.Write(stripID3Tag(audioBytes))
	}

	audio := buf.Bytes()
	return &Result{
		Audio:           audio,
		Provider:        "edge",
		Voice:           voice,
		DurationSeconds: estimateMP3DurationSeconds(audio, len([]rune(text))),
	}, nil
}

func (s *Synthesizer) synthesizeOpenAI(ctx context.Context, settings domainai.AISettings, text string) (*Result, error) {
	chunks := splitTextForTTS(text, 1500)
	var buf bytes.Buffer
	voice := settings.TTSVoice
	if voice == "" {
		voice = "alloy"
	}
	model := settings.TTSModel
	if model == "" {
		model = "tts-1"
	}

	for i, chunk := range chunks {
		audioBytes, err := s.openai.SynthesizeChunk(ctx, OpenAIRequest{
			BaseURL: settings.TTSBaseURL,
			APIKey:  settings.TTSAPIKey,
			Model:   model,
			Voice:   voice,
			Text:    chunk,
		})
		if err != nil {
			return nil, fmt.Errorf("openai TTS chunk %d/%d failed: %w", i+1, len(chunks), err)
		}
		buf.Write(stripID3Tag(audioBytes))
	}

	audio := buf.Bytes()
	return &Result{
		Audio:           audio,
		Provider:        settings.TTSProvider,
		Voice:           voice,
		DurationSeconds: estimateMP3DurationSeconds(audio, len([]rune(text))),
	}, nil
}

// splitTextForTTS splits long text into natural paragraph/sentence chunks under maxRunes.
func splitTextForTTS(text string, maxRunes int) []string {
	if maxRunes <= 0 {
		maxRunes = 800
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if utf8.RuneCountInString(text) <= maxRunes {
		return []string{text}
	}

	paragraphs := strings.Split(text, "\n")
	var chunks []string
	var cur strings.Builder
	curLen := 0

	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			chunks = append(chunks, s)
		}
		cur.Reset()
		curLen = 0
	}

	for _, rawPara := range paragraphs {
		para := strings.TrimSpace(rawPara)
		if para == "" {
			continue
		}
		pLen := utf8.RuneCountInString(para)
		if pLen > maxRunes {
			flush()
			chunks = append(chunks, splitLongParagraph(para, maxRunes)...)
			continue
		}
		if curLen > 0 && curLen+1+pLen > maxRunes {
			flush()
		}
		if curLen > 0 {
			cur.WriteString("\n")
			curLen++
		}
		cur.WriteString(para)
		curLen += pLen
	}
	flush()
	return chunks
}

func splitLongParagraph(para string, maxRunes int) []string {
	runes := []rune(para)
	var out []string
	for len(runes) > maxRunes {
		cut := maxRunes
		for i := maxRunes; i > maxRunes/2; i-- {
			switch runes[i-1] {
			case '。', '！', '？', '.', '!', '?', '；', ';':
				cut = i
				goto found
			}
		}
	found:
		piece := strings.TrimSpace(string(runes[:cut]))
		if piece != "" {
			out = append(out, piece)
		}
		runes = runes[cut:]
	}
	if rest := strings.TrimSpace(string(runes)); rest != "" {
		out = append(out, rest)
	}
	return out
}

// stripID3Tag removes a leading ID3v2 header so concatenated MP3 chunks play cleanly.
func stripID3Tag(data []byte) []byte {
	if len(data) < 10 || string(data[:3]) != "ID3" {
		return data
	}
	size := int(data[6]&0x7f)<<21 | int(data[7]&0x7f)<<14 | int(data[8]&0x7f)<<7 | int(data[9]&0x7f)
	offset := 10 + size
	if offset >= len(data) {
		return data
	}
	return data[offset:]
}

// estimateMP3DurationSeconds estimates MP3 playback duration in seconds by
// scanning MPEG audio frame headers, falling back to bitrate / rune-rate heuristics.
func estimateMP3DurationSeconds(data []byte, runeCount int) int {
	if secs := scanMP3Duration(data); secs > 0 {
		return secs
	}
	if len(data) > 0 {
		// Edge TTS outputs 48 kbps = 6000 bytes/sec; Xiaomi MP3 is typically 64-128 kbps.
		est := len(data) / 6000
		if est > 0 {
			return est
		}
	}
	if runeCount > 0 {
		// ~4.5 Chinese characters per second
		secs := int(float64(runeCount) / 4.5)
		if secs < 1 {
			secs = 1
		}
		return secs
	}
	return 1
}

var (
	mpeg1L3Bitrates = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mpeg2L3Bitrates = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	mpeg1Rates      = [4]int{44100, 48000, 32000, 0}
	mpeg2Rates      = [4]int{22050, 24000, 16000, 0}
	mpeg25Rates     = [4]int{11025, 12000, 8000, 0}
)

func scanMP3Duration(data []byte) int {
	data = stripID3Tag(data)
	var totalSeconds float64
	i := 0
	for i+4 <= len(data) {
		if data[i] != 0xff || (data[i+1]&0xe0) != 0xe0 {
			i++
			continue
		}
		versionID := (data[i+1] >> 3) & 0x03
		layer := (data[i+1] >> 1) & 0x03
		bitrateIdx := (data[i+2] >> 4) & 0x0f
		sampleIdx := (data[i+2] >> 2) & 0x03
		padding := int((data[i+2] >> 1) & 0x01)

		if versionID == 1 || layer != 1 || bitrateIdx == 0 || bitrateIdx == 15 || sampleIdx == 3 {
			i++
			continue
		}

		var bitrate, sampleRate, samplesPerFrame int
		if versionID == 3 { // MPEG1 Layer III
			bitrate = mpeg1L3Bitrates[bitrateIdx] * 1000
			sampleRate = mpeg1Rates[sampleIdx]
			samplesPerFrame = 1152
		} else { // MPEG2 / MPEG2.5 Layer III
			bitrate = mpeg2L3Bitrates[bitrateIdx] * 1000
			if versionID == 2 {
				sampleRate = mpeg2Rates[sampleIdx]
			} else {
				sampleRate = mpeg25Rates[sampleIdx]
			}
			samplesPerFrame = 576
		}
		if bitrate == 0 || sampleRate == 0 {
			i++
			continue
		}
		frameLen := (samplesPerFrame/8)*bitrate/sampleRate + padding
		if frameLen < 4 || i+frameLen > len(data) {
			break
		}
		totalSeconds += float64(samplesPerFrame) / float64(sampleRate)
		i += frameLen
	}
	if totalSeconds >= 1 {
		return int(totalSeconds + 0.5)
	}
	return 0
}
