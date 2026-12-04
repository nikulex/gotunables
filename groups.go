package tunables

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"
)

const (
	maxGroups     = 50
	maxGroupName  = 100
	groupIDLength = 32
)

var groupIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

const (
	groupID        = 0
	groupName      = 1
	groupPercent   = 2
	groupRandom    = 3
	groupTargeting = 4
)

type featureRef struct {
	key    string
	index  []int
	public bool
}

type groupSet struct {
	key     string
	feature string
	index   []int
	typ     reflect.Type
	targets reflect.Type
	fields  []*field
	groups  []*group
	def     reflect.Value
}

func newGroupSet(key, feature string, index []int, typ, targeting reflect.Type) (*groupSet, error) {
	if targeting.Kind() != reflect.Struct {
		return nil, fmt.Errorf("tunables: field %s: the targeting of the groups must be a struct, got %s", key, targeting)
	}
	w, err := walkAll(targeting, reflect.New(targeting).Elem())
	if err != nil {
		return nil, fmt.Errorf("tunables: field %s: %w", key, err)
	}
	if len(w.groupSets) > 0 || len(w.features) > 0 {
		return nil, fmt.Errorf("tunables: field %s: a targeting has no features in it", key)
	}
	return &groupSet{key: key, feature: feature, index: index, typ: typ, targets: targeting, fields: w.fields, groups: w.groups}, nil
}

func newGroupID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "g" + hex.EncodeToString([]byte(fmt.Sprint(len(b))))
	}
	return "g" + hex.EncodeToString(b[:])
}

func (gs *groupSet) parse(c *core, raw json.RawMessage) (reflect.Value, error) {
	sl := reflect.New(gs.typ)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(sl.Interface()); err != nil {
		return reflect.Value{}, &valueError{key: gs.key, reason: "groups must be a list of {id, name, percent, random, targeting}: " + err.Error()}
	}
	out := sl.Elem()
	if out.IsNil() {
		out = reflect.MakeSlice(gs.typ, 0, 0)
	}
	if err := gs.check(c, out, true); err != nil {
		return reflect.Value{}, err
	}
	return out, nil
}

func (gs *groupSet) check(c *core, sl reflect.Value, strict bool) error {
	bad := func(format string, args ...any) error {
		return &valueError{key: gs.key, reason: fmt.Sprintf(format, args...)}
	}
	if sl.Len() > maxGroups {
		return bad("at most %d groups, got %d", maxGroups, sl.Len())
	}
	seen := map[string]bool{}
	named := map[string]bool{}
	for i := 0; i < sl.Len(); i++ {
		g := sl.Index(i).Field(groupName)
		name := strings.TrimSpace(g.String())
		g.SetString(name)
		if name != "" {
			named[name] = true
		}
	}
	for i := 0; i < sl.Len(); i++ {
		g := sl.Index(i)
		id := g.Field(groupID).String()
		spare := func() string {
			if strict {
				return newGroupID()
			}
			n := i + 1
			for seen["g"+strconv.Itoa(n)] {
				n++
			}
			return "g" + strconv.Itoa(n)
		}
		switch {
		case id == "":
			id = spare()
		case !groupIDPattern.MatchString(id):
			if strict {
				return bad("group %d: the id must be letters, digits, '-' or '_', at most %d characters", i+1, groupIDLength)
			}
			id = spare()
		}
		for seen[id] {
			if strict && g.Field(groupID).String() == id {
				return bad("group %d: the id %q is there twice", i+1, id)
			}
			id = spare()
		}
		seen[id] = true
		g.Field(groupID).SetString(id)
		name := g.Field(groupName).String()
		if utf8.RuneCountInString(name) > maxGroupName {
			if strict {
				return bad("group %d: the name is at most %d characters", i+1, maxGroupName)
			}
			g.Field(groupName).SetString(string([]rune(name)[:maxGroupName]))
		}
		if g.Field(groupName).String() == "" {
			n := i + 1
			for named[groupLetters(n)] {
				n++
			}
			g.Field(groupName).SetString(groupLetters(n))
			named[g.Field(groupName).String()] = true
		}
		if pv := g.Field(groupPercent); !pv.IsNil() {
			switch p := int(pv.Elem().Int()); {
			case p < 0 || p > 100:
				if strict {
					return bad("group %d: the percent is from 0 to 100", i+1)
				}
				pv.Set(reflect.Zero(pv.Type()))
			case p == 100:
				pv.Set(reflect.Zero(pv.Type()))
			}
		}
		label := g.Field(groupName).String()
		for _, f := range gs.fields {
			fv := g.Field(groupTargeting).FieldByIndex(f.index)
			v := f.read(fv)
			err := f.check(v)
			if err == nil && strict {
				full := *f
				full.key = gs.key + "." + id + "." + f.key
				if verr := c.verify(&full, v); verr != nil {
					err = verr
					if ve, ok := verr.(*valueError); ok {
						err = fmt.Errorf("%s", ve.reason)
					}
				}
			}
			if err != nil {
				if strict {
					return bad("%s, %s: %v", label, f.key, err)
				}
				c.opts.log.Warn("tunables: saved value is invalid, using the default", "key", gs.key+"."+id+"."+f.key, "error", err)
				f.write(fv, f.def)
			}
		}
	}
	return nil
}

