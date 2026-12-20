// Reconstructed from ceo-kit.exe (.text 0x140127ce0..0x14012a7a0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package virtualfs

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var removedReleaseReferenceHints = map[string]string{
	"bump-version":           `Release reference "bump-version" has moved to 2-level branch paths (no 1-level alias): use "app-desktop/bump-version", "web-vps/bump-version", or "web-pc-docker/bump-version".`,
	"workflow":               `Release reference "workflow" requires a branch prefix: use "app-desktop/workflow", "web-vps/workflow", or "web-pc-docker/workflow".`,
	"build-windows":          `Release reference "build-windows" has moved to "app-desktop/build-windows" (no 1-level alias).`,
	"build-mac":              `Release reference "build-mac" has moved to "app-desktop/build-mac" (no 1-level alias).`,
	"build-linux":            `Release reference "build-linux" has moved to "app-desktop/build-linux" (no 1-level alias).`,
	"push-clean-github":      `Release reference "push-clean-github" has moved to "app-desktop/push-clean-github" (no 1-level alias).`,
	"publish-release-github": `Release reference "publish-release-github" has moved to "app-desktop/publish-release-github" (no 1-level alias).`,
}

// VirtualAssetTree holds indexed embedded skill, reference, and template entries.
type VirtualAssetTree struct {
	mu      sync.RWMutex
	entries []*AssetEntry
	byURI   map[string]*AssetEntry
	bySkill map[string]*AssetEntry
	byRef   map[string]*AssetEntry
}

// NewVirtualAssetTree constructs an empty VirtualAssetTree.
func NewVirtualAssetTree() *VirtualAssetTree {
	return &VirtualAssetTree{
		byURI:   make(map[string]*AssetEntry),
		bySkill: make(map[string]*AssetEntry),
		byRef:   make(map[string]*AssetEntry),
	}
}

// RemovedRoleHint returns a migration hint when role was removed/split, or empty string.
func RemovedRoleHint(role string) string {
	norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(role)), "_", "-")
	if norm == "architect" {
		return `Role "architect" has been removed and split: use "system-architect" (Strategic Architecture) or "engineer" (Execution Engineering).`
	}
	return ""
}

