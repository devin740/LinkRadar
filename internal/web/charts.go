package web

// Server-rendered charts (inline SVG / HTML). Colors are CSS custom properties defined in
// app.css (--series-1.., status tokens) with selected light and dark steps. Text always uses
// text inks; identity never relies on color alone (legend + labels + tooltip + table view).

import (
	"fmt"
	"html"
	"html/template"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/metrics"
)

func esc(s string) string { return html.EscapeString(s) }

// niceMax rounds up to a readable axis maximum.
func niceMax(v int) int {
	if v <= 4 {
		return 4
	}
	mag := math.Pow(10, math.Floor(math.Log10(float64(v))))
	for _, m := range []float64{1, 1.2, 1.6, 2, 2.4, 3, 4, 5, 6, 8, 10} {
		if float64(v) <= m*mag {
			return int(m * mag)
		}
	}
	return v
}

func compact(n int) string { return compactIn("zh-CN", n) }

// Use the same precision and scale for HTML and live API updates. Keep
// four-digit counts exact, including rates such as 5420 pages/hour.
func compactIn(lang string, n int) string {
	if n < 10_000 {
		return fmt.Sprint(n)
	}
	scale := 1000
	units := [3]string{"K", "M", "B"}
	switch lang {
	case "zh-CN", "zh-TW", "ja", "ko":
		scale = 10000
		units = [3]string{"万", "億", "兆"}
		switch lang {
		case "zh-CN":
			units[1] = "亿"
		case "zh-TW":
			units[0] = "萬"
		case "ko":
			units = [3]string{"만", "억", "조"}
		}
	case "de":
		units = [3]string{" Tsd.", " Mio.", " Mrd."}
	case "fr":
		units = [3]string{" k", " M", " Md"}
	case "es":
		units = [3]string{" mil", " M", " mil M"}
	case "it":
		units = [3]string{" mila", " Mln", " Mld"}
	case "pt-BR":
		units = [3]string{" mil", " mi", " bi"}
	case "ru":
		units = [3]string{" тыс.", " млн", " млрд"}
	case "th":
		units = [3]string{" พัน", " ล้าน", " พันล้าน"}
	}
	value := float64(n) / float64(scale)
	i := 0
	for i < len(units)-1 && math.Round(value*10) >= float64(scale)*10 {
		value /= float64(scale)
		i++
	}
	num := strings.TrimSuffix(fmt.Sprintf("%.1f", math.Round(value*10)/10), ".0")
	switch lang {
	case "fr", "de", "es", "it", "pt-BR", "ru":
		num = strings.Replace(num, ".", ",", 1)
	}
	return num + units[i]
}

// roundTopBar draws a bar anchored to the baseline with 4px rounded data-end (top).
func roundTopBar(x, y, w, h float64, class string) string {
	if h <= 0 {
		return ""
	}
	r := math.Min(4, math.Min(w/2, h))
	return fmt.Sprintf(`<path class="%s" d="M%.1f,%.1f V%.1f Q%.1f,%.1f %.1f,%.1f H%.1f Q%.1f,%.1f %.1f,%.1f V%.1f Z"/>`,
		class, x, y+h, y+r, x, y, x+r, y, x+w-r, x+w, y, x+w, y+r, y+h)
}

// Published resources supply all update events. Only the new-item total
// includes repositories. Never mutate the shared overview while filtering.
func resourceHours(points []metrics.HourPoint) []metrics.HourPoint {
	out := slices.Clone(points)
	for i := range out {
		out[i].Created -= out[i].Repositories
		out[i].Repositories = 0
	}
	return out
}

