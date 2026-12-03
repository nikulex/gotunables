// Package instance is the test instance of the demos with several instances: a small app that keeps its settings
// in a shared Store, serves them on an address of its own and tells what it reads. It is how a program with several
// instances is wired.
package instance

import (
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"net"
	"net/http"
	"time"

	tunables "github.com/nikulex/gotunables"
)

// Config is the settings of the app.
type Config struct {
	Title    string               `json:"title" tune:"default:Shop"`
	MaxItems int                  `json:"max_items" tune:"name:Max items; default:10; min:1; max:100; ui:slider"`
	Open     bool                 `json:"open" tune:"default:true"`
	Days     tunables.Set[string] `json:"days" tune:"enum:mon,tue,wed,thu,fri,sat,sun; default:mon,fri"`
	Checkout tunables.Feature[struct {
		Country tunables.Rule[string] `json:"country" tune:"name:Country"`
	}] `json:"checkout" tune:"name:New checkout"`
}

// Options is what an instance is started with.
type Options struct {
	Name    string // shown on its page
	Desc    string // under the name, may be empty
	Address string // it listens on
	Store   tunables.Store
	Token   string // of its API, may be empty
	APIOnly bool   // no page here: it is on a hub
	Logger  *slog.Logger
}

// Instance is a running one.
type Instance struct {
	Live   *tunables.Tunables[Config]
	server *http.Server
}

// Start serves the settings under /tunables/, where the other instances reach them, and what the app reads at
// GET /config.
func Start(o Options) (*Instance, error) {
	live, err := tunables.New(Config{}, tunables.WithName(o.Name), tunables.WithDescription(o.Desc), tunables.WithStore(o.Store),
		tunables.WithToken(o.Token), tunables.WithLogger(o.Logger))
	if err != nil {
		return nil, err
	}
	settings := live.Handler()
	if o.APIOnly {
		settings = live.API()
	}
	mux := http.NewServeMux()
	mux.Handle("/tunables/", http.StripPrefix("/tunables", settings))
	mux.HandleFunc("GET /config", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(live.Get()); err != nil {
			o.Logger.Error("write the config", "error", err)
		}
	})
	listener, err := net.Listen("tcp", o.Address)
	if err != nil {
		live.Close()
		return nil, err
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
		}
	}()
	return &Instance{Live: live, server: server}, nil
}

// Stop shuts the instance down.
func (i *Instance) Stop() error {
	err := i.server.Close()
	i.Live.Close()
	return err
}
