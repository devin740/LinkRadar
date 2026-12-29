package search

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
)

type SavedOption struct{ Value, Label string }
type SavedChoices []SavedOption
type SavedOptions struct {
	Categories, Origins, Providers, Checks, Levels SavedChoices
}

// Slugs take precedence. A label is safe to translate only if it has one meaning.
// This also accepts forms opened before the text fields became selects.
func (opts SavedChoices) Resolve(raw string) string {
	if raw == "" {
		return ""
	}
	var match string
	ambiguous := false
	for _, o := range opts {
		if raw == o.Value {
			return raw
		}
		if raw == o.Label {
			if match != "" && match != o.Value {
				ambiguous = true
			}
			match = o.Value
		}
	}
	if ambiguous {
		return ""
	}
	return match
}

func (opts SavedChoices) Label(key string) string {
	for _, o := range opts {
		if key == o.Value {
			return o.Label
		}
	}
	return key
}

type savedDB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Include origins retained on resources even after their source was removed,
// configured sources with no results yet, and website seeds before first crawl.
// Only expose identifiers and display names, never a source URL or config.
func LoadSavedOptions(ctx context.Context, db savedDB, hide bool) (SavedOptions, error) {
	return loadSavedOptions(ctx, db, hide, true, true)
}

// Saving a keyword or a known provider needs no scan of the resource tables.
func loadSavedOptions(ctx context.Context, db savedDB, hide, origins, legacyProviders bool) (SavedOptions, error) {
	var opts SavedOptions
	rows, err := db.Query(ctx, `
 WITH origins AS (
   SELECT id FROM sources WHERE $2
   UNION SELECT 'web:'||host FROM sites WHERE $2 AND discovered_from='seed' AND status<>'hidden'
   UNION SELECT DISTINCT origin_source FROM resources WHERE $2 AND origin_source<>''
 )
 SELECT 'category',slug,name,sort FROM categories WHERE NOT ($1 AND (slug='adult' OR coalesce(parent,'')='adult'))
 UNION ALL SELECT 'origin',o.id,coalesce(nullif(s.name,''),regexp_replace(o.id,'^web:','')),0 FROM origins o LEFT JOIN sources s USING(id)
 UNION ALL SELECT DISTINCT 'provider',provider,provider,0 FROM resource_links WHERE $3
 ORDER BY 1,4,3,2`, hide, origins, legacyProviders)
	if err != nil {
		return opts, err
	}
	defer rows.Close()
	providers := make(map[string]string, len(linkid.ProviderNames))
	for code, name := range linkid.ProviderNames {
		providers[code] = name
	}
	for rows.Next() {
		var kind string
		var opt SavedOption
		if err := rows.Scan(&kind, &opt.Value, &opt.Label, nil); err != nil {
			return opts, err
		}
		switch kind {
		case "category":
			opts.Categories = append(opts.Categories, opt)
		case "origin":
			if ValidSavedOrigin(opt.Value) {
				opts.Origins = append(opts.Origins, opt)
			}
		case "provider":
			if providers[opt.Value] == "" && validSavedField(opt.Value, 120) {
				providers[opt.Value] = opt.Label
			}
		}
	}
	if err := rows.Err(); err != nil {
		return opts, err
	}
	for k, name := range providers {
		opts.Providers = append(opts.Providers, SavedOption{k, name})
	}
	slices.SortFunc(opts.Providers, func(a, b SavedOption) int { return strings.Compare(a.Value, b.Value) })
	for _, k := range []string{"unchecked", "valid", "invalid", "needs_code", "needs_login", "restricted", "unknown", "unsupported"} {
		opts.Checks = append(opts.Checks, SavedOption{k, CheckLabel(k)})
	}
	for _, dim := range classify.Sections["course"] {
		if dim.Key == "level" {
			for _, term := range dim.Terms {
				opts.Levels = append(opts.Levels, SavedOption{term.Tag, term.Tag})
			}
		}
	}
	return opts, nil
}

var savedSourceID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,259}$`)

func ValidSavedOrigin(v string) bool {
	return v == "" || (savedSourceID.MatchString(v) && !strings.HasSuffix(v, ":") && !strings.Contains(v, ".."))
}

func ValidSavedLevel(v string) bool {
	return v == "" || classify.DimensionOf("course", v) == "level"
}

func validSavedField(v string, maxBytes int) bool {
	return len(v) <= maxBytes && utf8.ValidString(v) && !strings.ContainsFunc(v, unicode.IsControl) && !textsearch.SensitiveKeyword(v)
}

var savedLanguageNames = map[string]string{
	"中文": "zh", "英文": "en", "英语": "en", "日文": "ja", "日语": "ja", "韩语": "ko", "韩文": "ko",
	"德语": "de", "法语": "fr", "西班牙语": "es", "俄语": "ru", "葡萄牙语": "pt", "意大利语": "it", "泰语": "th", "未知": "und",
}

// Older clients can send a comma-separated category section. No part of a
// compound condition may be silently ignored, even when the others are valid.
func (opts SavedOptions) Normalize(f Filter) (Filter, error) {
	f.Query = queryKey(f.Query)
	if f.Category != "" {
		if len(f.Category) > 120 {
			return f, ErrCriteria
		}
		parts := strings.Split(f.Category, ",")
		for i, c := range parts {
			parts[i] = opts.Categories.Resolve(strings.TrimSpace(c))
			if parts[i] == "" {
				return f, ErrCriteria
			}
		}
		f.Category = strings.Join(parts, ",")
	}
	for _, field := range []struct {
		ptr  *string
		opts SavedChoices
	}{{&f.OriginSource, opts.Origins}, {&f.Provider, opts.Providers}, {&f.Check, opts.Checks}, {&f.Level, opts.Levels}} {
		if *field.ptr != "" {
			value := field.opts.Resolve(strings.TrimSpace(*field.ptr))
			if value == "" {
				return f, ErrCriteria
			}
			*field.ptr = value
		}
	}
	if code := savedLanguageNames[f.ResourceLanguage]; code != "" {
		f.ResourceLanguage = code
	}
	if f.Year != "" {
		year, err := strconv.Atoi(f.Year)
		if err != nil || len(f.Year) != 4 || year < 1000 || year > 2999 {
			return f, ErrCriteria
		}
	}
	if f.ResourceLanguage != "und" && !ValidLanguage(f.ResourceLanguage) {
		return f, ErrCriteria
	}
	return f, nil
}

// Allow vocabulary terms with no hits yet, plus exact custom tags from the
// local library. Validate uncommon values with the existing tags GIN index.
func validateSavedTags(ctx context.Context, db savedDB, f Filter) error {
	for key, term := range map[string]string{"tag": f.Tag, "genre": f.Genre, "region": f.Region, "fmt": f.Format} {
		if term == "" {
			continue
		}
		known := (key == "tag" || key == "fmt") && slices.Contains([]string{"4K", "1080p", "720p", "2160p", "HDR", "杜比视界", "国语", "中字"}, term)
		for section := range classify.Sections {
			if dim := classify.DimensionOf(section, term); dim != "" && (dim == key || key == "tag") {
				known = true
				break
			}
		}
		if !known {
			var exists bool
			if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM resources WHERE tags @> ARRAY[$1::text])", term).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrCriteria
			}
		}
	}
	return nil
}
