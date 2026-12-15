package api

import (
	"path/filepath"
	"strings"
	"testing"
)

func plain(text, device, align string) (string, Layout) {
	l := LayOut(text, device, align)
	return strings.Join(CellsPlain(l.Cells, device), "|"), l
}

func TestLayOut(t *testing.T) {
	tests := []struct {
		name, text, align string
		want              string
		used, lines       int
		fits              bool
	}{
		{"empty", "", "left", "               |               |               ", 0, 0, true},
		{"one word", "hello", "left", "HELLO          |               |               ", 5, 1, true},
		{"wraps at spaces", "good morning sunny hi 54", "left", "GOOD MORNING   |SUNNY HI 54    |               ", 23, 2, true},
		{"exactly a row", "ABCDEFGHIJKLMNO", "left", "ABCDEFGHIJKLMNO|               |               ", 15, 1, true},
		{"runs of spaces collapse", "a    b", "left", "A B            |               |               ", 3, 1, true},
		{"a long word is cut at the width", "ABCDEFGHIJKLMNOPQRST UV", "left", "ABCDEFGHIJKLMNO|PQRST UV       |               ", 23, 2, true},
		{"explicit breaks keep spaces", "  hi\nyou", "left", "  HI           |YOU            |               ", 7, 2, true},
		{"the two characters backslash n", `a\nb`, "left", "A              |B              |               ", 2, 2, true},
		{"CR LF", "a\r\nb", "left", "A              |B              |               ", 2, 2, true},
		{"a long line among breaks wraps", "one two three four five\nx", "left", "ONE TWO THREE  |FOUR FIVE      |X              ", 23, 3, true},
		{"a blank line in the middle stays", "a\n\nb", "left", "A              |               |B              ", 2, 3, true},
		{"blank lines at the end go", "a\n\n\n", "left", "A              |               |               ", 1, 1, true},
		{"too many lines", "a\nb\nc\nd", "left", "A              |B              |C              ", 4, 4, false},
		{"too long", "this is far too long a message to ever fit on the small board", "left", "THIS IS FAR TOO|LONG A MESSAGE |TO EVER FIT ON ", 58, 4, false},
		{"center one line", "hi", "center", "               |      HI       |               ", 2, 1, true},
		{"center even on odd: the spare flap is on the right", "abcd", "center", "               |     ABCD      |               ", 4, 1, true},
		{"center two lines: the spare row is at the bottom", "ab\ncd", "center", "      AB       |      CD       |               ", 4, 2, true},
		{"center three lines", "a\nbcd\nefghi", "center", "       A       |      BCD      |     EFGHI     ", 9, 3, true},
		{"colors and the heart are one flap", "{red}{Blue} i <3 go {<3}", "left", "■■ I ♥ GO ♥    |               |               ", 11, 1, true},
		{"numeric codes", "{63}{0}{1}", "left", "■ A            |               |               ", 3, 1, true},
		{"an unknown escape keeps its letters", "a{nope}b", "left", "A NOPE B       |               |               ", 8, 1, true},
		{"what the board cannot show is a blank", "a~b é", "left", "A B            |               |               ", 3, 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, l := plain(tt.text, "note", tt.align)
			if got != tt.want {
				t.Errorf("rows\n got %q\nwant %q", got, tt.want)
			}
			if l.Used != tt.used || l.Lines != tt.lines || l.Fits != tt.fits || l.Capacity != 45 {
				t.Errorf("used %d lines %d fits %v capacity %d; want %d %d %v 45", l.Used, l.Lines, l.Fits, l.Capacity, tt.used, tt.lines, tt.fits)
			}
			if !ValidCells(l.Cells, "note") {
				t.Error("cells are not a note board")
			}
		})
	}
}

func TestLayOutFlagship(t *testing.T) {
	got, l := plain("72{deg} and sunny", "flagship", "center")
	rows := strings.Split(got, "|")
	if len(rows) != 6 || len([]rune(rows[0])) != 22 || strings.TrimSpace(rows[2]) != "72° AND SUNNY" || !l.Fits || l.Capacity != 132 {
		t.Fatalf("flagship layout %q", got)
	}
}

func TestCellsTextRoundTrip(t *testing.T) {
	for _, text := range []string{"{red} SOMEONE ELSE <3", "HELLO\n\nWORLD", "{yellow}{blue}{violet}", "A+B=C; 50% OFF!", ""} {
		for _, align := range []string{"left", "center"} {
			cells := LayOut(text, "note", align).Cells
			back := LayOut(CellsText(cells, "note"), "note", "left").Cells
			if !EqualCells(cells, back) {
				t.Errorf("%q (%s): text %q does not lay out to the same cells", text, align, CellsText(cells, "note"))
			}
		}
	}
	if got := CellsText(LayOut("72{deg}", "flagship", "left").Cells, "flagship"); got != "72{deg}" {
		t.Errorf("flagship degree: %q", got)
	}
	if got := CellsLine(LayOut("LUNCH\nWALK REX", "note", "center").Cells, "note"); got != "LUNCH / WALK REX" {
		t.Errorf("CellsLine: %q", got)
	}
}

func TestEqualAndValidCells(t *testing.T) {
	blank := BlankCells("note")
	if !EqualCells(nil, blank) || !EqualCells(blank, nil) || !EqualCells(nil, nil) {
		t.Error("a missing board should equal a blank one")
	}
	a := LayOut("A", "note", "left").Cells
	if EqualCells(a, blank) || EqualCells(a, nil) || EqualCells(a, BlankCells("flagship")) {
		t.Error("different boards compared equal")
	}
	if ValidCells(a, "flagship") || ValidCells([][]int{{72}}, "note") || !ValidCells(a, "note") {
		t.Error("ValidCells")
	}
	bad := BlankCells("note")
	bad[1][3] = 72
	if ValidCells(bad, "note") {
		t.Error("code 72 passed")
	}
}

func TestFakeBoard(t *testing.T) {
	f := &FakeBoard{Path: filepath.Join(t.TempDir(), "sub", FakeBoardFile), Device: "note"}
	cells, err := f.Read()
	if err != nil || !EqualCells(cells, nil) || f.Sends() != 0 {
		t.Fatalf("a new fake board: %v %v", cells, err)
	}
	want := LayOut("HELLO", "note", "center").Cells
	if err := f.Send(want); err != nil {
		t.Fatal(err)
	}
	got, err := f.Read()
	if err != nil || !EqualCells(got, want) || f.Sends() != 1 {
		t.Fatalf("read back %v %v", got, err)
	}
	if err := f.Send(BlankCells("flagship")); err == nil {
		t.Fatal("a flagship layout was accepted by a note")
	}
}
