// Reconstructed from ceo-kit.exe (.text 0x1401c1040..0x1401c4c60)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"fmt"
	"strings"

	"switchacc/internal/company/software_room/virtualfs"
)

var cellEscaper = strings.NewReplacer(
	"|", "&#124;",
	"`", "&#96;",
	"\r\n", " ",
	"\n", " ",
	"\r", " ",
)

func escapeCell(s string) string {
	return cellEscaper.Replace(strings.TrimSpace(s))
}

func commandBranch(name string) string {
	norm := strings.ToLower(strings.TrimSpace(name))
	branch, _, ok := strings.Cut(norm, "/")
	if !ok {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(branch))
}

// RenderManagedBlock renders the AGENTS.md / CLAUDE.md managed markdown block from catalog.
func RenderManagedBlock(catalog *virtualfs.Catalog) string {
	var b strings.Builder

	b.WriteString(managedBlockStart + "\n")
	b.WriteString("# AI Context (ceo-kit)\n\n")
	b.WriteString("## Output Prefix\n")
	b.WriteString("Prefix responses according to the active role instructions.\n\n")
	b.WriteString("## Command Selection Guide\n\n")
	b.WriteString("### How to use ceo-kit:\n\n")
	b.WriteString("In Windows:\n\n")
	b.WriteString("| Environment | Exact Execution Syntax |\n")
	b.WriteString("| --- | --- |\n")
	b.WriteString("| PowerShell / CMD / Git Bash (PATH) | ceo-kit <command> |\n")
	b.WriteString("| PowerShell (Direct fallback) | & \"$env:LOCALAPPDATA\\Programs\\switchacc\\bin\\ceo-kit.exe\" <command> |\n")
	b.WriteString("| CMD (Direct fallback) | \"%LOCALAPPDATA%\\Programs\\switchacc\\bin\\ceo-kit.exe\" <command> |\n")
	b.WriteString("| Git Bash (Direct fallback) | \"$LOCALAPPDATA/Programs/switchacc/bin/ceo-kit.exe\" <command> |\n\n")
	b.WriteString("In macOS / Linux:\n\n")
	b.WriteString("| Environment | Exact Execution Syntax |\n")
	b.WriteString("| --- | --- |\n")
	b.WriteString("| Bash / Zsh (PATH) | ceo-kit <command> |\n")
	b.WriteString("| Bash / Zsh (Direct) | ~/.local/bin/ceo-kit <command> |\n\n")
	b.WriteString("Lane and reference commands return documentation; they do not create agents or execute changes.\n\n")

	b.WriteString("### Command Help & Discovery\n\n")
	b.WriteString("Use these commands to inspect available capabilities, lane references, and usage:\n\n")
	b.WriteString("| When you need to... | Use command |\n")
	b.WriteString("| --- | --- |\n")
	b.WriteString("| View global help and full command catalog | `ceo-kit help` (or `--help`, `-h`) |\n")
	b.WriteString("| View subcommands and rules for a specific lane | `ceo-kit help <lane>` (e.g. `ceo-kit help release`) |\n")
	b.WriteString("| View lane help via flag | `ceo-kit <lane> --help` |\n")
	b.WriteString("| View workspace initialization guide | `ceo-kit init --help` (or `ceo-kit help init`) |\n\n")

	b.WriteString("### Workspace Initialization\n\n")
	b.WriteString("Run explicitly from the project directory when you need to create or update context files:\n\n")
	b.WriteString("| Environment | Exact Execution Syntax |\n")
	b.WriteString("| --- | --- |\n")
	b.WriteString("| Windows / macOS / Linux (PATH) | ceo-kit init |\n")
	b.WriteString("| PowerShell (Direct fallback) | & \"$env:LOCALAPPDATA\\Programs\\switchacc\\bin\\ceo-kit.exe\" init |\n")
	b.WriteString("| CMD (Direct fallback) | \"%LOCALAPPDATA%\\Programs\\switchacc\\bin\\ceo-kit.exe\" init |\n")
	b.WriteString("| Git Bash (Direct fallback) | \"$LOCALAPPDATA/Programs/switchacc/bin/ceo-kit.exe\" init |\n")
	b.WriteString("| macOS / Linux (Direct fallback) | ~/.local/bin/ceo-kit init |\n\n")
	b.WriteString("Uses the nearest valid Git workspace root, including worktrees and submodules; initializes Git if none exists.\n")
	b.WriteString("Ensures root `.gitignore` rules cover `/AGENTS.md` and `/CLAUDE.md`, then creates or updates both files.\n")
	b.WriteString("Already tracked context files remain tracked and produce a warning; `.gitignore` will not hide tracked changes.\n\n")

	b.WriteString("### 1. Primary Lane Commands (Loads Core SKILL.md Only)\n\n")
	b.WriteString("| When you need to... | Use command |\n")
	b.WriteString("| --- | --- |\n")
	if catalog != nil {
		for _, lane := range catalog.Lanes {
			_, _ = fmt.Fprintf(&b, "| %s | `ceo-kit %s` |\n", escapeCell(lane.Description), lane.Role)
		}
		b.WriteString("\n")

		section := 2
		for _, lane := range catalog.Lanes {
			if len(lane.Children) == 0 {
				continue
			}
			_, _ = fmt.Fprintf(&b, "### %d. %s References\n\n", section, lane.Role)
			section++
			if lane.Role == "release" {
				b.WriteString("Load `ceo-kit release` first to route to one self-contained branch (`app-desktop`, `web-vps`, or `web-pc-docker`).\n\n")
				byBranch := make(map[string][]virtualfs.CatalogChild)
				var ungrouped []virtualfs.CatalogChild
				for _, child := range lane.Children {
					br := commandBranch(child.Name)
					if br == "" {
						ungrouped = append(ungrouped, child)
					} else {
						byBranch[br] = append(byBranch[br], child)
					}
				}
				for _, br := range virtualfs.ReleaseBranchOrder {
					children := byBranch[br]
					if len(children) == 0 {
						continue
					}
					_, _ = fmt.Fprintf(&b, "#### Branch `%s`\n\n", br)
					b.WriteString("| When you need to... | Use command |\n")
					b.WriteString("| --- | --- |\n")
					for _, child := range children {
						_, _ = fmt.Fprintf(&b, "| %s | `ceo-kit %s %s` |\n", escapeCell(child.Description), lane.Role, child.Name)
					}
					b.WriteString("\n")
				}
				if len(ungrouped) > 0 {
					b.WriteString("| When you need to... | Use command |\n")
					b.WriteString("| --- | --- |\n")
					for _, child := range ungrouped {
						_, _ = fmt.Fprintf(&b, "| %s | `ceo-kit %s %s` |\n", escapeCell(child.Description), lane.Role, child.Name)
					}
					b.WriteString("\n")
				}
				continue
			}

			b.WriteString("| When you need to... | Use command |\n")
			b.WriteString("| --- | --- |\n")
			for _, child := range lane.Children {
				_, _ = fmt.Fprintf(&b, "| %s | `ceo-kit %s %s` |\n", escapeCell(child.Description), lane.Role, child.Name)
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("MCP roots initialization, explicit `ceo-kit init`, and valid lane commands/tools keep this block synchronized.\n")
	b.WriteString(managedBlockEnd + "\n")
	return b.String()
}
