package worker

import (
	"context"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
)

// Dimensions come from the local registry and bounded planner vocabulary.
func daily(ctx context.Context, db jobs.Querier, phase, source, lang, category string, sample bool, r netsearch.EngineReport, visible int) error {
	switch lang {
	case "en", "zh", "ja", "de", "it", "fr", "ko", "ru", "th", "es", "pt":
	default:
		lang = "und"
	}
	switch category {
	case "software", "video", "book", "course", "dataset", "music", "game", "document", "cloud", "code":
	default:
		category = "all"
	}
	_, err := db.Exec(ctx, `INSERT INTO discovery_daily(phase,source,lang,category,sample,runs,requests,pages,raw_candidates,parsed,added,visible,restricted,timeouts,unknown,elapsed_ms)
 VALUES($1,$2,$3,$4,$5,1,$6,$7,$8,$9,$10,$11,$12::int,$13::int,$14::int,$15)
 ON CONFLICT(day,phase,source,lang,category,sample) DO UPDATE SET
 runs=discovery_daily.runs+1,requests=discovery_daily.requests+excluded.requests,pages=discovery_daily.pages+excluded.pages,
 raw_candidates=discovery_daily.raw_candidates+excluded.raw_candidates,parsed=discovery_daily.parsed+excluded.parsed,
 added=discovery_daily.added+excluded.added,visible=discovery_daily.visible+excluded.visible,
 restricted=discovery_daily.restricted+excluded.restricted,timeouts=discovery_daily.timeouts+excluded.timeouts,
 unknown=discovery_daily.unknown+excluded.unknown,elapsed_ms=discovery_daily.elapsed_ms+excluded.elapsed_ms`,
		phase, source, lang, category, sample, r.Requests, r.Pages, r.Raw, r.Candidates, r.New, visible,
		countIf(r.Error == "access_restricted" || r.Error == "rate_limited"), countIf(r.Error == "timeout"),
		countIf(r.Error != "" && r.Error != "timeout" && r.Error != "access_restricted" && r.Error != "rate_limited"), int64(r.Took))
	return err
}
func countIf(v bool) int {
	if v {
		return 1
	}
	return 0
}
