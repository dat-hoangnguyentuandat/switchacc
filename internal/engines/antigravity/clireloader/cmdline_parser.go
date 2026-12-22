package clireloader

import (
	"path/filepath"
	"strings"
)

type parsedArg struct {
	val    string
	quoted bool
}

var valueTakingFlags = map[string]struct{}{
	"--model": {}, "-m": {},
	"--project": {}, "--add-dir": {},
	"--mode": {}, "--effort": {},
	"--agent": {}, "--config": {},
	"--profile": {}, "--sandbox": {},
	"--prompt": {}, "-p": {}, "-i": {},
	"--conversation": {}, "-c": {},
}

var booleanFlags = map[string]struct{}{
	"--continue": {}, "--print": {}, "--help": {}, "-h": {},
	"--version": {}, "-v": {}, "--enable": {}, "--disable": {},
	"--remote-control": {},
}

var dropOnRelaunchFlags = map[string]struct{}{
	"--continue": {}, "--conversation": {}, "-c": {},
	"--prompt": {}, "-p": {}, "-i": {},
}

func stripExecutablePrefix(cmdLine string) string {
	s := strings.TrimSpace(cmdLine)
	if s == "" {
		return ""
	}
	if s[0] == '"' {
		if end := strings.IndexByte(s[1:], '"'); end >= 0 {
			return strings.TrimSpace(s[end+2:])
		}
		return ""
	}
	if idx := strings.IndexAny(s, " \t"); idx >= 0 {
		return strings.TrimSpace(s[idx+1:])
	}
	return ""
}

func tokenizeCLIArgs(raw string) []parsedArg {
	var args []parsedArg
	var cur strings.Builder
	inToken := false
	inQuote := byte(0)
	wasQuoted := false

	flush := func() {
		if inToken {
			args = append(args, parsedArg{val: cur.String(), quoted: wasQuoted})
			cur.Reset()
			inToken = false
			wasQuoted = false
		}
	}

	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			} else if ch == '\\' && inQuote == '"' && i+1 < len(raw) && (raw[i+1] == '"' || raw[i+1] == '\\') {
				i++
				cur.WriteByte(raw[i])
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case ' ', '\t', '\r', '\n':
			flush()
		case '"', '\'':
			inQuote = ch
			inToken = true
			wasQuoted = true
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	flush()
	return args
}

func isKnownAgyFlag(tok string) bool {
	if !strings.HasPrefix(tok, "-") {
		return false
	}
	key := tok
	if idx := strings.IndexByte(key, '='); idx > 0 {
		key = key[:idx]
	}
	if _, ok := valueTakingFlags[key]; ok {
		return true
	}
	if _, ok := booleanFlags[key]; ok {
		return true
	}
	return strings.HasPrefix(tok, "--")
}

// ParseCLICommandLine parses an agy CLI command line into explicit conversation ID, continue flag, and preserved flags.
func ParseCLICommandLine(cmdLine string) (convID string, hasContinue bool, preserved []string) {
	rest := stripExecutablePrefix(cmdLine)
	return parseCLITokens(tokenizeCLIArgs(rest))
}

func parseCLITokens(tokens []parsedArg) (convID string, hasContinue bool, preserved []string) {
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i].val
		if tok == "" {
			continue
		}
		if tok == "--continue" {
			hasContinue = true
			continue
		}
		if tok == "--conversation" || tok == "-c" {
			if i+1 < len(tokens) {
				convID = strings.TrimSpace(tokens[i+1].val)
				i++
			}
			continue
		}
		if strings.HasPrefix(tok, "--conversation=") {
			convID = strings.TrimSpace(strings.TrimPrefix(tok, "--conversation="))
			continue
		}
		if tok == "--prompt" || tok == "-p" || tok == "-i" {
			if i+1 < len(tokens) {
				i++
			}
			continue
		}
		if strings.HasPrefix(tok, "--prompt=") || strings.HasPrefix(tok, "-i=") {
			continue
		}
		if _, drop := dropOnRelaunchFlags[tok]; drop {
			continue
		}
		if isKnownAgyFlag(tok) {
			preserved = append(preserved, tok)
			if !strings.Contains(tok, "=") {
				if _, takesVal := valueTakingFlags[tok]; takesVal && i+1 < len(tokens) {
					preserved = append(preserved, tokens[i+1].val)
					i++
				}
			}
		}
	}
	return convID, hasContinue, preserved
}

func extractProjectFlagValue(flags []string) string {
	for i := 0; i < len(flags); i++ {
		if flags[i] == "--project" && i+1 < len(flags) {
			return filepath.Clean(strings.TrimSpace(flags[i+1]))
		}
		if strings.HasPrefix(flags[i], "--project=") {
			return filepath.Clean(strings.TrimSpace(strings.TrimPrefix(flags[i], "--project=")))
		}
	}
	return ""
}
