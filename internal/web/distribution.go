package web

import (
	"context"
	"sort"
	"time"

	"github.com/devin740/LinkRadar/internal/i18n"
)

// Same published-resource population and creation timestamp as Overview.
// Calendar buckets use the status chart's UTC+8 clock. The four summary
// columns are rolling durations, including the current partial hour.
type languageSeries struct {
	Code  string  `json:"code"`
	Name  string  `json:"name"`
	Seeds int     `json:"seeds"`
	Total int     `json:"total"`
	One   int     `json:"new_1h"`
	Day   int     `json:"new_24h"`
	Week  int     `json:"new_7d"`
	Month int     `json:"new_30d"`
	Hours [48]int `json:"hours"`
	Days  [30]int `json:"days"`
}

type resourceDistribution struct {
	PreviousDay int              `json:"previous_24h"`
	AsOf        time.Time        `json:"as_of"`
	All         languageSeries   `json:"all"`
	Languages   []languageSeries `json:"languages"`
	HourStarts  [48]time.Time    `json:"hour_starts"`
	DayStarts   [30]time.Time    `json:"day_starts"`
}

func (s *Server) distribution(locale string, pageLoad bool) *resourceDistribution {
	load := cachedSnapshot[*resourceDistribution]
	if pageLoad {
		load = pageSnapshot[*resourceDistribution]
	}
	d := load(s, "resource-distribution", 3*time.Minute, s.distributionDB)
	if d == nil {
		return nil
	}
	// Never localize in the shared cache.
	out := *d
	out.Languages = append([]languageSeries(nil), d.Languages...)
	out.All.Name = i18n.T(locale, "全部")
	label := resourceLabeler(locale)
	for i := range out.Languages {
		p := &out.Languages[i]
		if p.Code == "und" {
			p.Name = i18n.T(locale, "未知")
		} else {
			p.Name = label([]string{p.Code})
			if p.Name == "" {
				p.Name = p.Code
			}
		}
	}
	return &out
}

func (s *Server) distributionDB(ctx context.Context) (*resourceDistribution, error) {
	d, err := s.countLanguages(ctx, time.Now())
	if err == nil && d != nil {
		s.saveDashboard(ctx, "resource-distribution", d.AsOf, d)
	}
	return d, err
}

func (s *Server) countLanguages(ctx context.Context, at time.Time) (*resourceDistribution, error) {
	at = at.In(cst)
	d := &resourceDistribution{AsOf: at}
	hour := at.Truncate(time.Hour)
	midnight := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, cst)
	for i := range d.HourStarts {
		d.HourStarts[i] = hour.Add(-time.Duration(i) * time.Hour)
	}
	for i := range d.DayStarts {
		d.DayStarts[i] = midnight.AddDate(0, 0, -i)
	}
	// Only recent hours need a bucket. Collapse older history in PostgreSQL,
	// and combine equal language sets before expanding multilingual rows.
	// Keep the same inventory as the home page. A repository's programming
	// language is not a content language, so leave those codes unspecified.
	rows, err := s.Pool.Query(ctx, `SELECT coalesce(r.codes,'{}'::text[]),
		CASE WHEN r.created_at>$1::timestamptz-interval '720 hours'
		THEN date_trunc('hour',r.created_at,'UTC') END,
		count(*),count(*) FILTER(WHERE r.created_at>$1-interval '1 hour'),
		count(*) FILTER(WHERE r.created_at>$1-interval '24 hours'),
		count(*) FILTER(WHERE r.created_at>$1-interval '168 hours'),
		count(*) FILTER(WHERE r.created_at>$1-interval '720 hours'),
        count(*) FILTER(WHERE r.created_at>$1-interval '48 hours' AND r.created_at<=$1-interval '24 hours')
		FROM (SELECT p.created_at, l.codes FROM resources p
		      LEFT JOIN resource_languages l ON l.resource_id=p.id WHERE p.status='published'
		      UNION ALL SELECT first_seen_at, NULL::text[] FROM repos WHERE NOT is_fork) r
		WHERE r.created_at<=$1 GROUP BY 1,2`, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byCode := map[string]*languageSeries{}
	for rows.Next() {
		var codes []string
		var start *time.Time
		var n, h, day, week, month, previous int
		if err := rows.Scan(&codes, &start, &n, &h, &day, &week, &month, &previous); err != nil {
			return nil, err
		}
		add := func(p *languageSeries) {
			p.Total += n
			p.One += h
			p.Day += day
			p.Week += week
			p.Month += month
			if start == nil {
				return
			}
			if i := int(hour.Sub(*start) / time.Hour); i >= 0 && i < len(p.Hours) {
				p.Hours[i] += n
			}
			if i := int(start.Sub(d.DayStarts[29]) / (24 * time.Hour)); !start.Before(d.DayStarts[29]) && i < len(p.Days) {
				p.Days[29-i] += n
			}
		}
		add(&d.All)
		d.PreviousDay += previous
		seen := map[string]bool{}
		for _, code := range codes {
			if code != "" && code != "und" {
				seen[code] = true
			}
		}
		if len(seen) == 0 {
			seen["und"] = true
		}
		for code := range seen {
			if byCode[code] == nil {
				byCode[code] = &languageSeries{Code: code}
			}
			add(byCode[code])
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for code, n := range s.seedCounts() {
		if byCode[code] == nil {
			byCode[code] = &languageSeries{Code: code}
		}
		byCode[code].Seeds = n
		d.All.Seeds += n
	}
	for _, p := range byCode {
		d.Languages = append(d.Languages, *p)
	}
	sort.Slice(d.Languages, func(i, j int) bool {
		a, b := d.Languages[i], d.Languages[j]
		if (a.Total == 0) != (b.Total == 0) {
			return a.Total > 0
		}
		if a.Code == "und" || b.Code == "und" {
			return a.Code != "und"
		}
		if a.Total != b.Total {
			return a.Total > b.Total
		}
		if a.Total == 0 && a.Seeds != b.Seeds {
			return a.Seeds > b.Seeds
		}
		return a.Code < b.Code
	})
	return d, nil
}
