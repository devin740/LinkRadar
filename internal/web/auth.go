package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type adminKey struct{}

type adminCtx struct {
	UserID     int
	Username   string
	CSRF       string
	MustChange bool // still on the initial password: every admin page leads to /admin/password
}

// SetAdminPassword creates or updates an admin. mustChange marks a password that has to be
// replaced at the next login (the initial or a reset one), which is why it may be short.
func SetAdminPassword(ctx context.Context, pool *pgxpool.Pool, username, password string, mustChange bool) error {
	if !mustChange && len(password) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO admin_users (username, password_hash, must_change_password) VALUES ($1,$2,$3)
		ON CONFLICT (username) DO UPDATE SET password_hash=$2, must_change_password=$3`, username, string(h), mustChange); err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `DELETE FROM sessions WHERE user_id IN (SELECT id FROM admin_users WHERE username=$1)`, username)
	return err
}

// EnsureDefaultAdmin never resets an existing installation.
func EnsureDefaultAdmin(ctx context.Context, pool *pgxpool.Pool, user, password string) (bool, error) {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin_users)`).Scan(&exists); err != nil || exists {
		return false, err
	}
	if user == "" {
		user = "admin"
	}
	return createInitialAdmin(ctx, pool, user, []byte(password), true)
}

// CreateFirstAdmin never replaces an account. A password chosen by the
// owner at the terminal does not require another change on first login.
func CreateFirstAdmin(ctx context.Context, pool *pgxpool.Pool, user string, pass []byte) (bool, error) {
	return createInitialAdmin(ctx, pool, user, pass, false)
}

func createInitialAdmin(ctx context.Context, pool *pgxpool.Pool, user string, pass []byte, forceChange bool) (bool, error) {
	if !ValidAdminUsername(user) {
		return false, errors.New("invalid administrator username")
	}
	if len(pass) < 12 || len(pass) > 72 || len(bytes.TrimSpace(pass)) == 0 {
		return false, errors.New("initial password must be 12–72 bytes")
	}
	h, err := bcrypt.GenerateFromPassword(pass, 12)
	if err != nil {
		return false, err
	}
	var id int
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		id, err = insertFirstAdmin(ctx, tx, user, string(h), forceChange)
		return err
	})
	return id != 0 && err == nil, err
}

// Serialize the empty-table check with other setup requests and CLI inserts.
// A zero id means another administrator has already claimed this installation.
func insertFirstAdmin(ctx context.Context, tx pgx.Tx, user, hash string, forceChange bool) (int, error) {
	if _, err := tx.Exec(ctx, `LOCK TABLE admin_users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return 0, err
	}
	var id int
	err := tx.QueryRow(ctx, `INSERT INTO admin_users(username,password_hash,must_change_password)
 SELECT $1,$2,$3 WHERE NOT EXISTS(SELECT 1 FROM admin_users) ON CONFLICT DO NOTHING RETURNING id`, user, hash, forceChange).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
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
	err = s.Pool.QueryRow(r.Context(), `SELECT u.id, u.username, s.csrf_token, u.must_change_password FROM sessions s JOIN admin_users u ON u.id=s.user_id
		WHERE s.token_hash=$1 AND s.expires_at > now()`, hashToken(c.Value)).Scan(&a.UserID, &a.Username, &a.CSRF, &a.MustChange)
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
				next := r.URL.EscapedPath()
				if r.URL.RawQuery != "" {
					next = url.QueryEscape(r.URL.RequestURI())
				}
				http.Redirect(w, r, "/admin/login?next="+next, http.StatusSeeOther)
				return
			}
			if strings.Contains(r.Header.Get("Accept"), "text/html") {
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusUnauthorized)
				s.render(w, r, "login", "管理员登录", map[string]any{"Next": "/admin", "Error": "登录已过期，本次操作未保存，请重新登录。"})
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
		if a.MustChange && r.URL.Path != "/admin/password" && r.URL.Path != "/admin/logout" {
			http.Redirect(w, r, "/admin/password", http.StatusSeeOther)
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), adminKey{}, a)))
		if r.Method == http.MethodPost && r.URL.Path == "/admin/add-site" {
			// Appending an entry changes seed metadata, never the whole
			// library. In-flight counts are keyed by the displayed hosts.
			s.invalidate("seeds")
			s.invalidate("collectsites")
		} else if r.Method == http.MethodPost && r.URL.Path != "/admin/logout" {
			s.invalidate("") // admin changes show up immediately on public pages
		}
	}
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	var n int
	_ = s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM admin_users`).Scan(&n)
	s.render(w, r, "login", "管理员登录", map[string]any{"NoAdmin": n == 0, "Next": r.URL.Query().Get("next")})
}

