package metadata

import (
	"encoding/json"
	"errors"
	"github.com/devin740/LinkRadar/internal/linkid"
	"strings"
)

// These observations are not BEP 9 verifications. Remote file paths,
// tracker lists and signed URLs are never copied into the generated magnet.
type Observation struct {
	Hash, Title, Origin string
	Size                int64
}

func ParseObservations(id string, b []byte) ([]Observation, error) {
	type row struct {
		Title, Hash, Infohash, Tracker, MagnetURL string
		Size, Bytes                               int64
		Unsafe, XXX                               bool
	}
	var data struct {
		Success       *bool
		Hits, Results []row
	}
	if json.Unmarshal(b, &data) != nil {
		return nil, errFormat
	}
	rows := data.Hits
	switch id {
	case "hashindex":
		if data.Success == nil || !*data.Success {
			return nil, errors.New("source_error")
		}
		rows = data.Results
	case "hashquery":
	default:
		return nil, errFormat
	}
	if rows == nil || len(rows) > 300 {
		return nil, errFormat
	}
	var out []Observation
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Unsafe || r.XXX || strings.TrimSpace(r.Title) == "" {
			continue
		}
		hash := r.Infohash
		if hash == "" {
			hash = r.Hash
		}
		if r.MagnetURL != "" {
			l, e := linkid.Parse(r.MagnetURL)
			if e != nil || l.Provider != linkid.Magnet || !strings.HasPrefix(l.Identity, "btih:") {
				continue
			}
			if hash != "" {
				if h, ok := linkid.NormalizeBTIH(hash); !ok || h != l.ShareID {
					continue
				}
			}
			hash = l.ShareID
		}
		h, ok := linkid.NormalizeBTIH(hash)
		if !ok || h == strings.Repeat("0", 40) || seen[h] {
			continue
		}
		seen[h] = true
		origin := r.Tracker
		if !repoID.MatchString(origin) || len(origin) > 60 {
			origin = ""
		}
		out = append(out, Observation{h, clean(r.Title, 200), origin, max(0, r.Bytes, r.Size)})
	}
	if len(rows) > 0 && len(out) == 0 {
		return nil, errFormat
	}
	return out, nil
}
