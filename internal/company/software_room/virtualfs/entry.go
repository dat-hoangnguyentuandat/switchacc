// Reconstructed from ceo-kit.exe (.text 0x140127cc0..0x140127ce0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package virtualfs

// AssetEntry represents a single embedded skill, reference, or template document.
type AssetEntry struct {
	URI       string
	Role      string
	Category  string
	Name      string
	AssetPath string
	Branch    string
	Content   string
}

// String returns the document's markdown content.
func (e *AssetEntry) String() string {
	if e == nil {
		return ""
	}
	return e.Content
}
