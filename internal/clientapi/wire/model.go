// Package wire contains data only. The GUI never imports database or worker packages.
package wire

const Prefix = "/api/client/v1"
const Version = "0.18.0"

type Session struct {
	Store              bool     `json:"app_store,omitempty"`
	Poll               bool     `json:"search_poll,omitempty"`
	SiteIcons          bool     `json:"site_icons,omitempty"`
	HybridDefault      bool     `json:"hybrid_default,omitempty"`
	IndependentSources bool     `json:"independent_sources,omitempty"`
	OnlineSearch       bool     `json:"online_search,omitempty"`
	SearchMix          bool     `json:"search_mix,omitempty"`
	IndexedSearch      bool     `json:"indexed_search,omitempty"`
	DefaultLanguage    string   `json:"default_language,omitempty"`
	Workbench          bool     `json:"workbench,omitempty"`
	Instance           string   `json:"instance_id"`
	Version            string   `json:"version"`
	Protocol           int      `json:"protocol"`
	Permissions        []string `json:"permissions"`
	Local              bool     `json:"local"`
	Generation         string   `json:"generation"`
	Paused             bool     `json:"paused"`
	Revision           string   `json:"revision"`
	Hot                []string `json:"hot"`
}
type Filter struct {
	Lane         string `json:"lane,omitempty"`
	Kind         string `json:"kind,omitempty"`
	RunID        string `json:"run_id,omitempty"`
	Engine       string `json:"engine,omitempty"`
	SectionsOnly bool   `json:"sections_only,omitempty"`
	Topic        string `json:"topic,omitempty"`
	Genre        string `json:"genre,omitempty"`
	Region       string `json:"region,omitempty"`
	Year         string `json:"year,omitempty"`
	Format       string `json:"fmt,omitempty"`
	Days         int    `json:"days,omitempty"`
	PerPage      int    `json:"per_page,omitempty"`
	Origin       string `json:"origin,omitempty"`
	Language     string `json:"language,omitempty"`
	Prefer       string `json:"prefer,omitempty"`
	Page         int    `json:"page"`
	Version      string `json:"version"`
	Category     string `json:"category"`
	Tag          string `json:"tag"`
	Provider     string `json:"provider"`
	Check        string `json:"check"`
	Sort         string `json:"sort"`
}

// Only Value can be changed by the client.
type CrawlLimit struct {
	Key   string `json:"key"`
	Value int    `json:"value"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
}

// Field retains multiplicity for bulk selections and split operations.
type Field struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Control is a presentation-independent item in a flattened, bounded tree.
// No executable markup, event handlers or arbitrary component attributes.
type Control struct {
	Parent   int    `json:"parent"`
	Role     string `json:"role"`
	Style    string `json:"style,omitempty"`
	Text     string `json:"text,omitempty"`
	Name     string `json:"name,omitempty"`
	Value    string `json:"value,omitempty"`
	Target   string `json:"target,omitempty"`
	Hint     string `json:"hint,omitempty"`
	Confirm  string `json:"confirm,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Required bool   `json:"required,omitempty"`
	Min      string `json:"min,omitempty"`
	Max      string `json:"max,omitempty"`
	Step     string `json:"step,omitempty"`
	Pattern  string `json:"pattern,omitempty"`
}

type Command struct {
	Route          string       `json:"route,omitempty"`
	Fields         []Field      `json:"fields,omitempty"`
	Locale         string       `json:"locale,omitempty"`
	Scope          string       `json:"scope,omitempty"`
	External       *bool        `json:"external_search,omitempty"`
	Tuning         []CrawlLimit `json:"tuning,omitempty"`
	NoRender       bool         `json:"no_render,omitempty"`
	AutoCrawl      *bool        `json:"auto_crawl,omitempty"`
	AutoContinuous *bool        `json:"auto_continuous,omitempty"`
	AutoPublish    *bool        `json:"auto_publish,omitempty"`
	IDs            []string     `json:"ids,omitempty"`
	PageBudget     int          `json:"page_budget,omitempty"`
	Concurrency    int          `json:"concurrency,omitempty"`
	Batch          int          `json:"batch,omitempty"`
	Interval       int          `json:"interval,omitempty"`
	ID             string       `json:"id"`
	Request        string       `json:"request_id"`
	Revision       string       `json:"revision"`
	Name           string       `json:"name"`
	Q              string       `json:"q"`
	Through        string       `json:"through"`
	Enabled        bool         `json:"enabled"`
	Filter         Filter       `json:"filter"`
}
type Facet struct {
	Reason     string `json:"reason,omitempty"`
	Revision   string `json:"revision,omitempty"`
	Requests   int    `json:"requests,omitempty"`
	Candidates int    `json:"candidates,omitempty"`
	Stored     int    `json:"stored,omitempty"`
	Parent     string `json:"parent,omitempty"`
	Kind       string `json:"kind"`
	Value      string `json:"value"`
	Label      string `json:"label"`
	Count      int    `json:"count"`
}

