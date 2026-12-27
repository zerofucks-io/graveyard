package main

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	"golang.org/x/term"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

var colour = os.Getenv("NO_COLOR") == "" && terminal(os.Stdout)

func terminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

func paint(code, s string) string {
	if !colour {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func green(s string) string { return paint("1;38;5;154", s) }
func grey(s string) string  { return paint("38;5;245", s) }
func bold(s string) string  { return paint("1", s) }
func red(s string) string   { return paint("1;31", s) }

// clean strips control characters, so a commit message can't drive the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

func banner() {
	fmt.Println(paint("1;37", `
   ___ ___    _  __   _____ _   _   ___ ___
  / __| _ \  /_\ \ \ / / __\ \ / /_\ | _ \   \
 | (_ |   / / _ \ \ V /| _| \ V / _ \|   / |) |
  \___|_|_\/_/ \_\ \_/ |___| |_/_/ \_\_|_\___/`))
	fmt.Println("  " + green("Built with ZeroFucks"))
}

func size(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f, i := float64(n), 0
	for f >= 1024 && i < len(units)-1 {
		f, i = f/1024, i+1
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

func dates(p *scan.Project) string {
	if p.Born.IsZero() || p.Born.Format("Jan 2006") == p.Died.Format("Jan 2006") {
		return p.Died.Format("Jan 2006")
	}
	if p.Born.Year() == p.Died.Year() {
		return p.Born.Format("Jan") + " - " + p.Died.Format("Jan 2006")
	}
	return p.Born.Format("Jan 2006") + " - " + p.Died.Format("Jan 2006")
}

const inner = 28

// wrap breaks s into at most n lines that fit a tombstone.
func wrap(s string, n int) []string {
	var lines []string
	line := []rune{}
	for _, word := range strings.Fields(s) {
		w := []rune(word)
		if columns(word) > inner-4 {
			for columns(string(w)) > inner-5 {
				w = w[:len(w)-1]
			}
			w = append(w, '…')
		}
		if len(line) > 0 && columns(string(line))+1+columns(string(w)) > inner-4 {
			lines, line = append(lines, string(line)), nil
		}
		if len(line) > 0 {
			line = append(line, ' ')
		}
		line = append(line, w...)
	}
	if len(line) > 0 {
		lines = append(lines, string(line))
	}
	if len(lines) > n {
		lines = lines[:n]
		lines[n-1] += "…"
	}
	return lines
}

func tombstone(p *scan.Project) string {
	var b strings.Builder
	row := func(text string, style func(string) string) {
		pad := inner - columns(text)
		left := max(0, pad/2)
		b.WriteString("    " + grey("|") + strings.Repeat(" ", left) + style(text) +
			strings.Repeat(" ", max(0, pad-left)) + grey("|") + "\n")
	}
	plain := func(s string) string { return s }
	b.WriteString("     " + grey(strings.Repeat("_", inner)) + "\n")
	b.WriteString("    " + grey("/"+strings.Repeat(" ", inner)+"\\") + "\n")
	row("R.I.P.", grey)
	for _, l := range wrap(clean(p.Name), 2) {
		row(l, bold)
	}
	row("", plain)
	row(dates(p), plain)
	for _, l := range wrap(strings.Join(p.Stack, " · "), 2) {
		row(l, green)
	}
	if p.LastWords != "" {
		row("", plain)
		for _, l := range wrap(`"`+clean(p.LastWords)+`"`, 3) {
			row(l, plain)
		}
	}
	row("", plain)
	for _, l := range wrap(clean(p.Cause), 3) {
		row(l, grey)
	}
	b.WriteString("    " + grey("|"+strings.Repeat("_", inner)+"|") + "\n")
	return b.String()
}
