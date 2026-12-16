package s3

import (
	"context"
	"fmt"
	"iter"
	"sync/atomic"

	"github.com/minio/minio-go/v7"
	"golang.org/x/sync/errgroup"
)

// copiers is how many objects a copy has in flight at once.
const copiers = 8

// maxCopy is the largest object one CopyObject takes; bigger ones are
// copied in parts.
const maxCopy = 5 << 30

// copyBucket copies every object in from into to on the server, page by
// page, and returns how many it copied.
func copyBucket(ctx context.Context, c *minio.Client, from, to string) (int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(copiers)
	var n atomic.Int64
	for obj := range c.ListObjectsIter(gctx, from, minio.ListObjectsOptions{Recursive: true}) {
		if obj.Err != nil {
			g.Go(func() error { return fmt.Errorf("list %s: %w", from, obj.Err) })
			break
		}
		if gctx.Err() != nil {
			break
		}
		g.Go(func() error {
			if err := copyObject(gctx, c, from, to, obj); err != nil {
				return fmt.Errorf("copy %s: %w", obj.Key, err)
			}
			n.Add(1)
			return nil
		})
	}
	err := g.Wait()
	return n.Load(), err
}

// copyObject copies one object server-side, in parts past 5 GiB.
func copyObject(ctx context.Context, c *minio.Client, from, to string, obj minio.ObjectInfo) error {
	src := minio.CopySrcOptions{Bucket: from, Object: obj.Key}
	dst := minio.CopyDestOptions{Bucket: to, Object: obj.Key}
	var err error
	if obj.Size > maxCopy {
		_, err = c.ComposeObject(ctx, dst, src)
	} else {
		_, err = c.CopyObject(ctx, dst, src)
	}
	return err
}

// emptyBucket deletes every object in name, or every version of every
// object, delete markers included. A bucket that's gone is empty.
func emptyBucket(ctx context.Context, c *minio.Client, name string, versions bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var listErr error
	objs := func(yield func(minio.ObjectInfo) bool) {
		for obj := range c.ListObjectsIter(ctx, name, minio.ListObjectsOptions{Recursive: true, WithVersions: versions}) {
			if obj.Err != nil {
				listErr = obj.Err
				return
			}
			if !yield(obj) {
				return
			}
		}
	}
	res, err := c.RemoveObjectsWithIter(ctx, name, iter.Seq[minio.ObjectInfo](objs), minio.RemoveObjectsOptions{})
	if err != nil {
		return fmt.Errorf("empty bucket %s: %w", name, err)
	}
	for r := range res {
		if r.Err != nil && code(r.Err) != "NoSuchKey" {
			return fmt.Errorf("empty bucket %s: delete %s: %w", name, r.ObjectName, r.Err)
		}
	}
	if listErr != nil && code(listErr) != "NoSuchBucket" {
		return fmt.Errorf("empty bucket %s: %w", name, listErr)
	}
	return nil
}

// removeBucket removes empty bucket name; one that's gone is removed.
func removeBucket(ctx context.Context, c *minio.Client, name string) error {
	err := c.RemoveBucket(ctx, name)
	if err != nil && code(err) != "NoSuchBucket" {
		return fmt.Errorf("remove bucket %s: %w", name, err)
	}
	return nil
}
