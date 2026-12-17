package web

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/i18n"
	"golang.org/x/crypto/bcrypt"
)

func (s *Server) needsSetup(r *http.Request) bool {
	if s.Cfg.DemoMode || len(s.Cfg.SetupToken) < 24 || s.Cfg.BootstrapPasswd != "" {
		return false
	}
	var empty bool
	return s.Pool.QueryRow(r.Context(), `SELECT NOT EXISTS(SELECT FROM admin_users)`).Scan(&empty) == nil && empty
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !s.needsSetup(r) {
		http.NotFound(w, r)
		return
	}
	show := func(problem string) { s.render(w, r, "setup", "LinkRadar", map[string]string{"Error": problem}) }
	if r.Method != http.MethodPost {
		show("")
		return
	}
	ctx := r.Context()
	if !sameOrigin(r) {
		http.Error(w, "forbidden", 403)
		return
	}
	if !s.allow(ctx, "setup:"+s.clientIP(r), 10, 15*time.Minute) {
		http.Error(w, "Try again in 15 minutes", 429)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", 400)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("token")), []byte(s.Cfg.SetupToken)) != 1 {
		show("Check the setup code in your .env file.")
		return
	}
	ui := r.PostForm.Get("ui")
	user := strings.TrimSpace(r.PostForm.Get("username"))
	pass := r.PostForm.Get("password")
	if !i18n.Valid(ui) || user == "" || !utf8.ValidString(user) || len(user) > 64 || strings.IndexFunc(user, unicode.IsControl) >= 0 {
		show("Choose a language and enter a valid username.")
		return
	}
	if len(pass) < 12 || len(pass) > 72 || strings.TrimSpace(pass) == "" || pass != r.PostForm.Get("confirm") {
		show("Passwords must match and contain 12 to 72 bytes.")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), 12)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	created, err := insertFirstAdmin(ctx, s.Pool, user, string(hash), false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !created {
		http.Error(w, "Setup already completed", 409)
		return
	}
	st := s.st(ctx)
	st.UILanguage, st.Guided = ui, true
	st.CollectionLanguage = collectionLanguage(ui)
	st.ResourceLanguage = st.CollectionLanguage
	if _, err := s.Settings.Save(ctx, st); err != nil {
		s.fail(w, r, err)
		return
	}
	for name, value := range map[string]string{"lr-lang": ui, "lr-guided": "1"} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, MaxAge: 365 * 86400, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || s.secureCookies()})
	}
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}
