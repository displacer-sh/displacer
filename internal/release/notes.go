package release

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/version"
)

// Notes are what a minor release brings, as the app's What's new shows it.
// They're written by hand, one file per minor (releases/0.4.md), and a
// release carries every minor's in its manifest, so an app several minors
// behind can show all it would get.
type Notes struct {
	Version string `json:"version"` // the minor: 0.4
	Items   []Note `json:"items"`
}

// Note is one feature or change: a headline and a few plain sentences.
type Note struct {
	Title string `json:"title"`
	Body  string `json:"body"` // paragraphs separated by a blank line
}

// ParseNotes reads a minor's notes. Each "## " line starts a note and the
// lines under it are its body. A "# " title and anything before the first
// note are skipped.
func ParseNotes(minor string, md []byte) (Notes, error) {
	if _, ok := version.Parse(minor + ".0"); !ok {
		return Notes{}, fmt.Errorf("notes %q: want a minor version like 0.4", minor)
	}
	n := Notes{Version: minor}
	var para []string
	var paras []string
	flush := func() {
		if len(para) > 0 {
			paras = append(paras, strings.Join(para, " "))
			para = nil
		}
	}
	end := func() {
		flush()
		if len(n.Items) > 0 {
			n.Items[len(n.Items)-1].Body = strings.Join(paras, "\n\n")
		}
		paras = nil
	}
	sc := bufio.NewScanner(bytes.NewReader(md))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "## "):
			end()
			n.Items = append(n.Items, Note{Title: strings.TrimSpace(line[3:])})
		case len(n.Items) == 0:
		case line == "":
			flush()
		default:
			para = append(para, line)
		}
	}
	end()
	if len(n.Items) == 0 {
		return Notes{}, fmt.Errorf("notes %s: no \"## \" headline", minor)
	}
	return n, sc.Err()
}

// LoadNotes reads every minor's notes in dir (releases/0.4.md and so on),
// newest first, leaving out minors newer than upTo's.
func LoadNotes(dir, upTo string) ([]Notes, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	var all []Notes
	for _, p := range paths {
		minor := strings.TrimSuffix(filepath.Base(p), ".md")
		if _, ok := version.Parse(minor + ".0"); !ok {
			continue // a README or the like
		}
		if version.Compare(minor+".0", upTo) > 0 {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		n, err := ParseNotes(minor, b)
		if err != nil {
			return nil, err
		}
		all = append(all, n)
	}
	slices.SortFunc(all, func(a, b Notes) int { return version.Compare(b.Version+".0", a.Version+".0") })
	return all, nil
}
