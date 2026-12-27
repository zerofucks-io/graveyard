// Command graveyard finds your dead projects and lays them to rest, reversibly.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/zerofucks-io/graveyard/internal/grave"
	"github.com/zerofucks-io/graveyard/internal/inuse"
	"github.com/zerofucks-io/graveyard/internal/scan"
	"github.com/zerofucks-io/graveyard/internal/share"
)

// version is set by scripts/build.sh; `go install` records its own.
var version = ""

func versionText() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}

const help = `
  graveyard                 find the dead, then bury or spare them
  graveyard scan            list them without asking anything
        -v                  also list what was skipped and why
  graveyard why <folder>    explain the verdict on a folder
  graveyard autopsy <folder>
                            how a project lived and died
  graveyard omens           which living projects are next
  graveyard bury <folder>   archive one project, verify, then delete it
  graveyard list            show what is buried
  graveyard visit <name>    read a buried project's tombstone and see what is in the grave
  graveyard exhume <name> <file>
                            copy one file or folder out of a grave, into this folder
  graveyard raise <name>    put a project back where it was
  graveyard spare <folder>  never ask about it again
  graveyard stats           the coroner's report
  graveyard share           draw your cemetery as a PNG
        --hide-names        no names or commit messages in the picture
        --upload            upload it to imgbb (asks first, needs IMGBB_API_KEY)
        -o <file>           where to save it
`

var in = bufio.NewReader(os.Stdin)

