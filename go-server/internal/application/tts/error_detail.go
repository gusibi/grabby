package tts

import (
	"net/url"
	"regexp"
	"strings"
)

var detailURL = regexp.MustCompile(`(?i)(?:https?|wss?)://[^\s"'<>()]+`)
var detailCredential = regexp.MustCompile(`(?i)(?:bearer\s+[^\s"',;]+|(?:api[_-]?key|trustedclienttoken|sec-ms-gec|access[_-]?token|password|cookie)["']?\s*[:=]\s*(?:"[^"]*"|'[^']*'|[^\s,;]+))`)

func safeTTSError(message string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "[REDACTED]")
		}
	}
	message = detailURL.ReplaceAllStringFunc(message, func(raw string) string {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" {
			return "[REDACTED URL]"
		}
		return parsed.Scheme + "://" + parsed.Host
	})
	return strings.TrimSpace(detailCredential.ReplaceAllString(message, "[REDACTED]"))
}
