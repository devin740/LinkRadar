package worker

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/shop"
)

// Rotate across client families and exact curated names. Do not hold
// a database connection during API requests or use user search keywords.
func (a *githubAdapter) refreshStore(ctx context.Context, opts fetch.Options, limit int) (int, error) {
	names := make([]string, 0, len(shop.Bundled))
	for _, app := range shop.Bundled {
		names = append(names, app.Repo)
	}
	rows, err := a.rt.Pool.Query(ctx, `WITH candidates AS MATERIALIZED (
  (SELECT id FROM repos WHERE NOT is_fork AND NOT archived AND license ~ '^(MIT|ISC|BSD-[23]-Clause|Apache-2.0|MPL-2.0|EPL-2.0|Unlicense|Zlib|(A|L)?GPL-[23][.][01](-only|-or-later)?)$'
   AND topics && ARRAY['desktop-app','desktop-application','electron-app','tauri-app','gui-application','android-app','macos-app','qt-app','desktop-client','windows-app','linux-app','desktop','electron','electronjs','tauri','qt5','qt6','swiftui','macos-utility','android-application','android-client','flutter-app','cross-platform-gui','windows-desktop','winui3','gtk4','appimage','desktop-gui','menubar-app','music-player','video-player','rss-reader','pdf-reader','file-manager','markdown-editor']
   ORDER BY stars DESC,id LIMIT 12000)
  UNION SELECT id FROM repos WHERE full_name=ANY($1::text[])
 )
 SELECT r.id,r.full_name,r.description,r.license,r.stars,r.topics
 FROM candidates c JOIN repos r USING(id) LEFT JOIN shop_releases s ON s.repo_id=c.id
 WHERE NOT r.archived AND NOT r.is_fork AND
 (s.checked_at IS NULL OR s.checked_at<now()-interval '7 days' OR
 (s.checked_at<now()-interval '24 hours' AND r.pushed_at>s.checked_at))
 ORDER BY s.checked_at NULLS FIRST,
  (r.topics && ARRAY['desktop-app','desktop-application','android-app','macos-app','gui-application','appimage','windows-app','linux-app','desktop-client']) DESC,
  r.stars DESC,r.id LIMIT $2`, names, limit)
	if err != nil {
		return 0, err
	}
	type candidate struct {
		id  int64
		app shop.App
	}
	var batch []candidate
	for rows.Next() {
		var c candidate
		b := &c.app
		if err = rows.Scan(&c.id, &b.Repo, &b.Description, &b.License, &b.Stars, &b.Topics); err != nil {
			rows.Close()
			return 0, err
		}
		_, b.Name, _ = strings.Cut(b.Repo, "/")
		for _, seed := range shop.Bundled {
			if strings.EqualFold(seed.Repo, b.Repo) {
				b.Name, b.Cat, b.Alt = seed.Name, seed.Cat, seed.Alt
				break
			}
		}
		batch = append(batch, c)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	opts.NoRedirect = true
	opts.Timeout = 12 * time.Second
	calls := 0
	for _, c := range batch {
		name := c.app.Repo
		if !validRepoPath.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, "/.") {
			continue
		}
		if len(opts.Header["Authorization"]) == 0 {
			if a.rt.Search == nil || a.rt.Search.ReserveRelease(ctx) != nil {
				break
			}
		}
		calls++
		resp, e := a.rt.Fetch.Do(ctx, "https://api.github.com/repos/"+name+"/releases/latest", opts)
		var data []byte
		if e != nil {
			var fe *fetch.Error
			if !errors.As(e, &fe) || fe.Status != 404 {
				return calls, e
			}
		} else {
			var r shop.Release
			if err = json.Unmarshal(resp.Body, &r); err != nil {
				return calls, err
			}
			if item, ok := shop.Build(c.app, r); ok {
				data, err = json.Marshal(item)
				if err != nil {
					return calls, err
				}
			}
		}
		_, err = a.rt.Pool.Exec(ctx, `INSERT INTO shop_releases(repo_id,app) VALUES($1,$2) ON CONFLICT(repo_id) DO UPDATE SET checked_at=now(),app=excluded.app`, c.id, data)
		if err != nil {
			return calls, err
		}
	}
	return calls, nil
}