func ask(q string) string {
	fmt.Print("  " + q + " ")
	s, err := in.ReadString('\n')
	if err != nil {
		fmt.Println()
		return "q"
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func yes(q string) bool { a := ask(q + " [y/N]"); return a == "y" || a == "yes" }

func doScan() *scan.Result {
	live := terminal(os.Stderr)
	last := time.Time{}
	o := scan.Options{}
	// For trying graveyard on a sandbox instead of the whole machine.
	if r := os.Getenv("GRAVEYARD_ROOTS"); r != "" {
		o.Roots = filepath.SplitList(r)
	}
	if live {
		o.Progress = func(dir string) {
			if time.Since(last) > 80*time.Millisecond {
				last = time.Now()
				r := []rune(clean(dir))
				if len(r) > 60 {
					r = append([]rune("…"), r[len(r)-59:]...)
				}
				fmt.Fprintf(os.Stderr, "\r\x1b[K  digging %s", string(r))
			}
		}
	}
	res := scan.Run(o)
	if live {
		fmt.Fprint(os.Stderr, "\r\x1b[K")
	}
	return res
}

type cemetery struct {
	yours, strangers, unverified, quiet []*scan.Project
	uses                                map[string][]string
	snap                                *inuse.Snapshot
	alive                               int
}

func neededBy(p *scan.Project) (why []string) {
	if p != nil && len(p.NeededBy) > 0 {
		why = append(why, "another project points into it: "+strings.Join(p.NeededBy, ", "))
	}
	return why
}

func survey(res *scan.Result, spared map[string]bool) *cemetery {
	c := &cemetery{uses: map[string][]string{}, snap: inuse.Take()}
	for _, p := range res.Projects {
		if !p.Dead {
			c.alive++
			continue
		}
		if spared[p.Path] {
			continue
		}
		if why := append(neededBy(p), c.snap.Uses(p.Path)...); len(why) > 0 {
			c.uses[p.Path] = why
			c.quiet = append(c.quiet, p)
			continue
		}
		switch p.Kind {
		case scan.Yours:
			c.yours = append(c.yours, p)
		case scan.Stranger:
			c.strangers = append(c.strangers, p)
		default:
			c.unverified = append(c.unverified, p)
		}
	}
	return c
}

func (c *cemetery) graves() []*scan.Project {
	return append(append([]*scan.Project{}, c.yours...), c.unverified...)
}

func total(ps []*scan.Project) (n int64) {
	for _, p := range ps {
		n += p.SizeOnDisk
	}
	return n
}

func (c *cemetery) summary() string {
	g := c.graves()
	return fmt.Sprintf("%d graves. %s of regret.", len(g), size(total(g)))
}

func section(title string, ps []*scan.Project, note func(*scan.Project) string) {
	if len(ps) == 0 {
		return
	}
	fmt.Printf("\n  %s %s\n", bold(title), grey(fmt.Sprintf("(%d)", len(ps))))
	for _, p := range ps {
		fmt.Printf("    %s  %s  %s\n", bold(clean(p.Name)), grey(dates(p)+" · "+strings.Join(p.Stack, ", ")), note(p))
		fmt.Printf("      %s\n", grey(clean(p.Path)))
	}
}

func report(c *cemetery, res *scan.Result) {
	cause := func(p *scan.Project) string { return clean(p.Cause) }
	section("Your graves", c.yours, cause)
	section("No git history (check these yourself)", c.unverified, cause)
	section("Strangers: cloned, never committed to", c.strangers, func(*scan.Project) string { return "" })
	section("Not dead, just quiet", c.quiet, func(p *scan.Project) string { return clean(c.uses[p.Path][0]) })
	fmt.Printf("\n  %s\n", green(c.summary()))
	fmt.Printf("  %s\n", grey(fmt.Sprintf("%d alive · %d places skipped · searched %s",
		c.alive, len(res.Skipped), strings.Join(res.Roots, ", "))))
	for _, w := range append(c.snap.Warned, c.snap.Failed...) {
		fmt.Printf("  %s %s\n", red("!"), w)
	}
}

// withBar runs fn with a progress bar, which is gone before it returns.
func withBar(s *grave.Store, fn func() error) error {
	b := newBar()
	s.Progress = b.set
	defer func() { s.Progress = nil; b.stop() }()
	return fn()
}

// bury shows exactly what will happen to one folder and asks before doing it.
func bury(s *grave.Store, p *scan.Project, path, cause string) (*grave.Grave, error) {
	snap := inuse.Take() // checked again at the moment of burial
	if len(snap.Failed) > 0 {
		return nil, fmt.Errorf("can't tell what is in use: %s", strings.Join(snap.Failed, "; "))
	}
	if why := append(neededBy(p), snap.Uses(path)...); len(why) > 0 {
		return nil, fmt.Errorf("it is in use: %s", strings.Join(why, "; "))
	}
	var plan *grave.Plan
	err := withBar(s, func() (err error) { plan, err = s.Plan(path); return })
	if err != nil {
		return nil, err
	}
	if p != nil {
		plan.Epitaph = grave.EpitaphOf(p)
	}
	fmt.Printf("\n  %s\n  archive %s, free %s\n", bold(clean(plan.Path)), size(plan.Bytes), size(plan.Freed))
	if len(plan.Left) > 0 {
		fmt.Printf("  left out (rebuildable): %s\n", clean(strings.Join(plan.Left, ", ")))
	}
	if len(plan.Secrets) > 0 {
		fmt.Printf("  %s secrets go into the archive, which is not encrypted: %s\n", red("!"), clean(strings.Join(plan.Secrets, ", ")))
	}
	for _, w := range snap.Warned {
		fmt.Printf("  %s %s\n", red("!"), w)
	}
	if time.Since(plan.RecentAt) < scan.DeadAfter {
		fmt.Printf("  %s something still writes here: %s changed on %s\n", red("!"), clean(plan.Recent), plan.RecentAt.Format("2 Jan 2006"))
	}
	if p != nil && p.Stashes > 0 {
		fmt.Printf("  it has %d stashes (kept)\n", p.Stashes)
	}
	if !yes("Bury it?") {
		return nil, nil
	}
	if (p == nil || p.Kind != scan.Yours) && !yes("This may not be your own work. Really bury it?") {
		return nil, nil
	}
	var g *grave.Grave
	err = withBar(s, func() (err error) { g, err = s.Bury(plan, cause); return })
	if err != nil {
		return nil, err
	}
	fmt.Printf("  %s Undo with: graveyard raise %s\n", green("Buried."), g.ID)
	return g, nil
}

func walkthrough(s *grave.Store) error {
	banner()
	res := doScan()
	c := survey(res, s.Spared())
	all := append(c.graves(), c.strangers...)
	if !terminal(os.Stdin) || !terminal(os.Stdout) {
		report(c, res)
		return nil
	}
	fmt.Printf("\n  %s\n", green(c.summary()))
	var funeral []*grave.Grave
	defer func() { farewell(funeral) }()
	for i, p := range all {
		if i == len(c.yours) && i < len(c.graves()) {
			fmt.Printf("\n  %s\n", bold("No git history. Look before you bury."))
		}
		if i == len(c.graves()) {
			fmt.Printf("\n  %s\n", bold("Strangers: cloned, never committed to."))
		}
		fmt.Printf("\n%s  %s\n  %s\n", tombstone(p), grey(clean(p.Path)),
			grey(fmt.Sprintf("%d of %d · %s · by %s", i+1, len(all), size(p.SizeOnDisk), p.Evidence)))
		answer := ask("[b]ury  [s]pare  [a]utopsy  [n]ext  [q]uit")
		for answer == "a" {
			showAutopsy(p)
			fmt.Println()
			answer = ask("[b]ury  [s]pare  [n]ext  [q]uit")
		}
		switch answer {
		case "b":
			if g, err := bury(s, p, p.Path, p.Cause); err != nil {
				fmt.Printf("  %s %v\n", red("Not buried:"), err)
			} else if g != nil {
				funeral = append(funeral, g)
			}
		case "s":
			if err := s.Spare(p.Path); err != nil {
				return err
			}
		case "q":
			return nil
		}
	}
	report(&cemetery{quiet: c.quiet, uses: c.uses, snap: c.snap, alive: c.alive}, res)
	return nil
}

// farewell sums up a session's burials.
func farewell(graves []*grave.Grave) {
	if len(graves) == 0 {
		return
	}
	var freed int64
	for _, g := range graves {
		freed += g.Bytes - g.Archive
	}
	fmt.Printf("\n  %s %s laid to rest. %s freed.\n", green("Amen."), count(len(graves), "project"), size(max(0, freed)))
}

func why(s *grave.Store, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	res := doScan()
	if s.Spared()[abs] {
		fmt.Println("  You spared this folder.")
	}
	for _, p := range res.Projects {
		if p.Path != abs {
			continue
		}
		verdict := green("alive")
		if p.Dead {
			verdict = red("dead")
		}
		fmt.Printf("  %s is %s\n  owner: %s\n  last activity: %s, by %s\n  stack: %s\n", bold(clean(p.Name)), verdict,
			p.Kind, p.Died.Format("2 Jan 2006"), clean(p.Evidence), strings.Join(p.Stack, ", "))
		for _, u := range append(neededBy(p), inuse.Take().Uses(abs)...) {
			fmt.Printf("  in use: %s\n", clean(u))
		}
		return nil
	}
	for _, k := range res.Skipped {
		if rel, err := filepath.Rel(k.Path, abs); err == nil && !strings.HasPrefix(rel, "..") {
			fmt.Printf("  skipped: %s (%s)\n", clean(k.Path), k.Why)
			return nil
		}
	}
	fmt.Println("  Not seen as a project. It may be inside one, hidden, on a removable drive, or have no project files.")
	return nil
}

// examine finds the project in a folder.
func examine(folder string) (*scan.Project, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return nil, err
	}
	for _, p := range doScan().Projects {
		if p.Path == abs {
			return p, nil
		}
	}
	return nil, fmt.Errorf("%s is not a project graveyard recognises; try graveyard why", abs)
}

func shareCmd(s *grave.Store, args []string) error {
	fs := flag.NewFlagSet("share", flag.ContinueOnError)
	hide := fs.Bool("hide-names", false, "no names or commit messages")
	upload := fs.Bool("upload", false, "upload to imgbb")
	out := fs.String("o", "", "output file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	for i := 2; *out == ""; i++ { // never overwrite an earlier picture
		name := "graveyard.png"
		if i > 2 {
			name = fmt.Sprintf("graveyard-%d.png", i-1)
		}
		if _, err := os.Lstat(name); err != nil {
			*out = name
		}
	}
	if _, err := os.Lstat(*out); err == nil {
		return fmt.Errorf("%s already exists", *out)
	}
	c := survey(doScan(), s.Spared())
	var stones []share.Stone
	// The projects you worked on most stand at the front.
	buried := atRest(s)
	mine := append(append([]*scan.Project{}, c.yours...), buried...)
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].Commits > mine[j].Commits })
	for i, p := range mine {
		st := share.Stone{Name: clean(p.Name), Dates: dates(p), Words: clean(p.LastWords), Cause: clean(p.Cause),
			Stack: strings.Join(p.Stack, " · ")}
		if *hide {
			st.Name, st.Words = fmt.Sprintf("project #%d", i+1), ""
			if strings.HasPrefix(st.Cause, "Left for ") {
				st.Cause = "Left for someone newer"
			}
		}
		stones = append(stones, st)
	}
	if len(stones) == 0 {
		return fmt.Errorf("no graves of yours to draw")
	}
	if err := share.PNG(*out, stones, tally(mine, buried)); err != nil {
		return err
	}
	fmt.Println("  Saved " + *out)
	if !*upload {
		return nil
	}
	key := os.Getenv("IMGBB_API_KEY")
	if key == "" {
		return fmt.Errorf("set IMGBB_API_KEY first (free at https://api.imgbb.com)")
	}
	if !*hide {
		fmt.Println("  The picture shows project names and commit messages.")
	}
	if !yes("Upload it to imgbb? Anyone with the link can see it, and it does not expire.") {
		return nil
	}
	link, err := share.Upload(*out, key)
	if err != nil {
		return err
	}
	fmt.Println("  " + green(link))
	return nil
}

