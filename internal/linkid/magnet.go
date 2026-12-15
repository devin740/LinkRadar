package linkid

import (
	"encoding/base32"
	"encoding/hex"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// MagnetInfo is the parsed form of a magnet URI.
//
// Supported identities:
//   - BitTorrent v1 "urn:btih:" in 40-char hex or 32-char base32 form, normalised to lowercase hex.
//   - BitTorrent v2 "urn:btmh:" (multihash, sha2-256 "1220" prefix), kept as lowercase hex and
//     reported as v2. A v2-only magnet is NOT treated as a v1 infohash.
//
// Hybrid magnets carrying both are identified by their v1 infohash (that is what DHT
// indexers key on); the v2 hash is preserved in BTMH.
type MagnetInfo struct {
	BTIH        string   `json:"btih,omitempty"` // 40 lowercase hex
	BTMH        string   `json:"btmh,omitempty"` // lowercase hex multihash
	DisplayName string   `json:"dn,omitempty"`
	Trackers    []string `json:"tr,omitempty"`
	ExactLength int64    `json:"xl,omitempty"`
	Version     string   `json:"version"` // "v1", "v2", "hybrid"
}

var ErrNotMagnet = errors.New("not a magnet uri")

// ParseMagnet parses a magnet URI. It never performs network access.
func ParseMagnet(raw string) (MagnetInfo, error) {
	var mi MagnetInfo
	s := strings.TrimSpace(raw)
	if len(s) < 8 || !strings.EqualFold(s[:8], "magnet:?") {
		return mi, ErrNotMagnet
	}
	q, err := url.ParseQuery(s[8:])
	if err != nil {
		// Some magnets carry unescaped characters in dn; fall back to a lenient split.
		q = lenientQuery(s[8:])
	}
	keys := make([]string, 0, len(q))
	for key := range q {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		vals := q[key]
		k := strings.ToLower(key)
		// xt, xt.1, xt.2 ...
		if k == "xt" || strings.HasPrefix(k, "xt.") {
			for _, v := range vals {
				var part MagnetInfo
				parseXT(v, &part)
				if part.BTIH != "" {
					if mi.BTIH != "" && mi.BTIH != part.BTIH {
						return MagnetInfo{}, errors.New("ambiguous btih")
					}
					mi.BTIH = part.BTIH
				}
				if part.BTMH != "" {
					if mi.BTMH != "" && mi.BTMH != part.BTMH {
						return MagnetInfo{}, errors.New("ambiguous btmh")
					}
					mi.BTMH = part.BTMH
				}
			}
		}
	}
	for _, key := range keys {
		vals := q[key]
		k := strings.ToLower(key)
		switch {
		case k == "dn":
			if len(vals) > 0 {
				mi.DisplayName = strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(vals[0], "\x00", ""), ""))
			}
		case k == "tr" || strings.HasPrefix(k, "tr."):
			mi.Trackers = append(mi.Trackers, vals...)
		case k == "xl":
			if len(vals) > 0 {
				if n, err := strconv.ParseInt(vals[0], 10, 64); err == nil && n > 0 {
					mi.ExactLength = n
				}
			}
		}
	}
	sort.Strings(mi.Trackers)
	switch {
	case mi.BTIH != "" && mi.BTMH != "":
		mi.Version = "hybrid"
	case mi.BTIH != "":
		mi.Version = "v1"
	case mi.BTMH != "":
		mi.Version = "v2"
	default:
		return mi, errors.New("magnet has no supported xt (btih/btmh)")
	}
	return mi, nil
}

func lenientQuery(s string) url.Values {
	out := url.Values{}
	for _, part := range strings.Split(s, "&") {
		k, v, _ := strings.Cut(part, "=")
		if uv, err := url.QueryUnescape(v); err == nil {
			v = uv
		}
		out.Add(k, v)
	}
	return out
}

func parseXT(v string, mi *MagnetInfo) {
	lv := strings.ToLower(strings.TrimSpace(v))
	switch {
	case strings.HasPrefix(lv, "urn:btih:"):
		h := strings.TrimSpace(v[len("urn:btih:"):])
		if hexHash, ok := NormalizeBTIH(h); ok {
			mi.BTIH = hexHash
		}
	case strings.HasPrefix(lv, "urn:btmh:"):
		h := strings.ToLower(strings.TrimSpace(v[len("urn:btmh:"):]))
		if isHex(h) && len(h) == 68 && strings.HasPrefix(h, "1220") {
			mi.BTMH = h
		}
	}
}

// NormalizeBTIH converts a v1 infohash in hex (40) or base32 (32) to lowercase hex.
func NormalizeBTIH(h string) (string, bool) {
	h = strings.TrimSpace(h)
	switch len(h) {
	case 40:
		if isHex(h) {
			return strings.ToLower(h), true
		}
	case 32:
		b, err := base32.StdEncoding.DecodeString(strings.ToUpper(h))
		if err == nil && len(b) == 20 {
			return hex.EncodeToString(b), true
		}
	}
	return "", false
}

func isHex(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// Identity returns the dedupe identity for a magnet.
func (mi MagnetInfo) Identity() string {
	if mi.BTIH != "" {
		return "btih:" + mi.BTIH
	}
	return "btmh:" + mi.BTMH
}

// Canonical builds a minimal magnet URI (hash + display name) for display/copy.
// The original URI (with trackers) is always kept separately.
func (mi MagnetInfo) Canonical() string {
	var b strings.Builder
	b.WriteString("magnet:?")
	if mi.BTIH != "" {
		b.WriteString("xt=urn:btih:" + mi.BTIH)
		if mi.BTMH != "" {
			b.WriteString("&xt=urn:btmh:" + mi.BTMH)
		}
	} else {
		b.WriteString("xt=urn:btmh:" + mi.BTMH)
	}
	if mi.DisplayName != "" {
		b.WriteString("&dn=" + url.QueryEscape(mi.DisplayName))
	}
	return b.String()
}
