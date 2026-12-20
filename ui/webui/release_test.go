package webui

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"switchacc/internal/core/version"
)

type releaseFixture struct {
	code int
	body string
}

func (f *releaseFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: f.code, Body: io.NopCloser(strings.NewReader(f.body)), Header: make(http.Header), Request: req}, nil
}
func TestOfflineRelease(t *testing.T) {
	old := http.DefaultTransport
	f := &releaseFixture{}
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = old })
	b := Backend{updState: newAppUpdaterState()}
	for _, tc := range []struct {
		name          string
		code          int
		payload, want string
	}{
		{"current", 200, `{"tag_name":"v` + version.Version + `"}`, "up_to_date"},
		{"prerelease", 200, `{"tag_name":"v99.0.0","prerelease":true}`, "up_to_date"},
		{"server-error", 503, "", "error"},
		{"invalid-json", 200, "{", "error"},
		{"new-version", 200, `{"tag_name":"v99.0.0","assets":[{"name":"switchacc-windows-amd64.exe","browser_download_url":"https://example.invalid/app.exe"}]}`, "available"},
		{"removed-release", 404, "", "up_to_date"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.code, f.body = tc.code, tc.payload
			result := b.checkGitHubRelease(context.Background())
			if result.Status != tc.want {
				t.Errorf("got %s want %s", result.Status, tc.want)
			}
			if tc.name == "new-version" && result.AssetURL == "" {
				t.Error("missing release asset")
			}
			if tc.name == "removed-release" && result.AssetURL != "" {
				t.Error("stale asset URL after release removed")
			}
		})
	}
}
