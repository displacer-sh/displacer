package engine

import "strconv"

// LabelSchema is the label on everything displacer creates (containers,
// networks, volumes, and the Kubernetes objects that stand for them). Its
// value is the version of the label set: which labels there are and what
// they mean. Anything made before the label existed has none, which means
// version 1.
const LabelSchema = "io.displacer.labels"

// LabelPrefix starts every label displacer sets. A service's own labels
// never carry it.
const LabelPrefix = "io.displacer."

// SchemaVersion is the label set's version this build writes and knows how
// to adopt. Raise it only when a label's meaning changes in a way an older
// build would get wrong; adding a label doesn't need it.
const SchemaVersion = 1

// Stamp returns labels with LabelSchema set to this build's version. It
// leaves its argument alone.
func Stamp(labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels)+1)
	for k, v := range labels {
		out[k] = v
	}
	out[LabelSchema] = strconv.Itoa(SchemaVersion)
	return out
}

// SchemaOf is the label set version of something carrying labels: 1 when
// it has no LabelSchema, which is everything an earlier build made.
func SchemaOf(labels map[string]string) int {
	n, err := strconv.Atoi(labels[LabelSchema])
	if err != nil || n < 1 {
		return 1
	}
	return n
}
