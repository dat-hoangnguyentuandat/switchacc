// Reconstructed from ceo-kit.exe (.text 0x1401e7300..0x1401ebd20)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package mcpserver

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"switchacc/internal/company/software_room/aicontext"
	"switchacc/internal/company/software_room/virtualfs"
	"switchacc/internal/core/version"
)

const mcpProtocolVersion = "2024-11-05"

// ErrNotFound is returned when a requested role or reference does not exist in the asset tree.
var ErrNotFound = errors.New("virtualfs: resource not found")

// Server implements the CEO-Kit stdio JSON-RPC 2.0 MCP server.
type Server struct {
	tree    *virtualfs.VirtualAssetTree
	catalog *virtualfs.Catalog
	in      io.Reader
	out     io.Writer
	errOut  io.Writer

	mu                  sync.Mutex
	writeMu             sync.Mutex
	initOnce            sync.Once
	clientSupportsRoots bool
	rootsSeq            int
	pendingRootsID      string
	pendingRootsExpiry  time.Time
	workspaceRoot       string
	rootsReason         string
}

// NewServer constructs a new stdio MCP Server.
func NewServer(tree *virtualfs.VirtualAssetTree, catalog *virtualfs.Catalog, in io.Reader, out, errOut io.Writer) *Server {
	return &Server{
		tree:    tree,
		catalog: catalog,
		in:      in,
		out:     out,
		errOut:  errOut,
	}
}

func wrapRoleLookupError(role string, err error) error {
	if errors.Is(err, ErrNotFound) {
		if hint := virtualfs.RemovedRoleHint(role); hint != "" {
			return fmt.Errorf("%w: %s", err, hint)
		}
	}
	return err
}

func wrapReferenceLookupError(role, ref string, err error) error {
	if errors.Is(err, ErrNotFound) {
		if hint := virtualfs.RemovedReferenceHint(role, ref); hint != "" {
			return fmt.Errorf("%w: %s", err, hint)
		}
		return wrapRoleLookupError(role, err)
	}
	return err
}

func (s *Server) triggerInitialized() {
	s.initOnce.Do(func() {})
}

