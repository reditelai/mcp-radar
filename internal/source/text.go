// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

package source

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/net/html"

	"github.com/reditelai/mcp-radar/internal/config"
)

// HTMLText turns HTML (or plain text) into readable text: no tags, no
// scripts or styles, blocks on separate lines. n > 0 limits the length.
func HTMLText(s string, n int) string {
	if !strings.ContainsAny(s, "<&") {
		return limit(strings.TrimSpace(s), n)
	}
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return limit(tidy(b.String()), n)
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "noscript", "svg", "head", "nav", "footer":
				if z.Token().Type == html.StartTagToken {
					skip++
				}
			case "br", "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "section", "article", "table":
				b.WriteByte('\n')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "noscript", "svg", "head", "nav", "footer":
				if skip > 0 {
					skip--
				}
			case "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "section", "article", "table":
				b.WriteByte('\n')
			}
		}
		if n > 0 && b.Len() > n*8 {
			return limit(tidy(b.String()), n)
		}
	}
}

// tidy collapses spaces inside lines and drops empty lines.
func tidy(s string) string {
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

func limit(s string, n int) string {
	if n <= 0 {
		return s
	}
	return cut(s, n)
}

// FullTextLen is the most rd_get_item returns.
const FullTextLen = 12000

// Page fetches a link and returns its readable text, for rd_get_item.
func (f *Fetcher) Page(ctx context.Context, s *config.Source, link string) (string, error) {
	if !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
		return "", fmt.Errorf("položka nemá odkaz na web")
	}
	// The source's headers (possibly a key) go only to the source's own
	// host: a link may lead anywhere.
	src := &config.Source{}
	if sameHost(link, s.URL) {
		src = s
	}
	data, err := f.do(ctx, src, http.MethodGet, link, "", nil, "text/html, text/plain;q=0.9, */*;q=0.5")
	if err != nil {
		return "", err
	}
	ct := http.DetectContentType(data)
	if strings.HasPrefix(ct, "application/pdf") || !strings.HasPrefix(ct, "text/") {
		return "", fmt.Errorf("odkaz nevede na text, ale na %s; otevřete ho v prohlížeči", ct)
	}
	return HTMLText(string(data), FullTextLen), nil
}

func sameHost(a, b string) bool {
	host := func(u string) string {
		u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
		if i := strings.IndexAny(u, "/?#"); i >= 0 {
			u = u[:i]
		}
		return strings.ToLower(u)
	}
	return host(a) == host(b)
}
