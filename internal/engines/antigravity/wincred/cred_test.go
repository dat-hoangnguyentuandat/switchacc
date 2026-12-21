package wincred

import (
	"path/filepath"
	"sync"
	"testing"

	"switchacc/internal/engines/antigravity/model"
)

func setupIsolatedWincred(t *testing.T) map[string]*model.TokenData {
	t.Helper()
	dir := t.TempDir()

	storeMu := sync.Mutex{}
	memKeyring := make(map[string]*model.TokenData)

	hooksMu.Lock()
	origHooks := hooks
	hooks = keyringHooks{
		target:        "test-legacy-target",
		unifiedTarget: "test-unified-target",
		readTarget: func(target string) (*model.TokenData, error) {
			storeMu.Lock()
			defer storeMu.Unlock()
			tok, ok := memKeyring[target]
			if !ok || tok == nil {
				return nil, ErrNotFound
			}
			cp := *tok
			return &cp, nil
		},
		writeTarget: func(target, userName string, token *model.TokenData) error {
			storeMu.Lock()
			defer storeMu.Unlock()
			cp := *token
			memKeyring[target] = &cp
			return nil
		},
		deleteTarget: func(target string) error {
			storeMu.Lock()
			defer storeMu.Unlock()
			delete(memKeyring, target)
			return nil
		},
	}
	hooksMu.Unlock()

	filePathOverrideMu.Lock()
	origStandalone := standalonePathOverride
	origCLI := cliTokenPathOverride
	origUnifiedFlag := unifiedFlagPathOverride
	standalonePathOverride = filepath.Join(dir, "gemini", defaultStandaloneFile)
	cliTokenPathOverride = filepath.Join(dir, "cli", defaultCLITokenFile)
	unifiedFlagPathOverride = filepath.Join(dir, "gemini", defaultUnifiedFlagFile)
	filePathOverrideMu.Unlock()

	t.Cleanup(func() {
		hooksMu.Lock()
		hooks = origHooks
		hooksMu.Unlock()

		filePathOverrideMu.Lock()
		standalonePathOverride = origStandalone
		cliTokenPathOverride = origCLI
		unifiedFlagPathOverride = origUnifiedFlag
		filePathOverrideMu.Unlock()
	})

	return memKeyring
}

func TestWriteTokenUnifiedDeletesOppositeLegacySlots(t *testing.T) {
	mem := setupIsolatedWincred(t)

	legacyTok := &model.TokenData{
		AccessToken:  "legacy-access",
		RefreshToken: "legacy-refresh",
		Unified:      false,
	}
	mem["test-legacy-target"] = legacyTok
	if err := WriteFileFallbackToken(legacyTok); err != nil {
		t.Fatalf("seed legacy file fallback: %v", err)
	}
	if err := WriteCLIFileFallbackToken(legacyTok); err != nil {
		t.Fatalf("seed legacy cli fallback: %v", err)
	}

	unifiedTok := &model.TokenData{
		AccessToken:  "unified-access",
		RefreshToken: "unified-refresh",
		Unified:      true,
	}
	if err := WriteToken(unifiedTok); err != nil {
		t.Fatalf("WriteToken(unified) failed: %v", err)
	}

	if _, exists := mem["test-legacy-target"]; exists {
		t.Fatalf("expected legacy keyring target to be deleted")
	}
	if flagFileExists(DefaultFileTokenPath()) {
		t.Fatalf("expected legacy file fallback to be deleted")
	}
	if flagFileExists(DefaultCLIFileTokenPath()) {
		t.Fatalf("expected legacy CLI file fallback to be deleted")
	}
	if !IsUnifiedSessionActive() {
		t.Fatalf("expected unified session flag to be active")
	}
	if err := VerifyWrittenSlotConsistency(unifiedTok); err != nil {
		t.Fatalf("VerifyWrittenSlotConsistency(unified) failed: %v", err)
	}
}

func TestWriteTokenLegacyDeletesOppositeUnifiedSlots(t *testing.T) {
	mem := setupIsolatedWincred(t)

	unifiedTok := &model.TokenData{
		AccessToken:  "unified-access",
		RefreshToken: "unified-refresh",
		Unified:      true,
	}
	mem["test-unified-target"] = unifiedTok
	if err := WriteUnifiedFileFallbackToken(unifiedTok); err != nil {
		t.Fatalf("seed unified file fallback: %v", err)
	}
	if err := WriteUnifiedCLIFileFallbackToken(unifiedTok); err != nil {
		t.Fatalf("seed unified cli fallback: %v", err)
	}
	if err := WriteUnifiedFlagFileAt(DefaultUnifiedSessionFlagPath()); err != nil {
		t.Fatalf("seed unified flag: %v", err)
	}

	legacyTok := &model.TokenData{
		AccessToken:  "legacy-access",
		RefreshToken: "legacy-refresh",
		Unified:      false,
	}
	if err := WriteToken(legacyTok); err != nil {
		t.Fatalf("WriteToken(legacy) failed: %v", err)
	}

	if _, exists := mem["test-unified-target"]; exists {
		t.Fatalf("expected unified keyring target to be deleted")
	}
	if flagFileExists(DefaultFileTokenPath() + unifiedTokenSuffix) {
		t.Fatalf("expected unified file fallback to be deleted")
	}
	if flagFileExists(DefaultCLIFileTokenPath() + unifiedTokenSuffix) {
		t.Fatalf("expected unified CLI file fallback to be deleted")
	}
	if IsUnifiedSessionActive() {
		t.Fatalf("expected all unified session flags to be deleted")
	}
	if err := VerifyWrittenSlotConsistency(legacyTok); err != nil {
		t.Fatalf("VerifyWrittenSlotConsistency(legacy) failed: %v", err)
	}
}

