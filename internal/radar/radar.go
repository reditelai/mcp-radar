// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

// Package radar is the core: one pass over the sources, marking items
// seen, testing a source. The server only fetches, compares and returns new
// items; the assistant decides what matters (SPEC.md, Co je server a co
// asistent).
package radar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/reditelai/mcp-radar/internal/config"
	"github.com/reditelai/mcp-radar/internal/source"
	"github.com/reditelai/mcp-radar/internal/state"
)

// Overlap is how far back an incremental source asks again, so that items
// published late within a day are not missed. Seen ids stop doubles.
const Overlap = 3 * 24 * time.Hour

// FirstLook is how far back an incremental source looks the first time
// (everything found is marked seen, see Fingerprint).
const FirstLook = 30 * 24 * time.Hour

// dueSlack lets a daily brief that runs a little earlier than yesterday
// still fetch the source.
const dueSlack = time.Hour

// Radar holds the paths and the HTTP client.
type Radar struct {
	ConfigPath string
	StatePath  string
	SecretsDir string
	Client     *http.Client
	UserAgent  string
	Now        func() time.Time
	Sleep      func(time.Duration)
	LockWait   time.Duration
}

// New creates a radar with default HTTP settings.
func New(configPath, statePath, secretsDir, version string) *Radar {
	return &Radar{
		ConfigPath: configPath,
		StatePath:  statePath,
		SecretsDir: secretsDir,
		Client:     &http.Client{Timeout: 45 * time.Second},
		UserAgent:  "mcp-radar/" + version + " (+https://miladka.cz)",
		Now:        time.Now,
		Sleep:      time.Sleep,
		LockWait:   60 * time.Second,
	}
}