// RemovedReferenceHint returns a migration hint for removed 1-level release reference names.
func RemovedReferenceHint(role, ref string) string {
	if normalizeRole(role) != "release" {
		return ""
	}
	cleaned := strings.ReplaceAll(strings.TrimSpace(ref), `\`, "/")
	lower := strings.ToLower(cleaned)
	lower = strings.TrimPrefix(lower, "references/")
	if strings.Contains(lower, "/") {
		return ""
	}
	key := canonicalRefKey(lower)
	if hint, ok := removedReleaseReferenceHints[key]; ok {
		return hint
	}
	return ""
}

func normalizeRole(role string) string {
	norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(role)), "_", "-")
	switch norm {
	case "qa":
		return "qa"
	case "ceo":
		return "ceo"
	case "coder":
		return "coder"
	case "planner", "strategic-planner", "mechanical-planner":
		return "planner"
	case "release":
		return "release"
	case "engineer":
		return "engineer"
	case "supervisor":
		return "supervisor"
	case "system-architect":
		return "system-architect"
	default:
		return norm
	}
}

func isValidBranchSegment(seg string) bool {
	s := strings.ToLower(strings.TrimSpace(seg))
	if s == "" || s == "." || s == ".." {
		return false
	}
	if strings.Contains(s, "..") {
		return false
	}
	if strings.ContainsAny(s, `:/\`) {
		return false
	}
	return true
}

func canonicalRefKey(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, `\`, "/")
	s = strings.Trim(s, "/")
	if s == "" || strings.Contains(s, "..") {
		return ""
	}
	parts := strings.Split(s, "/")
	if len(parts) > 2 {
		return ""
	}
	for i, part := range parts {
		p := strings.ToLower(strings.TrimSpace(part))
		if i == len(parts)-1 {
			p = strings.TrimSuffix(p, ".md")
		} else if !isValidBranchSegment(p) {
			return ""
		}
		p = strings.ReplaceAll(p, " ", "-")
		p = strings.ReplaceAll(p, "_", "-")
		if p == "" || p == "." || p == ".." {
			return ""
		}
		parts[i] = p
	}
	return strings.Join(parts, "/")
}

func (t *VirtualAssetTree) registerURI(uri string, entry *AssetEntry) error {
	key := strings.ToLower(strings.TrimSpace(uri))
	if key == "" {
		return fmt.Errorf("virtualfs: empty URI")
	}
	if _, exists := t.byURI[key]; exists {
		return fmt.Errorf("duplicate resource URI %q", uri)
	}
	t.byURI[key] = entry
	return nil
}

// AddEntry indexes an AssetEntry into the tree, rejecting duplicate URIs or aliases.
func (t *VirtualAssetTree) AddEntry(entry *AssetEntry) error {
	return t.addEntry(entry)
}

func (t *VirtualAssetTree) addEntry(entry *AssetEntry) error {
	if entry == nil {
		return errors.New("virtualfs: nil entry")
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	if err := t.registerURI(entry.URI, entry); err != nil {
		return err
	}

	role := normalizeRole(entry.Role)
	if entry.Category == "skill" {
		aliases := []string{role}
		switch role {
		case "system-architect":
			aliases = append(aliases, "system_architect")
		case "planner":
			aliases = append(aliases, "strategic-planner", "strategic_planner", "mechanical-planner", "mechanical_planner")
			for _, u := range []string{
				"ram://planner/SKILL.md",
				"ram://strategic-planner/SKILL.md",
				"ram://mechanical-planner/SKILL.md",
			} {
				if !strings.EqualFold(u, entry.URI) {
					_ = t.registerURI(u, entry)
				}
			}
		}
		for _, a := range aliases {
			if _, exists := t.bySkill[a]; exists {
				return fmt.Errorf("duplicate skill alias %q", a)
			}
			t.bySkill[a] = entry
		}
	} else {
		key := canonicalRefKey(entry.Name)
		if key == "" {
			return fmt.Errorf("virtualfs: invalid reference name %q", entry.Name)
		}
		if entry.Category == "template" && role == "planner" {
			fileName := entry.Name
			if !strings.HasSuffix(strings.ToLower(fileName), ".md") {
				fileName += ".md"
			}
			for _, prefix := range []string{
				"ram://planner/templates/",
				"ram://strategic-planner/templates/",
				"ram://mechanical-planner/templates/",
			} {
				u := prefix + fileName
				if !strings.EqualFold(u, entry.URI) {
					_ = t.registerURI(u, entry)
				}
			}
		}
		roleKeys := []string{role}
		if role == "planner" {
			roleKeys = append(roleKeys, "strategic-planner", "mechanical-planner")
		}
		for _, rk := range roleKeys {
			refKey := rk + ":" + key
			if _, exists := t.byRef[refKey]; exists {
				return fmt.Errorf("duplicate reference alias %q", refKey)
			}
			t.byRef[refKey] = entry
		}
	}

	t.entries = append(t.entries, entry)
	return nil
}

// FindByURI looks up an asset by its ram:// URI (case-insensitive).
func (t *VirtualAssetTree) FindByURI(uri string) (*AssetEntry, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	e, ok := t.byURI[strings.ToLower(strings.TrimSpace(uri))]
	return e, ok
}

// GetSkill looks up a role's primary SKILL.md document.
func (t *VirtualAssetTree) GetSkill(role string) (*AssetEntry, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	e, ok := t.bySkill[normalizeRole(role)]
	return e, ok
}

// GetReference looks up a role's reference or template document by name.
func (t *VirtualAssetTree) GetReference(role, refName string) (*AssetEntry, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	normRole := normalizeRole(role)
	cleaned := strings.ReplaceAll(strings.TrimSpace(refName), `\`, "/")
	lower := strings.ToLower(cleaned)
	lower = strings.TrimPrefix(lower, "references/")
	lower = strings.TrimPrefix(lower, "templates/")
	key := canonicalRefKey(lower)
	if key == "" {
		return nil, false
	}
	if e, ok := t.byRef[normRole+":"+key]; ok {
		return e, true
	}
	if normRole == "planner" {
		if e, ok := t.byRef["planner:"+key]; ok {
			return e, true
		}
	}
	return nil, false
}

// ListEntries returns a copy of all indexed AssetEntry pointers.
func (t *VirtualAssetTree) ListEntries() []*AssetEntry {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]*AssetEntry, len(t.entries))
	copy(out, t.entries)
	return out
}
