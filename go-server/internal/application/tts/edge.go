package tts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	edgeTrustedClientToken = "6A5AA1D4EAFF4E9FB37E23D68491D6F4"
	edgeSecMSGECVersion    = "1-130.0.2849.68"
	edgeOutputFormat       = "audio-24khz-48kbitrate-mono-mp3"
)

// EdgeClient synthesizes speech using Microsoft Edge Read Aloud WebSocket API
// with an automatic fallback to the local `edge-tts` CLI if installed.
type EdgeClient struct {
	Dialer *websocket.Dialer
}

// NewEdgeClient creates a new EdgeClient.
func NewEdgeClient() *EdgeClient {
	return &EdgeClient{
		Dialer: &websocket.Dialer{
			HandshakeTimeout: 15 * time.Second,
			Proxy:            http.ProxyFromEnvironment,
		},
	}
}

// SynthesizeChunk synthesizes one text chunk into MP3 bytes using Edge TTS.
func (c *EdgeClient) SynthesizeChunk(ctx context.Context, voice string, text string) ([]byte, error) {
	if voice == "" {
		voice = "zh-CN-XiaoxiaoNeural"
	}
	audio, wsErr := c.synthesizeViaWebSocket(ctx, voice, text)
	if wsErr == nil && len(audio) > 0 {
		return audio, nil
	}
	// Fallback to local edge-tts CLI if available on PATH.
	cliAudio, cliErr := synthesizeViaEdgeCLI(ctx, voice, text)
	if cliErr == nil {
		if len(cliAudio) > 0 {
			return cliAudio, nil
		}
		cliErr = fmt.Errorf("returned an empty audio file")
	}
	return nil, fmt.Errorf("Edge WebSocket: %w\nEdge CLI: %w", wsErr, cliErr)
}

