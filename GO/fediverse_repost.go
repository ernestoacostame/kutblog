package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FlexInt decodes both JSON numbers and numeric strings (for backward compatibility).
type FlexInt int

func (fi *FlexInt) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*fi = 0
		return nil
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return err
		}
		s = strings.TrimSpace(unq)
	}
	if s == "" {
		*fi = 0
		return nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	*fi = FlexInt(v)
	return nil
}

type FRRule struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Enabled             bool     `json:"enabled"`
	Quantity            FlexInt  `json:"quantity"`
	Period              string   `json:"period"`
	DateRangeMode       string   `json:"date_range_mode"`
	RangeValue          FlexInt  `json:"range_value"`
	RangeUnit           string   `json:"range_unit"`
	DateFrom            string   `json:"date_from"`
	DateTo              string   `json:"date_to"`
	TimeMode            string   `json:"time_mode"`
	FixedTimes          []string `json:"fixed_times"`
	RandomStart         string   `json:"random_start"`
	RandomEnd           string   `json:"random_end"`
	SelectionMode       string   `json:"selection_mode"`
	AvoidRepeatDays     FlexInt  `json:"avoid_repeat_days"`
	CustomPrefix        string   `json:"custom_prefix"`
	CreatedAt           string   `json:"created_at"`
	UpdatedAt           string   `json:"updated_at"`
	LastGeneratedPeriod string   `json:"last_generated_period"`
}

