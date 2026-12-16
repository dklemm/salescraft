package csvimport

import (
	"bytes"
	"encoding/csv"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"pgregory.net/rapid"
)

// Sniff finds the encoding (UTF-8 with or without a byte-order mark, UTF-16 with one, else
// Windows-1252) and the delimiter (comma, semicolon or tab), reads quoted fields with delimiters and
// line breaks in them and every line end (CRLF, LF, CR), skips blank rows, pads short rows to the
// header and numbers each row by the line it starts on (docs/SPEC.md R-3.9.7).
func TestSniffReadsSpreadsheetExports(t *testing.T) {
	utf16le := func(s string) []byte {
		out := []byte{0xFF, 0xFE}
		for _, u := range utf16.Encode([]rune(s)) {
			out = append(out, byte(u&0xFF), byte(u>>8))
		}
		return out
	}
	utf16be := func(s string) []byte {
		out := []byte{0xFE, 0xFF}
		for _, u := range utf16.Encode([]rune(s)) {
			out = append(out, byte(u>>8), byte(u&0xFF))
		}
		return out
	}
	for name, tc := range map[string]struct {
		raw    []byte
		enc    string
		delim  rune
		header []string
		rows   []Row
	}{
		"utf-8, comma": {
			[]byte("email,name\nada@example.com,Ada\n"), EncodingUTF8, ',',
			[]string{"email", "name"},
			[]Row{{2, []string{"ada@example.com", "Ada"}}},
		},
		"Excel CSV UTF-8: a byte-order mark, semicolons, CRLF": {
			[]byte("\xEF\xBB\xBFE-Mail;Name\r\nada@example.com;Müller\r\n"), EncodingUTF8, ';',
			[]string{"E-Mail", "Name"},
			[]Row{{2, []string{"ada@example.com", "Müller"}}},
		},
		"Windows-1252 from older Excel": {
			[]byte("Name;Firma\r\nM\xfcller;Caf\xe9 \x80\r\n"), EncodingWindows1252, ';',
			[]string{"Name", "Firma"},
			[]Row{{2, []string{"Müller", "Café €"}}},
		},
		"UTF-16 little-endian, tabs": {
			utf16le("email\tname\r\nada@example.com\tÅsa\r\n"), EncodingUTF16, '\t',
			[]string{"email", "name"},
			[]Row{{2, []string{"ada@example.com", "Åsa"}}},
		},
		"UTF-16 big-endian": {
			utf16be("email,name\nada@example.com,Ada\n"), EncodingUTF16, ',',
			[]string{"email", "name"},
			[]Row{{2, []string{"ada@example.com", "Ada"}}},
		},
		"quoted fields with delimiters, quotes and line breaks": {
			[]byte("name,note\n\"Doe, Jane\",\"said \"\"hi\"\"\nthen left\"\nBob,x\n"), EncodingUTF8, ',',
			[]string{"name", "note"},
			[]Row{{2, []string{"Doe, Jane", "said \"hi\"\nthen left"}}, {4, []string{"Bob", "x"}}},
		},
		"old Mac line ends, blank rows skipped, short rows padded, long rows cut": {
			[]byte(" email , name \r\r,\rada@example.com\rbob@example.com,Bob,extra\r"), EncodingUTF8, ',',
			[]string{"email", "name"},
			[]Row{{4, []string{"ada@example.com", ""}}, {5, []string{"bob@example.com", "Bob"}}},
		},
		"a header only": {[]byte("email\n"), EncodingUTF8, ',', []string{"email"}, nil},
		"a cell starting with = is text": {
			[]byte("name\n\"=HYPERLINK(\"\"x\"\")\"\n-1+2\n"), EncodingUTF8, ',',
			[]string{"name"},
			[]Row{{2, []string{"=HYPERLINK(\"x\")"}}, {3, []string{"-1+2"}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := Sniff(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if f.Encoding != tc.enc || f.Delimiter != tc.delim || !slices.Equal(f.Header, tc.header) {
				t.Errorf("got %s %q %q, want %s %q %q", f.Encoding, f.Delimiter, f.Header, tc.enc, tc.delim, tc.header)
			}
			if len(f.Rows) != len(tc.rows) {
				t.Fatalf("rows %+v, want %+v", f.Rows, tc.rows)
			}
			for i := range tc.rows {
				if f.Rows[i].Line != tc.rows[i].Line || !slices.Equal(f.Rows[i].Cells, tc.rows[i].Cells) {
					t.Errorf("row %d: %+v, want %+v", i, f.Rows[i], tc.rows[i])
				}
			}
		})
	}
}

// Sniff refuses what it cannot read as a CSV file, with a reason for a person (import_file_invalid).
func TestSniffRefusesWhatIsNoCSV(t *testing.T) {
	tooMany := "email\n" + strings.Repeat("a@example.com\n", MaxRows+1)
	wide := strings.Repeat("c,", MaxColumns) + "c\n"
	for name, tc := range map[string]struct {
		raw  string
		want string
	}{
		"empty":                    {"", "empty"},
		"blank lines only":         {"\n \n\t\n", "empty"},
		"binary":                   {"PK\x03\x04\x00\x00", "binary"},
		"a blank header":           {",,\na,b,c\n", "blank"},
		"too many columns":         {wide, "columns"},
		"too many rows":            {tooMany, "rows"},
		"a quote out of place":     {"name\nab\"c\"d\n", "quote"},
		"a mark but not UTF-8":     {"\xEF\xBB\xBFname\n\xff\n", "UTF-8"},
		"UTF-16 with an odd tail":  {"\xFF\xFEa\x00b", "odd"},
		"an unterminated quote":    {"name\n\"abc\n", "quote"},
		"exactly the rows allowed": {"", ""},
	} {
		if name == "exactly the rows allowed" {
			if f, err := Sniff([]byte("email\n" + strings.Repeat("a@example.com\n", MaxRows))); err != nil || len(f.Rows) != MaxRows {
				t.Errorf("%s: %d rows, %v", name, len(f.Rows), err)
			}
			continue
		}
		_, err := Sniff([]byte(tc.raw))
		fe, ok := errors.AsType[*FileError](err)
		if !ok || !strings.Contains(fe.Reason, tc.want) {
			t.Errorf("%s: got %v, want a FileError about %q", name, err, tc.want)
		}
	}
}

// Every Windows-1252 byte decodes to one character, the printable ones to what Windows shows.
func TestWindows1252DecodesEveryByte(t *testing.T) {
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	got := []rune(decodeWindows1252(all))
	if len(got) != 256 || got[0x80] != '€' || got[0x9F] != 'Ÿ' || got[0xE9] != 'é' || got[0x41] != 'A' || got[0x81] != 0x81 {
		t.Errorf("decoded %q", string(got))
	}
}

// csvText writes the records as encoding/csv writes them, with the delimiter: RFC 4180 quoting.
func csvText(t interface{ Fatal(...any) }, records [][]string, delim rune) string {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Comma = delim
	if err := w.WriteAll(records); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// What encoding/csv writes, the reader reads back: quoted fields round-trip, whatever they hold (a
// delimiter, a quote, a line break), with every delimiter.
func TestParseRoundTripsQuotedFields(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		delim := rapid.SampledFrom(Delimiters).Draw(t, "delim")
		cols := rapid.IntRange(1, 6).Draw(t, "cols")
		cell := rapid.StringOf(rapid.SampledFrom([]rune("ab ,;\t\"\nÅé€1"))).Filter(func(s string) bool { return !strings.Contains(s, "\r") })
		header := rapid.SliceOfN(cell.Filter(func(s string) bool { return strings.TrimSpace(s) != "" && s == strings.TrimSpace(s) }), cols, cols).Draw(t, "header")
		rows := rapid.SliceOfN(rapid.SliceOfN(cell, cols, cols).Filter(func(r []string) bool { return !blankRecord(r) }), 0, 20).Draw(t, "rows")
		f, err := parse(csvText(t, append([][]string{header}, rows...), delim), delim)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(f.Header, header) || len(f.Rows) != len(rows) {
			t.Fatalf("header %q rows %d, want %q %d", f.Header, len(f.Rows), header, len(rows))
		}
		for i := range rows {
			if !slices.Equal(f.Rows[i].Cells, rows[i]) {
				t.Fatalf("row %d: %q, want %q", i, f.Rows[i].Cells, rows[i])
			}
		}
	})
}

// Sniff finds the delimiter of a file whose cells hold none of the others: the one that splits every
// row into the header's columns.
func TestSniffFindsTheDelimiter(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		delim := rapid.SampledFrom(Delimiters).Draw(t, "delim")
		cols := rapid.IntRange(2, 6).Draw(t, "cols")
		cell := rapid.StringOfN(rapid.SampledFrom([]rune("abcxyz@.-1 é")), 1, 12, -1).Filter(func(s string) bool { return strings.TrimSpace(s) != "" })
		header := rapid.SliceOfN(cell, cols, cols).Draw(t, "header")
		rows := rapid.SliceOfN(rapid.SliceOfN(cell, cols, cols), 0, 10).Draw(t, "rows")
		f, err := Sniff([]byte(csvText(t, append([][]string{header}, rows...), delim)))
		if err != nil {
			t.Fatal(err)
		}
		if f.Delimiter != delim || len(f.Rows) != len(rows) {
			t.Fatalf("delimiter %q with %d rows, want %q with %d", f.Delimiter, len(f.Rows), delim, len(rows))
		}
	})
}

