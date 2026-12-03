// Package bootstrap starts several test instances, to try by hand how a change made on one reaches the others.
package bootstrap

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tunables "github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/demo/multiinstance/instance"
	"github.com/nikulex/gotunables/hub"
	"github.com/nikulex/gotunables/peers"
)

// Setup is what an instance has to make its Store of.
type Setup struct {
	Name      string
	Instances peers.Discovery // the instances that run, as a service discovery would tell
	Token     string
	Logger    *slog.Logger
}

type node struct {
	name, address string
	running       *instance.Instance // nil: stopped
	shown         string
}

// Case is what a demo shows.
type Case struct {
	Port      int // the default one: the hub or the service discovery is on it, the instances on the ones after it
	Store     func(Setup) (tunables.Store, error)
	Hub       bool   // the page is on a hub alone, the instances serve only their API
	APIOnly   bool   // the instances serve only their API: the page is somewhere else (tuneboard)
	Discovery bool   // serve GET /instances: the addresses of the instances that run, as a service discovery tells
	Token     string // of the APIs, unless -token is given
	Name      string // of the app on a page that is not its own (default: demo)
	Desc      string // under the name
}

type demo struct {
	Case
	token string
	log   *slog.Logger

	mu    sync.Mutex
	nodes []*node
}

// Run starts the instances (and the hub), prints what changes in each, and stops and starts them as asked.
func Run(demoCase func() Case) {
	count := flag.Int("n", 3, "how many instances")
	port := flag.Int("port", 0, "the first port: the instances take the ones after it")
	token := flag.String("token", "", "the bearer token of the APIs")
	flag.Parse()
	c := demoCase()
	if *port == 0 {
		*port = c.Port
	}

	if *token == "" {
		*token = c.Token
	}
	d := &demo{Case: c, token: *token, log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))}
	for i := range *count {
		d.nodes = append(d.nodes, &node{name: strconv.Itoa(i + 1), address: fmt.Sprintf("127.0.0.1:%d", *port+i+1)})
	}
	for _, n := range d.nodes {
		if err := d.start(n); err != nil {
			log.Fatal(err)
		}
	}
	hubAddress := ""
	if d.Hub {
		hubAddress = fmt.Sprintf("127.0.0.1:%d", *port)
		if err := d.serveHub(hubAddress); err != nil {
			log.Fatal(err)
		}
	}

	if d.Discovery {
		if err := d.serveDiscovery(fmt.Sprintf("127.0.0.1:%d", *port)); err != nil {
			log.Fatal(err)
		}
	}

	d.help(hubAddress)
	go d.watch()
	d.commands(os.Stdin)
	select {} // no terminal to type into: run until interrupted
}

// serveHub is what the program of a hub does: one page for the instances it finds.
func (d *demo) serveHub(address string) error {
	h, err := hub.New([]hub.App{{Name: "demo", Instances: d.running(), Token: d.token}}, hub.WithToken(d.token), hub.WithLogger(d.log))
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	go func() { log.Fatal((&http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}).Serve(listener)) }()
	return nil
}

// serveDiscovery answers with the addresses of the instances that run.
func (d *demo) serveDiscovery(address string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /instances", func(w http.ResponseWriter, r *http.Request) {
		urls, err := d.running().Peers(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(append([]string{}, urls...)); err != nil {
			d.log.Error("write the instances", "error", err)
		}
	})
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	go func() { log.Fatal((&http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}).Serve(listener)) }()
	fmt.Printf("\nservice discovery:  http://%s/instances\n", address)
	return nil
}

// running is the discovery of the demo: where the instances that run are.
func (d *demo) running() peers.Discovery {
	return peers.DiscoveryFunc(func(context.Context) ([]string, error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		var urls []string
		for _, n := range d.nodes {
			if n.running != nil {
				urls = append(urls, "http://"+n.address+"/tunables")
			}
		}
		return urls, nil
	})
}

func (d *demo) start(n *node) error {
	store, err := d.Store(Setup{Name: n.name, Instances: d.running(), Token: d.token, Logger: d.log})
	if err != nil {
		return err
	}
	name := "demo, instance " + n.name
	if d.Hub || d.APIOnly {
		name = cmp.Or(d.Name, "demo") // one page for all of them
	}
	running, err := instance.Start(instance.Options{Name: name, Desc: d.Desc, Address: n.address, Store: store, Token: d.token, APIOnly: d.Hub || d.APIOnly, Logger: d.log})
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	n.running, n.shown = running, ""
	return nil
}

func (d *demo) stop(n *node) error {
	d.mu.Lock()
	running := n.running
	n.running = nil
	d.mu.Unlock()
	return running.Stop()
}

func (d *demo) help(hubAddress string) {
	fmt.Println()
	if d.Hub {
		fmt.Printf("hub, the page:  http://%s/demo/\n", hubAddress)
	}
	for _, n := range d.nodes {
		page := "  page /tunables/"
		if d.Hub || d.APIOnly {
			page = "  API /tunables/, no page"
		}
		fmt.Printf("instance %s:  http://%s%s  (GET /config: what it sees)\n", n.name, n.address, page)
	}
	auth := ""
	if d.token != "" {
		auth = fmt.Sprintf(" -H 'Authorization: Bearer %s'", d.token)
	}
	fmt.Printf("\nchange on one:\n  curl -X PUT http://%s/tunables/values/title%s -H 'Content-Type: application/json' -d '{\"value\":\"Market\"}'\n",
		d.nodes[0].address, auth)
	last := d.nodes[len(d.nodes)-1].address
	fmt.Printf("read on another:\n  curl http://%s/config\n", last)
	fmt.Print("\ntype the number of an instance and Enter to stop it, again to start it; Ctrl+C ends\n\n")
}

// watch prints what an instance reads, each time it changes.
func (d *demo) watch() {
	for range time.Tick(100 * time.Millisecond) {
		d.mu.Lock()
		for _, n := range d.nodes {
			if n.running == nil {
				continue
			}
			b, err := json.Marshal(n.running.Live.Get())
			if err != nil {
				d.log.Error("print the config", "error", err)
				continue
			}
			if s := string(b); s != n.shown {
				n.shown = s
				fmt.Printf("%s  instance %s: %s\n", time.Now().Format("15:04:05.000"), n.name, s)
			}
		}
		d.mu.Unlock()
	}
}

func (d *demo) commands(in io.Reader) {
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		at := slices.IndexFunc(d.nodes, func(n *node) bool { return n.name == strings.TrimSpace(lines.Text()) })
		if at < 0 {
			fmt.Println("no such instance")
			continue
		}
		n := d.nodes[at]
		d.mu.Lock()
		runs := n.running != nil
		d.mu.Unlock()
		var err error
		if runs {
			err = d.stop(n)
		} else {
			err = d.start(n)
		}
		switch {
		case err != nil:
			fmt.Println(err)
		case runs:
			fmt.Printf("instance %s is stopped\n", n.name)
		default:
			fmt.Printf("instance %s is started\n", n.name)
		}
	}
	if err := lines.Err(); err != nil {
		fmt.Println(err)
	}
}
