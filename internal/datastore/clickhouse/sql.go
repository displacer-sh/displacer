package clickhouse

import "strings"

// quote is name as a ClickHouse identifier.
func quote(name string) string {
	r := strings.NewReplacer("\\", "\\\\", "`", "\\`")
	return "`" + r.Replace(name) + "`"
}

func identChar(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// rewriteDB is stored DDL with every "from." that qualifies a table, bare
// or in backticks or double quotes, made "to.". String literals are left
// alone, and so is a name that follows a dot (a column of that name).
func rewriteDB(sql, from, to string) string {
	var b strings.Builder
	prev := byte(' ') // last byte written that wasn't a space
	emit := func(s string) {
		b.WriteString(s)
		if t := strings.TrimRight(s, " \t\r\n"); t != "" {
			prev = t[len(t)-1]
		}
	}
	for i := 0; i < len(sql); {
		c := sql[i]
		switch {
		case c == '\'' || c == '`' || c == '"':
			end := quoteEnd(sql, i)
			tok := sql[i:end]
			if c != '\'' && prev != '.' && end < len(sql) && sql[end] == '.' && unquote(tok) == from {
				tok = quote(to)
			}
			emit(tok)
			i = end
		case identChar(c):
			j := i
			for j < len(sql) && identChar(sql[j]) {
				j++
			}
			tok := sql[i:j]
			if tok == from && prev != '.' && j < len(sql) && sql[j] == '.' {
				tok = quote(to)
			}
			emit(tok)
			i = j
		default:
			emit(sql[i : i+1])
			i++
		}
	}
	return b.String()
}

// quoteEnd is the index after the quoted token that starts at s[i].
func quoteEnd(s string, i int) int {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch {
		case s[j] == '\\':
			j++
		case s[j] == q && j+1 < len(s) && s[j+1] == q:
			j++
		case s[j] == q:
			return j + 1
		}
	}
	return len(s)
}

// unquote is the name a quoted identifier token spells.
func unquote(tok string) string {
	q := tok[0]
	body := strings.TrimSuffix(tok[1:], string(q))
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		switch {
		case body[i] == '\\' && i+1 < len(body):
			i++
			b.WriteByte(body[i])
		case body[i] == q && i+1 < len(body) && body[i+1] == q:
			i++
			b.WriteByte(q)
		default:
			b.WriteByte(body[i])
		}
	}
	return b.String()
}
