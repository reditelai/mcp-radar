// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

package radar

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/reditelai/mcp-radar/internal/config"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fake serves a feed, a JSON API and a SPARQL endpoint whose content the
// test changes. Values are made up.
type fake struct {
	mu         sync.Mutex
	feed       []string // item titles, newest first
	rows       []string
	requests   int
	lastBody   string
	lastMethod string
	fail       bool
}

func (f *fake) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	if f.fail {
		http.Error(w, "nejde", http.StatusBadGateway)
		return
	}
	switch r.URL.Path {
	case "/web":
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!DOCTYPE html><html><head><link rel="alternate" type="application/rss+xml" href="/rss?z"></head><body>x</body></html>`))
	case "/blog":
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!DOCTYPE html><html><head><title>WP</title></head><body>x</body></html>`))
	case "/rss", "/feed/":
		var b strings.Builder
		b.WriteString(`<?xml version="1.0"?><rss version="2.0"><channel><title>T</title>`)
		for i, t := range f.feed {
			fmt.Fprintf(&b, `<item><guid>g-%s</guid><title>%s</title><link>https://example.cz/%d</link><pubDate>Mon, 0%d Nov 2026 10:00:00 +0100</pubDate><description>&lt;p&gt;Text &lt;b&gt;%s&lt;/b&gt;&lt;/p&gt;</description></item>`, t, t, i, 9-i, t)
		}
		b.WriteString(`</channel></rss>`)
		w.Write([]byte(b.String()))
	case "/api":
		var items []map[string]any
		for _, t := range f.rows {
			items = append(items, map[string]any{"cislo": t, "nazev": "Předpis " + t, "vyhlaseno": "2026-11-20", "eli": "https://example.cz/eli/" + t})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"vysledky": items}})
	case "/sparql":
		r.ParseForm()
		f.lastBody = r.Form.Get("query")
		f.lastMethod = r.Method
		var bindings []map[string]any
		for _, t := range f.rows {
			bindings = append(bindings, map[string]any{
				"akt":   map[string]string{"type": "uri", "value": "https://example.cz/akt/" + t},
				"cit":   map[string]string{"type": "literal", "value": t + "/2026 Sb."},
				"datum": map[string]string{"type": "literal", "value": "2026-11-20"},
			})
		}
		w.Header().Set("Content-Type", "application/sparql-results+json")
		json.NewEncoder(w).Encode(map[string]any{"results": map[string]any{"bindings": bindings}})
	case "/page":
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><style>x{}</style></head><body><nav>menu</nav><h1>Oznámení</h1><p>Staré adresy platí do 30. 11.</p><script>x()</script></body></html>`))
	default:
		http.NotFound(w, r)
	}
}

type env struct {
	t    *testing.T
	f    *fake
	srv  *httptest.Server
	r    *Radar
	now  time.Time
	dir  string
	cfg  string
	sent []time.Duration
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, f: &fake{}, now: time.Date(2026, 12, 2, 7, 0, 0, 0, time.UTC)}
	e.srv = httptest.NewServer(http.HandlerFunc(e.f.handler))
	t.Cleanup(e.srv.Close)
	e.dir = t.TempDir()
	e.cfg = filepath.Join(e.dir, "system", "radar.json")
	os.MkdirAll(filepath.Dir(e.cfg), 0o755)
	e.r = New(e.cfg, filepath.Join(e.dir, "system", "radar-stav.json"), filepath.Join(e.dir, "secrets"), "test")
	e.r.Client = e.srv.Client()
	e.r.Now = func() time.Time { return e.now }
	e.r.Sleep = func(d time.Duration) { e.sent = append(e.sent, d) }
	e.r.LockWait = time.Second
	return e
}

func (e *env) config(sources string, hosts string) {
	if hosts == "" {
		hosts = "{}"
	}
	data := strings.ReplaceAll(fmt.Sprintf(`{"sources": [%s], "hosts": %s}`, sources, hosts), "SRV", e.srv.URL)
	if err := os.WriteFile(e.cfg, []byte(data), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) pass() *PassResult {
	e.t.Helper()
	res, err := e.r.NextPass(context.Background(), true)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func titles(res *PassResult) string {
	var t []string
	for _, it := range res.Items {
		t = append(t, it.Title)
	}
	return strings.Join(t, ",")
}

const feedSrc = `{"id": "urad", "name": "Úřad", "why": "změny služeb", "kind": "feed", "url": "SRV/rss"}`

func TestFeedFirstPassIsHistoryThenNewItems(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"b", "a"}
	e.config(feedSrc, "")
	res := e.pass()
	if len(res.Items) != 0 || res.Sources[0].Status != "started" {
		t.Fatalf("first pass must only mark history seen: %+v", res)
	}
	e.f.feed = []string{"c", "b", "a"}
	e.now = e.now.Add(24 * time.Hour)
	res = e.pass()
	if titles(res) != "c" || res.Sources[0].Status != "checked" || res.Sources[0].Why != "změny služeb" {
		t.Fatalf("second pass: %+v", res)
	}
	if res.Items[0].Summary != "Text c" || res.Items[0].Link != "https://example.cz/0" {
		t.Fatalf("item: %+v", res.Items[0])
	}
	// Not marked: comes again, even when the source is not due.
	e.now = e.now.Add(time.Hour)
	res = e.pass()
	if titles(res) != "c" || res.Sources[0].Status != "not_due" {
		t.Fatalf("pending must stay: %+v", res)
	}
	m, err := e.r.MarkSeen(nil, true)
	if err != nil || m.Marked != 1 || m.Left != 0 {
		t.Fatalf("mark: %+v %v", m, err)
	}
	e.now = e.now.Add(24 * time.Hour)
	if res = e.pass(); len(res.Items) != 0 {
		t.Fatalf("after marking nothing new: %+v", res)
	}
}

func TestMarkByKeyAndUnknown(t *testing.T) {
	e := newEnv(t)
	e.config(feedSrc, "")
	e.pass()
	e.f.feed = []string{"x", "y"}
	e.now = e.now.Add(24 * time.Hour)
	res := e.pass()
	if len(res.Items) != 2 {
		t.Fatalf("%+v", res)
	}
	m, err := e.r.MarkSeen([]string{res.Items[0].Key, "urad:nic"}, false)
	if err != nil || m.Marked != 1 || m.Left != 1 || len(m.Unknown) != 1 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestFilterIgnoresCaseAndDiacritics(t *testing.T) {
	e := newEnv(t)
	e.config(strings.Replace(feedSrc, `"url"`, `"include": ["ZMĚNA"], "exclude": ["inzerát"], "url"`, 1), "")
	e.pass()
	e.f.feed = []string{"Zmena URL", "Inzerat zmena", "Metodika"}
	e.now = e.now.Add(24 * time.Hour)
	if got := titles(e.pass()); got != "Zmena URL" {
		t.Fatalf("filter: %q", got)
	}
}

func TestTooManyNewItemsKeepsNewest(t *testing.T) {
	e := newEnv(t)
	e.config(strings.Replace(feedSrc, `"url"`, `"max_items": 2, "url"`, 1), "")
	e.pass()
	e.f.feed = []string{"n1", "n2", "n3", "n4"}
	e.now = e.now.Add(24 * time.Hour)
	res := e.pass()
	if titles(res) != "n1,n2" || res.Sources[0].Dropped != 2 {
		t.Fatalf("%+v", res)
	}
	e.r.MarkSeen(nil, true)
	e.now = e.now.Add(24 * time.Hour)
	if res = e.pass(); len(res.Items) != 0 || res.Sources[0].Dropped != 0 {
		t.Fatalf("dropped items must not come back: %+v", res)
	}
}

func TestErrorsKeepStateAndCountDays(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"a"}
	e.config(feedSrc, "")
	e.pass()
	e.f.fail = true
	for i := 0; i < 4; i++ {
		e.now = e.now.Add(24 * time.Hour)
		e.pass()
	}
	res := e.pass()
	if res.Sources[0].FailingDays != 3 || !strings.Contains(res.Sources[0].Error, "502") {
		t.Fatalf("%+v", res.Sources[0])
	}
	e.f.fail = false
	e.f.feed = []string{"b", "a"}
	e.now = e.now.Add(24 * time.Hour)
	res = e.pass()
	if titles(res) != "b" || res.Sources[0].FailingDays != 0 || res.Sources[0].Error != "" {
		t.Fatalf("after recovery: %+v", res)
	}
}

func TestChangedSourceStartsAgain(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"a"}
	e.config(feedSrc, "")
	e.pass()
	e.f.feed = []string{"b", "a"}
	e.config(strings.Replace(feedSrc, "SRV/rss", "SRV/rss?x=1", 1), "")
	e.now = e.now.Add(time.Hour)
	res := e.pass()
	if len(res.Items) != 0 || res.Sources[0].Status != "started" {
		t.Fatalf("a changed source must start again, not flood: %+v", res)
	}
}

func TestRetentionForgetsOldIDs(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"a", "b"}
	e.config(feedSrc, "")
	e.pass()
	e.f.feed = []string{"c"}
	for i := 0; i < 100; i++ {
		e.now = e.now.Add(24 * time.Hour)
		e.pass()
		e.r.MarkSeen(nil, true)
	}
	l, _ := e.r.List()
	if l.Sources[0].Seen != 1 {
		t.Fatalf("ids gone from the feed for 90+ days must be forgotten: %+v", l.Sources[0])
	}
}

func TestJSONAndSPARQLIncremental(t *testing.T) {
	e := newEnv(t)
	e.f.rows = []string{"10", "11"}
	e.config(`{"id": "api", "name": "API", "why": "w", "kind": "json", "url": "SRV/api?od={{since}}",
	  "items": "data.vysledky", "fields": {"id": "cislo", "title": "nazev", "link": "eli", "date": "vyhlaseno"}},
	 {"id": "sb", "name": "Sbírka", "why": "w", "kind": "sparql", "url": "SRV/sparql",
	  "query": "SELECT ?akt ?cit ?datum WHERE { FILTER(?datum >= \"{{since}}\"^^xsd:date \u0026\u0026 STR(?r) >= \"{{since_year}}\") ?s <https://slovník.gov.cz/datový/sbírka/pojem/rok-předpisu> ?r }",
	  "fields": {"id": "akt", "title": "cit", "link": "akt", "date": "datum"}}`, "")
	e.pass()
	if e.f.lastMethod != "GET" || !strings.Contains(e.f.lastBody, `"2026"`) || !strings.Contains(e.f.lastBody, "slovník.gov.cz/datový") {
		t.Fatalf("SPARQL goes by GET with since_year and diacritics intact: %s %s", e.f.lastMethod, e.f.lastBody)
	}
	if !strings.Contains(e.f.lastBody, `"2026-11-02"`) {
		t.Fatalf("first look is 30 days back: %s", e.f.lastBody)
	}
	e.f.rows = []string{"11", "12"}
	e.now = e.now.Add(24 * time.Hour)
	res := e.pass()
	if titles(res) != "Předpis 12,12/2026 Sb." {
		t.Fatalf("%q", titles(res))
	}
	if !strings.Contains(e.f.lastBody, `"2026-11-29"`) {
		t.Fatalf("since = last success minus overlap: %s", e.f.lastBody)
	}
	if res.Items[1].Date != "2026-11-20" || res.Items[1].Link != "https://example.cz/akt/12" {
		t.Fatalf("%+v", res.Items[1])
	}
}

func TestHostLimits(t *testing.T) {
	e := newEnv(t)
	e.config(feedSrc+`, {"id": "druhy", "name": "D", "why": "w", "kind": "feed", "url": "SRV/rss?d"},
	  {"id": "treti", "name": "T", "why": "w", "kind": "feed", "url": "SRV/rss?t"}`,
		`{"127.0.0.1": {"per_day": 2, "gap_seconds": 10}}`)
	res := e.pass()
	if res.Sources[2].Status != "rate_limited" || e.f.requests != 2 {
		t.Fatalf("third request over the daily limit must not go out: %+v, %d requests", res.Sources, e.f.requests)
	}
	if len(e.sent) != 1 || e.sent[0] != 10*time.Second {
		t.Fatalf("gap between requests: %v", e.sent)
	}
	// The rate limited source waited longest, so it goes first next pass.
	e.now = e.now.Add(25 * time.Hour)
	res = e.pass()
	if res.Sources[2].Status != "started" {
		t.Fatalf("%+v", res.Sources[2])
	}
}

func TestCheckAndGetItem(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"a", "b", "c"}
	e.config("", "")
	c, err := e.r.Check(context.Background(), "", []byte(strings.Replace(feedSrc, "SRV", e.srv.URL, 1)))
	if err != nil || c.Fetched != 3 || len(c.Newest) != 3 || c.Newest[0].Title != "a" {
		t.Fatalf("%+v %v", c, err)
	}
	if l, _ := e.r.List(); len(l.Sources) != 0 {
		t.Fatal("check must not add the source")
	}
	e.config(strings.Replace(feedSrc, `"url": "SRV/rss"`, `"url": "SRV/rss"`, 1), "")
	e.pass()
	e.f.feed = []string{"d", "a"}
	e.now = e.now.Add(24 * time.Hour)
	res := e.pass()
	// Point the item's link at the test page.
	st, _ := os.ReadFile(e.r.StatePath)
	os.WriteFile(e.r.StatePath, []byte(strings.ReplaceAll(string(st), "https://example.cz/0", e.srv.URL+"/page")), 0o600)
	it, err := e.r.GetItem(context.Background(), res.Items[0].Key)
	if err != nil || it.Text != "Oznámení\nStaré adresy platí do 30. 11." {
		t.Fatalf("%+v %v", it, err)
	}
}

func TestSecretsGoOnlyToTheSourceHost(t *testing.T) {
	e := newEnv(t)
	var got []string
	e.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		e.f.handler(w, r)
	})
	os.MkdirAll(e.r.SecretsDir, 0o700)
	os.WriteFile(filepath.Join(e.r.SecretsDir, "token.txt"), []byte("tajne\n"), 0o600)
	e.config(strings.Replace(feedSrc, `"url"`, `"headers": {"Authorization": "Bearer {{secret:token.txt}}"}, "url"`, 1), "")
	e.pass()
	if len(got) != 1 || got[0] != "Bearer tajne" {
		t.Fatalf("%q", got)
	}
	l, _ := e.r.List()
	b, _ := json.Marshal(l)
	if strings.Contains(string(b), "tajne") {
		t.Fatal("the key must never appear in a tool result")
	}
}

func TestMissingSecretIsAnError(t *testing.T) {
	e := newEnv(t)
	e.config(strings.Replace(feedSrc, `"url"`, `"headers": {"X-Key": "{{secret:chybi.txt}}"}, "url"`, 1), "")
	res := e.pass()
	if res.Sources[0].Status != "error" || !strings.Contains(res.Sources[0].Error, "chybi.txt") || e.f.requests != 0 {
		t.Fatalf("%+v", res.Sources[0])
	}
}

func TestCheckFindsTheFeedOfAWebPage(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"a", "b"}
	e.config("", "")
	for page, want := range map[string]string{"/web": "/rss?z", "/blog": "/feed/"} {
		src := strings.Replace(strings.Replace(feedSrc, "SRV/rss", "SRV"+page, 1), "SRV", e.srv.URL, 1)
		c, err := e.r.Check(context.Background(), "", []byte(src))
		if err != nil || c.FeedURL != e.srv.URL+want || c.Fetched != 2 || !strings.Contains(c.Note, want) {
			t.Fatalf("%s: %+v %v", page, c, err)
		}
	}
	// The daily pass does not guess: a web page is an error that points to rd_check.
	e.config(strings.Replace(feedSrc, "SRV/rss", "SRV/blog", 1), "")
	res := e.pass()
	if res.Sources[0].Status != "error" || !strings.Contains(res.Sources[0].Error, "rd_check") {
		t.Fatalf("%+v", res.Sources[0])
	}
}

func TestPassReportsWhatTheSourceReturned(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"a", "b", "c"}
	e.config(strings.Replace(feedSrc, `"kind"`, `"exclude": ["b"], "kind"`, 1), "")
	e.pass()
	e.now = e.now.Add(24 * time.Hour)
	res := e.pass()
	r := res.Sources[0]
	if r.Status != "checked" || r.New != 0 || r.Fetched == nil || *r.Fetched != 3 || *r.AfterFilter != 2 {
		t.Fatalf("nothing new, but the source returned 3 and the filter left 2: %+v", r)
	}
	l, _ := e.r.List()
	if l.Sources[0].Fetched == nil || *l.Sources[0].Fetched != 3 || *l.Sources[0].AfterFilter != 2 {
		t.Fatalf("%+v", l.Sources[0])
	}
}

func TestReportSchedule(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"a"}
	day := strings.ToLower(e.now.Weekday().String()[:3])
	e.config(feedSrc, "")
	// Patch in the report section: today is a report day, plus tomorrow.
	tomorrow := strings.ToLower(e.now.AddDate(0, 0, 1).Weekday().String()[:3])
	data, _ := os.ReadFile(e.cfg)
	os.WriteFile(e.cfg, []byte(strings.Replace(string(data), `"hosts"`,
		`"report": {"days": ["`+day+`", "`+tomorrow+`"], "channels": ["mail"], "when_empty": "say"}, "hosts"`, 1)), 0o600)
	next := func() *PassResult {
		res, err := e.r.NextPass(context.Background(), false)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if r := next(); !r.Due || r.Report.In != "brief" || r.Report.WhenEmpty != "say" || r.Report.Channels[0] != "mail" || e.f.requests != 1 {
		t.Fatalf("report day: %+v, %d requests", r, e.f.requests)
	}
	e.now = e.now.Add(2 * time.Hour)
	if r := next(); r.Due || e.f.requests != 1 || r.NextReport != dateOf(e.now).AddDate(0, 0, 1).Format("2006-01-02 15:04") {
		t.Fatalf("one report a day, nothing fetched: %+v", r)
	}
	// Tomorrow missed; the day after (not a report day) catches up.
	e.now = e.now.AddDate(0, 0, 2)
	if r := next(); !r.Due {
		t.Fatalf("a missed report day is caught up: %+v", r)
	}
	// force fetches any day and does not move the schedule.
	e.now = e.now.Add(time.Hour)
	if r := e.pass(); !r.Due || len(r.Sources) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestDefaultReportIsMonday(t *testing.T) {
	days := (config.Report{}).ReportDays()
	if len(days) != 1 || !days[time.Monday] {
		t.Fatal(days)
	}
	mon := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC) // a Monday
	if !reportDue(mon, time.Time{}, days, 0) || reportDue(mon.Add(time.Hour), mon, days, 0) || !reportDue(mon.AddDate(0, 0, 7), mon, days, 0) {
		t.Fatal("weekly on Monday")
	}
	if reportDue(mon.AddDate(0, 0, 3), mon, days, 0) || !reportDue(mon.AddDate(0, 0, 9), mon.AddDate(0, 0, -7), days, 0) {
		t.Fatal("no report mid-week, a missed Monday is caught up")
	}
	// Own report on Monday at 14:00: not in the morning, yes in the afternoon,
	// and the morning of the next Monday still belongs to the last week.
	pm := 14 * 60
	prev := mon.AddDate(0, 0, -7).Add(5 * time.Hour) // last Monday 14:00
	if reportDue(mon, prev, days, pm) || !reportDue(mon.Add(5*time.Hour), prev, days, pm) {
		t.Fatal("Monday 14:00")
	}
	if got := nextReport(mon, days, pm); !got.Equal(mon.Add(5 * time.Hour)) {
		t.Fatal(got)
	}
	if _, err := config.Parse([]byte(`{"report": {"in": "own", "time": "25:00"}}`)); err == nil {
		t.Fatal("bad time must fail")
	}
	if _, err := config.Parse([]byte(`{"report": {"days": ["pondeli"]}}`)); err == nil {
		t.Fatal("unknown day must fail")
	}
}

func TestMaybeMissed(t *testing.T) {
	e := newEnv(t)
	e.f.feed = []string{"a", "b", "c"}
	e.config(feedSrc, "")
	e.pass()
	e.now = e.now.Add(24 * time.Hour)
	e.f.feed = []string{"d", "c"}
	if r := e.pass(); r.Sources[0].MaybeMissed {
		t.Fatal("c was here last time, nothing missed")
	}
	e.now = e.now.Add(24 * time.Hour)
	e.f.feed = []string{"g", "f", "e"}
	if r := e.pass(); !r.Sources[0].MaybeMissed {
		t.Fatal("the whole feed is new: items may have been missed")
	}
}
