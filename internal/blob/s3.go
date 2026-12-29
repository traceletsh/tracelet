package blob

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/tracelet-sh/tracelet/internal/config"
)

// S3 keeps bytes in a bucket of any S3-compatible store, each key under the configured prefix.
type S3 struct {
	client *minio.Client
	bucket string
	prefix string
}

func NewS3(cfg config.S3) (*S3, error) {
	endpoint, secure := "s3.amazonaws.com", true
	if u := cfg.Endpoint; u != nil {
		if u.Path != "" {
			return nil, fmt.Errorf("s3 endpoint %s: must not have a path; set the bucket and prefix instead", u)
		}
		endpoint, secure = u.Host, u.Scheme == "https"
	}
	creds := credentials.NewChainCredentials([]credentials.Provider{
		&credentials.EnvAWS{},
		&credentials.FileAWSCredentials{},
		&credentials.IAM{},
	})
	if cfg.AccessKeyID != "" {
		creds = credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, "")
	}
	lookup := minio.BucketLookupAuto
	if cfg.PathStyle {
		lookup = minio.BucketLookupPath
	}
	client, err := minio.New(endpoint, &minio.Options{Creds: creds, Secure: secure, Region: cfg.Region, BucketLookup: lookup})
	if err != nil {
		return nil, err
	}
	prefix := cfg.Prefix
	if prefix != "" {
		prefix += "/"
	}
	return &S3{client: client, bucket: cfg.Bucket, prefix: prefix}, nil
}

func (s *S3) Put(ctx context.Context, key string, data []byte) error {
	_, err := s.client.PutObject(ctx, s.bucket, s.prefix+key, bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return err
}

func (s *S3) Get(ctx context.Context, key string) ([]byte, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, s.prefix+key, minio.GetObjectOptions{})
	if err != nil {
		return nil, s3Error(err)
	}
	defer func() { _ = obj.Close() }()
	data, err := io.ReadAll(obj)
	return data, s3Error(err)
}

func (s *S3) Delete(ctx context.Context, keys ...string) error {
	objects := make(chan minio.ObjectInfo, len(keys))
	for _, k := range keys {
		objects <- minio.ObjectInfo{Key: s.prefix + k}
	}
	close(objects)
	for res := range s.client.RemoveObjects(ctx, s.bucket, objects, minio.RemoveObjectsOptions{}) {
		if res.Err != nil && minio.ToErrorResponse(res.Err).Code != minio.NoSuchKey {
			return fmt.Errorf("delete %s: %w", res.ObjectName, res.Err)
		}
	}
	return nil
}

func (s *S3) Check(ctx context.Context) error {
	ok, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("s3 bucket %s: %w", s.bucket, err)
	}
	if !ok {
		return fmt.Errorf("s3 bucket %s does not exist", s.bucket)
	}
	return nil
}

// IsTransient reports whether an error from an S3-compatible store is one of the store being
// unavailable, such as a server error or throttling, which passes on its own. Network errors
// are reported by db.IsTransient, which covers both stores.
func IsTransient(err error) bool {
	r, ok := errors.AsType[minio.ErrorResponse](err)
	if !ok {
		return false
	}
	switch r.Code {
	case "SlowDown", "RequestTimeout", "ServiceUnavailable", "InternalError":
		return true
	}
	return r.StatusCode >= 500 || r.StatusCode == http.StatusTooManyRequests
}

func s3Error(err error) error {
	if err != nil && minio.ToErrorResponse(err).Code == minio.NoSuchKey {
		return ErrNotFound
	}
	return err
}
