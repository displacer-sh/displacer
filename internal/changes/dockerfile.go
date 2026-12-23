package changes

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/moby/buildkit/frontend/dockerfile/parser"

	"displacer.sh/displacer/internal/compose"
)

// A build context is often the whole repository while each Dockerfile
// copies only its own service's folders. copied narrows a service's inputs
// to what its Dockerfile copies, so an edit to one service doesn't mark
// every service built from the same context.
//
// Missing a change is worse than reporting one too many, since the
// worktree would go on running old code. So whatever can't be read for
// certain counts as copying the whole context. A Dockerfile that copies
// nothing itself may have a base image that does (ONBUILD COPY), which
// can't be seen from here: it counts as copying the folder it's in.

// sources are the context paths a Dockerfile copies.
type sources struct {
	all  bool     // the whole context
	pats []string // slash paths relative to the context, wildcards allowed
}

// has reports whether the build copies rel, a slash path in the context.
func (s sources) has(rel string) bool {
	if s.all {
		return true
	}
	segs := strings.Split(rel, "/")
	for _, p := range s.pats {
		n := strings.Count(p, "/") + 1
		if len(segs) < n {
			continue
		}
		// A pattern that matches a folder copies everything under it.
		if ok, err := path.Match(p, strings.Join(segs[:n], "/")); ok || err != nil {
			return true
		}
	}
	return false
}

// copied reads what b's Dockerfile, at the path dockerfile, copies from
// the context at ctxDir.
func copied(b *compose.Build, ctxDir, dockerfile string) sources {
	whole := sources{all: true}
	src, err := os.ReadFile(dockerfile)
	if err != nil {
		return whole
	}
	// Another frontend may give the same instructions another meaning.
	if ref, _, _, ok := parser.DetectSyntax(src); ok && !strings.HasPrefix(strings.TrimPrefix(ref, "docker.io/"), "docker/dockerfile") {
		return whole
	}
	res, err := parser.Parse(strings.NewReader(string(src)))
	if err != nil {
		return whole
	}
	stages := splitStages(res.AST)
	need, ok := neededStages(stages, b.Target)
	if !ok {
		return whole
	}
	vars := upwardVars(res.AST, b.Args)
	var s sources
	for i, st := range stages {
		if !need[i] {
			continue
		}
		for _, n := range st.nodes {
			for _, p := range contextPaths(n) {
				pat, ok := pattern(p, vars)
				if !ok {
					return whole
				}
				s.pats = append(s.pats, pat)
				s.pats = append(s.pats, linked(ctxDir, pat)...)
			}
		}
	}
	if len(s.pats) > 0 {
		return s
	}
	dir, err := filepath.Rel(ctxDir, filepath.Dir(realpath(dockerfile)))
	if err != nil || dir == "." || strings.HasPrefix(dir, "..") {
		return whole
	}
	return sources{pats: []string{escape(filepath.ToSlash(dir))}}
}

// stage is one FROM and the instructions after it.
type stage struct {
	name, from string
	nodes      []*parser.Node
}

// splitStages groups a Dockerfile's instructions by stage. An ONBUILD's
// instruction counts as the stage's own.
func splitStages(ast *parser.Node) []stage {
	var out []stage
	for _, n := range ast.Children {
		if strings.EqualFold(n.Value, "from") {
			w := words(n)
			var st stage
			if len(w) > 0 {
				st.from = w[0]
			}
			if len(w) == 3 && strings.EqualFold(w[1], "as") {
				st.name = w[2]
			}
			out = append(out, st)
			continue
		}
		if len(out) == 0 {
			continue // an ARG before the first FROM
		}
		if strings.EqualFold(n.Value, "onbuild") && n.Next != nil && len(n.Next.Children) > 0 {
			n = n.Next.Children[0]
		}
		last := &out[len(out)-1]
		last.nodes = append(last.nodes, n)
	}
	return out
}

// neededStages are the stages the build of target runs: target's own (the
// last when it's empty) and those it is built from or copies from, or every
// stage when a variable may name one. It reports false when the stages don't
// tell what is copied: no such target, or a base image that copies the
// context itself.
func neededStages(stages []stage, target string) (map[int]bool, bool) {
	find := func(ref string, before int) int {
		for i := before - 1; i >= 0; i-- {
			if strings.EqualFold(stages[i].name, ref) {
				return i
			}
		}
		if i, err := strconv.Atoi(ref); err == nil && i >= 0 && i < before {
			return i
		}
		return -1
	}
	start := len(stages) - 1
	if target != "" {
		start = find(target, len(stages))
	}
	if start < 0 {
		return nil, false
	}
	need, todo, unclear := map[int]bool{}, []int{start}, false
	for len(todo) > 0 {
		i := todo[0]
		todo = todo[1:]
		if need[i] {
			continue
		}
		need[i] = true
		refs := []string{stages[i].from}
		for _, n := range stages[i].nodes {
			refs = append(refs, fromRefs(n)...)
		}
		for k, ref := range refs {
			j := find(ref, i)
			switch {
			case j >= 0:
				todo = append(todo, j)
			case mayNameStage(ref):
				unclear = true
			case k == 0 && strings.Contains(strings.ToLower(ref), "onbuild"):
				return nil, false
			}
		}
	}
	for i, st := range stages {
		if !unclear {
			break
		}
		if strings.Contains(strings.ToLower(st.from), "onbuild") {
			return nil, false
		}
		need[i] = true
	}
	return need, true
}

