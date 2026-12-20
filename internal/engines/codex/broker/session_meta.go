package broker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchacc/internal/platform/credentialio"
	"switchacc/internal/platform/paths"
)

type ActiveSessionMeta struct {
	Version          int    `json:"version"`
	CodexHome        string `json:"codex_home"`
	ControlAddr      string `json:"control_addr"`
	Token            string `json:"token"`
	DesktopPID       int    `json:"desktop_pid"`
	StagedBrokerPath string `json:"staged_broker_path"`
	RealCodexPath    string `json:"real_codex_path"`
	StartedAtUnixMS  int64  `json:"started_at_unix_ms"`
}

type LaunchSession struct {
	Meta         ActiveSessionMeta
	MetaPath     string
	EnvOverrides map[string]string
	Staged       StagedBroker
}

// NormalizeCodexHome resolves and cleans the effective CODEX_HOME directory.
func NormalizeCodexHome(codexHome string) string {
	codexHome = strings.TrimSpace(codexHome)
	if codexHome == "" {
		codexHome = strings.TrimSpace(os.Getenv("CODEX_HOME"))
	}
	if codexHome == "" {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			codexHome = filepath.Join(strings.TrimSpace(home), ".codex")
		}
	}
	return paths.CleanAbs(codexHome)
}

func codexHomeHashHex(codexHome string) string {
	norm := strings.ToLower(NormalizeCodexHome(codexHome))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

// SessionMetaPath returns the path to the active session metadata JSON for codexHome.
func SessionMetaPath(codexHome string) string {
	hashHex := codexHomeHashHex(codexHome)
	cacheDir := strings.TrimSpace(paths.CodexBrokerCacheDir())
	if cacheDir == "" {
		return ""
	}
	if len(hashHex) > 12 {
		hashHex = hashHex[:12]
	}
	return filepath.Join(cacheDir, "sessions", hashHex+".json")
}

// NewSessionToken generates a random 32-byte hex-encoded session token.
func NewSessionToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate broker session token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// WriteActiveSession persists meta to metaPath with private permissions.
func WriteActiveSession(metaPath string, meta ActiveSessionMeta) error {
	metaPath = paths.CleanAbs(metaPath)
	if metaPath == "" {
		return errors.New("empty active session path")
	}
	if err := credentialio.PrivateDir(filepath.Dir(metaPath)); err != nil {
		return fmt.Errorf("prepare session metadata dir: %w", err)
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return credentialio.Write(metaPath, data)
}

// ReadActiveSession reads the active session metadata for codexHome.
func ReadActiveSession(codexHome string) (ActiveSessionMeta, bool, error) {
	p := SessionMetaPath(codexHome)
	if p == "" {
		return ActiveSessionMeta{}, false, nil
	}
	return ReadActiveSessionFromPath(p)
}

// ReadActiveSessionFromPath reads and validates an ActiveSessionMeta file from path.
func ReadActiveSessionFromPath(metaPath string) (ActiveSessionMeta, bool, error) {
	metaPath = paths.CleanAbs(metaPath)
	if metaPath == "" {
		return ActiveSessionMeta{}, false, nil
	}
	data, err := credentialio.Read(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return ActiveSessionMeta{}, false, nil
		}
		return ActiveSessionMeta{}, false, err
	}
	var meta ActiveSessionMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return ActiveSessionMeta{}, false, fmt.Errorf("parse active session metadata: %w", err)
	}
	if strings.TrimSpace(meta.ControlAddr) == "" || strings.TrimSpace(meta.Token) == "" {
		return ActiveSessionMeta{}, false, nil
	}
	return meta, true, nil
}

// ClearActiveSession removes the active session metadata file for codexHome.
func ClearActiveSession(codexHome string) error {
	p := SessionMetaPath(codexHome)
	if p == "" {
		return nil
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// PrepareLaunchSession stages the broker binary, allocates a pipe & token, writes session metadata,
// and returns the environment overrides for launching Codex Desktop through the broker.
func PrepareLaunchSession(ctx context.Context, codexHome, installRoot string) (LaunchSession, error) {
	normHome := NormalizeCodexHome(codexHome)
	staged, err := StageBrokerBinary(ctx, installRoot)
	if err != nil {
		return LaunchSession{}, err
	}

	hashHex := codexHomeHashHex(normHome)
	if len(hashHex) > 12 {
		hashHex = hashHex[:12]
	}
	controlAddr := `\\.\pipe\tcs-codex-broker-` + hashHex

	token, err := NewSessionToken()
	if err != nil {
		return LaunchSession{}, err
	}

	selfExe, _ := os.Executable()
	realCodex, _ := ResolveRealCodexCLI(os.Environ(), selfExe)

	metaPath := SessionMetaPath(normHome)
	meta := ActiveSessionMeta{
		Version:          SessionMetaVersion,
		CodexHome:        normHome,
		ControlAddr:      controlAddr,
		Token:            token,
		StagedBrokerPath: staged.Path,
		RealCodexPath:    realCodex,
		StartedAtUnixMS:  time.Now().UnixMilli(),
	}
	if err := WriteActiveSession(metaPath, meta); err != nil {
		return LaunchSession{}, err
	}

	envOverrides := map[string]string{
		"CODEX_CLI_PATH": staged.Path,
		EnvBrokerAddr:    controlAddr,
		EnvBrokerToken:   token,
		EnvBrokerMode:    "1",
	}
	if strings.TrimSpace(realCodex) != "" {
		envOverrides[EnvRealCLI] = realCodex
	}

	return LaunchSession{
		Meta:         meta,
		MetaPath:     metaPath,
		EnvOverrides: envOverrides,
		Staged:       staged,
	}, nil
}
