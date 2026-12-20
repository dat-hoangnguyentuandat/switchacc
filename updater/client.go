// Reconstructed from switchacc.exe (.text 0x140b8dc80..0x140b91aa0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxReleaseBodyBytes = 4 << 20
	maxTextBodyBytes    = 4 << 20
)

type Client struct {
	httpClient          *http.Client
	currentVersion      string
	apiTimeout          time.Duration
	downloadTimeout     time.Duration
	downloadIdleTimeout time.Duration
	cacheMu             sync.Mutex
	cachedURL           string
	cachedETag          string
	cachedRelease       GitHubRelease
	hasCachedRel        bool
}

type idleWatchdogReader struct {
	r           io.Reader
	idleTimeout time.Duration
	timer       *time.Timer
}

func (w *idleWatchdogReader) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if n > 0 && w.timer != nil && w.idleTimeout > 0 {
		w.timer.Reset(w.idleTimeout)
	}
	return n, err
}

func safeRedirectPolicy() func(req *http.Request, via []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if req == nil || req.URL == nil {
			return fmt.Errorf("%w: nil redirect URL", ErrNonHTTPSURL)
		}
		return validateEndpointURL(req.URL.String())
	}
}

func NewClientWithConfig(httpClient *http.Client, currentVersion string, apiTimeout, downloadTimeout, downloadIdleTimeout time.Duration) *Client {
	var cli *http.Client
	if httpClient != nil {
		cloned := *httpClient
		if cloned.CheckRedirect == nil {
			cloned.CheckRedirect = safeRedirectPolicy()
		}
		cli = &cloned
	} else {
		dialer := &net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		transport := &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          10,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		}
		cli = &http.Client{
			Transport:     transport,
			CheckRedirect: safeRedirectPolicy(),
		}
	}

	ver := strings.TrimSpace(currentVersion)
	if ver == "" {
		ver = "0.0.0"
	}
	if apiTimeout <= 0 {
		apiTimeout = DefaultAPITimeout
	}
	if downloadTimeout <= 0 {
		downloadTimeout = DefaultDownloadTimeout
	}
	if downloadIdleTimeout <= 0 {
		downloadIdleTimeout = DefaultDownloadIdleTimeout
	}

	return &Client{
		httpClient:          cli,
		currentVersion:      ver,
		apiTimeout:          apiTimeout,
		downloadTimeout:     downloadTimeout,
		downloadIdleTimeout: downloadIdleTimeout,
	}
}

func withBoundedTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

func parseRetryAfter(h http.Header, now time.Time) time.Duration {
	if h == nil {
		return 0
	}
	if raw := strings.TrimSpace(h.Get("Retry-After")); raw != "" {
		if secs, err := strconv.ParseInt(raw, 10, 64); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
		if t, err := time.Parse(http.TimeFormat, raw); err == nil && t.After(now) {
			return t.Sub(now)
		}
	}
	if rem := strings.TrimSpace(h.Get("X-RateLimit-Remaining")); rem == "0" {
		if resetRaw := strings.TrimSpace(h.Get("X-RateLimit-Reset")); resetRaw != "" {
			if epoch, err := strconv.ParseInt(resetRaw, 10, 64); err == nil {
				resetTime := time.Unix(epoch, 0)
				if resetTime.After(now) {
					return resetTime.Sub(now)
				}
			}
		}
	}
	return 0
}

func (c *Client) InvalidateReleaseCache() {
	if c == nil {
		return
	}
	c.cacheMu.Lock()
	c.cachedURL = ""
	c.cachedETag = ""
	c.cachedRelease = GitHubRelease{}
	c.hasCachedRel = false
	c.cacheMu.Unlock()
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validateEndpointURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNonHTTPSURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" {
		return nil
	}
	if scheme == "http" && isLoopbackHost(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("%w: %q", ErrNonHTTPSURL, rawURL)
}

func (c *Client) newRequest(ctx context.Context, rawURL, accept string) (*http.Request, error) {
	if err := validateEndpointURL(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", "switchacc-Updater/"+c.currentVersion)
	return req, nil
}

func (c *Client) FetchLatestRelease(ctx context.Context, releaseURL string) (GitHubRelease, error) {
	targetURL := strings.TrimSpace(releaseURL)
	if targetURL == "" {
		targetURL = DefaultLatestReleaseURL
	}
	reqCtx, cancel := withBoundedTimeout(ctx, c.apiTimeout)
	defer cancel()

	req, err := c.newRequest(reqCtx, targetURL, "application/vnd.github+json")
	if err != nil {
		return GitHubRelease{}, err
	}

	var cachedETag string
	var cachedRel GitHubRelease
	var hasCached bool
	c.cacheMu.Lock()
	if c.hasCachedRel && c.cachedURL == targetURL && c.cachedETag != "" {
		cachedETag = c.cachedETag
		cachedRel = c.cachedRelease
		hasCached = true
	}
	c.cacheMu.Unlock()

	if cachedETag != "" {
		req.Header.Set("If-None-Match", cachedETag)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return GitHubRelease{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified && hasCached {
		if cachedRel.Draft || cachedRel.Prerelease {
			c.InvalidateReleaseCache()
			return GitHubRelease{}, fmt.Errorf("%w: tag %q (draft=%v, prerelease=%v)", ErrPrereleaseOrDraft, cachedRel.TagName, cachedRel.Draft, cachedRel.Prerelease)
		}
		return cachedRel, nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotModified {
			c.InvalidateReleaseCache()
		}
		return GitHubRelease{}, &HTTPStatusError{
			URL:        targetURL,
			StatusCode: resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header, time.Now()),
		}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseBodyBytes))
	if err != nil {
		return GitHubRelease{}, err
	}
	var rel GitHubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return GitHubRelease{}, fmt.Errorf("decode release JSON: %w", err)
	}
	if rel.Draft || rel.Prerelease {
		c.InvalidateReleaseCache()
		return GitHubRelease{}, fmt.Errorf("%w: tag %q (draft=%v, prerelease=%v)", ErrPrereleaseOrDraft, rel.TagName, rel.Draft, rel.Prerelease)
	}

	etag := strings.TrimSpace(resp.Header.Get("ETag"))
	c.cacheMu.Lock()
	if etag != "" {
		c.cachedURL = targetURL
		c.cachedETag = etag
		c.cachedRelease = rel
		c.hasCachedRel = true
	} else {
		c.cachedURL = ""
		c.cachedETag = ""
		c.cachedRelease = GitHubRelease{}
		c.hasCachedRel = false
	}
	c.cacheMu.Unlock()

	return rel, nil
}

