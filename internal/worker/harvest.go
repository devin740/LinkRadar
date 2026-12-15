package worker

import (
	"context"
	"log/slog"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Keyword harvesting: the "netsearch" source searches a few keywords per run on all enabled
// aggregate-search engines and files every
// result through the normal ingest pipeline. Keywords come from three places, each with its
// own revisit interval:
//
//	hot    users' searches (search_queries), revisited every 6 hours while popular
//	title  names of works recently collected from the crawled sites, searched once a week
//	       to find the same work on other netdisks
//	seed   built-in topic words (and operator-added "manual" ones), revisited daily

// seedTopics are broad keywords that the search engines' websites answer with fresh listings.
var seedTopics = []string{
	"电影", "电视剧", "国产剧", "美剧", "韩剧", "日剧", "港剧", "动漫", "国漫", "新番", "综艺", "纪录片", "短剧",
	"4K", "蓝光原盘", "杜比视界", "高分电影", "动画电影", "悬疑剧", "古装剧", "科幻电影", "喜剧电影",
	"Windows 软件", "Mac 软件", "安卓 APP", "办公软件", "Adobe", "PC 游戏", "Switch 游戏", "单机游戏",
	"电子书", "小说合集", "有声书", "考研", "公务员", "英语学习", "Python", "编程教程", "无损音乐", "漫画",
	"Ubuntu", "Debian", "Linux ISO", "开源软件", "源代码", "机器学习", "数据集", "开源模型", "语料库", "教材", "真题", "论文", "行业报告", "电子书 EPUB", "设计素材", "字体", "模板", "FLAC", "纪录片 4K",
}

func (rt *Runtime) seedHarvestTopics(ctx context.Context) {
	for _, kw := range seedTopics {
		_, _ = rt.Pool.Exec(ctx, `INSERT INTO harvest_topics (query_key, keyword, origin) VALUES ($1,$2,'seed') ON CONFLICT DO NOTHING`, topicKey(kw), kw)
	}
}

func topicKey(kw string) string { return textsearch.Normalize(kw) }

// refreshHarvestTopics adds new hot searches and names of newly collected works.
func (rt *Runtime) refreshHarvestTopics(ctx context.Context, manual []string) {
	for _, kw := range manual {
		_, _ = rt.Pool.Exec(ctx, `INSERT INTO harvest_topics (query_key, keyword, origin) VALUES ($1,$2,'manual')
			ON CONFLICT (query_key) DO UPDATE SET origin='manual', enabled=true`, topicKey(kw), kw)
	}
	_, _ = rt.Pool.Exec(ctx, `INSERT INTO harvest_topics (query_key, keyword, origin)
		SELECT query_key, keyword, 'hot' FROM search_queries WHERE last_at > now() - interval '7 days' AND char_length(keyword) BETWEEN 2 AND 30
		ORDER BY count DESC, last_at DESC LIMIT 100 ON CONFLICT DO NOTHING`)
	rows, err := rt.Pool.Query(ctx, `SELECT title FROM resources WHERE created_at > now() - interval '3 days' AND status='published'
		AND origin_source NOT LIKE 'search-%' AND origin_source NOT IN ('dht','native-dht')
		AND category IN (SELECT slug FROM categories WHERE coalesce(parent,slug) IN ('video','software','course','book','game','music','comic','dataset'))
		ORDER BY created_at DESC LIMIT 300`)
	if err != nil {
		slog.Warn("harvest titles", "err", err)
		return
	}
	var names []string
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil {
			if n := topicFromTitle(t); n != "" {
				names = append(names, n)
			}
		}
	}
	rows.Close()
	for _, n := range names {
		_, _ = rt.Pool.Exec(ctx, `INSERT INTO harvest_topics (query_key, keyword, origin) VALUES ($1,$2,'title') ON CONFLICT DO NOTHING`, topicKey(n), n)
	}
}

// pickHarvestTopics returns up to n due keywords, mixing origins so that no kind starves:
// about a third hot searches, half work names, the rest seed/manual topics.
func (rt *Runtime) pickHarvestTopics(ctx context.Context, n int, manual []string) ([]string, error) {
	rt.refreshHarvestTopics(ctx, manual)
	quota := []struct {
		origins []string
		due     string
		n       int
	}{
		{[]string{"hot"}, "6 hours", (n + 2) / 3},
		{[]string{"title"}, "7 days", (n + 1) / 2},
		{[]string{"manual", "seed"}, "24 hours", n},
	}
	var out []string
	seen := map[string]bool{}
	for _, q := range quota {
		want := min(q.n, n-len(out))
		if want <= 0 {
			break
		}
		rows, err := rt.Pool.Query(ctx, `SELECT query_key, keyword FROM harvest_topics WHERE enabled AND origin = ANY($1)
			AND (last_at IS NULL OR last_at < now() - interval '`+q.due+`')
			ORDER BY (origin='manual') DESC, last_at NULLS FIRST, created_at DESC LIMIT $2`, q.origins, want)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k, kw string
			if rows.Scan(&k, &kw) == nil && !seen[k] {
				seen[k] = true
				out = append(out, kw)
			}
		}
		rows.Close()
	}
	// claim them now so an overlapping run does not pick the same words
	for _, kw := range out {
		_, _ = rt.Pool.Exec(ctx, `UPDATE harvest_topics SET last_at=now(), runs=runs+1 WHERE query_key=$1`, topicKey(kw))
	}
	return out, nil
}

func (rt *Runtime) harvestDone(ctx context.Context, kw string, found int) {
	_, _ = rt.Pool.Exec(ctx, `UPDATE harvest_topics SET last_found=$2, total_found=total_found+$2 WHERE query_key=$1`, topicKey(kw), found)
}
