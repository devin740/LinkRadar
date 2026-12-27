package netsearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

// Explicitly configured per channel. Neither the plugins nor PanSou's default
// channel list are used. Never trust response URLs or import attached shares.
type panSouEngine struct{ endpoint, host, channel string }

var publicChannel = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{4,31}$`)
var postNumber = regexp.MustCompile(`^[1-9][0-9]{0,12}$`)
var inlineShare = regexp.MustCompile(`(?i)(?:https?[:：]|magnet:|ed2k:|t[.]me/|www[.]|提取码|提取碼|访问码|密码|密碼|pass(?:word|code)\b|[0-9a-f]{40})`)

func (e *panSouEngine) ID() string   { return "custom-" + hashKey(e.endpoint+"|"+e.channel) }
func (e *panSouEngine) Name() string { return "PanSou · @" + e.channel }
func (e *panSouEngine) Home() string { return strings.TrimSuffix(e.endpoint, "/api/search") }
func (e *panSouEngine) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	if c.Background || strings.TrimSpace(kw) == "" {
		return nil, nil
	}
	local := *c
	local.host = e.host
	body, err := json.Marshal(map[string]any{"kw": kw, "channels": []string{e.channel}, "src": "tg", "res": "results"})
	if err != nil {
		return nil, err
	}
	resp, err := local.Do(ctx, http.MethodPost, e.endpoint, body, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return nil, err
	}
	if resp.Status != http.StatusOK {
		return nil, errors.New("PanSou search unavailable")
	}
	return e.parse(resp.Body)
}

type panResults struct {
	Results []struct {
		ID      string `json:"message_id"`
		Channel string `json:"channel"`
		Title   string `json:"title"`
	} `json:"results"`
}

func (e *panSouEngine) parse(body []byte) ([]Hit, error) {
	var payload struct {
		panResults
		Code int         `json:"code"`
		Data *panResults `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if payload.Code != 0 && payload.Code != 200 {
		return nil, errors.New("PanSou request failed")
	}
	if payload.Data != nil {
		payload.panResults = *payload.Data
	}
	var out []Hit
	seen := map[string]bool{}
	for _, post := range payload.Results {
		if !strings.EqualFold(post.Channel, e.channel) || !postNumber.MatchString(post.ID) || seen[post.ID] {
			continue
		}
		line, _, _ := strings.Cut(post.Title, "\n")
		if match := inlineShare.FindStringIndex(line); match != nil {
			line = line[:match[0]]
		}
		title := strings.TrimSpace(line)
		if title == "" || len([]rune(title)) > 240 {
			continue
		}
		seen[post.ID] = true
		page := "https://t.me/" + e.channel + "/" + post.ID
		out = append(out, Hit{Reference: true, Title: title, PageURL: page, Key: page, Rights: e.Name()})
		if len(out) >= 24 {
			break
		}
	}
	return out, nil
}
