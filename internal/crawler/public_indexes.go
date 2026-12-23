package crawler

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"
)

const (
	codeProducts = "https://code.visualstudio.com/sha?build=stable"
	edgeProducts = "https://edgeupdates.microsoft.com/api/products"
	gameIndex    = "https://content.luanti.org/api/packages/?type=game&limit=200&license=MIT&license=GPL-3.0-or-later&license=GPL-3.0-only&license=LGPL-2.1-or-later&license=CC0-1.0"
	filmIndex    = "https://archive.org/advancedsearch.php?q=collection%3Aprelinger%20AND%20mediatype%3Amovies%20AND%20licenseurl%3A%28%2Apublicdomain%2A%29&fl%5B%5D=identifier&fl%5B%5D=licenseurl&fl%5B%5D=title&fl%5B%5D=year&fl%5B%5D=creator&sort%5B%5D=identifier%20asc&rows=500&output=json&page="
)

// These endpoints are publisher catalogues. No user search terms leave the server.
var publicIndexes = map[string]func(*catalogue, []byte) error{
	codeProducts:    (*catalogue).codeProducts,
	edgeProducts:    (*catalogue).edgeProducts,
	gameIndex:       (*catalogue).games,
	filmIndex + "1": (*catalogue).prelinger,
	filmIndex + "2": (*catalogue).prelinger,
	filmIndex + "3": (*catalogue).prelinger,
	filmIndex + "4": (*catalogue).prelinger,
}
var (
	vsInstaller   = regexp.MustCompile(`^https://vscode\.download\.prss\.microsoft\.com/dbazure/download/stable/[0-9a-f]{40}/(?:VSCode[a-zA-Z0-9._-]+\.(?:exe|dmg|zip)|code[-_][0-9a-z._-]+\.(?:deb|rpm))$`)
	edgeInstaller = regexp.MustCompile(`^https://(?:msedge\.sf\.dl\.delivery\.mp\.microsoft\.com/filestreamingservice/files/[0-9a-f-]{36}/MicrosoftEdge[A-Za-z0-9.-]*\.(?:msi|pkg)|packages\.microsoft\.com/yumrepos/edge/microsoft-edge-stable-[A-Za-z0-9_.-]+\.rpm)$`)
	pdMark        = regexp.MustCompile(`^https?://creativecommons\.org/(?:licenses/publicdomain|publicdomain/(?:mark|zero)/1\.0)/?$`)
	filmID        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)
	gameAuthor    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,48}$`)
	gameName      = regexp.MustCompile(`^[a-z0-9_]{1,72}$`)
)

func (l *catalogue) codeProducts(body []byte) error {
	var index struct{ Products []struct{ URL string } }
	if err := json.Unmarshal(body, &index); err != nil {
		return err
	}
	for _, p := range index.Products {
		if vsInstaller.MatchString(p.URL) {
			l.add("https://code.visualstudio.com/download", p.URL, "Visual Studio Code · "+path.Base(p.URL), "Microsoft · Visual Studio Code", "software")
		}
	}
	return nil
}
func (l *catalogue) edgeProducts(body []byte) error {
	var channels []struct {
		Product  string
		Releases []struct {
			Platform, Architecture, ProductVersion string
			Artifacts                              []struct{ Location string }
		}
	}
	if err := json.Unmarshal(body, &channels); err != nil {
		return err
	}
	for _, c := range channels {
		if c.Product != "Stable" {
			continue
		}
		for _, r := range c.Releases {
			for _, a := range r.Artifacts {
				if edgeInstaller.MatchString(a.Location) {
					l.add("https://www.microsoft.com/edge/business/download", a.Location, strings.Join([]string{"Microsoft Edge", r.ProductVersion, r.Platform, r.Architecture}, " "), path.Base(a.Location), "software")
				}
			}
		}
	}
	return nil
}

func (l *catalogue) games(body []byte) error {
	var games []struct {
		Type, Title, Name, Author string
		Release                   int
		Description               string `json:"short_description"`
	}
	if err := json.Unmarshal(body, &games); err != nil {
		return err
	}
	for _, g := range games {
		if g.Type != "game" || g.Release <= 0 || g.Title == "" || !gameAuthor.MatchString(g.Author) || !gameName.MatchString(g.Name) {
			continue
		}
		page := "https://content.luanti.org/packages/" + g.Author + "/" + g.Name + "/"
		l.add(page, page, g.Title+" · Luanti", g.Author+" · "+g.Description, "game")
	}
	return nil
}

// Only the named collection and its publisher-supplied public-domain marks.
// Do not guess a download extension or crawl the individual item pages.
func (l *catalogue) prelinger(body []byte) error {
	var index struct {
		Response struct {
			Docs []struct {
				Identifier, Title, LicenseURL string
				Year                          json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(body, &index); err != nil {
		return err
	}
	for _, f := range index.Response.Docs {
		if !filmID.MatchString(f.Identifier) || f.Title == "" || !pdMark.MatchString(f.LicenseURL) {
			continue
		}
		page := "https://archive.org/details/" + f.Identifier
		title := f.Title
		var year int
		if json.Unmarshal(f.Year, &year) == nil && year >= 1800 && year <= 2100 {
			title += fmt.Sprintf(" (%d)", year)
		}
		l.add(page, page, title, "Prelinger Archives · "+f.LicenseURL, "video")
	}
	return nil
}
