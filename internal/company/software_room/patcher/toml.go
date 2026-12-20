// Reconstructed from ceo-kit.exe (.text 0x1401b8ee0..0x1401b98e0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package patcher

import (
	"bytes"
	"fmt"
	"path/filepath"
	"reflect"

	"github.com/pelletier/go-toml/v2"
)

// TransformTOML patches or unpatches the ceo-kit MCP entry in a TOML config file (e.g. Codex config.toml).
func TransformTOML(existing []byte, existed bool, binPath string, remove bool) ([]byte, bool, error) {
	if remove && !existed {
		return nil, false, nil
	}

	root := make(map[string]any)
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := toml.Unmarshal(existing, &root); err != nil {
			return nil, false, err
		}
	}

	var servers map[string]any
	if rawServers, ok := root["mcp_servers"]; ok {
		m, ok := rawServers.(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("mcp_servers must be a table")
		}
		servers = m
	} else {
		if remove {
			return existing, false, nil
		}
		servers = make(map[string]any)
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
		var entry map[string]any
		if rawPrimary, ok := servers[primaryServerKey]; ok {
			m, ok := rawPrimary.(map[string]any)
			if !ok {
				return nil, false, fmt.Errorf("%s must be a table", primaryServerKey)
			}
			entry = m
		} else if rawLegacy, ok := servers[legacyServerKey]; ok {
			m, ok := rawLegacy.(map[string]any)
			if !ok {
				return nil, false, fmt.Errorf("%s must be a table", legacyServerKey)
			}
			entry = m
		} else {
			entry = make(map[string]any)
		}

		if _, hasURL := entry["url"]; hasURL {
			return nil, false, fmt.Errorf("plugin url conflicts with stdio command")
		}

		entry["command"] = filepath.Clean(binPath)
		entry["args"] = []string{"mcp"}
		servers[primaryServerKey] = entry
		delete(servers, legacyServerKey)
	}

	root["mcp_servers"] = servers

	encoded, err := toml.Marshal(root)
	if err != nil {
		return nil, false, err
	}

	if existed && len(bytes.TrimSpace(existing)) > 0 {
		var beforeMap, afterMap map[string]any
		if err1 := toml.Unmarshal(existing, &beforeMap); err1 == nil {
			if err2 := toml.Unmarshal(encoded, &afterMap); err2 == nil && reflect.DeepEqual(beforeMap, afterMap) {
				return existing, false, nil
			}
		}
	}
	return encoded, true, nil
}
