// Reconstructed from ceo-kit.exe (.text 0x1401c00a0..0x1401c1040)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"bytes"
	"fmt"
	"strings"
)

const (
	managedBlockStart       = "<!-- ceo-kit:start -->"
	managedBlockEnd         = "<!-- ceo-kit:end -->"
	legacyManagedBlockStart = "<!-- ceo-plugin:start -->"
	legacyManagedBlockEnd   = "<!-- ceo-plugin:end -->"
)

// UpsertManagedBlock inserts or replaces the managed ceo-kit block inside existing markdown content.
func UpsertManagedBlock(existing []byte, block string) ([]byte, bool, error) {
	useCRLF := bytes.Index(existing, []byte("\r\n")) >= 0
	normalized := bytes.ReplaceAll(existing, []byte("\r\n"), []byte("\n"))
	normalizedBlock := strings.ReplaceAll(strings.TrimSpace(block), "\r\n", "\n")

	lines := bytes.Split(normalized, []byte("\n"))
	inFence := false
	var fenceChar byte
	fenceLen := 0

	startIdx := -1
	endIdx := -1
	startCount := 0
	endCount := 0

	for i, rawLine := range lines {
		line := string(rawLine)
		trimmedLeft := strings.TrimLeft(line, " \t")

		if !inFence {
			if len(trimmedLeft) >= 3 && (trimmedLeft[0] == '`' || trimmedLeft[0] == '~') {
				ch := trimmedLeft[0]
				n := 0
				for n < len(trimmedLeft) && trimmedLeft[n] == ch {
					n++
				}
				if n >= 3 {
					inFence = true
					fenceChar = ch
					fenceLen = n
					continue
				}
			}
		} else {
			if len(trimmedLeft) >= fenceLen && trimmedLeft[0] == fenceChar {
				n := 0
				for n < len(trimmedLeft) && trimmedLeft[n] == fenceChar {
					n++
				}
				if n >= fenceLen && strings.TrimSpace(trimmedLeft[n:]) == "" {
					inFence = false
					fenceChar = 0
					fenceLen = 0
				}
			}
			continue
		}

		trimmed := strings.TrimSpace(line)
		isStart := trimmed == managedBlockStart || trimmed == legacyManagedBlockStart
		isEnd := trimmed == managedBlockEnd || trimmed == legacyManagedBlockEnd
		if isStart || isEnd {
			if line != trimmed {
				return nil, false, fmt.Errorf("ambiguous_managed_block: marker line has unexpected whitespace")
			}
			if isStart {
				startCount++
				startIdx = i
			} else {
				endCount++
				endIdx = i
			}
		}
	}

	if inFence {
		return nil, false, fmt.Errorf("ambiguous_managed_block: unclosed code fence")
	}
	if (startCount > 0 || endCount > 0) && (startCount != 1 || endCount != 1 || startIdx >= endIdx) {
		return nil, false, fmt.Errorf("ambiguous_managed_block: expected one ordered marker pair")
	}

	var outStr string
	if startCount == 1 {
		prefix := strings.Join(bytesSliceToStrings(lines[:startIdx]), "\n")
		suffix := strings.Join(bytesSliceToStrings(lines[endIdx+1:]), "\n")
		var parts []string
		if startIdx > 0 {
			parts = append(parts, prefix)
		}
		parts = append(parts, normalizedBlock)
		if endIdx+1 < len(lines) {
			parts = append(parts, suffix)
		}
		outStr = strings.Join(parts, "\n")
		if !strings.HasSuffix(outStr, "\n") {
			outStr += "\n"
		}
	} else {
		trimmedExisting := strings.TrimRight(string(normalized), "\n")
		if trimmedExisting == "" {
			outStr = normalizedBlock + "\n"
		} else {
			outStr = trimmedExisting + "\n\n" + normalizedBlock + "\n"
		}
	}

	out := []byte(outStr)
	if useCRLF {
		out = bytes.ReplaceAll(out, []byte("\n"), []byte("\r\n"))
	}
	if bytes.Equal(existing, out) {
		return existing, false, nil
	}
	return out, true, nil
}

func bytesSliceToStrings(in [][]byte) []string {
	out := make([]string, len(in))
	for i, b := range in {
		out[i] = string(b)
	}
	return out
}
