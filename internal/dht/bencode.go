// Package dht samples public BitTorrent v1 metadata. It never announces,
// accepts inbound peer connections, requests content pieces or uploads data.
package dht

import (
	"bytes"
	"errors"
	"sort"
	"strconv"
)

type dict map[string]any

var errEncoding = errors.New("invalid bencode")

// Binary strings are strings even when not UTF-8 (node IDs, hashes, compact peers).
// The returned tail is used only for BEP 9's raw block after a dictionary.
func decode(b []byte) (dict, []byte, error) {
	d := decoder{b: b, left: 100000}
	v, err := d.read(0)
	m, ok := v.(dict)
	if err != nil || !ok {
		return nil, nil, errEncoding
	}
	return m, d.b, nil
}

type decoder struct {
	b    []byte
	left int
}

func (d *decoder) read(depth int) (any, error) {
	d.left--
	if depth > 24 || d.left < 0 || len(d.b) == 0 {
		return nil, errEncoding
	}
	t := d.b[0]
	switch t {
	case 'l', 'd':
		d.b = d.b[1:]
		var list []any
		var m dict
		if t == 'd' {
			m = make(dict)
		}
		for len(d.b) > 0 && d.b[0] != 'e' {
			v, err := d.read(depth + 1)
			if err != nil {
				return nil, err
			}
			if t == 'l' {
				list = append(list, v)
				continue
			}
			k, ok := v.(string)
			if !ok {
				return nil, errEncoding
			}
			if _, dup := m[k]; dup {
				return nil, errEncoding
			}
			m[k], err = d.read(depth + 1)
			if err != nil {
				return nil, err
			}
		}
		if len(d.b) == 0 {
			return nil, errEncoding
		}
		d.b = d.b[1:]
		if t == 'd' {
			return m, nil
		}
		return list, nil
	case 'i':
		end := bytes.IndexByte(d.b[:min(22, len(d.b))], 'e')
		if end < 2 {
			return nil, errEncoding
		}
		s := string(d.b[1:end])
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || strconv.FormatInt(n, 10) != s {
			return nil, errEncoding
		}
		d.b = d.b[end+1:]
		return n, nil
	default:
		end := bytes.IndexByte(d.b[:min(10, len(d.b))], ':')
		if end < 1 {
			return nil, errEncoding
		}
		s := string(d.b[:end])
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n > len(d.b)-end-1 || strconv.Itoa(n) != s {
			return nil, errEncoding
		}
		v := string(d.b[end+1 : end+1+n])
		d.b = d.b[end+1+n:]
		return v, nil
	}
}

func encode(v any) []byte {
	var b bytes.Buffer
	var write func(any)
	write = func(val any) {
		switch x := val.(type) {
		case dict:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			b.WriteByte('d')
			for _, k := range keys {
				write(k)
				write(x[k])
			}
			b.WriteByte('e')
		case []any:
			b.WriteByte('l')
			for _, a := range x {
				write(a)
			}
			b.WriteByte('e')
		case string:
			b.WriteString(strconv.Itoa(len(x)) + ":")
			b.WriteString(x)
		case int:
			b.WriteString("i" + strconv.Itoa(x) + "e")
		default:
			panic("unsupported local bencode type")
		}
	}
	write(v)
	return b.Bytes()
}
