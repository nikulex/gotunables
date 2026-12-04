package tunables

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
)

// revOf is the revision of a setting: a short hash of its value as it goes over the wire. A write that names the
// revision it was made over is refused when the setting has another one by then.
func (c *core) revOf(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		c.opts.log.Warn("tunables: revision of a value", "error", err)
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// expect fails with ErrChanged when the setting of cfg does not have the revision rev; an empty rev expects nothing.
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
