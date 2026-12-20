package continuation

import (
	"database/sql"
	"path/filepath"
	"strings"
	"unicode"

	_ "modernc.org/sqlite"
)

func isValidModelToken(tok string) bool {
	if len(tok) < 4 || len(tok) > 96 {
		return false
	}
	for _, r := range tok {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '.' && r != '/' {
			return false
		}
	}
	return true
}

func isInternalModelEnum(tok string) bool {
	upper := strings.ToUpper(strings.TrimSpace(tok))
	return strings.Contains(upper, "INTERNAL") || strings.Contains(upper, "TITLE") || strings.Contains(upper, "SUMMARY") || strings.Contains(upper, "EMBEDDING")
}

func extractProtoStringFieldFromMessage(data []byte, targetField uint64) string {
	i := 0
	for i < len(data) {
		tag, n := readVarint(data[i:])
		if n <= 0 {
			break
		}
		i += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 0:
			_, vn := readVarint(data[i:])
			if vn <= 0 {
				return ""
			}
			i += vn
		case 1:
			if i+8 > len(data) {
				return ""
			}
			i += 8
		case 2:
			l, ln := readVarint(data[i:])
			if ln <= 0 || i+ln+int(l) > len(data) {
				return ""
			}
			i += ln
			chunk := data[i : i+int(l)]
			i += int(l)
			if fieldNum == targetField && isCleanUTF8Text(string(chunk)) {
				return strings.TrimSpace(string(chunk))
			}
		case 5:
			if i+4 > len(data) {
				return ""
			}
			i += 4
		default:
			return ""
		}
	}
	return ""
}

func extractProtoNestedString(data []byte, outerField, innerField uint64) string {
	i := 0
	for i < len(data) {
		tag, n := readVarint(data[i:])
		if n <= 0 {
			break
		}
		i += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 0:
			_, vn := readVarint(data[i:])
			if vn <= 0 {
				return ""
			}
			i += vn
		case 1:
			if i+8 > len(data) {
				return ""
			}
			i += 8
		case 2:
			l, ln := readVarint(data[i:])
			if ln <= 0 || i+ln+int(l) > len(data) {
				return ""
			}
			i += ln
			chunk := data[i : i+int(l)]
			i += int(l)
			if fieldNum == outerField {
				if val := extractProtoStringFieldFromMessage(chunk, innerField); val != "" {
					return val
				}
			}
		case 5:
			if i+4 > len(data) {
				return ""
			}
			i += 4
		default:
			return ""
		}
	}
	return ""
}

func extractNonInternalModelEnumFromGenMetadata(blob []byte) string {
	for _, s := range extractProtobufStrings(blob) {
		for _, prefix := range []string{"MODEL_", "claude-", "gemini-"} {
			idx := strings.Index(s, prefix)
			if idx < 0 {
				continue
			}
			end := idx
			for end < len(s) && (s[end] >= 'a' && s[end] <= 'z' || s[end] >= 'A' && s[end] <= 'Z' || s[end] >= '0' && s[end] <= '9' || s[end] == '_' || s[end] == '-' || s[end] == '.') {
				end++
			}
			cand := s[idx:end]
			if isValidModelToken(cand) && !isInternalModelEnum(cand) {
				return cand
			}
		}
	}
	return ""
}

func extractModelMetadataFromGenMetadata(blob []byte) (modelID, slug, label string) {
	modelID = extractNonInternalModelEnumFromGenMetadata(blob)
	if modelID == "" {
		modelID = extractProtoNestedString(blob, 1, 1)
	}
	for _, s := range extractProtobufStrings(blob) {
		lower := strings.ToLower(s)
		if slug == "" && (strings.HasPrefix(lower, "claude-") || strings.HasPrefix(lower, "gemini-")) && isValidModelToken(s) {
			slug = s
		}
		if label == "" && (strings.Contains(s, "Claude ") || strings.Contains(s, "Gemini ")) {
			label = strings.TrimSpace(s)
		}
	}
	return modelID, slug, label
}

// ExtractConversationModelMetadata extracts model ID, slug, and display label from a conversation SQLite DB.
func ExtractConversationModelMetadata(dbPath string) (modelID, slug, label string) {
	if !isFile(dbPath) {
		return "", "", ""
	}
	dsn := "file:" + filepath.ToSlash(dbPath) + "?mode=ro&_pragma=busy_timeout(1500)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return "", "", ""
	}
	defer db.Close()

	rows, err := db.Query(`SELECT metadata FROM steps ORDER BY rowid DESC LIMIT 25`)
	if err != nil {
		return "", "", ""
	}
	defer rows.Close()

	for rows.Next() {
		var blob []byte
		if err := rows.Scan(&blob); err != nil || len(blob) == 0 {
			continue
		}
		m, sl, lb := extractModelMetadataFromGenMetadata(blob)
		if modelID == "" && m != "" {
			modelID = m
		}
		if slug == "" && sl != "" {
			slug = sl
		}
		if label == "" && lb != "" {
			label = lb
		}
		if modelID != "" && (slug != "" || label != "") {
			break
		}
	}
	return modelID, slug, label
}
