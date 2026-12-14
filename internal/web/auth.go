package web

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type adminKey struct{}

type adminCtx struct {
	UserID   int
	Username string
	CSRF     string
}

const sessionCookie = "lr_admin"

func hashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

// EnsureAdmin creates or resets an admin user (used by `linkradar admin` and init).
func EnsureAdmin(ctx context.Context, pool *pgxpool.Pool, username, password string, reset bool) (bool, error) {
	if len(password) < 12 {
		return false, errors.New("password must be at least 12 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return false, err
	}
	if reset {
		tag, err := pool.Exec(ctx, `INSERT INTO admin_users (username, password_hash) VALUES ($1,$2)
			ON CONFLICT (username) DO UPDATE SET password_hash=$2`, username, string(h))
		if err == nil {
			_, _ = pool.Exec(ctx, `DELETE FROM sessions WHERE user_id IN (SELECT id FROM admin_users WHERE username=$1)`, username)
		}
		return tag.RowsAffected() > 0, err
	}
	tag, err := pool.Exec(ctx, `INSERT INTO admin_users (username, password_hash) VALUES ($1,$2) ON CONFLICT (username) DO NOTHING`, username, string(h))
	return tag.RowsAffected() > 0, err
}

func (s *Server) secureCookies() bool {
	return strings.HasPrefix(s.Cfg.PublicURL, "https://")
}

func (s *Server) currentAdmin(r *http.Request) *adminCtx {
	c, err := r.Cookie(sessionCookie)
	if err != nil || len(c.Value) < 32 {
		return nil
	}
	var a adminCtx
	err = s.Pool.QueryRow(r.Context(), `SELECT u.id, u.username, s.csrf_token FROM sessions s JOIN admin_users u ON u.id=s.user_id
		WHERE s.token_hash=$1 AND s.expires_at > now()`, hashToken(c.Value)).Scan(&a.UserID, &a.Username, &a.CSRF)
	if err != nil {
		return nil
	}
	return &a
}

// requireAdmin protects admin pages; POSTs additionally need same-origin + CSRF token.
func (s *Server) requireAdmin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a := s.currentAdmin(r)
		if a == nil {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/admin/login?next="+r.URL.Path, http.StatusSeeOther)
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !sameOrigin(r) || subtle.ConstantTimeCompare([]byte(r.FormValue("csrf")), []byte(a.CSRF)) != 1 {
				http.Error(w, "CSRF check failed", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r.WithContext(context.WithValue(r.Context(), adminKey{}, a)))
		if r.Method == http.MethodPost {
			s.invalidate("") // admin changes show up immediately on public pages
		}
	}
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	var n int
	_ = s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM admin_users`).Scan(&n)
	s.render(w, r, "login", "管理员登录", map[string]any{"NoAdmin": n == 0, "Next": r.URL.Query().Get("next")})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !sameOrigin(r) {
		http.Error(w, "forbidden", 403)
		return
	}
	ip := s.clientIP(r)
	if !s.allow(ctx, "login:"+ip, 10, 15*time.Minute) {
		w.WriteHeader(429)
		s.render(w, r, "login", "管理员登录", map[string]any{"Error": "尝试次数过多，请 15 分钟后再试"})
		return
	}
	user := strings.TrimSpace(r.FormValue("username"))
	pass := r.FormValue("password")
	var id int
	var hash string
	err := s.Pool.QueryRow(ctx, `SELECT id, password_hash FROM admin_users WHERE username=$1`, user).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		hash = "$2a$12$C6UzMDM.H6dfI/f/IKcEeO9W2NeVhWZ1yYjZGtE1d4cFpZmbOO8Hy" // constant-time-ish dummy
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)) != nil || id == 0 {
		w.WriteHeader(401)
		s.render(w, r, "login", "管理员登录", map[string]any{"Error": "用户名或密码错误"})
		return
	}
	token := randomHex(32)
	if _, err := s.Pool.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, csrf_token, expires_at) VALUES ($1,$2,$3, now() + interval '12 hours')`,
		hashToken(token), id, randomHex(16)); err != nil {
		s.fail(w, r, err)
		return
	}
	_, _ = s.Pool.Exec(ctx, `UPDATE admin_users SET last_login_at=now() WHERE id=$1`, id)
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: s.secureCookies(), SameSite: http.SameSiteLaxMode, MaxAge: 12 * 3600})
	next := r.FormValue("next")
	if !strings.HasPrefix(next, "/admin") || strings.HasPrefix(next, "//") {
		next = "/admin"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_, _ = s.Pool.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
