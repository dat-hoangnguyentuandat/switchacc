// Reconstructed from ceo-kit.exe (.text 0x1401e4d60..0x1401e6480)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package mcpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const (
	errCodeParseError     = -32700
	errCodeInvalidRequest = -32600
	errCodeMethodNotFound = -32601
	errCodeInvalidParams  = -32602
	errCodeInternalError  = -32603
)

var integerIDRegex = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

type rpcPacket struct {
	Raw     map[string]any
	ID      any
	HasID   bool
	Method  string
	Params  map[string]any
	Version string
}

func decodeMessage(line []byte) (*rpcPacket, int, error) {
	if !json.Valid(line) {
		return nil, errCodeParseError, fmt.Errorf("Parse error")
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return nil, errCodeInvalidRequest, fmt.Errorf("Invalid Request")
	}

	pkt := &rpcPacket{Raw: obj}
	if v, ok := obj["jsonrpc"].(string); !ok || v != "2.0" {
		return nil, errCodeInvalidRequest, fmt.Errorf("Invalid Request")
	} else {
		pkt.Version = v
	}

	if idVal, hasID := obj["id"]; hasID {
		pkt.HasID = true
		switch id := idVal.(type) {
		case string:
			pkt.ID = id
		case json.Number:
			if !integerIDRegex.MatchString(id.String()) {
				return nil, errCodeInvalidRequest, fmt.Errorf("Invalid request ID")
			}
			pkt.ID = id
		default:
			return nil, errCodeInvalidRequest, fmt.Errorf("Invalid request ID")
		}
	}

	methodVal, hasMethod := obj["method"]
	if !hasMethod {
		return nil, errCodeInvalidRequest, fmt.Errorf("Invalid Request")
	}
	methodStr, ok := methodVal.(string)
	if !ok || strings.TrimSpace(methodStr) == "" {
		return nil, errCodeInvalidRequest, fmt.Errorf("Invalid Request")
	}
	pkt.Method = methodStr

	if rawParams, hasParams := obj["params"]; hasParams && rawParams != nil {
		pm, ok := rawParams.(map[string]any)
		if !ok {
			return pkt, errCodeInvalidParams, fmt.Errorf("params must be an object")
		}
		pkt.Params = pm
	}
	return pkt, 0, nil
}

func validateParams(pkt *rpcPacket) error {
	if pkt == nil {
		return fmt.Errorf("Invalid Request")
	}
	params := pkt.Params
	switch pkt.Method {
	case "initialize":
		if params == nil {
			return fmt.Errorf("params must be an object")
		}
		pv, ok := params["protocolVersion"].(string)
		if !ok || strings.TrimSpace(pv) == "" {
			return fmt.Errorf("protocolVersion is required")
		}
		if caps, exists := params["capabilities"]; exists && caps != nil {
			if _, ok := caps.(map[string]any); !ok {
				return fmt.Errorf("capabilities must be an object")
			}
		}
		ciRaw, exists := params["clientInfo"]
		if !exists || ciRaw == nil {
			return fmt.Errorf("clientInfo must be an object")
		}
		ci, ok := ciRaw.(map[string]any)
		if !ok {
			return fmt.Errorf("clientInfo must be an object")
		}
		for _, field := range []string{"name", "version"} {
			v, ok := ci[field].(string)
			if !ok || strings.TrimSpace(v) == "" {
				return fmt.Errorf("clientInfo.%s is required", field)
			}
		}

	case "resources/read":
		if params == nil {
			return fmt.Errorf("params must be an object")
		}
		uri, ok := params["uri"].(string)
		if !ok || strings.TrimSpace(uri) == "" {
			return fmt.Errorf("%s must be a nonempty string", "uri")
		}

	case "prompts/get":
		if params == nil {
			return fmt.Errorf("params must be an object")
		}
		name, ok := params["name"].(string)
		if !ok || strings.TrimSpace(name) == "" {
			return fmt.Errorf("%s must be a nonempty string", "name")
		}

	case "tools/call":
		if params == nil {
			return fmt.Errorf("params must be an object")
		}
		name, ok := params["name"].(string)
		if !ok || strings.TrimSpace(name) == "" {
			return fmt.Errorf("%s must be a nonempty string", "name")
		}
		var args map[string]any
		if rawArgs, exists := params["arguments"]; exists && rawArgs != nil {
			m, ok := rawArgs.(map[string]any)
			if !ok {
				return fmt.Errorf("arguments must be an object")
			}
			args = m
		}
		if args != nil {
			checkNonEmpty := func(field string) (string, bool, error) {
				v, ok := args[field]
				if !ok || v == nil {
					return "", false, nil
				}
				s, ok := v.(string)
				if !ok || strings.TrimSpace(s) == "" {
					return "", true, fmt.Errorf("%s must be a nonempty string", field)
				}
				return strings.TrimSpace(s), true, nil
			}
			lane, hasLane, err := checkNonEmpty("lane")
			if err != nil {
				return err
			}
			role, hasRole, err := checkNonEmpty("role")
			if err != nil {
				return err
			}
			if hasLane && hasRole && !strings.EqualFold(lane, role) {
				return fmt.Errorf("conflicting %s and %s", "lane", "role")
			}
			ref, hasRef, err := checkNonEmpty("reference")
			if err != nil {
				return err
			}
			sub, hasSub, err := checkNonEmpty("subcommand")
			if err != nil {
				return err
			}
			if hasRef && hasSub && !strings.EqualFold(ref, sub) {
				return fmt.Errorf("conflicting %s and %s", "reference", "subcommand")
			}
			if _, _, err := checkNonEmpty("command"); err != nil {
				return err
			}
		}
	}
	return nil
}

func writePacket(w io.Writer, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

func protocolError(w io.Writer, id any, code int, msg string) error {
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    code,
			"message": msg,
		},
	}
	return writePacket(w, resp)
}