// hourlyChart: stacked bars (新增 at the baseline, 更新 on top) per hour, drawn in HTML so the
// text stays crisp at any width, with a KPI row (totals, peak, average, last hour), day
// separators and a hover tooltip (app.js). The table view below it carries the same data.
func hourlyChart(tr func(string) string, formatCount func(int) string, points []metrics.HourPoint, showUpdated bool) template.HTML {
	if len(points) == 0 {
		return ""
	}
	maxV, sumC, sumU, peak := 0, 0, 0, 0
	for i, p := range points {
		v := p.Created
		if showUpdated {
			v += p.Updated
		}
		if v > maxV {
			maxV, peak = v, i
		}
		sumC += p.Created
		sumU += p.Updated
	}
	top := niceMax(maxV)
	last := points[len(points)-1]
	if len(points) > 1 && time.Since(last.Start) < 20*time.Minute {
		last = points[len(points)-2] // the current hour has only just begun
	}
	active := 0
	for _, p := range points {
		if p.Created > 0 {
			active++
		}
	}
	avg := 0
	if active > 0 {
		avg = sumC / active
	}
	pk := points[peak].Start.In(cst)
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="hchart" role="img" aria-label="%s">`, esc(fmt.Sprintf(tr("每小时新增与更新资源数（最近 %d 小时）"), len(points))))
	kpi := func(label, value, sub string) {
		fmt.Fprintf(&b, `<div class="hc-kpi"><span class="hc-kl">%s</span><strong>%s</strong>`, esc(label), esc(value))
		if sub != "" {
			fmt.Fprintf(&b, `<small>%s</small>`, esc(sub))
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`<div class="hc-kpis">`)
	repos := 0
	for _, point := range points {
		repos += point.Repositories
	}
	breakdown := func(total, code int) string {
		return fmt.Sprintf("%s %s · %s %s", tr("资源"), formatCount(total-code), tr("代码"), formatCount(code))
	}
	kpi(tr("新增合计"), formatCount(sumC), breakdown(sumC, repos))
	if showUpdated {
		kpi(tr("更新合计"), formatCount(sumU), "")
	}
	peakNote := fmt.Sprintf("%s %02d:00 · %s", pk.Format("01-02"), pk.Hour(), breakdown(points[peak].Created, points[peak].Repositories))
	if showUpdated && points[peak].Updated > 0 {
		peakNote += fmt.Sprintf(" · %s %s", tr("更新"), formatCount(points[peak].Updated))
	}
	kpi(tr("峰值"), formatCount(maxV), peakNote)
	kpi(tr("平均每小时"), formatCount(avg), tr("有采集的时段"))
	kpi(tr("最近一小时"), formatCount(last.Created), fmt.Sprintf("%02d:00", last.Start.In(cst).Hour()))
	b.WriteString(`</div><div class="hc-body"><div class="hc-y" aria-hidden="true">`)
	for i := 0; i <= 4; i++ {
		fmt.Fprintf(&b, `<span style="bottom:%d%%">%s</span>`, i*25, esc(formatCount(top*i/4)))
	}
	b.WriteString(`</div><div class="hc-plot">`)
	for i := 1; i <= 4; i++ {
		fmt.Fprintf(&b, `<i class="hc-grid" style="bottom:%d%%"></i>`, i*25)
	}
	b.WriteString(`<div class="hc-cols">`)
	n := len(points)
	for i, p := range points {
		local := p.Start.In(cst)
		tip := fmt.Sprintf("%s %02d:00–%02d:00|%s|%d", local.Format("01-02"), local.Hour(), (local.Hour()+1)%24, tr("新增"), p.Created)
		if showUpdated {
			tip += fmt.Sprintf("|%s|%d", tr("更新"), p.Updated)
		}
		cls := "hc-col"
		if local.Hour() == 0 && i > 0 {
			cls += " day"
		}
		if i == n-1 {
			cls += " now"
		}
		if i == peak && maxV > 0 {
			cls += " peak"
		}
		fmt.Fprintf(&b, `<div class="%s" data-tip="%s">`, cls, esc(tip))
		if showUpdated && p.Updated > 0 {
			fmt.Fprintf(&b, `<span class="hc-u" style="height:%.2f%%"></span>`, 100*float64(p.Updated)/float64(top))
		}
		if p.Created > 0 {
			fmt.Fprintf(&b, `<span class="hc-c" style="height:%.2f%%"></span>`, 100*float64(p.Created)/float64(top))
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div></div><div class="hc-x" aria-hidden="true">`)
	for i, p := range points {
		local := p.Start.In(cst)
		if local.Hour()%6 != 0 {
			continue
		}
		label := fmt.Sprintf("%02d:00", local.Hour())
		cls := ""
		if local.Hour() == 0 {
			label, cls = local.Format("01-02"), ` class="d"`
		} else if local.Hour()%12 != 0 {
			cls = ` class="minor"`
		}
		fmt.Fprintf(&b, `<span%s style="left:clamp(18px,%.3f%%,100%% - 18px)">%s</span>`, cls, 100*(float64(i)+0.5)/float64(n), label)
	}
	b.WriteString(`</div></div><div class="hc-tip" hidden></div></div>`)
	return template.HTML(b.String())
}

