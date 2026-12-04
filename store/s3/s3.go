// Package s3 keeps gotunables settings in an object of S3 or a storage that speaks it. Changes made at the same time
// are all kept thanks to conditional writes (If-Match), which the storage has to support. S3 tells nobody about
// changes, so the instances look at the object every 5 seconds (WithPoll).
//
//	client := s3.NewFromConfig(cfg) // github.com/aws/aws-sdk-go-v2/service/s3
//	t, err := tunables.New(Config{}, tunables.WithStore(tunabless3.New(client, "bucket", "shop/settings.json")))
//	defer t.Close()
package s3

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/nikulex/gotunables/internal/kv"
)

// Store implements tunables.Store, tunables.Watcher and tunables.Updater.
type Store struct{ *kv.Store }

type options struct {
	config kv.Config
	poll   time.Duration
}

// Option configures New.
type Option func(*options)

// WithCodec writes the settings in another form than JSON, e.g. yaml.Marshal and yaml.Unmarshal.
func WithCodec(marshal func(any) ([]byte, error), unmarshal func([]byte, any) error) Option {
	return func(o *options) { o.config.Marshal, o.config.Unmarshal = marshal, unmarshal }
}

// WithPoll is how often the changes of other instances are looked for (default: 5s).
func WithPoll(every time.Duration) Option { return func(o *options) { o.poll = every } }

// New returns a Store that keeps the settings in the object of the key in the bucket, which has to exist.
func New(client *s3.Client, bucket, key string, opts ...Option) *Store {
	o := options{config: kv.Defaults(), poll: 5 * time.Second}
	for _, opt := range opts {
		opt(&o)
	}
	return &Store{kv.New("s3 "+bucket+"/"+key, backend{client, bucket, key, o.poll}, o.config)}
}

type backend struct {
	client      *s3.Client
	bucket, key string
	poll        time.Duration
}

func status(err error) int {
	var response *awshttp.ResponseError
	if errors.As(err, &response) {
		return response.HTTPStatusCode()
	}
	return 0
}

func (b backend) Get(ctx context.Context) (data []byte, version string, err error) {
	res, err := b.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &b.bucket, Key: &b.key})
	var none *types.NoSuchKey
	if errors.As(err, &none) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if e := res.Body.Close(); e != nil && err == nil {
			err = e
		}
	}()
	if data, err = io.ReadAll(res.Body); err != nil {
		return nil, "", err
	}
	return data, aws.ToString(res.ETag), nil
}

func (b backend) Put(ctx context.Context, data []byte, version string) error {
	in := &s3.PutObjectInput{Bucket: &b.bucket, Key: &b.key, Body: bytes.NewReader(data)}
	if version == "" {
		in.IfNoneMatch = aws.String("*")
	} else {
		in.IfMatch = &version
	}
	_, err := b.client.PutObject(ctx, in)
	switch status(err) {
	case http.StatusPreconditionFailed, http.StatusConflict:
		return kv.ErrChanged
	case http.StatusNotFound:
		if version != "" {
			return kv.ErrChanged // deleted meanwhile
		}
	}
	return err
}

// etag is that of the object, empty when there is none.
func (b backend) etag(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, kv.Timeout)
	defer cancel()
	res, err := b.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &b.bucket, Key: &b.key})
	if status(err) == http.StatusNotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return aws.ToString(res.ETag), nil
}

func (b backend) Listen(ctx context.Context, ready, changed func()) error {
	last, err := b.etag(ctx)
	if err != nil {
		return err
	}
	tick := time.NewTicker(b.poll)
	defer tick.Stop()
	ready()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		next, err := b.etag(ctx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("s3: cannot look for changes", "error", err)
			}
			continue
		}
		if next != last {
			last = next
			changed()
		}
	}
}
