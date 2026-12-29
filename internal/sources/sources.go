// Package sources defines the source-adapter abstraction and its implementations.
//
// Capabilities (declared per adapter, shown in the admin UI):
//
//	latest    – newest-items list page(s), no keyword needed
//	category  – category list pages with pagination
//	rss       – RSS/Atom feed discovery
//	sitemap   – sitemap.xml discovery (with lastmod)
//	backfill  – can walk older history page by page
//	search    – keyword search
//	detail    – parses detail pages into candidates
//	check     – can check share-link validity
//	sync      – incremental sync from an upstream service API
package sources

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"github.com/devin740/LinkRadar/internal/dht"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

const (
	CapLatest   = "latest"
	CapCategory = "category"
	CapRSS      = "rss"
	CapSitemap  = "sitemap"
	CapBackfill = "backfill"
	CapSearch   = "search"
	CapDetail   = "detail"
	CapCheck    = "check"
	CapSync     = "sync"
)

// Zero-yield reasons; a run that yields nothing always records one of these.
const (
	ZeroNoUpdates        = "no_updates"
	ZeroStructureChanged = "structure_changed"
	ZeroLoginRequired    = "login_required"
	ZeroRestricted       = "access_restricted"
	ZeroParseError       = "parse_error"
	ZeroNetwork          = "network_error"
	ZeroRateLimited      = "rate_limited"
	ZeroNoLinks          = "no_links_in_details"
)

// Source is the persisted configuration of a source (table sources).
type Source struct {
	ID                string
	Kind              string
	Name              string
	BaseURL           string
	EntryURLs         []string
	Capabilities      []string
	Config            json.RawMessage
	Enabled           bool
	IntervalSeconds   int
	BackfillEnabled   bool
	RequestIntervalMS int
	MaxConcurrency    int
	PageBudget        int
	ItemBudget        int
	TimeoutSeconds    int
	MaxRetries        int
	CooldownSeconds   int
}

func (s Source) RequestInterval() time.Duration {
	return time.Duration(s.RequestIntervalMS) * time.Millisecond
}

func (s Source) Timeout() time.Duration {
	if s.TimeoutSeconds <= 0 {
		return 20 * time.Second
	}
	return time.Duration(s.TimeoutSeconds) * time.Second
}

// KnownItem is what the crawler already knows about a detail page.
type KnownItem struct {
	LastFetched time.Time
	FetchState  string
}

// Env gives adapters access to the fetcher and crawl bookkeeping.
type Env struct {
	CoolingSamplers dht.CoolingBatch
	Fetch           *fetch.Fetcher
	CheckRobots     func(context.Context, *url.URL, time.Duration) (time.Duration, error)
	Source          Source
	Lane            string // interactive | background
	KnownHashes     func(context.Context, []string) map[string]bool
	Known           func(ctx context.Context, itemKey string) (KnownItem, bool)
	SaveSample      func(url string, status int, body []byte, reason string)
	Logf            func(format string, args ...any)
	// Emit hands candidates to the caller as soon as they are produced (for progressive
	// sources); may be nil, in which case adapters return them in Result.
	Emit func(ctx context.Context, cands []ingest.Candidate) error
}

// Get fetches a URL within the source's scope and politeness settings.
func (e *Env) Get(ctx context.Context, url string, referer string) (*fetch.Response, error) {
	maxWait := 2 * time.Minute
	if e.Lane == "interactive" {
		maxWait = 20 * time.Second
	}
	interval := e.Source.RequestInterval()
	if e.CheckRobots != nil {
		u, err := e.Fetch.ValidateURL(url, allowedHosts(e.Source))
		if err != nil {
			return nil, err
		}
		interval, err = e.CheckRobots(ctx, u, interval)
		if err != nil {
			return nil, err
		}
	}
	return e.Fetch.Do(ctx, url, fetch.Options{
		Timeout:         e.Source.Timeout(),
		RequestInterval: interval,
		MaxWait:         maxWait,
		AllowedHosts:    allowedHosts(e.Source),
		Referer:         referer,
	})
}

