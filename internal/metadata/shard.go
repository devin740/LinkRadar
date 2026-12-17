package metadata

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"
)

type Credit struct{ Repository, Rights, Attribution string }

var workKey = regexp.MustCompile(`^/works/OL[1-9][0-9]{0,14}W$`)
var androidKey = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$`)

// ReadShard consumes one pre-verified, newline-delimited metadata partition.
// Input is never executed and never supplies a fetch target. A bad record
// aborts this partition before publication, even after valid rows.
func (f Feed) ReadShard(ctx context.Context, r io.Reader) ([]Document, map[string]Credit, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 65536), 1<<20)
	var docs []Document
	credits := map[string]Credit{}
	n := 0
	for scanner.Scan() {
		n++
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if n > 10000 {
			return nil, nil, errFormat
		}
		line := scanner.Text()
		var d Document
		var c Credit
		switch f.ID {
		case "openlib":
			fields := strings.SplitN(line, "\t", 5)
			if len(fields) != 5 || fields[0] != "/type/work" || !workKey.MatchString(fields[1]) {
				return nil, nil, errFormat
			}
			var m struct{ Key, Title string }
			if json.Unmarshal([]byte(fields[4]), &m) != nil || m.Key != fields[1] {
				return nil, nil, errFormat
			}
			d = Document{"https://openlibrary.org" + m.Key, clean(m.Title, 240), "Open Library", "https://openlibrary.org" + m.Key, ""}
		case "fdroid":
			// Split packages from an externally verified v2 index. Never consume
			// package archives, signature material or download addresses here.
			var m struct {
				PackageName string
				Metadata    struct {
					Name                map[string]string
					License, AuthorName string
				}
			}
			if json.Unmarshal([]byte(line), &m) != nil || !androidKey.MatchString(m.PackageName) || len(m.PackageName) > 200 {
				return nil, nil, errFormat
			}
			name := m.Metadata.Name["en-US"]
			if name == "" {
				name = m.PackageName
			}
			c = Credit{Rights: clean(m.Metadata.License, 100), Attribution: clean(m.Metadata.AuthorName, 120)}
			d = Document{m.PackageName, clean(name, 240), clean(m.PackageName+" "+c.Rights, 160), "https://f-droid.org/packages/" + m.PackageName + "/", ""}
		case "datacite", "openalex", "crossref", "winget":
			var record struct {
				Locations []struct {
					Source  struct{ ID string }
					License string
				}
				Relationships struct {
					Client struct{ Data struct{ ID string } }
				}
				Publisher string
			}
			if json.Unmarshal([]byte(line), &record) != nil {
				return nil, nil, errFormat
			}
			key := map[string]string{"datacite": "data", "openalex": "results", "crossref": "items"}[f.ID]
			raw := "[" + line + "]"
			if key != "" {
				raw = "{\"" + key + "\":" + raw + "}"
			}
			if f.ID == "crossref" {
				raw = "{\"message\":" + raw + "}"
			}
			batch, e := f.Parse(ctx, []byte(raw))
			if e != nil || len(batch) != 1 {
				return nil, nil, errFormat
			}
			d = batch[0]
			c.Attribution = clean(d.Byline, 120)
			if f.ID == "datacite" {
				c.Repository = record.Relationships.Client.Data.ID
			}
			if f.ID == "openalex" {
				for _, loc := range record.Locations {
					if strings.HasPrefix(loc.Source.ID, "https://openalex.org/S") {
						c.Repository = strings.TrimPrefix(loc.Source.ID, "https://openalex.org/")
						c.Rights = clean(loc.License, 100)
						break
					}
				}
			}
			if c.Repository != "" && (!repoID.MatchString(c.Repository) || len(c.Repository) > 100) {
				return nil, nil, errFormat
			}
		default:
			return nil, nil, errFormat
		}
		if d.Title == "" {
			return nil, nil, errFormat
		}
		if _, exists := credits[d.Key]; !exists {
			docs = append(docs, d)
			credits[d.Key] = c
		}
	}
	if scanner.Err() != nil || len(docs) == 0 {
		return nil, nil, errFormat
	}
	return docs, credits, nil
}
