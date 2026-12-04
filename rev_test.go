package tunables

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// a file as a Store that several processes change at once
type lockedStore struct {
	Store
	mu *sync.Mutex
}

func (s lockedStore) Update(dst any, change func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Load(dst); err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	return s.Save(dst)
}

func TestOfTwoWritesOverOneRevisionOneWins(t *testing.T) {
	type config struct {
		Limit int `json:"limit" tune:"default:10"`
	}
	file := File(filepath.Join(t.TempDir(), "s.json"))
	shared := lockedStore{file, &sync.Mutex{}}
	for name, stores := range map[string][2]Store{"one process": {file, nil}, "two processes": {shared, shared}} {
		t.Run(name, func(t *testing.T) {
			var servers []*httptest.Server
			for _, s := range stores {
				if s == nil {
					continue
				}
				app, err := New(config{}, WithStore(s))
				if err != nil {
					t.Fatal(err)
				}
				server := httptest.NewServer(app.Handler())
				t.Cleanup(server.Close)
				servers = append(servers, server)
			}
			call := func(server int, method, path, body string) (int, map[string]any) {
				req, err := http.NewRequest(method, servers[server%len(servers)].URL+path, strings.NewReader(body))
				if err != nil {
					t.Error(err)
					return 0, nil
				}
				req.Header.Set("Content-Type", "application/json")
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Error(err)
					return 0, nil
				}
				var out map[string]any
				if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
					t.Error(err)
				}
				if err := res.Body.Close(); err != nil {
					t.Error(err)
				}
				return res.StatusCode, out
			}
			rev := func(server int) string {
				_, schema := call(server, http.MethodGet, "/schema", "")
				return schema["fields"].([]any)[0].(map[string]any)["rev"].(string)
			}
			over := rev(0)
			var wg sync.WaitGroup
			statuses := make([]int, 8)
			for i := range statuses {
				wg.Add(1)
				go func() {
					defer wg.Done()
					statuses[i], _ = call(i, http.MethodPut, "/values/limit", `{"value": `+string(rune('1'+i))+`, "rev": "`+over+`"}`)
				}()
			}
			wg.Wait()
			won := 0
			for _, s := range statuses {
				switch s {
				case http.StatusOK:
					won++
				case http.StatusConflict:
				default:
					t.Errorf("status %d", s)
				}
			}
			if won != 1 {
				t.Fatalf("%d writes won: %v", won, statuses)
			}
			// the one that was refused has what was saved at its next read
			for server := range servers {
				status, _ := call(server, http.MethodPut, "/values/limit", `{"value": 50, "rev": "stale"}`)
				if status != http.StatusConflict {
					t.Errorf("a revision that is none: %d", status)
				}
			}
			if rev(0) == over || rev(0) != rev(1) {
				t.Errorf("revisions: before %s, now %s and %s", over, rev(0), rev(1))
			}
			if status, out := call(0, http.MethodPut, "/values/limit", `{"value": 51, "rev": "`+rev(0)+`"}`); status != http.StatusOK {
				t.Errorf("over the current revision: %d %v", status, out)
			}
			if status, out := call(0, http.MethodPut, "/values/limit", `{"value": 52}`); status != http.StatusOK {
				t.Errorf("with no revision: %d %v", status, out)
			}
		})
	}
}
