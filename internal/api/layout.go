package api

import (
	"strconv"
	"strings"
)

// Alignments of a message on the board.
const (
	AlignLeft   = "left"
	AlignCenter = "center"
)

// Layout is a message laid out for one device.
type Layout struct {
	// Cells is always height x width character codes.
	Cells [][]int
	// Used is the number of flaps the message needs, spaces inside a line
	// included, before anything is cut off.
	Used int
	// Capacity is height x width.
	Capacity int
	// Lines is how many lines the message wraps to. Fits is false when that
	// is more than the board has; Cells then holds the first lines only.
	Lines int
	Fits  bool
}

// LayOut wraps and aligns text for a device. It is the one wrap: `send`,
// `preview`, the plugin and the wrap vectors in testdata all come from it,
// and clients that draw a board while the owner types port this function.
//
// The rules, in order:
//
//  1. The two characters `\n` and a CR LF pair are a line break.
//  2. The text is split into paragraphs at line breaks. Each character
//     becomes one code: `{name}` and `{0}`..`{71}` escapes and `<3` are one
//     flap, letters are upper-cased, anything the board cannot show is a
//     blank.
//  3. When the text has a line break, a paragraph that fits the width is
//     kept as typed (its spaces too). Otherwise a paragraph is wrapped at
//     spaces, greedily; runs of spaces collapse; a word longer than the
//     width is cut at the width.
//  4. Empty lines at the end are dropped.
//  5. Lines beyond the height do not fit and are cut off.
//  6. Center puts each line in the middle of its row (the odd flap goes to
//     the right) and the block in the middle of the board (the odd row goes
//     to the bottom).
func LayOut(text, device, align string) Layout {
	height, width := getDimensions(device)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\\n", "\n")
	explicit := strings.Contains(text, "\n")

	var lines [][]int
	for _, para := range strings.Split(text, "\n") {
		codes := parseLineToCharCodes(para)
		if explicit && len(codes) <= width {
			lines = append(lines, codes)
			continue
		}
		lines = append(lines, wrapCodes(codes, width)...)
	}
	for len(lines) > 0 && isBlank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}

	out := Layout{Capacity: height * width, Lines: len(lines), Fits: len(lines) <= height}
	for _, l := range lines {
		out.Used += len(l)
	}
	if len(lines) > height {
		lines = lines[:height]
	}

	center := align == AlignCenter
	top := 0
	if center {
		top = (height - len(lines)) / 2
	}
	out.Cells = make([][]int, height)
	for r := range out.Cells {
		out.Cells[r] = make([]int, width)
	}
	for i, l := range lines {
		pad := 0
		if center {
			pad = (width - len(l)) / 2
		}
		copy(out.Cells[top+i][pad:], l)
	}
	return out
}

// wrapCodes wraps one paragraph at blanks. It always returns at least one
// line, so an empty paragraph is an empty line.
func wrapCodes(codes []int, width int) [][]int {
	var lines [][]int
	var line []int
	flush := func() {
		lines = append(lines, line)
		line = nil
	}
	i := 0
	for i < len(codes) {
		if codes[i] == 0 {
			i++
			continue
		}
		j := i
		for j < len(codes) && codes[j] != 0 {
			j++
		}
		word := codes[i:j]
		i = j
		for len(word) > width {
			if len(line) > 0 {
				flush()
			}
			line = append([]int(nil), word[:width]...)
			flush()
			word = word[width:]
		}
		if len(word) == 0 {
			continue
		}
		switch {
		case len(line) == 0:
			line = append([]int(nil), word...)
		case len(line)+1+len(word) <= width:
			line = append(append(line, 0), word...)
		default:
			flush()
			line = append([]int(nil), word...)
		}
	}
	if len(line) > 0 || len(lines) == 0 {
		flush()
	}
	return lines
}

func isBlank(codes []int) bool {
	for _, c := range codes {
		if c != 0 {
			return false
		}
	}
	return true
}

// Dimensions returns the rows and columns of a device.
func Dimensions(device string) (rows, cols int) { return getDimensions(device) }

// BlankCells returns an empty board for a device.
func BlankCells(device string) [][]int {
	h, w := getDimensions(device)
	out := make([][]int, h)
	for r := range out {
		out[r] = make([]int, w)
	}
	return out
}

