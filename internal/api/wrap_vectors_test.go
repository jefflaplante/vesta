package api

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateVectors = flag.Bool("update-wrap-vectors", false, "rewrite testdata/wrap_vectors.json from LayOut")

// WrapVector is one line of testdata/wrap_vectors.json: what LayOut makes of
// a text. A client that draws the board while the owner types (Aegis) ports
// LayOut and runs its port against a copy of the file.
type WrapVector struct {
	Name   string  `json:"name"`
	Text   string  `json:"text"`
	Align  string  `json:"align"`
	Device string  `json:"device"`
	Cells  [][]int `json:"cells"`
	Used   int     `json:"used"`
	Lines  int     `json:"lines"`
	Fits   bool    `json:"fits"`
}

// The texts are synthetic. Each is laid out left and centered on a Note;
// the ones marked flagship are also laid out on a Flagship.
var wrapTexts = []struct {
	name, text string
	flagship   bool
}{
	{"empty", "", true},
	{"only spaces", "    ", false},
	{"one word", "hello", true},
	{"lower case becomes upper", "Hello World", false},
	{"wraps at spaces", "good morning sunny hi 54", true},
	{"exactly a row", "ABCDEFGHIJKLMNO", false},
	{"a row and one more", "ABCDEFGHIJKLMNOP", false},
	{"two words that fill a row", "ABCDEFG HIJKLMN", false},
	{"a space at the wrap is dropped", "ABCDEFGHIJKLMNO PQR", false},
	{"runs of spaces collapse", "a    b", false},
	{"leading and trailing spaces", "   hi there   ", false},
	{"a long word is cut at the width", "ABCDEFGHIJKLMNOPQRST UV", true},
	{"a very long word", "ABCDEFGHIJKLMNOPQRSTUVWXYZABCDEFGHIJKLMNOPQRSTUVWXYZ", false},
	{"explicit breaks keep spaces", "  hi\nyou", false},
	{"the two characters backslash n", `a\nb`, false},
	{"CR LF", "a\r\nb", false},
	{"a long line among breaks wraps", "one two three four five\nx", false},
	{"a blank line in the middle stays", "a\n\nb", false},
	{"blank lines at the end go", "a\n\n\n", false},
	{"a blank line first", "\nb", false},
	{"too many lines", "a\nb\nc\nd", true},
	{"too long", "this is far too long a message to ever fit on the small board", true},
	{"45 flaps exactly", "ABCDEFGHIJKLMNO PQRSTUVWXYZABCD EFGHIJKLMNOPQRS", false},
	{"center even on odd", "abcd", true},
	{"center two lines", "ab\ncd", true},
	{"center three lines", "a\nbcd\nefghi", false},
	{"colors and the heart are one flap", "{red}{Blue} i <3 go {<3}", true},
	{"every color", "{red}{orange}{yellow}{green}{blue}{violet}{white}{black}{filled}", false},
	{"numeric codes", "{63}{0}{1}{71}", false},
	{"a code out of range", "{72}{-1}", false},
	{"an unknown escape keeps its letters", "{nope} x", false},
	{"an unclosed brace", "a {red b", false},
	{"an empty escape", "a{}b", false},
	{"a color row", "{red}{red}{red}{red}{red}{red}{red}{red}{red}{red}{red}{red}{red}{red}{red}", false},
	{"colors wrap like letters", "{green}{green}{green}{green}{green}{green}{green}{green} {blue}{blue}{blue}{blue}{blue}{blue}{blue}{blue}", false},
	{"a heart between words", "TACO <3 NIGHT", false},
	{"a bare less-than", "1 < 2", false},
	{"punctuation", `!@#$()-+&=;:'"%,./?`, false},
	{"digits", "0123456789", false},
	{"the degree sign", "72° OUT", true},
	{"characters the board lacks", "café [ok] ~x~ ☃", false},
	{"a tab", "a\tb", false},
	{"a real message", "DINNER AT 7\nBRING <3", false},
	{"a real message that wraps", "back in ten minutes, coffee is on", true},
}

func wrapVectors() []WrapVector {
	var out []WrapVector
	add := func(name, text, align, device string) {
		l := LayOut(text, device, align)
		out = append(out, WrapVector{Name: name, Text: text, Align: align, Device: device,
			Cells: l.Cells, Used: l.Used, Lines: l.Lines, Fits: l.Fits})
	}
	for _, w := range wrapTexts {
		add(w.name, w.text, AlignLeft, "note")
		add(w.name, w.text, AlignCenter, "note")
		if w.flagship {
			add(w.name, w.text, AlignLeft, "flagship")
			add(w.name, w.text, AlignCenter, "flagship")
		}
	}
	return out
}

func encodeVectors(vs []WrapVector) []byte {
	var buf bytes.Buffer
	buf.WriteString("[\n")
	for i, v := range vs {
		line, _ := json.Marshal(v)
		buf.Write(line)
		if i < len(vs)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("]\n")
	return buf.Bytes()
}

// The file is what other programs test their own wrap against, so it must
// say what LayOut does today. After a deliberate change to the wrap:
//
//	go test ./internal/api -run TestWrapVectors -update-wrap-vectors
//
// and copy the file to the clients that carry one.
func TestWrapVectors(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "wrap_vectors.json")
	want := encodeVectors(wrapVectors())
	if *updateVectors {
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update-wrap-vectors to write it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is not what LayOut produces; if the wrap changed on purpose, run with -update-wrap-vectors", path)
	}
	var vs []WrapVector
	if err := json.Unmarshal(got, &vs); err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		rows, cols := Dimensions(v.Device)
		if len(v.Cells) != rows {
			t.Errorf("%s %s %s: %d rows", v.Name, v.Align, v.Device, len(v.Cells))
		}
		for _, r := range v.Cells {
			if len(r) != cols {
				t.Errorf("%s %s %s: a row of %d", v.Name, v.Align, v.Device, len(r))
			}
		}
		if !ValidCells(v.Cells, v.Device) {
			t.Errorf("%s %s %s: cells out of range", v.Name, v.Align, v.Device)
		}
	}
}
