package main

import (
	"encoding/json"
	"log"
	"net/http"
	"net/netip"
	"os"

	tunables "github.com/nikulex/gotunables"
	"github.com/nikulex/gotunables/httptargeting"
	"github.com/nikulex/gotunables/httptargeting/geo/iso"
	"github.com/nikulex/gotunables/httptargeting/geo/mmdb"
	"github.com/nikulex/gotunables/webui"
)

type MyTargeting struct {
	httptargeting.Targeting
	Provider tunables.Rule[string] `json:"provider" tune:"name:Account provider; enum:google,telegram,email"`
}

type MyInfo struct {
	httptargeting.Info
	Provider string
}

type Config struct {
	Features struct {
		NewCheckout tunables.Feature[httptargeting.Targeting] `json:"new_checkout" tune:"name:New checkout; desc:The base targeting of a web request"`
		Beta        tunables.Feature[MyTargeting]             `json:"beta" tune:"name:Beta; desc:The same, and the account provider (embedded)"`
	} `json:"features" tune:"name:Features"`
}

func main() {
	sources, geo := iso.Sources(), httptargeting.GeoLocator(httptargeting.GeoFunc(func(ip netip.Addr) httptargeting.Geo {
		if ip.IsLoopback() {
			return httptargeting.Geo{Country: "RS", Region: "Vojvodina", City: "Novi Sad"}
		}
		return httptargeting.Geo{}
	}))
	if path := os.Getenv("MMDB"); path != "" {
		db, err := mmdb.Open(path)
		if err != nil {
			log.Fatal(err)
		}
		defer db.Close()
		sources, geo = db.Sources(), db
	}

	t, err := tunables.New(Config{}, append([]tunables.Option{tunables.WithName("httptargeting demo"), tunables.WithPage(webui.HTML), tunables.WithDescription("Features that are on for some requests and off for others.")}, sources...)...)
	if err != nil {
		log.Fatal(err)
	}

	base, err := tunables.NewMatcher[httptargeting.Targeting, httptargeting.Info]()
	if err != nil {
		log.Fatal(err)
	}
	beta, err := tunables.NewMatcher[MyTargeting, MyInfo]()
	if err != nil {
		log.Fatal(err)
	}

	web := httptargeting.NewParser(httptargeting.WithGeo(geo))

	mux := http.NewServeMux()
	mux.Handle("/", t.Handler())
	mux.HandleFunc("GET /try", func(w http.ResponseWriter, r *http.Request) {
		info := web.Parse(r)
		mine := MyInfo{Info: info, Provider: r.URL.Query().Get("provider")}
		f := t.Get().Features
		w.Header().Set("Content-Type", "application/json")
		err := json.NewEncoder(w).Encode(map[string]any{
			"info":         mine,
			"new_checkout": base.IsEnabled(&f.NewCheckout, &info),
			"beta":         beta.IsEnabled(&f.Beta, &mine),
		})
		if err != nil {
			log.Println("try:", err)
		}
	})
	log.Println("settings UI: http://127.0.0.1:6767/#/features")
	log.Fatal(http.ListenAndServe("127.0.0.1:6767", mux))
}
