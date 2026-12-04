# store/s3: an object in S3

```go
// go get github.com/nikulex/gotunables/store/s3
client := s3.NewFromConfig(cfg) // github.com/aws/aws-sdk-go-v2/service/s3
t, err := tunables.New(Config{}, tunables.WithStore(tunabless3.New(client, "bucket", "shop/settings.json")))
defer t.Close()
```

- The settings are one object; the bucket has to exist.
- A write happens only if nobody else wrote meanwhile (`If-Match`, `If-None-Match`). **The storage has to support
  conditional writes**; one that ignores these headers loses changes made at the same time.
- S3 tells nobody about changes: the instances look every 5 seconds (`s3.WithPoll`), each look is a request.
- `s3.WithCodec(yaml.Marshal, yaml.Unmarshal)` writes YAML instead of JSON.

Tests against a real storage: `TUNABLES_S3=http://127.0.0.1:9000`, `TUNABLES_S3_BUCKET`, `TUNABLES_S3_KEY`,
`TUNABLES_S3_SECRET`, then `go test ./...`. They passed on SeaweedFS.
