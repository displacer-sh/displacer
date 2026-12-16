package s3

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/minio/minio-go/v7"

	"displacer.sh/displacer/internal/datastore"
)

// buckets makes and removes buckets on one kind of server.
type buckets interface {
	// make creates bucket name, empty, usable with the client's key. A
	// bucket that already exists is not an error.
	make(ctx context.Context, c *minio.Client, name string) error
	// remove deletes bucket name, already emptied. A bucket that's gone
	// is not an error.
	remove(ctx context.Context, c *minio.Client, name string) error
}

// plain makes and removes buckets with S3's own calls, as the key that
// signs them.
type plain struct{}

func (plain) make(ctx context.Context, c *minio.Client, name string) error {
	err := c.MakeBucket(ctx, name, minio.MakeBucketOptions{})
	if err != nil && code(err) != "BucketAlreadyOwnedByYou" {
		return fmt.Errorf("make bucket %s: %w", name, err)
	}
	return nil
}

func (plain) remove(ctx context.Context, c *minio.Client, name string) error {
	return removeBucket(ctx, c, name)
}

// admin is the Admin every S3 engine shares: the S3 API on port in the
// server's container, with b making and removing buckets.
type admin struct {
	s    datastore.Server
	port int
	b    buckets
}

// Wait returns once the server lists its buckets for the base's key.
func (a admin) Wait(ctx context.Context) error {
	for {
		_, _, err := connect(ctx, a.s, a.port)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the S3 API on port %d: %w", a.port, err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// List is every bucket the base's key sees.
func (a admin) List(ctx context.Context) ([]string, error) {
	_, bs, err := connect(ctx, a.s, a.port)
	return bs, err
}

// Create makes bucket name, copying from's objects into it when from
// isn't "". A from that doesn't exist yet makes an empty bucket. A copy
// that fails removes the bucket it made, so Create can be tried again.
func (a admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	c, existing, err := connect(ctx, a.s, a.port)
	if err != nil {
		return datastore.Store{}, err
	}
	if slices.Contains(existing, name) {
		return datastore.Store{Ref: name}, nil
	}
	if from != "" && !slices.Contains(existing, from) {
		a.s.Say(fmt.Sprintf("bucket %s doesn't exist yet, so %s starts empty", from, name))
		from = ""
	}
	if err := a.b.make(ctx, c, name); err != nil {
		return datastore.Store{}, err
	}
	if from == "" {
		return datastore.Store{Ref: name, Created: true}, nil
	}
	n, err := copyBucket(ctx, c, from, name)
	if err != nil {
		if derr := a.drop(context.WithoutCancel(ctx), c, name); derr != nil {
			err = fmt.Errorf("%w (and removing the partial copy: %v)", err, derr)
		}
		return datastore.Store{}, fmt.Errorf("copy bucket %s to %s: %w", from, name, err)
	}
	a.s.Say(fmt.Sprintf("copied %d objects from bucket %s into %s", n, from, name))
	return datastore.Store{Ref: name, Created: true}, nil
}

// Drop removes bucket name and every object in it.
func (a admin) Drop(ctx context.Context, name string) error {
	c, existing, err := connect(ctx, a.s, a.port)
	if err != nil || !slices.Contains(existing, name) {
		return err
	}
	return a.drop(ctx, c, name)
}

func (a admin) drop(ctx context.Context, c *minio.Client, name string) error {
	if err := emptyBucket(ctx, c, name, false); err != nil {
		return err
	}
	err := a.b.remove(ctx, c, name)
	if code(err) != "BucketNotEmpty" {
		return err
	}
	// Versioning keeps what was deleted: delete every version too.
	if err := emptyBucket(ctx, c, name, true); err != nil {
		return err
	}
	return a.b.remove(ctx, c, name)
}
