package web

import (
	"net/http"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/devin740/LinkRadar/internal/i18n"
)

type resourceLang struct{ Code, Name string }

var resourceLangs = []resourceLang{
	{"zh", "中文"}, {"en", "English"}, {"ja", "日本語"}, {"ko", "한국어"}, {"de", "Deutsch"}, {"fr", "Français"},
	{"es", "Español"}, {"ru", "Русский"}, {"pt", "Português"}, {"it", "Italiano"}, {"th", "ไทย"},
}

func localizedLanguages(locale string) []resourceLang {
	names := display.Languages(language.Make(locale))
	list := append([]resourceLang(nil), resourceLangs...)
	for i, entry := range list {
		if n := names.Name(language.Make(entry.Code)); n != "" {
			list[i].Name = n
		}
	}
	return list
}

func (s *Server) displayLanguage(r *http.Request) string {
	l, _ := langOf(r)
	return l
}

func categoryLanguage(selected string) string {
	if selected == "und" || validLanguage(selected) {
		return selected
	}
	return ""
}

func resourceLabeler(locale string) func([]string) string {
	names := display.Languages(language.Make(locale))
	return func(codes []string) string {
		var labels []string
		for _, code := range codes {
			if code == "" || code == "und" {
				continue
			}
			if label := names.Name(language.Make(code)); label != "" {
				labels = append(labels, label)
			}
		}
		return strings.Join(labels, " · ")
	}
}

func collectionLanguage(ui string) string {
	ui, _, _ = strings.Cut(ui, "-")
	if validLanguage(ui) {
		return ui
	}
	return ""
}

func (s *Server) preferences(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "forbidden", 403)
		return
	}
	set := func(name, value string, clear bool) {
		age := 365 * 86400
		if clear {
			age = -1
		}
		http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, MaxAge: age, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || s.secureCookies()})
	}
	if r.PostFormValue("skip") != "1" {
		ui, lang := r.PostFormValue("ui"), r.PostFormValue("display")
		if !validLanguage(lang) || (ui != "auto" && !i18n.Valid(ui)) {
			http.Error(w, "invalid language", 400)
			return
		}
		_, admin := r.Context().Value(adminKey{}).(*adminCtx)
		if admin {
			st := s.st(r.Context())
			st.ResourceLanguage, st.Guided = "", true
			if ui == "auto" {
				st.CollectionLanguage = collectionLanguage(i18n.Match(r.Header.Get("Accept-Language")))
			} else {
				st.CollectionLanguage = collectionLanguage(ui)
			}
			if _, err := s.Settings.Save(r.Context(), st); err != nil {
				s.fail(w, r, err)
				return
			}
		}
		set("lr-display", "", true)
		set("lr-lang", ui, ui == "auto")
	}
	set("lr-guided", "1", false)
	if r.Header.Get("Accept") == "application/json" {
		w.WriteHeader(204)
		return
	}
	next := r.PostFormValue("next")
	if next == "/admin/settings" {
		next += "#preferences"
	} else if !strings.HasPrefix(next, "/c/") || strings.ContainsAny(next, "\\?#\r\n") {
		next = "/"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}
