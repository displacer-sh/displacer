package nats

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	natsclient "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"displacer.sh/displacer/internal/datastore"
)

// markerBucket is the key-value bucket that records the stores displacer
// made, one key each. Its name has no underscore, so no prefix owns it.
const markerBucket = "displacer-stores"

// poll is how often Wait and a copy look again.
const poll = 200 * time.Millisecond

type admin struct{ s datastore.Server }

// dialer reaches the server through Server.Dial for the NATS client,
// which asks for no context.
type dialer struct {
	ctx  context.Context
	dial datastore.Dial
	port int
}

func (d dialer) Dial(_, _ string) (net.Conn, error) { return d.dial(d.ctx, d.port) }

// port is the server's client port.
func (a admin) port() int {
	if a.s.Port != 0 {
		return a.s.Port
	}
	return port
}

// connect opens a connection for one call; the caller closes it.
func (a admin) connect(ctx context.Context) (*natsclient.Conn, jetstream.JetStream, error) {
	opts := []natsclient.Option{
		natsclient.Name("displacer"),
		natsclient.SetCustomDialer(dialer{ctx: ctx, dial: a.s.Dial, port: a.port()}),
		natsclient.SkipHostLookup(),
		natsclient.NoReconnect(),
		natsclient.Timeout(10 * time.Second),
	}
	switch {
	case a.s.User != "":
		opts = append(opts, natsclient.UserInfo(a.s.User, a.s.Password))
	case a.s.Password != "":
		opts = append(opts, natsclient.Token(a.s.Password))
	}
	nc, err := natsclient.Connect(fmt.Sprintf("nats://server:%d", a.port()), opts...)
	if err != nil {
		return nil, nil, fmt.Errorf("nats: connect: %w", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("nats: jetstream: %w", err)
	}
	return nc, js, nil
}

// with runs f on a fresh connection.
func (a admin) with(ctx context.Context, f func(jetstream.JetStream) error) error {
	nc, js, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer nc.Close()
	return f(js)
}

// Wait returns once JetStream answers.
func (a admin) Wait(ctx context.Context) error {
	for {
		err := a.with(ctx, func(js jetstream.JetStream) error {
			_, err := js.AccountInfo(ctx)
			return err
		})
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("nats: not ready: %w", err)
		case <-time.After(poll):
		}
	}
}

// streams is every stream's config on the server.
func streams(ctx context.Context, js jetstream.JetStream) ([]*jetstream.StreamInfo, error) {
	var out []*jetstream.StreamInfo
	l := js.ListStreams(ctx)
	for si := range l.Info() {
		out = append(out, si)
	}
	if err := l.Err(); err != nil {
		return nil, fmt.Errorf("nats: list streams: %w", err)
	}
	return out, nil
}

// markers is the marker bucket, created if it isn't there.
func markers(ctx context.Context, js jetstream.JetStream) (jetstream.KeyValue, error) {
	kv, err := js.KeyValue(ctx, markerBucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: markerBucket, History: 1,
			Description: "worktree stores displacer made on this server"})
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, markerBucket)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("nats: bucket %s: %w", markerBucket, err)
	}
	return kv, nil
}

// List is every prefix a stream's subjects start with, and every store
// displacer made.
func (a admin) List(ctx context.Context) ([]string, error) {
	var out []string
	err := a.with(ctx, func(js jetstream.JetStream) error {
		all, err := streams(ctx, js)
		if err != nil {
			return err
		}
		for _, si := range all {
			out = append(out, prefixes(si.Config)...)
		}
		kv, err := markers(ctx, js)
		if err != nil {
			return err
		}
		keys, err := kv.ListKeys(ctx)
		if err != nil {
			return fmt.Errorf("nats: list %s: %w", markerBucket, err)
		}
		for k := range keys.Keys() {
			out = append(out, k)
		}
		return nil
	})
	slices.Sort(out)
	return slices.Compact(out), err
}

// Create makes prefix name, copying from's streams into it when from isn't
// "", else creating the base's streams empty. What an interrupted Create
// left under name is dropped first. The ref is the prefix.
func (a admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	created := false
	err := a.with(ctx, func(js jetstream.JetStream) error {
		kv, err := markers(ctx, js)
		if err != nil {
			return err
		}
		if _, err := kv.Get(ctx, name); err == nil {
			return nil
		} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
			return fmt.Errorf("nats: marker %s: %w", name, err)
		}
		if err := drop(ctx, js, name); err != nil {
			return err
		}
		src := from
		if src == "" {
			src = a.s.Name
		}
		if src != "" && src != name {
			if err := a.copyAll(ctx, js, src, name, from != ""); err != nil {
				return err
			}
		}
		if _, err := kv.PutString(ctx, name, from); err != nil {
			return fmt.Errorf("nats: marker %s: %w", name, err)
		}
		created = true
		return nil
	})
	return datastore.Store{Ref: name, Created: created}, err
}

// Drop deletes every stream under prefix name, its buckets' included, and
// its marker.
func (a admin) Drop(ctx context.Context, name string) error {
	return a.with(ctx, func(js jetstream.JetStream) error {
		if err := drop(ctx, js, name); err != nil {
			return err
		}
		kv, err := markers(ctx, js)
		if err != nil {
			return err
		}
		if err := kv.Purge(ctx, name); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
			return fmt.Errorf("nats: marker %s: %w", name, err)
		}
		return nil
	})
}

// drop deletes the streams under prefix name.
func drop(ctx context.Context, js jetstream.JetStream, name string) error {
	all, err := streams(ctx, js)
	if err != nil {
		return err
	}
	for _, si := range all {
		if !member(si.Config, name) {
			continue
		}
		if err := js.DeleteStream(ctx, si.Config.Name); err != nil && !errors.Is(err, jetstream.ErrStreamNotFound) {
			return fmt.Errorf("nats: delete stream %s: %w", si.Config.Name, err)
		}
	}
	return nil
}
