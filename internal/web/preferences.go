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
	{"en", "English"}, {"zh", "中文"}, {"ja", "日本語"}, {"ko", "한국어"}, {"de", "Deutsch"}, {"fr", "Français"},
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

func (s *Server) uiLanguage(r *http.Request) (string, bool) {
	ui, explicit := langOf(r)
	// A new visitor sees the welcome screen in their preferred language,
	// even on an instance whose owner chose a different interface.
	if _, err := r.Cookie("lr-guided"); !explicit && err != nil && r.Header.Get("Accept-Language") != "" {
		return browserLanguage(r), false
	}
	if !explicit && s.Settings != nil {
		if saved := s.Settings.Get(r.Context()).UILanguage; i18n.Valid(saved) {
			return saved, false
		}
	}
	return ui, explicit
}

// A visitor can change their own ordering without changing the shared worker.
// Old installations may have only collection_language.
func (s *Server) displayLanguage(r *http.Request) string {
	if c, err := r.Cookie("lr-display"); err == nil && c.Value != "" && validLanguage(c.Value) {
		return c.Value
	}
	return s.defaultResourceLanguage(r)
}

func (s *Server) defaultResourceLanguage(r *http.Request) string {
	if s.Settings != nil {
		st := s.Settings.Get(r.Context())
		for _, code := range []string{st.ResourceLanguage, st.CollectionLanguage} {
			if code != "" && validLanguage(code) {
				return code
			}
		}
	}
	ui, _ := s.uiLanguage(r)
	return collectionLanguage(ui)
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
			if code == "mul" {
				return i18n.T(locale, "多语言（目录标注）")
			}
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
		if lang == "" {
			// First visit has a single control. Initialize both preferences.
			choice := ui
			if choice == "auto" {
				choice = browserLanguage(r)
			}
			lang = collectionLanguage(choice)
		}
		_, admin := r.Context().Value(adminKey{}).(*adminCtx)
		if admin {
			st := s.st(r.Context())
			st.UILanguage, st.ResourceLanguage, st.CollectionLanguage, st.Guided = ui, lang, lang, true
			if ui == "auto" {
				st.UILanguage = ""
			}
			if _, err := s.Settings.Save(r.Context(), st); err != nil {
				s.fail(w, r, err)
				return
			}
		}
		set("lr-display", lang, admin)
		set("lr-lang", ui, false)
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
