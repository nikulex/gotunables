package tunables

import (
	"context"
	"sync"
	"time"
)

const preloadTimeout = 2 * time.Second

func (c *core) itemsPayload(s *snapshot) map[string][]sourceItem {
	ids := map[string][]any{}
	seen := map[string]map[any]bool{}
	add := func(f *field, v any) {
		src := c.sources[f.source]
		if f.source == "" || src == nil || v == nil {
			return
		}
		vals, ok := v.([]any)
		if !ok {
			vals = []any{v}
		}
		if seen[f.source] == nil {
			seen[f.source] = map[any]bool{}
		}
		for _, x := range vals {
			if !seen[f.source][x] && len(ids[f.source]) < sourceMaxItemIDs {
				seen[f.source][x] = true
				ids[f.source] = append(ids[f.source], x)
			}
		}
	}
	cfg := s.cfg.Elem()
	for _, f := range c.fields {
		add(f, f.read(cfg.FieldByIndex(f.index)))
	}
	for _, gs := range c.groupSets {
		sl := cfg.FieldByIndex(gs.index)
		for i := 0; i < sl.Len(); i++ {
			for _, f := range gs.fields {
				add(f, f.read(sl.Index(i).Field(groupTargeting).FieldByIndex(f.index)))
			}
		}
	}
	out := map[string][]sourceItem{}
	if len(ids) == 0 {
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), preloadTimeout)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for name, list := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			src := c.sources[name]
			items, err := src.get(ctx, src.ids(list))
			if err != nil {
				c.opts.log.Warn("tunables: preload the entries of a source", "source", name, "error", err)
				return
			}
			mu.Lock()
			out[name] = cut(items, len(list))
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}