// OutItem is an item as the tools return it.
type OutItem struct {
	Key     string `json:"key"`
	Source  string `json:"source"`
	Title   string `json:"title"`
	Link    string `json:"link,omitempty"`
	Date    string `json:"date,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// SourceReport says what happened with one source in a pass.
type SourceReport struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Why          string `json:"why"`
	Status       string `json:"status"` // checked, not_due, started, error, rate_limited, disabled
	New          int    `json:"new"`
	Dropped      int    `json:"dropped,omitempty"`
	Fetched      *int   `json:"fetched,omitempty"`      // items the source returned this pass
	AfterFilter  *int   `json:"after_filter,omitempty"` // of them left after include/exclude
	MaybeMissed  bool   `json:"maybe_missed,omitempty"` // nothing from last time left in the feed
	Error        string `json:"error,omitempty"`
	FailingDays  int    `json:"failing_days,omitempty"`
	FailingSince string `json:"failing_since,omitempty"`
	LastSuccess  string `json:"last_success,omitempty"`
}

// PassResult is what rd_next_pass returns.
type PassResult struct {
	// Due is false when today is not a report day: nothing was fetched.
	Due        bool           `json:"due"`
	NextReport string         `json:"next_report,omitempty"`
	Report     config.Report  `json:"report"`
	Items      []OutItem      `json:"items"`
	Sources    []SourceReport `json:"sources"`
}

// reportDue says whether a scheduled report is due: the latest report day
// up to today has no report yet. A missed day is caught up next time.
func reportDue(now, last time.Time, days map[time.Weekday]bool, minutes int) bool {
	today := dateOf(now)
	for back := 0; back < 8; back++ {
		d := today.AddDate(0, 0, -back)
		at := d.Add(time.Duration(minutes) * time.Minute)
		if days[d.Weekday()] && !now.Before(at) {
			return last.IsZero() || last.Before(at)
		}
	}
	return false
}

// nextReport is when the next report is due.
func nextReport(now time.Time, days map[time.Weekday]bool, minutes int) time.Time {
	today := dateOf(now)
	for ahead := 0; ahead <= 7; ahead++ {
		d := today.AddDate(0, 0, ahead)
		if at := d.Add(time.Duration(minutes) * time.Minute); days[d.Weekday()] && at.After(now) {
			return at
		}
	}
	return today
}

func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// errRateLimited marks a request the host budget refused.
type errRateLimited struct{ host string }

func (e errRateLimited) Error() string {
	return "denní limit dotazů na " + e.host + " je vyčerpaný, zdroj se projde příště"
}

// session is the work under one lock: config, state and the host gate.
type session struct {
	r   *Radar
	cfg *config.Config
	st  *state.State
	now time.Time
	f   *source.Fetcher
}

func (r *Radar) open() (*session, func(save bool) error, error) {
	cfg, err := config.Load(r.ConfigPath)
	if err != nil {
		return nil, nil, err
	}
	lock, err := state.Acquire(r.StatePath, r.LockWait)
	if err != nil {
		return nil, nil, err
	}
	st, err := state.Load(r.StatePath)
	if err != nil {
		lock.Release()
		return nil, nil, err
	}
	s := &session{r: r, cfg: cfg, st: st, now: r.Now()}
	keep := map[string]bool{}
	for _, src := range cfg.Sources {
		keep[src.ID] = true
	}
	st.Prune(keep, s.now)
	s.f = &source.Fetcher{Client: r.Client, UserAgent: r.UserAgent, SecretsDir: r.SecretsDir, Gate: s.gate}
	done := func(save bool) error {
		defer lock.Release()
		if save {
			return st.Save(r.StatePath)
		}
		return nil
	}
	return s, done, nil
}

// gate enforces the per-host budget and the gap between requests. The
// times live in the state, so they hold across conversations.
func (s *session) gate(host string) error {
	l := s.cfg.HostLimits(host)
	now := s.r.Now()
	var recent []time.Time
	for _, t := range s.st.Hosts[host] {
		if now.Sub(t) < state.HostWindow {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.PerDay {
		return errRateLimited{host}
	}
	if n := len(recent); n > 0 {
		gap := time.Duration(l.GapSeconds) * time.Second
		if wait := gap - now.Sub(recent[n-1]); wait > 0 {
			s.r.Sleep(wait)
			now = now.Add(wait)
		}
	}
	s.st.Hosts[host] = append(recent, now)
	return nil
}

// Key is the short handle of an item: source and a hash of its id.
func Key(sourceID, itemID string) string {
	h := sha256.Sum256([]byte(itemID))
	return sourceID + ":" + hex.EncodeToString(h[:5])
}

func out(src string, it source.Item) OutItem {
	o := OutItem{Key: Key(src, it.ID), Source: src, Title: it.Title, Link: it.Link, Summary: it.Summary}
	if !it.Date.IsZero() {
		o.Date = it.Date.Format("2006-01-02")
	}
	return o
}

func day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

// NextPass fetches the sources that are due and returns every item not yet
// marked seen, including those from earlier passes.
// Without force it does that only on a report day (config report.days);
// on other days it fetches nothing and returns due=false.
func (r *Radar) NextPass(ctx context.Context, force bool) (*PassResult, error) {
	s, done, err := r.open()
	if err != nil {
		return nil, err
	}
	res := &PassResult{Due: true, Report: s.cfg.Report.Effective(), Items: []OutItem{}, Sources: []SourceReport{}}
	days := s.cfg.Report.ReportDays()
	if !force {
		if !reportDue(s.now, s.st.LastReport, days, s.cfg.Report.Minutes()) {
			res.Due = false
			res.NextReport = nextReport(s.now, days, s.cfg.Report.Minutes()).Format("2006-01-02 15:04")
			return res, done(false)
		}
		s.st.LastReport = s.now
	}
	reps := make([]SourceReport, len(s.cfg.Sources))
	var due []int
	for i := range s.cfg.Sources {
		src := &s.cfg.Sources[i]
		reps[i] = SourceReport{ID: src.ID, Name: src.Name, Why: src.Why, Status: "not_due"}
		if src.Disabled {
			reps[i].Status = "disabled"
			continue
		}
		ss := s.st.Source(src.ID)
		if ss.Fingerprint != "" && ss.Fingerprint != src.Fingerprint() {
			// The source changed after it started: begin again, keep nothing.
			*ss = state.Source{Seen: map[string]time.Time{}}
		}
		if ss.LastAttempt.IsZero() || s.now.Sub(ss.LastAttempt) >= time.Duration(src.Every())*time.Hour-dueSlack {
			due = append(due, i)
		}
	}
	// The longest waiting go first: when a host budget runs out, the same
	// sources must not lose every day.
	sort.SliceStable(due, func(a, b int) bool {
		return s.st.Sources[s.cfg.Sources[due[a]].ID].LastAttempt.Before(s.st.Sources[s.cfg.Sources[due[b]].ID].LastAttempt)
	})
	for _, i := range due {
		src := &s.cfg.Sources[i]
		ss := s.st.Sources[src.ID]
		s.fetchInto(ctx, src, ss, ss.Fingerprint != src.Fingerprint(), &reps[i])
	}
	for i := range s.cfg.Sources {
		src, rep := &s.cfg.Sources[i], reps[i]
		ss := s.st.Sources[src.ID]
		if ss == nil {
			res.Sources = append(res.Sources, rep)
			continue
		}
		if ss.Failures > 0 {
			rep.Error = ss.LastError
			rep.FailingSince = day(ss.FailingSince)
			rep.FailingDays = int(math.Floor(s.now.Sub(ss.FailingSince).Hours() / 24))
		}
		rep.LastSuccess = day(ss.LastSuccess)
		rep.Dropped = ss.Dropped
		pending := append([]source.Item(nil), ss.Pending...)
		sort.SliceStable(pending, func(a, b int) bool { return pending[a].Date.After(pending[b].Date) })
		for _, it := range pending {
			res.Items = append(res.Items, out(src.ID, it))
		}
		rep.New = len(pending)
		res.Sources = append(res.Sources, rep)
	}
	return res, done(true)
}

func (s *session) fetchInto(ctx context.Context, src *config.Source, ss *state.Source, fresh bool, rep *SourceReport) {
	since := s.now.Add(-FirstLook)
	if !ss.LastSuccess.IsZero() {
		since = ss.LastSuccess.Add(-Overlap)
	}
	items, err := s.f.Fetch(ctx, src, since)
	if err != nil {
		var rl errRateLimited
		if errors.As(err, &rl) {
			rep.Status = "rate_limited"
			rep.Error = err.Error()
			return
		}
		ss.LastAttempt = s.now
		if ss.Failures == 0 {
			ss.FailingSince = s.now
		}
		ss.Failures++
		ss.LastError = err.Error()
		rep.Status = "error"
		return
	}
	fetched := len(items)
	items = source.Filter(items, src.Include, src.Exclude)
	// A feed keeps only its latest items. When none of them was here last
	// time, more may have come and gone in between.
	if !fresh && !src.Incremental() && len(items) >= 3 && len(ss.Seen) > 0 {
		missed := true
		for _, it := range items {
			if _, ok := ss.Seen[it.ID]; ok {
				missed = false
				break
			}
		}
		rep.MaybeMissed = missed
	}
	ss.LastFetched, ss.LastAfterFilter = fetched, len(items)
	rep.Fetched, rep.AfterFilter = &ss.LastFetched, &ss.LastAfterFilter
	ss.LastAttempt, ss.LastSuccess = s.now, s.now
	ss.Failures, ss.FailingSince, ss.LastError = 0, time.Time{}, ""
	if fresh {
		// First look, or the source changed: what is there now is history.
		for _, it := range items {
			ss.Seen[it.ID] = s.now
		}
		ss.Fingerprint = src.Fingerprint()
		rep.Status = "started"
		return
	}
	rep.Status = "checked"
	inPending := map[string]bool{}
	for _, it := range ss.Pending {
		inPending[it.ID] = true
	}
	for _, it := range items {
		if _, ok := ss.Seen[it.ID]; ok {
			ss.Seen[it.ID] = s.now
			continue
		}
		if !inPending[it.ID] {
			ss.Pending = append(ss.Pending, it)
			inPending[it.ID] = true
		}
	}
	// Too many new items: keep the newest, the rest counts as seen so it
	// does not come back. The report says how many were dropped.
	if limit := src.Limit(); len(ss.Pending) > limit {
		sort.SliceStable(ss.Pending, func(a, b int) bool { return ss.Pending[a].Date.After(ss.Pending[b].Date) })
		for _, it := range ss.Pending[limit:] {
			ss.Seen[it.ID] = s.now
		}
		ss.Dropped += len(ss.Pending) - limit
		ss.Pending = ss.Pending[:limit]
	}
	retention := state.FeedRetention
	if src.Incremental() {
		retention = state.IncrementalRetention
	}
	ss.Forget(s.now, retention)
}

// MarkResult is what rd_mark_seen returns.
type MarkResult struct {
	Marked  int      `json:"marked"`
	Unknown []string `json:"unknown,omitempty"`
	Left    int      `json:"left"`
}

// MarkSeen moves items from pending to seen: the given keys, or all.
func (r *Radar) MarkSeen(keys []string, all bool) (*MarkResult, error) {
	s, done, err := r.open()
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, k := range keys {
		want[strings.TrimSpace(k)] = true
	}
	res := &MarkResult{}
	for id, ss := range s.st.Sources {
		kept := ss.Pending[:0]
		for _, it := range ss.Pending {
			k := Key(id, it.ID)
			if all || want[k] {
				ss.Seen[it.ID] = s.now
				delete(want, k)
				res.Marked++
				continue
			}
			kept = append(kept, it)
		}
		ss.Pending = kept
		ss.Dropped = 0
		res.Left += len(kept)
	}
	for k := range want {
		res.Unknown = append(res.Unknown, k)
	}
	sort.Strings(res.Unknown)
	return res, done(true)
}

// ItemResult is what rd_get_item returns.
type ItemResult struct {
	OutItem
	Text  string `json:"text,omitempty"`
	Error string `json:"text_error,omitempty"`
}

// GetItem returns one pending item with the text of its link.
func (r *Radar) GetItem(ctx context.Context, key string) (*ItemResult, error) {
	s, done, err := r.open()
	if err != nil {
		return nil, err
	}
	srcID, _, _ := strings.Cut(key, ":")
	ss, src := s.st.Sources[srcID], s.cfg.Source(srcID)
	if ss == nil || src == nil {
		done(false)
		return nil, fmt.Errorf("neznámá položka %q: klíč je z rd_next_pass a platí, dokud není označená jako viděná", key)
	}
	for _, it := range ss.Pending {
		if Key(srcID, it.ID) != key {
			continue
		}
		res := &ItemResult{OutItem: out(srcID, it)}
		text, err := s.f.Page(ctx, src, it.Link)
		if err != nil {
			res.Error = err.Error()
		} else {
			res.Text = text
		}
		return res, done(true)
	}
	done(false)
	return nil, fmt.Errorf("položka %q už mezi novými není (označená jako viděná nebo zdroj změněn)", key)
}

// CheckResult is what rd_check returns.
type CheckResult struct {
	Source        string    `json:"source"`
	FeedURL       string    `json:"feed_url,omitempty"` // the feed found when url was a web page
	Fetched       int       `json:"fetched"`
	AfterFilter   int       `json:"after_filter"`
	WithDate      int       `json:"with_date"`
	Last30Days    int       `json:"last_30_days"`
	PerWeek       float64   `json:"per_week_estimate"`
	MaxItems      int       `json:"max_items_per_pass"`
	EveryHours    int       `json:"every_hours"`
	Newest        []OutItem `json:"newest"`
	Note          string    `json:"note,omitempty"`
	HostRequests  int       `json:"host_requests_today"`
	HostPerDayCap int       `json:"host_per_day_limit"`
}

// Check fetches a source once, without touching what is seen. def is a
// source as JSON (to test before adding) or empty with id of a configured
// source.
func (r *Radar) Check(ctx context.Context, id string, def []byte) (*CheckResult, error) {
	s, done, err := r.open()
	if err != nil {
		return nil, err
	}
	var src *config.Source
	if len(def) > 0 {
		src, err = config.ParseSource(def)
	} else if src = s.cfg.Source(id); src == nil {
		err = fmt.Errorf("zdroj %q v nastavení není; nový zdroj se testuje předáním celé definice (source)", id)
	}
	if err != nil {
		done(false)
		return nil, err
	}
	items, err := s.f.Fetch(ctx, src, s.now.Add(-FirstLook))
	var nf *source.NotFeedError
	feedURL := ""
	if errors.As(err, &nf) {
		// A web page instead of a feed: look for the site's feed.
		feedURL, items, err = s.f.Discover(ctx, src, nf)
		if err == nil && feedURL == "" {
			err = fmt.Errorf("na adrese je webová stránka a kanál RSS ani Atom se na ní ani na obvyklých adresách nenašel. Čtení stránek bez kanálu radar zatím neumí")
		}
	}
	if err != nil {
		done(true) // the request counts toward the host budget
		return nil, fmt.Errorf("zdroj nejde stáhnout: %v", err)
	}
	res := &CheckResult{Source: src.ID, FeedURL: feedURL, Fetched: len(items), MaxItems: src.Limit(), EveryHours: src.Every(), Newest: []OutItem{}}
	items = source.Filter(items, src.Include, src.Exclude)
	res.AfterFilter = len(items)
	for _, it := range items {
		if it.Date.IsZero() {
			continue
		}
		res.WithDate++
		if s.now.Sub(it.Date) <= FirstLook {
			res.Last30Days++
		}
	}
	res.PerWeek = math.Round(float64(res.Last30Days)*7/30*10) / 10
	sort.SliceStable(items, func(a, b int) bool { return items[a].Date.After(items[b].Date) })
	for i, it := range items {
		if i == 5 {
			break
		}
		res.Newest = append(res.Newest, out(src.ID, it))
	}
	switch {
	case feedURL != "":
		res.Note = "Na zadané adrese je webová stránka, kanál webu je na " + feedURL + ". Do nastavení zapište jako url tuhle adresu, výsledek výš je z ní."
	case res.Fetched == 0:
		res.Note = "Zdroj teď nevrací nic. U API zkontrolujte dotaz, u kanálu adresu."
	case res.AfterFilter == 0:
		res.Note = "Filtr include/exclude vyřadil všechno."
	case res.WithDate == 0:
		res.Note = "Položky nemají datum, odhad četnosti nejde spočítat."
	case !src.Incremental() && res.Fetched >= 10 && res.Last30Days == res.WithDate:
		res.Note = "Všechny položky jsou z posledních 30 dnů, kanál může nést jen část historie a skutečná četnost bude vyšší."
	}
	host := strings.ToLower(hostOf(src.URL))
	res.HostRequests = len(s.st.Hosts[host])
	res.HostPerDayCap = s.cfg.HostLimits(host).PerDay
	return res, done(true)
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexAny(u, "/?#"); i >= 0 {
		u = u[:i]
	}
	if i := strings.LastIndexByte(u, ':'); i >= 0 && !strings.Contains(u[i:], "]") {
		u = u[:i]
	}
	return u
}

// SourceInfo is one row of rd_list_sources.
type SourceInfo struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Why          string `json:"why"`
	URL          string `json:"url"`
	Disabled     bool   `json:"disabled,omitempty"`
	EveryHours   int    `json:"every_hours"`
	MaxItems     int    `json:"max_items"`
	LastSuccess  string `json:"last_success,omitempty"`
	LastAttempt  string `json:"last_attempt,omitempty"`
	Pending      int    `json:"pending"`
	Seen         int    `json:"seen_ids"`
	Fetched      *int   `json:"last_fetched,omitempty"`      // items the source returned last time
	AfterFilter  *int   `json:"last_after_filter,omitempty"` // of them left after include/exclude
	Error        string `json:"error,omitempty"`
	FailingSince string `json:"failing_since,omitempty"`
	Started      bool   `json:"started"`
}

// ListResult is what rd_list_sources returns.
type ListResult struct {
	Config  string       `json:"config"`
	Sources []SourceInfo `json:"sources"`
}

// List describes the configured sources and their state.
func (r *Radar) List() (*ListResult, error) {
	s, done, err := r.open()
	if err != nil {
		return nil, err
	}
	defer done(false)
	res := &ListResult{Config: s.cfg.Path, Sources: []SourceInfo{}}
	for _, src := range s.cfg.Sources {
		info := SourceInfo{ID: src.ID, Name: src.Name, Kind: src.Kind, Why: src.Why, URL: src.URL,
			Disabled: src.Disabled, EveryHours: src.Every(), MaxItems: src.Limit()}
		if ss := s.st.Sources[src.ID]; ss != nil {
			info.LastSuccess, info.LastAttempt = day(ss.LastSuccess), day(ss.LastAttempt)
			info.Pending, info.Seen = len(ss.Pending), len(ss.Seen)
			info.Error, info.FailingSince = ss.LastError, day(ss.FailingSince)
			info.Started = ss.Fingerprint == src.Fingerprint()
			if !ss.LastSuccess.IsZero() {
				info.Fetched, info.AfterFilter = &ss.LastFetched, &ss.LastAfterFilter
			}
		}
		res.Sources = append(res.Sources, info)
	}
	return res, nil
}
