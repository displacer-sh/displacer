package marks

import (
	"strings"

	"displacer.sh/displacer/internal/controller"
)

// Mark is what a service or an agent shows: Slug a maker's mark when it
// has one, else Cat a glyph's name; Title says what it is.
type Mark struct {
	Slug  string `json:"slug,omitempty"`
	Cat   string `json:"cat,omitempty"`
	Title string `json:"title"`
}

// Service is a service's mark.
func Service(svc controller.ServiceStatus) Mark {
	slug, cat := Of(svc)
	if b, ok := brandMarks[slug]; ok {
		return Mark{Slug: slug, Title: b.title}
	}
	return Mark{Cat: cat, Title: catTitles[cat]}
}

// Title is a category glyph's name.
func Title(cat string) string { return catTitles[cat] }

// Brand is a maker's mark's artwork: a path in a viewBox filled with
// currentColor, or a small PNG (base64) shown in greyscale.
type Brand struct{ Title, View, D, Rule, PNG string }

// BrandOf is the artwork for slug.
func BrandOf(slug string) (Brand, bool) {
	b, ok := brandMarks[slug]
	return Brand{Title: b.title, View: b.view, D: b.d, Rule: b.rule, PNG: b.png}, ok
}

// Brands is every slug with artwork.
func Brands() []string {
	out := make([]string, 0, len(brandMarks))
	for k := range brandMarks {
		out = append(out, k)
	}
	return out
}

// repoPath is an image reference without its registry, tag or digest:
// "ghcr.io/acme/api:1.2" is "acme/api", "postgres:17" is "postgres".
func repoPath(image string) string {
	p := strings.ToLower(image)
	p, _, _ = strings.Cut(p, "@")
	if i := strings.LastIndex(p, ":"); i > strings.LastIndex(p, "/") {
		p = p[:i]
	}
	if first, rest, ok := strings.Cut(p, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		p = rest
	}
	return strings.TrimPrefix(p, "library/")
}

// matchRule is the first rule whose key fits image, or nil.
func matchRule(image string) *markRule {
	p := repoPath(image)
	if p == "" {
		return nil
	}
	last := p[strings.LastIndex(p, "/")+1:]
	for i := range markRules {
		for _, k := range markRules[i].keys {
			if strings.HasSuffix(k, "/") {
				if strings.HasPrefix(p, k) {
					return &markRules[i]
				}
			} else if last == k || strings.HasPrefix(last, k+"-") {
				return &markRules[i]
			}
		}
	}
	return nil
}

// pickMark chooses a service's mark: a maker's mark (a Simple Icons slug)
// or a category glyph (an icon name). In order: its image; a build's
// Dockerfile bases, a runtime over a distro; its ports; its name.
func pickMark(name, image string, from []string, ports []int, build bool) (slug, cat string) {
	if r := matchRule(image); r != nil {
		return r.slug, r.cat
	}
	var base *markRule
	for _, im := range from {
		if r := matchRule(im); r != nil {
			if r.cat != "base" {
				return r.slug, r.cat
			}
			if base == nil {
				base = r
			}
		}
	}
	for _, p := range ports {
		if c, ok := portCats[p]; ok {
			return "", c
		}
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if c, ok := nameCats[w]; ok {
			return "", c
		}
	}
	if base != nil {
		return base.slug, base.cat
	}
	if build {
		return "", "runtime"
	}
	return "", "box"
}

// Of is a service's mark: its x-displacer.icon when that names a mark
// or a category, or else the one pickMark works out. slug "" means the
// category glyph cat.
func Of(svc controller.ServiceStatus) (slug, cat string) {
	if _, ok := brandMarks[svc.Icon]; ok {
		return svc.Icon, ""
	}
	if _, ok := catTitles[svc.Icon]; ok {
		return "", svc.Icon
	}
	return pickMark(svc.Service, svc.Image, svc.From, svc.Ports, svc.Build)
}
