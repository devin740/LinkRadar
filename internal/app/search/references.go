package search

import (
	"context"
	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/settings"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"slices"
)

// References are publisher metadata. They are never counted as downloadable links.
func References(ctx context.Context, pool *pgxpool.Pool, st settings.Settings, f Filter, scope string) ([]netsearch.Reference, error) {
	// Offline records are metadata only. Never consult book_catalog for
	// a foreground online task, even when every source returned zero hits.
	refsSQL := ""
	var params []any
	if f.TaskID != "" && st.AutoPublish {
		refsSQL = `SELECT DISTINCT title,page,rights,variant FROM search_references WHERE task_id=$1 AND version<=$2 AND NOT ($3 AND adult) AND ($4='' OR engine=$4) ORDER BY variant,title,page LIMIT 12`
		params = []any{f.TaskID, f.Version, st.HideAdult, f.Engine}
	} else if scope == "offline" && st.AutoPublish && !textsearch.ParseFilters(f.Query).Advanced() && !textsearch.ParseQuery(f.Query).Empty() && f.Category == "" && f.Provider == "" && f.Check == "" {
		refsSQL = `SELECT title||' · '||author,page,rights,0 FROM book_catalog WHERE search_tsv @@ $1::tsquery AND NOT ($2 AND adult) ORDER BY title,page,author LIMIT 12`
		params = []any{textsearch.ParseQuery(f.Query).TSQuery(), st.HideAdult}
	}
	if refsSQL == "" {
		return nil, nil
	}
	rows, err := pool.Query(ctx, refsSQL, params...)
	if err != nil {
		return nil, err
	}
	refs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (netsearch.Reference, error) {
		var ref netsearch.Reference
		err := row.Scan(&ref.Title, &ref.Page, &ref.Rights, &ref.Variant)
		return ref, err
	})
	return slices.DeleteFunc(refs, func(ref netsearch.Reference) bool { return classify.TitleRating(ref.Title).Hidden(st.HideAdult) }), err
}
