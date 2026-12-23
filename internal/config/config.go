// Package config loads runtime configuration from environment variables.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL string
	Listen      string
	PublicURL   string
	TrustProxy  bool

	InternalToken string // bearer token for /internal/v1 (import / ingest API)

	WorkersBackground  int
	WorkersInteractive int
	WorkersCheck       int
	WorkersMaintenance int
	LeaseDuration      time.Duration

	AutoPublish bool
	HideAdult   bool
	DemoMode    bool

	FetchMaxBytes     int64
	AllowPrivateFetch bool   // testing only: allows loopback/private targets for the crawler
	FetchProxy        string // optional explicit egress proxy for crawling (http://host:port)
	UserAgent         string
	BrowserURL        string // headless Chrome DevTools endpoint for JS-rendered pages ("" = off)
	BrowserSlots      int

	RetainRunsDays   int
	RetainEventsDays int
	RetainJobsDays   int
	RawSampleMaxRows int
	CheckInterval    time.Duration
	CheckBatch       int
	SearchTaskBudget time.Duration

	OnlineSearchPerMinute int
	LocalSearchPerMinute  int

	LLMProvider     string // none | anthropic | openai
	LLMAPIKey       string
	LLMModel        string
	LLMBaseURL      string
	LLMTimeout      time.Duration
	LLMDailyBudget  int
	PrivateMode     bool
	SetupToken      string
	BootstrapAdmin  string
	BootstrapPasswd string
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func envInt(k string, def int) int {
	if v := env(k, ""); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(k string, def bool) bool {
	if v := env(k, ""); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return def
}

func envDur(k string, def time.Duration) time.Duration {
	if v := env(k, ""); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func Load() (*Config, error) {
	c := &Config{
		DatabaseURL:           env("DATABASE_URL", "postgres://user:pass@localhost:5432/linkradar?sslmode=disable"),
		Listen:                env("LR_LISTEN", ":7373"),
		PublicURL:             strings.TrimRight(env("LR_PUBLIC_URL", ""), "/"),
		TrustProxy:            envBool("LR_TRUST_PROXY", false),
		InternalToken:         env("LR_INTERNAL_TOKEN", ""),
		WorkersBackground:     envInt("LR_WORKERS_BACKGROUND", 4),
		WorkersInteractive:    envInt("LR_WORKERS_INTERACTIVE", 2),
		WorkersCheck:          envInt("LR_WORKERS_CHECK", 1),
		WorkersMaintenance:    envInt("LR_WORKERS_MAINTENANCE", 1),
		LeaseDuration:         envDur("LR_LEASE", 2*time.Minute),
		AutoPublish:           envBool("LR_AUTO_PUBLISH", true),
		HideAdult:             envBool("LR_HIDE_ADULT", true),
		DemoMode:              envBool("LR_DEMO_MODE", false),
		FetchMaxBytes:         int64(envInt("LR_FETCH_MAX_BYTES", 8<<20)),
		AllowPrivateFetch:     envBool("LR_ALLOW_PRIVATE_FETCH", false),
		FetchProxy:            env("LR_FETCH_PROXY", ""),
		BrowserURL:            env("LR_BROWSER_URL", ""),
		BrowserSlots:          envInt("LR_BROWSER_CONCURRENCY", 2),
		UserAgent:             env("LR_USER_AGENT", "Mozilla/5.0 (compatible; LinkRadar/1.0; +self-hosted)"),
		RetainRunsDays:        envInt("LR_RETAIN_RUNS_DAYS", 30),
		RetainEventsDays:      envInt("LR_RETAIN_EVENTS_DAYS", 14),
		RetainJobsDays:        envInt("LR_RETAIN_JOBS_DAYS", 7),
		RawSampleMaxRows:      envInt("LR_RAW_SAMPLE_MAX_ROWS", 200),
		CheckInterval:         envDur("LR_CHECK_INTERVAL", 7*24*time.Hour),
		CheckBatch:            envInt("LR_CHECK_BATCH", 20),
		SearchTaskBudget:      envDur("LR_SEARCH_TASK_BUDGET", 90*time.Second),
		OnlineSearchPerMinute: envInt("LR_ONLINE_SEARCH_PER_MINUTE", 6),
		LocalSearchPerMinute:  envInt("LR_LOCAL_SEARCH_PER_MINUTE", 120),
		LLMProvider:           env("LLM_PROVIDER", "none"),
		LLMAPIKey:             env("LLM_API_KEY", ""),
		LLMModel:              env("LLM_MODEL", ""),
		LLMBaseURL:            strings.TrimRight(env("LLM_BASE_URL", ""), "/"),
		LLMTimeout:            envDur("LLM_TIMEOUT", 20*time.Second),
		LLMDailyBudget:        envInt("LLM_DAILY_BUDGET", 200),
		PrivateMode:           envBool("LR_PRIVATE_MODE", !envBool("LR_DEMO_MODE", false)),
		SetupToken:            env("LR_SETUP_TOKEN", ""),
		BootstrapAdmin:        env("LR_ADMIN_USER", ""),
		BootstrapPasswd:       env("LR_ADMIN_PASSWORD", ""),
	}
	if c.LLMProvider != "none" && c.LLMAPIKey == "" {
		c.LLMProvider = "none"
	}
	return c, nil
}
