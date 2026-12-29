// Package ingest is the single write path into the resource library. Every source
// (site crawlers, RSS/sitemap, the whole-web crawler, aggregate search, the import API) produces
// Candidates that go through Pipeline.Ingest, which normalises, deduplicates with database
// constraints, respects manual decisions and suppressions, classifies and indexes.
package ingest

import (
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
)

// Candidate is one source item (typically one detail page) with its links.
// All text fields are untrusted data and are stored/rendered as plain text only.
type Candidate struct {
	Automatic       bool                  `json:"-"` // set only by the verified website sampling path
	VerifiedNames   []string              `json:"-"`
	VerifiedProfile *classify.FileProfile `json:"-"`
	HarvestEngine   string                `json:"-"`
	HarvestLanguage string                `json:"-"`
	SourceID        string                `json:"source_id"`
	ItemKey         string                `json:"item_key"` // stable per source (detail id / URL / infohash)
	PageURL         string                `json:"page_url"` // where the links were seen
	Title           string                `json:"title"`
	Description     string                `json:"description,omitempty"`
	SourceCategory  string                `json:"source_category,omitempty"`
	PublishedAt     *time.Time            `json:"published_at,omitempty"` // as claimed by the source
	Links           []CandidateLink       `json:"links"`
	Meta            Meta                  `json:"meta"`
	IsTest          bool                  `json:"is_test,omitempty"`
	// UpdateExisting lets the creating source refresh title/description/meta of its own
	// resource (e.g. metadata updates from a sync source). Manual locks still win.
	UpdateExisting bool `json:"update_existing,omitempty"`
}

type CandidateLink struct {
	VerifiedAttachment bool   `json:"-"`
	URI                string `json:"uri"`
	Code               string `json:"code,omitempty"`
	CodeEvidence       string `json:"code_evidence,omitempty"`
	Evidence           string `json:"evidence,omitempty"`
	Label              string `json:"label,omitempty"`
}

// Meta holds optional facts. Zero values mean "unknown" and are displayed as 未知.
type Meta struct {
	ExtraNames    []string              `json:"extra_names,omitempty"`
	Profile       *classify.FileProfile `json:"file_profile,omitempty"`
	TitleLanguage string                `json:"title_language,omitempty"`
	Languages     []LanguageEvidence    `json:"languages,omitempty"`
	TextLanguage  string                `json:"text_language,omitempty"` // detected from title and description, not file contents
	PageLanguage  string                `json:"page_language,omitempty"` // source page BCP 47 tag, not a claim about the file
	Size          int64                 `json:"size,omitempty"`
	FilesCount    int                   `json:"files_count,omitempty"`
	FilesStatus   string                `json:"files_status,omitempty"` // no_info|single|multi|over_threshold
	Files         []classify.File       `json:"files,omitempty"`        // truncated listing
	UpstreamType  string                `json:"upstream_type,omitempty"`
	Year          int                   `json:"year,omitempty"`
	Cover         string                `json:"cover,omitempty"`
	// Torrent observations (facts with timestamps, not availability guarantees).
	Seeders           *int       `json:"seeders,omitempty"`
	Leechers          *int       `json:"leechers,omitempty"`
	PeersObservedAt   *time.Time `json:"peers_observed_at,omitempty"`
	MetadataFetchedAt *time.Time `json:"metadata_fetched_at,omitempty"`
	UpstreamUpdatedAt *time.Time `json:"upstream_updated_at,omitempty"`
	Upstream          string     `json:"upstream,omitempty"` // upstream system that supplied the metadata
}

func (m Meta) ContentRating(title string) classify.Rating {
	return classify.ContentRating(classify.Input{Title: title, UpstreamType: m.UpstreamType, Profile: m.Profile, Files: m.Files})
}

// ItemResult is the per-item outcome; batch callers must inspect each one.
type ItemResult struct {
	LinkIDs       []int64  `json:"-"`
	Uncertain     bool     `json:"-"`
	ItemKey       string   `json:"item_key"`
	Status        string   `json:"status"` // created | updated | unchanged | rejected | failed
	ResourceID    int64    `json:"resource_id,omitempty"`
	NewLinks      int      `json:"new_links"`
	KnownLinks    int      `json:"known_links"`
	RejectedLinks []string `json:"rejected_links,omitempty"`
	Hidden        bool     `json:"hidden,omitempty"`
	Reason        string   `json:"reason,omitempty"`
	Error         string   `json:"error,omitempty"`
}
