// Reconstructed from ceo-kit.exe (.text 0x14012a7a0..0x14012bcc0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package virtualfs

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// NewTreeFromFS walks fsys and builds an indexed VirtualAssetTree.
func NewTreeFromFS(fsys fs.FS) (*VirtualAssetTree, error) {
	if fsys == nil {
		return nil, errors.New("virtualfs: nil filesystem")
	}
	tree := NewVirtualAssetTree()
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		slashPath := strings.ReplaceAll(path, `\`, "/")
		if !strings.HasSuffix(strings.ToLower(slashPath), ".md") {
			return nil
		}
		parts := strings.Split(slashPath, "/")
		role := strings.ToLower(parts[0])

		var (
			category string
			name     string
			branch   string
			uri      string
		)

		switch {
		case len(parts) == 2 && strings.EqualFold(parts[1], "SKILL.md"):
			category = "skill"
			name = "SKILL"
			uri = fmt.Sprintf("ram://%s/SKILL.md", role)

		case len(parts) == 3 && strings.EqualFold(parts[1], "references"):
			category = "reference"
			name = canonicalRefKey(parts[2])
			if name == "" {
				return fmt.Errorf("virtualfs: invalid asset name %q in %s", parts[2], slashPath)
			}
			uri = fmt.Sprintf("ram://%s/references/%s", role, parts[2])

		case len(parts) == 3 && strings.EqualFold(parts[1], "templates"):
			category = "template"
			name = canonicalRefKey(parts[2])
			if name == "" {
				return fmt.Errorf("virtualfs: invalid asset name %q in %s", parts[2], slashPath)
			}
			uri = fmt.Sprintf("ram://%s/templates/%s", role, parts[2])

		case len(parts) == 4 && strings.EqualFold(parts[1], "references"):
			branch = strings.ToLower(parts[2])
			if !isValidBranchSegment(branch) {
				return fmt.Errorf("virtualfs: invalid reference branch %q in %s", parts[2], slashPath)
			}
			category = "reference"
			name = canonicalRefKey(branch + "/" + parts[3])
			if name == "" {
				return fmt.Errorf("virtualfs: invalid asset name %q in %s", parts[3], slashPath)
			}
			uri = fmt.Sprintf("ram://%s/references/%s/%s", role, branch, parts[3])

		default:
			return fmt.Errorf("virtualfs: unsupported asset layout: %s", slashPath)
		}

		data, readErr := fs.ReadFile(fsys, path)
		if readErr != nil {
			return fmt.Errorf("virtualfs: error reading %s: %w", slashPath, readErr)
		}

		entry := &AssetEntry{
			URI:       uri,
			Role:      role,
			Category:  category,
			Name:      name,
			AssetPath: slashPath,
			Branch:    branch,
			Content:   string(data),
		}
		return tree.AddEntry(entry)
	})
	if err != nil {
		return nil, fmt.Errorf("virtualfs: walk error: %w", err)
	}

	sort.Slice(tree.entries, func(i, j int) bool {
		return tree.entries[i].AssetPath < tree.entries[j].AssetPath
	})
	return tree, nil
}
