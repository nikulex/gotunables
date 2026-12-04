package s3

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/nikulex/gotunables/internal/kv/kvtest"
)

// Runs against a real S3 storage: TUNABLES_S3=http://127.0.0.1:9000, _BUCKET, _KEY and _SECRET, go test ./...
func TestStore(t *testing.T) {
	address := os.Getenv("TUNABLES_S3")
	if address == "" {
		t.Skip("TUNABLES_S3 is not set")
	}
	client := s3.New(s3.Options{BaseEndpoint: aws.String(address), Region: "us-east-1", UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider(os.Getenv("TUNABLES_S3_KEY"), os.Getenv("TUNABLES_S3_SECRET"), "")})
	bucket := os.Getenv("TUNABLES_S3_BUCKET")
	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: &bucket}); err != nil {
		t.Log("create the bucket:", err) // it may be there
	}
	kvtest.Run(t, func(t *testing.T) kvtest.Open {
		key := fmt.Sprintf("tunables-test/%d", time.Now().UnixNano())
		return func() kvtest.Store { return New(client, bucket, key, WithPoll(100*time.Millisecond)) }
	})
}
