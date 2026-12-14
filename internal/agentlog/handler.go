package agentlog

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"unicode/utf8"

	"displacer.sh/displacer/internal/redact"
	"displacer.sh/displacer/internal/wire"
)

// maxValue is the longest message or attribute value kept: a longer one
// is cut, so one record can't crowd out the rest.
const maxValue = 4 << 10

// Handler wraps inner: each record has its secrets masked, goes on to
// inner, and is kept in s. It logs what inner logs, at the same levels.
func (s *Store) Handler(inner slog.Handler) slog.Handler {
	return &handler{inner: inner, s: s}
}

// handler is the slog.Handler Store.Handler returns.
type handler struct {
	inner slog.Handler
	s     *Store
	// attrs are the attributes from WithAttrs, keyed with their groups.
	attrs []wire.LogAttr
	// group is the open groups' prefix, such as "a.b.".
	group string
}

// Enabled is inner's answer.
func (h *handler) Enabled(ctx context.Context, l slog.Level) bool { return h.inner.Enabled(ctx, l) }

// Handle masks r, passes it to inner and keeps it in the Store, even when
// inner fails. It returns inner's error.
func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	msg := redact.String(r.Message)
	out := slog.NewRecord(r.Time, r.Level, msg, r.PC)
	rec := wire.LogRecord{Time: r.Time, Level: r.Level.String(), Msg: clip(msg), Attrs: slices.Clone(h.attrs)}
	r.Attrs(func(a slog.Attr) bool {
		a = mask(a)
		out.AddAttrs(a)
		rec.Attrs = flatten(rec.Attrs, h.group, a)
		return true
	})
	err := h.inner.Handle(ctx, out)
	h.s.Add(rec)
	return err
}

// WithAttrs masks as before passing them to inner and keeping them for
// later records.
func (h *handler) WithAttrs(as []slog.Attr) slog.Handler {
	if len(as) == 0 {
		return h
	}
	masked := make([]slog.Attr, len(as))
	attrs := slices.Clone(h.attrs)
	for i, a := range as {
		masked[i] = mask(a)
		attrs = flatten(attrs, h.group, masked[i])
	}
	return &handler{inner: h.inner.WithAttrs(masked), s: h.s, attrs: attrs, group: h.group}
}

// WithGroup opens a group in inner and in the keys of kept attributes.
func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &handler{inner: h.inner.WithGroup(name), s: h.s, attrs: h.attrs, group: h.group + name + "."}
}

// mask is a with its secrets masked: the whole value when its key names a
// secret, and credentials in its text otherwise. An error becomes its
// masked text, which is how slog's handlers print one anyway. Any other
// value of kind Any is masked through its JSON (maskAny).
func mask(a slog.Attr) slog.Attr {
	a.Value = a.Value.Resolve()
	if redact.Key(a.Key) && a.Value.Kind() != slog.KindGroup {
		return slog.String(a.Key, redact.Mask)
	}
	switch a.Value.Kind() {
	case slog.KindString:
		if s := a.Value.String(); s != "" {
			a.Value = slog.StringValue(redact.String(s))
		}
	case slog.KindGroup:
		g := a.Value.Group()
		masked := make([]slog.Attr, len(g))
		for i, m := range g {
			masked[i] = mask(m)
		}
		a.Value = slog.GroupValue(masked...)
	case slog.KindAny:
		switch v := a.Value.Any().(type) {
		case error:
			a.Value = slog.StringValue(redact.String(v.Error()))
		case fmt.Stringer:
			a.Value = slog.StringValue(redact.String(v.String()))
		default:
			a.Value = slog.AnyValue(maskAny(v))
		}
	}
	return a
}

// flatten adds a, masked already, to attrs as text: a group's attributes
// under dotted keys.
func flatten(attrs []wire.LogAttr, prefix string, a slog.Attr) []wire.LogAttr {
	if a.Equal(slog.Attr{}) {
		return attrs
	}
	if a.Value.Kind() == slog.KindGroup {
		p := prefix
		if a.Key != "" {
			p += a.Key + "."
		}
		for _, m := range a.Value.Group() {
			attrs = flatten(attrs, p, m)
		}
		return attrs
	}
	var v string
	if a.Value.Kind() == slog.KindAny {
		v = redact.String(fmt.Sprint(a.Value.Any()))
	} else {
		v = a.Value.String()
	}
	return append(attrs, wire.LogAttr{Key: prefix + a.Key, Value: clip(v)})
}

// clip cuts s to maxValue bytes.
func clip(s string) string {
	if len(s) <= maxValue {
		return s
	}
	n := maxValue
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
