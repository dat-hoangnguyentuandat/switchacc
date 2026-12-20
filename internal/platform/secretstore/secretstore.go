package secretstore

import (
	"encoding/base64"
	"errors"
	"strings"
)

const (
	DefaultAntigravityTarget             = "LegacyGeneric:target=gemini:antigravity"
	DefaultAntigravityTargetAlias        = "gemini:antigravity"
	DefaultAntigravityUnifiedTarget      = "LegacyGeneric:target=gemini:antigravity-unified"
	DefaultAntigravityUnifiedTargetAlias = "gemini:antigravity-unified"

	goKeyringBase64Prefix = "go-keyring-base64:"
)

var (
	ErrNotFound        = errors.New("credential not found")
	ErrInvalidPayload  = errors.New("invalid or empty token payload")
	ErrEmptyTarget     = errors.New("target name cannot be empty")
	ErrPayloadTooLarge = errors.New("credential payload exceeds platform secret store limit")
)

func unwrapSecretPayload(raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return raw, nil
	}

	trimmed := strings.Trim(string(raw), " \t\r\n\x00")
	if !strings.HasPrefix(trimmed, goKeyringBase64Prefix) {
		return raw, nil
	}

	encoded := strings.TrimRight(strings.TrimPrefix(trimmed, goKeyringBase64Prefix), " \t\r\n\x00")
	if encoded == "" {
		return nil, ErrInvalidPayload
	}

	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(encoded, "="))
		if err != nil {
			return nil, ErrInvalidPayload
		}
	}
	if len(decoded) == 0 {
		return nil, ErrInvalidPayload
	}
	return decoded, nil
}

func ReadRaw(target string) ([]byte, error) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return nil, ErrEmptyTarget
	}
	raw, err := readRawPlatform(trimmed)
	if err != nil {
		return nil, err
	}
	return unwrapSecretPayload(raw)
}

func WriteRaw(target, userName string, payload []byte) error {
	trimmedTarget := strings.TrimSpace(target)
	if trimmedTarget == "" {
		return ErrEmptyTarget
	}
	if len(payload) == 0 {
		return ErrInvalidPayload
	}
	return writeRawPlatform(trimmedTarget, strings.TrimSpace(userName), payload)
}

func DeleteRaw(target string) error {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return nil
	}
	return deleteRawPlatform(trimmed)
}

func IsDefaultAntigravityTarget(target string) bool {
	trimmed := strings.TrimSpace(target)
	return strings.EqualFold(trimmed, DefaultAntigravityTarget) ||
		strings.EqualFold(trimmed, DefaultAntigravityTargetAlias)
}

func IsDefaultAntigravityUnifiedTarget(target string) bool {
	trimmed := strings.TrimSpace(target)
	return strings.EqualFold(trimmed, DefaultAntigravityUnifiedTarget) ||
		strings.EqualFold(trimmed, DefaultAntigravityUnifiedTargetAlias)
}
