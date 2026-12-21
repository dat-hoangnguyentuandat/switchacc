package telemetry

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/store"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestModelRetryPolicy(t *testing.T) {
	for _, tc := range []struct {
		code, failures, want int
		failed               bool
	}{{429, 1, 2, false}, {503, 2, 3, false}, {500, 5, 3, true}, {404, 1, 1, true}, {403, 1, 1, true}} {
		t.Run(fmt.Sprint(tc.code), func(t *testing.T) {
			var n atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if int(n.Add(1)) <= tc.failures {
					w.WriteHeader(tc.code)
					return
				}
				fmt.Fprint(w, `{"models":{}}`)
			}))
			defer srv.Close()
			c := NewQuotaClient(nil)
			c.SetAvailableModelsEndpoint(srv.URL)
			c.retryDelay = time.Millisecond
			_, err := c.fetchAvailableModels(context.Background(), "fake", nil)
			if int(n.Load()) != tc.want || (err != nil) != tc.failed {
				t.Fatalf("calls=%d err=%v", n.Load(), err)
			}
		})
	}
}
func TestQuotaCycleBoundaries(t *testing.T) {
	now := time.Now()
	for hours, want := range map[int]string{-1: "", 0: "", 1: "5h", 12: "5h", 13: "", 24: "", 25: "weekly"} {
		if got := classifyBucketCycleWindow(ModelQuotaBucket{ResetTime: now.Add(time.Duration(hours) * time.Hour)}, now); got != want {
			t.Errorf("hours=%d got %q", hours, got)
		}
	}
}
func TestRefreshQuotaWindowsAndCache(t *testing.T) {
	raw, items, err := ParseQuotaSummaryWithBuckets([]byte(`{"response":{"groups":[{"buckets":[
 {"bucketId":"gemini-weekly","remainingFraction":0.13},
 {"bucketId":"gemini-5h","remainingFraction":0},
 {"bucketId":"3p-5h","remainingPercentage":20},
 {"bucketId":"3p-weekly","remainingFraction":0.60}
 ]}]}}`))
	if err != nil || len(raw) != 4 {
		t.Fatalf("parse %v %v", raw, err)
	}
	const email = "test@example.invalid"
	cache := NewQuotaCache(filepath.Join(t.TempDir(), "quota.json"))
	for i := 0; i < 2; i++ {
		d := &AccountQuotaData{Email: email, Tier: TierPro, RawBuckets: raw, Models: items}
		ResolveCanonicalBuckets(d)
		if !d.Gemini.HasFiveHour() || d.Gemini.FiveHourFraction != 0 || d.Gemini.WeeklyFraction != .13 || d.Claude.FiveHourFraction != .2 || d.Claude.WeeklyFraction != .6 || d.QuotaLevel != "Low Gemini" {
			t.Fatalf("bad windows %+v", d)
		}
		cache.Update(d)
		raw[0], raw[1] = raw[1], raw[0]
		raw[2], raw[3] = raw[3], raw[2]
	}
	cache.Update(&AccountQuotaData{Email: email, QuotaSummaryStale: true, Gemini: ModelQuotaBucket{ModelID: "gemini", WeeklyFraction: .95}})
	if err := cache.SaveToDisk(); err != nil {
		t.Fatal(err)
	}
	disk := NewQuotaCache(cache.FilePath())
	if err := disk.LoadFromDisk(); err != nil {
		t.Fatal(err)
	}
	d, ok := disk.Get(email)
	if !ok || !d.QuotaSummaryStale || !d.Gemini.HasFiveHour() || d.Gemini.WeeklyFraction != .13 {
		t.Fatalf("stale %+v", d)
	}
	for _, next := range []*AccountQuotaData{{Email: email, Status: QuotaStatusError, ErrorMessage: "invalid_grant"}, {Email: email, Tier: TierFree, QuotaSummaryStale: true}, {Email: email, QuotaSummaryStale: true, IsForbidden: true}} {
		cache.Update(d)
		cache.Update(next)
		got, _ := cache.Get(email)
		if got.Gemini.HasFiveHour() {
			t.Fatalf("reused incompatible quota %+v", got)
		}
	}
}

type quotaTestAccounts struct{ AccountSource }

