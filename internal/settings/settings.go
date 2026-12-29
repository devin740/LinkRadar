// Package settings holds runtime settings editable in the admin console. They are stored in
// the settings table (key "app") and picked up by web and worker processes within seconds,
// without restarts. Environment variables provide the initial defaults.
package settings

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/config"
)

// PageSizes is shared by the catalog, search, and instance defaults.
var PageSizes = []int{24, 32, 48, 60, 80, 100, 120, 144, 180, 200}

type Settings struct {
	BudgetMiB          int    `json:"budget_mib"`
	ReserveMiB         int    `json:"reserve_mib"`
	UILanguage         string `json:"ui_language,omitempty"`
	CollectionLanguage string `json:"collection_language,omitempty"`
	ResourceLanguage   string `json:"resource_language"`
	Guided             bool   `json:"guided"`
	// 站点
	SiteName        string `json:"site_name"`
	Tagline         string `json:"tagline"`
	Logo            string `json:"logo"`
	Notice          string `json:"notice"`
	FooterText      string `json:"footer_text"`
	Theme           string `json:"theme"` // auto | light | dark
	PageSize        int    `json:"page_size"`
	PublicStatus    bool   `json:"public_status"`
	ReuseSearches   bool   `json:"reuse_searches"`
	ShowHotSearches bool   `json:"show_hot_searches"`
	// 采集
	CrawlerCPU           int  `json:"crawler_cpu"`
	CollectionPaused     bool `json:"collection_paused"`
	DesktopNetworkPaused bool `json:"desktop_network_paused,omitempty"`
	AutoPublish          bool `json:"auto_publish"`
	HideAdult            bool `json:"hide_adult"`

	// 网络代理：爬虫、联网搜索与链接检查经由代理访问国际互联网
	ProxyURL  string `json:"proxy_url"`  // http:// https:// socks5://（空：使用环境变量 LR_FETCH_PROXY）
	ProxyMode string `json:"proxy_mode"` // off | all | fallback
	// AI 接入（MCP 与 JSON API）
	AIEnabled bool   `json:"ai_enabled"`
	AIToken   string `json:"ai_token"` // empty: open (read-only, rate limited)
	// 数据备份
	BackupAuto          bool `json:"backup_auto"`
	BackupIntervalHours int  `json:"backup_interval_hours"`
	BackupKeep          int  `json:"backup_keep"`
	// 在线补充搜索
	HybridDefault         bool `json:"hybrid_default"`
	OnlineSearchEnabled   bool `json:"online_search_enabled"`
	OnlineSearchPerMinute int  `json:"online_search_per_minute"`
	LocalSearchPerMinute  int  `json:"local_search_per_minute"`
	SearchBudgetSeconds   int  `json:"search_budget_seconds"`
	// 链接检查
	LinkCheckEnabled  bool `json:"link_check_enabled"`
	CheckIntervalDays int  `json:"check_interval_days"`
	CheckBatch        int  `json:"check_batch"`
	// 保留
	RetainRunsDays   int `json:"retain_runs_days"`
	RetainEventsDays int `json:"retain_events_days"`
	RetainJobsDays   int `json:"retain_jobs_days"`
}

// Defaults derives settings from environment configuration.
func Defaults(c *config.Config) Settings {
	return Settings{
		CrawlerCPU: 50, CollectionLanguage: "en",
		SiteName: "LinkRadar", Tagline: "资源雷达，一搜即达", Theme: "auto", PageSize: 24,
		PublicStatus: true, ShowHotSearches: true,
		AutoPublish: c.AutoPublish, HideAdult: c.HideAdult,
		OnlineSearchEnabled: false, OnlineSearchPerMinute: c.OnlineSearchPerMinute, LocalSearchPerMinute: c.LocalSearchPerMinute,
		SearchBudgetSeconds: int(c.SearchTaskBudget.Seconds()),
		LinkCheckEnabled:    true, CheckIntervalDays: int(c.CheckInterval.Hours() / 24), CheckBatch: c.CheckBatch,
		BackupAuto: true, BackupIntervalHours: 24, BackupKeep: 7, AIEnabled: true,
		RetainRunsDays: c.RetainRunsDays, RetainEventsDays: c.RetainEventsDays, RetainJobsDays: c.RetainJobsDays,
	}
}

