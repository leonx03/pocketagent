package main

import (
	"strings"
	"unicode/utf8"
)

// The menu uses the colours every Linux console has: the 8 basic ones, bold for the bright
// versions. Nothing here needs a graphics driver, so it looks the same with nomodeset, on
// an old BIOS in VGA text mode, over SSH and in tmux.
const (
	sgrReset      = "\x1b[0m"
	sgrBorder     = "\x1b[34m"
	sgrTitle      = "\x1b[1;33m"
	sgrLabel      = "\x1b[37m"
	sgrText       = "\x1b[37m"
	sgrStrong     = "\x1b[1;37m"
	sgrHint       = "\x1b[37m"
	sgrSel        = "\x1b[1;37;44m"
	sgrSelHint    = "\x1b[1;33;44m"
	sgrSelPassive = "\x1b[1;33m"
	sgrKey        = "\x1b[1;33m"
)

func levelStyle(l Level) string {
	switch l {
	case levelOK:
		return "\x1b[1;32m"
	case levelWarn:
		return "\x1b[1;33m"
	case levelBad:
		return "\x1b[1;31m"
	}
	return sgrStrong
}

// box holds the line-drawing characters: Unicode where the console has a UTF-8 locale
// (Debian's console fonts all have them), plain ASCII elsewhere.
type box struct{ h, v, tl, tr, bl, br, tt, bt string }

var (
	boxUnicode = box{"─", "│", "┌", "┐", "└", "┘", "┬", "┴"}
	boxASCII   = box{"-", "|", "+", "+", "+", "+", "+", "+"}
)

// cells is the width of s on a terminal. Everything the menu shows is one cell per rune.
func cells(s string) int { return utf8.RuneCountInString(s) }

// clip cuts s to at most w cells, ending in "..." when it had to cut.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if cells(s) <= w {
		return s
	}
	r := []rune(s)
	if w <= 3 {
		return string(r[:w])
	}
	return strings.TrimRight(string(r[:w-3]), " ") + "..."
}

// wrap breaks s into lines of at most w cells, at spaces where it can.
func wrap(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	for _, word := range words {
		for cells(word) > w {
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
			}
			r := []rune(word)
			lines = append(lines, string(r[:w]))
			word = string(r[w:])
		}
		switch {
		case cur == "":
			cur = word
		case cells(cur)+1+cells(word) <= w:
			cur += " " + word
		default:
			lines = append(lines, cur)
			cur = word
		}
	}
	return append(lines, cur)
}

// line builds one screen row of a fixed width out of styled pieces.
type line struct {
	b     strings.Builder
	used  int
	width int
}

func newLine(width int) *line { return &line{width: width} }

// add writes s in style, cut to the room that is left. It returns the cells written.
func (l *line) add(style, s string) int {
	s = clip(s, l.width-l.used)
	if s == "" {
		return 0
	}
	if style != "" {
		l.b.WriteString(style)
	}
	l.b.WriteString(s)
	if style != "" {
		l.b.WriteString(sgrReset)
	}
	n := cells(s)
	l.used += n
	return n
}

// fill pads the row to its width, in style.
func (l *line) fill(style string) {
	if n := l.width - l.used; n > 0 {
		l.add(style, strings.Repeat(" ", n))
	}
}

// addLine appends a finished row of its own width.
func (l *line) addLine(inner *line) {
	l.b.WriteString(inner.String())
	l.used += inner.width
}

func (l *line) String() string { l.fill(""); return l.b.String() }

// segment is a run of text in one style, for rows built in two steps.
type segment struct {
	style, text string
	fill        bool // pad the rest of the row in style
}

