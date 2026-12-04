package consul

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// The settings are written as YAML that a person can read and edit in Consul. It is JSON in another dress: the names of
// the keys, the sets and the types with a form of their own are those of encoding/json, and a value saved as JSON is
// read too. Durations are written as "500ms" (a number is nanoseconds).

var durationType = reflect.TypeFor[time.Duration]()

func marshalYAML(v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil { // JSON is YAML; this keeps the order of the keys
		return nil, err
	}
	block(&doc)
	if err := walk(reflect.TypeOf(v), &doc, writeDuration); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	e := yaml.NewEncoder(&out)
	e.SetIndent(2)
	if err := e.Encode(&doc); err != nil {
		return nil, err
	}
	if err := e.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func unmarshalYAML(data []byte, dst any) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if doc.Kind == 0 {
		return nil // nothing but comments
	}
	if err := walk(reflect.TypeOf(dst), &doc, readTyped); err != nil {
		return err
	}
	value, err := plain(&doc, 0)
	if err != nil {
		return err
	}
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

// block drops the style the JSON had: one key a line, quotes only where needed.
func block(n *yaml.Node) {
	n.Style = 0
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" && strings.Contains(n.Value, "\n") {
		n.Style = yaml.LiteralStyle
	}
	for _, c := range n.Content {
		block(c)
	}
}

func writeDuration(t reflect.Type, n *yaml.Node) error {
	if t == durationType && n.Tag == "!!int" {
		ns, err := strconv.ParseInt(n.Value, 10, 64)
		if err != nil {
			return err
		}
		n.Tag, n.Value = "!!str", time.Duration(ns).String()
	}
	return nil
}

// readTyped helps what a person wrote: a duration as text, and a string that looks like something else.
func readTyped(t reflect.Type, n *yaml.Node) error {
	switch {
	case t == durationType && n.Tag == "!!str":
		d, err := time.ParseDuration(n.Value)
		if err != nil {
			return fmt.Errorf("line %d: %w", n.Line, err)
		}
		n.Tag, n.Value = "!!int", strconv.FormatInt(int64(d), 10)
	case t.Kind() == reflect.String && n.Tag != "!!null":
		n.Tag = "!!str"
	}
	return nil
}

var (
	jsonMarshaler = reflect.TypeFor[json.Marshaler]()
	textMarshaler = reflect.TypeFor[encoding.TextMarshaler]()
)

// walk goes through the document along the type it is of, and calls scalar for every plain value.
func walk(t reflect.Type, n *yaml.Node, scalar func(reflect.Type, *yaml.Node) error) error {
	if n.Kind == yaml.DocumentNode {
		return walk(t, n.Content[0], scalar)
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	custom := t.Implements(jsonMarshaler) || reflect.PointerTo(t).Implements(jsonMarshaler) ||
		t.Implements(textMarshaler) || reflect.PointerTo(t).Implements(textMarshaler)
	switch n.Kind {
	case yaml.ScalarNode:
		if custom {
			return nil
		}
		return scalar(t, n)
	case yaml.SequenceNode:
		var elem reflect.Type
		switch {
		case t.Kind() == reflect.Slice || t.Kind() == reflect.Array:
			elem = t.Elem()
		case t.Kind() == reflect.Map: // a Set is written as a list of its keys
			elem = t.Key()
		default:
			return nil
		}
		for _, c := range n.Content {
			if err := walk(elem, c, scalar); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		if custom {
			return nil
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			var inner reflect.Type
			switch t.Kind() {
			case reflect.Map:
				inner = t.Elem()
			case reflect.Struct:
				inner = field(t, n.Content[i].Value)
			}
			if inner == nil {
				continue
			}
			if err := walk(inner, n.Content[i+1], scalar); err != nil {
				return err
			}
		}
	}
	return nil
}

// field is the type of what encoding/json keeps under the name; nil when there is none.
func field(t reflect.Type, name string) reflect.Type {
	for _, f := range reflect.VisibleFields(t) {
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || tag == "-" || f.Anonymous && tag == "" {
			continue
		}
		if tag == "" {
			tag = f.Name
		}
		if tag == name {
			return f.Type
		}
	}
	return nil
}

// plain is the document as encoding/json would write it. A date stays the text it was.
func plain(n *yaml.Node, depth int) (any, error) {
	if depth > 100 {
		return nil, errors.New("the document nests too deep")
	}
	switch n.Kind {
	case yaml.DocumentNode:
		return plain(n.Content[0], depth+1)
	case yaml.AliasNode:
		return plain(n.Alias, depth+1)
	case yaml.SequenceNode:
		out := []any{}
		for _, c := range n.Content {
			v, err := plain(c, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.MappingNode:
		out := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			v, err := plain(n.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			out[n.Content[i].Value] = v
		}
		return out, nil
	}
	switch n.Tag {
	case "!!null":
		return nil, nil
	case "!!bool", "!!int", "!!float":
		var v any
		if err := n.Decode(&v); err != nil {
			return nil, fmt.Errorf("line %d: %w", n.Line, err)
		}
		return v, nil
	}
	return n.Value, nil
}
