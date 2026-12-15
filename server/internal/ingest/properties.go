package ingest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxExponent bounds the exponent of a number in the properties: beyond it the number written out in
// full is far over MaxPropertiesBytes anyway (and over what the database's numeric holds).
const maxExponent = 1 << 20

// propertiesProblem says why an event's properties cannot be recorded, "" when they can. They are a
// JSON object of at most MaxPropertiesBytes as sent, and also as stored: the signals column is jsonb
// (migration 18), which refuses the escape \u0000 and unpaired surrogate escapes, and writes every
// number out in full (1e3 is stored as 1000), so the properties must also fit in MaxPropertiesBytes
// with their numbers written out (review finding server-store#1: such properties failed the insert
// with a server error).
func propertiesProblem(raw []byte) string {
	var obj map[string]json.RawMessage
	switch {
	case json.Unmarshal(raw, &obj) != nil || obj == nil:
		return "a JSON object"
	case len(raw) > MaxPropertiesBytes:
		return "at most 16 KiB"
	case !utf8.Valid(raw):
		return "valid UTF-8"
	case !storableEscapes(raw):
		return `no \u0000 and no unpaired surrogate (\ud800 to \udfff) escapes in its keys and strings`
	}
	if n, ok := writtenOutSize(raw); !ok || n > MaxPropertiesBytes {
		return "at most 16 KiB with its numbers written out in full (1e3 counts as 1000)"
	}
	return ""
}

// storableEscapes reports whether the strings of the JSON text raw have no \u0000 escape and no
// unpaired surrogate escape: what jsonb refuses that Go's decoder accepts.
func storableEscapes(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '"':
			inString = !inString
		case !inString || c != '\\' || i+1 >= len(raw):
		case raw[i+1] != 'u':
			i++ // an escape of one character: skip it, so \\ and \" are not read again
		default:
			code, ok := hex4(raw, i+2)
			switch {
			case !ok || code == 0 || (code >= 0xdc00 && code <= 0xdfff):
				return false
			case code >= 0xd800 && code <= 0xdbff:
				if i+7 >= len(raw) || raw[i+6] != '\\' || raw[i+7] != 'u' {
					return false
				}
				low, ok := hex4(raw, i+8)
				if !ok || low < 0xdc00 || low > 0xdfff {
					return false
				}
				i += 11
			default:
				i += 5
			}
		}
	}
	return true
}

// hex4 is the four hex digits of raw at i, false when there are not four.
func hex4(raw []byte, i int) (int, bool) {
	if i+4 > len(raw) {
		return 0, false
	}
	v, err := strconv.ParseUint(string(raw[i:i+4]), 16, 16)
	return int(v), err == nil
}

// writtenOutSize is the size of the JSON value raw written compactly, its strings escaped as jsonb
// escapes them and its numbers written out in full: an upper bound of jsonb's text without the space
// it puts after each colon and comma. False when it cannot be read or a number's exponent is beyond
// maxExponent.
func writtenOutSize(raw []byte) (int, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	size, depth, first, afterOpen := 0, 0, true, false
	for {
		tok, err := dec.Token()
		switch {
		case errors.Is(err, io.EOF):
			return size, depth == 0 && !first
		case err != nil:
			return 0, false
		}
		if d, ok := tok.(json.Delim); ok && (d == '}' || d == ']') {
			size, depth, afterOpen = size+1, depth-1, false
			continue
		}
		if !first && !afterOpen {
			size++ // the comma or colon before it; none before the first token in a container
		}
		first, afterOpen = false, false
		switch v := tok.(type) {
		case json.Delim:
			size, depth, afterOpen = size+1, depth+1, true
		case string:
			size += jsonbStringSize(v)
		case json.Number:
			n, ok := numberWrittenOut(string(v))
			if !ok {
				return 0, false
			}
			size += n
		case bool:
			size += len(strconv.FormatBool(v))
		default: // null
			size += len("null")
		}
	}
}

// jsonbStringSize is the size of s as jsonb writes it, quotes included: ", \ and the controls with a
// short escape take two bytes, other controls six.
func jsonbStringSize(s string) int {
	n := 2
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"' || c == '\\' || c == '\b' || c == '\f' || c == '\n' || c == '\r' || c == '\t':
			n += 2
		case c < 0x20:
			n += 6
		default:
			n++
		}
	}
	return n
}

// numberWrittenOut is at least the length of the JSON number literal written out in full, as the
// database's numeric writes it (1.5e2 as 150, 1.5e-3 as 0.0015, keeping the digits after the point
// that the literal gives), and exactly that unless its integer part is 0 or it is a negative zero.
// False when its exponent is beyond maxExponent.
func numberWrittenOut(literal string) (int, bool) {
	n := 0
	if rest, ok := strings.CutPrefix(literal, "-"); ok {
		n, literal = 1, rest
	}
	exp := 0
	if i := strings.IndexAny(literal, "eE"); i >= 0 {
		e, err := strconv.Atoi(literal[i+1:])
		if err != nil || e > maxExponent || e < -maxExponent {
			return 0, false
		}
		literal, exp = literal[:i], e
	}
	intPart, fracPart, _ := strings.Cut(literal, ".")
	n += max(1, len(intPart)+exp)
	if scale := len(fracPart) - exp; scale > 0 {
		n += 1 + scale
	}
	return n, true
}
