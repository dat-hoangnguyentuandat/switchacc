// Reconstructed from ceo-kit.exe (.text 0x1401f4a20..0x1401f4dc0, 0x1401f6a60..0x1401f94c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package cli

import (
	"fmt"
	"io"
	"strings"

	"switchacc/internal/company/software_room/virtualfs"
)

var branchHeadings = map[string]string{
	"app-desktop":   "Branch app-desktop",
	"web-vps":       "Branch web-vps",
	"web-pc-docker": "Branch web-pc-docker",
}

var laneDisplayTitles = map[string]string{
	"ceo":               "CEO",
	"system-architect":  "System Architect",
	"engineer":          "Engineer",
	"coder":             "Coder",
	"qa":                "QA",
	"supervisor":        "Supervisor",
	"planner":           "Strategic Planner",
	"strategic-planner": "Strategic Planner",
	"release":           "Release",
}

type helpRow struct {
	Command     string
	Description string
	Branch      string
}

func appendHelpRows(b *strings.Builder, indent string, rows []helpRow) {
	maxWidth := 0
	for _, r := range rows {
		full := "ceo-kit " + r.Command
		if len(full) > maxWidth {
			maxWidth = len(full)
		}
	}
	for _, r := range rows {
		full := "ceo-kit " + r.Command
		_, _ = fmt.Fprintf(b, "%s%-*s  %s\n", indent, maxWidth, full, r.Description)
	}
}

func appendGroupedHelpRows(b *strings.Builder, indent string, role string, children []virtualfs.CatalogChild) {
	if role != "release" {
		rows := make([]helpRow, 0, len(children))
		for _, c := range children {
			rows = append(rows, helpRow{
				Command:     role + " " + c.Name,
				Description: c.Description,
			})
		}
		appendHelpRows(b, indent, rows)
		return
	}

	byBranch := make(map[string][]helpRow)
	var ungrouped []helpRow
	maxWidth := 0
	for _, c := range children {
		cmd := role + " " + c.Name
		full := "ceo-kit " + cmd
		if len(full) > maxWidth {
			maxWidth = len(full)
		}
		br := strings.ToLower(strings.TrimSpace(c.Branch))
		row := helpRow{Command: cmd, Description: c.Description, Branch: br}
		if br == "" {
			ungrouped = append(ungrouped, row)
		} else {
			byBranch[br] = append(byBranch[br], row)
		}
	}

	for _, br := range virtualfs.ReleaseBranchOrder {
		rows := byBranch[br]
		if len(rows) == 0 {
			continue
		}
		title := branchHeadings[br]
		if title == "" {
			title = "Branch " + br
		}
		_, _ = fmt.Fprintf(b, "%s[%s]\n", indent, title)
		for _, r := range rows {
			full := "ceo-kit " + r.Command
			_, _ = fmt.Fprintf(b, "%s  %-*s  %s\n", indent, maxWidth, full, r.Description)
		}
	}
	for _, r := range ungrouped {
		full := "ceo-kit " + r.Command
		_, _ = fmt.Fprintf(b, "%s%-*s  %s\n", indent, maxWidth, full, r.Description)
	}
}

func writeHelp(w io.Writer, text string) error {
	_, err := io.WriteString(w, text)
	return err
}

func printUsage(w io.Writer) error {
	cat, err := getCatalog()
	if err != nil {
		return err
	}

	var b strings.Builder
	b.WriteString("CEO-Kit - documentation from embedded assets\n\n")
	b.WriteString("Help & Discovery:\n")
	b.WriteString("  ceo-kit help           Show global help (also --help or -h)\n")
	b.WriteString("  ceo-kit help <lane>    Show help and subcommands for a lane (e.g. ceo-kit help release)\n")
	b.WriteString("  ceo-kit <lane> --help  Alternative lane help syntax (also help or -h)\n")
	b.WriteString("  ceo-kit init --help    Show workspace initialization instructions\n\n")
	b.WriteString("Command Selection Guide (Loads Core SKILL.md Only):\n")

	primaryRows := make([]helpRow, 0, len(cat.Lanes))
	for _, lane := range cat.Lanes {
		primaryRows = append(primaryRows, helpRow{
			Command:     lane.Role,
			Description: lane.Description,
		})
	}
	appendHelpRows(&b, "  ", primaryRows)

	for _, lane := range cat.Lanes {
		if len(lane.Children) == 0 {
			continue
		}
		title := laneDisplayTitles[lane.Role]
		if title == "" {
			title = lane.Role
		}
		_, _ = fmt.Fprintf(&b, "\n  %s:\n", title)
		appendGroupedHelpRows(&b, "    ", lane.Role, lane.Children)
	}

	b.WriteString("\nThese commands return documentation; they do not create agents or execute workflows.\n")
	b.WriteString("MCP Server Mode: ceo-kit mcp (also the default with no arguments)\n")
	b.WriteString("Workspace Initialization: ceo-kit init (creates a Git repository when needed and updates AGENTS.md/CLAUDE.md)\n")
	return writeHelp(w, b.String())
}

func printLaneUsage(w io.Writer, rawRole string) error {
	norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(rawRole)), "_", "-")
	cat, err := getCatalog()
	if err != nil {
		return err
	}

	lookup := norm
	sharedNote := ""
	if norm == "strategic-planner" || norm == "mechanical-planner" {
		lookup = "planner"
		sharedNote = "planner"
	}

	var matched *virtualfs.CatalogLane
	validRoles := make([]string, 0, len(cat.Lanes))
	for i := range cat.Lanes {
		validRoles = append(validRoles, cat.Lanes[i].Role)
		if cat.Lanes[i].Role == lookup {
			matched = &cat.Lanes[i]
		}
	}

	if matched == nil {
		validStr := strings.Join(validRoles, ", ")
		if hint := virtualfs.RemovedRoleHint(rawRole); hint != "" {
			return fmt.Errorf("%s Valid roles: %s", hint, validStr)
		}
		return fmt.Errorf("Role %q does not exist. Valid roles: %s", rawRole, validStr)
	}

	title := laneDisplayTitles[matched.Role]
	if title == "" {
		title = matched.Role
	}

	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "Role: %s (%s)\n", matched.Role, title)
	if sharedNote != "" {
		_, _ = fmt.Fprintf(&b, "References and templates shared with '%s'.\n", sharedNote)
	}
	b.WriteString("\nPrimary Command:\n")
	appendHelpRows(&b, "  ", []helpRow{{
		Command:     matched.Role,
		Description: matched.Description,
	}})

	b.WriteString("\nSubcommands:\n")
	if len(matched.Children) == 0 {
		_, _ = fmt.Fprintf(&b, "  (No specialized subcommands for this role. Use 'ceo-kit %s' to load core instructions.)\n", matched.Role)
	} else {
		appendGroupedHelpRows(&b, "  ", matched.Role, matched.Children)
	}
	return writeHelp(w, b.String())
}
