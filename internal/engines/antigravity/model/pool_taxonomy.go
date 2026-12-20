package model

import (
	"strconv"
	"strings"
	"unicode"
)

const (
	QuotaPoolClaude  = "claude"
	QuotaPoolGemini  = "gemini"
	QuotaPoolUnknown = "unknown"
)

type taxonomyField struct {
	name   string
	tokens []string
}

var geminiCodenameTokens = map[string]struct{}{
	"hydrogen":     {},
	"neon":         {},
	"argon":        {},
	"orchestrator": {},
	"carbon":       {},
}

var geminiVariantTokens = map[string]struct{}{
	"pro":          {},
	"flash":        {},
	"ultra":        {},
	"nano":         {},
	"lite":         {},
	"exp":          {},
	"experimental": {},
}

var geminiDescriptorTokens = map[string]struct{}{
	"gemini":       {},
	"model":        {},
	"models":       {},
	"5h":           {},
	"weekly":       {},
	"week":         {},
	"high":         {},
	"low":          {},
	"medium":       {},
	"fast":         {},
	"disabled":     {},
	"default":      {},
	"preview":      {},
	"latest":       {},
	"pro":          {},
	"flash":        {},
	"ultra":        {},
	"nano":         {},
	"lite":         {},
	"exp":          {},
	"experimental": {},
	"thinking":     {},
}

var claude3PTokens = map[string]struct{}{
	"claude":    {},
	"3p":        {},
	"anthropic": {},
	"sonnet":    {},
	"opus":      {},
	"haiku":     {},
	"gpt":       {},
	"oss":       {},
}

// ResolveQuotaPool classifies a model identifier/alias/label/bucket into "claude", "gemini", or "unknown".
func ResolveQuotaPool(modelID, alias, label, bucketID string) string {
	rawFields := [4]struct {
		name string
		val  string
	}{
		{name: "modelID", val: modelID},
		{name: "alias", val: alias},
		{name: "label", val: label},
		{name: "bucketID", val: bucketID},
	}

	fields := make([]taxonomyField, 0, 4)
	for _, rf := range rawFields {
		if strings.TrimSpace(rf.val) == "" {
			continue
		}
		toks := tokenizeField(rf.val)
		if len(toks) > 0 {
			fields = append(fields, taxonomyField{name: rf.name, tokens: toks})
		}
	}

	for _, f := range fields {
		if matchesClaudeTokens(f.tokens) || matchesGPTTokens(f.tokens) {
			return QuotaPoolClaude
		}
	}
	for _, f := range fields {
		if matchesGeminiTokens(f.tokens) {
			return QuotaPoolGemini
		}
	}
	return QuotaPoolUnknown
}

func matchesClaudeTokens(tokens []string) bool {
	for _, tok := range tokens {
		if _, ok := claude3PTokens[tok]; ok {
			if tok == "gpt" || tok == "oss" {
				continue
			}
			return true
		}
	}
	return false
}

func matchesGPTTokens(tokens []string) bool {
	hasGPT := hasToken(tokens, "gpt")
	hasOSS := hasToken(tokens, "oss")
	return hasGPT && hasOSS
}

func hasToken(tokens []string, want string) bool {
	for _, tok := range tokens {
		if tok == want {
			return true
		}
	}
	return false
}

func tokenizeField(raw string) []string {
	cleaned := stripParentheticals(strings.ToLower(strings.TrimSpace(raw)))
	return strings.FieldsFunc(cleaned, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func stripParentheticals(s string) string {
	if !strings.ContainsAny(s, "()") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	for _, r := range s {
		switch r {
		case '(':
			depth++
			b.WriteByte(' ')
		case ')':
			if depth > 0 {
				depth--
			}
			b.WriteByte(' ')
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func parseMajorVersion(tok string) (int, bool) {
	if tok == "" {
		return 0, false
	}
	if !isASCIIDigits(tok) {
		return 0, false
	}
	v, err := strconv.Atoi(tok)
	if err != nil {
		return 0, false
	}
	return v, true
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func matchesGeminiTokens(tokens []string) bool {
	hasVariant := false
	for _, tok := range tokens {
		if tok == "gemini" {
			return true
		}
		if _, ok := geminiCodenameTokens[tok]; ok {
			return true
		}
		if _, ok := geminiVariantTokens[tok]; ok {
			hasVariant = true
		}
	}
	if !hasVariant {
		return false
	}
	for _, tok := range tokens {
		if _, ok := geminiDescriptorTokens[tok]; ok {
			continue
		}
		if _, ok := parseMajorVersion(tok); ok {
			continue
		}
		return false
	}
	return true
}