func (quotaTestAccounts) ListAccounts() ([]AccountTokenInfo, error) {
	var out []AccountTokenInfo
	for i := 0; i < 9; i++ {
		out = append(out, AccountTokenInfo{Email: fmt.Sprintf("%d@example.invalid", i), TokenData: &model.TokenData{AccessToken: "fake"}})
	}
	out[0].Status = store.AccountStatusOff
	return out, nil
}
func (quotaTestAccounts) UpdateAccountTelemetryMetadata(string, string, string, *bool, *model.TokenData, *model.TokenData) error {
	return nil
}
func (quotaTestAccounts) GetAccountTosState(string) (bool, string, string, error) {
	return false, "", "", nil
}

type quotaTestClient struct {
	QuotaClientInterface
	active, peak atomic.Int32
	release      chan struct{}
	once         sync.Once
}

func (c *quotaTestClient) RetrieveUserQuotaWithToken(ctx context.Context, email string, tok *model.TokenData) (*AccountQuotaData, *model.TokenData, error) {
	n := c.active.Add(1)
	defer c.active.Add(-1)
	for peak := c.peak.Load(); peak < n; peak = c.peak.Load() {
		if c.peak.CompareAndSwap(peak, n) {
			break
		}
	}
	if n == 5 {
		c.once.Do(func() { close(c.release) })
	}
	select {
	case <-c.release:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	return &AccountQuotaData{Email: email}, tok, nil
}
func TestQuotaBatchConcurrency(t *testing.T) {
	c := &quotaTestClient{release: make(chan struct{})}
	pool := NewTelemetryPool(c, NewQuotaCache(filepath.Join(t.TempDir(), "cache.json")), quotaTestAccounts{})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	data, err := pool.PollAll(ctx)
	if err != nil || len(data) != 8 || c.peak.Load() != 5 {
		t.Fatalf("accounts=%d peak=%d err=%v", len(data), c.peak.Load(), err)
	}
}

func TestQuotaPollingSequence(t *testing.T) {
	var n atomic.Int32
	paths := []string{pathLoadCodeAssist, pathFetchAvailableModels, pathFetchAvailableModels, pathFetchAvailableModels, pathRetrieveUserQuotaSummary}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(n.Add(1)) - 1
		if i >= len(paths) || r.URL.Path != paths[i] || r.Method != "POST" {
			t.Errorf("unexpected request %d %s", i, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		switch i {
		case 0:
			fmt.Fprint(w, `{"cloudaicompanionProject":"test-project","currentTier":{"id":"pro"}}`)
		case 1, 2, 3:
			w.WriteHeader(503)
		case 4:
			fmt.Fprint(w, `{"quota_buckets":[{"model_id":"gemini-weekly","remaining_fraction":0.42}]}`)
		}
	}))
	defer srv.Close()
	c := NewQuotaClient(nil)
	c.endpoint = srv.URL
	c.retryDelay = time.Millisecond
	cache := NewQuotaCache(filepath.Join(t.TempDir(), "cache.json"))
	pool := NewTelemetryPool(c, cache, nil)
	const email = "test@example.invalid"
	data, err := pool.PollActiveToken(context.Background(), email, &model.TokenData{Email: email, AccessToken: "fake", Expiry: time.Now().Add(time.Hour)})
	if err != nil || data == nil || data.QuotaSummaryStale || data.Gemini.HasFiveHour() || data.Gemini.WeeklyFraction != .42 || int(n.Load()) != len(paths) {
		t.Fatalf("calls=%d result=%+v err=%v", n.Load(), data, err)
	}
	disk := NewQuotaCache(cache.FilePath())
	if err := disk.LoadFromDisk(); err != nil {
		t.Fatal(err)
	}
	if d, ok := disk.Get(email); !ok || d.Gemini.WeeklyFraction != .42 {
		t.Fatal("active quota not persisted")
	}
}
func TestFreeWeeklySelection(t *testing.T) {
	d := &AccountQuotaData{Tier: TierFree, Models: []ModelQuotaItem{{Name: "gemini-pro", Percentage: 70}, {Name: "gemini-high", Percentage: 35}, {Name: "gemini-5h", Percentage: 1}, {Name: "gemini-test", QuotaInfoMissing: true}}}
	ResolveCanonicalBuckets(d)
	if d.Gemini.HasFiveHour() || d.Gemini.WeeklyFraction != .35 {
		t.Fatalf("free quota %+v", d.Gemini)
	}
}

func TestModelRetryCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(429)
		cancel()
	}))
	defer srv.Close()
	c := NewQuotaClient(nil)
	c.SetAvailableModelsEndpoint(srv.URL)
	_, err := c.fetchAvailableModels(ctx, "fake", nil)
	if err != context.Canceled || calls.Load() != 1 {
		t.Fatalf("calls=%d err=%v", calls.Load(), err)
	}
}
