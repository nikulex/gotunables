// Apps for tuneboard: they serve only the API of their settings, the page is there. `go run ./demo/sources`, or
// `bun run demo` in tuneboard, which starts it and connects both:
//
//	shop   several instances, found by a service discovery (http://127.0.0.1:6850/instances)
//	blog   one instance with a file, connected by its address (http://127.0.0.1:6859/tunables)
//
// The token of their APIs is TUNEBOARD_TOKEN, the one tuneboard is given: of the environment, else of .env here or of
// ../tuneboard (-token goes before them; "demo-token" with none).
package main

import (
	"bufio"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	tunables "github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/demo/multiinstance/bootstrap"
	"github.com/nikulex/gotunables/demo/multiinstance/instance"
	"github.com/nikulex/gotunables/peers"
)

const blog = "127.0.0.1:6859"

func main() {
	dir := filepath.Join(os.TempDir(), "gotunables-sources")
	bootstrap.Run(func() bootstrap.Case { // after the flags are read
		token := cmp.Or(flag.Lookup("token").Value.String(), os.Getenv("TUNEBOARD_TOKEN"),
			fromFile(".env", "TUNEBOARD_TOKEN"), fromFile(filepath.Join("..", "tuneboard", ".env"), "TUNEBOARD_TOKEN"), "demo-token")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			log.Fatal(err)
		}
		// the single app: its settings are in a file
		if _, err := instance.Start(instance.Options{Name: "blog", Desc: "One instance, its settings are in a file", Address: blog, Token: token, APIOnly: true,
			Store: tunables.File(filepath.Join(dir, "blog.json")), Logger: slog.Default()}); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("\nblog:  http://%s/tunables  (one instance, no page)\n", blog)
		return bootstrap.Case{Name: "shop", Desc: "Several instances that sync with each other", Port: 6850, APIOnly: true, Discovery: true, Token: token, Store: func(s bootstrap.Setup) (tunables.Store, error) {
			return peers.New(s.Instances, peers.WithFile(filepath.Join(dir, "shop-"+s.Name+".json")),
				peers.WithToken(s.Token), peers.WithLogger(s.Logger)), nil
		}}
	})
}

// fromFile is the value of a name in a .env file; empty when there is no such file or line.
func fromFile(path, name string) string {
	file, err := os.Open(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Fatal(err)
		}
		return ""
	}
	defer func() {
		if err := file.Close(); err != nil {
			log.Print(err)
		}
	}()
	value := ""
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		key, v, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(lines.Text()), "export "), "=")
		if ok && strings.TrimSpace(key) == name {
			value = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	if err := lines.Err(); err != nil {
		log.Fatal(err)
	}
	return value
}