// hourlyTable is the accessible table view of hourlyChart, including quiet hours.
func hourlyTable(tr func(string) string, points []metrics.HourPoint) template.HTML {
	var b strings.Builder
	fmt.Fprintf(&b, `<table class="data-table"><thead><tr><th>%s</th><th>%s</th><th>%s</th><th>%s</th><th>%s</th></tr></thead><tbody>`, tr("时段"), tr("新增"), tr("资源"), tr("代码"), tr("更新"))
	rows := 0
	for i := len(points) - 1; i >= 0; i-- {
		p := points[i]
		rows++
		fmt.Fprintf(&b, `<tr><td>%s</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td></tr>`, p.Start.In(cst).Format("01-02 15:00"), p.Created, p.Created-p.Repositories, p.Repositories, p.Updated)
	}
	if rows == 0 {
		fmt.Fprintf(&b, `<tr><td colspan="5">%s</td></tr>`, tr("该时段内没有新增或更新"))
	}
	b.WriteString(`</tbody></table>`)
	return template.HTML(b.String())
}

// sparkline: 7-30 points, de-emphasis line, latest point in the accent.
func sparkline(values []int, label string) template.HTML {
	if len(values) < 2 {
		return ""
	}
	const W, H = 96.0, 28.0
	maxV := 1
	total := 0
	for _, v := range values {
		maxV = max(maxV, v)
		total += v
	}
	step := W / float64(len(values)-1)
	var pts []string
	for i, v := range values {
		pts = append(pts, fmt.Sprintf("%.1f,%.1f", float64(i)*step, H-3-(H-6)*float64(v)/float64(maxV)))
	}
	last := values[len(values)-1]
	lx := W
	ly := H - 3 - (H-6)*float64(last)/float64(maxV)
	return template.HTML(fmt.Sprintf(`<svg class="spark" viewBox="-4 -2 %.0f %.0f" role="img" aria-label="%s"><title>%s：%s（合计 %d）</title><polyline points="%s"/><circle cx="%.1f" cy="%.1f" r="3"/></svg>`,
		W+8, H+4, esc(label), esc(label), esc(joinInts(values)), total, strings.Join(pts, " "), lx, ly))
}

func joinInts(v []int) string {
	s := make([]string, len(v))
	for i, x := range v {
		s[i] = fmt.Sprint(x)
	}
	return strings.Join(s, " / ")
}

// hbars: horizontal magnitude bars (one hue), value printed in text ink at the end.
func hbars(tr func(string) string, formatCount func(int) string, items []metrics.NamedCount, limit int, linkPrefix string) template.HTML {
	if limit > 0 && len(items) > limit {
		other := metrics.NamedCount{Key: "", Name: "其他", Count: 0}
		for _, it := range items[limit-1:] {
			other.Count += it.Count
		}
		items = append(append([]metrics.NamedCount{}, items[:limit-1]...), other)
	}
	maxV := 1
	for _, it := range items {
		maxV = max(maxV, it.Count)
	}
	var b strings.Builder
	b.WriteString(`<ul class="hbars">`)
	for _, it := range items {
		w := 100 * float64(it.Count) / float64(maxV)
		label := tr(it.Name)
		name := esc(label)
		if linkPrefix != "" && it.Key != "" {
			name = fmt.Sprintf(`<a href="%s%s">%s</a>`, linkPrefix, esc(it.Key), name)
		}
		fmt.Fprintf(&b, `<li title="%s：%d"><span class="hb-label">%s</span><span class="hb-track"><span class="hb-fill" style="width:%.1f%%"></span></span><span class="hb-value">%s</span></li>`,
			esc(label), it.Count, name, math.Max(w, 0.8), formatCount(it.Count))
	}
	if len(items) == 0 {
		fmt.Fprintf(&b, `<li class="muted">%s</li>`, tr("暂无数据"))
	}
	b.WriteString(`</ul>`)
	return template.HTML(b.String())
}

// runBar: thin segmented status bar for a source's 24h runs, counts as text beside it.
func runBar(tr func(string) string, ok, partial, failed int) template.HTML {
	total := ok + partial + failed
	if total == 0 {
		return template.HTML(`<span class="muted small">` + esc(tr("24 小时内未运行")) + `</span>`)
	}
	seg := func(n int, cls string) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprintf(`<span class="seg %s" style="flex:%d"></span>`, cls, n)
	}
	txt := esc(fmt.Sprintf(tr("%d 成功 · %d 部分 · %d 失败"), ok, partial, failed))
	return template.HTML(fmt.Sprintf(`<span class="runbar" title="%s"><span class="segbar">%s%s%s</span><span class="small">%s</span></span>`,
		txt, seg(ok, "st-good"), seg(partial, "st-warning"), seg(failed, "st-critical"), txt))
}

