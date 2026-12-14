package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/ingest"
)

// handleInternalIngest is the versioned batch import API (v1).
//
//	POST /internal/v1/ingest
//	Authorization: Bearer <LR_INTERNAL_TOKEN>
//	Idempotency-Key: <optional, max 200 chars>
//	{"items":[Candidate...]}   (max 500 items)
//
// The response is always per item: {"results":[ItemResult...],"summary":{...}}. HTTP 200
// only means the batch was processed; callers must retry items whose status is "failed".
// Re-sending the same items is safe (idempotent upserts). A repeated Idempotency-Key with the
// same body returns the stored response; with a different body it is rejected (409).
func (s *Server) handleInternalIngest(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.InternalToken == "" {
		writeJSON(w, 404, map[string]string{"error": "internal API disabled (LR_INTERNAL_TOKEN not set)"})
		return
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.Cfg.InternalToken)) != 1 {
		writeJSON(w, 401, map[string]string{"error": "unauthorized"})
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, 413, map[string]string{"error": "body too large"})
		return
	}
	sum := sha256.Sum256(body)
	reqHash := hex.EncodeToString(sum[:])
	idem := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(idem) > 200 {
		writeJSON(w, 400, map[string]string{"error": "Idempotency-Key too long"})
		return
	}
	ctx := r.Context()
	if idem != "" {
		var h string
		var resp []byte
		err := s.Pool.QueryRow(ctx, `SELECT request_hash, response FROM idempotency_keys WHERE key=$1`, idem).Scan(&h, &resp)
		if err == nil {
			if h != reqHash {
				writeJSON(w, 409, map[string]string{"error": "Idempotency-Key reused with a different body"})
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Idempotent-Replay", "true")
			w.Write(resp)
			return
		} else if !errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, 500, map[string]string{"error": "idempotency lookup failed"})
			return
		}
	}
	var req struct {
		Items []ingest.Candidate `json:"items"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 500 {
		writeJSON(w, 400, map[string]string{"error": "items must contain 1..500 candidates"})
		return
	}
	for i := range req.Items {
		if req.Items[i].SourceID == "" {
			req.Items[i].SourceID = "import"
		}
	}
	results := s.Pipeline.IngestBatch(ctx, req.Items)
	summary := map[string]int{}
	for _, res := range results {
		summary[res.Status]++
	}
	out, _ := json.Marshal(map[string]any{"api_version": "v1", "results": results, "summary": summary, "retry_failed": summary["failed"] > 0})
	// Only fully processed batches are stored for replay; batches with failed items must be
	// retried for real so the failures can succeed.
	if idem != "" && summary["failed"] == 0 {
		if _, err := s.Pool.Exec(ctx, `INSERT INTO idempotency_keys (key, request_hash, response) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, idem, reqHash, out); err != nil {
			slog.Warn("store idempotency key", "err", err)
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(out)
}

func logErr(r *http.Request, err error) {
	slog.Error("request failed", "path", r.URL.Path, "err", err)
}
