package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/zerofucks-io/graveyard/internal/grave"
	"github.com/zerofucks-io/graveyard/internal/scan"
)

// row is one line in the full-screen view.
type row struct {
	p    *scan.Project
	g    *grave.Grave // nil unless buried
	note string
}

const (
	tabDead = iota
	tabBuried
	tabFading
	tabs
)

var tabNames = [tabs]string{"The dead", "Buried", "Fading"}
var sortNames = []string{"oldest first", "biggest first", "by name"}

// view is the state of the full-screen cemetery. It draws nothing itself.
type view struct {
	rows    [tabs][]row
	cur     [tabs]int
	tab     int
	order   int
	filter  string
	typing  bool
	title   string // of the page on top, if any
	page    []string
	pageTop int
	status  string
	height  int
}

// cells is how many columns a character takes in a terminal.
func cells(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me):
		return 0
	case r >= 0x1100 && (r <= 0x115f || r >= 0x2e80 && r <= 0xa4cf || r >= 0xac00 && r <= 0xd7a3 || r >= 0xf900 && r <= 0xfaff ||
		r >= 0xfe30 && r <= 0xfe6f || r >= 0xff00 && r <= 0xff60 || r >= 0xffe0 && r <= 0xffe6 || r >= 0x1f300 && r <= 0x1faff || r >= 0x20000 && r <= 0x3fffd):
		return 2
	}
	return 1
}

func columns(s string) (n int) {
	for _, r := range s {
		n += cells(r)
	}
	return n
}

// fit cuts or pads s to exactly w columns. Colour codes take no room.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	var b strings.Builder
	n, code, coloured, cut := 0, false, false, false
	plain := 0 // the full width
	for _, r := range s {
		if r == '\x1b' {
			code = true
		}
		if !code {
			plain += cells(r)
		} else if r == 'm' {
			code = false
		}
	}
	room := w
	if plain > w {
		room = w - 1
	}
	code = false
	for _, r := range s {
		if r == '\x1b' {
			code, coloured = true, true
		}
		if code {
			if !cut {
				b.WriteRune(r)
			}
			if r == 'm' {
				code = false
			}
			continue
		}
		if cut || n+cells(r) > room {
			cut = true
			continue
		}
		b.WriteRune(r)
		n += cells(r)
	}
	if plain > w {
		b.WriteString("…")
		n++
	}
	if coloured {
		b.WriteString("\x1b[0m")
	}
	return b.String() + strings.Repeat(" ", max(0, w-n))
}

// shown returns the rows of the current tab that match the filter, in order.
func (v *view) shown() []row {
	var out []row
	for _, r := range v.rows[v.tab] {
		hay := strings.ToLower(r.p.Name + " " + r.p.Path + " " + strings.Join(r.p.Stack, " "))
		if strings.Contains(hay, strings.ToLower(v.filter)) {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].p, out[j].p
		switch v.order {
		case 1:
			return a.SizeOnDisk > b.SizeOnDisk
		case 2:
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return a.Died.Before(b.Died)
	})
	return out
}

func (v *view) selected() *row {
	rows := v.shown()
	if len(rows) == 0 {
		return nil
	}
	v.cur[v.tab] = max(0, min(v.cur[v.tab], len(rows)-1))
	return &rows[v.cur[v.tab]]
}

// key reacts to one key and returns what the caller must do: "quit", "bury",
// "spare", "raise", "visit", "autopsy", "seance" or nothing.
func (v *view) key(k string) string {
	v.status = ""
	step := max(1, v.height-4)
	if v.page != nil {
		switch k {
		case "up", "k":
			v.pageTop--
		case "down", "j":
			v.pageTop++
		case "pgup":
			v.pageTop -= step
		case "pgdn", " ":
			v.pageTop += step
		case "ctrl-c", "eof":
			return "quit"
		case "esc", "q", "enter", "left", "?":
			v.page, v.pageTop = nil, 0
		}
		return ""
	}
	if v.typing {
		switch k {
		case "enter":
			v.typing = false
		case "esc":
			v.typing, v.filter = false, ""
		case "backspace":
			if r := []rune(v.filter); len(r) > 0 {
				v.filter = string(r[:len(r)-1])
			}
		case "ctrl-c", "eof":
			return "quit"
		case "up", "down", "left", "right", "pgup", "pgdn", "home", "end", "tab":
		default:
			v.filter += k
		}
		v.cur[v.tab] = 0
		return ""
	}
	move := func(n int) { v.cur[v.tab] = max(0, min(v.cur[v.tab]+n, len(v.shown())-1)) }
	switch k {
	case "q", "ctrl-c", "eof":
		return "quit"
	case "esc":
		v.filter = ""
	case "up", "k":
		move(-1)
	case "down", "j":
		move(1)
	case "pgup":
		move(-step)
	case "pgdn":
		move(step)
	case "home":
		move(-1 << 30)
	case "end":
		move(1 << 30)
	case "tab", "right", "l":
		v.tab = (v.tab + 1) % tabs
	case "left", "h":
		v.tab = (v.tab + tabs - 1) % tabs
	case "/":
		v.typing, v.filter = true, ""
	case "o":
		v.order = (v.order + 1) % len(sortNames)
	case "?":
		v.title, v.page = "Keys", []string{
			"↑ ↓        move, also j and k", "tab ← →    the dead, the buried, the fading", "/          search by name, folder or language",
			"o          change the order", "", "a, enter   autopsy: how it lived and died", "e          seance: how to pick it up again",
			"b          bury it, after showing you the details", "s          spare it for good", "",
			"v, enter   on a grave: see what is in it", "r          on a grave: raise it", "", "q          leave"}
	default:
		r := v.selected()
		if r == nil {
			return ""
		}
		buried := r.g != nil
		switch {
		case k == "a" && !buried, k == "enter" && !buried:
			return "autopsy"
		case k == "v" && buried, k == "enter" && buried:
			return "visit"
		case k == "e":
			return "seance"
		case k == "b" && v.tab == tabDead:
			return "bury"
		case k == "s" && !buried:
			return "spare"
		case k == "r" && buried:
			return "raise"
		}
	}
	return ""
}

