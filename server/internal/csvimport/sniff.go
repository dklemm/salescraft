package csvimport

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// The text encodings Sniff recognises.
const (
	EncodingUTF8        = "utf-8"
	EncodingWindows1252 = "windows-1252"
	EncodingUTF16       = "utf-16"
)

// Delimiters are the delimiters Sniff chooses from, in the order it prefers them on a tie.
var Delimiters = []rune{',', ';', '\t'}

// File is what Sniff found in a file: its encoding, delimiter, header row and data rows.
type File struct {
	Encoding  string
	Delimiter rune
	// Header is the first row, each cell trimmed: the column names.
	Header []string
	// Rows are the data rows that are not blank, in the file's order.
	Rows []Row
}

// Row is one data row: the line of the file it starts on (the header is on line 1) and its cells, one
// per column of the header (missing cells are empty; cells beyond the header are dropped).
type Row struct {
	Line  int
	Cells []string
}

// FileError is why a file cannot be read as a CSV file.
type FileError struct {
	Reason string
}

func (e *FileError) Error() string { return "csvimport: " + e.Reason }

func fileError(format string, args ...any) error {
	return &FileError{Reason: fmt.Sprintf(format, args...)}
}

// Sniff reads a CSV file (RFC 4180: quoted fields, CRLF, LF or CR line ends, line breaks inside quotes):
// its encoding (UTF-8 with or without a byte-order mark, UTF-16 with one, else Windows-1252, what older
// spreadsheet programs write), its delimiter (`,` `;` or tab: the one that splits the first rows into
// the same number of columns, most columns first), its header row and its data rows. It refuses (a
// *FileError) a file that is empty, binary, has no header, more than MaxColumns columns or MaxRows
// data rows, or a quote out of place. It never panics.
func Sniff(raw []byte) (File, error) {
	text, enc, err := decode(raw)
	if err != nil {
		return File{}, err
	}
	if strings.ContainsRune(text, 0) {
		return File{}, fileError("the file holds binary data, not text")
	}
	text = normaliseLineEnds(text)
	if strings.TrimSpace(text) == "" {
		return File{}, fileError("the file is empty")
	}
	delim := sniffDelimiter(text)
	f, err := parse(text, delim)
	if err != nil {
		return File{}, err
	}
	f.Encoding = enc
	return f, nil
}

// decode is the file's text and its encoding.
func decode(raw []byte) (text, enc string, err error) {
	switch {
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		rest := raw[3:]
		if !utf8.Valid(rest) {
			return "", "", fileError("the file starts as UTF-8 but is not UTF-8 throughout")
		}
		return string(rest), EncodingUTF8, nil
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}), bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		return decodeUTF16(raw)
	case utf8.Valid(raw):
		return string(raw), EncodingUTF8, nil
	}
	return decodeWindows1252(raw), EncodingWindows1252, nil
}

// decodeUTF16 decodes a UTF-16 file by its byte-order mark (FF FE: little-endian).
func decodeUTF16(raw []byte) (text, enc string, err error) {
	little := raw[0] == 0xFF
	body := raw[2:]
	if len(body)%2 != 0 {
		return "", "", fileError("the file starts as UTF-16 but has an odd number of bytes")
	}
	units := make([]uint16, len(body)/2)
	for i := range units {
		hi, lo := body[2*i], body[2*i+1]
		if little {
			hi, lo = lo, hi
		}
		units[i] = uint16(hi)<<8 | uint16(lo)
	}
	return string(utf16.Decode(units)), EncodingUTF16, nil
}

// windows1252 are the characters of the bytes 0x80 to 0x9F in Windows-1252 (the rest are Latin-1's); the
// five bytes it leaves undefined decode to the C1 control of the same number, as the WHATWG Encoding
// Standard decodes them.
var windows1252 = [32]rune{
	'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0x8D, 'Ž', 0x8F,
	0x90, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0x9D, 'ž', 'Ÿ',
}

func decodeWindows1252(raw []byte) string {
	var b strings.Builder
	b.Grow(len(raw) + len(raw)/4)
	for _, c := range raw {
		switch {
		case c < 0x80:
			b.WriteByte(c)
		case c < 0xA0:
			b.WriteRune(windows1252[c-0x80])
		default:
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}

// normaliseLineEnds turns CRLF and lone CR line ends into LF.
func normaliseLineEnds(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// sniffRecords is how many records the delimiter is chosen on.
const sniffRecords = 50

// sniffDelimiter chooses the delimiter that reads the first records without an error into more than
// one column, the most records with as many columns as the header, then the most columns; else the
// first of Delimiters.
func sniffDelimiter(text string) rune {
	type score struct{ ok, multi, consistent, columns int }
	better := func(a, b score) bool {
		if a.ok != b.ok {
			return a.ok > b.ok
		}
		if a.multi != b.multi {
			return a.multi > b.multi
		}
		if a.consistent != b.consistent {
			return a.consistent > b.consistent
		}
		return a.columns > b.columns
	}
	best, bestScore := Delimiters[0], score{}
	for i, d := range Delimiters {
		r := newReader(text, d)
		var s score
		header := -1
		for range sniffRecords {
			rec, err := r.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				s.ok = -1
				break
			}
			if header < 0 {
				header = len(rec)
				s.columns = header
				if header > 1 {
					s.multi = 1
				}
				continue
			}
			if len(rec) == header {
				s.consistent++
			}
		}
		if s.ok == 0 {
			s.ok = 1
		}
		if i == 0 || better(s, bestScore) {
			best, bestScore = d, s
		}
	}
	return best
}

func newReader(text string, delim rune) *csv.Reader {
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = delim
	r.FieldsPerRecord = -1
	return r
}

// parse reads the text with the delimiter: the header (trimmed cells, at least one not blank) and the
// data rows that are not blank, each with exactly as many cells as the header.
func parse(text string, delim rune) (File, error) {
	r := newReader(text, delim)
	f := File{Delimiter: delim}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			line := 0
			if pe, ok := errors.AsType[*csv.ParseError](err); ok {
				line = pe.Line
			}
			return File{}, fileError("line %d is not CSV: a quote is out of place", line)
		}
		line, _ := r.FieldPos(0)
		if f.Header == nil {
			if len(rec) > MaxColumns {
				return File{}, fileError("the file has %d columns; at most %d are imported", len(rec), MaxColumns)
			}
			f.Header = make([]string, len(rec))
			blank := true
			for i, c := range rec {
				f.Header[i] = strings.TrimSpace(c)
				blank = blank && f.Header[i] == ""
			}
			if blank {
				return File{}, fileError("the first row, the column names, is blank")
			}
			continue
		}
		cells := make([]string, len(f.Header))
		copy(cells, rec)
		if blankRecord(cells) {
			continue // blank in the header's columns: what lies past them is not imported
		}
		if len(f.Rows) == MaxRows {
			return File{}, fileError("the file has more than %d rows", MaxRows)
		}
		f.Rows = append(f.Rows, Row{Line: line, Cells: cells})
	}
	if f.Header == nil {
		return File{}, fileError("the file is empty")
	}
	return f, nil
}

func blankRecord(rec []string) bool {
	for _, c := range rec {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// DelimiterName is the delimiter as the API shows it: ",", ";" or "\t".
func DelimiterName(d rune) string { return string(d) }
