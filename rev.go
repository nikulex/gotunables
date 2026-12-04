package tunables

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
)

func (c *core) revOf(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		c.opts.log.Warn("tunables: revision of a value", "error", err)
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func (c *core) expect(cfg reflect.Value, key, rev string) error {
	if rev == "" {
		return nil
	}
	s := &snapshot{cfg: cfg}
	var now string
	if gs, ok := c.groupByKey[key]; ok {
		now = c.groupSetDTO(gs, s).Rev
	} else {
		now = c.dto(c.byKey[key], s).Rev
	}
	if now != rev {
		return ErrChanged
	}
	return nil
}
