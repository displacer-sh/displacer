package s3

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"displacer.sh/displacer/internal/datastore"
)

// endpoint is the host every request names. Requests never resolve it:
// the transport connects through Server.Dial. It is fixed so the signed
// Host header is the same wherever the server runs.
const endpoint = "s3.displacer.internal"

// defaultRegion is the region signed for until the environment or the
// server names another.
const defaultRegion = "us-east-1"

// dial makes a client for the S3 API on port in s's container, signing
// with s's access key and secret, or anonymous without them.
func dial(s datastore.Server, port int, region string) (*minio.Client, error) {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return s.Dial(ctx, port)
		},
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
		DisableCompression:    true,
	}
	var creds *credentials.Credentials
	if s.User != "" || s.Password != "" {
		creds = credentials.NewStaticV4(s.User, s.Password, "")
	} else {
		creds = credentials.NewStatic("", "", "", credentials.SignatureAnonymous)
	}
	return minio.New(endpoint, &minio.Options{
		Creds: creds, Secure: false, Transport: tr,
		Region: region, BucketLookup: minio.BucketLookupPath,
		MaxRetries: 2,
	})
}

// connect is a client for s that has listed the server's buckets once, in
// the region the server answers to: one that wants another says which.
func connect(ctx context.Context, s datastore.Server, port int) (*minio.Client, []string, error) {
	start := region(s)
	c, err := dial(s, port, start)
	if err != nil {
		return nil, nil, err
	}
	buckets, err := listBuckets(ctx, c)
	if r := errResponse(err).Region; err != nil && r != "" && r != start {
		if c, err = dial(s, port, r); err != nil {
			return nil, nil, err
		}
		buckets, err = listBuckets(ctx, c)
	}
	if err != nil {
		return nil, nil, err
	}
	return c, buckets, nil
}

func listBuckets(ctx context.Context, c *minio.Client) ([]string, error) {
	bs, err := c.ListBuckets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list buckets: %w", err)
	}
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, b.Name)
	}
	return out, nil
}

// errResponse is the S3 error in err's chain, or a zero one.
func errResponse(err error) minio.ErrorResponse {
	var e minio.ErrorResponse
	errors.As(err, &e)
	return e
}

// code is err's S3 error code, or "".
func code(err error) string { return errResponse(err).Code }
