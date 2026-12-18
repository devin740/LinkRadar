package crawler

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

func fileAction(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "source code", "local copy", "high-quality", "low-quality", "download source", "original file", "mirror", "source archive":
		return true
	}
	return false
}

func itemLabel(f linkid.Found) string {
	choices := []string{f.RowTitle}
	if f.Link.Magnet != nil {
		choices = append(choices, f.Link.Magnet.DisplayName)
	}
	if f.Link.Provider == linkid.ED2K {
		file := strings.SplitN(f.Link.Canonical, "|", 4)
		if len(file) == 4 {
			if name, err := url.PathUnescape(file[2]); err == nil {
				choices = append(choices, name)
			}
		}
	}
	choices = append(choices, f.Label)
	if f.Link.Provider == linkid.Direct && (fileAction(f.Label) || fileAction(f.RowTitle) || reFormatLabel.MatchString(strings.TrimSpace(f.Label)) && f.Label != "") {
		choices = append(choices, linkid.FileName(f.Link))
	}
	for _, v := range choices {
		s := cleanLabel(v)
		n := utf8.RuneCountInString(s)
		low := strings.ToLower(s)
		if n < 2 || n > 200 || genericLabel[low] || f.Link.Provider == linkid.Direct && fileAction(s) || downloadAction.MatchString(s) || strings.HasPrefix(low, "ed2k:") || strings.HasPrefix(low, "http") || reVersionOnly.MatchString(s) || reNavTitle.MatchString(s) || reFormatLabel.MatchString(s) {
			continue
		}
		switch low {
		case "magnet", "magnet link", "torrent", "磁力", "磁链", "复制", "复制链接", "详情", "网盘链接", "夸克", "百度", "保存到网盘":
			continue
		}
		return s
	}
	return ""
}

func pageCandidates(it item, site siteInfo, links []linkid.Found, m pageMeta) []ingest.Candidate {
	title := workTitle(m)
	if title == "" || genericLabel[strings.ToLower(title)] {
		title = it.Host
	}
	hint := resourceHint[site.Category]
	// Detect even a short result table. A normal detail page containing
	// several mirrors stays together unless there are distinct row headings.
	rows := map[int]bool{}
	magnets := 0
	for _, f := range links {
		if f.RowTitle != "" && itemLabel(f) != "" {
			rows[f.Row] = true
		}
		if f.Link.Magnet != nil {
			magnets++
		}
	}
	listing := title == it.Host || it.IsHome || reListingPath.MatchString(it.URL) || reNavTitle.MatchString(title) || len(rows) > 1 || magnets > 1 && m.H1 == "" || len(links) > 6
	var out []ingest.Candidate
	byLabel := map[string]int{}
	byKey := map[string]int{}
	for _, f := range links {
		label := itemLabel(f)
		name, key, desc, h := title, it.URL, m.Description, hint
		meta := ingest.Meta{PageLanguage: m.Lang}
		aspect := "resource"
		if f.AudioWork != "" {
			aspect, h = "audio", "有声书"
			if label == "" {
				label = linkid.FileTitle(f.Link)
			}
			label = f.AudioWork + " · " + label
		}
		for _, code := range f.ResourceLanguages {
			meta.Languages = append(meta.Languages, ingest.LanguageEvidence{Aspect: aspect, Language: code, Source: "distribution_language", Confidence: 90})
		}
		edition := publisherLanguage(f)
		if edition != "" {
			label, meta = publisherItem(f, edition)
			meta.PageLanguage = m.Lang
			h = "数据集"
		}
		if edition != "" || f.AudioWork != "" || len(f.ResourceLanguages) > 0 && label != "" && len(links) > 1 || listing || magnets > 1 && label != "" {
			if label == "" {
				continue
			}
			name, desc = label, ""
			group := fmt.Sprintf("%d:%s", f.Row, strings.ToLower(label))
			// Different hashes may have the same display name.
			if f.Link.Magnet != nil {
				group = "hash:" + f.Link.Identity
			}
			// Item identity must survive sorting, inserted rows and pagination.
			sum := sha256.Sum256([]byte(f.Link.Provider + "\x00" + f.Link.Identity))
			key = fmt.Sprintf("link:%x", sum[:16])
			if h == "" {
				h = directHint([]linkid.Found{f})
			}
			if j, ok := byLabel[group]; ok {
				key = out[j].ItemKey
			} else {
				byLabel[group] = len(out)
			}
		} else {
			if desc == "" {
				desc = m.Text
			}
			if h == "" {
				h = directHint(links)
			}
			if len(links) == 1 && label != "" && (it.IsHome || m.H1 == "" && f.Link.Magnet != nil) {
				name = label
			}
		}
		link := ingest.CandidateLink{VerifiedAttachment: f.Evidence == "verified_distribution", URI: f.Link.Raw, Code: f.Code, CodeEvidence: f.CodeEvidence, Evidence: "crawler_" + f.Evidence, Label: cut(f.Label, 80)}
		if j, ok := byKey[key]; ok {
			if out[j].SourceCategory == "" && h != "" {
				out[j].SourceCategory = h
			}
			out[j].Links = append(out[j].Links, link)
			continue
		}
		byKey[key] = len(out)
		out = append(out, ingest.Candidate{SourceID: "web:" + it.Host, ItemKey: key, PageURL: it.URL, Title: name, Meta: meta, Description: cut(desc, 1000), SourceCategory: h, Links: []ingest.CandidateLink{link}})
	}
	return out
}
