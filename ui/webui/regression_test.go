package webui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecycleWriteFailureKeepsOriginal(t *testing.T) {
	s := &extraStore{binPath: t.TempDir()}
	called := false
	err := s.recycle("codex", "sample@example.com", struct{}{}, func() error { called = true; return nil })
	if err == nil || called || len(s.bin) != 0 {
		t.Fatal("failed backup must not delete original")
	}
}
func TestRecycleRollbackAndRetry(t *testing.T) {
	t.Setenv("SWITCHACC_DATA_DIR", t.TempDir())
	s := newExtraStore()
	removeErr := errors.New("still active")
	if err := s.recycle("codex", "sample@example.com", struct{}{}, func() error { return removeErr }); !errors.Is(err, removeErr) || len(newExtraStore().bin) != 0 {
		t.Fatal("rejected delete changed bin")
	}
	if err := s.recycle("codex", "sample@example.com", struct{}{}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	id := s.bin[0].ID
	if err := s.removeItem(id, func(RecycledAccount) error { return removeErr }); !errors.Is(err, removeErr) || len(newExtraStore().bin) != 1 {
		t.Fatal("lost backup after restore failed")
	}
	if err := s.removeItem(id, func(RecycledAccount) error { return nil }); err != nil || len(newExtraStore().bin) != 0 {
		t.Fatal("retry failed")
	}
}
func TestCodexUsageBreakdown(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var records string
	for i := 0; i < 2; i++ {
		ts := time.Now().AddDate(0, 0, i-1).Format(time.RFC3339)
		records += fmt.Sprintf(`{"timestamp":"%s","payload":{"model":"m%d","type":"token_count","info":{"last_token_usage":{"input_tokens":100,"cached_input_tokens":20,"output_tokens":30,"reasoning_output_tokens":5,"total_tokens":130}}}}`+"\n", ts, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "sample.jsonl"), []byte(records), 0600); err != nil {
		t.Fatal(err)
	}
	u := scanCodexTokenUsage("7d")
	if u.TotalTokens != 260 || u.ReasoningTokens != 10 || u.OutputTokens != 50 || len(u.ByModel) != 2 || len(u.Daily) != 2 {
		t.Fatalf("usage %+v", u)
	}
}
func TestDefaultDesktopSettingsRoundTrip(t *testing.T) {
	t.Setenv("SWITCHACC_DATA_DIR", t.TempDir())
	s := newDesktopSettingsStore()
	before := s.Get()
	s.Update(map[string]any{"antigravity_desktop_permission": "turbo"})
	s.Update(map[string]any{"restoreDefaults": true})
	if newDesktopSettingsStore().Get() != before {
		t.Fatal("restore differs from defaults")
	}
}
func TestAccountMetadataRoundTrip(t *testing.T) {
	t.Setenv("SWITCHACC_DATA_DIR", t.TempDir())
	s := newMetaStore()
	for _, provider := range []string{"codex", "antigravity"} {
		var m AccountMeta
		if err := json.Unmarshal([]byte(`{"tags":["qa"],"note":"Đã thử"}`), &m); err != nil {
			t.Fatal(err)
		}
		s.importMeta(provider, "sample@example.com", m)
		got := newMetaStore().Get(provider, "sample@example.com")
		if got.Note != m.Note || len(got.Tags) != 1 || got.Tags[0] != "qa" {
			t.Fatal("missing tags or notes")
		}
	}
}
