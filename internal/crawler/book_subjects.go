package crawler

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Older imports stored just the author. Reuse the local publisher feed during
// the rules pass without scheduling a request per title. Keep only subjects
// keyed by the publisher's immutable ebook number.
type BookSubjects struct {
	mu       sync.Mutex
	until    time.Time
	subjects map[string]string
}

func (b *BookSubjects) Enrich(ctx context.Context, tx pgx.Tx, key, desc string) (string, error) {
	number, ok := strings.CutPrefix(key, "https://www.gutenberg.org/ebooks/")
	if !ok || !bookNumber.MatchString(number) || !strings.HasPrefix(desc, "Project Gutenberg #"+number+" · ") || strings.Count(desc, " · ") != 1 {
		return desc, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if time.Now().After(b.until) {
		var data []byte
		err := tx.QueryRow(ctx, "SELECT body FROM publisher_manifests WHERE url=$1", pgBooks).Scan(&data)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return desc, err
		}
		b.subjects = readSubjects(data)
		b.until = time.Now().Add(30 * time.Minute)
	}
	if subject := b.subjects[number]; subject != "" && utf8.RuneCountInString(desc)+utf8.RuneCountInString(subject) < 3900 {
		return desc + " · " + subject, nil
	}
	return desc, nil
}

func readSubjects(b []byte) map[string]string {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	defer gz.Close()
	limited := &io.LimitedReader{R: gz, N: 48 << 20}
	r := csv.NewReader(limited)
	r.FieldsPerRecord = 9
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil || header[0] != "Text#" || header[6] != "Subjects" {
		return nil
	}
	m := map[string]string{}
	for {
		row, e := r.Read()
		if e == io.EOF && limited.N > 0 {
			return m
		}
		if e != nil {
			return nil
		}
		if row[1] == "Text" && bookNumber.MatchString(row[0]) && row[6] != "" && len(row[6]) <= 1600 && utf8.ValidString(row[6]) && !strings.ContainsRune(row[6], 0) {
			m[strings.Clone(row[0])] = strings.Join(strings.Fields(row[6]), " ")
		}
	}
}
