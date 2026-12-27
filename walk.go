package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/zerofucks-io/graveyard/internal/grave"
)

// screen owns the terminal while the full-screen view is up.
type screen struct {
	old  *term.State
	last string
}

func (s *screen) enter() error {
	old, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return err
	}
	s.old, s.last = old, ""
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[2J")
	return nil
}

func (s *screen) leave() {
	if s.old != nil {
		fmt.Print("\x1b[?25h\x1b[?1049l")
		_ = term.Restore(int(os.Stdin.Fd()), s.old)
		s.old = nil
	}
}

func (s *screen) draw(v *view) {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w <= 0 || h <= 0 {
		w, h = 80, 24
	}
	if now := "\x1b[H" + strings.Join(v.render(w, h), "\r\n"); now != s.last {
		s.last = now
		fmt.Print(now)
	}
}

// readKey names the next key pressed.
func readKey() string {
	r, _, err := in.ReadRune()
	if err != nil {
		return "eof"
	}
	switch r {
	case 3:
		return "ctrl-c"
	case '\r', '\n':
		return "enter"
	case '\t':
		return "tab"
	case 8, 127:
		return "backspace"
	case 0x1b:
		if in.Buffered() == 0 {
			return "esc"
		}
		if n, _ := in.ReadByte(); n != '[' && n != 'O' {
			return "esc"
		}
		seq := ""
		for len(seq) < 16 {
			b, err := in.ReadByte()
			if err != nil {
				return "eof"
			}
			seq += string(rune(b))
			if b >= 0x40 && b <= 0x7e {
				break
			}
		}
		if name := map[string]string{"A": "up", "B": "down", "C": "right", "D": "left", "H": "home", "F": "end", "1~": "home",
			"4~": "end", "5~": "pgup", "6~": "pgdn", "Z": "left"}[seq]; name != "" {
			return name
		}
		return "unknown key"
	}
	if r < 32 {
		return "unknown key"
	}
	return string(r)
}

// fullScreen is true if this terminal can show the walk.
func fullScreen() bool {
	if !terminal(os.Stdin) || !terminal(os.Stdout) || os.Getenv("TERM") == "dumb" {
		return false
	}
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	return err == nil && w >= 44 && h >= 12
}

func deadRows(c *cemetery) (out []row) {
	for _, p := range c.yours {
		out = append(out, row{p: p})
	}
	for _, p := range c.unverified {
		out = append(out, row{p: p, note: "(no git)"})
	}
	for _, p := range c.strangers {
		out = append(out, row{p: p, note: "(not yours)"})
	}
	return out
}

// buriedRows reuses what is already known, since older graves take a moment to read.
func buriedRows(s *grave.Store, known []row) (out []row) {
	have := map[string]row{}
	for _, r := range known {
		have[r.g.ID] = r
	}
	for _, g := range s.List() {
		if g.State != "buried" {
			continue
		}
		r, ok := have[g.ID]
		if !ok {
			r = row{p: remembered(s, g), g: g}
		}
		out = append(out, r)
	}
	return out
}

func without(rows []row, path string) (out []row) {
	for _, r := range rows {
		if r.p.Path != path {
			out = append(out, r)
		}
	}
	return out
}

// walk is the full-screen cemetery.
func walk(s *grave.Store) error {
	res := doScan(s)
	spared := s.Spared()
	c := survey(res, spared)
	v := &view{}
	v.rows[tabDead] = deadRows(c)
	for _, p := range fading(res.Projects, spared, time.Now()) {
		v.rows[tabFading] = append(v.rows[tabFading], row{p: p})
	}
	v.rows[tabBuried] = buriedRows(s, nil)
	if len(c.quiet) > 0 {
		v.status = grey(count(len(c.quiet), "old project") + " still in use, so not listed. graveyard scan names them.")
	}

	var funeral []*grave.Grave
	defer func() { farewell(funeral) }()
	var scr screen
	if err := scr.enter(); err != nil {
		return err
	}
	defer scr.leave()

	// One key is read at a time, and only when the view wants it, so that
	// questions asked in between get the keyboard to themselves.
	want, keys := make(chan bool), make(chan string)
	defer close(want)
	go func() {
		for range want {
			keys <- readKey()
		}
	}()
	resize := time.NewTicker(200 * time.Millisecond)
	defer resize.Stop()

	// aside leaves the full screen while fn talks to the user.
	aside := func(fn func()) error {
		scr.leave()
		fn()
		fmt.Print("\n  " + grey("Press Enter to go back.") + " ")
		_, _ = in.ReadString('\n')
		return scr.enter()
	}
	working := func(what string) {
		v.status = grey(what)
		scr.draw(v)
		v.status = ""
	}

	for {
		scr.draw(v)
		want <- true
		k := ""
		for k == "" {
			select {
			case k = <-keys:
			case <-resize.C:
				scr.draw(v)
			}
		}
		act := v.key(k)
		if act == "quit" {
			return nil
		}
		r := v.selected()
		if act == "" || r == nil {
			continue
		}
		var err error
		switch act {
		case "autopsy":
			working("Cutting it open…")
			v.title, v.page = clean(r.p.Name), autopsyOf(r.p)
		case "visit":
			v.title, v.page = clean(r.p.Name), coffin(r.g)
		case "seance":
			var left remains
			if r.g == nil {
				working("Listening…")
				left = fromFolder(r.p)
			} else {
				scr.leave()
				left, err = fromGrave(s, r.g)
				if again := scr.enter(); again != nil {
					return again
				}
			}
			if err != nil {
				v.status = red("No answer: ") + clean(err.Error())
				break
			}
			v.title, v.page = clean(r.p.Name), seance(left)
		case "spare":
			if err := s.Spare(r.p.Path); err != nil {
				v.status = red("Not spared: ") + clean(err.Error())
				break
			}
			v.rows[v.tab] = without(v.rows[v.tab], r.p.Path)
			v.status = clean(r.p.Name) + " is spared."
		case "bury":
			if err := aside(func() {
				g, err := bury(s, r.p)
				if err != nil {
					fmt.Printf("  %s %s\n", red("Not buried:"), clean(err.Error()))
				}
				if g != nil {
					funeral = append(funeral, g)
					v.rows[tabDead] = without(v.rows[tabDead], r.p.Path)
				}
			}); err != nil {
				return err
			}
			v.rows[tabBuried] = buriedRows(s, v.rows[tabBuried])
		case "raise":
			if err := aside(func() {
				if !yes("Raise " + clean(r.p.Name) + " to " + clean(r.p.Path) + "?") {
					return
				}
				if err := raise(s, r.g); err != nil {
					fmt.Printf("  %s %s\n", red("Not raised:"), clean(err.Error()))
					return
				}
				funeral = slices.DeleteFunc(funeral, func(g *grave.Grave) bool { return g.ID == r.g.ID })
				v.rows[tabDead] = append(v.rows[tabDead], row{p: r.p}) // still dead, only above ground
			}); err != nil {
				return err
			}
			v.rows[tabBuried] = buriedRows(s, v.rows[tabBuried])
		}
	}
}
