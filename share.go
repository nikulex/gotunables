package tunables

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"unsafe"
)

func murmur32[B ~string | ~[]byte](data B, seed uint32) uint32 {
	const c1, c2 = 0xcc9e2d51, 0x1b873593
	h := seed
	n := len(data)
	for i := 0; i+4 <= n; i += 4 {
		k := uint32(data[i]) | uint32(data[i+1])<<8 | uint32(data[i+2])<<16 | uint32(data[i+3])<<24
		k *= c1
		k = k<<15 | k>>17
		k *= c2
		h ^= k
		h = h<<13 | h>>19
		h = h*5 + 0xe6546b64
	}
	var k uint32
	tail := n &^ 3
	switch n & 3 {
	case 3:
		k ^= uint32(data[tail+2]) << 16
		fallthrough
	case 2:
		k ^= uint32(data[tail+1]) << 8
		fallthrough
	case 1:
		k ^= uint32(data[tail])
		k *= c1
		k = k<<15 | k>>17
		k *= c2
		h ^= k
	}
	h ^= uint32(n)
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return h
}

func hashUint(n uint64, seed uint32) uint32 {
	b := [8]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24), byte(n >> 32), byte(n >> 40), byte(n >> 48), byte(n >> 56)}
	return murmur32(b[:], seed)
}

func seedOf(feature, group string) uint32 {
	return murmur32(group, murmur32(feature, 0))
}

type keyHash func(info unsafe.Pointer, seed uint32) (uint32, bool)

func keyHashOf(t reflect.Type, off uintptr) keyHash {
	switch t.Kind() {
	case reflect.String:
		return func(ip unsafe.Pointer, seed uint32) (uint32, bool) {
			s := *(*string)(unsafe.Add(ip, off))
			return murmur32(s, seed), s != ""
		}
	case reflect.Int, reflect.Int64, reflect.Uint, reflect.Uint64:
		return func(ip unsafe.Pointer, seed uint32) (uint32, bool) {
			n := *(*uint64)(unsafe.Add(ip, off))
			return hashUint(n, seed), n != 0
		}
	case reflect.Int32, reflect.Uint32:
		return func(ip unsafe.Pointer, seed uint32) (uint32, bool) {
			n := *(*uint32)(unsafe.Add(ip, off))
			return hashUint(uint64(n), seed), n != 0
		}
	}
	return nil
}

func validKeyType(t reflect.Type) bool { return keyHashOf(t, 0) != nil }

func keyHashOfValue(v reflect.Value, seed uint32) (uint32, bool) {
	switch v.Kind() {
	case reflect.String:
		return murmur32(v.String(), seed), v.String() != ""
	case reflect.Int, reflect.Int64, reflect.Int32:
		n := v.Int()
		if v.Kind() == reflect.Int32 {
			return hashUint(uint64(uint32(n)), seed), n != 0
		}
		return hashUint(uint64(n), seed), n != 0
	case reflect.Uint, reflect.Uint64, reflect.Uint32:
		return hashUint(v.Uint(), seed), v.Uint() != 0
	}
	return 0, false
}

func (g *Group[T]) inShare(feature string, key func(seed uint32) (uint32, bool)) bool {
	if g.Percent == nil || *g.Percent >= 100 {
		return true
	}
	if *g.Percent <= 0 {
		return false
	}
	if !g.Random && key != nil {
		if h, ok := key(seedOf(feature, g.ID)); ok {
			return int(h%100) < *g.Percent
		}
	}
	return rand.IntN(100) < *g.Percent
}

func infoKeysOf(t reflect.Type) []infoField {
	var out []infoField
	var walk func(t reflect.Type, path []int)
	walk = func(t reflect.Type, path []int) {
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			idx := append(append([]int{}, path...), i)
			if sf.Anonymous {
				et := sf.Type
				for et.Kind() == reflect.Pointer {
					et = et.Elem()
				}
				if et.Kind() == reflect.Struct {
					walk(et, idx)
					continue
				}
			}
			if sf.IsExported() && sf.Tag.Get("target") == "key" {
				out = append(out, infoField{field: sf, index: idx})
			}
		}
	}
	walk(t, nil)
	return out
}

func compileKey(it reflect.Type) (key keyHash, ok bool, err error) {
	keys := infoKeysOf(it)
	if len(keys) == 0 {
		return nil, true, nil
	}
	if len(keys) > 1 || !validKeyType(keys[0].field.Type) {
		return nil, false, fmt.Errorf("the key must be one field, a text or a whole number")
	}
	off, err := offsetOf(it, keys[0].index)
	if err != nil {
		return nil, false, nil
	}
	return keyHashOf(keys[0].field.Type, off), true, nil
}

func infoKeyValue(info any) (reflect.Value, bool) {
	iv := reflect.ValueOf(info)
	for iv.IsValid() && (iv.Kind() == reflect.Pointer || iv.Kind() == reflect.Interface) {
		if iv.IsNil() {
			return reflect.Value{}, false
		}
		iv = iv.Elem()
	}
	if !iv.IsValid() || iv.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	keys := infoKeysOf(iv.Type())
	if len(keys) != 1 {
		return reflect.Value{}, false
	}
	v, err := iv.FieldByIndexErr(keys[0].index)
	return v, err == nil
}