// Sniff never panics, and what it reads keeps its shape: every row has a cell per column of a header
// that is not blank, no row is blank, at most MaxRows rows and MaxColumns columns, lines in order.
func FuzzSniff(f *testing.F) {
	for _, seed := range []string{
		"email,name\nada@example.com,Ada\n", "\xEF\xBB\xBFa;b\r\n1;2\r\n", "\xFF\xFEa\x00,\x00b\x00", "a\tb\n\"x\ty\"\tz\n",
		"name\n\"unterminated\n", "M\xfcller;x\n", "", "\x00", "a,b\n\"\"\"\",\n\r\r\n",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		file, err := Sniff(raw)
		if err != nil {
			if _, ok := errors.AsType[*FileError](err); !ok {
				t.Fatalf("an error that is no FileError: %v", err)
			}
			return
		}
		if len(file.Header) == 0 || len(file.Header) > MaxColumns || blankRecord(file.Header) || len(file.Rows) > MaxRows {
			t.Fatalf("header %q, %d rows", file.Header, len(file.Rows))
		}
		last := 1
		for _, r := range file.Rows {
			if len(r.Cells) != len(file.Header) || blankRecord(r.Cells) || r.Line <= last {
				t.Fatalf("row %+v after line %d", r, last)
			}
			last = r.Line
		}
	})
}

// What encoding/csv writes, the reader reads back, for any cells (the fuzzer's choice).
func FuzzParseRoundTrip(f *testing.F) {
	f.Add("a", "b,c", "\"q\"", "line\nbreak")
	f.Add("é", ";", "\t", " ")
	f.Fuzz(func(t *testing.T, h, a, b, c string) {
		for _, s := range []string{h, a, b, c} {
			if strings.ContainsAny(s, "\r\x00") || !utf8Valid(s) {
				return // a lone CR is a line end (normalised before parsing), NUL is binary
			}
		}
		h = strings.TrimSpace(h)
		if h == "" || blankRecord([]string{a, b, c}) {
			return
		}
		for _, d := range Delimiters {
			if strings.ContainsRune(h, d) && strings.TrimSpace(h) != h {
				continue
			}
			header := []string{h, h + "2", h + "3"}
			text := csvText(t, [][]string{header, {a, b, c}}, d)
			file, err := parse(text, d)
			if err != nil {
				t.Fatalf("%q: %v", text, err)
			}
			if len(file.Rows) != 1 || !slices.Equal(file.Rows[0].Cells, []string{a, b, c}) {
				t.Fatalf("%q read as %+v", text, file.Rows)
			}
		}
	})
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "�") == s }
