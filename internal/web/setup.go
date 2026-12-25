package web

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

func ValidAdminUsername(user string) bool {
	return user != "" && strings.TrimSpace(user) == user && utf8.ValidString(user) && len(user) <= 64 && strings.IndexFunc(user, unicode.IsControl) < 0
}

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
		show("请检查 .env 文件中的安装码。")
		return
	}
	ui := r.PostForm.Get("ui")
	user := strings.TrimSpace(r.PostForm.Get("username"))
	pass := r.PostForm.Get("password")
	if !i18n.Valid(ui) || !ValidAdminUsername(user) {
		show("请选择语言并输入有效的用户名。")
		return
	}
	if len(pass) < 12 || len(pass) > 72 || strings.TrimSpace(pass) == "" || pass != r.PostForm.Get("confirm") {
		show("两次输入的密码必须一致，长度为 12–72 字节。")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), 12)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Claim the installation, save preferences and sign in atomically.
	var session string
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		id, err := insertFirstAdmin(ctx, tx, user, string(hash), false)
		if err != nil || id == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO settings(key,value) VALUES('app',jsonb_build_object(
 'ui_language',$1::text,'guided',true,'collection_language',$2::text,'resource_language',$2::text))
 ON CONFLICT(key) DO UPDATE SET value=settings.value || excluded.value,updated_at=now()`, ui, collectionLanguage(ui))
		if err != nil {
			return err
		}
		session, err = createSession(ctx, tx, id)
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if session == "" {
		http.Error(w, "Setup already completed", 409)
		return
	}
	s.Settings.Invalidate()
	s.setSessionCookie(w, r, session)
	for name, value := range map[string]string{"lr-lang": ui, "lr-guided": "1"} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, MaxAge: 365 * 86400, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || s.secureCookies()})
	}
	http.Redirect(w, r, "/admin/guide", http.StatusSeeOther)
}
