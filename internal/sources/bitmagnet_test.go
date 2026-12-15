package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBitmagnetCheckpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string
			Variables struct {
				Input struct {
					Offset, Limit int
					OrderBy       []struct {
						Field      string
						Descending bool
					}
				}
			}
		}
		if r.Method != "POST" || r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("unexpected request")
			w.WriteHeader(400)
			return
		}
		if strings.HasPrefix(req.Query, "query Files") {
			if !strings.Contains(req.Query, "limit:100") || !strings.Contains(req.Query, "t0: files") {
				t.Error("missing per-hash file query")
			}
			fmt.Fprint(w, `{"data":{"torrent":{"t0":{"items":[{"path":"song.flac","size":4300000000}]}}}}`)
			return
		}
		in := req.Variables.Input
		if in.Limit != 1 || len(in.OrderBy) == 0 {
			t.Errorf("%+v", in)
			return
		}
		if in.Offset == 2 {
			fmt.Fprint(w, `{"errors":[{"message":"retry"}]}`)
			return
		}
		if in.OrderBy[0].Field == "updated_at" && (!in.OrderBy[0].Descending || len(in.OrderBy) != 2) {
			t.Errorf("incremental order: %+v", in)
		}
		fmt.Fprintf(w, `{"data":{"torrentContent":{"search":{"hasNextPage":%t,"items":[{"updatedAt":"2026-05-0%dT12:00:00Z","contentType":"music","torrent":{"infoHash":"%040x","name":"Record","size":4300000000,"filesCount":1,"filesStatus":"multi","files":null}}]}}}}`, in.Offset == 0, 2-in.Offset, in.Offset+1)
	}))
	defer srv.Close()
	a, err := NewBitmagnet(srv.URL + "/graphql")
	if err != nil {
		t.Fatal(err)
	}
	env := fixtureEnv(srv.URL)
	var cursor json.RawMessage
	for i := 0; i < 2; i++ {
		r, err := a.Discover(context.Background(), env, "backfill", cursor)
		if err != nil || len(r.Candidates) != 1 || r.Done != (i == 1) {
			t.Fatalf("%+v %v", r, err)
		}
		c := r.Candidates[0]
		if c.ItemKey != fmt.Sprintf("btih:%040x", i+1) || r.Stats.Requests != 2 || c.Meta.Size != 4300000000 || len(c.Meta.Files) != 1 || c.Meta.Files[0].Path != "song.flac" || !c.UpdateExisting {
			t.Fatalf("%+v", c)
		}
		cursor = r.Cursor
	}
	r, err := a.Discover(context.Background(), env, "backfill", cursor)
	if err == nil || string(r.Cursor) != string(cursor) {
		t.Fatal("GraphQL error advanced cursor")
	}
	r, err = a.Discover(context.Background(), env, "incremental", nil)
	if err != nil || !strings.Contains(string(r.Cursor), `"since":"2026-05-02T12:00:00Z"`) || !strings.Contains(string(r.Cursor), `"offset":0`) {
		t.Fatalf("%s %v", r.Cursor, err)
	}
	r, err = a.Discover(context.Background(), env, "incremental", r.Cursor)
	if err != nil || len(r.Candidates) != 0 || r.Stats.Requests != 1 || r.ZeroReason != ZeroNoUpdates {
		t.Fatalf("duplicated newest entry: %+v %v", r, err)
	}
}
func TestBitmagnetRestrictsEndpoint(t *testing.T) {
	for _, bad := range []string{"", "file:///graphql", "http://user:secret@example.org/graphql", "http://localhost/graphql?other=1", "http://localhost/"} {
		if _, err := NewBitmagnet(bad); err == nil {
			t.Error("invalid endpoint accepted")
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" {
			t.Error("redirect followed")
		}
		http.Redirect(w, r, "/other", 307)
	}))
	defer srv.Close()
	a, _ := NewBitmagnet(srv.URL + "/graphql")
	if _, err := a.Discover(context.Background(), fixtureEnv(srv.URL), "incremental", nil); err == nil {
		t.Fatal("expected redirect refusal")
	}
}