func clamp(v, lo, hi, def int) int {
	if v == 0 {
		return def
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Normalize enforces bounds so a bad value can never disable safety limits.
func (s *Settings) Normalize(def Settings) {
	// Only update the old built-in tagline, never a custom one.
	if s.Tagline == "全网资源雷达，一搜即达" {
		s.Tagline = "资源雷达，一搜即达"
	}
	s.BudgetMiB = min(1<<30, max(0, s.BudgetMiB))
	s.ReserveMiB = min(1<<30, max(0, s.ReserveMiB))
	if s.CrawlerCPU != 20 && s.CrawlerCPU != 80 {
		s.CrawlerCPU = 50
	}
	if s.CollectionLanguage == "" {
		s.CollectionLanguage = def.CollectionLanguage
	}
	s.SiteName = strings.TrimSpace(s.SiteName)
	if s.SiteName == "" {
		s.SiteName = def.SiteName
	}
	if len([]rune(s.SiteName)) > 40 {
		s.SiteName = string([]rune(s.SiteName)[:40])
	}
	if s.Theme != "light" && s.Theme != "dark" {
		s.Theme = "auto"
	}
	if s.Logo != "" && !strings.HasPrefix(s.Logo, "/static/") {
		s.Logo = ""
	}
	// Round legacy defaults down to a supported size.
	n := clamp(s.PageSize, 24, 200, def.PageSize)
	for _, size := range PageSizes {
		if size > n {
			break
		}
		s.PageSize = size
	}
	s.OnlineSearchPerMinute = clamp(s.OnlineSearchPerMinute, 1, 60, def.OnlineSearchPerMinute)
	s.LocalSearchPerMinute = clamp(s.LocalSearchPerMinute, 10, 1000, def.LocalSearchPerMinute)
	s.SearchBudgetSeconds = clamp(s.SearchBudgetSeconds, 20, 300, def.SearchBudgetSeconds)
	s.CheckIntervalDays = clamp(s.CheckIntervalDays, 1, 90, max(def.CheckIntervalDays, 1))
	s.CheckBatch = clamp(s.CheckBatch, 5, 100, def.CheckBatch)
	s.RetainRunsDays = clamp(s.RetainRunsDays, 3, 365, def.RetainRunsDays)
	s.RetainEventsDays = clamp(s.RetainEventsDays, 3, 365, def.RetainEventsDays)
	s.RetainJobsDays = clamp(s.RetainJobsDays, 1, 90, def.RetainJobsDays)
	s.BackupIntervalHours = clamp(s.BackupIntervalHours, 1, 24*30, def.BackupIntervalHours)
	s.BackupKeep = clamp(s.BackupKeep, 1, 100, def.BackupKeep)
}

func (s Settings) CheckInterval() time.Duration {
	return time.Duration(s.CheckIntervalDays) * 24 * time.Hour
}

// Store caches settings for a few seconds per process.
type Store struct {
	pool *pgxpool.Pool
	def  Settings
	mu   sync.Mutex
	cur  Settings
	at   time.Time
}

func NewStore(pool *pgxpool.Pool, cfg *config.Config) *Store {
	return &Store{pool: pool, def: Defaults(cfg)}
}

func (st *Store) Defaults() Settings { return st.def }

// Get returns current settings (refreshed at most every 10 seconds).
func (st *Store) Get(ctx context.Context) Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.at.IsZero() && time.Since(st.at) < 10*time.Second {
		return st.cur
	}
	s := st.def
	var raw []byte
	if err := st.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key='app'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &s)
	} else if err := st.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key='site'`).Scan(&raw); err == nil {
		// legacy key from v1.0
		var legacy struct{ Name, Tagline, Logo, Notice string }
		if json.Unmarshal(raw, &legacy) == nil {
			if legacy.Name != "" {
				s.SiteName = legacy.Name
			}
			if legacy.Tagline != "" {
				s.Tagline = legacy.Tagline
			}
			s.Logo, s.Notice = legacy.Logo, legacy.Notice
		}
	} else if !st.at.IsZero() {
		return st.cur // database hiccup: keep last known settings
	}
	s.Normalize(st.def)
	st.cur, st.at = s, time.Now()
	return s
}

// Save validates and persists settings; the cache is invalidated.
func (st *Store) Save(ctx context.Context, s Settings) (Settings, error) {
	s.Normalize(st.def)
	b, _ := json.Marshal(s)
	_, err := st.pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('app', $1) ON CONFLICT (key) DO UPDATE SET value=$1, updated_at=now()`, b)
	st.mu.Lock()
	st.at = time.Time{}
	st.mu.Unlock()
	return s, err
}

// SaveFields applies one form atomically against the latest database row.
// A cached copy can be older than another administrator's save. Insert the
// complete initial values for legacy installs, but only replace the submitted
// fields on conflict. An omitted optional value (e.g. automatic UI language)
// removes the old key. Full replacement is reserved for an explicit reset.
func (st *Store) SaveFields(ctx context.Context, s Settings, fields ...string) (Settings, error) {
	s.Normalize(st.def)
	b, err := json.Marshal(s)
	if err != nil {
		return Settings{}, err
	}
	var stored []byte
	err = st.pool.QueryRow(ctx, `INSERT INTO settings AS current_settings (key,value) VALUES ('app',$1)
		ON CONFLICT (key) DO UPDATE SET value=(current_settings.value - $2::text[]) ||
		 (SELECT coalesce(jsonb_object_agg(k,v),'{}'::jsonb) FROM jsonb_each(excluded.value) AS f(k,v)
		  WHERE k=ANY($2::text[])), updated_at=now()
		RETURNING value`, b, fields).Scan(&stored)
	if err != nil {
		return Settings{}, err
	}
	st.Invalidate()
	saved := st.def
	if err := json.Unmarshal(stored, &saved); err != nil {
		return Settings{}, err
	}
	saved.Normalize(st.def)
	return saved, nil
}

// Invalidate refreshes readers following an optimistic update.
func (st *Store) Invalidate() { st.mu.Lock(); st.at = time.Time{}; st.mu.Unlock() }