type FRQueueItem struct {
	ID          string `json:"id"`
	RuleID      string `json:"rule_id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	ScheduledAt string `json:"scheduled_at"`
	Status      string `json:"status"`
	SentAt      string `json:"sent_at"`
	TootURL     string `json:"toot_url"`
	Error       string `json:"error"`
}

type FRData struct {
	Rules []FRRule      `json:"rules"`
	Queue []FRQueueItem `json:"queue"`
}

type FRBackendInfo struct {
	Backend string
	Label   string
	Ready   bool
	Detail  string
}

var (
	frTimeRe = regexp.MustCompile(`^([01]?\d|2[0-3]):([0-5]\d)$`)
	frDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

func frRandHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func frRandInt(max int) int {
	if max <= 1 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return int(time.Now().UnixNano() % int64(max))
	}
	return int(n.Int64())
}

func (app *App) frDataPath() string {
	return filepath.Join(app.svcCfg.DataDir, "content", "fediverse_repost.json")
}

func (app *App) frLoadData() FRData {
	var data FRData
	if b, err := os.ReadFile(app.frDataPath()); err == nil {
		_ = json.Unmarshal(b, &data)
	}
	if data.Rules == nil {
		data.Rules = []FRRule{}
	}
	if data.Queue == nil {
		data.Queue = []FRQueueItem{}
	}
	return data
}

func (app *App) frSaveData(data FRData) error {
	if data.Rules == nil {
		data.Rules = []FRRule{}
	}
	if data.Queue == nil {
		data.Queue = []FRQueueItem{}
	}
	// Keep at most 200 historical sent/failed items + all pending items
	var pending, history []FRQueueItem
	for _, q := range data.Queue {
		if q.Status == "pending" {
			pending = append(pending, q)
		} else {
			history = append(history, q)
		}
	}
	if len(history) > 200 {
		sort.Slice(history, func(i, j int) bool {
			return history[i].SentAt > history[j].SentAt
		})
		history = history[:200]
	}
	data.Queue = append(pending, history...)
	sort.Slice(data.Queue, func(i, j int) bool {
		return data.Queue[i].ScheduledAt < data.Queue[j].ScheduledAt
	})

	p := app.frDataPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	out, err := json.MarshalIndent(data, "", "    ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, out, 0o644)
}

func frNormalizeTime(raw, fallback string) string {
	raw = strings.TrimSpace(raw)
	if m := frTimeRe.FindStringSubmatch(raw); len(m) == 3 {
		h, _ := strconv.Atoi(m[1])
		min, _ := strconv.Atoi(m[2])
		return fmt.Sprintf("%02d:%02d", h, min)
	}
	return fallback
}

func frParseFixedTimes(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	seen := map[string]bool{}
	var out []string
	for _, p := range parts {
		norm := frNormalizeTime(p, "")
		if norm != "" && !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	if len(out) == 0 {
		return []string{"09:00"}
	}
	return out
}

func frSanitizeRuleFromRequest(r *http.Request, existing *FRRule) FRRule {
	nowIso := time.Now().Format(time.RFC3339)
	period := r.FormValue("period")
	switch period {
	case "day", "week", "month", "year":
	default:
		period = "day"
	}
	rangeMode := r.FormValue("date_range_mode")
	switch rangeMode {
	case "all", "last", "older_than", "between":
	default:
		rangeMode = "all"
	}
	rangeUnit := r.FormValue("range_unit")
	switch rangeUnit {
	case "days", "months", "years":
	default:
		rangeUnit = "months"
	}
	timeMode := r.FormValue("time_mode")
	switch timeMode {
	case "fixed", "random":
	default:
		timeMode = "random"
	}
	selMode := r.FormValue("selection_mode")
	switch selMode {
	case "random", "oldest_first", "newest_first":
	default:
		selMode = "random"
	}

	qty, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("quantity")))
	if qty < 1 {
		qty = 1
	} else if qty > 100 {
		qty = 100
	}
	rangeVal, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("range_value")))
	if rangeVal < 1 {
		rangeVal = 1
	} else if rangeVal > 3650 {
		rangeVal = 3650
	}
	avoidDays := 30
	if raw := strings.TrimSpace(r.FormValue("avoid_repeat_days")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			if v < 0 {
				v = 0
			} else if v > 3650 {
				v = 3650
			}
			avoidDays = v
		}
	}

	dateFrom := strings.TrimSpace(r.FormValue("date_from"))
	if !frDateRe.MatchString(dateFrom) {
		dateFrom = ""
	}
	dateTo := strings.TrimSpace(r.FormValue("date_to"))
	if !frDateRe.MatchString(dateTo) {
		dateTo = ""
	}

	randStart := frNormalizeTime(r.FormValue("random_start"), "08:00")
	randEnd := frNormalizeTime(r.FormValue("random_end"), "22:00")
	if randStart > randEnd {
		randStart, randEnd = randEnd, randStart
	}

	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		name = "Regla sin título"
	}
	enabled := true
	if r.Form.Has("enabled_present") {
		enabled = r.FormValue("enabled") != ""
	}

	id := "rule_" + frRandHex(5)
	createdAt := nowIso
	lastPeriod := ""
	if existing != nil {
		id = existing.ID
		if existing.CreatedAt != "" {
			createdAt = existing.CreatedAt
		}
		lastPeriod = existing.LastGeneratedPeriod
	}

	return FRRule{
		ID:                  id,
		Name:                name,
		Enabled:             enabled,
		Quantity:            FlexInt(qty),
		Period:              period,
		DateRangeMode:       rangeMode,
		RangeValue:          FlexInt(rangeVal),
		RangeUnit:           rangeUnit,
		DateFrom:            dateFrom,
		DateTo:              dateTo,
		TimeMode:            timeMode,
		FixedTimes:          frParseFixedTimes(r.FormValue("fixed_times")),
		RandomStart:         randStart,
		RandomEnd:           randEnd,
		SelectionMode:       selMode,
		AvoidRepeatDays:     FlexInt(avoidDays),
		CustomPrefix:        strings.TrimSpace(r.FormValue("custom_prefix")),
		CreatedAt:           createdAt,
		UpdatedAt:           nowIso,
		LastGeneratedPeriod: lastPeriod,
	}
}

func (app *App) frFediverseBackend() FRBackendInfo {
	if app.blogCfg != nil && app.blogCfg.HasPlugin("fediverse") {
		return FRBackendInfo{
			Backend: "fediverse",
			Label:   "Fediverso (Instancia / ActivityPub)",
			Ready:   true,
			Detail:  "Listo para enviar notas ActivityPub a tus seguidores.",
		}
	}
	if app.blogCfg != nil && app.blogCfg.HasPlugin("fediverse-account") {
		inst, tok, _, acct, _ := app.loadFediverseAccountConfig()
		ready := inst != "" && tok != ""
		detail := "Falta configurar la URL de instancia o el Access Token en Fediverso (Cuenta)."
		if ready {
			target := inst
			if acct != "" {
				target = acct
			}
			detail = "Conectado a " + target
		}
		return FRBackendInfo{
			Backend: "fediverse-account",
			Label:   "Fediverso (Cuenta Mastodon / KutSocial)",
			Ready:   ready,
			Detail:  detail,
		}
	}
	return FRBackendInfo{
		Backend: "none",
		Label:   "Ninguno",
		Ready:   false,
		Detail:  `Activa y configura "Fediverso (Cuenta)" o "Fediverso (Instancia)" en Plugins para poder enviar toots.`,
	}
}

func (app *App) frSendPost(it *ContentItem, customPrefix string) (string, error) {
	if it == nil || it.Status != "published" {
		return "", fmt.Errorf("el artículo ya no está publicado")
	}
	info := app.frFediverseBackend()
	if !info.Ready {
		return "", fmt.Errorf("%s", info.Detail)
	}
	prefix := strings.TrimSpace(customPrefix)

	if info.Backend == "fediverse" {
		cp := *it
		if prefix != "" {
			cp.Title = prefix + " — " + cp.Title
		}
		app.apDeliverArticle(&cp)
		base := strings.TrimRight(app.blogCfg.BaseURL, "/")
		return base + "/article/" + url.PathEscape(it.Slug), nil
	}

	if info.Backend == "fediverse-account" {
		if prefix == "" {
			return app.faPublishArticle(it, true)
		}
		cp := *it
		cp.Title = prefix + "\n\n" + strings.TrimSpace(it.Title)
		return app.faPublishArticle(&cp, true)
	}

	return "", fmt.Errorf("no hay backend del Fediverso disponible")
}

func frPeriodKey(period string, now time.Time) string {
	switch period {
	case "week":
		yr, wk := now.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", yr, wk)
	case "month":
		return now.Format("2006-01")
	case "year":
		return now.Format("2006")
	default:
		return now.Format("2006-01-02")
	}
}

func frParseTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (app *App) frFilterArticlesForRule(rule FRRule, now time.Time) []*ContentItem {
	items, _, _ := app.store.List("articles", true, 1, 10000)
	mode := rule.DateRangeMode
	val := int(rule.RangeValue)
	if val < 1 {
		val = 1
	}

	var cutoff time.Time
	hasCutoff := false
	if mode == "last" || mode == "older_than" {
		hasCutoff = true
		switch rule.RangeUnit {
		case "days":
			cutoff = now.AddDate(0, 0, -val)
		case "years":
			cutoff = now.AddDate(-val, 0, 0)
		default:
			cutoff = now.AddDate(0, -val, 0)
		}
	}

	var fromTs, toTs time.Time
	var hasFrom, hasTo bool
	if rule.DateFrom != "" {
		if t, ok := frParseTime(rule.DateFrom + " 00:00:00"); ok {
			fromTs, hasFrom = t, true
		}
	}
	if rule.DateTo != "" {
		if t, ok := frParseTime(rule.DateTo + " 23:59:59"); ok {
			toTs, hasTo = t, true
		}
	}

	var matched []*ContentItem
	for _, it := range items {
		if it.Status != "published" {
			continue
		}
		ts, ok := frParseTime(it.CreatedAt)
		if !ok || ts.After(now) {
			continue
		}
		if mode == "last" && hasCutoff && ts.Before(cutoff) {
			continue
		}
		if mode == "older_than" && hasCutoff && ts.After(cutoff) {
			continue
		}
		if mode == "between" {
			if hasFrom && ts.Before(fromTs) {
				continue
			}
			if hasTo && ts.After(toTs) {
				continue
			}
		}
		matched = append(matched, it)
	}
	return matched
}

func frPickArticles(candidates []*ContentItem, needed int, rule FRRule, queue []FRQueueItem, now time.Time) []*ContentItem {
	if len(candidates) == 0 || needed <= 0 {
		return nil
	}
	avoidDays := int(rule.AvoidRepeatDays)
	var avoidCutoff time.Time
	if avoidDays > 0 {
		avoidCutoff = now.Add(-time.Duration(avoidDays) * 24 * time.Hour)
	}

	pending := map[string]bool{}
	recentBlocked := map[string]bool{}
	lastSent := map[string]time.Time{}
	for _, q := range queue {
		if q.Slug == "" {
			continue
		}
		if q.Status == "pending" {
			pending[q.Slug] = true
		} else if q.Status == "sent" {
			ref := q.SentAt
			if ref == "" {
				ref = q.ScheduledAt
			}
			if ts, ok := frParseTime(ref); ok {
				if prev, exists := lastSent[q.Slug]; !exists || ts.After(prev) {
					lastSent[q.Slug] = ts
				}
				if avoidDays > 0 && !ts.Before(avoidCutoff) {
					recentBlocked[q.Slug] = true
				}
			}
		}
	}

	sortPool := func(p []*ContentItem) {
		switch rule.SelectionMode {
		case "oldest_first":
			sort.Slice(p, func(i, j int) bool { return p[i].CreatedAt < p[j].CreatedAt })
		case "newest_first":
			sort.Slice(p, func(i, j int) bool { return p[i].CreatedAt > p[j].CreatedAt })
		default:
			for i := len(p) - 1; i > 0; i-- {
				j := frRandInt(i + 1)
				p[i], p[j] = p[j], p[i]
			}
		}
	}

	var fresh, cooled []*ContentItem
	for _, c := range candidates {
		if pending[c.Slug] {
			continue
		}
		if !recentBlocked[c.Slug] {
			fresh = append(fresh, c)
		} else {
			cooled = append(cooled, c)
		}
	}

	// Pick fresh articles first (respecting avoid_repeat_days).
	sortPool(fresh)
	picked := make([]*ContentItem, 0, needed)
	used := map[string]bool{}
	for _, c := range fresh {
		if len(picked) >= needed {
			break
		}
		if used[c.Slug] {
			continue
		}
		used[c.Slug] = true
		picked = append(picked, c)
	}

	// If not enough fresh articles remain, fall back to least-recently-sent (LRU)
	// non-pending articles instead of reshuffling everything randomly.
	if len(picked) < needed && len(cooled) > 0 {
		sort.SliceStable(cooled, func(i, j int) bool {
			ti, oki := lastSent[cooled[i].Slug]
			tj, okj := lastSent[cooled[j].Slug]
			if !oki && okj {
				return true
			}
			if oki && !okj {
				return false
			}
			if !oki && !okj {
				return cooled[i].CreatedAt < cooled[j].CreatedAt
			}
			return ti.Before(tj)
		})
		for _, c := range cooled {
			if len(picked) >= needed {
				break
			}
			if used[c.Slug] {
				continue
			}
			used[c.Slug] = true
			picked = append(picked, c)
		}
	}

	// Final safety net only if literally fewer unique candidates exist than needed.
	if len(picked) < needed {
		all := append([]*ContentItem(nil), candidates...)
		sort.SliceStable(all, func(i, j int) bool {
			ti, oki := lastSent[all[i].Slug]
			tj, okj := lastSent[all[j].Slug]
			if !oki && okj {
				return true
			}
			if oki && !okj {
				return false
			}
			return ti.Before(tj)
		})
		for i := 0; len(picked) < needed; i++ {
			picked = append(picked, all[i%len(all)])
		}
	}
	return picked
}

func frPickTimeHM(rule FRRule, slotIndex int) string {
	if rule.TimeMode == "fixed" {
		times := rule.FixedTimes
		if len(times) == 0 {
			return "09:00"
		}
		return times[slotIndex%len(times)]
	}
	startStr := frNormalizeTime(rule.RandomStart, "08:00")
	endStr := frNormalizeTime(rule.RandomEnd, "22:00")
	sp := strings.Split(startStr, ":")
	ep := strings.Split(endStr, ":")
	sh, _ := strconv.Atoi(sp[0])
	sm, _ := strconv.Atoi(sp[1])
	eh, _ := strconv.Atoi(ep[0])
	em, _ := strconv.Atoi(ep[1])
	minMins := sh*60 + sm
	maxMins := eh*60 + em
	if maxMins < minMins {
		minMins, maxMins = maxMins, minMins
	}
	randMin := minMins
	if maxMins > minMins {
		randMin += frRandInt(maxMins - minMins + 1)
	}
	return fmt.Sprintf("%02d:%02d", randMin/60, randMin%60)
}

func (app *App) frGenerateForRule(data *FRData, rule *FRRule, clearPending bool, now time.Time) int {
	if clearPending {
		var kept []FRQueueItem
		for _, q := range data.Queue {
			if q.RuleID == rule.ID && q.Status == "pending" {
				continue
			}
			kept = append(kept, q)
		}
		data.Queue = kept
	}
	if !rule.Enabled {
		return 0
	}

	candidates := app.frFilterArticlesForRule(*rule, now)
	if len(candidates) == 0 {
		rule.LastGeneratedPeriod = frPeriodKey(rule.Period, now)
		return 0
	}

	qty := int(rule.Quantity)
	if qty < 1 {
		qty = 1
	}
	picked := frPickArticles(candidates, qty, *rule, data.Queue, now)
	if len(picked) == 0 {
		rule.LastGeneratedPeriod = frPeriodKey(rule.Period, now)
		return 0
	}

	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var periodEnd time.Time
	switch rule.Period {
	case "week":
		// Sunday 23:59:59 of current week (Monday-start)
		wd := int(now.Weekday())
		if wd == 0 {
			wd = 7
		}
		sunday := todayStart.AddDate(0, 0, 7-wd)
		periodEnd = time.Date(sunday.Year(), sunday.Month(), sunday.Day(), 23, 59, 59, 0, now.Location())
	case "month":
		firstNext := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location())
		lastDay := firstNext.AddDate(0, 0, -1)
		periodEnd = time.Date(lastDay.Year(), lastDay.Month(), lastDay.Day(), 23, 59, 59, 0, now.Location())
	case "year":
		periodEnd = time.Date(now.Year(), 12, 31, 23, 59, 59, 0, now.Location())
	default:
		periodEnd = time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
	}

	totalDays := int(periodEnd.Sub(todayStart).Hours()/24) + 1
	if totalDays < 1 {
		totalDays = 1
	}

	added := 0
	for i := 0; i < qty; i++ {
		art := picked[i]
		dayOffset := 0
		if rule.Period != "day" {
			dayOffset = (i * totalDays) / qty
		}
		targetDate := todayStart.AddDate(0, 0, dayOffset)
		hm := frPickTimeHM(*rule, i)
		parts := strings.Split(hm, ":")
		hh, _ := strconv.Atoi(parts[0])
		mm, _ := strconv.Atoi(parts[1])
		sched := time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), hh, mm, 0, 0, now.Location())

		if sched.Before(now) {
			if rule.Period == "day" {
				nextDay := todayStart.AddDate(0, 0, 1)
				sched = time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), hh, mm, 0, 0, now.Location())
			} else {
				sched = now.Add(time.Duration(i+1) * 2 * time.Minute)
			}
		}

		title := art.Title
		if title == "" {
			title = art.Slug
		}
		data.Queue = append(data.Queue, FRQueueItem{
			ID:          "toot_" + frRandHex(5),
			RuleID:      rule.ID,
			Slug:        art.Slug,
			Title:       title,
			ScheduledAt: sched.Format("2006-01-02 15:04:05"),
			Status:      "pending",
		})
		added++
	}

	rule.LastGeneratedPeriod = frPeriodKey(rule.Period, now)
	return added
}

func (app *App) frRunDueQueue(limit int) (generated, sent, failed int) {
	if limit <= 0 {
		limit = 5
	}
	app.frMu.Lock()
	defer app.frMu.Unlock()

	data := app.frLoadData()
	now := time.Now()
	changed := false

	// 1. Auto-generate for new periods
	for i := range data.Rules {
		if !data.Rules[i].Enabled {
			continue
		}
		key := frPeriodKey(data.Rules[i].Period, now)
		if data.Rules[i].LastGeneratedPeriod != key {
			generated += app.frGenerateForRule(&data, &data.Rules[i], false, now)
			changed = true
		}
	}

	// 2. Map rules by ID for custom_prefix lookup
	prefixByRule := map[string]string{}
	for _, r := range data.Rules {
		prefixByRule[r.ID] = r.CustomPrefix
	}

	// 3. Send due pending items
	processed := 0
	for i := range data.Queue {
		if processed >= limit {
			break
		}
		if data.Queue[i].Status != "pending" {
			continue
		}
		schedTs, ok := frParseTime(data.Queue[i].ScheduledAt)
		if !ok || schedTs.After(now) {
			continue
		}

		processed++
		changed = true
		post := app.store.Get("articles", data.Queue[i].Slug)
		if post == nil {
			data.Queue[i].Status = "failed"
			data.Queue[i].SentAt = now.Format("2006-01-02 15:04:05")
			data.Queue[i].Error = "Artículo no encontrado."
			failed++
			continue
		}

		tootURL, err := app.frSendPost(post, prefixByRule[data.Queue[i].RuleID])
		data.Queue[i].SentAt = now.Format("2006-01-02 15:04:05")
		if err == nil {
			data.Queue[i].Status = "sent"
			data.Queue[i].TootURL = tootURL
			data.Queue[i].Error = ""
			sent++
		} else {
			data.Queue[i].Status = "failed"
			data.Queue[i].Error = err.Error()
			failed++
		}
	}

	if changed {
		_ = app.frSaveData(data)
	}
	return generated, sent, failed
}