// Activity reports current operations, never search results or provider URLs.
type Activity struct {
	Active         int       `json:"active"`
	Waiting        int       `json:"waiting"`
	Stuck          int       `json:"stuck"`
	Broken         int       `json:"broken"`
	RecentFailures int       `json:"recent_failures"`
	Workers        int       `json:"workers"`
	PagesMin       int       `json:"pages_min"`
	Pages5Min      int       `json:"pages_5min"`
	NewHour        int       `json:"new_hour"`
	Now            []LiveJob `json:"now"`
	NetworkPaused  bool      `json:"network_paused"`
	Enabled        int       `json:"enabled"`
	Running        int       `json:"running"`
	Queued         int       `json:"queued"`
	Staged         int       `json:"staged"`
	Failed         int       `json:"failed"`
	Cooling        int       `json:"cooling"`
	Review         int       `json:"review"`
	LastSuccess    string    `json:"last_success"`
	Next           string    `json:"next"`
	Paused         bool      `json:"paused"`
	Healthy        bool      `json:"healthy"`
	Ingesting      bool      `json:"ingesting"`
}
type LiveJob struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Source  string `json:"source"`
	Mode    string `json:"mode"`
	Started string `json:"started"`
}
type Job struct {
	ResourceID  string `json:"resource_id,omitempty"`
	Priority    int    `json:"priority"`
	MaxAttempts int    `json:"max_attempts"`
	Scheduled   string `json:"scheduled"`
	Started     string `json:"started"`
	Finished    string `json:"finished"`
	Lease       string `json:"lease"`
	Worker      string `json:"worker"`
	Mode        string `json:"mode"`
	RunID       string `json:"run_id"`
	Done        int    `json:"done"`
	Total       int    `json:"total"`
}
type Hour struct {
	Start   string `json:"start"`
	Created int    `json:"created"`
	Updated int    `json:"updated"`
}
type Run struct {
	Duplicates int    `json:"duplicates,omitempty"`
	Requests   int    `json:"requests,omitempty"`
	NewLinks   int    `json:"new_links,omitempty"`
	Pages      int    `json:"pages,omitempty"`
	Details    int    `json:"details,omitempty"`
	Skipped    int    `json:"skipped,omitempty"`
	Job        string `json:"job"`
	Mode       string `json:"mode"`
	Next       string `json:"next"`
	Started    string `json:"started"`
	Outcome    string `json:"outcome"`
	Reason     string `json:"reason"`
	Candidates int    `json:"candidates"`
	Created    int    `json:"created"`
	Updated    int    `json:"updated"`
	Rejected   int    `json:"rejected"`
	Failed     int    `json:"failed"`
	Backfill   bool   `json:"backfill"`
}
type Inventory struct {
	Directory      bool `json:"directory"`
	DirectorySeeds int  `json:"directory_seeds"`
	Github         bool `json:"github"`
	PriorSeeds     int  `json:"prior_seeds"`
	Available      int  `json:"available"`
	Adapters       int  `json:"adapters"`
	External       bool `json:"external_search"`
	Total          int  `json:"total"`
	Sources        int  `json:"sources"`
	Scheduled      int  `json:"scheduled"`
	Engines        int  `json:"engines"`
	Feeds          int  `json:"feeds"`
	RSS            int  `json:"rss"`
	Resources      int  `json:"resources"`
	Seeds          int  `json:"seeds"`
	Websites       int  `json:"websites"`
	Builtin        int  `json:"builtin"`
	Custom         int  `json:"custom"`
	Configured     int  `json:"configured"`
	DefaultSeeds   bool `json:"default_seeds"`
	Crawler        bool `json:"crawler"`
	Rotation       int  `json:"rotation"`
}