func (v *view) keysHint() string {
	switch {
	case v.page != nil:
		return "↑ ↓ scroll   esc back"
	case v.typing:
		return "type to search   enter keep   esc clear"
	case v.tab == tabBuried:
		return "v visit   r raise   e seance   / search   o order   tab next   ? keys   q quit"
	case v.tab == tabFading:
		return "a autopsy   e seance   s spare   / search   o order   tab next   ? keys   q quit"
	}
	return "b bury   s spare   a autopsy   e seance   / search   o order   tab next   ? keys   q quit"
}

// render draws the screen as exactly h lines of w columns.
func (v *view) render(w, h int) []string {
	v.height = h
	blank := strings.Repeat(" ", w)
	if w < 44 || h < 12 {
		out := []string{fit("Make this window a little bigger.", w)}
		for len(out) < h {
			out = append(out, blank)
		}
		return out[:h]
	}
	var out []string
	add := func(s string) { out = append(out, fit(s, w)) }

	head := " " + green("GRAVEYARD") + "  "
	for i, n := range tabNames {
		text := fmt.Sprintf(" %s %d ", n, len(v.rows[i]))
		if i == v.tab {
			text = paint("7", text)
			if !colour {
				text = "[" + strings.TrimSpace(text) + "]"
			}
		} else {
			text = grey(text)
		}
		head += text + " "
	}
	add(head)
	add("")

	body := h - 4
	if v.page != nil {
		v.pageTop = max(0, min(v.pageTop, len(v.page)-body+2))
		add(" " + bold(v.title))
		add("")
		for i := 0; i < body-2; i++ {
			if n := v.pageTop + i; n < len(v.page) {
				add("  " + v.page[n])
			} else {
				add("")
			}
		}
	} else {
		v.list(add, w, body)
	}

	switch {
	case v.status != "":
		add(" " + v.status)
	case v.typing:
		add(" / " + clean(v.filter) + "▏")
	case v.filter != "" && v.page == nil:
		add(" " + grey("only: ") + clean(v.filter) + grey("  (esc shows all)"))
	default:
		sum := int64(0)
		for _, r := range v.rows[v.tab] {
			sum += r.p.SizeOnDisk
		}
		add(" " + grey(fmt.Sprintf("%s · %s", size(sum), sortNames[v.order])))
	}
	add(" " + grey(v.keysHint()))
	return out
}

func (v *view) list(add func(string), w, body int) {
	rows := v.shown()
	sel := v.selected()
	left := w
	var side []string
	if w >= 88 {
		left = w - 46
		if sel != nil {
			side = v.stone(sel, 42)
		}
	}
	if len(rows) == 0 {
		empty := [tabs]string{"Nothing dead here. Suspicious.", "Nothing is buried yet.", "Everything of yours is busy, or already dead."}[v.tab]
		if v.filter != "" {
			empty = "Nothing matches."
		}
		add("  " + grey(empty))
		for i := 1; i < body; i++ {
			add("")
		}
		return
	}
	cur := v.cur[v.tab]
	top := max(0, min(cur-body/2, len(rows)-body))
	for i := 0; i < body; i++ {
		line := ""
		if n := top + i; n < len(rows) {
			r := rows[n]
			when := r.p.Died.Format("Jan 2006")
			if v.tab == tabFading {
				when = count(daysLeft(r.p, time.Now()), "day")
			}
			end := fmt.Sprintf("%10s  %8s ", when, size(r.p.SizeOnDisk))
			name := clean(r.p.Name)
			if r.note != "" {
				name += "  " + r.note
			}
			mark := "  "
			if n == cur {
				mark = "> "
			}
			text := mark + fit(name, max(4, left-columns(end)-3)) + " " + end
			if n == cur {
				line = paint("7", text)
			} else {
				line = mark + fit(name, max(4, left-columns(end)-3)) + " " + grey(end)
			}
		}
		if len(side) > 0 {
			extra := ""
			if i < len(side) {
				extra = side[i]
			}
			line = fit(line, left) + " " + fit(extra, w-left-1)
		}
		add(line)
	}
}

// stone is the panel beside the list.
func (v *view) stone(r *row, w int) []string {
	out := strings.Split(strings.TrimRight(tombstone(r.p), "\n"), "\n")
	out = append(out, "")
	p := []rune(clean(r.p.Path))
	for i := 0; i < len(p) && i < 3*(w-3); {
		line, n := "", 0
		for i < len(p) && n+cells(p[i]) <= w-3 {
			line += string(p[i])
			n += cells(p[i])
			i++
		}
		out = append(out, "  "+grey(line))
	}
	if r.g != nil {
		saved := math.Max(0, float64(r.g.Bytes-r.g.Archive))
		out = append(out, "  "+grey("buried "+r.g.Buried.Local().Format("2 Jan 2006")+", saves "+size(int64(saved))))
	} else if r.p.Evidence != "" {
		out = append(out, "  "+grey("by "+clean(r.p.Evidence)))
	}
	return out
}