// render draws the whole screen: w by h cells, as h rows. The last row is one cell
// short, so writing it never scrolls the screen.
func render(m *model, w, h int, bx box) []string {
	var rows []string

	// The status bar: the title and each status, on one or two rows.
	for _, segs := range statusRows(m.spec, w) {
		l := newLine(w)
		for _, s := range segs {
			l.add(s.style, s.text)
		}
		rows = append(rows, l.String())
	}

	navW := w * 30 / 100
	if navW < 22 {
		navW = 22
	}
	if navW > 32 {
		navW = 32
	}
	paneW := w - navW - 3
	bodyH := h - len(rows) - 3

	rows = append(rows, sgrBorder+bx.tl+strings.Repeat(bx.h, navW)+bx.tt+strings.Repeat(bx.h, paneW)+bx.tr+sgrReset)
	nav := navRows(m, navW, bodyH)
	pane := paneRows(m, paneW, bodyH)
	for i := 0; i < bodyH; i++ {
		rows = append(rows, sgrBorder+bx.v+sgrReset+nav[i]+sgrBorder+bx.v+sgrReset+pane[i]+sgrBorder+bx.v+sgrReset)
	}
	rows = append(rows, sgrBorder+bx.bl+strings.Repeat(bx.h, navW)+bx.bt+strings.Repeat(bx.h, paneW)+bx.br+sgrReset)

	l := newLine(w - 1)
	for i, s := range footer(m) {
		if i > 0 {
			l.add("", "   ")
		}
		l.add(sgrKey, " "+s[0])
		l.add(sgrText, " "+s[1])
	}
	rows = append(rows, l.String())
	return rows
}

// statusRows packs the title and the statuses into at most two rows of w cells.
func statusRows(spec *Spec, w int) [][]segment {
	type entry struct {
		segs  []segment
		width int
	}
	var entries []entry
	if spec.Title != "" {
		entries = append(entries, entry{[]segment{{style: sgrTitle, text: spec.Title}}, cells(spec.Title)})
	}
	for _, s := range spec.Status {
		label := s.Label + ": "
		value := clip(s.Value, w-2-cells(label))
		entries = append(entries, entry{
			[]segment{{style: sgrLabel, text: label}, {style: levelStyle(s.Level), text: value}},
			cells(label) + cells(value),
		})
	}
	var rows [][]segment
	var cur []segment
	used := 0
	for _, e := range entries {
		if used > 0 && used+3+e.width > w-1 {
			rows = append(rows, cur)
			cur, used = nil, 0
		}
		if used == 0 {
			cur = append(cur, segment{text: " "})
			used = 1
		} else {
			cur = append(cur, segment{text: "   "})
			used += 3
		}
		cur = append(cur, e.segs...)
		used += e.width
	}
	rows = append(rows, cur)
	if len(rows) > 2 {
		rows = rows[:2]
	}
	return rows
}

// navRows draws the menu on the left: bodyH rows of navW cells.
func navRows(m *model, navW, bodyH int) []string {
	items := m.spec.Items
	// Hints under every item when they fit, else only under the selected one.
	allHints := 2*len(items)+1 <= bodyH
	type navRow struct {
		item int
		hint bool
	}
	var list []navRow
	selRow := 0
	if bodyH > len(items)+2 {
		list = append(list, navRow{-1, false})
	}
	for i, it := range items {
		if i == m.sel {
			selRow = len(list)
		}
		list = append(list, navRow{i, false})
		if it.Hint != "" && (allHints || i == m.sel) {
			list = append(list, navRow{i, true})
		}
	}
	off := scrollOffset(len(list), bodyH, selRow, 2)

	out := make([]string, bodyH)
	for r := 0; r < bodyH; r++ {
		l := newLine(navW)
		k := off + r
		if k < len(list) && list[k].item >= 0 {
			nr := list[k]
			it := items[nr.item]
			selected := nr.item == m.sel
			style, hintStyle := sgrStrong, sgrHint
			mark := " "
			if selected && !m.inPane {
				style, hintStyle = sgrSel, sgrSelHint
			} else if selected {
				style, hintStyle, mark = sgrSelPassive, sgrHint, ">"
			}
			if nr.hint {
				l.add(hintStyle, "   "+it.Hint)
			} else {
				l.add(style, mark+" "+it.Label)
			}
			if selected && !m.inPane {
				l.fill(style)
			}
		}
		out[r] = l.String()
	}
	return out
}

