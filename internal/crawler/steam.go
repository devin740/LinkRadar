package crawler

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// Game-only store results tagged Free to Play. A translated store title
// is not evidence of in-game language support.
func steamPage(i int, chinese bool) string {
	url := fmt.Sprintf("https://store.steampowered.com/search/results/?query&start=%d&count=100&category1=998&tags=113&maxprice=free&infinite=1&l=schinese", i*100)
	if chinese {
		return url + "&supportedlang=schinese"
	}
	return url
}

var steamID = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
var steamYear = regexp.MustCompile(`\b(?:19|20)\d{2}\b`)
var steamExtras = regexp.MustCompile(`(?i)\b(demo|playtest|soundtrack|dlc|prologue|test server|beta test)\b|试玩版|测试服|序章|原声带`)

func steamGames(chinese bool) func(*catalogue, []byte) error {
	return func(l *catalogue, b []byte) error {
		var result struct {
			Success int
			HTML    string `json:"results_html"`
		}
		if err := json.Unmarshal(b, &result); err != nil {
			return err
		}
		if result.Success != 1 {
			return fmt.Errorf("store search unavailable")
		}
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(result.HTML))
		if err != nil {
			return err
		}
		doc.Find("a.search_result_row").Each(func(_ int, a *goquery.Selection) {
			id := a.AttrOr("data-ds-appid", "")
			page := "https://store.steampowered.com/app/" + id + "/"
			if !steamID.MatchString(id) || a.AttrOr("data-ds-itemkey", "") != "App_"+id || !strings.HasPrefix(a.AttrOr("href", ""), page) || a.Find(`[data-price-final="0"] .discount_final_price.free`).Length() != 1 || a.Find(".platform_img.win,.platform_img.mac,.platform_img.linux").Length() == 0 {
				return
			}
			title := strings.TrimSpace(a.Find(".title").Text())
			year := steamYear.FindString(a.Find(".search_released").Text())
			if title == "" || steamExtras.MatchString(title) || year == "" {
				return
			}
			var tags []int
			if json.Unmarshal([]byte(a.AttrOr("data-ds-tagids", "")), &tags) != nil {
				return
			}
			labels := []string{"Steam", "免费游玩"}
			for _, p := range []struct {
				id   int
				name string
			}{{3859, "多人联机"}, {1754, "大型多人在线"}, {3843, "在线合作"}, {1775, "玩家对战"}, {1663, "射击"}, {122, "角色扮演"}, {19, "动作"}, {21, "冒险"}, {9, "策略"}, {597, "休闲"}, {599, "模拟经营"}, {701, "体育"}, {699, "赛车"}} {
				if slices.Contains(tags, p.id) {
					labels = append(labels, p.name)
				}
			}
			labels = append(labels, year)
			lang := ""
			if chinese {
				lang = "zh"
				labels = append(labels, "简体中文")
			}
			l.localized(page, page, title, strings.Join(labels, " · "), "pcgame", lang)
		})
		return nil
	}
}
