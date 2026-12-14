package crawler

import (
	"bufio"
	"strconv"
	"strings"
	"time"
)

// Robots is a parsed robots.txt for one user-agent (RFC 9309 matching: the group for the
// most specific matching agent, else "*"; longest matching rule wins, Allow wins ties;
// "*" wildcards and "$" anchors in paths).
type Robots struct {
	rules      []robotsRule
	CrawlDelay time.Duration
	Sitemaps   []string // "Sitemap:" lines (they apply to every agent)
}

type robotsRule struct {
	allow   bool
	pattern string
}

// AllowAll is the policy used when a site has no robots.txt (4xx).
var AllowAll = &Robots{}

// DisallowAll is used while robots.txt is unavailable (5xx / network), per RFC 9309 §2.3.1.4.
var DisallowAll = &Robots{rules: []robotsRule{{allow: false, pattern: "/"}}}

// ParseRobots parses body for the agent token (e.g. "linkradar"; case-insensitive).
func ParseRobots(body, agent string) *Robots {
	agent = strings.ToLower(agent)
	type group struct {
		agents []string
		rules  []robotsRule
		delay  time.Duration
	}
	var groups []*group
	var cur *group
	var sitemaps []string
	lastWasAgent := false
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 64<<10), 512<<10)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch k {
		case "user-agent":
			if !lastWasAgent || cur == nil {
				cur = &group{}
				groups = append(groups, cur)
			}
			cur.agents = append(cur.agents, strings.ToLower(v))
			lastWasAgent = true
			continue
		case "allow", "disallow":
			if cur != nil && (v != "" || k == "allow") {
				if v != "" {
					cur.rules = append(cur.rules, robotsRule{allow: k == "allow", pattern: v})
				}
			}
		case "sitemap":
			if (strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://")) && len(sitemaps) < 20 {
				sitemaps = append(sitemaps, v)
			}
			continue // not part of a group; does not end an agent list
		case "crawl-delay":
			if cur != nil {
				if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
					cur.delay = time.Duration(f * float64(time.Second))
				}
			}
		}
		lastWasAgent = false
	}
	var best, star *group
	bestLen := 0
	for _, g := range groups {
		for _, a := range g.agents {
			if a == "*" {
				if star == nil {
					star = g
				}
				continue
			}
			if a != "" && strings.Contains(agent, a) && len(a) > bestLen {
				best, bestLen = g, len(a)
			}
		}
	}
	if best == nil {
		best = star
	}
	if best == nil {
		if len(sitemaps) > 0 {
			return &Robots{Sitemaps: sitemaps}
		}
		return AllowAll
	}
	return &Robots{rules: best.rules, CrawlDelay: best.delay, Sitemaps: sitemaps}
}

// Allowed reports whether path (with query) may be fetched.
func (r *Robots) Allowed(path string) bool {
	if r == nil || len(r.rules) == 0 {
		return true
	}
	if path == "" {
		path = "/"
	}
	matchLen, allow := -1, true
	for _, rule := range r.rules {
		if n, ok := robotsMatch(rule.pattern, path); ok {
			if n > matchLen || (n == matchLen && rule.allow) {
				matchLen, allow = n, rule.allow
			}
		}
	}
	return allow
}

// robotsMatch matches a robots path pattern ("*" any run, trailing "$" end anchor) as a
// prefix of path; it returns the pattern length used for precedence.
func robotsMatch(pattern, path string) (int, bool) {
	anchored := strings.HasSuffix(pattern, "$")
	p := strings.TrimSuffix(pattern, "$")
	var match func(p, s string) bool
	match = func(p, s string) bool {
		for len(p) > 0 {
			if p[0] == '*' {
				p = p[1:]
				if len(p) == 0 {
					return true
				}
				for i := 0; i <= len(s); i++ {
					if match(p, s[i:]) {
						return true
					}
				}
				return false
			}
			if len(s) == 0 || p[0] != s[0] {
				return false
			}
			p, s = p[1:], s[1:]
		}
		return !anchored || len(s) == 0
	}
	return len(pattern), match(p, path)
}