func run(args []string) error {
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "help", "-h", "--help":
		banner()
		fmt.Print(help)
		return nil
	case "version", "--version":
		fmt.Println("graveyard", versionText(), "· Built with ZeroFucks")
		return nil
	}
	s, err := grave.Open()
	if err != nil {
		return err
	}
	for _, n := range s.Recover() {
		fmt.Printf("  %s %s\n", red("!"), clean(n))
	}
	need := func() (string, error) {
		if len(args) != 1 {
			return "", fmt.Errorf("usage: graveyard %s <one folder or name>", cmd)
		}
		return args[0], nil
	}
	switch cmd {
	case "":
		return walkthrough(s)
	case "scan":
		banner()
		res := doScan()
		report(survey(res, s.Spared()), res)
		if len(args) > 0 && args[0] == "-v" {
			fmt.Printf("\n  %s\n", bold("Skipped"))
			for _, k := range res.Skipped {
				fmt.Printf("    %s  %s\n", clean(k.Path), grey(k.Why))
			}
			fmt.Printf("\n  %s\n", bold("Alive"))
			for _, p := range res.Projects {
				if !p.Dead {
					fmt.Printf("    %s  %s\n", clean(p.Path), grey(p.Died.Format("2 Jan 2006")+" · "+strings.Join(p.Stack, ", ")))
				}
			}
		}
		return nil
	case "stats":
		banner()
		fmt.Println()
		buried := atRest(s)
		for _, l := range stats(append(survey(doScan(), s.Spared()).yours, buried...)) {
			fmt.Println("  " + l)
		}
		if len(buried) > 0 {
			fmt.Println("  " + label("At rest", fmt.Sprintf("%d of them, safely buried", len(buried))))
		}
		return nil
	case "omens":
		banner()
		fmt.Println()
		signs := omens(doScan().Projects, s.Spared(), time.Now())
		for _, l := range signs {
			fmt.Println("  " + l)
		}
		if len(signs) == 0 {
			fmt.Println("  No omens. Everything of yours is either busy or already dead.")
		}
		return nil
	case "exhume":
		if len(args) != 2 {
			return fmt.Errorf("usage: graveyard exhume <name> <file or folder in it>")
		}
		return exhume(s, args[0], args[1])
	case "share", "--share":
		return shareCmd(s, args)
	case "list":
		graves := s.List()
		for _, g := range graves {
			fmt.Printf("  %s  %s  %s → %s\n    %s\n", bold(g.ID), g.Buried.Format("2 Jan 2006"), size(g.Bytes), size(g.Archive), grey(clean(g.Path)))
		}
		if len(graves) == 0 {
			fmt.Println("  Nothing is buried.")
		}
		return nil
	}
	what, err := need()
	if err != nil {
		return err
	}
	switch cmd {
	case "why":
		return why(s, what)
	case "visit":
		g, err := s.Find(what)
		if err != nil {
			return err
		}
		visit(s, g)
		return nil
	case "autopsy":
		p, err := examine(what)
		if err != nil {
			return err
		}
		fmt.Printf("\n  %s  %s\n", bold(clean(p.Name)), grey(clean(p.Path)))
		showAutopsy(p)
		return nil
	case "spare":
		abs, err := filepath.Abs(what)
		if err != nil {
			return err
		}
		return s.Spare(abs)
	case "raise":
		g, err := s.Find(what)
		if err != nil {
			return err
		}
		if err := withBar(s, func() error { return s.Raise(g) }); err != nil {
			return err
		}
		fmt.Printf("  %s %s is back at %s\n", green("It lives."), clean(g.Name), clean(g.Path))
		if len(g.Left) > 0 {
			fmt.Printf("  Rebuild when you need them: %s\n", clean(strings.Join(g.Left, ", ")))
		}
		return nil
	case "bury":
		found, err := examine(what)
		if err != nil {
			return err
		}
		if !found.Dead {
			return fmt.Errorf("%s is alive (last activity %s)", found.Name, found.Died.Format("2 Jan 2006"))
		}
		_, err = bury(s, found, found.Path, found.Cause)
		return err
	}
	return fmt.Errorf("unknown command %q; try graveyard help", cmd)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, red("graveyard:"), err)
		os.Exit(1)
	}
}
