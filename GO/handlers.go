package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"html"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web/templates/*.html static/* static/themes/*.css
var embeddedFS embed.FS

type App struct {
	svcCfg  *ServiceConfig
	blogCfg *BlogConfig
	store   *ContentStore
	auth    *AuthManager
	tmpl    *template.Template
	frMu    sync.Mutex
}

func NewApp(svcCfg *ServiceConfig) *App {
	funcs := template.FuncMap{
		"safeHTML": func(s string) template.HTML { return template.HTML(s) },
		"safeCSS":  func(s string) template.CSS { return template.CSS(s) },
		"joinCSV":  func(s []string) string { return strings.Join(s, ", ") },
		"fmtDate": func(s string) string {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return t.Format("02/01/2006")
			}
			return s
		},
		"dayNum": func(s string) string {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return t.Format("02")
			}
			return "01"
		},
		"monthShort": func(s string) string {
			months := []string{"", "ENE", "FEB", "MAR", "ABR", "MAY", "JUN", "JUL", "AGO", "SEP", "OCT", "NOV", "DIC"}
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return months[int(t.Month())]
			}
			return "ENE"
		},
		"yearNum": func(s string) string {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return t.Format("2006")
			}
			return "2026"
		},
		"weekdayEs": func(s string) string {
			days := []string{"Domingo", "Lunes", "Martes", "Miércoles", "Jueves", "Viernes", "Sábado"}
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return days[int(t.Weekday())]
			}
			return "Lunes"
		},
		"readTime": func(words int) int {
			m := words / 200
			if m < 1 {
				return 1
			}
			return m
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"fmtDateTime": func(s string) string {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return t.Format("02/01/2006 15:04")
			}
			return s
		},
		"tr": func(lang, key string) string {
			return trAdmin(lang, key, key)
		},
	}
	tmpl := template.Must(template.New("").Funcs(funcs).ParseFS(embeddedFS, "web/templates/*.html"))
	return &App{
		svcCfg:  svcCfg,
		blogCfg: loadBlogConfig(svcCfg.DataDir),
		store:   NewContentStore(svcCfg.DataDir),
		auth:    NewAuthManager(svcCfg.DataDir, svcCfg.SessionSecret),
		tmpl:    tmpl,
	}
}

func (app *App) render(w http.ResponseWriter, name string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	cats, _ := app.collectTaxonomies()
	if len(cats) > 16 {
		cats = cats[:16]
	}
	navPages, _, _ := app.store.List("pages", true, 1, 10)

	themeName := app.blogCfg.Theme
	if themeName == "" {
		themeName = "default"
	}
	themeCSSPath := "/static/themes/" + themeName + ".css"
	if _, err := embeddedFS.ReadFile("static/themes/" + themeName + ".css"); err != nil {
		themeCSSPath = "/static/theme.css"
	}

	data["SiteTitle"] = app.blogCfg.SiteTitle
	data["Tagline"] = app.blogCfg.Tagline
	data["BaseURL"] = strings.TrimRight(app.blogCfg.BaseURL, "/")
	data["BlogCfg"] = app.blogCfg
	data["ThemeName"] = themeName
	data["ThemeCSS"] = themeCSSPath
	data["ThemeDark"] = strings.Contains(strings.ToLower(themeName), "dark")
	data["SidebarCats"] = cats
	data["NavPages"] = navPages
	recentArts, _, _ := app.store.List("articles", true, 1, 8)
	data["RecentArticles"] = recentArts
	data["HasAmpliarFotos"] = app.blogCfg.HasPlugin("ampliar-fotos")
	data["HasEstadisticas"] = app.blogCfg.HasPlugin("estadisticas")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if name == "index.html" {
		switch themeName {
		case "calendar":
			name = "theme_calendar.html"
		case "systeminside", "systeminside-dark", "systeminside-light":
			name = "theme_systeminside.html"
		case "minimal":
			name = "theme_minimal.html"
		case "minimal-column":
			name = "theme_minimal_column.html"
		}
	} else if name == "single.html" {
		switch themeName {
		case "calendar":
			name = "theme_calendar_single.html"
		case "systeminside", "systeminside-dark", "systeminside-light":
			name = "theme_systeminside_single.html"
		}
	}
	var buf bytes.Buffer
	if err := app.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	htmlOut := buf.String()
	const trackerScript = `<!-- KutBlog Anonymous Tracking (Cookie-Free) -->
<script>
(function(){
  try {
    var path = location.pathname;
    if (path.indexOf('/admin') !== -1 || path.indexOf('/api') !== -1) return;
    var trackUrl = '/api/track';
    var ref = '';
    if (document.referrer) { try { if (new URL(document.referrer, location.href).host !== location.host) ref = document.referrer; } catch(e){} }
    var touch = ('ontouchstart' in window) || (navigator.maxTouchPoints > 0);
    var viewPayload = JSON.stringify({ type: 'view', path: path, referrer: ref, touch: touch });
    if (navigator.sendBeacon) {
      navigator.sendBeacon(trackUrl, new Blob([viewPayload], { type: 'application/json' }));
    } else {
      fetch(trackUrl, { method: 'POST', body: viewPayload, headers: { 'Content-Type': 'application/json' }, keepalive: true }).catch(function(){});
    }
    var maxDepth = 0, dwellSec = 0, idleCount = 0, sent = false;
    function calcDepth() {
      var doc = document.documentElement;
      var scrollable = doc.scrollHeight - doc.clientHeight;
      if (scrollable <= 0) return 100;
      return Math.max(0, Math.min(100, Math.round((window.scrollY / scrollable) * 100)));
    }
    function onActivity() { var d = calcDepth(); if (d > maxDepth) maxDepth = d; }
    function onTouch() { idleCount = 0; }
    window.addEventListener('scroll', onActivity, { passive: true });
    window.addEventListener('mousemove', onActivity, { passive: true });
    window.addEventListener('keydown', onActivity, { passive: true });
    window.addEventListener('scroll', onTouch, { passive: true });
    window.addEventListener('click', onTouch, { passive: true });
    setInterval(function(){ if (!document.hidden && idleCount < 60) { dwellSec++; idleCount++; } }, 1000);
    function sendLeave() {
      if (sent) return;
      sent = true;
      var d = Math.max(maxDepth, calcDepth());
      var p = JSON.stringify({ type: 'scroll', path: path, depth: d, dwell: dwellSec });
      if (navigator.sendBeacon) {
        navigator.sendBeacon(trackUrl, new Blob([p], { type: 'application/json' }));
      } else {
        fetch(trackUrl, { method: 'POST', body: p, headers: { 'Content-Type': 'application/json' }, keepalive: true }).catch(function(){});
      }
    }
    document.addEventListener('visibilitychange', function(){ if (document.visibilityState === 'hidden') sendLeave(); });
    window.addEventListener('pagehide', sendLeave);
  } catch (e) {}
})();
</script>`
	if idx := strings.LastIndex(htmlOut, "</body>"); idx != -1 {
		htmlOut = htmlOut[:idx] + trackerScript + "\n" + htmlOut[idx:]
	} else {
		htmlOut += "\n" + trackerScript
	}
	_, _ = io.WriteString(w, htmlOut)
}

func (app *App) renderAdmin(w http.ResponseWriter, name, active, title, user string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	displayName := user
	avatarURL := ""
	if u := app.auth.GetUser(user); u != nil {
		if u.Name != "" {
			displayName = u.Name
		}
		avatarURL = u.Avatar
	}
	initial := "A"
	for _, r := range displayName {
		initial = strings.ToUpper(string(r))
		break
	}
	siteTitleShort := app.blogCfg.SiteTitle
	runes := []rune(siteTitleShort)
	if len(runes) > 22 {
		siteTitleShort = string(runes[:21]) + "…"
	}
	if _, ok := data["AdminLang"]; !ok {
		lang := w.Header().Get("Content-Language")
		if lang != "en" && lang != "es" {
			lang = app.blogCfg.Language
		}
		if lang != "en" {
			lang = "es"
		}
		data["AdminLang"] = lang
	}
	data["SiteTitle"] = app.blogCfg.SiteTitle
	data["SiteTitleShort"] = siteTitleShort
	data["BlogCfg"] = app.blogCfg
	data["AccentRGB"] = app.blogCfg.AccentRGB()
	data["SchemeVars"] = app.blogCfg.SchemeVars()
	data["Active"] = active
	data["PageTitle"] = title
	data["User"] = user
	data["DisplayName"] = displayName
	data["UserAvatar"] = avatarURL
	data["UserInitial"] = initial
	data["CSRF"] = app.auth.GenerateCSRF(user)
	data["HasNewsletter"] = app.blogCfg.HasPlugin("newsletter")
	data["HasWPImport"] = app.blogCfg.HasPlugin("wp-import")
	data["HasSearchReplace"] = app.blogCfg.HasPlugin("search-replace")
	data["HasSeries"] = app.blogCfg.HasPlugin("series")
	data["HasSecciones"] = app.blogCfg.HasPlugin("secciones")
	data["HasFediverse"] = app.blogCfg.HasPlugin("fediverse")
	data["HasFediverseAccount"] = app.blogCfg.HasPlugin("fediverse-account")
	data["HasKutPod"] = app.blogCfg.HasPlugin("kutpod")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var buf bytes.Buffer
	if err := app.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	htmlOut := buf.String()
	const trackerScript = `<!-- KutBlog Anonymous Tracking (Cookie-Free) -->
<script>
(function(){
  try {
    var path = location.pathname;
    if (path.indexOf('/admin') !== -1 || path.indexOf('/api') !== -1) return;
    var trackUrl = '/api/track';
    var ref = '';
    if (document.referrer) { try { if (new URL(document.referrer, location.href).host !== location.host) ref = document.referrer; } catch(e){} }
    var touch = ('ontouchstart' in window) || (navigator.maxTouchPoints > 0);
    var viewPayload = JSON.stringify({ type: 'view', path: path, referrer: ref, touch: touch });
    if (navigator.sendBeacon) {
      navigator.sendBeacon(trackUrl, new Blob([viewPayload], { type: 'application/json' }));
    } else {
      fetch(trackUrl, { method: 'POST', body: viewPayload, headers: { 'Content-Type': 'application/json' }, keepalive: true }).catch(function(){});
    }
    var maxDepth = 0, dwellSec = 0, idleCount = 0, sent = false;
    function calcDepth() {
      var doc = document.documentElement;
      var scrollable = doc.scrollHeight - doc.clientHeight;
      if (scrollable <= 0) return 100;
      return Math.max(0, Math.min(100, Math.round((window.scrollY / scrollable) * 100)));
    }
    function onActivity() { var d = calcDepth(); if (d > maxDepth) maxDepth = d; }
    function onTouch() { idleCount = 0; }
    window.addEventListener('scroll', onActivity, { passive: true });
    window.addEventListener('mousemove', onActivity, { passive: true });
    window.addEventListener('keydown', onActivity, { passive: true });
    window.addEventListener('scroll', onTouch, { passive: true });
    window.addEventListener('click', onTouch, { passive: true });
    setInterval(function(){ if (!document.hidden && idleCount < 60) { dwellSec++; idleCount++; } }, 1000);
    function sendLeave() {
      if (sent) return;
      sent = true;
      var d = Math.max(maxDepth, calcDepth());
      var p = JSON.stringify({ type: 'scroll', path: path, depth: d, dwell: dwellSec });
      if (navigator.sendBeacon) {
        navigator.sendBeacon(trackUrl, new Blob([p], { type: 'application/json' }));
      } else {
        fetch(trackUrl, { method: 'POST', body: p, headers: { 'Content-Type': 'application/json' }, keepalive: true }).catch(function(){});
      }
    }
    document.addEventListener('visibilitychange', function(){ if (document.visibilityState === 'hidden') sendLeave(); });
    window.addEventListener('pagehide', sendLeave);
  } catch (e) {}
})();
</script>`
	if idx := strings.LastIndex(htmlOut, "</body>"); idx != -1 {
		htmlOut = htmlOut[:idx] + trackerScript + "\n" + htmlOut[idx:]
	} else {
		htmlOut += "\n" + trackerScript
	}
	_, _ = io.WriteString(w, htmlOut)
}

func (app *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path

	if p == "/api/health" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"service":"kutblog"}`))
		return
	}

	if strings.HasPrefix(p, "/static/") {
		http.FileServer(http.FS(embeddedFS)).ServeHTTP(w, r)
		return
	}

	// Serve assets, media, uploads directly from data_dir
	if strings.HasPrefix(p, "/media/") || strings.HasPrefix(p, "/admin/media/") || strings.HasPrefix(p, "/uploads/") ||
		strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/admin/assets/") {
		baseDir := filepath.Clean(app.svcCfg.DataDir)
		rel := strings.TrimPrefix(p, "/admin")
		rel = strings.TrimPrefix(rel, "/")
		cleanRel := filepath.Clean(rel)
		if strings.HasPrefix(cleanRel, "..") || strings.Contains(rel, "\x00") {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		fp := filepath.Join(baseDir, cleanRel)
		if strings.HasPrefix(fp, baseDir+string(filepath.Separator)) {
			http.ServeFile(w, r, fp)
			return
		}
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	switch p {
	case "/favicon.ico", "/favicon.svg":
		w.Header().Set("Cache-Control", "public, max-age=86400")
		if app.blogCfg.SiteFavicon != "" {
			rel := app.blogCfg.SiteFavicon
			if idx := strings.Index(rel, "://"); idx >= 0 {
				rest := rel[idx+3:]
				if slash := strings.IndexByte(rest, '/'); slash >= 0 {
					rel = rest[slash:]
				}
			}
			rel = strings.TrimPrefix(rel, "/")
			fp := filepath.Join(app.svcCfg.DataDir, filepath.Clean(rel))
			if strings.HasPrefix(fp, app.svcCfg.DataDir) {
				if _, err := os.Stat(fp); err == nil {
					http.ServeFile(w, r, fp)
					return
				}
			}
		}
		candidates := []string{
			filepath.Join(app.svcCfg.DataDir, "favicon.ico"),
			filepath.Join(app.svcCfg.DataDir, "media", "favicon", "default.ico"),
		}
		if p == "/favicon.svg" {
			candidates = append([]string{
				filepath.Join(app.svcCfg.DataDir, "favicon.svg"),
				filepath.Join(app.svcCfg.DataDir, "media", "favicon", "default.svg"),
			}, candidates...)
		}
		for _, fp := range candidates {
			if _, err := os.Stat(fp); err == nil {
				http.ServeFile(w, r, fp)
				return
			}
		}
		embPath := "static/favicon.ico"
		embType := "image/x-icon"
		if p == "/favicon.svg" {
			embPath = "static/favicon.svg"
			embType = "image/svg+xml"
		}
		if b, err := embeddedFS.ReadFile(embPath); err == nil {
			w.Header().Set("Content-Type", embType)
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
		return
	case "/sitemap.xml":
		app.handleSitemap(w, r)
		return
	case "/robots.txt":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("User-agent: *\nAllow: /\nSitemap: " + strings.TrimRight(app.blogCfg.BaseURL, "/") + "/sitemap.xml\n"))
		return
	case "/rss.xml", "/feed.xml", "/feed", "/feed/rss":
		app.handleRSS(w, r)
		return
	case "/api/track", "/api/track.php":
		app.handleTrackAPI(w, r)
		return
	case "/api/subscribe", "/api/subscribe.php":
		app.handleSubscribe(w, r)
		return
	case "/api/mastodon", "/api/mastodon.php":
		app.handleMastodonAPI(w, r)
		return
	case "/api/img", "/api/img.php":
		app.handleImgAPI(w, r)
		return
	case "/api/update", "/api/update.php":
		app.handleUpdateAPI(w, r)
		return
	case "/.well-known/webfinger":
		app.handleWebfinger(w, r)
		return
	case "/plugins/ampliar-fotos/visor.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "plugins", "ampliar-fotos", "visor.css")); err == nil {
			_, _ = w.Write(b)
			return
		}
		if b, err := embeddedFS.ReadFile("static/visor.css"); err == nil {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
		return
	case "/plugins/ampliar-fotos/visor.js":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "plugins", "ampliar-fotos", "visor.js")); err == nil {
			_, _ = w.Write(b)
			return
		}
		if b, err := embeddedFS.ReadFile("static/visor.js"); err == nil {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
		return
	}

	if strings.HasPrefix(p, "/users/") {
		app.handleAPUsers(w, r)
		return
	}

	if p == "/install" || strings.HasPrefix(p, "/install/") {
		http.Redirect(w, r, "/admin/", http.StatusFound)
		return
	}

	if p == "/admin" || strings.HasPrefix(p, "/admin/") {
		app.handleAdmin(w, r)
		return
	}

	trimmed := strings.Trim(p, "/")
	if trimmed == "" || trimmed == "blog" {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		items, total, pages := app.store.List("articles", true, page, app.blogCfg.PostsPerPage)
		app.render(w, "index.html", map[string]any{
			"Items": items, "Total": total, "Pages": pages, "Page": page, "Heading": app.blogCfg.SiteTitle,
		})
		return
	}

	segs := strings.Split(trimmed, "/")
	if len(segs) >= 2 && segs[0] == "article" {
		post := app.store.Get("articles", segs[1])
		if post == nil || post.Status != "published" {
			w.WriteHeader(http.StatusNotFound)
			app.render(w, "404.html", nil)
			return
		}
		app.render(w, "single.html", map[string]any{"Post": app.withPostExtras(r, post, "articles"), "Type": "articles", "CanEdit": app.auth.CurrentUser(r) != ""})
		return
	}
	if len(segs) >= 2 && segs[0] == "page" {
		post := app.store.Get("pages", segs[1])
		if post == nil || post.Status != "published" {
			w.WriteHeader(http.StatusNotFound)
			app.render(w, "404.html", nil)
			return
		}
		app.render(w, "single.html", map[string]any{"Post": app.withPostExtras(r, post, "pages"), "Type": "pages", "CanEdit": app.auth.CurrentUser(r) != ""})
		return
	}
	if len(segs) >= 2 && (segs[0] == "category" || segs[0] == "tag") {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		items, total, pages, display := app.store.FilterByTaxonomy(segs[0], segs[1], page, app.blogCfg.PostsPerPage)
		prefix := "Categoría: "
		if segs[0] == "tag" {
			prefix = "Etiqueta: "
		}
		app.render(w, "index.html", map[string]any{
			"Items": items, "Total": total, "Pages": pages, "Page": page, "Heading": prefix + display,
		})
		return
	}
	if segs[0] == "series" && app.blogCfg.HasPlugin("series") {
		app.handleSeriesPublic(w, r, segs)
		return
	}
	if segs[0] == "section" && app.blogCfg.HasPlugin("secciones") {
		app.handleSectionPublic(w, r, segs)
		return
	}
	if (segs[0] == "podcasts" || segs[0] == "podcast") && app.blogCfg.HasPlugin("kutpod") {
		app.handlePodcastsPublic(w, r)
		return
	}
	if segs[0] == "search" {
		q := r.URL.Query().Get("q")
		results := app.store.Search(q)
		app.render(w, "index.html", map[string]any{
			"Items": results, "Total": len(results), "Pages": 1, "Page": 1, "Heading": "Buscar: " + q, "Query": q,
		})
		return
	}

	post := app.store.Get("pages", segs[0])
	postType := "pages"
	if post == nil {
		post = app.store.Get("articles", segs[0])
		postType = "articles"
	}
	if post != nil && post.Status == "published" {
		rendered := app.withPostExtras(r, post, postType)
		app.render(w, "single.html", map[string]any{"Post": rendered, "Type": postType, "CanEdit": app.auth.CurrentUser(r) != ""})
		return
	}
	w.WriteHeader(http.StatusNotFound)
	app.render(w, "404.html", nil)
}

func (app *App) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"ok":false,"error":"Method not allowed"}`))
		return
	}
	var body struct {
		Email string `json:"email"`
		HP    string `json:"website"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	if body.HP != "" || !strings.Contains(body.Email, "@") {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error":"Email inválido"}`))
		return
	}
	subDir := filepath.Join(app.svcCfg.DataDir, "content", "newsletter")
	_ = os.MkdirAll(subDir, 0o755)
	subFile := filepath.Join(subDir, "subscribers.json")
	var subs []map[string]any
	if b, err := os.ReadFile(subFile); err == nil {
		_ = json.Unmarshal(b, &subs)
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	for _, s := range subs {
		if s["email"] == email {
			_, _ = w.Write([]byte(`{"ok":true,"message":"Ya estás suscrito"}`))
			return
		}
	}
	subs = append(subs, map[string]any{
		"email":      email,
		"status":     "confirmed",
		"created_at": time.Now().UTC().Format(time.RFC3339),
	})
	if out, err := json.MarshalIndent(subs, "", "    "); err == nil {
		_ = os.WriteFile(subFile, out, 0o644)
	}
	_, _ = w.Write([]byte(`{"ok":true,"message":"Suscripción confirmada"}`))
}

func (app *App) handleAdmin(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/admin/login" || p == "/admin/login.php" {
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			user := r.FormValue("username")
			pass := r.FormValue("password")
			if u, ok := app.auth.Authenticate(user, pass, app.blogCfg); ok {
				app.auth.SetSessionCookie(w, r, u.Username, app.blogCfg.RememberMeDays)
				http.Redirect(w, r, "/admin/", http.StatusSeeOther)
				return
			}
			app.renderAdmin(w, "admin_login.html", "login", "Iniciar sesión", "", map[string]any{"Error": "Usuario o contraseña incorrectos"})
			return
		}
		app.renderAdmin(w, "admin_login.html", "login", "Iniciar sesión", "", nil)
		return
	}
	if p == "/admin/logout" || p == "/admin/logout.php" {
		app.auth.ClearSessionCookie(w)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	user := app.auth.CurrentUser(r)
	if user == "" {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	if sc := r.URL.Query().Get("scheme"); sc != "" {
		_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{"admin_scheme": sc})
	}
	adminLang := app.blogCfg.Language
	if c, err := r.Cookie("kutblog_lang"); err == nil && (c.Value == "es" || c.Value == "en") {
		adminLang = c.Value
	}
	if ql := r.URL.Query().Get("lang"); ql == "es" || ql == "en" {
		adminLang = ql
		http.SetCookie(w, &http.Cookie{Name: "kutblog_lang", Value: ql, Path: "/", MaxAge: 31536000, SameSite: http.SameSiteLaxMode})
	}
	if adminLang != "en" {
		adminLang = "es"
	}
	w.Header().Set("Content-Language", adminLang)

	if app.handleAdminExtra(w, r, user) {
		return
	}

	switch p {
	case "/admin", "/admin/", "/admin/index.php":
		articles, totalA, _ := app.store.List("articles", false, 1, 9999)
		_, totalP, _ := app.store.List("pages", false, 1, 9999)
		pub, draft := 0, 0
		for _, a := range articles {
			if a.Status == "published" {
				pub++
			} else {
				draft++
			}
		}
		recent := articles
		if len(recent) > 8 {
			recent = recent[:8]
		}
		app.renderAdmin(w, "admin_dashboard.html", "dashboard", "Panel de control", user, map[string]any{
			"TotalArticles": totalA,
			"Published":     pub,
			"Drafts":        draft,
			"TotalPages":    totalP,
			"Recent":        recent,
			"TopbarActions": template.HTML(`<a href="/admin/editor.php?type=articles" class="btn btn-primary">+ Nuevo artículo</a>`),
		})
	case "/admin/articles.php", "/admin/articles":
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
				http.Redirect(w, r, "/admin/articles.php?err=csrf", http.StatusSeeOther)
				return
			}
			act := r.FormValue("bulk_action")
			n := 0
			for _, sl := range r.Form["slugs[]"] {
				if act == "delete" {
					if app.trashContent("articles", sl) == nil {
						n++
					}
				} else if act == "publish" || act == "draft" {
					if it := app.store.Get("articles", sl); it != nil {
						it.Status = act
						if _, err := app.store.Save("articles", it, it.Slug); err == nil {
							n++
						}
					}
				}
			}
			http.Redirect(w, r, "/admin/articles.php?msg="+act+"&n="+strconv.Itoa(n), http.StatusSeeOther)
			return
		}
		statusFilter := r.URL.Query().Get("status")
		catFilter := strings.TrimSpace(r.URL.Query().Get("category"))
		tagFilter := strings.TrimSpace(r.URL.Query().Get("tag"))
		qRaw := r.URL.Query().Get("q")
		qFilter := strings.ToLower(strings.TrimSpace(qRaw))
		all, _, _ := app.store.List("articles", false, 1, 9999)
		var filtered []*ContentItem
		for _, it := range all {
			if statusFilter != "" && statusFilter != "all" && it.Status != statusFilter {
				continue
			}
			if catFilter != "" {
				found := false
				for _, c := range it.Categories {
					if strings.EqualFold(c, catFilter) {
						found = true
						break
					}
				}
				if !found {
					continue
				}
			}
			if tagFilter != "" {
				found := false
				for _, tg := range it.Tags {
					if strings.EqualFold(tg, tagFilter) {
						found = true
						break
					}
				}
				if !found {
					continue
				}
			}
			if qFilter != "" {
				hay := strings.ToLower(it.Title + " " + it.Slug + " " + it.Excerpt + " " + it.Content)
				if !strings.Contains(hay, qFilter) {
					continue
				}
			}
			filtered = append(filtered, it)
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		perPage := 10
		total := len(filtered)
		totalPages := (total + perPage - 1) / perPage
		if totalPages < 1 {
			totalPages = 1
		}
		if page > totalPages {
			page = totalPages
		}
		start := (page - 1) * perPage
		end := start + perPage
		if end > total {
			end = total
		}
		var pageItems []*ContentItem
		if start < total {
			pageItems = filtered[start:end]
		}
		var pageNums []int
		for i := 1; i <= totalPages; i++ {
			pageNums = append(pageNums, i)
		}
		fq := ""
		if statusFilter != "" {
			fq += "&status=" + statusFilter
		}
		if catFilter != "" {
			fq += "&category=" + catFilter
		}
		if tagFilter != "" {
			fq += "&tag=" + tagFilter
		}
		if qRaw != "" {
			fq += "&q=" + qRaw
		}
		totalLabel := strconv.Itoa(total) + " Artículos"
		switch statusFilter {
		case "published":
			totalLabel = strconv.Itoa(total) + " Publicados"
		case "scheduled":
			totalLabel = strconv.Itoa(total) + " Programados"
		case "draft":
			totalLabel = strconv.Itoa(total) + " Borradores"
		}
		msgSuccess := ""
		switch r.URL.Query().Get("msg") {
		case "delete":
			msgSuccess = "Artículos movidos a la papelera."
		case "publish":
			msgSuccess = "Artículos publicados correctamente."
		case "draft":
			msgSuccess = "Artículos pasados a borrador."
		case "trashed":
			msgSuccess = "Artículo movido a la papelera."
		}
		if r.URL.Query().Get("deleted") != "" {
			msgSuccess = "Artículo eliminado correctamente."
		}
		app.renderAdmin(w, "admin_list.html", "articles", "Artículos", user, map[string]any{
			"ContentType":    "articles",
			"Items":          pageItems,
			"Total":          total,
			"TotalLabel":     totalLabel,
			"StatusFilter":   statusFilter,
			"CategoryFilter": catFilter,
			"TagFilter":      tagFilter,
			"Query":          qRaw,
			"Page":           page,
			"TotalPages":     totalPages,
			"PageNums":       pageNums,
			"FilterQuery":    fq,
			"MsgSuccess":     msgSuccess,
			"TopbarActions":  template.HTML(`<a href="/admin/calendar.php" class="btn btn-secondary">Calendario</a><a href="/admin/editor.php?type=articles" class="btn btn-primary">+ Nuevo artículo</a>`),
		})
	case "/admin/pages.php", "/admin/pages":
		qRaw := r.URL.Query().Get("q")
		qFilter := strings.ToLower(strings.TrimSpace(qRaw))
		all, _, _ := app.store.List("pages", false, 1, 9999)
		var filtered []*ContentItem
		for _, it := range all {
			if qFilter != "" {
				hay := strings.ToLower(it.Title + " " + it.Slug + " " + it.Content)
				if !strings.Contains(hay, qFilter) {
					continue
				}
			}
			filtered = append(filtered, it)
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		perPage := 10
		total := len(filtered)
		totalPages := (total + perPage - 1) / perPage
		if totalPages < 1 {
			totalPages = 1
		}
		if page > totalPages {
			page = totalPages
		}
		start := (page - 1) * perPage
		end := start + perPage
		if end > total {
			end = total
		}
		var pageItems []*ContentItem
		if start < total {
			pageItems = filtered[start:end]
		}
		var pageNums []int
		for i := 1; i <= totalPages; i++ {
			pageNums = append(pageNums, i)
		}
		fq := ""
		if qRaw != "" {
			fq = "&q=" + qRaw
		}
		msgSuccess := ""
		if r.URL.Query().Get("msg") == "trashed" || r.URL.Query().Get("deleted") != "" {
			msgSuccess = "Página movida a la papelera."
		}
		app.renderAdmin(w, "admin_pages.html", "pages", "Páginas", user, map[string]any{
			"ContentType":   "pages",
			"Items":         pageItems,
			"Total":         total,
			"Query":         qRaw,
			"Page":          page,
			"TotalPages":    totalPages,
			"PageNums":      pageNums,
			"FilterQuery":   fq,
			"MsgSuccess":    msgSuccess,
			"TopbarActions": template.HTML(`<a href="/admin/editor.php?type=pages" class="btn btn-primary">+ Nueva página</a>`),
		})
	case "/admin/editor.php", "/admin/editor":
		app.handleAdminEditor(w, r, user)
	case "/admin/delete.php", "/admin/delete":
		ct := r.URL.Query().Get("type")
		if ct != "pages" {
			ct = "articles"
		}
		sl := r.URL.Query().Get("slug")
		if r.URL.Query().Get("permanent") == "1" {
			_ = app.store.Delete(ct, sl)
			http.Redirect(w, r, "/admin/trash.php?purged=1", http.StatusSeeOther)
			return
		}
		_ = app.trashContent(ct, sl)
		http.Redirect(w, r, "/admin/"+ct+".php?msg=trashed", http.StatusSeeOther)
	case "/admin/settings.php", "/admin/settings":
		app.handleAdminSettings(w, r, user)
	default:
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
	}
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		t := strings.TrimSpace(p)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (app *App) handleAdminEditor(w http.ResponseWriter, r *http.Request, user string) {
	ct := r.URL.Query().Get("type")
	if ct != "pages" {
		ct = "articles"
	}
	slug := r.URL.Query().Get("slug")
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		orig := r.FormValue("original_slug")
		customSlug := strings.TrimSpace(r.FormValue("custom_slug"))
		if customSlug == "" {
			customSlug = strings.TrimSpace(r.FormValue("slug"))
		}
		createdRaw := strings.TrimSpace(r.FormValue("created_at"))
		createdAt := createdRaw
		if t, err := time.ParseInLocation("2006-01-02T15:04", createdRaw, time.Local); err == nil {
			createdAt = t.Format(time.RFC3339)
		} else if createdAt == "" {
			createdAt = time.Now().Format(time.RFC3339)
		}
		status := r.FormValue("status")
		if status == "" {
			status = "draft"
		}
		if status == "published" {
			if t, err := time.Parse(time.RFC3339, createdAt); err == nil && t.After(time.Now()) {
				status = "scheduled"
			}
		}
		cleanList := func(s string) []string {
			var out []string
			for _, p := range splitCSV(s) {
				p = strings.TrimSpace(strings.TrimPrefix(p, "+"))
				if p != "" {
					out = append(out, p)
				}
			}
			return out
		}
		var prevNewsletterSentAt string
		if orig != "" {
			if prev := app.store.Get(ct, orig); prev != nil {
				prevNewsletterSentAt = prev.NewsletterSentAt
			}
		}
		it := &ContentItem{
			Title:            r.FormValue("title"),
			Slug:             customSlug,
			Status:           status,
			Content:          r.FormValue("content"),
			Excerpt:          r.FormValue("excerpt"),
			FeaturedImage:    r.FormValue("featured_image"),
			Categories:       cleanList(r.FormValue("categories")),
			Tags:             cleanList(r.FormValue("tags")),
			Author:           user,
			CreatedAt:        createdAt,
			MastodonURL:      strings.TrimSpace(r.FormValue("mastodon_url")),
			KutpodURL:        strings.TrimSpace(r.FormValue("kutpod_url")),
			SeriesID:         strings.TrimSpace(r.FormValue("series_id")),
			Section:          strings.TrimSpace(r.FormValue("article_section")),
			NewsletterSentAt: prevNewsletterSentAt,
		}
		if ct == "articles" && status == "scheduled" && r.FormValue("newsletter_broadcast") == "1" && it.NewsletterSentAt == "" {
			it.NewsletterBroadcast = true
		}
		newSlug, err := app.store.Save(ct, it, orig)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if ct == "articles" && app.blogCfg.HasPlugin("fediverse-account") {
			faAction := r.FormValue("fa_action")
			faRepub := r.FormValue("fa_resend") == "1" || faAction == "republish_toot"
			faDel := r.FormValue("fa_delete") == "1" || faAction == "delete_toot" || faRepub
			faPub := r.FormValue("fa_publish") == "1" || faAction == "publish_toot"

			if faDel && it.MastodonURL != "" {
				if err := app.faDeleteStatus(it.MastodonURL); err == nil {
					it.MastodonURL = ""
					if savedItem := app.store.Get(ct, newSlug); savedItem != nil {
						savedItem.MastodonURL = ""
						_, _ = app.store.Save(ct, savedItem, newSlug)
					}
				} else {
					log.Printf("fediverse-account delete error (%s): %v", newSlug, err)
				}
			}
			if it.Status == "published" && (faRepub || (faPub && faAction != "delete_toot")) {
				if tootURL, err := app.faPublishArticle(it, faRepub); err == nil && tootURL != "" {
					if savedItem := app.store.Get(ct, newSlug); savedItem != nil {
						savedItem.MastodonURL = tootURL
						_, _ = app.store.Save(ct, savedItem, newSlug)
					}
				} else if err != nil {
					log.Printf("fediverse-account publish error (%s): %v", newSlug, err)
				}
			}
		}
		if ct == "articles" && app.blogCfg.HasPlugin("fediverse") {
			apAction := r.FormValue("fediverse_action")
			if r.FormValue("fediverse_delete") == "1" || apAction == "delete" {
				go app.apDeleteArticle(newSlug)
			} else if it.Status == "published" {
				resend := r.FormValue("fediverse_resend") == "1" || apAction == "resend"
				if savedItem := app.store.Get(ct, newSlug); savedItem != nil {
					go func(item *ContentItem, isResend bool) {
						if isResend {
							app.apDeleteArticle(item.Slug)
						}
						app.apDeliverArticleWithResend(item, isResend)
					}(savedItem, resend)
				}
			} else if it.Status == "draft" || it.Status == "scheduled" {
				go app.apDeleteArticle(newSlug)
			}
		}
		if ct == "articles" && app.blogCfg.HasPlugin("newsletter") && it.Status == "published" {
			alreadySent := it.NewsletterSentAt != ""
			shouldSend := (alreadySent && r.FormValue("newsletter_resend") == "1") || (!alreadySent && r.FormValue("newsletter_broadcast") == "1")
			if shouldSend {
				subs := app.loadSubscribers()
				if savedItem := app.store.Get(ct, newSlug); savedItem != nil {
					base := strings.TrimRight(app.blogCfg.BaseURL, "/")
					body := "<h1>" + savedItem.Title + "</h1>" + savedItem.RenderedHTML + `<p><a href="` + base + `/article/` + newSlug + `">Leer en el blog →</a></p>`
					if sent, sendErr := app.sendNewsletterBroadcast(savedItem.Title, body, subs); sendErr == nil && sent >= 0 {
						savedItem.NewsletterSentAt = time.Now().UTC().Format(time.RFC3339)
						savedItem.NewsletterBroadcast = false
						_, _ = app.store.Save(ct, savedItem, newSlug)
					}
				}
			}
		}
		http.Redirect(w, r, "/admin/editor.php?type="+ct+"&slug="+newSlug+"&saved=1", http.StatusSeeOther)
		return
	}
	var item *ContentItem
	isNew := true
	if slug != "" {
		item = app.store.Get(ct, slug)
		if item != nil {
			isNew = false
		}
	}
	if item == nil {
		createdISO := time.Now().Format(time.RFC3339)
		if d := r.URL.Query().Get("date"); d != "" {
			if t, err := time.ParseInLocation("2006-01-02", d, time.Local); err == nil {
				createdISO = t.Add(9 * time.Hour).Format(time.RFC3339)
			}
		}
		item = &ContentItem{Status: "draft", CreatedAt: createdISO}
	}
	createdLocal := time.Now().Format("2006-01-02T15:04")
	if t, err := time.Parse(time.RFC3339, item.CreatedAt); err == nil {
		createdLocal = t.In(time.Local).Format("2006-01-02T15:04")
	}
	initialHTML := item.RenderedHTML
	if initialHTML == "" && item.Content != "" {
		initialHTML = app.store.renderBody(item.Content)
	}
	allCats, allTags := app.collectAllTerms()
	quickTags := allTags
	if len(quickTags) > 8 {
		quickTags = quickTags[:8]
	}
	lang := w.Header().Get("Content-Language")
	titleKey := "editor_new_article"
	if ct == "pages" {
		if isNew {
			titleKey = "editor_new_page"
		} else {
			titleKey = "editor_edit_page"
		}
	} else if !isNew {
		titleKey = "editor_edit_article"
	}
	pageTitle := trAdmin(lang, titleKey, "Editor")
	activeSubsCount := 0
	if ct == "articles" && app.blogCfg.HasPlugin("newsletter") {
		for _, s := range app.loadSubscribers() {
			if s["status"] == "confirmed" {
				activeSubsCount++
			}
		}
	}
	var seriesList []map[string]any
	if ct == "articles" && app.blogCfg.HasPlugin("series") {
		if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "series.json")); err == nil {
			_ = json.Unmarshal(b, &seriesList)
		}
	}
	var sectionsList []map[string]any
	if ct == "articles" && app.blogCfg.HasPlugin("secciones") {
		if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "secciones.json")); err == nil {
			_ = json.Unmarshal(b, &sectionsList)
		}
	}
	type editorBackup struct {
		Timestamp string
		Date      string
	}
	var editorBackups []editorBackup
	if !isNew && item.Slug != "" {
		bdir := filepath.Join(app.svcCfg.DataDir, "cache", "content_backups", ct)
		if matches, err := filepath.Glob(filepath.Join(bdir, item.Slug+"_*.json")); err == nil {
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			if len(matches) > 10 {
				matches = matches[:10]
			}
			for _, m := range matches {
				base := strings.TrimSuffix(filepath.Base(m), ".json")
				ts := strings.TrimPrefix(base, item.Slug+"_")
				dateStr := ts
				if info, err := os.Stat(m); err == nil {
					dateStr = info.ModTime().Format("2006-01-02 15:04:05")
				}
				editorBackups = append(editorBackups, editorBackup{Timestamp: ts, Date: dateStr})
			}
		}
	}
	var faAccountAcct string
	var faAutoPublish bool
	if app.blogCfg.HasPlugin("fediverse-account") {
		_, _, _, faAccountAcct, faAutoPublish = app.loadFediverseAccountConfig()
	}
	app.renderAdmin(w, "admin_editor.html", ct, pageTitle, user, map[string]any{
		"ContentType":     ct,
		"Item":            item,
		"IsNew":           isNew,
		"BaseURL":         strings.TrimRight(app.blogCfg.BaseURL, "/"),
		"ContentFormat":   "html",
		"InitialHTML":     initialHTML,
		"InitialMarkdown": item.Content,
		"CreatedAtLocal":  createdLocal,
		"AllCategories":   allCats,
		"AllTags":         allTags,
		"QuickTags":       quickTags,
		"Saved":           r.URL.Query().Get("saved") == "1",
		"ActiveSubsCount": activeSubsCount,
		"SeriesList":      seriesList,
		"SectionsList":    sectionsList,
		"Backups":         editorBackups,
		"FAAccountAcct":   faAccountAcct,
		"FAAutoPublish":   faAutoPublish,
	})
}

var reKutpodURL = regexp.MustCompile(`https?://[^\s<>"']+/(@[a-zA-Z0-9_-]+/[a-zA-Z0-9_-]+|embed/[^\s<>"']+)`)

func (app *App) withKutpodPlayer(post *ContentItem) *ContentItem {
	if post == nil || !app.blogCfg.HasPlugin("kutpod") {
		return post
	}
	cfg := app.loadKutpodConfig()
	rawURL := strings.TrimSpace(post.KutpodURL)
	if rawURL == "" {
		if m := reKutpodURL.FindString(post.Content); m != "" {
			rawURL = m
		}
	}
	if rawURL == "" {
		// Artículo estándar sin kutpod_url: recomendar episodios relacionados por tags/categorías/título
		relatedHTML := app.renderKutpodRelatedBox(post, cfg)
		if relatedHTML == "" {
			return post
		}
		cp := *post
		body := cp.RenderedHTML
		if body == "" {
			body = cp.Content
		}
		cp.RenderedHTML = body + relatedHTML
		cp.Content = body + relatedHTML
		return &cp
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return post
	}
	path := strings.TrimSuffix(u.Path, "/")
	var embedURL string
	if strings.HasPrefix(path, "/embed/") {
		embedURL = u.Scheme + "://" + u.Host + path
	} else if strings.HasPrefix(path, "/@") {
		embedURL = u.Scheme + "://" + u.Host + "/embed" + path
	} else {
		return post
	}

	pos := cfg.PlayerPosition
	theme := cfg.PlayerTheme
	if theme != "" && theme != "auto" {
		embedURL += "?theme=" + url.QueryEscape(theme)
	}

	playerHTML := `<div class="kutpod-player-container" style="margin:1.25rem 0"><iframe id="kutpod-player-frame" src="` + html.EscapeString(embedURL) + `" class="kutpod-player-frame" style="width:100%;height:175px;min-height:175px;border:none;border-radius:14px" allow="encrypted-media; fullscreen" loading="lazy"></iframe></div>`

	cp := *post
	body := cp.RenderedHTML
	if body == "" {
		body = cp.Content
	}
	if strings.Contains(body, "[kutpod]") {
		body = strings.ReplaceAll(body, "[kutpod]", playerHTML)
	} else if pos == "bottom" {
		body = body + playerHTML
	} else {
		body = playerHTML + body
	}
	cp.RenderedHTML = body
	cp.Content = body
	return &cp
}
