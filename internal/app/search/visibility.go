package search

import "github.com/devin740/LinkRadar/internal/classify"

// PublicVisibility assumes a resources relation aliased as r. The anti-join
// allows both point lookups and a hash join for library-wide counts, even
// if a large imported exclusion list no longer fits in work_mem.
func PublicVisibility(hideAdult bool) string {
	if hideAdult {
		return "(r.category <> 'adult' AND NOT EXISTS (SELECT FROM resource_content_flags f WHERE f.resource_id=r.id))"
	}
	return "NOT EXISTS (SELECT FROM resource_content_flags f WHERE f.resource_id=r.id AND f.rating='spam')"
}

func cardRating(title, kind, filename string) classify.Rating {
	in := classify.Input{Title: title, UpstreamType: kind}
	if filename != "" {
		in.Files = []classify.File{{Path: filename}}
	}
	return classify.ContentRating(in)
}

// Old backups may predate the sparse flags. Recheck only the selected cards,
// including the representative filename and individual members of each work.
func (l *Listing) filterLegacy(hideAdult bool) {
	keep := func(c Card) bool {
		return !(hideAdult && c.Category == "adult") && !c.contentRating.Hidden(hideAdult)
	}
	total, grouped := l.Total, l.Groups > 0
	out := l.Cards[:0]
	for _, c := range l.Cards {
		if len(c.Members) > 0 {
			members := c.Members[:0]
			for _, m := range c.Members {
				if keep(m) {
					members = append(members, m)
				} else {
					l.Total--
					l.LinkCount -= m.Active
				}
			}
			if len(members) == 0 {
				l.Groups--
				continue
			}
			if len(members) != len(c.Members) {
				c = members[0]
				if len(members) > 1 {
					c.Members = members
				}
			}
		} else if !keep(c) {
			l.Total--
			if l.Groups > 0 {
				l.Groups--
				l.LinkCount -= c.Active
			}
			continue
		}
		out = append(out, c)
	}
	l.Cards = out
	l.Total = max(0, l.Total)
	l.LinkCount = max(0, l.LinkCount)
	if l.Total != total && !l.Capped {
		n := l.Total
		if grouped {
			n = max(0, l.Groups)
		}
		l.Pages = (n + l.Filter.PerPage - 1) / l.Filter.PerPage
	}
}
