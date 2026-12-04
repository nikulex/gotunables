// One instance of an app that keeps its settings in the KV store of Consul and registers itself as a service there, so
// that a hub or tuneboard finds it. Every instance is started by hand: see README.md.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	tunables "github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/hub"
	discovery "github.com/nikulex/gotunables/peers/consul"
	"github.com/nikulex/gotunables/store/consul"
	"github.com/nikulex/gotunables/webui"
)

const service = "shop"

type Config struct {
	Title    string `json:"title" tune:"default:Shop"`
	MaxItems int    `json:"max_items" tune:"name:Max items; default:10; min:1; max:100; ui:slider"`
	Open     bool   `json:"open" tune:"default:true"`
}

func main() {
	address := flag.String("addr", "127.0.0.1:6821", "address of this instance")
	consulAddress := flag.String("consul", "http://127.0.0.1:8500", "address of Consul")
	useHub := flag.Bool("hub", false, "start the hub instead of an instance: one page for the instances Consul knows, on 127.0.0.1:6820")
	flag.Parse()
	token := os.Getenv("TUNEBOARD_TOKEN") // of the settings API; may be empty

	if *useHub {
		h, err := hub.New([]hub.App{{Name: service, Instances: discovery.Discovery(*consulAddress, service), Token: token}}, hub.WithPage(webui.HTML), hub.WithToken(token))
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("hub: http://127.0.0.1:6820/%s/", service)
		log.Fatal(http.ListenAndServe("127.0.0.1:6820", h))
	}

	t, err := tunables.New(Config{},
		tunables.WithName("Shop"),
		tunables.WithPage(webui.HTML),
		tunables.WithDescription("Settings and instances in Consul"),
		tunables.WithStore(consul.New(*consulAddress, service+"/settings")),
		tunables.WithToken(token),
	)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", *address)
	if err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal(http.Serve(listener, t.Handler())) }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	id, err := register(ctx, *consulAddress, *address)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("instance: http://%s/  registered in Consul as %s", *address, id)

	// the instance says that it is alive; Consul stops giving it out when it no longer does
	alive := time.NewTicker(3 * time.Second)
	defer alive.Stop()
	for {
		if err := ask(ctx, *consulAddress+"/v1/agent/check/pass/service:"+id, nil); err != nil && ctx.Err() == nil {
			log.Print(err)
		}
		select {
		case <-alive.C:
		case <-ctx.Done():
			end, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := ask(end, *consulAddress+"/v1/agent/service/deregister/"+id, nil); err != nil {
				log.Print(err)
			}
			t.Close()
			return
		}
	}
}

// register adds the instance to the service, with a check it has to keep passing.
func register(ctx context.Context, consulAddress, address string) (id string, err error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return "", err
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return "", err
	}
	id = service + "-" + strings.ReplaceAll(address, ":", "-")
	return id, ask(ctx, consulAddress+"/v1/agent/service/register", map[string]any{
		"ID": id, "Name": service, "Address": host, "Port": port,
		"Check": map[string]any{"TTL": "10s", "DeregisterCriticalServiceAfter": "1m"},
	})
}

// ask sends a PUT to the agent of Consul.
func ask(ctx context.Context, url string, body any) (err error) {
	var b []byte
	if body != nil {
		if b, err = json.Marshal(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		answer, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		return fmt.Errorf("Consul answers %s: %s", res.Status, answer)
	}
	return nil
}
