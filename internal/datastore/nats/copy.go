package nats

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// sourceHeader is the header the server puts on a message it sourced.
const sourceHeader = "Nats-Stream-Source"

// copyAll creates prefix to's copy of each of from's streams, with their
// messages when fill is set and without otherwise.
func (a admin) copyAll(ctx context.Context, js jetstream.JetStream, from, to string, fill bool) error {
	all, err := streams(ctx, js)
	if err != nil {
		return err
	}
	var copied, empty, skipped []string
	for _, si := range all {
		if !member(si.Config, from) {
			continue
		}
		cfg, ok := renamed(si.Config, from, to)
		if !ok {
			skipped = append(skipped, si.Config.Name)
			continue
		}
		filled, err := copyStream(ctx, js, si, cfg, fill)
		if err != nil {
			return err
		}
		if filled {
			copied = append(copied, cfg.Name)
		} else {
			empty = append(empty, cfg.Name)
		}
	}
	if len(copied) > 0 {
		a.s.Say(fmt.Sprintf("copied %s's streams into %s", from, strings.Join(copied, ", ")))
	}
	if len(empty) > 0 {
		why := "work queue, interest, mirrored, sourced or empty streams"
		if !fill {
			why = "a fresh store has the base's layout and no messages"
		}
		a.s.Say(fmt.Sprintf("created %s without messages: %s", strings.Join(empty, ", "), why))
	}
	if len(skipped) > 0 {
		a.s.Say(fmt.Sprintf("left out %s: its subjects are under %s but its name doesn't start with %s_", strings.Join(skipped, ", "), from, strings.ToUpper(from)))
	}
	return nil
}

// fillable reports whether a copy of src may read its messages: only a
// limits stream's, since reading a work queue takes its messages and an
// interest stream's belong to its consumers, and only one that neither
// mirrors nor sources, since those fill again from their origins' copies.
func fillable(src *jetstream.StreamInfo) bool {
	c := src.Config
	return c.Retention == jetstream.LimitsPolicy && c.Mirror == nil && len(c.Sources) == 0 && src.State.Msgs > 0
}

// copyStream creates cfg, the copy of src, and fills it with src's
// messages up to its last when fillable: cfg sources src with each subject
// transformed, and the source is removed once it has read that far.
func copyStream(ctx context.Context, js jetstream.JetStream, src *jetstream.StreamInfo, cfg jetstream.StreamConfig, fill bool) (bool, error) {
	if !fill || !fillable(src) {
		if _, err := js.CreateStream(ctx, cfg); err != nil {
			return false, fmt.Errorf("nats: create stream %s: %w", cfg.Name, err)
		}
		return false, nil
	}
	last := src.State.LastSeq
	source := &jetstream.StreamSource{Name: src.Config.Name}
	for i, s := range src.Config.Subjects {
		source.SubjectTransforms = append(source.SubjectTransforms, jetstream.SubjectTransformConfig{Source: s, Destination: cfg.Subjects[i]})
	}
	filling := cfg
	filling.Sources = []*jetstream.StreamSource{source}
	st, err := js.CreateStream(ctx, filling)
	if err != nil {
		return false, fmt.Errorf("nats: create stream %s sourcing %s: %w", cfg.Name, src.Config.Name, err)
	}
	if err := caughtUp(ctx, js, st, src.Config.Name, last); err != nil {
		_ = js.DeleteStream(context.WithoutCancel(ctx), cfg.Name)
		return false, err
	}
	if _, err := js.UpdateStream(ctx, cfg); err != nil {
		_ = js.DeleteStream(context.WithoutCancel(ctx), cfg.Name)
		return false, fmt.Errorf("nats: stop %s sourcing %s: %w", cfg.Name, src.Config.Name, err)
	}
	return true, nil
}

// caughtUp waits until st has the message its source from had at sequence
// last, or from no longer has it. The server doesn't always report how far
// a source has read, so it reads the Nats-Stream-Source header on st's
// last message: "<stream> <sequence> <filter> …".
func caughtUp(ctx context.Context, js jetstream.JetStream, st jetstream.Stream, from string, last uint64) error {
	name := st.CachedInfo().Config.Name
	for {
		done, err := sourced(ctx, js, st, from, last)
		if err != nil || done {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("nats: copying %s into %s: %w", from, name, ctx.Err())
		case <-time.After(poll):
		}
	}
}

// sourced is one look for caughtUp.
func sourced(ctx context.Context, js jetstream.JetStream, st jetstream.Stream, from string, last uint64) (bool, error) {
	info, err := st.Info(ctx)
	if err != nil {
		return false, fmt.Errorf("nats: stream %s: %w", st.CachedInfo().Config.Name, err)
	}
	for _, s := range info.Sources {
		if s.Name == from && s.Error != nil {
			return false, fmt.Errorf("nats: %s sourcing %s: %w", info.Config.Name, from, s.Error)
		}
		if s.Name == from && s.Seq >= last {
			return true, nil
		}
	}
	if info.State.LastSeq > 0 {
		m, err := st.GetMsg(ctx, info.State.LastSeq)
		if err != nil {
			return false, fmt.Errorf("nats: stream %s: %w", info.Config.Name, err)
		}
		f := strings.Fields(m.Header.Get(sourceHeader))
		if len(f) >= 2 && (f[0] == from || strings.HasPrefix(f[0], from+":")) {
			if seq, err := strconv.ParseUint(f[1], 10, 64); err == nil && seq >= last {
				return true, nil
			}
		}
	}
	src, err := js.Stream(ctx, from)
	if err != nil {
		return false, fmt.Errorf("nats: stream %s: %w", from, err)
	}
	return src.CachedInfo().State.FirstSeq > last, nil
}
