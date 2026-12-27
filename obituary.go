package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zerofucks-io/graveyard/internal/grave"
	"github.com/zerofucks-io/graveyard/internal/scan"
	"github.com/zerofucks-io/graveyard/internal/share"
)

// stones turns projects into tombstones for a picture.
func stones(ps []*scan.Project, hide bool) (out []share.Stone) {
	// The projects you worked on most stand at the front.
	ps = append([]*scan.Project{}, ps...)
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Commits > ps[j].Commits })
	for i, p := range ps {
		st := share.Stone{Name: clean(p.Name), Dates: dates(p), Words: clean(p.LastWords), Cause: clean(p.Cause),
			Stack: strings.Join(p.Stack, " · ")}
		if hide {
			st.Name, st.Words, st.Cause = fmt.Sprintf("project #%d", i+1), "", anonymous(st.Cause)
		}
		out = append(out, st)
	}
	return out
}

func anonymous(cause string) string {
	if strings.HasPrefix(cause, "Left for ") {
		return "Left for someone newer"
	}
	return cause
}

// eulogy says something kind, or at least true.
func eulogy(p *scan.Project) string {
	life := p.Died.Sub(p.Born)
	switch cause := p.Cause; {
	case strings.HasPrefix(cause, "Left for "):
		return "It did nothing wrong. Something newer came along."
	case cause == "Interrupted mid-sentence":
		return "There was more to say, and it is still uncommitted."
	case cause == "Never got past hello":
		return "One commit, and all the hope in the world."
	case cause == "Nobody ever knew":
		return "It never had a remote. Now you know, at least."
	case cause == "Burned out in a weekend":
		return "It burned bright, and then it was Monday."
	case cause == "Died a work in progress":
		return "It was almost there. It said so itself."
	case p.Commits >= 300:
		return "It had " + count(p.Commits, "commit") + ", and deserved a proper goodbye."
	case life > 2*365*24*time.Hour:
		return "It outlived most side projects, and several frameworks."
	}
	return "No drama. One day the commits just stopped."
}

var special = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", "&lt;", ">", "&gt;",
	"#", `\#`, "|", `\|`, "&", "&amp;", "!", `\!`, "~", `\~`)

// escape makes text from a project safe to put in Markdown.
func escape(s string) string { return special.Replace(clean(s)) }

func obituary(year int, dead []*scan.Project, picture string, hide bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# In memoriam, %d\n\n", year)
	fmt.Fprintf(&b, "%s, and %s of regret.\n\n", count(len(dead), "project")+" died this year", size(total(dead)))
	if picture != "" {
		fmt.Fprintf(&b, "![The cemetery](<%s>)\n\n", picture)
	}
	c := coronerOf(dead)
	fmt.Fprintf(&b, "- **Average lifespan:** %s\n", lifespan(c.average()))
	if c.Weapon != "" {
		fmt.Fprintf(&b, "- **Weapon of choice:** %s\n", c.Weapon)
	}
	fmt.Fprintf(&b, "- **Deadliest month:** %s\n- **Top cause of death:** %s\n\n", c.DeadliestMonth, escape(c.TopCause))
	for i, p := range dead {
		name, words, cause := escape(p.Name), escape(p.LastWords), escape(p.Cause)
		if hide {
			name, words, cause = fmt.Sprintf("Project %d", i+1), "", escape(anonymous(p.Cause))
		}
		fmt.Fprintf(&b, "## %s\n\n*%s*", name, dates(p))
		if len(p.Stack) > 0 {
			fmt.Fprintf(&b, " · %s", escape(strings.Join(p.Stack, ", ")))
		}
		fmt.Fprintf(&b, " · %s\n\n", cause)
		if words != "" {
			fmt.Fprintf(&b, "> Last words: %s\n\n", words)
		}
		b.WriteString(eulogy(p) + "\n\n")
	}
	b.WriteString("Built with ZeroFucks\n")
	return b.String()
}

// diedIn picks the dead of one year, in order. Year 0 means the latest that has any.
func diedIn(year int, ps []*scan.Project) (int, []*scan.Project) {
	if year == 0 {
		for _, p := range ps {
			year = max(year, p.Died.Local().Year())
		}
	}
	var out []*scan.Project
	for _, p := range ps {
		if p.Died.Local().Year() == year {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Died.Before(out[j].Died) })
	return year, out
}

func styleFlag(fs *flag.FlagSet) *string {
	return fs.String("style", share.Styles[0], strings.Join(share.Styles, ", "))
}

func obituaryCmd(s *grave.Store, args []string) error {
	fs := flag.NewFlagSet("obituary", flag.ContinueOnError)
	hide := fs.Bool("hide-names", false, "no names or commit messages")
	style := styleFlag(fs)
	year := 0
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1970 || n > 9999 {
			return fmt.Errorf("%q is not a year", args[0])
		}
		year, args = n, args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("usage: graveyard obituary [year] [--hide-names] [--style <name>]")
	}
	year, dead := diedIn(year, append(survey(doScan(s), s.Spared()).yours, atRest(s)...))
	if len(dead) == 0 {
		return errors.New("nobody to mourn there")
	}
	base := unused(fmt.Sprintf("obituary-%d", year), ".md", ".png")
	sum := fmt.Sprintf("%d. %s. %s of regret.", year, count(len(dead), "death"), size(total(dead)))
	if err := share.PNG(base+".png", stones(dead, *hide), sum, *style); err != nil {
		return err
	}
	f, err := os.OpenFile(base+".md", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(obituary(year, dead, base+".png", *hide))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	fmt.Printf("  Saved %s.md and %s.png\n", base, base)
	return nil
}

// unused returns base, or base-2 and so on, so that no file with these endings exists yet.
func unused(base string, endings ...string) string {
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		free := true
		for _, e := range endings {
			if _, err := os.Lstat(name + e); err == nil {
				free = false
			}
		}
		if free {
			return name
		}
	}
}
