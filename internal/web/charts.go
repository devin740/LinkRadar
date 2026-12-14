package web

// Server-rendered charts (inline SVG / HTML). Colors are CSS custom properties defined in
// app.css (--series-1.., status tokens) with selected light and dark steps. Text always uses
// text inks; identity never relies on color alone (legend + labels + tooltip + table view).

import (
	"fmt"
	"html"
	"html/template"
	"math"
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
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if float64(v) <= m*mag {
			return int(m * mag)
		}
	}
	return v
}

func compact(n int) string { return compactIn("zh-CN", n) }

// compactIn shortens large counts the way readers of lang expect: 万/만 groups of 10⁴ in
// Chinese, Japanese and Korean, K/M elsewhere.
func compactIn(lang string, n int) string {
	switch lang {
	case "zh-CN", "zh-TW", "ja", "ko":
		unit := map[string]string{"ko": "만"}[lang]
		if unit == "" {
			unit = "万"
		}
		switch {
		case n >= 100_000_000:
			return fmt.Sprintf("%.1f亿", float64(n)/1e8)
		case n >= 10_000:
			return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e4), ".0") + unit
		}
	default:
		switch {
		case n >= 1_000_000:
			return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
		case n >= 10_000:
			return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e3), ".0") + "K"
		}
	}
	return fmt.Sprintf("%d", n)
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

// hourlyChart: stacked bars (新增 series-1 at the baseline, 更新 series-2 on top) per hour.
func hourlyChart(tr func(string) string, points []metrics.HourPoint, showUpdated bool) template.HTML {
	const W, H, padL, padR, padT, padB = 720.0, 200.0, 36.0, 8.0, 12.0, 26.0
	maxV := 0
	for _, p := range points {
		v := p.Created
		if showUpdated {
			v += p.Updated
		}
		maxV = max(maxV, v)
	}
	top := niceMax(maxV)
	plotW, plotH := W-padL-padR, H-padT-padB
	n := float64(len(points))
	slot := plotW / n
	bw := math.Max(2, slot-2) // 2px surface gap between adjacent bars
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="chart" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s" preserveAspectRatio="none">`, W, H, esc(fmt.Sprintf(tr("每小时新增与更新资源数（最近 %d 小时）"), len(points))))
	for i := 0; i <= 2; i++ {
		v := top * i / 2
		y := padT + plotH - plotH*float64(v)/float64(top)
		fmt.Fprintf(&b, `<line class="grid" x1="%.0f" x2="%.0f" y1="%.1f" y2="%.1f"/><text class="tick" x="%.0f" y="%.1f" text-anchor="end">%s</text>`,
			padL, W-padR, y, y, padL-6, y+4, compact(v))
	}
	for i, p := range points {
		x := padL + float64(i)*slot + (slot-bw)/2
		hc := plotH * float64(p.Created) / float64(top)
		hu := 0.0
		if showUpdated {
			hu = plotH * float64(p.Updated) / float64(top)
		}
		base := padT + plotH
		local := p.Start.In(cst)
		tip := fmt.Sprintf("%s %02d:00–%02d:00 · %s %d", local.Format("01-02"), local.Hour(), (local.Hour()+1)%24, tr("新增"), p.Created)
		if showUpdated {
			tip += fmt.Sprintf(" · %s %d", tr("更新"), p.Updated)
		}
		fmt.Fprintf(&b, `<g class="bar-g"><title>%s</title><rect class="hit" x="%.1f" y="%.0f" width="%.1f" height="%.0f"/>`, esc(tip), padL+float64(i)*slot, padT, slot, plotH)
		if hu > 0 && hc > 0 {
			// stacked: lower segment square-topped, 2px gap, rounded data-end on the top segment
			fmt.Fprintf(&b, `<rect class="s1" x="%.1f" y="%.1f" width="%.1f" height="%.1f"/>`, x, base-hc, bw, hc)
			b.WriteString(roundTopBar(x, base-hc-hu, bw, math.Max(0, hu-2), "s2"))
		} else if hc > 0 {
			b.WriteString(roundTopBar(x, base-hc, bw, hc, "s1"))
		} else if hu > 0 {
			b.WriteString(roundTopBar(x, base-hu, bw, hu, "s2"))
		}
		b.WriteString(`</g>`)
		if local.Hour()%6 == 0 {
			fmt.Fprintf(&b, `<text class="tick" x="%.1f" y="%.0f" text-anchor="middle">%02d:00</text>`, x+bw/2, H-8, local.Hour())
		}
	}
	fmt.Fprintf(&b, `<line class="axis" x1="%.0f" x2="%.0f" y1="%.1f" y2="%.1f"/>`, padL, W-padR, padT+plotH, padT+plotH)
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// hourlyTable is the accessible table view of hourlyChart (non-zero hours only).
func hourlyTable(tr func(string) string, points []metrics.HourPoint) template.HTML {
	var b strings.Builder
	fmt.Fprintf(&b, `<table class="data-table"><thead><tr><th>%s</th><th>%s</th><th>%s</th></tr></thead><tbody>`, tr("时段"), tr("新增"), tr("更新"))
	rows := 0
	for i := len(points) - 1; i >= 0; i-- {
		p := points[i]
		if p.Created == 0 && p.Updated == 0 {
			continue
		}
		rows++
		fmt.Fprintf(&b, `<tr><td>%s</td><td>%d</td><td>%d</td></tr>`, p.Start.In(cst).Format("01-02 15:00"), p.Created, p.Updated)
	}
	if rows == 0 {
		fmt.Fprintf(&b, `<tr><td colspan="3">%s</td></tr>`, tr("该时段内没有新增或更新"))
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
func hbars(tr func(string) string, items []metrics.NamedCount, limit int, linkPrefix string) template.HTML {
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
			esc(label), it.Count, name, math.Max(w, 0.8), compact(it.Count))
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
	text := fmt.Sprintf("%d%%", pct)
	if pct < 0 {
		text = "—"
	}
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