func (gs *groupSet) clone(sl reflect.Value) reflect.Value {
	if sl.IsNil() {
		return sl
	}
	out := reflect.MakeSlice(gs.typ, sl.Len(), sl.Len())
	reflect.Copy(out, sl)
	return out
}

func (c *core) bind(cfg reflect.Value) {
	if c.opts.observer == nil {
		return
	}
	for _, ref := range c.features {
		fv := cfg.Elem().FieldByIndex(ref.index)
		mf := fv.FieldByName("meta")
		if !mf.IsValid() || !mf.CanAddr() {
			continue
		}
		*(**featureMeta)(unsafe.Pointer(mf.UnsafeAddr())) = &featureMeta{key: ref.key, observe: c.opts.observer}
	}
}

type groupItemDTO struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Percent *int           `json:"percent"`
	Random  bool           `json:"random"`
	Values  map[string]any `json:"values"`
}

type groupSetDTO struct {
	Key     string         `json:"key"`
	Feature string         `json:"feature"`
	Max     int            `json:"max"`
	Fields  []fieldDTO     `json:"fields"`
	Groups  []groupDTO     `json:"groups"`
	Items   []groupItemDTO `json:"items"`
	Rev     string         `json:"rev,omitempty"`
}

func (c *core) groupSetDTO(gs *groupSet, s *snapshot) groupSetDTO {
	d := groupSetDTO{Key: gs.key, Feature: gs.feature, Max: maxGroups, Fields: []fieldDTO{}, Groups: []groupDTO{}, Items: []groupItemDTO{}}
	for _, f := range gs.fields {
		d.Fields = append(d.Fields, c.dtoOf(f, f.def))
	}
	for _, g := range gs.groups {
		d.Groups = append(d.Groups, groupDTO{Key: g.key, Name: g.name, Desc: g.desc, Rule: g.rule, Collapsed: g.collapsed, Section: g.section})
	}
	sl := s.cfg.Elem().FieldByIndex(gs.index)
	for i := 0; i < sl.Len(); i++ {
		g := sl.Index(i)
		item := groupItemDTO{ID: g.Field(groupID).String(), Name: g.Field(groupName).String(), Random: g.Field(groupRandom).Bool(), Values: map[string]any{}}
		if pv := g.Field(groupPercent); !pv.IsNil() {
			p := int(pv.Elem().Int())
			item.Percent = &p
		}
		for _, f := range gs.fields {
			item.Values[f.key] = jsonValue(f.read(g.Field(groupTargeting).FieldByIndex(f.index)))
		}
		d.Items = append(d.Items, item)
	}
	d.Rev = c.revOf(d.Items)
	return d
}

func groupLetters(n int) string {
	var letters []byte
	for ; n > 0; n = (n - 1) / 26 {
		letters = append([]byte{byte('A' + (n-1)%26)}, letters...)
	}
	return "Group " + string(letters)
}