// EqualCells reports whether two boards show the same thing. A missing
// board equals a blank one.
func EqualCells(a, b [][]int) bool {
	if len(a) == 0 {
		a, b = b, a
	}
	if len(b) == 0 {
		for _, row := range a {
			if !isBlank(row) {
				return false
			}
		}
		return true
	}
	if len(a) != len(b) {
		return false
	}
	for r := range a {
		if len(a[r]) != len(b[r]) {
			return false
		}
		for c := range a[r] {
			if a[r][c] != b[r][c] {
				return false
			}
		}
	}
	return true
}

// ValidCells reports whether cells is a board of the device's size holding
// only character codes.
func ValidCells(cells [][]int, device string) bool {
	h, w := getDimensions(device)
	if len(cells) != h {
		return false
	}
	for _, row := range cells {
		if len(row) != w {
			return false
		}
		for _, c := range row {
			if c < 0 || c > 71 {
				return false
			}
		}
	}
	return true
}

var codeChars = map[int]rune{
	0: ' ', 36: '0', 37: '!', 38: '@', 39: '#', 40: '$', 41: '(', 42: ')', 43: '*',
	44: '-', 46: '+', 47: '&', 48: '=', 49: ';', 50: ':', 52: '\'', 53: '"',
	54: '%', 55: ',', 56: '.', 59: '/', 60: '?',
}

var colorNames = map[int]string{
	63: "red", 64: "orange", 65: "yellow", 66: "green", 67: "blue",
	68: "violet", 69: "white", 70: "black", 71: "filled",
}

func codeRune(code int) (rune, bool) {
	switch {
	case code >= 1 && code <= 26:
		return rune('A' + code - 1), true
	case code >= 27 && code <= 35:
		return rune('1' + code - 27), true
	}
	r, ok := codeChars[code]
	return r, ok
}

// CellsText turns a board back into text `LayOut` reads the same way:
// escape codes for colors and the heart or degree sign, one line per row,
// spaces at line ends and empty rows at the end dropped.
func CellsText(cells [][]int, device string) string {
	return cellsString(cells, func(code int) string {
		if name, ok := colorNames[code]; ok {
			return "{" + name + "}"
		}
		if code == 62 {
			if device == "flagship" {
				return "{deg}"
			}
			return "<3"
		}
		if r, ok := codeRune(code); ok {
			return string(r)
		}
		return " "
	})
}

// CellsRows is CellsText one string per row, every row kept, with spaces
// at row ends dropped. A code with no character is written {N}, which
// `send` reads back as that code.
func CellsRows(cells [][]int, device string) []string {
	out := make([]string, len(cells))
	for r, row := range cells {
		var sb strings.Builder
		for _, code := range row {
			switch name, isColor := colorNames[code]; {
			case isColor:
				sb.WriteString("{" + name + "}")
			case code == 62 && device == "flagship":
				sb.WriteString("{deg}")
			case code == 62:
				sb.WriteString("<3")
			default:
				if ch, ok := codeRune(code); ok {
					sb.WriteRune(ch)
				} else {
					sb.WriteString("{" + strconv.Itoa(code) + "}")
				}
			}
		}
		out[r] = strings.TrimRight(sb.String(), " ")
	}
	return out
}

// CellsPlain draws a board as plain monospaced text: a square for a color
// flap, a heart or degree sign for code 62. Every row keeps its full width.
func CellsPlain(cells [][]int, device string) []string {
	out := make([]string, len(cells))
	for r, row := range cells {
		var sb strings.Builder
		for _, code := range row {
			switch {
			case code >= 63 && code <= 71:
				sb.WriteRune('■')
			case code == 62 && device == "flagship":
				sb.WriteRune('°')
			case code == 62:
				sb.WriteRune('♥')
			default:
				if r, ok := codeRune(code); ok {
					sb.WriteRune(r)
				} else {
					sb.WriteRune(' ')
				}
			}
		}
		out[r] = sb.String()
	}
	return out
}

// CellsLine is CellsPlain for one line of prose: rows trimmed and joined
// with " / ", empty rows left out.
func CellsLine(cells [][]int, device string) string {
	var parts []string
	for _, row := range CellsPlain(cells, device) {
		if t := strings.TrimSpace(row); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " / ")
}

func cellsString(cells [][]int, show func(int) string) string {
	var rows []string
	for _, row := range cells {
		end := len(row)
		for end > 0 && row[end-1] == 0 {
			end--
		}
		var sb strings.Builder
		for _, code := range row[:end] {
			sb.WriteString(show(code))
		}
		rows = append(rows, sb.String())
	}
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return strings.Join(rows, "\n")
}
