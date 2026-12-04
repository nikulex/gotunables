// Command tunables-hub is the settings page of many apps on a server of its own (see the hub package).
//
//	HUB_TOKEN=… SHOP_TOKEN=… tunables-hub -config hub.json
//
// hub.json names the apps, how to find their instances ("dns": one name that resolves to each of them, or "urls":
// a list) and the environment variable that holds the token of each:
//
//	{"apps": [
//	  {"name": "shop", "dns": "http://shop-headless:9090/", "tokenEnv": "SHOP_TOKEN"},
//	  {"name": "blog", "urls": ["http://10.0.0.5:9090/", "http://10.0.0.6:9090/"], "tokenEnv": "BLOG_TOKEN"}
//	]}
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/nikulex/gotunables/hub"
	"github.com/nikulex/gotunables/peers"
	"github.com/nikulex/gotunables/webui"
)

type config struct {
	Apps []struct {
		Name     string   `json:"name"`
		DNS      string   `json:"dns"`
		URLs     []string `json:"urls"`
		TokenEnv string   `json:"tokenEnv"`
	} `json:"apps"`
}

func main() {
	listen := flag.String("listen", "127.0.0.1:6767", "address to serve on")
	path := flag.String("config", "hub.json", "the apps")
	flag.Parse()
	apps, err := load(*path)
	if err != nil {
		log.Fatal(err)
	}
	h, err := hub.New(apps, hub.WithPage(webui.HTML), hub.WithToken(os.Getenv("HUB_TOKEN")))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("serving the settings of %d apps on http://%s/", len(apps), *listen)
	server := &http.Server{Addr: *listen, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func load(path string) (apps []hub.App, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	var cfg config
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, a := range cfg.Apps {
		var found peers.Discovery
		switch {
		case a.DNS != "" && len(a.URLs) == 0:
			found = peers.DNS(a.DNS)
		case a.DNS == "" && len(a.URLs) > 0:
			found = peers.Static(a.URLs...)
		default:
			return nil, fmt.Errorf("app %q: give either dns or urls", a.Name)
		}
		token := os.Getenv(a.TokenEnv)
		if a.TokenEnv != "" && token == "" {
			return nil, fmt.Errorf("app %q: %s is not set", a.Name, a.TokenEnv)
		}
		apps = append(apps, hub.App{Name: a.Name, Instances: found, Token: token})
	}
	return apps, nil
}
