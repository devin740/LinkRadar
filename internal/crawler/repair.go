package crawler

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// RepairCatalog consumes an operator-supplied snapshot. Match both the exact
// source page and the stable link identity. Never create records from the dump.
func RepairCatalog(ctx context.Context, pool *pgxpool.Pool, page string, input io.Reader) (int, error) {
	u, err := url.Parse(page)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return 0, errors.New("invalid catalog URL")
	}
	limited := &io.LimitedReader{R: input, N: 8 << 20}
	doc, err := goquery.NewDocumentFromReader(limited)
	if err != nil || limited.N == 0 {
		return 0, errors.New("invalid or oversized catalog")
	}
	var providers, ids, names []string
	for _, f := range linkid.ExtractPage(doc.Selection, u) {
		switch f.Link.Provider {
		case linkid.Direct, linkid.GDrive, linkid.Dropbox:
		default:
			continue
		}
		if f.RowTitle == "" {
			continue
		}
		name := itemLabel(f)
		if name == "" || name != cleanLabel(f.RowTitle) {
			continue
		}
		providers = append(providers, f.Link.Provider)
		ids = append(ids, f.Link.Identity)
		names = append(names, name)
	}
	if len(ids) == 0 {
		return 0, errors.New("no catalog rows with titles")
	}
	n := 0
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `SELECT l.resource_id,min(x.name)
FROM unnest($1::text[],$2::text[],$3::text[]) AS x(provider,identity,name)
JOIN resource_links l ON l.provider=x.provider AND l.identity=x.identity AND l.status='active'
JOIN link_occurrences o ON o.link_id=l.id AND o.page_url=$4
GROUP BY l.resource_id HAVING count(DISTINCT x.name)=1 ORDER BY 1`, providers, ids, names, page)
		if e != nil {
			return e
		}
		type match struct {
			ID   int64
			Name string
		}
		found, e := pgx.CollectRows(rows, pgx.RowToStructByPos[match])
		if e != nil {
			return e
		}
		for _, m := range found {
			tag, e := tx.Exec(ctx, `UPDATE resources SET title=$2,name_key=$3 WHERE id=$1 AND origin_source LIKE 'web:%'
 AND lower(btrim(title)) ~ '^\.?(epub|mobi|azw3|pdf|djvu|cbz|fb2|cbr)$'
 AND NOT ('title'=ANY(manual_locks)) AND status='published' AND NOT is_test_data`, m.ID, strings.TrimSpace(m.Name), textsearch.NameKey(m.Name))
			if e != nil {
				return e
			}
			if tag.RowsAffected() == 1 {
				if e := ingest.UpdateSearchVector(ctx, tx, m.ID); e != nil {
					return e
				}
				n++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}