// paneRows draws the pane on the right: the selected item's text, cards and actions.
func paneRows(m *model, paneW, bodyH int) []string {
	it := m.item()
	cw := paneW - 3 // two cells of margin on the left, one on the right
	var content [][]segment
	text := func(style, s string) { content = append(content, []segment{{style: style, text: s}}) }
	blank := func() { content = append(content, nil) }

	blank()
	text(sgrTitle, it.Label)
	blank()
	for _, t := range it.Text {
		if strings.TrimSpace(t) == "" {
			blank()
			continue
		}
		for _, wl := range wrap(t, cw) {
			text(sgrText, wl)
		}
	}
	if len(it.Cards) > 0 {
		if len(it.Text) > 0 {
			blank()
		}
		content = append(content, cardRows(it.Cards, cw)...)
	}
	selRow := 0
	if len(it.Actions) > 0 {
		blank()
		labelW := 0
		for _, a := range it.Actions {
			if n := cells(a.Label); n > labelW {
				labelW = n
			}
		}
		if labelW > cw/2 {
			labelW = cw / 2
		}
		for j, a := range it.Actions {
			label := clip(a.Label, labelW)
			label += strings.Repeat(" ", labelW-cells(label))
			style, hint := sgrStrong, sgrHint
			if m.inPane && j == m.act {
				style, hint = sgrSel, sgrSelHint
				selRow = len(content)
			}
			row := []segment{{style: style, text: " " + label}}
			if a.Hint != "" {
				row = append(row, segment{style: hint, text: "  " + a.Hint})
			}
			if style == sgrSel {
				row = append(row, segment{style: style, fill: true})
			}
			content = append(content, row)
		}
	}

	off := 0
	if m.inPane {
		off = scrollOffset(len(content), bodyH, selRow, 1)
	}
	out := make([]string, bodyH)
	for r := 0; r < bodyH; r++ {
		l := newLine(paneW)
		l.add("", "  ")
		inner := newLine(cw)
		if k := off + r; k < len(content) {
			for _, s := range content[k] {
				if s.fill {
					inner.fill(s.style)
				} else {
					inner.add(s.style, s.text)
				}
			}
		}
		l.addLine(inner)
		out[r] = l.String()
	}
	return out
}

// cardRows lays the cards out side by side, up to three a row, each a label over a value.
func cardRows(cards []Card, cw int) [][]segment {
	cols := len(cards)
	if cols > 3 {
		cols = 3
	}
	colW := (cw - 3*(cols-1)) / cols
	for cols > 1 && colW < 16 {
		cols--
		colW = (cw - 3*(cols-1)) / cols
	}
	if colW > 28 {
		colW = 28 // keep the cards together on a wide screen
	}
	var rows [][]segment
	for start := 0; start < len(cards); start += cols {
		end := start + cols
		if end > len(cards) {
			end = len(cards)
		}
		row := cards[start:end]
		if start > 0 {
			rows = append(rows, nil)
		}
		// Values wrap to two rows at most.
		values := make([][]string, len(row))
		height := 1
		for i, c := range row {
			v := wrap(c.Value, colW)
			if len(v) > 2 {
				v = v[:2]
				v[1] = clip(v[1]+" ...", colW)
			}
			values[i] = v
			if len(v) > height {
				height = len(v)
			}
		}
		for r := -1; r < height; r++ {
			var segs []segment
			for i, c := range row {
				s, style := "", sgrLabel
				if r < 0 {
					s = clip(c.Label, colW)
				} else {
					style = levelStyle(c.Level)
					if r < len(values[i]) {
						s = values[i][r]
					}
				}
				pad := colW - cells(s)
				if i == len(row)-1 {
					pad = 0
				} else {
					pad += 3
				}
				segs = append(segs, segment{style: style, text: s}, segment{text: strings.Repeat(" ", pad)})
			}
			rows = append(rows, segs)
		}
	}
	return rows
}

// scrollOffset is the first row to show of n rows in a window of h rows, so that row sel
// stays in view with some context below it.
func scrollOffset(n, h, sel, context int) int {
	if n <= h {
		return 0
	}
	off := sel + context + 1 - h
	if off < 0 {
		off = 0
	}
	if off > n-h {
		off = n - h
	}
	return off
}

// footer lists the keys that do something right now.
func footer(m *model) [][2]string {
	if m.inPane {
		return [][2]string{{"Up/Down", "choose"}, {"Enter", "start"}, {"Esc", "back"}, {"Alt+F2", "second console"}}
	}
	keys := [][2]string{{"Up/Down", "choose"}}
	it := m.item()
	switch {
	case len(it.Actions) > 0:
		keys = append(keys, [2]string{"Enter", "open"})
	case it.ID != "":
		keys = append(keys, [2]string{"Enter", "start"})
	}
	return append(keys, [2]string{"Alt+F2", "second console"})
}
