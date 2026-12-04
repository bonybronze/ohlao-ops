package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/outbound"
)

var s3UploadClient = &http.Client{
	Timeout:   5 * time.Minute,
	Transport: outbound.NewSafeTransport(15*time.Second, 15*time.Second, 30*time.Second),
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func uploadFileToS3(ctx context.Context, remote config.BackupRemoteConfig, sourcePath, objectKey string) error {
	body, err := os.ReadFile(sourcePath)
	if err != nil {
		return fmt.Errorf("read backup file: %w", err)
	}
	endpoint := strings.TrimRight(strings.TrimSpace(remote.Endpoint), "/")
	bucket := strings.Trim(strings.TrimSpace(remote.Bucket), "/")
	if endpoint == "" || bucket == "" || objectKey == "" {
		return fmt.Errorf("remote endpoint, bucket and object key are required")
	}

	u, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("parse remote endpoint: %w", err)
	}
	if u.Scheme == "" {
		u.Scheme = "https"
	}
	if u.User != nil {
		return fmt.Errorf("remote endpoint must not contain credentials")
	}
	if _, err := outbound.ValidateOutboundURL(u.String()); err != nil {
		return fmt.Errorf("invalid remote endpoint: %w", err)
	}
	u.Path = joinEscapedPath(bucket, objectKey)
	u.RawQuery = ""

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create upload request: %w", err)
	}
	req.Header.Set("Content-Type", "application/gzip")
	req.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	signS3Request(req, body, remote)

	res, err := s3UploadClient.Do(req)
	if err != nil {
		return fmt.Errorf("upload remote backup: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("upload remote backup failed: HTTP %d", res.StatusCode)
	}
	return nil
}

func signS3Request(req *http.Request, body []byte, remote config.BackupRemoteConfig) {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	shortDate := now.Format("20060102")
	region := strings.TrimSpace(remote.Region)
	if region == "" {
		region = config.DefaultBackupRegion
	}

	payloadHash := sha256Hex(body)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("X-Amz-Date", amzDate)

	signedHeaders, canonicalHeaders := canonicalS3Headers(req)
	canonicalRequest := strings.Join([]string{
		req.Method,
		req.URL.EscapedPath(),
		req.URL.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := strings.Join([]string{shortDate, region, "s3", "aws4_request"}, "/")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")
	signingKey := s3SigningKey(remote.SecretAccessKey, shortDate, region)
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		remote.AccessKeyID,
		scope,
		signedHeaders,
		signature,
	))
}

func canonicalS3Headers(req *http.Request) (string, string) {
	headers := map[string]string{
		"host":                 req.URL.Host,
		"x-amz-content-sha256": req.Header.Get("X-Amz-Content-Sha256"),
		"x-amz-date":           req.Header.Get("X-Amz-Date"),
	}
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var canonical strings.Builder
	for _, key := range keys {
		canonical.WriteString(key)
		canonical.WriteString(":")
		canonical.WriteString(strings.TrimSpace(headers[key]))
		canonical.WriteString("\n")
	}
	return strings.Join(keys, ";"), canonical.String()
}

func s3SigningKey(secret, date, region string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), date)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, "s3")
	return hmacSHA256(kService, "aws4_request")
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(data))
	return h.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func joinEscapedPath(bucket, objectKey string) string {
	segments := []string{bucket}
	for _, segment := range strings.Split(path.Clean("/"+objectKey), "/") {
		if segment == "" || segment == "." {
			continue
		}
		segments = append(segments, segment)
	}
	escaped := make([]string, 0, len(segments))
	for _, segment := range segments {
		escaped = append(escaped, url.PathEscape(segment))
	}
	return "/" + strings.Join(escaped, "/")
}
