// Package registry imports inert descriptions. Only compiled adapters can own jobs.
package registry

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var aliases = map[string][]string{
	"tcsv": {"search-hashcsv"}, "fig": {"meta-fig"}, "at": {"meta-academic", "academic-rss"}, "guten": {"meta-gutenberg"}, "brew": {"meta-cask", "meta-formula"}, "ny": {"search-hashrows", "hashrows-rss"}, "iac": {"search-archive"}, "github": {"github", "search-releases"}, "dta": {"meta-datacite"}, "oalex": {"meta-openalex"}, "cross": {"meta-crossref"}, "podki": {"meta-kiwix"}, "foss": {"meta-fdroid"}, "fossbt": {"meta-fossbt"}, "hashindex": {"search-hashindex"}, "hashquery": {"search-hashquery", "meta-hashquery"},
}
var key = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

type Record struct {
	ID, Name, Homepage, Group, Category, Locale, Mode, API, Priority string
	Providers                                                        []struct{ Source, ID string }
}
type Change struct {
	Batch                                    int64
	Total, Added, Updated, Locked, Unchanged int
	Groups, Modes, Providers                 map[string]int
	Changed                                  []string
}

func Import(ctx context.Context, p *pgxpool.Pool, rd io.Reader, apply bool) (c Change, err error) {
	const limit = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(rd, limit+1))
	var in struct {
		Schema  string
		Records []json.RawMessage
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &in) != nil || in.Schema != "LinkRadar.source-catalog/1.0" || len(in.Records) == 0 {
		return c, errors.New("invalid source catalog")
	}
	c.Groups = map[string]int{}
	c.Modes = map[string]int{}
	c.Providers = map[string]int{}
	err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7427301)`); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT external_id,record,coalesce(locked,false) FROM registry_current LEFT JOIN registry_override USING(external_id)`)
		if e != nil {
			return e
		}
		previous := map[string]string{}
		locks := map[string]bool{}
		for rows.Next() {
			var id string
			var b []byte
			var lock bool
			if e = rows.Scan(&id, &b, &lock); e != nil {
				rows.Close()
				return e
			}
			previous[id] = canonical(b)
			locks[id] = lock
		}
		if e = rows.Err(); e != nil {
			return e
		}
		seen := map[string]bool{}
		var changes [][]any
		for _, data := range in.Records {
			var r Record
			if json.Unmarshal(data, &r) != nil || !key.MatchString(r.ID) || seen[r.ID] || len(r.Mode) != 1 || !strings.Contains("FBIQPVXO", r.Mode) || len(data) > 256<<10 {
				return fmt.Errorf("invalid or duplicate source at %d", c.Total+1)
			}
			u, e := url.Parse(r.Homepage)
			if e != nil || u.User != nil || r.Homepage != "" && (u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https") {
				return fmt.Errorf("invalid homepage %s", r.ID)
			}
			for _, v := range r.Providers {
				if !key.MatchString(v.ID) || v.Source != "DataCite" && v.Source != "OpenAlex" {
					return fmt.Errorf("invalid provider %s", r.ID)
				}
				c.Providers[v.Source]++
			}
			seen[r.ID] = true
			c.Total++
			c.Groups[r.Group]++
			c.Modes[r.Mode]++
			b := canonical(data)
			if locks[r.ID] {
				c.Locked++
				continue
			}
			if old, exists := previous[r.ID]; !exists {
				c.Added++
			} else if old == b {
				c.Unchanged++
				continue
			} else {
				c.Updated++
			}
			c.Changed = append(c.Changed, r.ID)
			binds := aliases[r.ID]
			if binds == nil {
				binds = []string{}
				switch r.ID {
				case "tvmaze", "updatesfeed", "pypi", "openlib", "npm", "gitlab", "codeberg", "winget", "crates", "zen", "commons", "mods", "librivox", "ruby", "pub", "arxiv":
					binds = []string{"meta-" + r.ID}
				}
			}
			changes = append(changes, []any{r.ID, 0, b, strings.ToLower(u.Hostname()), binds})
		}
		if !apply || len(changes) == 0 {
			return nil
		}
		if e = tx.QueryRow(ctx, `INSERT INTO registry_batches(digest) VALUES($1) RETURNING id`, fmt.Sprintf("%x", sha256.Sum256(raw))).Scan(&c.Batch); e != nil {
			return e
		}
		for _, v := range changes {
			v[1] = c.Batch
		}
		_, e = tx.CopyFrom(ctx, pgx.Identifier{"registry_versions"}, []string{"external_id", "batch", "record", "host", "bindings"}, pgx.CopyFromRows(changes))
		return e
	})
	return
}
func canonical(b []byte) string {
	var obj map[string]any
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	if dec.Decode(&obj) != nil {
		return ""
	}
	buf, _ := json.Marshal(obj)
	return string(buf)
}
func Run(ctx context.Context, p *pgxpool.Pool, args []string, rd io.Reader, w io.Writer) error {
	if len(args) == 1 && (args[0] == "apply" || args[0] == "dry-run") {
		c, e := Import(ctx, p, rd, args[0] == "apply")
		if e != nil {
			return e
		}
		return json.NewEncoder(w).Encode(c)
	}
	if len(args) == 2 && args[0] == "withdraw" {
		id, e := strconv.ParseInt(args[1], 10, 64)
		if e != nil {
			return e
		}
		return pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7427301)`); e != nil {
				return e
			}
			tag, e := tx.Exec(ctx, `UPDATE registry_batches SET withdrawn_at=now() WHERE id=$1 AND withdrawn_at IS NULL`, id)
			if e == nil && tag.RowsAffected() != 1 {
				return errors.New("unknown or withdrawn batch")
			}
			return e
		})
	}
	if len(args) == 2 && (args[0] == "lock" || args[0] == "unlock") {
		_, e := p.Exec(ctx, `INSERT INTO registry_override(external_id,locked) SELECT external_id,$2 FROM registry_current WHERE external_id=$1 ON CONFLICT(external_id) DO UPDATE SET locked=excluded.locked`, args[1], args[0] == "lock")
		return e
	}
	return errors.New("registry dry-run|apply < catalog.json, withdraw BATCH, lock|unlock ID")
}
