package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/worker"
)

func TestSavedFlow(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	cfg := &config.Config{AutoPublish: true, LeaseDuration: 30000000000}
	s, err := New(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	exec := func(q string, a ...any) {
		if _, e := pool.Exec(ctx, q, a...); e != nil {
			t.Fatal(e)
		}
	}
	for _, user := range []string{"alice", "bob"} {
		exec(`INSERT INTO admin_users(username,password_hash)VALUES($1,'unused')`, user)
		exec(`INSERT INTO sessions(token_hash,user_id,csrf_token,expires_at) SELECT $1,id,'fixture',now()+interval '1h' FROM admin_users WHERE username=$2`, hashToken(strings.Repeat(user, 16)), user)
	}
	send := func(user, body string, code int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/admin/saved", strings.NewReader("csrf=fixture&"+body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "lr-lang", Value: "zh-CN"})
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: strings.Repeat(user, 16)})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s http %d %.160s", body, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	add := `WITH r AS(INSERT INTO resources(title,search_tsv,status) VALUES($1,to_tsvector('simple',$1),$2) RETURNING id)
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri) SELECT id,'quark',id::text,'fixture','fixture' FROM r`
	exec(add, "alpha old", "published")
	exec(add, "alpha pending", "pending")
	late, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer late.Rollback(ctx)
	if _, e = late.Exec(ctx, add, "alpha late", "published"); e != nil {
		t.Fatal(e)
	}
	send("alice", "action=create&q=token%3Dsecret", 400)
	send("alice", "action=create&q=alpha&provider=quark&check=unchecked", 303)
	if e = late.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	exec(add, "beta other", "published")
	exec(`insert into resource_links(resource_id,provider,identity,canonical_url,raw_uri) select id,'quark','second','fixture','fixture' from resources where title='alpha late'`)
	run := func() {
		rt := worker.New(pool, cfg)
		rt.Queue.Lease = 30000000000
		if _, _, e := jobs.Enqueue(ctx, pool, jobs.Spec{Kind: "saved_matches", Lane: jobs.LaneMaintenance}); e != nil {
			t.Fatal(e)
		}
		j, e := rt.Queue.Claim(ctx, jobs.LaneMaintenance)
		if e != nil || j == nil {
			t.Fatal(e)
		}
		worker.RunJobForTest(ctx, rt, j)
		var state string
		if err := pool.QueryRow(ctx, "select state from jobs where id=$1", j.ID).Scan(&state); err != nil || state != "succeeded" {
			t.Fatal(state, err)
		}
	}
	run()
	run()
	check := func(want string) {
		t.Helper()
		body := send("alice", "", 200)
		if !strings.Contains(body, want+" 条未读") {
			t.Fatal("wrong count", want)
		}
	}
	check("1")
	if strings.Contains(send("bob", "", 200), "alpha") {
		t.Fatal("owner leak")
	}
	send("bob", "action=delete&id=1&revision=1", 400)
	send("alice", "action=rename&id=1&revision=1&name=private", 303)
	var edge string
	if e = pool.QueryRow(ctx, "select max(receipt)::text from saved_matches").Scan(&edge); e != nil {
		t.Fatal(e)
	}
	exec("update resources set status='published' where status='pending'")
	run()
	check("2")
	send("alice", "action=read&id=1&revision=1&through="+edge, 303)
	check("1")
	send("alice", "action=pause&id=1&revision=1", 303)
	exec(add, "alpha ignored", "published")
	run()
	send("alice", "action=resume&id=1&revision=1", 303)
	run()
	check("1")
	exec("update resources set status='hidden' where title='alpha pending'")
	check("0")
	if strings.Contains(send("alice", "", 200), "alpha pending") {
		t.Fatal("hidden card")
	}
	send("alice", "action=edit&id=1&revision=1&q=beta", 303)
	check("0")
	exec(add, "beta fresh", "published")
	run()
	check("1")
	send("alice", "action=delete&id=1&revision=2", 303)
	run()
	if strings.Contains(send("alice", "", 200), "beta") {
		t.Fatal("deleted search")
	}
}
func TestSearchWindow(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	if _, e := db.Exec(ctx, `insert into search_buckets(bucket,term,submissions) values(now()-interval '48 hours','x',100),(now(),'x',2),(now(),'y',1)`); e != nil {
		t.Fatal(e)
	}
	var n, k int
	if e := db.QueryRow(ctx, "select submissions,terms from search_window").Scan(&n, &k); e != nil || n != 3 || k != 2 {
		t.Fatal(e, n, k)
	}
	for _, c := range []Card{{Active: 2, Invalid: 1, States: []string{"invalid", "needs_code"}}, {Active: 2, Invalid: 1, States: []string{"invalid", "unchecked"}}, {}, {Active: 1, Providers: []string{"magnet"}}, {Active: 2, Valid: 1}} {
		if checkSummary(c) == "已失效" {
			t.Fatal(c)
		}
	}
	if checkSummary(Card{Active: 1, Invalid: 1}) != "已失效" {
		t.Fatal("all invalid")
	}
}
