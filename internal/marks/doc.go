// Package marks says which mark a service or a coding agent shows: a
// maker's mark (a Simple Icons slug, with its artwork in brands.go) or one
// of displacer's category glyphs. It draws nothing: the app's UI draws the
// mark it names.
//
// A service's mark comes from its image, then its build's base images, its
// well-known ports and the words of its name, by the tables in rules.go.
// A coding agent's comes from its MCP client's name (agent.go). Where a
// mark's owner forbids this use, the rule leaves the slug empty and the
// category glyph shows instead. [BrandsTS] writes the artwork out for the
// UI (`make ui-icons`).
package marks
