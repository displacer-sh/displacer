package nats

import (
	"strings"

	"github.com/nats-io/nats.go/jetstream"
)

// The streams behind key-value buckets and object stores, and their
// subjects' first tokens.
const (
	kvPrefix   = "KV_"
	objPrefix  = "OBJ_"
	kvSubject  = "$KV."
	objSubject = "$O."
)

// under reports whether name, a stream's or a bucket's, starts with prefix
// p and an underscore, in any case.
func under(name, p string) bool {
	return len(name) > len(p) && name[len(p)] == '_' && strings.EqualFold(name[:len(p)], p)
}

// rename is name, which is under p, with p replaced by o in the case name
// writes it.
func rename(name, p, o string) string {
	head, rest := name[:len(p)], name[len(p):]
	switch head {
	case p:
	case strings.ToUpper(p):
		o = strings.ToUpper(o)
	case strings.ToLower(p):
		o = strings.ToLower(o)
	}
	return o + rest
}

// mapSubject is subject s with first token p made o, or a $KV. or $O.
// subject whose bucket is under p moved to the renamed bucket.
func mapSubject(s, p, o string) (string, bool) {
	if first, rest, ok := strings.Cut(s, "."); ok && first == p {
		return o + "." + rest, true
	}
	for _, api := range []string{kvSubject, objSubject} {
		tail, ok := strings.CutPrefix(s, api)
		if !ok {
			continue
		}
		bucket, rest, _ := strings.Cut(tail, ".")
		if under(bucket, p) {
			return api + rename(bucket, p, o) + "." + rest, true
		}
	}
	return s, false
}

// bucket is the key-value bucket or object store whose stream cfg is, and
// its stream's name prefix, or false for an ordinary stream.
func bucket(cfg jetstream.StreamConfig) (kind, name string, ok bool) {
	for _, k := range [][2]string{{kvPrefix, kvSubject}, {objPrefix, objSubject}} {
		b, isBucket := strings.CutPrefix(cfg.Name, k[0])
		if isBucket && len(cfg.Subjects) > 0 && strings.HasPrefix(cfg.Subjects[0], k[1]+b+".") {
			return k[0], b, true
		}
	}
	return "", "", false
}

// member reports whether the stream cfg belongs to prefix p: a bucket's by
// its name, any other by all its subjects being under p's token.
func member(cfg jetstream.StreamConfig, p string) bool {
	if _, b, ok := bucket(cfg); ok {
		return under(b, p)
	}
	if len(cfg.Subjects) == 0 {
		return false
	}
	for _, s := range cfg.Subjects {
		if first, _, _ := strings.Cut(s, "."); first != p {
			return false
		}
	}
	return true
}

// prefixes are the first tokens of an ordinary stream's subjects that
// could be a prefix: not the server's own ($JS, $KV) nor wildcards.
func prefixes(cfg jetstream.StreamConfig) []string {
	if _, _, ok := bucket(cfg); ok {
		return nil
	}
	var out []string
	for _, s := range cfg.Subjects {
		first, _, _ := strings.Cut(s, ".")
		if first != "" && first != "*" && first != ">" && !strings.HasPrefix(first, "$") {
			out = append(out, first)
		}
	}
	return out
}

// renamed is stream cfg made over from prefix p to o: its name, subjects,
// transforms, republishing and its own sources and mirror, where they are
// under p. It reports false when cfg's name isn't under p, so the copy
// could not be found by the app's own naming.
func renamed(cfg jetstream.StreamConfig, p, o string) (jetstream.StreamConfig, bool) {
	out := cfg
	if kind, b, ok := bucket(cfg); ok {
		out.Name = kind + rename(b, p, o)
	} else if under(cfg.Name, p) {
		out.Name = rename(cfg.Name, p, o)
	} else {
		return cfg, false
	}
	sub := func(s string) string { n, _ := mapSubject(s, p, o); return n }
	out.Subjects = make([]string, len(cfg.Subjects))
	for i, s := range cfg.Subjects {
		out.Subjects[i] = sub(s)
	}
	if t := cfg.SubjectTransform; t != nil {
		out.SubjectTransform = &jetstream.SubjectTransformConfig{Source: sub(t.Source), Destination: sub(t.Destination)}
	}
	if r := cfg.RePublish; r != nil {
		rp := *r
		rp.Source, rp.Destination = sub(r.Source), sub(r.Destination)
		out.RePublish = &rp
	}
	out.Mirror = renamedSource(cfg.Mirror, p, o)
	out.Sources = nil
	for _, s := range cfg.Sources {
		out.Sources = append(out.Sources, renamedSource(s, p, o))
	}
	out.Metadata = nil
	for k, v := range cfg.Metadata {
		if !strings.HasPrefix(k, "_nats.") {
			if out.Metadata == nil {
				out.Metadata = map[string]string{}
			}
			out.Metadata[k] = v
		}
	}
	return out, true
}

// renamedSource points a source or mirror at the copy of its stream when
// that is under p, and maps its subjects. One from elsewhere stays.
func renamedSource(s *jetstream.StreamSource, p, o string) *jetstream.StreamSource {
	if s == nil || s.External != nil {
		return s
	}
	out := *s
	for _, k := range []string{kvPrefix, objPrefix, ""} {
		if rest, ok := strings.CutPrefix(s.Name, k); ok && under(rest, p) {
			out.Name = k + rename(rest, p, o)
			break
		}
	}
	sub := func(s string) string { n, _ := mapSubject(s, p, o); return n }
	out.FilterSubject = sub(s.FilterSubject)
	out.SubjectTransforms = nil
	for _, t := range s.SubjectTransforms {
		out.SubjectTransforms = append(out.SubjectTransforms, jetstream.SubjectTransformConfig{Source: sub(t.Source), Destination: sub(t.Destination)})
	}
	return &out
}