// ItemFetch records the outcome of fetching a detail page.
type ItemFetch struct {
	ItemKey string
	PageURL string
	Title   string
	State   string // ok | no_links | failed
	Error   string
}

type WebYield struct {
	CPUPercent      int   `json:"cpu_percent,omitempty"`
	CrawlSlots      int   `json:"crawl_slots,omitempty"`
	ClaimIntervalMS int64 `json:"claim_interval_ms,omitempty"`
	BrowserDeferred int   `json:"browser_deferred,omitempty"`
	LanguageSites   int   `json:"language_sites"`
	GlobalSites     int   `json:"global_reserved_sites,omitempty"`
	GlobalClaims    int   `json:"global_claims,omitempty"`
	EnglishSites    int   `json:"english_reserved_sites,omitempty"`
	EnglishClaims   int   `json:"english_claims,omitempty"`
	LanguageClaims  int   `json:"language_claims"`
	EligibleSites   int   `json:"eligible_sites"`
	ReservedClaims  int   `json:"reserved_claims"`
	NewSearchable   int   `json:"new_searchable"`
	LoadFailed      bool  `json:"load_failed,omitempty"`
	SaveFailed      bool  `json:"save_failed,omitempty"`
}

type Stats struct {
	SiteProjects int       `json:"site_projects,omitempty"` // Newly indexed from verified leads on discovered/probed sites.
	WebYield     *WebYield `json:"web_yield,omitempty"`
	DHT          any       `json:"dht,omitempty"`
	ListPages    int       `json:"list_pages"`
	ListItems    int       `json:"list_items"`
	NewItems     int       `json:"new_items"`
	DetailPages  int       `json:"detail_pages"`
	DetailErrors int       `json:"detail_errors"`
	Candidates   int       `json:"candidates"`
	Links        int       `json:"links"`
	Skipped      int       `json:"skipped_known"`
	Requests     int       `json:"requests"`
}

// Result of one discovery run.
type Result struct {
	SamplerCooldowns map[string]int64
	Candidates       []ingest.Candidate
	Items            []ItemFetch
	Cursor           json.RawMessage
	Done             bool   // backfill reached the end of history
	Partial          bool   // stopped because of budget or errors before reaching the cursor boundary
	ZeroReason       string // set when Candidates is empty
	Stats            Stats
	Notes            []string
}

// Adapter discovers items without a user keyword.
type Adapter interface {
	Capabilities() []string
	// Discover runs one bounded pass. mode is "incremental" or "backfill".
	Discover(ctx context.Context, env *Env, mode string, cursor json.RawMessage) (*Result, error)
}

// ZeroReasonFor maps a fetch error kind to a zero-yield reason.
func ZeroReasonFor(err error) string {
	switch fetch.KindOf(err) {
	case fetch.KindRestricted:
		return ZeroRestricted
	case fetch.KindLoginRequired:
		return ZeroLoginRequired
	case fetch.KindRateLimited, fetch.KindThrottled:
		return ZeroRateLimited
	case fetch.KindNotFound:
		return ZeroStructureChanged
	case "":
		return ZeroParseError
	}
	return ZeroNetwork
}

// DropBoilerplate removes links that appear on `threshold` or more different items of the
// same run (site-wide promo / "follow us" shares). Such links would otherwise glue unrelated
// pages into one resource. Returns the number of links removed.
func DropBoilerplate(cands []ingest.Candidate, threshold int) int {
	if threshold < 2 || len(cands) < threshold {
		return 0
	}
	count := map[string]int{}
	keyOf := func(uri string) string {
		l, err := linkid.Parse(uri)
		if err != nil {
			return ""
		}
		return l.Provider + "|" + l.Identity
	}
	for _, c := range cands {
		seen := map[string]bool{}
		for _, l := range c.Links {
			if k := keyOf(l.URI); k != "" && !seen[k] {
				seen[k] = true
				count[k]++
			}
		}
	}
	removed := 0
	for i := range cands {
		kept := cands[i].Links[:0]
		for _, l := range cands[i].Links {
			if k := keyOf(l.URI); k != "" && count[k] >= threshold {
				removed++
				continue
			}
			kept = append(kept, l)
		}
		cands[i].Links = kept
	}
	return removed
}
