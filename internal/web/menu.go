package web

import (
	"context"
	"net/url"
	"time"
)

// RepoURL is the project's source repository (header GitHub icon).
const RepoURL = "https://github.com/devin740/LinkRadar"

// MenuItem is one entry of the top navigation. Children are the dropdown's category columns
// (with their own Children for real trees: 网址, 代码); Groups are the section's facet rows
// (题材 / 地区 / 用途 …), listed once for the whole section rather than under every column.
type MenuItem struct {
	Key, Name, Href string
	NameEN          string // own English name (code taxonomy); otherwise Name is translated
	Count           int
	Children        []MenuItem
	Groups          []MenuGroup
}

// MenuGroup is one facet row in a dropdown.
type MenuGroup struct {
	Label string
	Items []MenuItem
}

// menu builds the top navigation from the live category trees (cached).
func (s *Server) menu(ctx context.Context) []MenuItem {
	hide := s.st(ctx).HideAdult
	key := "menu"
	if hide {
		key = "menu:filtered"
	}
	// The first page needs the category links immediately. Build the optional
	// facet, website and project dropdowns once in the background.
	full := loadCached(s, key, 5*time.Minute, false, func(ctx context.Context) ([]MenuItem, error) {
		return s.buildMenu(ctx, hide, true)
	})
	if full != nil {
		return full
	}
	// Never block a cold public page on the entire category tree. When
	// counts are not ready, render the same destinations without submenus.
	basic, _ := s.buildMenu(ctx, hide, false)
	return basic
}

func (s *Server) buildMenu(ctx context.Context, hide, details bool) ([]MenuItem, error) {
	cats := publicTree(s.loadCategoryCounts("", details), hide)
	byTop := map[string]CategoryCount{}
	for _, c := range cats {
		byTop[c.Slug] = c
	}
	var out []MenuItem
	for _, sec := range sections {
		it := MenuItem{Key: sec.Slug, Name: sec.Name, Href: "/c/" + sec.Slug}
		for _, slug := range sec.Cats {
			top, ok := byTop[slug]
			if !ok {
				continue
			}
			it.Count += top.Count
			kids := top.Children
			if len(sec.Cats) > 1 { // virtual section (文件): its member categories are the entries
				kids = []CategoryCount{top}
			}
			for _, ch := range kids {
				if ch.Count > 0 || ch.Slug == "adult" {
					it.Children = append(it.Children, MenuItem{Key: ch.Slug, Name: ch.Name, Href: "/c/" + ch.Slug, Count: ch.Count})
				}
			}
		}
		if details {
			for _, g := range s.facetGroups(ctx, sectionFor(sec.Slug), publicMembers(sec.Cats, hide), "") {
				mg := MenuGroup{Label: g.Label}
				for i, v := range g.Values {
					if i >= 14 {
						break
					}
					mg.Items = append(mg.Items, MenuItem{Key: v.Value, Name: v.Value, Href: "/c/" + sec.Slug + "?" + g.Key + "=" + url.QueryEscape(v.Value), Count: v.Count})
				}
				it.Groups = append(it.Groups, mg)
			}
		}
		out = append(out, it)
		if sec.Slug == "software" {
			out = append(out, MenuItem{Key: "apps", Name: "开源软件商店", Href: "/apps"})
			if details {
				out = append(out, s.codeMenu(ctx))
			} else {
				out = append(out, MenuItem{Key: "code", Name: "代码", Href: "/code"})
			}
		}
	}
	sites := MenuItem{Key: "sites", Name: "网址", Href: "/sites"}
	if !details {
		return append(out, sites), nil
	}
	for _, c := range s.siteCategories(ctx, true) {
		if c.Count == 0 && c.Slug != "adult" {
			continue
		}
		col := MenuItem{Key: c.Slug, Name: c.Name, Href: "/sites?cat=" + url.QueryEscape(c.Slug), Count: c.Count}
		for i, ch := range c.Children {
			if ch.Count == 0 || i >= 8 {
				continue
			}
			col.Children = append(col.Children, MenuItem{Key: ch.Slug, Name: ch.Name, Href: "/sites?cat=" + url.QueryEscape(ch.Slug), Count: ch.Count})
		}
		sites.Children = append(sites.Children, col)
		sites.Count += c.Count
	}
	out = append(out, sites)
	return out, nil
}

// codeMenu is 代码: the 14 areas as columns with their groups beneath.
func (s *Server) codeMenu(ctx context.Context) MenuItem {
	code := MenuItem{Key: "code", Name: "代码", Href: "/code", Count: s.codeCounts(ctx)[""]}
	en := map[string]string{}
	for _, c := range s.codeTree(ctx, "", "en") {
		en[c.Slug] = c.Name
		for _, k := range c.Children {
			en[k.Slug] = k.Name
		}
	}
	for _, top := range s.codeTree(ctx, "", "zh-CN") {
		col := MenuItem{Key: top.Slug, Name: top.Name, NameEN: en[top.Slug], Href: "/code?cat=" + top.Slug, Count: top.Count}
		for _, ch := range top.Children {
			col.Children = append(col.Children, MenuItem{Key: ch.Slug, Name: ch.Name, NameEN: en[ch.Slug], Href: "/code?cat=" + ch.Slug, Count: ch.Count})
		}
		code.Children = append(code.Children, col)
	}
	return code
}