// variable is a reference such as $BASE, ${BASE} or ${BASE:-alpine}.
var variable = regexp.MustCompile(`\$(\{[^}]*\}|\w+)`)

// mayNameStage reports whether ref has a variable that could make it a
// stage's name. An image with a tag, digest or path can't be one.
func mayNameStage(ref string) bool {
	rest := variable.ReplaceAllString(ref, "")
	return strings.Contains(ref, "$") && !strings.ContainsAny(rest, ":/@")
}

// fromRefs are the stages or images n copies or mounts from.
func fromRefs(n *parser.Node) []string {
	var out []string
	for _, f := range n.Flags {
		if v, ok := strings.CutPrefix(f, "--from="); ok {
			out = append(out, v)
		}
		if m, ok := mount(f); ok && m["from"] != "" {
			out = append(out, m["from"])
		}
	}
	return out
}

// contextPaths are the paths n reads from the build context, as written:
// what COPY and ADD copy, and what RUN bind mounts.
func contextPaths(n *parser.Node) []string {
	var out []string
	switch strings.ToLower(n.Value) {
	case "copy", "add":
		for _, f := range n.Flags {
			if strings.HasPrefix(f, "--from=") {
				return nil
			}
		}
		w := words(n)
		for i, p := range w {
			remote := strings.EqualFold(n.Value, "add") && (strings.Contains(p, "://") || strings.HasPrefix(p, "git@"))
			if i == len(w)-1 || strings.HasPrefix(p, "<<") || remote {
				continue // the destination, a heredoc, or a download
			}
			out = append(out, p)
		}
	case "run":
		for _, f := range n.Flags {
			m, ok := mount(f)
			if !ok || m["from"] != "" || (m["type"] != "" && m["type"] != "bind") {
				continue
			}
			out = append(out, m["source"]) // "" is the whole context
		}
	}
	return out
}

// mount reads a RUN's --mount flag.
func mount(flag string) (map[string]string, bool) {
	v, ok := strings.CutPrefix(flag, "--mount=")
	if !ok {
		return nil, false
	}
	m := map[string]string{}
	for kv := range strings.SplitSeq(v, ",") {
		k, val, _ := strings.Cut(strings.Trim(kv, `"`), "=")
		if k = strings.ToLower(k); k == "src" {
			k = "source"
		}
		m[k] = val
	}
	return m, true
}

// words are an instruction's arguments.
func words(n *parser.Node) []string {
	var out []string
	for a := n.Next; a != nil; a = a.Next {
		out = append(out, a.Value)
	}
	return out
}

// upwardVars reports whether a variable's value may climb out of the
// folder a path starts in: one with ".." in an ARG, an ENV or a build arg.
func upwardVars(ast *parser.Node, args map[string]string) bool {
	for _, v := range args {
		if strings.Contains(v, "..") {
			return true
		}
	}
	for _, n := range ast.Children {
		if v := strings.ToLower(n.Value); v != "arg" && v != "env" {
			continue
		}
		for _, w := range words(n) {
			if strings.Contains(w, "..") {
				return true
			}
		}
	}
	return false
}

// pattern is a copied path relative to the context, cleaned. A path with a
// variable, a "**" or an escape is cut to the folder before it, which
// copies at least as much. It reports false for the whole context.
func pattern(p string, upward bool) (string, bool) {
	if i := strings.IndexAny(p, `$\`); i >= 0 {
		if upward || strings.Contains(p[i:], "..") {
			return "", false
		}
		p = p[:strings.LastIndex(p[:i], "/")+1]
	}
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	if i := strings.Index(p, "**"); i >= 0 {
		p = strings.TrimSuffix(p[:strings.LastIndex(p[:i], "/")+1], "/")
	}
	return p, p != ""
}

// linked are the paths in the context that pat's matches lead to through
// symbolic links, since the build copies what a link it's given points to.
func linked(ctxDir, pat string) []string {
	found, err := filepath.Glob(filepath.Join(ctxDir, filepath.FromSlash(pat)))
	if err != nil {
		return nil
	}
	var out []string
	for _, f := range found {
		rel, err := filepath.Rel(ctxDir, realpath(f))
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if as, _ := filepath.Rel(ctxDir, f); rel != as {
			out = append(out, escape(filepath.ToSlash(rel)))
		}
	}
	return out
}

// escape quotes a path's wildcard characters.
func escape(p string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(p)
}
