package ingest

import (
	"context"
	"encoding/json"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// A direct file or ed2k file has an explicit name. A magnet's dn is only a
// display name, so never claim that we fetched the torrent's file list.
func inferFileMetadata(m *Meta, links []parsedLink) {
	if len(m.Files) > 0 {
		return
	}
	// linkid.Parse matches canonical paper landing pages by host and path.
	// A reference in a mixed collection does not describe the whole work.
	if m.UpstreamType == "" && len(links) > 0 && len(links) <= 100 {
		papers := true
		for _, p := range links {
			switch p.l.Provider {
			case "arxiv", "hal", "europepmc", "acl", "pmlr", "jmlr":
			default:
				papers = false
			}
		}
		if papers {
			m.UpstreamType = "release:paper"
			return
		}
	}
	for _, p := range links {
		var name string
		var size int64
		switch p.l.Provider {
		case linkid.Direct:
			name = linkid.FileName(p.l)
		case linkid.ED2K:
			parts := strings.SplitN(p.l.Canonical, "|", 5)
			if len(parts) == 5 {
				name, _ = url.PathUnescape(parts[2])
				size, _ = strconv.ParseInt(parts[3], 10, 64)
			}
		case linkid.Magnet:
			name, size = p.l.Magnet.DisplayName, p.l.Magnet.ExactLength
			if path.Ext(name) == "" || m.FilesCount > 1 {
				name = ""
			}
		}
		if size > 0 && m.Size == 0 && len(links) == 1 {
			m.Size = size
		}
		// A descriptor can have a useful compound suffix (e.g. .iso.torrent).
		// Keep its real name and never claim the torrent contents were inspected.
		if suffix := path.Ext(name); strings.EqualFold(suffix, ".torrent") {
			inner := path.Ext(strings.TrimSuffix(name, suffix))
			if p.l.Provider != linkid.Direct || !linkid.DirectExts[strings.TrimPrefix(strings.ToLower(inner), ".")] {
				continue
			}
		}
		if name != "" && utf8.ValidString(name) && !strings.ContainsRune(name, 0) {
			m.Files = append(m.Files, classify.File{Path: truncate(name, 300), Size: size})
			if len(m.Files) >= 100 {
				break
			}
		}
	}
}

// FillFileHints derives missing file facts on an existing row while the
// reclassification job holds its row lock. Preserve unrecognized JSON fields.
func FillFileHints(ctx context.Context, tx pgx.Tx, id int64, meta *Meta) error {
	if len(meta.Files) > 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT raw_uri FROM resource_links WHERE resource_id=$1
        AND status='active' ORDER BY id LIMIT 101`, id)
	if err != nil {
		return err
	}
	var links []parsedLink
	for rows.Next() {
		var uri string
		if err := rows.Scan(&uri); err != nil {
			rows.Close()
			return err
		}
		if l, err := linkid.Parse(uri); err == nil {
			links = append(links, parsedLink{l: l})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	before, previousType := meta.Size, meta.UpstreamType
	inferFileMetadata(meta, links)
	if len(meta.Files) == 0 && meta.Size == before && previousType == meta.UpstreamType {
		return nil
	}
	patch, _ := json.Marshal(Meta{Files: meta.Files, Size: meta.Size, UpstreamType: meta.UpstreamType})
	_, err = tx.Exec(ctx, `UPDATE resources SET meta=meta || $2::jsonb WHERE id=$1`, id, patch)
	return err
}