// Serve runs the stdio JSON-RPC message loop until EOF or context cancellation.
func (s *Server) Serve(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	defer close(done)

	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.expireRootsRequest()
			}
		}
	}()

	reader := bufio.NewReader(s.in)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				raw := []byte(trimmed)
				if !s.handleRootsMessage(raw) {
					pkt, code, decErr := decodeMessage(raw)
					if decErr != nil {
						var id any
						if pkt != nil && pkt.HasID {
							id = pkt.ID
						}
						s.writeMu.Lock()
						_ = protocolError(s.out, id, code, decErr.Error())
						s.writeMu.Unlock()
					} else {
						if pkt.Method == "notifications/initialized" {
							s.requestRoots()
						} else if valErr := validateParams(pkt); valErr != nil {
							if pkt.HasID {
								s.writeMu.Lock()
								_ = protocolError(s.out, pkt.ID, errCodeInvalidParams, valErr.Error())
								s.writeMu.Unlock()
							}
						} else {
							s.handleMessage(ctx, pkt)
						}
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (s *Server) syncContext(ctx context.Context) aicontext.SyncResult {
	s.expireRootsRequest()
	s.mu.Lock()
	root := s.workspaceRoot
	reason := s.rootsReason
	s.mu.Unlock()

	if root == "" {
		if reason == "" {
			reason = "workspace_unresolved"
		}
		return aicontext.SyncResult{
			Status: "skipped",
			Reason: reason,
		}
	}
	res := aicontext.SyncWorkspace(ctx, root, s.catalog)
	res.Warn(s.errOut)
	return res
}

func (s *Server) handleMessage(ctx context.Context, pkt *rpcPacket) {
	if pkt.Method == "notifications/initialized" {
		return
	}

	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      pkt.ID,
	}

	switch pkt.Method {
	case "initialize":
		s.triggerInitialized()
		if caps, ok := pkt.Params["capabilities"].(map[string]any); ok {
			if _, hasRoots := caps["roots"]; hasRoots {
				s.mu.Lock()
				s.clientSupportsRoots = true
				s.mu.Unlock()
			}
		}
		resp["result"] = map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities": map[string]any{
				"resources": map[string]any{"subscribe": false, "listChanged": false},
				"tools":     map[string]any{"listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "ceo-kit",
				"version": version.Version,
			},
		}

	case "ping":
		resp["result"] = map[string]any{}

	case "resources/list":
		if s.tree == nil {
			resp["error"] = map[string]any{"code": errCodeInternalError, "message": "VirtualAssetTree is nil"}
		} else {
			entries := s.tree.ListEntries()
			resources := make([]map[string]any, 0, len(entries))
			for _, e := range entries {
				resources = append(resources, map[string]any{
					"uri":         e.URI,
					"name":        fmt.Sprintf("%s (%s for %s)", e.Name, e.Category, e.Role),
					"description": e.AssetPath,
					"mimeType":    "text/markdown",
				})
			}
			resp["result"] = map[string]any{"resources": resources}
		}

	case "resources/read":
		uri, _ := pkt.Params["uri"].(string)
		if s.tree == nil {
			resp["error"] = map[string]any{"code": errCodeInternalError, "message": "VirtualAssetTree is nil"}
		} else if entry, ok := s.tree.FindByURI(uri); !ok {
			resp["error"] = map[string]any{
				"code":    errCodeInvalidParams,
				"message": fmt.Sprintf("Resource not found: %s", uri),
			}
		} else {
			resp["result"] = map[string]any{
				"contents": []map[string]any{
					{
						"uri":      entry.URI,
						"mimeType": "text/markdown",
						"text":     entry.Content,
					},
				},
			}
		}

	case "prompts/list":
		if s.tree == nil {
			resp["error"] = map[string]any{"code": errCodeInternalError, "message": "VirtualAssetTree is nil"}
		} else {
			var prompts []map[string]any
			for _, e := range s.tree.ListEntries() {
				if e.Category != "skill" {
					continue
				}
				prompts = append(prompts, map[string]any{
					"name":        e.Role,
					"description": "Load the " + e.Role + " SKILL instructions; does not create an agent.",
				})
			}
			resp["result"] = map[string]any{"prompts": prompts}
		}

	case "prompts/get":
		name, _ := pkt.Params["name"].(string)
		if s.tree == nil {
			resp["error"] = map[string]any{"code": errCodeInternalError, "message": "VirtualAssetTree is nil"}
		} else if entry, ok := s.tree.GetSkill(name); !ok {
			err := wrapRoleLookupError(name, ErrNotFound)
			resp["error"] = map[string]any{"code": errCodeInvalidParams, "message": err.Error()}
		} else {
			syncRes := s.syncContext(ctx)
			resp["result"] = map[string]any{
				"_meta": map[string]any{
					"ceo-kit/context-sync": syncRes.Status,
				},
				"messages": []map[string]any{
					{
						"role": "user",
						"content": map[string]any{
							"type": "text",
							"text": entry.Content,
						},
					},
				},
			}
		}

	case "tools/list":
		resp["result"] = map[string]any{
			"tools": []map[string]any{
				{
					"name":        "get_lane_skill",
					"description": "Load the core SKILL.md instructions for a software room lane.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"lane": map[string]any{"type": "string", "description": "Lane/role name (e.g. ceo, engineer, coder, qa, release)"},
						},
						"required": []string{"lane"},
					},
				},
				{
					"name":        "get_lane_reference",
					"description": "Load a specific reference or template document for a lane.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"lane":      map[string]any{"type": "string", "description": "Lane/role name"},
							"reference": map[string]any{"type": "string", "description": "Reference or template name"},
						},
						"required": []string{"lane", "reference"},
					},
				},
				{
					"name":        "ceo_kit",
					"description": "Load the CEO operating instructions.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "ceo_command",
					"description": "Resolve a ceo-kit command string (e.g. 'ceo', 'release app-desktop/workflow').",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"command": map[string]any{"type": "string", "description": "Command arguments"},
						},
						"required": []string{"command"},
					},
				},
			},
		}

	case "tools/call":
		toolName, _ := pkt.Params["name"].(string)
		args, _ := pkt.Params["arguments"].(map[string]any)
		if s.tree == nil {
			resp["error"] = map[string]any{"code": errCodeInternalError, "message": "VirtualAssetTree is nil"}
		} else {
			entry, callErr := s.resolveToolCall(toolName, args)
			if callErr != nil {
				resp["error"] = map[string]any{"code": errCodeInvalidParams, "message": callErr.Error()}
			} else {
				syncRes := s.syncContext(ctx)
				resp["result"] = map[string]any{
					"_meta": map[string]any{
						"ceo-kit/context-sync": syncRes.Status,
					},
					"content": []map[string]any{
						{
							"type": "text",
							"text": entry.Content,
						},
					},
				}
			}
		}

	default:
		if !pkt.HasID {
			return
		}
		resp["error"] = map[string]any{
			"code":    errCodeMethodNotFound,
			"message": "Method not found",
		}
	}

	if !pkt.HasID {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = writePacket(s.out, resp)
}

func (s *Server) resolveToolCall(toolName string, args map[string]any) (*virtualfs.AssetEntry, error) {
	strArg := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}

	switch toolName {
	case "ceo_kit":
		e, ok := s.tree.GetSkill("ceo")
		if !ok {
			return nil, wrapRoleLookupError("ceo", ErrNotFound)
		}
		return e, nil

	case "get_lane_skill":
		lane := strArg("lane", "role")
		e, ok := s.tree.GetSkill(lane)
		if !ok {
			return nil, wrapRoleLookupError(lane, ErrNotFound)
		}
		return e, nil

	case "get_lane_reference":
		lane := strArg("lane", "role")
		ref := strArg("reference", "subcommand")
		e, ok := s.tree.GetReference(lane, ref)
		if !ok {
			return nil, wrapReferenceLookupError(lane, ref, ErrNotFound)
		}
		return e, nil

	case "ceo_command":
		cmd := strArg("command")
		fields := strings.Fields(cmd)
		if len(fields) == 0 {
			return nil, fmt.Errorf("command must be a nonempty string")
		}
		if len(fields) == 1 {
			e, ok := s.tree.GetSkill(fields[0])
			if !ok {
				return nil, wrapRoleLookupError(fields[0], ErrNotFound)
			}
			return e, nil
		}
		if len(fields) == 2 {
			e, ok := s.tree.GetReference(fields[0], fields[1])
			if !ok {
				return nil, wrapReferenceLookupError(fields[0], fields[1], ErrNotFound)
			}
			return e, nil
		}
		return nil, fmt.Errorf("extra command arguments")

	default:
		return nil, fmt.Errorf("unknown tool: %s", toolName)
	}
}
