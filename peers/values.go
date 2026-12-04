package peers

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
)

type entry struct {
	Value json.RawMessage `json:"value"`
	At    int64           `json:"at"`
	Node  string          `json:"node"`
}

func (e entry) after(o entry) bool { return e.At > o.At || (e.At == o.At && e.Node > o.Node) }

type entries map[string]entry

var marshaler = reflect.TypeFor[json.Marshaler]()

func walk(v reflect.Value, prefix string, fn func(path string, v reflect.Value) error) error {
	t := v.Type()
	for i := range t.NumField() {
		sf := t.Field(i)
		tag := sf.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		inner := sf.Type.Kind() == reflect.Struct && !reflect.PointerTo(sf.Type).Implements(marshaler)
		if tag == "-" || (!sf.IsExported() && !(sf.Anonymous && inner)) {
			continue
		}
		path := prefix
		if name != "" || !sf.Anonymous || !inner {
			if name == "" {
				name = sf.Name
			}
			path = prefix + name
			if inner {
				path += "/"
			}
		}
		var err error
		if inner {
			err = walk(v.Field(i), path, fn)
		} else {
			err = fn(path, v.Field(i))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func settings(ptr any) (reflect.Value, error) {
	v := reflect.ValueOf(ptr)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return reflect.Value{}, errors.New("peers: the settings must be a pointer to a struct")
	}
	return v.Elem(), nil
}

func (es entries) apply(dst any, log *slog.Logger) error {
	v, err := settings(dst)
	if err != nil {
		return err
	}
	return walk(v, "", func(path string, f reflect.Value) error {
		e, ok := es[path]
		if !ok {
			return nil
		}
		next := reflect.New(f.Type())
		if err := json.Unmarshal(e.Value, next.Interface()); err != nil {
			log.Warn("peers: a value does not fit the setting, using the default", "key", path, "error", err)
			return nil
		}
		f.Set(next.Elem())
		return nil
	})
}

func encode(src any) (map[string]json.RawMessage, error) {
	v, err := settings(src)
	if err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	err = walk(v, "", func(path string, f reflect.Value) error {
		b, err := json.Marshal(f.Interface())
		out[path] = b
		return err
	})
	return out, err
}

func same(a, b json.RawMessage) bool { return bytes.Equal(a, b) }
