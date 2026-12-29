// Package store supplies the same release catalog and filters to Web and Desktop.
package store

import (
	"context"
	"encoding/json"
	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/shop"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5/pgxpool"
	"sort"
	"strings"
)

var appCategories = map[string]string{
	"video": "影视", "music": "音乐", "design": "设计", "office": "办公", "notes": "笔记与协作", "security": "安全", "files": "文件管理", "community": "社交", "dev": "开发工具", "games": "游戏", "tools": "系统工具", "education": "教育", "science": "自然科学",
}
var systems = []string{"Windows", "macOS", "Linux", "Android"}

type Card struct {
	shop.App
	Category, Icon, Initial string
	Choices                 []shop.Package
	Selected                shop.Package
	Tags                    []string
}

// Multiple means the user must choose an architecture or package format.
func (c Card) Multiple(os string) bool {
	found := false
	for _, pkg := range c.Packages {
		if pkg.OS == os {
			if found {
				return true
			}
			found = true
		}
	}
	return false
}

type appFilter struct {
	Key, Label string
	Count      int
}
type Page struct {
	HasRepository               bool
	SoftwareMatches, AllMatches string
	OS, Category, Search        string
	Filters                     []appFilter
	Systems                     []string
	Apps                        []Card
	Detail                      *Card
	Page, Pages, Size, Total    int
}

func Load(ctx context.Context, pool *pgxpool.Pool) ([]shop.App, error) {
	list := make(map[string]shop.App)
	for _, a := range shop.Bundled {
		list[strings.ToLower(a.Repo)] = a
	}
	rows, err := pool.Query(ctx, `SELECT r.full_name,r.stars,r.archived OR r.is_fork,s.app,r.license
 FROM shop_releases s JOIN repos r ON r.id=s.repo_id ORDER BY r.stars DESC LIMIT 4000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var repo, spdx string
		var stars int
		var hidden bool
		var raw []byte
		if err = rows.Scan(&repo, &stars, &hidden, &raw, &spdx); err != nil {
			return nil, err
		}
		key := strings.ToLower(repo)
		var a shop.App
		if hidden || raw == nil || !shop.OpenLicense(spdx) {
			delete(list, key)
			continue
		}
		if json.Unmarshal(raw, &a) != nil || !strings.EqualFold(a.Repo, repo) || appCategories[a.Cat] == "" {
			continue
		}
		valid := a.Packages[:0]
		for _, p := range a.Packages {
			if a.ValidAsset(p) {
				valid = append(valid, p)
			}
		}
		if len(valid) == 0 {
			continue
		}
		a.Packages = valid
		a.License = spdx
		a.Stars = stars
		list[key] = a
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	result := make([]shop.App, 0, len(list))
	for _, a := range list {
		result = append(result, a)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Stars != b.Stars {
			return a.Stars > b.Stars
		}
		return a.Repo < b.Repo
	})
	return result, nil
}
func cardFor(a shop.App, os string) Card {
	card := Card{App: a, Category: appCategories[a.Cat], Icon: Icons[a.Repo], Tags: a.Topics[:min(len(a.Topics), 3)]}
	for _, r := range a.Name {
		card.Initial = strings.ToUpper(string(r))
		break
	}
	for _, system := range systems {
		for _, p := range a.Packages {
			if p.OS == system {
				card.Choices = append(card.Choices, p)
				if os == system || os == "" && card.Selected.OS == "" {
					card.Selected = p
				}
				break
			}
		}
	}
	return card
}

func Browse(apps []shop.App, lang, os, category, query string, page, size int) Page {
	v := Page{Systems: systems, OS: os, Category: category, Search: strings.TrimSpace(query), Size: max(1, min(size, 200))}
	words := strings.Fields(textsearch.Normalize(v.Search))
	counts := map[string]int{}
	for _, a := range apps {
		if len(words) > 0 {
			label := appCategories[a.Cat]
			terms := textsearch.Normalize(strings.Join([]string{a.Name, a.Repo, a.Alt, label, i18n.T(lang, label), a.Cat, a.Description, a.License, strings.Join(a.Topics, " ")}, " "))
			matched := true
			for _, w := range words {
				if !strings.Contains(terms, w) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		c := cardFor(a, v.OS)
		if c.Selected.OS == "" {
			continue
		}
		counts[a.Cat]++
		if v.Category == "" || a.Cat == v.Category {
			v.Apps = append(v.Apps, c)
		}
	}
	for _, k := range []string{"video", "music", "design", "office", "notes", "files", "security", "community", "dev", "games", "tools", "education", "science"} {
		if counts[k] > 0 {
			v.Filters = append(v.Filters, appFilter{k, appCategories[k], counts[k]})
		}
	}
	v.Total = len(v.Apps)
	v.Pages = max(1, (v.Total+v.Size-1)/v.Size)
	v.Page = min(v.Pages, max(1, page))
	v.Apps = v.Apps[(v.Page-1)*v.Size : min(v.Total, v.Page*v.Size)]

	return v
}
func Detail(apps []shop.App, repo string) *Card {
	for _, a := range apps {
		if strings.EqualFold(a.Repo, repo) {
			c := cardFor(a, "")
			return &c
		}
	}
	return nil
}