func (c *EdgeClient) synthesizeViaWebSocket(ctx context.Context, voice, text string) ([]byte, error) {
	connID := strings.ReplaceAll(uuid.NewString(), "-", "")
	secMSGEC := generateSecMSGEC(time.Now().UTC())
	wsURL := fmt.Sprintf(
		"wss://speech.platform.bing.com/consumer/speech/synthesize/readaloud/edge/v1?TrustedClientToken=%s&Sec-MS-GEC=%s&Sec-MS-GEC-Version=%s&ConnectionId=%s",
		edgeTrustedClientToken,
		secMSGEC,
		edgeSecMSGECVersion,
		connID,
	)

	headers := http.Header{}
	headers.Set("Pragma", "no-cache")
	headers.Set("Cache-Control", "no-cache")
	headers.Set("Origin", "chrome-extension://jdiccldimpdaibmpdkjnbmgbianbfold")
	headers.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 Edg/130.0.0.0")

	dialer := c.Dialer
	if dialer == nil {
		dialer = websocket.DefaultDialer
	}
	conn, response, err := dialer.DialContext(ctx, wsURL, headers)
	if err != nil {
		if response != nil {
			response.Body.Close()
			return nil, fmt.Errorf("handshake returned HTTP %d", response.StatusCode)
		}
		return nil, fmt.Errorf("connection failed: %s", safeTTSError(err.Error()))
	}
	defer conn.Close()

	deadline := time.Now().Add(90 * time.Second)
	if d, ok := ctx.Deadline(); ok {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	_ = conn.SetWriteDeadline(deadline)

	ts := time.Now().UTC().Format("Mon Jan 02 2006 15:04:05 GMT+0000 (Coordinated Universal Time)")
	configMsg := fmt.Sprintf(
		"X-Timestamp:%s\r\nContent-Type:application/json; charset=utf-8\r\nPath:speech.config\r\n\r\n{\"context\":{\"synthesis\":{\"audio\":{\"metadataoptions\":{\"sentenceBoundaryEnabled\":\"false\",\"wordBoundaryEnabled\":\"false\"},\"outputFormat\":\"%s\"}}}}",
		ts,
		edgeOutputFormat,
	)
	if err := conn.WriteMessage(websocket.TextMessage, []byte(configMsg)); err != nil {
		return nil, fmt.Errorf("edge TTS write config: %w", err)
	}

	reqID := strings.ReplaceAll(uuid.NewString(), "-", "")
	ssml := buildEdgeSSML(voice, text)
	ssmlMsg := fmt.Sprintf(
		"X-RequestId:%s\r\nContent-Type:application/ssml+xml\r\nX-Timestamp:%sZ\r\nPath:ssml\r\n\r\n%s",
		reqID,
		ts,
		ssml,
	)
	if err := conn.WriteMessage(websocket.TextMessage, []byte(ssmlMsg)); err != nil {
		return nil, fmt.Errorf("edge TTS write ssml: %w", err)
	}

	var audioBuf bytes.Buffer
	for {
		msgType, payload, err := conn.ReadMessage()
		if err != nil {
			if audioBuf.Len() > 0 {
				break
			}
			return nil, fmt.Errorf("edge TTS read message: %w", err)
		}
		if msgType == websocket.TextMessage {
			if strings.Contains(string(payload), "Path:turn.end") {
				break
			}
			continue
		}
		if msgType == websocket.BinaryMessage && len(payload) >= 2 {
			headerLen := int(binary.BigEndian.Uint16(payload[:2]))
			if 2+headerLen < len(payload) {
				headerStr := string(payload[2 : 2+headerLen])
				if strings.Contains(headerStr, "Path:audio") {
					audioBuf.Write(payload[2+headerLen:])
				}
			}
		}
	}

	if audioBuf.Len() == 0 {
		return nil, fmt.Errorf("edge TTS returned empty audio stream")
	}
	return audioBuf.Bytes(), nil
}

// generateSecMSGEC computes the 5-minute rounded Windows-epoch SHA-256 token
// required by Microsoft Edge Read Aloud WebSocket endpoints.
func generateSecMSGEC(now time.Time) string {
	// Windows file time epoch offset in seconds (1601-01-01 to 1970-01-01).
	const winEpochOffset = 11644473600
	secs := now.Unix() + winEpochOffset
	// Round down to nearest 5 minutes (300 seconds).
	secs -= secs % 300
	// Convert to 100-nanosecond ticks.
	ticks := secs * 10_000_000
	raw := fmt.Sprintf("%d%s", ticks, edgeTrustedClientToken)
	sum := sha256.Sum256([]byte(raw))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func buildEdgeSSML(voice, text string) string {
	lang := "zh-CN"
	parts := strings.Split(voice, "-")
	if len(parts) >= 2 {
		lang = parts[0] + "-" + parts[1]
	}
	escaped := html.EscapeString(text)
	return fmt.Sprintf(
		"<speak version='1.0' xmlns='http://www.w3.org/2001/10/synthesis' xml:lang='%s'><voice name='%s'><prosody pitch='+0Hz' rate='+0%%' volume='+0%%'>%s</prosody></voice></speak>",
		lang,
		voice,
		escaped,
	)
}

func synthesizeViaEdgeCLI(ctx context.Context, voice, text string) ([]byte, error) {
	bin, err := exec.LookPath("edge-tts")
	if err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "grabby-edgetts-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	txtPath := filepath.Join(tmpDir, "input.txt")
	mp3Path := filepath.Join(tmpDir, "out.mp3")
	if err := os.WriteFile(txtPath, []byte(text), 0600); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, "--voice", voice, "--file", txtPath, "--write-media", mp3Path)
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		detail := []rune(safeTTSError(string(out)))
		const maxDetail = 800
		if len(detail) > maxDetail {
			detail = append([]rune("…"), detail[len(detail)-maxDetail:]...)
		}
		if len(detail) > 0 {
			return nil, fmt.Errorf("%w: %s", err, string(detail))
		}
		return nil, err
	}
	return os.ReadFile(mp3Path)
}
