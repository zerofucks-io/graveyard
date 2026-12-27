package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zerofucks-io/graveyard/internal/grave"
	"github.com/zerofucks-io/graveyard/internal/scan"
)

func sample() *view {
	v := &view{}
	for i := 0; i < 40; i++ {
		v.rows[tabDead] = append(v.rows[tabDead], row{p: &scan.Project{Name: fmt.Sprintf("日本語-project-with-a-long-name-%02d", i), Path: fmt.Sprintf("/code/%d", i),
			Died: time.Now().AddDate(-2, 0, i), Dead: true, Stack: []string{"Go"}, SizeOnDisk: int64(i) << 20, LastWords: "wip", Cause: "Old age"}})
	}
	v.rows[tabBuried] = []row{{p: &scan.Project{Name: "gone", Path: "/gone"}, g: &grave.Grave{ID: "gone"}}}
	return v
}

func plain(s string) string {
	var b strings.Builder
	code := false
	for _, r := range s {
		if r == '\x1b' {
			code = true
		}
		if !code {
			b.WriteRune(r)
		}
		if r == 'm' {
			code = false
		}
	}
	return b.String()
}

func TestScreenAlwaysFits(t *testing.T) {
	defer func(old bool) { colour = old }(colour)
	for _, colour = range []bool{false, true} {
		for _, d := range [][2]int{{20, 5}, {44, 12}, {80, 24}, {88, 30}, {200, 60}} {
			v := sample()
			for _, k := range []string{"down", "end", "o", "tab", "tab", "tab", "/", "9", "enter", "esc", "?", "pgdn", "esc", "home"} {
				v.key(k)
				lines := v.render(d[0], d[1])
				if len(lines) != d[1] {
					t.Fatalf("%v after %s: %d lines", d, k, len(lines))
				}
				for _, l := range lines {
					if n := columns(plain(l)); n != d[0] {
						t.Fatalf("%v after %s: %d columns in %q", d, k, n, plain(l))
					}
				}
			}
		}
	}
}

func TestKeys(t *testing.T) {
	v := sample()
	v.render(100, 30)
	press := func(keys ...string) (act string) {
		for _, k := range keys {
			act = v.key(k)
		}
		return act
	}
	if press("up"); v.selected().p.Path != "/code/0" {
		t.Error("moved off the top")
	}
	if press("end", "down"); v.selected().p.Path != "/code/39" {
		t.Error("moved off the end")
	}
	if press("o", "home"); v.selected().p.Path != "/code/39" {
		t.Error("the biggest is not first")
	}
	press("/", "-", "0", "7", "enter")
	if len(v.shown()) != 1 || v.selected().p.Path != "/code/7" {
		t.Errorf("search found %d", len(v.shown()))
	}
	if press("b") != "bury" || press("r") != "" || press("a") != "autopsy" {
		t.Error("wrong actions for the dead")
	}
	press("/", "z", "z", "z")
	if press("enter") != "" || press("b") != "" {
		t.Error("acted on nothing")
	}
	press("esc", "tab")
	if press("b") != "" || press("s") != "" || press("r") != "raise" || press("enter") != "visit" {
		t.Error("wrong actions for the buried")
	}
	if press("tab", "b") != "" || press("q") != "quit" {
		t.Error("the living can't be buried")
	}
}

func TestReadKey(t *testing.T) {
	defer func(old *bufio.Reader) { in = old }(in)
	in = bufio.NewReader(strings.NewReader("a\x1b[A\x1bOB\x1b[6~\x1b[1;5Cé\r\x03"))
	var got []string
	for range 9 {
		got = append(got, readKey())
	}
	if want := "a up down pgdn unknown key é enter ctrl-c eof"; strings.Join(got, " ") != want {
		t.Errorf("got %q", strings.Join(got, " "))
	}
}

func TestSeance(t *testing.T) {
	p := &scan.Project{Name: "x"}
	r := remains{project: p, history: []scan.Commit{{Subject: "init"}, {Subject: "wip: login"}}, files: []string{"package.json", "yarn.lock", "README.md", "a.js", "Makefile"},
		docs: map[string][]byte{"package.json": []byte(`{"scripts":{"start":"x","test":"y"}}`), "a.js": []byte("ok\n// TODO: fix\x1b[2J it\n"),
			"Makefile": []byte("CC := gcc\nbuild: a\n\tcc\n")}}
	out := strings.Join(seance(r), "\n")
	for _, want := range []string{"It says it isn't done", "yarn install", "yarn run start", "yarn run test", "a.js:2  TODO: fix", "README.md", "such as build"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[2J") || strings.Contains(out, "CC") {
		t.Errorf("unwanted text in\n%s", out)
	}
	r.changed = []string{"a.js"}
	if out := seance(r)[0]; !strings.Contains(out, "never committed") {
		t.Error(out)
	}
}

func TestFamilies(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2024, time.Month(m), 1, 0, 0, 0, 0, time.UTC) }
	mk := func(name string, m int, heir string) member {
		return member{&scan.Project{Name: name, Path: "/" + name, Born: at(m), Died: at(m + 1), Dead: true, LeftFor: heir}, false}
	}
	got := families([]member{mk("todo-v2", 3, "/planner"), mk("todo", 1, ""), mk("planner", 4, ""), mk("alone", 1, ""), mk("a1", 1, ""), mk("a2", 1, "")})
	if len(got) != 1 || len(got[0]) != 3 || got[0][0].Name != "todo" || got[0][2].Name != "planner" {
		t.Fatalf("%d families", len(got))
	}
	if out := strings.Join(familyLines(got), "\n"); !strings.Contains(out, "3 generations") || !strings.Contains(out, "left for planner") {
		t.Error(out)
	}
	for name, want := range map[string]string{"todo-app-v3": "todo-app", "Todo_App_final_2": "todo_app", "v2": "v2", "old": "old", "web3": "web"} {
		if stem(name) != want {
			t.Errorf("stem(%s) = %s", name, stem(name))
		}
	}
}

func TestObituary(t *testing.T) {
	d := func(y int) time.Time { return time.Date(y, 5, 1, 12, 0, 0, 0, time.Local) }
	ps := []*scan.Project{{Name: "<b>x</b>", Born: d(2023), Died: d(2024), LastWords: "[click](http://evil)", Cause: "Left for secret"}, {Name: "y", Born: d(2022), Died: d(2022)}}
	year, dead := diedIn(0, ps)
	if year != 2024 || len(dead) != 1 {
		t.Fatalf("%d with %d", year, len(dead))
	}
	if out := obituary(year, dead, "p.png", false); strings.Contains(out, "<b>") || strings.Contains(out, "[click](") {
		t.Errorf("markup got through:\n%s", out)
	}
	if out := obituary(year, dead, "", true); strings.Contains(out, "secret") || strings.Contains(out, "click") || strings.Contains(out, "x&lt;") {
		t.Errorf("names shown:\n%s", out)
	}
}

func TestUnusedNamesComeInPairs(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("o.png", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := unused("o", ".md", ".png"); got != "o-2" {
		t.Error(got)
	}
}