func TestVerifyWrittenSlotConsistencyDetectsDrift(t *testing.T) {
	mem := setupIsolatedWincred(t)

	unifiedTok := &model.TokenData{
		AccessToken:  "unified-access",
		RefreshToken: "unified-refresh",
		Unified:      true,
	}
	if err := WriteToken(unifiedTok); err != nil {
		t.Fatalf("WriteToken(unified) failed: %v", err)
	}

	// Lingering opposite legacy keyring entry must fail consistency check
	mem["test-legacy-target"] = &model.TokenData{AccessToken: "stale", RefreshToken: "stale"}
	if err := VerifyWrittenSlotConsistency(unifiedTok); err == nil {
		t.Fatalf("expected consistency error when opposite legacy keyring slot exists")
	}
	delete(mem, "test-legacy-target")

	// Missing unified flag must fail consistency check
	_ = DeleteAllUnifiedSessionFlags()
	if err := VerifyWrittenSlotConsistency(unifiedTok); err == nil {
		t.Fatalf("expected consistency error when unified sentinel flag is missing")
	}
}

func TestWriteTokenUpdatesExistingSameTypeFileFallbackInPlace(t *testing.T) {
	_ = setupIsolatedWincred(t)

	// 1. Unified: pre-existing unified file fallback is updated in-place rather than deleted
	oldUnified := &model.TokenData{AccessToken: "old-uni", RefreshToken: "old-uni-r", Unified: true}
	if err := WriteUnifiedFileFallbackToken(oldUnified); err != nil {
		t.Fatalf("seed unified file fallback: %v", err)
	}
	newUnified := &model.TokenData{AccessToken: "new-uni", RefreshToken: "new-uni-r", Unified: true}
	if err := WriteToken(newUnified); err != nil {
		t.Fatalf("WriteToken(unified): %v", err)
	}
	gotUni, err := ReadUnifiedFileFallbackToken()
	if err != nil {
		t.Fatalf("expected unified file fallback to be preserved and updated, got err: %v", err)
	}
	if gotUni.AccessToken != "new-uni" || gotUni.RefreshToken != "new-uni-r" {
		t.Fatalf("expected unified file fallback updated in-place, got %+v", gotUni)
	}

	// 2. Legacy: pre-existing legacy file fallback is updated in-place rather than deleted
	oldLegacy := &model.TokenData{AccessToken: "old-leg", RefreshToken: "old-leg-r", Unified: false}
	if err := WriteFileFallbackToken(oldLegacy); err != nil {
		t.Fatalf("seed legacy file fallback: %v", err)
	}
	newLegacy := &model.TokenData{AccessToken: "new-leg", RefreshToken: "new-leg-r", Unified: false}
	if err := WriteToken(newLegacy); err != nil {
		t.Fatalf("WriteToken(legacy): %v", err)
	}
	gotLeg, err := ReadFileFallbackToken()
	if err != nil {
		t.Fatalf("expected legacy file fallback to be preserved and updated, got err: %v", err)
	}
	if gotLeg.AccessToken != "new-leg" || gotLeg.RefreshToken != "new-leg-r" {
		t.Fatalf("expected legacy file fallback updated in-place, got %+v", gotLeg)
	}
	if flagFileExists(DefaultFileTokenPath() + unifiedTokenSuffix) {
		t.Fatalf("expected opposite unified file fallback to be deleted after legacy write")
	}
}

func TestCandidatesExcludeInactiveSlots(t *testing.T) {
	mem := setupIsolatedWincred(t)
	legacy := &model.TokenData{AccessToken: "old"}
	unified := &model.TokenData{AccessToken: "new", Unified: true}
	mem["test-legacy-target"] = legacy
	mem["test-unified-target"] = unified
	if err := WriteFileFallbackToken(legacy); err != nil {
		t.Fatal(err)
	}
	if err := WriteUnifiedFileFallbackToken(unified); err != nil {
		t.Fatal(err)
	}
	if err := WriteUnifiedFlagFileAt(DefaultUnifiedSessionFlagPath()); err != nil {
		t.Fatal(err)
	}
	c, err := ReadTokenCandidates()
	if err != nil || len(c) != 2 || c[0].Token.AccessToken != "new" || c[1].Token.AccessToken != "old" {
		t.Fatalf("expected only active keyring and file slots, got %d: %v", len(c), err)
	}
}
