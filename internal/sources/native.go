package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/devin740/LinkRadar/internal/dht"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

type NativeDHT struct {
	Network func(context.Context, dht.Options, *dht.Cursor) ([]dht.Metadata, dht.Stats, error)
}

func NativeDHTEnabled() bool {
	// The environment may veto the capability. Actual consent lives in sources.enabled.
	if os.Getenv("LR_NATIVE_DHT") == "" {
		return true
	}
	v, _ := strconv.ParseBool(os.Getenv("LR_NATIVE_DHT"))
	return v
}

func (*NativeDHT) Capabilities() []string { return []string{CapLatest} }

func (a *NativeDHT) Discover(ctx context.Context, env *Env, mode string, raw json.RawMessage) (*Result, error) {
	if !NativeDHTEnabled() || mode != "incremental" {
		return nil, errors.New("native DHT is disabled or unsupported mode")
	}
	var cur dht.Cursor
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &cur); err != nil {
			return nil, err
		}
	}
	src := env.Source
	run := a.Network
	if run == nil {
		run = dht.Crawl
	}
	items, stat, err := run(ctx, dht.Options{
		Bootstrap: os.Getenv("LR_DHT_BOOTSTRAP"), Samples: src.PageBudget, Lookups: src.ItemBudget, Timeout: src.Timeout(), Spacing: src.RequestInterval(),
		KnownBatch: env.KnownHashes, Cooling: env.CoolingSamplers,
		Known: func(ctx context.Context, h string) bool {
			if env.Known == nil {
				return false
			}
			k, ok := env.Known(ctx, "btih:"+h)
			return ok && k.FetchState == "ok"
		},
	}, &cur)
	if err != nil {
		return nil, err
	}
	res := &Result{Stats: Stats{DHT: &stat, Requests: stat.Queries + stat.Connections, ListPages: stat.Samples, ListItems: stat.Hashes,
		Skipped: stat.Known, NewItems: stat.Lookups, DetailPages: stat.Connections, DetailErrors: stat.Connections - stat.Verified,
		Candidates: len(items), Links: len(items)}}
	res.Notes = []string{fmt.Sprintf("DHT UDP=%d/%d replies=%d samples=%d hashes=%d queued=%d lookups=%d peers=%d connections=%d verified=%d with_peers=%d known=%d expired=%d reused=%d sampler_hits=%d udp_timeouts=%d tcp_timeouts=%d io_errors=%d invalid_meta=%d", stat.Datagrams, stat.Queries, stat.Replies, stat.Samples, stat.Hashes, len(cur.Queue), stat.Lookups, stat.Peers, stat.Connections, stat.Verified, stat.WithPeers, stat.Known, stat.Expired, stat.Reused, stat.SamplerHits, stat.Timeouts, stat.TCPTimeouts, stat.IOErrors, stat.InvalidMetadata)}
	if len(items) == 0 {
		res.ZeroReason = ZeroNoUpdates
		if stat.Replies == 0 && stat.Queries > 0 {
			res.ZeroReason = ZeroNetwork
			return res, &fetch.Error{Kind: fetch.KindNetwork, Err: fmt.Errorf("DHT bootstrap: no valid replies to %d UDP requests (%d datagrams received, %d send errors)", stat.Queries, stat.Datagrams, stat.SendErrors)}
		}
	}
	now := time.Now().UTC()
	for _, t := range items {
		c := nativeCandidate(src.ID, t, now)
		res.Candidates = append(res.Candidates, c)
		res.Items = append(res.Items, ItemFetch{ItemKey: c.ItemKey, PageURL: c.PageURL, Title: c.Title, State: "ok"})
	}
	if env.CoolingSamplers != nil {
		res.SamplerCooldowns, cur.Cooldown = cur.Cooldown, nil
	}
	res.Cursor, err = json.Marshal(cur)
	return res, err
}

// VerifiedTorrent converts a hash-checked BEP 9 response for live search.
func VerifiedTorrent(t dht.Metadata) ingest.Candidate {
	return nativeCandidate("native-dht", t, time.Now().UTC())
}

func nativeCandidate(id string, t dht.Metadata, now time.Time) ingest.Candidate {
	m := linkid.MagnetInfo{BTIH: t.Hash, DisplayName: t.Name}
	var langs []ingest.LanguageEvidence
	for _, code := range t.SubtitleLanguages {
		langs = append(langs, ingest.LanguageEvidence{Aspect: "subtitle", Language: code, Source: "subtitle_filename", Confidence: 70})
	}
	return ingest.Candidate{VerifiedNames: t.ExtraNames, VerifiedProfile: t.Profile, SourceID: id, ItemKey: "btih:" + t.Hash, PageURL: "dht:" + t.Hash, Title: t.Name, UpdateExisting: true,
		Meta:  ingest.Meta{Languages: langs, Upstream: "native-dht", Size: t.Size, FilesCount: t.FileCount, FilesStatus: t.Status, Files: t.Files, MetadataFetchedAt: &now},
		Links: []ingest.CandidateLink{{URI: m.Canonical() + "&xl=" + strconv.FormatInt(t.Size, 10), Evidence: "dht_verified_info"}}}
}
