package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKutBlogAllRoutesAndThemes(t *testing.T) {
	dataDir, err := filepath.Abs("../PHP")
	if err != nil {
		t.Fatal(err)
	}
	app := NewApp(&ServiceConfig{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       dataDir,
		SessionSecret: "test-secret-123",
	})

	// Build a valid admin session cookie
	recCookie := httptest.NewRecorder()
	reqDummy := httptest.NewRequest(http.MethodGet, "/", nil)
	app.auth.SetSessionCookie(recCookie, reqDummy, "admin", 1)
	cookies := recCookie.Result().Cookies()

	publicRoutes := []string{
		"/", "/blog", "/rss.xml", "/sitemap.xml", "/robots.txt", "/search?q=linux",
		"/static/admin.css", "/static/theme.css", "/assets/fonts.css",
	}
	for _, path := range publicRoutes {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code >= 400 {
			t.Fatalf("GET %s returned %d: %s", path, rec.Code, rec.Body.String())
		}
	}

	// Test all 8 themes render without template errors
	for _, theme := range []string{"calendar", "dark", "default", "minimal", "minimal-column", "systeminside", "systeminside-dark", "systeminside-light"} {
		app.blogCfg.Theme = theme
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/static/themes/"+theme+".css") {
			t.Fatalf("Theme %s failed: code=%d", theme, rec.Code)
		}
	}

	// Test all admin routes
	adminRoutes := []string{
		"/admin/login", "/admin/login.php",
		"/admin/", "/admin/index.php",
		"/admin/articles.php", "/admin/articles.php?status=published",
		"/admin/pages.php",
		"/admin/editor.php?type=articles",
		"/admin/taxonomies.php",
		"/admin/calendar.php",
		"/admin/media.php",
		"/admin/trash.php",
		"/admin/analytics.php",
		"/admin/newsletter.php",
		"/admin/export.php",
		"/admin/settings.php",
		"/admin/users.php",
		"/admin/plugins.php",
		"/admin/plugins.php?action=settings&plugin=fediverse",
		"/admin/plugins.php?action=settings&plugin=kutpod",
		"/admin/plugins.php?action=settings&plugin=fediverse-repost",
		"/admin/plugins.php?action=settings&plugin=newsletter",
		"/admin/plugins.php?action=settings&plugin=search-replace",
		"/admin/plugins.php?action=settings&plugin=wp-import",
		"/admin/plugins.php?action=settings&plugin=umami",
		"/admin/plugins.php?action=settings&plugin=fediverse-account",
		"/admin/plugins.php?action=settings&plugin=series",
		"/admin/plugins.php?action=settings&plugin=secciones",
		"/admin/plugins.php?action=settings&plugin=media-folders",
		"/admin/themes.php",
		"/admin/update.php",
	}
	for _, path := range adminRoutes {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code >= 400 {
			t.Fatalf("GET %s returned %d: %s", path, rec.Code, rec.Body.String())
		}
		if strings.TrimSpace(rec.Body.String()) == "" {
			t.Fatalf("GET %s returned empty body", path)
		}
	}
}

