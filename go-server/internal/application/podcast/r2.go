package podcast

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// R2Config holds Cloudflare R2 S3-compatible credentials and public URL mapping.
type R2Config struct {
	AccountID       string
	AccessKeyID     string
	SecretAccessKey string
	BucketName      string
	PublicBaseURL   string
	Prefix          string
	EndpointURL     string // optional override for tests
}

// Validate checks that required R2 fields are present.
func (c R2Config) Validate() error {
	if strings.TrimSpace(c.AccountID) == "" && strings.TrimSpace(c.EndpointURL) == "" {
		return fmt.Errorf("R2 account ID is required")
	}
	if strings.TrimSpace(c.AccessKeyID) == "" {
		return fmt.Errorf("R2 access key ID is required")
	}
	if strings.TrimSpace(c.SecretAccessKey) == "" {
		return fmt.Errorf("R2 secret access key is required")
	}
	if strings.TrimSpace(c.BucketName) == "" {
		return fmt.Errorf("R2 bucket name is required")
	}
	return nil
}

// ObjectKey joins the optional prefix with a relative object path.
func (c R2Config) ObjectKey(rel string) string {
	rel = strings.TrimLeft(strings.TrimSpace(rel), "/")
	prefix := strings.Trim(strings.TrimSpace(c.Prefix), "/")
	if prefix == "" {
		return rel
	}
	return prefix + "/" + rel
}

// PublicURL returns the public HTTPS URL for a relative object path.
func (c R2Config) PublicURL(rel string) string {
	key := c.ObjectKey(rel)
	base := strings.TrimRight(strings.TrimSpace(c.PublicBaseURL), "/")
	if base == "" {
		return "/" + key
	}
	return base + "/" + key
}

// R2Client is a minimal zero-dependency S3v4 client for Cloudflare R2.
type R2Client struct {
	cfg        R2Config
	httpClient *http.Client
	nowFunc    func() time.Time
}

// NewR2Client creates an R2Client.
func NewR2Client(cfg R2Config) *R2Client {
	return &R2Client{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 2 * time.Minute},
		nowFunc:    func() time.Time { return time.Now().UTC() },
	}
}

func (c *R2Client) endpointBase() string {
	if strings.TrimSpace(c.cfg.EndpointURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.cfg.EndpointURL), "/")
	}
	return fmt.Sprintf("https://%s.r2.cloudflarestorage.com", strings.TrimSpace(c.cfg.AccountID))
}

// PutObject uploads bytes to Cloudflare R2 at key (without bucket name).
func (c *R2Client) PutObject(ctx context.Context, key string, body []byte, contentType string, cacheControl string) error {
	if err := c.cfg.Validate(); err != nil {
		return err
	}
	key = strings.TrimLeft(key, "/")
	objectURL := fmt.Sprintf("%s/%s/%s", c.endpointBase(), encodePathSegment(c.cfg.BucketName), encodeObjectPath(key))

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, objectURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create R2 PUT request: %w", err)
	}
	req.ContentLength = int64(len(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if cacheControl != "" {
		req.Header.Set("Cache-Control", cacheControl)
	}

	c.signV4(req, body)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("R2 PUT %s failed: %w", key, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("R2 PUT %s returned HTTP %d: %s", key, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// HeadBucket checks whether credentials and bucket access work.
func (c *R2Client) HeadBucket(ctx context.Context) error {
	if err := c.cfg.Validate(); err != nil {
		return err
	}
	bucketURL := fmt.Sprintf("%s/%s", c.endpointBase(), encodePathSegment(c.cfg.BucketName))
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, bucketURL, nil)
	if err != nil {
		return err
	}
	c.signV4(req, nil)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("R2 HEAD bucket failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("R2 bucket check returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// signV4 signs an HTTP request with AWS Signature Version 4 (region="auto", service="s3").
func (c *R2Client) signV4(req *http.Request, payload []byte) {
	now := c.nowFunc().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	const region = "auto"
	const service = "s3"

	payloadHash := sha256Hex(payload)
	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := req.URL.Query().Encode()

	// Collect headers to sign
	signedMap := map[string]string{
		"host":                 req.URL.Host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if ct := req.Header.Get("Content-Type"); ct != "" {
		signedMap["content-type"] = ct
	}
	if cc := req.Header.Get("Cache-Control"); cc != "" {
		signedMap["cache-control"] = cc
	}

	keys := make([]string, 0, len(signedMap))
	for k := range signedMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var canonicalHeaders strings.Builder
	for _, k := range keys {
		canonicalHeaders.WriteString(k)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(strings.TrimSpace(signedMap[k]))
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(keys, ";")

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	signingKey := deriveSigningKey(c.cfg.SecretAccessKey, dateStamp, region, service)
	signature := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))

	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.cfg.AccessKeyID,
		credentialScope,
		signedHeaders,
		signature,
	)
	req.Header.Set("Authorization", authHeader)
}

func deriveSigningKey(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte(service))
	return hmacSHA256(kService, []byte("aws4_request"))
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func encodePathSegment(s string) string {
	return url.PathEscape(strings.TrimSpace(s))
}

func encodeObjectPath(key string) string {
	parts := strings.Split(strings.TrimLeft(key, "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
