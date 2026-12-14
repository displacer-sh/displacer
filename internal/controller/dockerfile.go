package controller

import (
	"os"
	"strings"
)

// BaseImages is the registry images a Dockerfile builds FROM, in order:
// not scratch, not an earlier stage, and not one whose name needs a build
// argument that has no default. Only FROM lines matter here, so this reads
// them rather than taking on BuildKit's parser: a line it misreads costs a
// warm pull, nothing else.
func BaseImages(dockerfile string) []string {
	globalArgs := map[string]string{}
	stages := map[string]bool{}
	seen := map[string]bool{}
	var out []string
	sawFrom := false
	for _, line := range logicalLines(dockerfile) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch strings.ToUpper(f[0]) {
		case "ARG":
			if !sawFrom {
				for _, a := range f[1:] {
					k, v, _ := strings.Cut(a, "=")
					globalArgs[k] = strings.Trim(v, `"'`)
				}
			}
		case "FROM":
			sawFrom = true
			var words []string
			for _, w := range f[1:] {
				if !strings.HasPrefix(w, "--") {
					words = append(words, w)
				}
			}
			if len(words) == 0 {
				continue
			}
			im, ok := expandArgs(words[0], globalArgs)
			if ok && im != "" && !strings.EqualFold(im, "scratch") && !stages[strings.ToLower(im)] && !seen[im] {
				seen[im] = true
				out = append(out, im)
			}
			if len(words) >= 3 && strings.EqualFold(words[1], "AS") {
				stages[strings.ToLower(words[2])] = true
			}
		}
	}
	return out
}

// logicalLines joins a Dockerfile's continued lines and drops comments
// and blank lines.
func logicalLines(s string) []string {
	var out []string
	var cur strings.Builder
	for _, raw := range strings.Split(s, "\n") {
		l := strings.TrimSpace(raw)
		if strings.HasPrefix(l, "#") || (l == "" && cur.Len() == 0) {
			continue
		}
		if strings.HasSuffix(l, `\`) {
			cur.WriteString(strings.TrimSuffix(l, `\`) + " ")
			continue
		}
		cur.WriteString(l)
		out = append(out, cur.String())
		cur.Reset()
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// expandArgs fills in $NAME and ${NAME} from args; ok is false if one has
// no value.
func expandArgs(s string, args map[string]string) (string, bool) {
	ok := true
	out := os.Expand(s, func(k string) string {
		if name, def, found := strings.Cut(k, ":-"); found {
			if v := args[name]; v != "" {
				return v
			}
			return def
		}
		v := args[k]
		if v == "" {
			ok = false
		}
		return v
	})
	return out, ok
}
