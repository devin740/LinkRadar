package worker

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
)

// Local opt-in only. Never follow locators or download works from a CSV.
func (rt *Runtime) importBookCatalogs(ctx context.Context) error {
	dir := os.Getenv("LR_BOOK_CATALOG_DIR")
	if dir == "" {
		return nil
	}
	for _, publisher := range []string{"aozora", "gutenberg"} {
		path := filepath.Join(dir, publisher+".csv")
		st, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !st.Mode().IsRegular() || st.Size() > 128<<20 {
			return errors.New("invalid local catalog file")
		}
		stamp := fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), st.Size())
		var same bool
		if err = rt.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM catalog_imports WHERE publisher=$1 AND stamp=$2)", publisher, stamp).Scan(&same); err != nil {
			return err
		}
		if same {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		err = rt.importBooks(ctx, publisher, stamp, io.LimitReader(f, 128<<20))
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

var bookID = regexp.MustCompile(`^[0-9]{1,12}$`)

func (rt *Runtime) importBooks(ctx context.Context, publisher, stamp string, stream io.Reader) error {
	r := csv.NewReader(stream)
	header, err := r.Read()
	if err != nil {
		return err
	}
	idx := map[string]int{}
	for i, name := range header {
		idx[strings.TrimPrefix(strings.TrimSpace(name), "\ufeff")] = i
	}
	return pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "CREATE TEMP TABLE incoming_books(id text,title text,author text,reading text,rights text,page text,tokens text[],adult boolean) ON COMMIT DROP"); err != nil {
			return err
		}
		n, err := tx.CopyFrom(ctx, pgx.Identifier{"incoming_books"}, []string{"id", "title", "author", "reading", "rights", "page", "tokens", "adult"}, pgx.CopyFromFunc(func() ([]any, error) {
			for {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				row, err := r.Read()
				if err == io.EOF {
					return nil, nil
				}
				if err != nil {
					return nil, err
				}
				get := func(k string) string {
					if i, ok := idx[k]; ok {
						return strings.TrimSpace(row[i])
					}
					return ""
				}
				id, title, author, reading, rights, page := get("作品ID"), get("作品名"), get("姓")+get("名"), get("作品名読み"), get("作品著作権フラグ"), get("図書カードURL")
				if publisher == "gutenberg" {
					id, title, author, reading, rights = get("Text#"), get("Title"), get("Authors"), "", ""
					page = "https://www.gutenberg.org/ebooks/" + id
				} else {
					u, e := url.Parse(page)
					if e != nil || u.User != nil || u.Host != "www.aozora.gr.jp" || (u.Scheme != "https" && u.Scheme != "http") || !strings.HasPrefix(u.Path, "/cards/") || !strings.HasSuffix(u.Path, ".html") || u.RawQuery != "" || u.Fragment != "" {
						continue
					}
					u.Scheme = "https"
					page = u.String()
				}
				if !bookID.MatchString(id) || title == "" || len(title)+len(author)+len(reading) > 2000 || len(rights) > 256 || len(page) > 512 || !utf8.ValidString(title+author+reading) {
					continue
				}
				tokens := textsearch.DocTokens(title + " " + author + " " + reading)
				if len(tokens) == 0 {
					continue
				}
				adult := rt.Pipeline.Engine().Classify(classify.Input{Title: title}).Category == "adult"
				return []any{id, title, author, reading, rights, page, tokens, adult}, nil
			}
		}))
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("empty or unrecognized catalog")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO book_catalog(publisher,work_id,title,author,reading,rights,page,search_tsv,adult)
 SELECT DISTINCT ON (id,author) $1,id,title,author,reading,rights,page,array_to_tsvector(tokens),adult FROM incoming_books ORDER BY id,author,title
 ON CONFLICT(publisher,work_id,author) DO UPDATE SET title=excluded.title,reading=excluded.reading,rights=excluded.rights,page=excluded.page,search_tsv=excluded.search_tsv,adult=excluded.adult`, publisher); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO catalog_imports(publisher,stamp) VALUES($1,$2)
 ON CONFLICT(publisher) DO UPDATE SET stamp=excluded.stamp,seen_at=now()`, publisher, stamp)
		return err
	})
}
