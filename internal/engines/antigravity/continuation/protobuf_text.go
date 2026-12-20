package continuation

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func isCleanUTF8Text(s string) bool {
	if len(s) < 3 || !utf8.ValidString(s) {
		return false
	}
	printable := 0
	total := 0
	for _, r := range s {
		total++
		if unicode.IsPrint(r) || r == '\n' || r == '\r' || r == '\t' {
			printable++
		}
	}
	return total > 0 && printable*100 >= total*85
}

func extractPrintableRuns(data []byte) []string {
	var runs []string
	var cur strings.Builder
	for _, b := range data {
		if b >= 32 && b < 127 || b == '\n' || b == '\t' {
			cur.WriteByte(b)
		} else {
			if cur.Len() >= 4 {
				s := strings.TrimSpace(cur.String())
				if len(s) >= 4 {
					runs = append(runs, s)
				}
			}
			cur.Reset()
		}
	}
	if cur.Len() >= 4 {
		s := strings.TrimSpace(cur.String())
		if len(s) >= 4 {
			runs = append(runs, s)
		}
	}
	return runs
}

func parseProtobufStringsStrict(data []byte, depth int) []string {
	if len(data) == 0 || depth > 6 {
		return nil
	}
	var out []string
	i := 0
	for i < len(data) {
		tag, n := readVarint(data[i:])
		if n <= 0 {
			break
		}
		i += n
		wireType := tag & 0x7
		switch wireType {
		case 0: // varint
			_, vn := readVarint(data[i:])
			if vn <= 0 {
				return out
			}
			i += vn
		case 1: // 64-bit
			if i+8 > len(data) {
				return out
			}
			i += 8
		case 2: // length-delimited
			l, ln := readVarint(data[i:])
			if ln <= 0 || i+ln+int(l) > len(data) {
				return out
			}
			i += ln
			chunk := data[i : i+int(l)]
			i += int(l)
			if len(chunk) >= 3 {
				s := string(chunk)
				if isCleanUTF8Text(s) {
					out = append(out, strings.TrimSpace(s))
				} else {
					nested := parseProtobufStringsStrict(chunk, depth+1)
					out = append(out, nested...)
				}
			}
		case 5: // 32-bit
			if i+4 > len(data) {
				return out
			}
			i += 4
		default:
			return out
		}
	}
	return out
}

func readVarint(buf []byte) (uint64, int) {
	var val uint64
	for i := 0; i < len(buf) && i < 10; i++ {
		b := buf[i]
		val |= uint64(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			return val, i + 1
		}
	}
	return 0, 0
}

func extractProtobufStrings(data []byte) []string {
	strs := parseProtobufStringsStrict(data, 0)
	if len(strs) > 0 {
		return strs
	}
	return extractPrintableRuns(data)
}

func extractSanitizedErrorText(data []byte) string {
	strs := extractProtobufStrings(data)
	if len(strs) == 0 {
		return ""
	}
	var parts []string
	for _, s := range strs {
		trimmed := strings.TrimSpace(s)
		if len(trimmed) < 4 {
			continue
		}
		parts = append(parts, trimmed)
		if len(parts) >= 8 {
			break
		}
	}
	joined := strings.Join(parts, " | ")
	if len(joined) > 512 {
		joined = joined[:512]
	}
	return joined
}
