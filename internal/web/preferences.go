package web

import (
	"net/http"
	"strings"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/sources"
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
	only := r.PostFormValue("discovery_only") == "1"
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
		a, admin := r.Context().Value(adminKey{}).(*adminCtx)
		change := r.PostFormValue("guide_dht")
		if change == "" && admin && r.PostFormValue("enable_dht") == "1" {
			change = "on"
		}
		if change != "" {
			if (change != "on" && change != "off") || s.Cfg.DemoMode || !sources.NativeDHTEnabled() || isNative(r.Context()) {
				http.Error(w, "DHT unavailable", http.StatusForbidden)
				return
			}
			if !admin {
				if !s.allow(r.Context(), "login:"+s.clientIP(r), 10, 15*time.Minute) {
					http.Error(w, "rate limited", http.StatusTooManyRequests)
					return
				}
				a = s.verifyAdmin(r)
			}
			if a == nil || a.MustChange {
				http.Error(w, "administrator required", http.StatusUnauthorized)
				return
			}
		}
		if admin {
			if !only {
				st := s.st(r.Context())
				st.UILanguage, st.ResourceLanguage, st.CollectionLanguage, st.Guided = ui, lang, lang, true
				if ui == "auto" {
					st.UILanguage = ""
				}
				if _, err := s.Settings.SaveFields(r.Context(), st, "ui_language", "resource_language", "collection_language", "guided"); err != nil {
					s.fail(w, r, err)
					return
				}
			}
		}
		if change != "" && !s.setDiscoveryDHT(w, r, change, a.Username) {
			return
		}
		if !only {
			set("lr-display", lang, admin)
			set("lr-lang", ui, false)
		}
	}
	set("lr-guided", "2", false)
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

// Both callers authorize their administrator or paired device before saving.
func (s *Server) setDiscoveryDHT(w http.ResponseWriter, r *http.Request, change, by string) bool {
	tag, err := s.Pool.Exec(r.Context(), `UPDATE sources SET enabled=$1,updated_at=now(),next_run_at=now() WHERE id='native-dht' AND kind='native_dht'`, change == "on")
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		http.Error(w, "DHT unavailable", http.StatusConflict)
		return false
	}
	s.event(r.Context(), "collect_settings", "", "管理员更改 DHT 网络发现", map[string]string{"by": by, "enabled": change})
	return true
}