// statusBadge: status color always paired with an icon and a text label.
func statusBadge(level, text string) template.HTML {
	icon := map[string]string{metrics.Good: "✓", metrics.Warning: "!", metrics.Serious: "!", metrics.Critical: "×", metrics.Idle: "–"}[level]
	if icon == "" {
		icon = "·"
	}
	return template.HTML(fmt.Sprintf(`<span class="status st-%s"><span class="status-ico" aria-hidden="true">%s</span>%s</span>`, esc(level), icon, esc(text)))
}

func deltaText(tr func(string) string, cur, prev int) template.HTML {
	if prev == 0 && cur == 0 {
		return template.HTML(`<span class="delta">` + esc(tr("与前 24 小时持平")) + `</span>`)
	}
	d := cur - prev
	cls, sign := "delta-up", "+"
	if d < 0 {
		cls, sign = "delta-down", ""
	} else if d == 0 {
		return template.HTML(`<span class="delta">` + esc(tr("与前 24 小时持平")) + `</span>`)
	}
	return template.HTML(fmt.Sprintf(`<span class="delta %s">%s</span>`, cls, esc(fmt.Sprintf(tr("%s%d 较前 24 小时"), sign, d))))
}

func since(t *time.Time) string {
	if t == nil {
		return "—"
	}
	return ago(*t)
}

func usageText(pct int) string {
	if pct < 0 {
		return "—"
	}
	return fmt.Sprintf("%d%%", min(100, pct))
}

// usageRing is a donut for a usage percentage (high is bad); pct < 0 means unknown.
func usageRing(pct int, label string) template.HTML {
	level := "good"
	switch {
	case pct < 0:
		level = "idle"
	case pct >= 90:
		level = "serious"
	case pct >= 70:
		level = "warning"
	}
	const r = 26.0
	circ := 2 * 3.14159265 * r
	p := float64(max(min(pct, 100), 0)) / 100
	text := usageText(pct)
	return template.HTML(fmt.Sprintf(`<svg class="ring ring-%s" viewBox="0 0 64 64" width="64" height="64" role="img" aria-label="%s：%s"><title>%s：%s</title>`+
		`<circle cx="32" cy="32" r="%.0f" class="ring-bg"/><circle cx="32" cy="32" r="%.0f" class="ring-fg" stroke-dasharray="%.1f %.1f" transform="rotate(-90 32 32)"/>`+
		`<text x="32" y="36" text-anchor="middle">%s</text></svg>`, level, esc(label), text, esc(label), text, r, r, circ*p, circ, text))
}

// ring is a small donut gauge: value of total (or a percentage when total is 100), with the
// number in the middle. Color by level: good (>= goodAt %), warning, serious.
func ring(value, total int, label string) template.HTML {
	pct := 0.0
	if total > 0 {
		pct = float64(value) / float64(total)
	}
	if pct > 1 {
		pct = 1
	}
	level := "good"
	switch {
	case total <= 0:
		level = "idle"
	case pct < 0.5:
		level = "serious"
	case pct < 0.8:
		level = "warning"
	}
	const r = 26.0
	circ := 2 * 3.14159265 * r
	text := fmt.Sprintf("%d%%", int(pct*100+0.5))
	if total != 100 && total > 0 {
		text = fmt.Sprintf("%d/%d", value, total)
	}
	if total <= 0 {
		text = "—"
	}
	return template.HTML(fmt.Sprintf(`<svg class="ring ring-%s" viewBox="0 0 64 64" width="64" height="64" role="img" aria-label="%s：%s"><title>%s：%s</title>`+
		`<circle cx="32" cy="32" r="%.0f" class="ring-bg"/><circle cx="32" cy="32" r="%.0f" class="ring-fg" stroke-dasharray="%.1f %.1f" transform="rotate(-90 32 32)"/>`+
		`<text x="32" y="36" text-anchor="middle">%s</text></svg>`, level, esc(label), text, esc(label), text, r, r, circ*pct, circ, text))
}