type Item struct {
	Editions       []Facet      `json:"editions,omitempty"`
	Chapters       int          `json:"chapters,omitempty"`
	SourceHost     string       `json:"source_host,omitempty"`
	CrossLanguage  bool         `json:"cross_language,omitempty"`
	Languages      []string     `json:"languages,omitempty"`
	Tuning         []CrawlLimit `json:"tuning,omitempty"`
	NoRender       bool         `json:"no_render,omitempty"`
	AutoCrawl      *bool        `json:"auto_crawl,omitempty"`
	AutoContinuous *bool        `json:"auto_continuous,omitempty"`
	AutoPublish    *bool        `json:"auto_publish,omitempty"`
	Job            *Job         `json:"job,omitempty"`
	PageBudget     int          `json:"page_budget,omitempty"`
	Concurrency    int          `json:"concurrency,omitempty"`
	Interval       int          `json:"interval,omitempty"`
	Providers      []string     `json:"providers,omitempty"`
	States         []string     `json:"states,omitempty"`
	CheckState     string       `json:"check_state,omitempty"`
	CheckedAt      string       `json:"checked_at,omitempty"`
	ObservedAt     string       `json:"observed_at,omitempty"`
	Origin         string       `json:"origin,omitempty"`
	Language       string       `json:"language,omitempty"`
	Updated        string       `json:"updated,omitempty"`
	Run            *Run         `json:"run,omitempty"`
	Criteria       Filter       `json:"criteria"`
	Tags           []string     `json:"tags"`
	Detail         string       `json:"detail"`
	ID             string       `json:"id"`
	Title          string       `json:"title"`
	Info           string       `json:"info"`
	Description    string       `json:"description"`
	URL            string       `json:"url"`
	Code           string       `json:"code"`
	State          string       `json:"state"`
	Date           string       `json:"date"`
	Size           string       `json:"size"`
	Enabled        bool         `json:"enabled"`
	Current        bool         `json:"current"`
	Revision       string       `json:"revision"`
	Boundary       string       `json:"boundary"`
	Count          int          `json:"count"`
}
type Installer struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Name   string `json:"name"`
	Size   string `json:"size"`
	URL    string `json:"url"`
	Digest string `json:"digest,omitempty"`
}
type StoreApp struct {
	Repo        string      `json:"repo"`
	Name        string      `json:"name"`
	Category    string      `json:"category"`
	Label       string      `json:"label"`
	License     string      `json:"license"`
	Description string      `json:"description"`
	Icon        string      `json:"icon"`
	Version     string      `json:"version"`
	Published   string      `json:"published"`
	Alt         string      `json:"alt"`
	Stars       int         `json:"stars"`
	Tags        []string    `json:"tags"`
	Packages    []Installer `json:"packages"`
}
type Page struct {
	Apps []StoreApp `json:"apps,omitempty"`

	Icon            string     `json:"icon,omitempty"`
	Resource        *Item      `json:"resource,omitempty"`
	RestartRequired bool       `json:"restart_required,omitempty"`
	Route           string     `json:"route,omitempty"`
	Message         string     `json:"message,omitempty"`
	Controls        []Control  `json:"controls,omitempty"`
	References      []Item     `json:"references,omitempty"`
	Language        string     `json:"language,omitempty"`
	Generated       string     `json:"generated,omitempty"`
	Hourly          []Hour     `json:"hourly,omitempty"`
	Inventory       *Inventory `json:"inventory,omitempty"`
	Activity        *Activity  `json:"activity,omitempty"`
	Recent          []Item     `json:"recent,omitempty"`
	Options         []Facet    `json:"options"`
	ID              string     `json:"search_id"`
	Status          string     `json:"status"`
	Scope           string     `json:"scope"`
	Reason          string     `json:"reason_code"`
	Version         string     `json:"result_version"`
	Latest          string     `json:"latest_version"`
	Recovered       bool       `json:"recovered"`
	Done            int        `json:"completed"`
	Sources         int        `json:"sources"`
	Total           int        `json:"visible_total"`
	Page            int        `json:"page"`
	Pages           int        `json:"pages"`
	Items           []Item     `json:"items"`
}
type Exchange struct {
	Token    string `json:"token"`
	Instance string `json:"instance_id"`
}
