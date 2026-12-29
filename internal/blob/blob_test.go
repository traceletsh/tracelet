package blob_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/tracelet-sh/tracelet/internal/blob"
	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/db/dbtest"
)

// s3URLEnv names an S3-compatible store to run the S3 tests against, such as
// http://minioadmin:minioadmin@127.0.0.1:9000/tracelet-test. The bucket is created if missing.
const s3URLEnv = "TRACELET_TEST_S3_URL"

func TestDatabase(t *testing.T) {
	testStore(t, blob.NewDatabase(dbtest.Open(t)))
}

func TestS3(t *testing.T) {
	raw := os.Getenv(s3URLEnv)
	if raw == "" {
		t.Skip(s3URLEnv + " is not set")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := u.User.Password()
	bucket := u.Path[1:]
	ensureBucket(t, u, secret, bucket)
	prefix := make([]byte, 6)
	_, _ = rand.Read(prefix)
	s, err := blob.NewS3(config.S3{
		Endpoint:        &url.URL{Scheme: u.Scheme, Host: u.Host},
		Bucket:          bucket,
		Region:          "us-east-1",
		AccessKeyID:     u.User.Username(),
		SecretAccessKey: secret,
		Prefix:          "test-" + hex.EncodeToString(prefix),
		PathStyle:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	testStore(t, s)

	missing, err := blob.NewS3(config.S3{
		Endpoint: &url.URL{Scheme: u.Scheme, Host: u.Host}, Bucket: bucket + "-missing", Region: "us-east-1",
		AccessKeyID: u.User.Username(), SecretAccessKey: secret, PathStyle: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := missing.Check(t.Context()); err == nil {
		t.Fatal("Check passed for a bucket that does not exist")
	}
}

func TestS3RejectsEndpointPath(t *testing.T) {
	_, err := blob.NewS3(config.S3{Endpoint: &url.URL{Scheme: "https", Host: "s3.example.com", Path: "/bucket"}, Bucket: "b"})
	if err == nil {
		t.Fatal("an endpoint with a path was accepted")
	}
}

func ensureBucket(t *testing.T, u *url.URL, secret, bucket string) {
	t.Helper()
	c, err := minio.New(u.Host, &minio.Options{
		Creds: credentials.NewStaticV4(u.User.Username(), secret, ""), Secure: u.Scheme == "https",
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := c.BucketExists(t.Context(), bucket)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		if err := c.MakeBucket(t.Context(), bucket, minio.MakeBucketOptions{}); err != nil {
			t.Fatal(err)
		}
	}
}

func testStore(t *testing.T, s blob.Store) {
	t.Helper()
	ctx := context.Background()
	if err := s.Check(ctx); err != nil {
		t.Fatalf("Check: %v", err)
	}
	a, b := blob.FileKey(1, "aa"), blob.ChunkKey(1, "bb")
	if _, err := s.Get(ctx, a); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("Get before Put = %v, want ErrNotFound", err)
	}
	big := bytes.Repeat([]byte{0, 1, 2, 255}, 1<<18)
	if err := s.Put(ctx, a, big); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, b, []byte{}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, a); err != nil || !bytes.Equal(got, big) {
		t.Fatalf("Get = %d bytes, %v", len(got), err)
	}
	if got, err := s.Get(ctx, b); err != nil || len(got) != 0 {
		t.Fatalf("Get empty = %q, %v", got, err)
	}
	if err := s.Put(ctx, a, []byte("replaced")); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, a); string(got) != "replaced" {
		t.Fatalf("after replacing, Get = %q", got)
	}
	if err := s.Delete(ctx, a, b, blob.FileKey(2, "never-stored")); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{a, b} {
		if _, err := s.Get(ctx, k); !errors.Is(err, blob.ErrNotFound) {
			t.Fatalf("Get %s after Delete = %v", k, err)
		}
	}
	if err := s.Delete(ctx); err != nil {
		t.Fatalf("Delete of nothing = %v", err)
	}
}
