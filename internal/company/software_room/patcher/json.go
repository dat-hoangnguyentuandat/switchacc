// Reconstructed from ceo-kit.exe (.text 0x1401b75c0..0x1401b88a0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package patcher

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
)

const (
	primaryServerKey = "ceo-kit"
	legacyServerKey  = "ceo-plugin"
)

func object(raw []byte) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return make(map[string]json.RawMessage), nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("expected JSON object")
	}

	out := make(map[string]json.RawMessage)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, fmt.Errorf("invalid object key")
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("duplicate key %q", key)
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, err
		}
		out[key] = val
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("trailing JSON data")
	}
	return out, nil
}

func equalJSON(a, b []byte) bool {
	decode := func(data []byte) (any, error) {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		return v, nil
	}
	va, errA := decode(a)
	vb, errB := decode(b)
	if errA != nil || errB != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

// TransformJSON patches or unpatches the ceo-kit MCP entry in a JSON config file.
func TransformJSON(existing []byte, existed bool, binPath string, remove bool) ([]byte, bool, error) {
	if remove && !existed {
		return nil, false, nil
	}

	root, err := object(existing)
	if err != nil {
		return nil, false, err
	}

	var servers map[string]json.RawMessage
	if rawServers, ok := root["mcpServers"]; ok {
		servers, err = object(rawServers)
		if err != nil {
			return nil, false, fmt.Errorf("mcpServers: %w", err)
		}
	} else {
		if remove {
			return existing, false, nil
		}
		servers = make(map[string]json.RawMessage)
	}

	if remove {
		_, hasPrimary := servers[primaryServerKey]
		_, hasLegacy := servers[legacyServerKey]
		if !hasPrimary && !hasLegacy {
			return existing, false, nil
		}
		delete(servers, primaryServerKey)
		delete(servers, legacyServerKey)
	} else {
		var entry map[string]json.RawMessage
		if rawPrimary, ok := servers[primaryServerKey]; ok {
			entry, err = object(rawPrimary)
			if err != nil {
				return nil, false, fmt.Errorf("%s: %w", primaryServerKey, err)
			}
		} else if rawLegacy, ok := servers[legacyServerKey]; ok {
			entry, err = object(rawLegacy)
			if err != nil {
				return nil, false, fmt.Errorf("%s: %w", legacyServerKey, err)
			}
		} else {
			entry = make(map[string]json.RawMessage)
		}

		if _, hasURL := entry["url"]; hasURL {
			return nil, false, fmt.Errorf("plugin url conflicts with stdio command")
		}

		cmdBytes, err := json.Marshal(filepath.Clean(binPath))
		if err != nil {
			return nil, false, err
		}
		argsBytes, err := json.Marshal([]string{"mcp"})
		if err != nil {
			return nil, false, err
		}
		entry["command"] = cmdBytes
		entry["args"] = argsBytes

		entryBytes, err := json.Marshal(entry)
		if err != nil {
			return nil, false, err
		}
		servers[primaryServerKey] = entryBytes
		delete(servers, legacyServerKey)
	}

	serversBytes, err := json.Marshal(servers)
	if err != nil {
		return nil, false, err
	}
	root["mcpServers"] = serversBytes

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, false, err
	}
	encoded = append(encoded, '\n')
	if !json.Valid(encoded) {
		return nil, false, fmt.Errorf("invalid encoded JSON")
	}
	if existed && equalJSON(existing, encoded) {
		return existing, false, nil
	}
	return encoded, true, nil
}
