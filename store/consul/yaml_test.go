package consul

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	tunables "github.com/nikulex/gotunables"
)

type target struct {
	User tunables.Rule[uint] `json:"user"`
}

type yamlConfig struct {
	Title    string                      `json:"title"`
	Tricky   []string                    `json:"tricky"`
	MaxItems int                         `json:"max_items"`
	Big      uint64                      `json:"big"`
	Ratio    float64                     `json:"ratio"`
	Wait     time.Duration               `json:"wait"`
	Waits    []time.Duration             `json:"waits"`
	Backoffs tunables.Set[time.Duration] `json:"backoffs"`
	Admins   tunables.Set[int64]         `json:"admins"`
	None     *int                        `json:"none"`
	Checkout tunables.Feature[target]    `json:"checkout"`
}

func TestYAMLIsReadableAndReadBack(t *testing.T) {
	in := yamlConfig{
		Title: "Рынок: ✓\nsecond line", Tricky: []string{"true", "123", "null", "2020-01-02", "", " spaced ", "# no comment", "1h"},
		MaxItems: 10, Big: math.MaxUint64, Ratio: 0.25, Wait: 500 * time.Millisecond, Waits: []time.Duration{time.Second, 90 * time.Second},
		Backoffs: tunables.NewSet(time.Minute), Admins: tunables.NewSet[int64](205, 101),
		Checkout: tunables.Feature[target]{Enabled: true, Groups: []tunables.Group[target]{{ID: "g", Targeting: target{User: tunables.Rule[uint]{Include: tunables.NewSet[uint](7)}}}}},
	}
	b, err := marshalYAML(&in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"max_items: 10\n", "wait: 500ms\n", "- 1m30s\n", "admins:\n  - 101\n  - 205\n", "title: |-\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %q in:\n%s", want, b)
		}
	}
	var out yamlConfig
	if err := unmarshalYAML(b, &out); err != nil {
		t.Fatalf("%v:\n%s", err, b)
	}
	want, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) || !reflect.DeepEqual(out.Tricky, in.Tricky) {
		t.Errorf("read back:\n%s\nwant:\n%s\nfrom:\n%s", got, want, b)
	}
}

func TestYAMLReadsJSONAndWhatAPersonWrites(t *testing.T) {
	for name, text := range map[string]string{
		"JSON, as saved before": `{"title":"123","wait":500000000,"admins":[1]}`,
		"by hand":               "# the shop\ntitle: 123\nwait: 500ms\nadmins: [1]\n",
	} {
		var out yamlConfig
		if err := unmarshalYAML([]byte(text), &out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if out.Title != "123" || out.Wait != 500*time.Millisecond || !out.Admins.Has(1) {
			t.Errorf("%s: %+v", name, out)
		}
	}
	if err := unmarshalYAML([]byte("wait: soon"), new(yamlConfig)); err == nil {
		t.Error("a duration that is none must be an error")
	}
}