func (c *Client) FetchText(ctx context.Context, rawURL string) (string, error) {
	reqCtx, cancel := withBoundedTimeout(ctx, c.apiTimeout)
	defer cancel()

	req, err := c.newRequest(reqCtx, rawURL, "")
	if err != nil {
		return "", err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &HTTPStatusError{
			URL:        rawURL,
			StatusCode: resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header, time.Now()),
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTextBodyBytes))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func (c *Client) DownloadToFile(ctx context.Context, rawURL, destPath string, expectedSize int64) (int64, error) {
	keepFile := false
	defer func() {
		if !keepFile {
			_ = os.Remove(destPath)
		}
	}()

	dlCtx, cancelTimeout := withBoundedTimeout(ctx, c.downloadTimeout)
	defer cancelTimeout()

	reqCtx, cancelCause := context.WithCancelCause(dlCtx)
	defer cancelCause(nil)

	req, err := c.newRequest(reqCtx, rawURL, "")
	if err != nil {
		return 0, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, &HTTPStatusError{
			URL:        rawURL,
			StatusCode: resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header, time.Now()),
		}
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	fileClosed := false
	defer func() {
		if !fileClosed {
			_ = f.Close()
		}
	}()

	var reader io.Reader = resp.Body
	var watchdogTimer *time.Timer
	if c.downloadIdleTimeout > 0 {
		watchdogTimer = time.AfterFunc(c.downloadIdleTimeout, func() {
			cancelCause(ErrDownloadStalled)
		})
		reader = &idleWatchdogReader{
			r:           resp.Body,
			idleTimeout: c.downloadIdleTimeout,
			timer:       watchdogTimer,
		}
	}

	written, copyErr := io.Copy(f, reader)
	if watchdogTimer != nil {
		watchdogTimer.Stop()
	}
	if copyErr != nil {
		if errors.Is(context.Cause(reqCtx), ErrDownloadStalled) {
			return 0, fmt.Errorf("write download %s: %w", destPath, ErrDownloadStalled)
		}
		return 0, fmt.Errorf("write download %s: %w", destPath, copyErr)
	}
	fileClosed = true
	if err := f.Close(); err != nil {
		return 0, fmt.Errorf("close download %s: %w", destPath, err)
	}
	if resp.ContentLength >= 0 && written != resp.ContentLength {
		return 0, fmt.Errorf("truncated download: wrote %d bytes, expected Content-Length %d", written, resp.ContentLength)
	}
	if expectedSize > 0 && written != expectedSize {
		return 0, fmt.Errorf("asset size mismatch: wrote %d bytes, expected %d", written, expectedSize)
	}

	keepFile = true
	return written, nil
}

func FindAsset(rel GitHubRelease, name string) (GitHubAsset, bool) {
	for _, asset := range rel.Assets {
		if asset.Name == name && strings.TrimSpace(asset.BrowserDownloadURL) != "" {
			return asset, true
		}
	}
	return GitHubAsset{}, false
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func ParseChecksums(raw string) (map[string]string, error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	out := make(map[string]string)
	lines := strings.Split(normalized, "\n")
	for idx, line := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		sep := strings.IndexAny(trimmed, " \t")
		if sep < 0 {
			return nil, fmt.Errorf("checksums line %d: missing separator", lineNum)
		}
		hash := strings.ToLower(strings.TrimSpace(trimmed[:sep]))
		if !isValidSHA256Hex(hash) {
			return nil, fmt.Errorf("checksums line %d: invalid SHA-256 hex %q", lineNum, hash)
		}
		filePart := strings.TrimSpace(trimmed[sep+1:])
		filePart = strings.TrimPrefix(filePart, "*")
		filePart = strings.TrimSpace(filePart)
		base := filepath.Base(filePart)
		if filePart == "" || filePart != base || base == "." || base == ".." || strings.ContainsAny(filePart, `/\`) {
			return nil, fmt.Errorf("checksums line %d: invalid asset filename %q", lineNum, filePart)
		}
		if prev, exists := out[filePart]; exists && prev != hash {
			return nil, fmt.Errorf("checksums line %d: conflicting hashes for %q", lineNum, filePart)
		}
		out[filePart] = hash
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("checksums manifest is empty")
	}
	return out, nil
}

func LookupChecksum(checksums map[string]string, assetName string) (string, error) {
	hash, ok := checksums[assetName]
	if !ok || strings.TrimSpace(hash) == "" {
		return "", fmt.Errorf("%w: checksum entry for %q missing", ErrAssetNotFound, assetName)
	}
	return hash, nil
}