func TestAdminParityWorkflows(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "articles"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "pages"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "users"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "media"), 0o755)
	_ = os.WriteFile(filepath.Join(tmpDir, "config.json"), []byte(`{"site_title":"TestBlog","theme":"default","active_plugins":["newsletter"]}`), 0o644)

	app := NewApp(&ServiceConfig{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       tmpDir,
		SessionSecret: "test-secret-parity",
	})
	_, _ = app.store.Save("articles", &ContentItem{Title: "Hola Go", Slug: "hola-go", Status: "published", Content: "Contenido", Categories: []string{"Tech"}, Tags: []string{"go"}}, "")
	_, _ = app.store.Save("pages", &ContentItem{Title: "Acerca", Slug: "acerca", Status: "published", Content: "Sobre mi"}, "")

	recCookie := httptest.NewRecorder()
	app.auth.SetSessionCookie(recCookie, httptest.NewRequest(http.MethodGet, "/", nil), "admin", 1)
	cookies := recCookie.Result().Cookies()
	csrf := app.auth.GenerateCSRF("admin")

	doReq := func(method, target string, form url.Values) *httptest.ResponseRecorder {
		var bodyReader *strings.Reader
		if form != nil {
			bodyReader = strings.NewReader(form.Encode())
		} else {
			bodyReader = strings.NewReader("")
		}
		req := httptest.NewRequest(method, target, bodyReader)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}

	// 1. Pages view link uses /page/
	if rec := doReq(http.MethodGet, "/admin/pages.php", nil); !strings.Contains(rec.Body.String(), `/page/acerca`) {
		t.Fatalf("expected /page/acerca in pages list")
	}

	// 2. Taxonomies save & merge
	if rec := doReq(http.MethodPost, "/admin/taxonomies.php", url.Values{"csrf": {csrf}, "action": {"save"}, "tax_type": {"categories"}, "name": {"Linux"}, "description": {"OS"}}); rec.Code != 303 {
		t.Fatalf("taxonomies save returned %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/admin/taxonomies.php?tab=categories", nil); !strings.Contains(rec.Body.String(), "Linux") {
		t.Fatalf("expected Linux in taxonomies list")
	}

	// 3. Soft delete to trash & restore
	if rec := doReq(http.MethodGet, "/admin/delete.php?type=articles&slug=hola-go", nil); rec.Code != 303 {
		t.Fatalf("soft delete returned %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/admin/trash.php?tab=articles", nil); !strings.Contains(rec.Body.String(), "Hola Go") {
		t.Fatalf("expected Hola Go in trash")
	}
	if rec := doReq(http.MethodGet, "/admin/trash.php?tab=articles&action=restore&slug=hola-go", nil); rec.Code != 303 {
		t.Fatalf("restore returned %d", rec.Code)
	}

	// 4. Analytics /api/track + dashboard
	trackReq := httptest.NewRequest(http.MethodPost, "/api/track.php", strings.NewReader(`{"type":"view","path":"/article/hola-go"}`))
	trackReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Firefox/120.0")
	trackRec := httptest.NewRecorder()
	app.ServeHTTP(trackRec, trackReq)
	if trackRec.Code != http.StatusNoContent {
		t.Fatalf("/api/track.php returned %d", trackRec.Code)
	}
	if rec := doReq(http.MethodGet, "/admin/analytics.php?range=30d", nil); !strings.Contains(rec.Body.String(), "/article/hola-go") {
		t.Fatalf("expected tracked path in analytics")
	}

	// 5. Export ZIP
	if rec := doReq(http.MethodGet, "/admin/export.php", nil); !strings.Contains(rec.Body.String(), "Descargar ZIP") {
		t.Fatalf("expected export UI page")
	}
	zipRec := doReq(http.MethodPost, "/admin/export.php", url.Values{"csrf": {csrf}, "include_media": {"1"}})
	if zipRec.Code != 200 || !strings.Contains(zipRec.Header().Get("Content-Type"), "application/zip") {
		t.Fatalf("expected zip download, got %d %s", zipRec.Code, zipRec.Header().Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(zipRec.Body.Bytes()), int64(zipRec.Body.Len()))
	if err != nil || len(zr.File) == 0 {
		t.Fatalf("invalid zip archive: %v", err)
	}

	// 6. Users create/edit/delete
	if rec := doReq(http.MethodPost, "/admin/users.php", url.Values{"csrf": {csrf}, "action": {"create_user"}, "username": {"editor1"}, "name": {"Editor Uno"}, "password": {"secreto123"}, "confirm_password": {"secreto123"}, "role": {"editor"}}); rec.Code != 303 {
		t.Fatalf("create user returned %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/admin/users.php", nil); !strings.Contains(rec.Body.String(), "Editor Uno") {
		t.Fatalf("expected Editor Uno in users list")
	}

	// 7. ES/EN language switcher
	if rec := doReq(http.MethodGet, "/admin/?lang=en", nil); !strings.Contains(rec.Body.String(), "New Article") || !strings.Contains(rec.Body.String(), "Dashboard") {
		t.Fatalf("expected English UI when ?lang=en is passed")
	}
	if rec := doReq(http.MethodGet, "/admin/?lang=es", nil); !strings.Contains(rec.Body.String(), "Nuevo artículo") || !strings.Contains(rec.Body.String(), "Panel") {
		t.Fatalf("expected Spanish UI when ?lang=es is passed")
	}
}
