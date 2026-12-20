// Reconstructed from ceo-kit.exe (.text 0x140126640..0x140127cc0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package virtualfs

import (
	"fmt"
	"sort"
	"strings"
)

// ReleaseBranchOrder defines the display order of release reference branches.
var ReleaseBranchOrder = []string{
	"app-desktop",
	"web-vps",
	"web-pc-docker",
}

var releaseChildOrder = map[string]int{
	"app-desktop/workflow":                0,
	"app-desktop/bump-version":            1,
	"app-desktop/build-windows":           2,
	"app-desktop/build-mac":               3,
	"app-desktop/build-linux":             4,
	"app-desktop/push-clean-github":       5,
	"app-desktop/publish-release-github":  6,
	"web-vps/workflow":                    10,
	"web-vps/bump-version":                11,
	"web-vps/build-docker-vps":            12,
	"web-vps/deploy-vps":                  13,
	"web-vps/cloudflare-compose-vps":      14,
	"web-pc-docker/workflow":              20,
	"web-pc-docker/bump-version":          21,
	"web-pc-docker/build-docker-pc":       22,
	"web-pc-docker/deploy-pc-docker":      23,
	"web-pc-docker/cloudflare-compose-pc": 24,
}

var laneOrder = []string{
	"ceo",
	"system-architect",
	"engineer",
	"coder",
	"qa",
	"supervisor",
	"planner",
	"release",
}

// CatalogChild describes a single reference or template entry under a lane.
type CatalogChild struct {
	Role        string
	Name        string
	Branch      string
	Category    string
	URI         string
	AssetPath   string
	Description string
}

// CatalogLane describes a top-level role lane and its child references/templates.
type CatalogLane struct {
	Role        string
	URI         string
	AssetPath   string
	Description string
	Children    []CatalogChild
}

// Catalog is the ordered index of all embedded lanes and child references.
type Catalog struct {
	Lanes []CatalogLane
}

func compareCatalogChildren(a, b CatalogChild) bool {
	na := strings.ToLower(a.Name)
	nb := strings.ToLower(b.Name)
	oa, okA := releaseChildOrder[na]
	ob, okB := releaseChildOrder[nb]
	if okA && okB {
		return oa < ob
	}
	if okA != okB {
		return okA
	}
	aWorkflow := strings.HasSuffix(na, "/workflow")
	bWorkflow := strings.HasSuffix(nb, "/workflow")
	if aWorkflow != bWorkflow {
		return aWorkflow
	}
	return na < nb
}

// BuildCatalog constructs a validated, ordered Catalog from tree and descriptions.
func BuildCatalog(tree *VirtualAssetTree, descriptions map[string]string) (*Catalog, error) {
	if tree == nil {
		return nil, fmt.Errorf("nil asset tree")
	}

	entries := tree.ListEntries()
	seenPaths := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		seenPaths[entry.AssetPath] = struct{}{}
		if _, ok := descriptions[entry.AssetPath]; !ok {
			return nil, fmt.Errorf("missing catalog description: %s", entry.AssetPath)
		}
	}
	for assetPath := range descriptions {
		if _, ok := seenPaths[assetPath]; !ok {
			return nil, fmt.Errorf("orphan catalog description: %s", assetPath)
		}
	}

	cat := &Catalog{}
	for _, role := range laneOrder {
		skill, ok := tree.GetSkill(role)
		if !ok {
			continue
		}
		desc := descriptions[skill.AssetPath]
		if strings.TrimSpace(desc) == "" {
			desc = "Load the " + role + " SKILL instructions"
		}
		lane := CatalogLane{
			Role:        role,
			URI:         skill.URI,
			AssetPath:   skill.AssetPath,
			Description: desc,
		}
		for _, entry := range entries {
			if entry.Category == "skill" {
				continue
			}
			if normalizeRole(entry.Role) != role {
				continue
			}
			if _, ok := tree.GetReference(role, entry.Name); !ok {
				return nil, fmt.Errorf("catalog command cannot resolve %s", entry.AssetPath)
			}
			lane.Children = append(lane.Children, CatalogChild{
				Role:        role,
				Name:        entry.Name,
				Branch:      entry.Branch,
				Category:    entry.Category,
				URI:         entry.URI,
				AssetPath:   entry.AssetPath,
				Description: descriptions[entry.AssetPath],
			})
		}
		sort.Slice(lane.Children, func(i, j int) bool {
			return compareCatalogChildren(lane.Children[i], lane.Children[j])
		})
		cat.Lanes = append(cat.Lanes, lane)
	}
	return cat, nil
}
