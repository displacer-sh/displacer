package kafka

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/datastore"
)

// topic is one topic's layout: what a worktree's copy of it is made with.
type topic struct {
	Name       string
	Partitions int
	Replicas   int
	// Configs are the topic's own settings, "key=value".
	Configs []string
}

// broker is what an Admin needs from a broker's tool. Patterns are
// regular expressions that match whole topic names, in the syntax Java
// and Go share.
type broker interface {
	// ready returns nil once the broker answers.
	ready(ctx context.Context) error
	// topics lists the topics matching pattern.
	topics(ctx context.Context, pattern string) ([]string, error)
	// describe is the layout of the topics matching pattern.
	describe(ctx context.Context, pattern string) ([]topic, error)
	// create makes t, succeeding if it exists.
	create(ctx context.Context, t topic) error
	// remove deletes the topics matching pattern.
	remove(ctx context.Context, pattern string) error
}

// errNoCopy is Create asked to copy, which neither engine does.
var errNoCopy = errors.New("a topic prefix can't be copied with its messages; use mode fresh or shared")

// admin is the Admin for both engines, over their tools.
type admin struct {
	s datastore.Server
	b broker
}

// under matches every topic with prefix p: "p.<anything>".
func under(p string) string { return `\Q` + p + dot + `\E.*` }

// Wait polls until the broker lists topics.
func (a admin) Wait(ctx context.Context) error {
	for {
		err := a.b.ready(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("broker not ready: %w", err)
		case <-time.After(time.Second):
		}
	}
}

// List is the base's prefix and every "<base>--<x>" prefix that a topic
// has. Prefixes of other apps on the broker aren't stores displacer knows.
func (a admin) List(ctx context.Context) ([]string, error) {
	base := a.s.Name
	names, err := a.b.topics(ctx, `\Q`+base+`\E(?:\.|--).*`)
	if err != nil {
		return nil, err
	}
	return prefixes(base, names), nil
}

// prefixes are the distinct store prefixes of base among topic names.
func prefixes(base string, names []string) []string {
	var out []string
	for _, n := range names {
		p := ""
		if strings.HasPrefix(n, base+dot) {
			p = base
		} else if rest, ok := strings.CutPrefix(n, base+sep+sep); ok {
			if i := strings.Index(rest, dot); i > 0 {
				p = base + sep + sep + rest[:i]
			}
		}
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// Create makes every topic the base has under prefix name, with the same
// layout and no messages. It does nothing if a topic has the prefix
// already. A base with no topics yet gives a prefix with none either, which
// is no presence on the broker, so that Create reports Created each time.
func (a admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	if from != "" {
		return datastore.Store{}, errNoCopy
	}
	have, err := a.b.topics(ctx, under(name))
	if err != nil {
		return datastore.Store{}, err
	}
	if len(have) > 0 {
		return datastore.Store{Ref: name}, nil
	}
	base, err := a.b.describe(ctx, under(a.s.Name))
	if err != nil {
		return datastore.Store{}, err
	}
	for _, t := range base {
		t.Name = name + strings.TrimPrefix(t.Name, a.s.Name)
		if err := a.b.create(ctx, t); err != nil {
			// Leave nothing half made, so a retry starts again.
			_ = a.b.remove(context.WithoutCancel(ctx), under(name))
			return datastore.Store{}, fmt.Errorf("create topic %s: %w", t.Name, err)
		}
	}
	if len(base) == 0 {
		a.s.Say(fmt.Sprintf("%s has no topics yet, so %s starts with none", a.s.Name, name))
	}
	return datastore.Store{Ref: name, Created: true}, nil
}

// Drop deletes the prefix's topics and waits until the broker lists none,
// so that a Create straight after doesn't meet a topic being deleted.
func (a admin) Drop(ctx context.Context, name string) error {
	if err := a.b.remove(ctx, under(name)); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		left, err := a.b.topics(ctx, under(name))
		if err != nil {
			return err
		}
		if len(left) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("topics %v still listed after deleting them", left)
		case <-time.After(250 * time.Millisecond):
		}
	}
}
