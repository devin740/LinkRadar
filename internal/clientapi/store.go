package clientapi

import (
	"context"
	"github.com/devin740/LinkRadar/internal/app/store"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/shop"
	"github.com/jackc/pgx/v5"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type catalogCache struct {
	mu       sync.Mutex
	expires  time.Time
	apps     []shop.App
	fallback bool
}

// Cache only the unfiltered, immutable list. Filters belong to each request.
func (a *API) catalog(ctx context.Context) ([]shop.App, bool) {
	c := &a.store
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().After(c.expires) {
		values, err := store.Load(ctx, a.Pool)
		c.fallback = err != nil
		if err == nil {
			c.apps = values
			c.expires = time.Now().Add(2 * time.Minute)
		} else {
			if c.apps == nil {
				c.apps = shop.Bundled
			}
			c.expires = time.Now().Add(10 * time.Second)
		}
	}
	return c.apps, c.fallback
}
func (a *API) applications(ctx context.Context, f wire.Filter) (out wire.Page, err error) {
	if utf8.RuneCountInString(f.Provider) > 120 || len(f.Topic) > 240 {
		return out, problem{400, "搜索内容过长"}
	}
	apps, fallback := a.catalog(ctx)
	if fallback {
		out.Reason = "catalog_cached"
	}
	toWire := func(c store.Card, detail bool) wire.StoreApp {
		x := wire.StoreApp{Repo: c.Repo, Name: c.Name, Icon: c.Icon, Category: c.Cat, Label: c.Category, License: c.License, Description: c.Description, Version: c.Version, Published: c.Published, Stars: c.Stars, Alt: c.Alt, Tags: c.Tags}
		// Clients select the architecture locally. A platform can have multiple builds.
		packages := c.Packages
		if detail {
			x.Tags = c.Topics
		}
		for _, p := range packages {
			if !c.ValidAsset(p) {
				continue
			}
			x.Packages = append(x.Packages, wire.Installer{OS: p.OS, Arch: p.Arch, Name: p.File, URL: p.URL, Digest: strings.TrimPrefix(p.Digest, "sha256:"), Size: strconv.FormatInt(p.Size, 10)})
		}
		return x
	}
	if f.Topic != "" {
		card := store.Detail(apps, f.Topic)
		if card == nil {
			return out, pgx.ErrNoRows
		}
		out.Apps = []wire.StoreApp{toWire(*card, true)}
		out.Total, out.Page, out.Pages = 1, 1, 1
		return
	}
	v := store.Browse(apps, f.Prefer, f.Kind, f.Category, f.Provider, f.Page, f.PerPage)
	for _, opt := range v.Filters {
		out.Options = append(out.Options, wire.Facet{Kind: "category", Value: opt.Key, Label: opt.Label, Count: opt.Count})
	}
	for _, card := range v.Apps {
		out.Apps = append(out.Apps, toWire(card, false))
	}
	out.Total, out.Page, out.Pages = v.Total, v.Page, v.Pages
	return
}