// Callers share the login rate limit. Verifying a single action does not
// grant a browser session or change the instance language.
func (s *Server) verifyAdmin(r *http.Request) *adminCtx {
	ctx := r.Context()
	user := strings.TrimSpace(r.PostFormValue("username"))
	pass := r.PostFormValue("password")
	var a adminCtx
	var hash string
	err := s.Pool.QueryRow(ctx, `SELECT id, password_hash,username,must_change_password FROM admin_users WHERE username=$1`, user).Scan(&a.UserID, &hash, &a.Username, &a.MustChange)
	if errors.Is(err, pgx.ErrNoRows) {
		hash = "$2a$12$C6UzMDM.H6dfI/f/IKcEeO9W2NeVhWZ1yYjZGtE1d4cFpZmbOO8Hy" // constant-time-ish dummy
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)) != nil || err != nil || a.UserID == 0 {
		return nil
	}
	return &a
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
		s.render(w, r, "login", "管理员登录", map[string]any{"Error": "尝试次数过多，请 15 分钟后再试", "Next": r.PostFormValue("next")})
		return
	}
	a := s.verifyAdmin(r)
	if a == nil {
		w.WriteHeader(401)
		s.render(w, r, "login", "管理员登录", map[string]any{"Error": "用户名或密码错误", "Next": r.PostFormValue("next")})
		return
	}
	token, err := createSession(ctx, s.Pool, a.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setSessionCookie(w, r, token)
	next := r.FormValue("next")
	if !strings.HasPrefix(next, "/admin") || strings.HasPrefix(next, "//") {
		next = "/admin"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func createSession(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id int) (string, error) {
	token := randomHex(32)
	var userID int
	err := db.QueryRow(ctx, `WITH logged_in AS (UPDATE admin_users SET last_login_at=now() WHERE id=$1 RETURNING id)
 INSERT INTO sessions(token_hash,user_id,csrf_token,expires_at)
 SELECT $2,id,$3,now()+interval '12 hours' FROM logged_in RETURNING user_id`, id, hashToken(token), randomHex(16)).Scan(&userID)
	return token, err
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: r.TLS != nil || s.secureCookies(), SameSite: http.SameSiteLaxMode, MaxAge: 12 * 3600})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_, _ = s.Pool.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------------- change password ----------------

func (s *Server) adminPasswordForm(w http.ResponseWriter, r *http.Request) {
	a, _ := r.Context().Value(adminKey{}).(*adminCtx)
	s.render(w, r, "admin_password", "修改密码", map[string]any{"MustChange": a != nil && a.MustChange})
}

func (s *Server) adminPasswordUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, _ := ctx.Value(adminKey{}).(*adminCtx)
	fail := func(msg string) {
		w.WriteHeader(http.StatusBadRequest)
		s.render(w, r, "admin_password", "修改密码", map[string]any{"MustChange": a.MustChange, "Error": msg})
	}
	cur, next, again := r.FormValue("current"), r.FormValue("new"), r.FormValue("confirm")
	var hash string
	if err := s.Pool.QueryRow(ctx, `SELECT password_hash FROM admin_users WHERE id=$1`, a.UserID).Scan(&hash); err != nil ||
		bcrypt.CompareHashAndPassword([]byte(hash), []byte(cur)) != nil {
		fail("当前密码不正确")
		return
	}
	switch {
	case len(next) < 8:
		fail("新密码至少 8 个字符")
		return
	case next != again:
		fail("两次输入的新密码不一致")
		return
	case next == "linkradar" || next == cur:
		fail("请使用与初始密码和当前密码不同的新密码")
		return
	}
	h, err := bcrypt.GenerateFromPassword([]byte(next), 12)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE admin_users SET password_hash=$2, must_change_password=false WHERE id=$1`, a.UserID, string(h)); err != nil {
		s.fail(w, r, err)
		return
	}
	redirectFlash(w, r, "/admin", "密码已修改")
}
