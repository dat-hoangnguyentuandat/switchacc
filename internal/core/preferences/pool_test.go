package preferences

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestAccountPool(t *testing.T) {
	ids := []string{"a", "b", "c", "d", "e"}
	key := func(s string) string { return s }
	pool, err := NewAccountPool(map[string]string{"A": "normal", "b": "low", "d": "high", "e": "normal"})
	if err != nil {
		t.Fatal(err)
	}
	if got := SelectPool(pool, ids, key); !slices.Equal(got, []string{"d", "a", "e", "b"}) {
		t.Fatal(got)
	}
	if got := SelectPool(nil, ids, key); !slices.Equal(got, ids) {
		t.Fatal(got)
	}
	if _, err := NewAccountPool(map[string]string{"a": "wrong"}); err == nil {
		t.Fatal("invalid priority accepted")
	}
	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := SaveUIPreferences(path, &UIPreferences{AGPool: pool, CodexPool: AccountPool{}}); err != nil {
		t.Fatal(err)
	}
	saved, err := LoadUIPreferences(path)
	if err != nil || saved.AGPool["a"] != "normal" || len(SelectPool(saved.CodexPool, ids, key)) != 0 {
		t.Fatal(saved, err)
	}
}
