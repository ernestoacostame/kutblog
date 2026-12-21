package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type AnalyticsEvent struct {
	Type    string `json:"type"`
	TS      any    `json:"ts"`
	Date    string `json:"date,omitempty"`
	Visitor string `json:"visitor"`
	Path    string `json:"path"`
	Ref     string `json:"ref,omitempty"`
	Device  string `json:"device,omitempty"`
	OS      string `json:"os,omitempty"`
	Browser string `json:"browser,omitempty"`
	Depth   int    `json:"depth,omitempty"`
	Dwell   int    `json:"dwell,omitempty"`
}

func parseAnalyticsTS(v any, dateFallback string) (time.Time, bool) {
	switch x := v.(type) {
	case string:
		if t, err := time.Parse(time.RFC3339, x); err == nil {
			return t, true
		}
		if n, err := strconv.ParseInt(x, 10, 64); err == nil && n > 0 {
			return time.Unix(n, 0), true
		}
	case float64:
		if x > 0 {
			return time.Unix(int64(x), 0), true
		}
	case int64:
		if x > 0 {
			return time.Unix(x, 0), true
		}
	}
	if dateFallback != "" {
		if t, err := time.Parse("2006-01-02", dateFallback); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func detectUAInfo(ua string, touch bool) (device, osName, browser string) {
	u := strings.ToLower(ua)
	device = "Desktop"
	if strings.Contains(u, "ipad") || strings.Contains(u, "tablet") {
		device = "Tablet"
	} else if strings.Contains(u, "mobile") || strings.Contains(u, "android") || strings.Contains(u, "iphone") || touch {
		device = "Mobile"
	}
	osName = "Otro"
	switch {
	case strings.Contains(u, "android"):
		osName = "Android"
	case strings.Contains(u, "iphone") || strings.Contains(u, "ipad"):
		osName = "iOS"
	case strings.Contains(u, "windows"):
		osName = "Windows"
	case strings.Contains(u, "mac os") || strings.Contains(u, "macintosh"):
		osName = "macOS"
	case strings.Contains(u, "linux"):
		osName = "Linux"
	}
	browser = "Otro"
	switch {
	case strings.Contains(u, "edg/"):
		browser = "Edge"
	case strings.Contains(u, "firefox"):
		browser = "Firefox"
	case strings.Contains(u, "chrome") || strings.Contains(u, "crios"):
		browser = "Chrome"
	case strings.Contains(u, "safari"):
		browser = "Safari"
	}
	return
}

func isBotUA(ua string) bool {
	u := strings.ToLower(ua)
	for _, k := range []string{"bot", "crawl", "spider", "slurp", "curl", "wget", "python-requests", "headless"} {
		if strings.Contains(u, k) {
			return true
		}
	}
	return false
}

func (app *App) handleTrackAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ua := r.UserAgent()
	trackAdmin, _ := app.blogCfg.raw["analytics_track_admin"].(bool)
	if isBotUA(ua) || (!trackAdmin && app.auth.CurrentUser(r) != "") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var payload struct {
		Type     string `json:"type"`
		Path     string `json:"path"`
		Ref      string `json:"ref"`
		Referrer string `json:"referrer"`
		Touch    bool   `json:"touch"`
		Depth    int    `json:"depth"`
		Dwell    int    `json:"dwell"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&payload); err != nil || payload.Path == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if payload.Ref == "" {
		payload.Ref = payload.Referrer
	}
	if payload.Type != "scroll" {
		if payload.Depth > 0 || payload.Dwell > 0 {
			payload.Type = "scroll"
		} else {
			payload.Type = "view"
		}
	}
	ip := r.RemoteAddr
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		ip = strings.TrimSpace(strings.Split(xf, ",")[0])
	}
	sum := sha256.Sum256([]byte("kutblog-salt|" + ip + "|" + ua))
	visitor := hex.EncodeToString(sum[:8])
	dev, osName, br := detectUAInfo(ua, payload.Touch)

	ev := AnalyticsEvent{
		Type:    payload.Type,
		TS:      time.Now().Format(time.RFC3339),
		Visitor: visitor,
		Path:    payload.Path,
		Ref:     payload.Ref,
		Device:  dev,
		OS:      osName,
		Browser: br,
		Depth:   payload.Depth,
		Dwell:   payload.Dwell,
	}
	dir := filepath.Join(app.svcCfg.DataDir, "content", "analytics")
	_ = os.MkdirAll(dir, 0o755)
	fp := filepath.Join(dir, "events-"+time.Now().Format("2006-01")+".jsonl")
	if f, err := os.OpenFile(fp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		if b, err := json.Marshal(ev); err == nil {
			_, _ = f.Write(append(b, '\n'))
		}
		_ = f.Close()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *App) handleAdminAnalytics(w http.ResponseWriter, r *http.Request, user string) {
	rangeVal := r.URL.Query().Get("range")
	if rangeVal != "today" && rangeVal != "7d" && rangeVal != "all" {
		rangeVal = "30d"
	}
	dateFilter := strings.TrimSpace(r.URL.Query().Get("date"))

	now := time.Now()
	var cutoff time.Time
	switch rangeVal {
	case "today":
		cutoff = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case "7d":
		cutoff = now.AddDate(0, 0, -7)
	case "30d":
		cutoff = now.AddDate(0, 0, -30)
	}

	dir := filepath.Join(app.svcCfg.DataDir, "content", "analytics")
	entries, _ := os.ReadDir(dir)

	type dayAgg struct {
		Day     string
		Label   string
		Views   int
		Uniques map[string]bool
	}
	type pathAgg struct {
		Path     string
		Title    string
		Kind     string
		Views    int
		Uniques  map[string]bool
		DwellSum int
		ScrollSum int
		ScrollN  int
		LastSeen string
	}

	daysMap := map[string]*dayAgg{}
	pathsMap := map[string]*pathAgg{}
	refsMap := map[string]int{}
	devMap := map[string]int{"Desktop": 0, "Mobile": 0, "Tablet": 0}
	brMap := map[string]int{}
	osMap := map[string]int{}
	uniqueAll := map[string]bool{}
	var totalViews, scrollSum, scrollN, dwellSum, dwellN int
	var recent []AnalyticsEvent

	// Build path -> title lookup
	titleByPath := map[string]struct{ Title, Kind string }{
		"/":     {"Inicio", "Inicio"},
		"/blog": {"Blog", "Ruta"},
	}
	for _, ct := range []string{"articles", "pages"} {
		items, _, _ := app.store.List(ct, false, 1, 9999)
		prefix := "/article/"
		kind := "Artículo"
		if ct == "pages" {
			prefix = "/page/"
			kind = "Página"
		}
		for _, it := range items {
			titleByPath[prefix+it.Slug] = struct{ Title, Kind string }{it.Title, kind}
		}
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var ev AnalyticsEvent
			if json.Unmarshal(sc.Bytes(), &ev) != nil {
				continue
			}
			ts, ok := parseAnalyticsTS(ev.TS, ev.Date)
			if !ok {
				continue
			}
			if !cutoff.IsZero() && ts.Before(cutoff) {
				continue
			}
			dayStr := ts.Format("2006-01-02")
			if ev.Type == "view" {
				da := daysMap[dayStr]
				if da == nil {
					da = &dayAgg{Day: dayStr, Label: ts.Format("02/01"), Uniques: map[string]bool{}}
					daysMap[dayStr] = da
				}
				da.Views++
				da.Uniques[ev.Visitor] = true
			}
			if dateFilter != "" && dayStr != dateFilter {
				continue
			}
			if ev.Type == "scroll" {
				if ev.Depth > 0 {
					scrollSum += ev.Depth
					scrollN++
				}
				if ev.Dwell > 0 {
					dwellSum += ev.Dwell
					dwellN++
				}
				if pa := pathsMap[ev.Path]; pa != nil {
					pa.DwellSum += ev.Dwell
					pa.ScrollSum += ev.Depth
					pa.ScrollN++
				}
				continue
			}
			totalViews++
			uniqueAll[ev.Visitor] = true
			if ev.Device != "" {
				devMap[ev.Device]++
			}
			if ev.Browser != "" {
				brMap[ev.Browser]++
			}
			if ev.OS != "" {
				osMap[ev.OS]++
			}
			ref := ev.Ref
			if ref == "" {
				ref = "Directo"
			}
			refsMap[ref]++

			pa := pathsMap[ev.Path]
			if pa == nil {
				meta, ok := titleByPath[ev.Path]
				t, k := ev.Path, "Ruta"
				if ok {
					t, k = meta.Title, meta.Kind
				} else if strings.HasPrefix(ev.Path, "/category/") {
					k = "Categoría"
				} else if strings.HasPrefix(ev.Path, "/tag/") {
					k = "Etiqueta"
				}
				pa = &pathAgg{Path: ev.Path, Title: t, Kind: k, Uniques: map[string]bool{}}
				pathsMap[ev.Path] = pa
			}
			pa.Views++
			pa.Uniques[ev.Visitor] = true
			pa.LastSeen = ts.Format("2006-01-02 15:04")

			evCopy := ev
			evCopy.TS = ts.Format("2006-01-02 15:04")
			if evCopy.Ref == "" {
				evCopy.Ref = "Directo"
			}
			recent = append(recent, evCopy)
		}
		_ = f.Close()
	}

	// Timeline bars
	type BarItem struct {
		Day       string
		Label     string
		Views     int
		Uniques   int
		HeightPct int
		UniquePct int
	}
	var bars []BarItem
	maxV := 1
	for _, da := range daysMap {
		if da.Views > maxV {
			maxV = da.Views
		}
	}
	for _, da := range daysMap {
		bars = append(bars, BarItem{
			Day:       da.Day,
			Label:     da.Label,
			Views:     da.Views,
			Uniques:   len(da.Uniques),
			HeightPct: (da.Views * 100) / maxV,
			UniquePct: (len(da.Uniques) * 100) / maxV,
		})
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Day < bars[j].Day })

	// Top paths
	type PathRow struct {
		Path      string
		Title     string
		Kind      string
		Views     int
		Uniques   int
		AvgDwell  string
		AvgScroll int
		LastSeen  string
	}
	var topPaths []PathRow
	for _, pa := range pathsMap {
		avgD, avgS := 0, 0
		if pa.ScrollN > 0 {
			avgD = pa.DwellSum / pa.ScrollN
			avgS = pa.ScrollSum / pa.ScrollN
		}
		topPaths = append(topPaths, PathRow{
			Path:      pa.Path,
			Title:     pa.Title,
			Kind:      pa.Kind,
			Views:     pa.Views,
			Uniques:   len(pa.Uniques),
			AvgDwell:  fmt.Sprintf("%d:%02d", avgD/60, avgD%60),
			AvgScroll: avgS,
			LastSeen:  pa.LastSeen,
		})
	}
	sort.Slice(topPaths, func(i, j int) bool { return topPaths[i].Views > topPaths[j].Views })
	if len(topPaths) > 30 {
		topPaths = topPaths[:30]
	}

	type KV struct {
		Key   string
		Count int
	}
	toSortedKV := func(m map[string]int, limit int) []KV {
		var out []KV
		for k, v := range m {
			out = append(out, KV{Key: k, Count: v})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
		if limit > 0 && len(out) > limit {
			out = out[:limit]
		}
		return out
	}

	// Reverse recent (latest 40)
	for i, j := 0, len(recent)-1; i < j; i, j = i+1, j-1 {
		recent[i], recent[j] = recent[j], recent[i]
	}
	if len(recent) > 40 {
		recent = recent[:40]
	}

	avgScroll := 0
	if scrollN > 0 {
		avgScroll = scrollSum / scrollN
	}
	avgDwell := 0
	if dwellN > 0 {
		avgDwell = dwellSum / dwellN
	}
	devTotal := devMap["Desktop"] + devMap["Mobile"] + devMap["Tablet"]
	pct := func(v int) int {
		if devTotal == 0 {
			return 0
		}
		return (v * 100) / devTotal
	}

	app.renderAdmin(w, "admin_analytics.html", "analytics", "Estadísticas", user, map[string]any{
		"Range":       rangeVal,
		"DateFilter":  dateFilter,
		"TotalViews":  totalViews,
		"Uniques":     len(uniqueAll),
		"AvgScroll":   avgScroll,
		"AvgDwell":    fmt.Sprintf("%d:%02d", avgDwell/60, avgDwell%60),
		"Bars":        bars,
		"TopPaths":    topPaths,
		"Referrers":   toSortedKV(refsMap, 15),
		"Browsers":    toSortedKV(brMap, 10),
		"OSes":        toSortedKV(osMap, 10),
		"DeskCount":   devMap["Desktop"],
		"MobCount":    devMap["Mobile"],
		"TabCount":    devMap["Tablet"],
		"DeskPct":     pct(devMap["Desktop"]),
		"MobPct":      pct(devMap["Mobile"]),
		"TabPct":      pct(devMap["Tablet"]),
		"RecentViews": recent,
	})
}

// ── Newsletter (4 Tabs + CSV Import/Export + Article Broadcast + SMTP + Anti-Spam) ──

func (app *App) loadSubscribers() []map[string]any {
	subFile := filepath.Join(app.svcCfg.DataDir, "content", "newsletter", "subscribers.json")
	var subs []map[string]any
	if b, err := os.ReadFile(subFile); err == nil {
		var list []map[string]any
		if json.Unmarshal(b, &list) == nil {
			subs = list
		} else {
			var mp map[string]map[string]any
			if json.Unmarshal(b, &mp) == nil {
				for k, v := range mp {
					if v["email"] == nil {
						v["email"] = k
					}
					subs = append(subs, v)
				}
			}
		}
	}
	return subs
}

func (app *App) saveSubscribers(subs []map[string]any) error {
	subDir := filepath.Join(app.svcCfg.DataDir, "content", "newsletter")
	_ = os.MkdirAll(subDir, 0o755)
	nb, _ := json.MarshalIndent(subs, "", "    ")
	return os.WriteFile(filepath.Join(subDir, "subscribers.json"), nb, 0o644)
}

func (app *App) handleAdminNewsletter(w http.ResponseWriter, r *http.Request, user string) {
	tab := r.URL.Query().Get("tab")
	if tab != "send" && tab != "smtp" && tab != "security" {
		tab = "subscribers"
	}

	subs := app.loadSubscribers()

	if r.URL.Query().Get("export") == "csv" || r.URL.Query().Get("action") == "export_csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"kutblog_suscriptores_%s.csv\"", time.Now().Format("20060102_150405")))
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"Email", "Nombre", "Estado", "Fecha Registro", "Fecha Confirmado"})
		for _, s := range subs {
			_ = cw.Write([]string{
				fmt.Sprint(s["email"]),
				fmt.Sprint(s["name"]),
				fmt.Sprint(s["status"]),
				fmt.Sprint(s["created_at"]),
				fmt.Sprint(s["confirmed_at"]),
			})
		}
		cw.Flush()
		return
	}

	if r.Method == http.MethodPost {
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/form-data") {
			_ = r.ParseMultipartForm(16 << 20)
		} else {
			_ = r.ParseForm()
		}
		if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/newsletter.php?tab="+tab+"&err=csrf", http.StatusSeeOther)
			return
		}
		act := r.FormValue("action")
		switch act {
		case "add_subscriber":
			em := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
			nm := strings.TrimSpace(r.FormValue("name"))
			if em != "" {
				exists := false
				for _, s := range subs {
					if strings.EqualFold(fmt.Sprint(s["email"]), em) {
						exists = true
						break
					}
				}
				if !exists {
					subs = append(subs, map[string]any{
						"email":        em,
						"name":         nm,
						"status":       "confirmed",
						"created_at":   time.Now().Format(time.RFC3339),
						"confirmed_at": time.Now().Format(time.RFC3339),
					})
					_ = app.saveSubscribers(subs)
				}
			}
			http.Redirect(w, r, "/admin/newsletter.php?tab=subscribers&msg=added", http.StatusSeeOther)
			return

		case "import_csv":
			autoConfirm := r.FormValue("auto_confirm") == "1"
			updateExisting := r.FormValue("update_existing") == "1"
			rawCSV := r.FormValue("csv_text")
			if f, _, err := r.FormFile("csv_file"); err == nil {
				defer f.Close()
				if b, err := io.ReadAll(io.LimitReader(f, 8<<20)); err == nil {
					rawCSV = string(b)
				}
			}
			status := "pending"
			if autoConfirm {
				status = "confirmed"
			}
			byEmail := map[string]int{}
			for i, s := range subs {
				byEmail[strings.ToLower(fmt.Sprint(s["email"]))] = i
			}
			for _, line := range strings.Split(rawCSV, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				parts := strings.Split(line, ",")
				em := strings.ToLower(strings.Trim(strings.TrimSpace(parts[0]), "\""))
				if !strings.Contains(em, "@") {
					continue
				}
				nm := ""
				if len(parts) > 1 {
					nm = strings.Trim(strings.TrimSpace(parts[1]), "\"")
				}
				if idx, ok := byEmail[em]; ok {
					if updateExisting {
						subs[idx]["name"] = nm
						subs[idx]["status"] = status
					}
				} else {
					subs = append(subs, map[string]any{
						"email":      em,
						"name":       nm,
						"status":     status,
						"created_at": time.Now().Format(time.RFC3339),
					})
					byEmail[em] = len(subs) - 1
				}
			}
			_ = app.saveSubscribers(subs)
			http.Redirect(w, r, "/admin/newsletter.php?tab=subscribers&msg=imported", http.StatusSeeOther)
			return

		case "delete_one":
			em := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
			var kept []map[string]any
			for _, s := range subs {
				if !strings.EqualFold(fmt.Sprint(s["email"]), em) {
					kept = append(kept, s)
				}
			}
			_ = app.saveSubscribers(kept)
			http.Redirect(w, r, "/admin/newsletter.php?tab=subscribers&msg=deleted", http.StatusSeeOther)
			return

		case "purge_pending":
			var kept []map[string]any
			for _, s := range subs {
				if fmt.Sprint(s["status"]) != "pending" {
					kept = append(kept, s)
				}
			}
			_ = app.saveSubscribers(kept)
			http.Redirect(w, r, "/admin/newsletter.php?tab=subscribers&msg=purged", http.StatusSeeOther)
			return

		case "bulk_delete":
			delSet := map[string]bool{}
			for _, em := range r.Form["emails[]"] {
				delSet[strings.ToLower(em)] = true
			}
			var kept []map[string]any
			for _, s := range subs {
				em := strings.ToLower(fmt.Sprint(s["email"]))
				if !delSet[em] {
					kept = append(kept, s)
				}
			}
			_ = app.saveSubscribers(kept)
			http.Redirect(w, r, "/admin/newsletter.php?tab=subscribers&msg=deleted", http.StatusSeeOther)
			return

		case "send_article", "send_campaign":
			subj := strings.TrimSpace(r.FormValue("subject"))
			body := r.FormValue("body")
			if artSlug := strings.TrimSpace(r.FormValue("article_slug")); artSlug != "" {
				if it := app.store.Get("articles", artSlug); it != nil {
					if subj == "" {
						subj = it.Title
					}
					if body == "" {
						body = "<h1>" + it.Title + "</h1>" + it.RenderedHTML + `<p><a href="` + app.blogCfg.BaseURL + `/article/` + it.Slug + `">Leer en el blog →</a></p>`
					}
				}
			}
			sent, err := app.sendNewsletterBroadcast(subj, body, subs)
			if err != nil {
				http.Redirect(w, r, "/admin/newsletter.php?tab=send&err="+urlQueryEscape(err.Error()), http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, "/admin/newsletter.php?tab=send&sent="+strconv.Itoa(sent), http.StatusSeeOther)
			return

		case "save_smtp":
			portNum, _ := strconv.Atoi(r.FormValue("smtp_port"))
			if portNum <= 0 {
				portNum = 587
			}
			_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{
				"smtp": map[string]any{
					"enabled":    r.FormValue("smtp_enabled") == "1",
					"host":       strings.TrimSpace(r.FormValue("smtp_host")),
					"port":       strconv.Itoa(portNum),
					"secure":     r.FormValue("smtp_secure"),
					"user":       strings.TrimSpace(r.FormValue("smtp_user")),
					"pass":       r.FormValue("smtp_pass"),
					"from_name":  strings.TrimSpace(r.FormValue("smtp_from_name")),
					"from_email": strings.TrimSpace(r.FormValue("smtp_from_email")),
				},
			})
			http.Redirect(w, r, "/admin/newsletter.php?tab=smtp&msg=smtp_saved", http.StatusSeeOther)
			return

		case "save_security":
			powDiff, _ := strconv.Atoi(r.FormValue("pow_difficulty"))
			minSec, _ := strconv.Atoi(r.FormValue("min_submit_seconds"))
			ipRate, _ := strconv.Atoi(r.FormValue("ip_rate_limit"))
			g10m, _ := strconv.Atoi(r.FormValue("global_rate_10m"))
			g1h, _ := strconv.Atoi(r.FormValue("global_rate_1h"))
			_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{
				"newsletter_security": map[string]any{
					"pow_difficulty":       powDiff,
					"min_submit_seconds":   minSec,
					"ip_rate_limit":        ipRate,
					"global_rate_10m":      g10m,
					"global_rate_1h":       g1h,
					"block_disposable":     r.FormValue("block_disposable") == "1",
					"blocked_domains":      r.FormValue("blocked_domains"),
					"turnstile_enabled":    r.FormValue("turnstile_enabled") == "1",
					"turnstile_site_key":   strings.TrimSpace(r.FormValue("turnstile_site_key")),
					"turnstile_secret_key": strings.TrimSpace(r.FormValue("turnstile_secret_key")),
				},
			})
			http.Redirect(w, r, "/admin/newsletter.php?tab=security&msg=sec_saved", http.StatusSeeOther)
			return
		}
	}

	confirmed, pending, unsub := 0, 0, 0
	for _, s := range subs {
		switch fmt.Sprint(s["status"]) {
		case "confirmed":
			confirmed++
		case "pending":
			pending++
		default:
			unsub++
		}
	}

	articles, _, _ := app.store.List("articles", true, 1, 100)
	previews := map[string]string{}
	for _, a := range articles {
		previews[a.Slug] = "<h2>" + a.Title + "</h2>" + a.RenderedHTML
	}
	previewsJSON, _ := json.Marshal(previews)

	app.blogCfg.mu.RLock()
	smtpMap, _ := app.blogCfg.raw["smtp"].(map[string]any)
	secMap, _ := app.blogCfg.raw["newsletter_security"].(map[string]any)
	app.blogCfg.mu.RUnlock()
	if smtpMap == nil {
		smtpMap = map[string]any{}
	}
	if secMap == nil {
		secMap = map[string]any{}
	}

	msgSuccess := ""
	switch r.URL.Query().Get("msg") {
	case "added":
		msgSuccess = "Suscriptor añadido."
	case "imported":
		msgSuccess = "Importación CSV completada."
	case "deleted":
		msgSuccess = "Suscriptores eliminados."
	case "purged":
		msgSuccess = "Pendientes eliminados."
	case "smtp_saved":
		msgSuccess = "Configuración SMTP guardada."
	case "sec_saved":
		msgSuccess = "Ajustes Anti-Spam guardados."
	}
	if sent := r.URL.Query().Get("sent"); sent != "" {
		msgSuccess = "Boletín enviado a " + sent + " suscriptores."
	}

	var topActions template.HTML
	if tab == "subscribers" {
		topActions = template.HTML(`<button type="button" class="btn btn-secondary" onclick="document.getElementById('modal-import-csv').classList.add('open')">↓ Importar CSV</button><a href="/admin/newsletter.php?action=export_csv" class="btn btn-primary">↑ Exportar CSV</a>`)
	}

	app.renderAdmin(w, "admin_newsletter.html", "newsletter", "Newsletter", user, map[string]any{
		"Tab":           tab,
		"Subscribers":   subs,
		"Total":         len(subs),
		"Confirmed":     confirmed,
		"Pending":       pending,
		"Unsubscribed":  unsub,
		"Articles":      articles,
		"PreviewsJSON":  template.JS(previewsJSON),
		"SMTP":          smtpMap,
		"Security":      secMap,
		"MsgSuccess":    msgSuccess,
		"MsgError":      r.URL.Query().Get("err"),
		"TopbarActions": topActions,
	})
}

func urlQueryEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, " ", "+"), "\n", " ")
}
