# store/kubernetes: a ConfigMap

```go
// go get github.com/nikulex/gotunables/store/kubernetes
t, err := tunables.New(Config{}, tunables.WithStore(kubernetes.New("shop-settings")))
defer t.Close()
```

- The settings are the entry `tunables.json` (`kubernetes.WithKey`) of the ConfigMap, which is made at the first
  change; the other entries are left alone. The instances follow at once, by a watch.
- A write happens only if nobody else wrote meanwhile (`resourceVersion`).
- A ConfigMap holds at most 1 MiB. Do not keep secrets in it.
- If the ConfigMap is also applied from files (Helm, GitOps), do not put the settings entry there: it would undo the
  changes.
- Outside a cluster: `kubernetes.WithAPI` and `kubernetes.WithNamespace`.
- `kubernetes.WithCodec(yaml.Marshal, yaml.Unmarshal)` writes YAML instead of JSON; name the entry accordingly.

The service account of the app needs:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: tunables
rules:
  - apiGroups: [""]
    resources: ["configmaps"]
    verbs: ["get", "list", "watch", "create", "patch"]
```

with a `RoleBinding` of it to the service account.

Tests against a real cluster: `TUNABLES_KUBE_API`, `TUNABLES_KUBE_TOKEN`, `TUNABLES_KUBE_CA` (a file), then
`go test ./...`; they make ConfigMaps in the namespace `default`.
