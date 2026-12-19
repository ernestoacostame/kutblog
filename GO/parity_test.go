package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParityEndpointsAndEditorSidebar(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "articles"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "pages"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "users"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "newsletter"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "cache", "content_backups", "articles"), 0o755)
	_ = os.WriteFile(filepath.Join(tmpDir, "config.json"), []byte(`{
		"site_title":"ParityTest",
		"theme":"default",
		"active_plugins":["newsletter","series","secciones","kutpod","fediverse","fediverse-account","search-replace","wp-import","ampliar-fotos","estadisticas"]
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(tmpDir, "content", "series.json"), []byte(`[{"slug":"go-serie","name":"Go Serie"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(tmpDir, "content", "secciones.json"), []byte(`[{"slug":"noticias","name":"Noticias"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(tmpDir, "content", "newsletter", "subscribers.json"), []byte(`[{"email":"a@b.com","status":"confirmed"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(tmpDir, "cache", "content_backups", "articles", "hola_1700000000.json"), []byte(`{"title":"Hola","content":"<p>Bak</p>"}`), 0o644)

	svcCfg := &ServiceConfig{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       tmpDir,
		SessionSecret: "test-secret",
	}
	app := NewApp(svcCfg)
	_, _ = app.store.Save("articles", &ContentItem{
		Title:    "Hola",
		Slug:     "hola",
		Status:   "published",
		Content:  "<p>Contenido</p>",
		SeriesID: "go-serie",
		Section:  "noticias",
	}, "")

	// Public APIs
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mastodon.php?url=invalid", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Invalid URL") {
		t.Fatalf("api/mastodon.php unexpected: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/img.php", nil))
	if rec.Code != 400 {
		t.Fatalf("api/img.php missing src expected 400, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/webfinger?resource=acct:blog@localhost", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "application/activity+json") {
		t.Fatalf("webfinger unexpected: %d %s", rec.Code, rec.Body.String())
	}

	for _, apRoute := range []string{"/users/blog", "/users/blog/outbox", "/users/blog/followers", "/users/blog/notes/hola", "/plugins/ampliar-fotos/visor.css", "/plugins/ampliar-fotos/visor.js"} {
		r2 := httptest.NewRecorder()
		app.ServeHTTP(r2, httptest.NewRequest(http.MethodGet, apRoute, nil))
		if r2.Code != 200 {
			t.Fatalf("route %s returned %d: %s", apRoute, r2.Code, r2.Body.String())
		}
	}

	recArt := httptest.NewRecorder()
	app.ServeHTTP(recArt, httptest.NewRequest(http.MethodGet, "/article/hola", nil))
	if recArt.Code != 200 || !strings.Contains(recArt.Body.String(), "/plugins/ampliar-fotos/visor.js") || !strings.Contains(recArt.Body.String(), "/api/track") {
		t.Fatalf("article missing ampliar-fotos or estadisticas injection")
	}

	for _, pubRoute := range []string{"/series", "/series/go-serie", "/section/noticias", "/section/noticias/rss.xml", "/podcasts"} {
		r2 := httptest.NewRecorder()
		app.ServeHTTP(r2, httptest.NewRequest(http.MethodGet, pubRoute, nil))
		if r2.Code != 200 {
			t.Fatalf("route %s returned %d", pubRoute, r2.Code)
		}
	}

	// Authenticated admin checks
	recCookie := httptest.NewRecorder()
	app.auth.SetSessionCookie(recCookie, httptest.NewRequest(http.MethodGet, "/", nil), "admin", 1)
	cookies := recCookie.Result().Cookies()
	doAdmin := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		r2 := httptest.NewRecorder()
		app.ServeHTTP(r2, req)
		return r2
	}

	editorRec := doAdmin("/admin/editor.php?type=articles&slug=hola")
	body := editorRec.Body.String()
	for _, needle := range []string{`name="newsletter_broadcast"`, `name="series_id"`, `name="article_section"`, `name="kutpod_url"`, `id="panel-version-history"`} {
		if !strings.Contains(body, needle) {
			t.Fatalf("editor sidebar missing %s", needle)
		}
	}

	prevRec := doAdmin("/admin/preview.php?type=articles&slug=hola")
	if prevRec.Code != 200 || !strings.Contains(prevRec.Body.String(), "Hola") {
		t.Fatalf("preview.php unexpected: %d", prevRec.Code)
	}

	csrf := app.auth.GenerateCSRF("admin")
	bakRec := doAdmin("/admin/backup_preview.php?type=articles&slug=hola&timestamp=1700000000&csrf=" + csrf)
	var bakJSON map[string]any
	if json.Unmarshal(bakRec.Body.Bytes(), &bakJSON) != nil || bakJSON["success"] != true {
		t.Fatalf("backup_preview.php failed: %s", bakRec.Body.String())
	}

	srRec := doAdmin("/admin/search_replace.php")
	if srRec.Code != 303 {
		t.Fatalf("search_replace.php expected 303, got %d", srRec.Code)
	}
	impRec := doAdmin("/admin/import.php")
	if impRec.Code != 303 {
		t.Fatalf("import.php expected 303, got %d", impRec.Code)
	}
}

func TestFediverseActorParity(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "content", "articles"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "content", "pages"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "content", "users"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{
		"site_title":"SystemInside",
		"base_url":"https://www.systeminside.net",
		"active_plugins":["fediverse"],
		"fediverse_username":"post",
		"fediverse_name":"SystemInside",
		"fediverse_bio":"Nuestro idioma es la Tecnología",
		"fediverse_avatar":"https://www.systeminside.net/content/uploads/avatar.png",
		"fediverse_cover":"https://www.systeminside.net/content/uploads/cover.webp"
	}`), 0o644)
	app := NewApp(&ServiceConfig{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       dir,
		SessionSecret: "test-secret",
	})

	req := httptest.NewRequest(http.MethodGet, "/users/post", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET /users/post expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var actor map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &actor); err != nil {
		t.Fatalf("decode actor json: %v", err)
	}
	if actor["preferredUsername"] != "post" || actor["name"] != "SystemInside" {
		t.Fatalf("unexpected actor identity: %v", actor)
	}
	icon, ok := actor["icon"].(map[string]any)
	if !ok || icon["url"] != "https://www.systeminside.net/content/uploads/avatar.png" || icon["mediaType"] != "image/png" {
		t.Fatalf("expected icon in actor, got %v", actor["icon"])
	}
	img, ok := actor["image"].(map[string]any)
	if !ok || img["url"] != "https://www.systeminside.net/content/uploads/cover.webp" || img["mediaType"] != "image/webp" {
		t.Fatalf("expected image in actor, got %v", actor["image"])
	}

	wfReq := httptest.NewRequest(http.MethodGet, "/.well-known/webfinger?resource=acct:post@www.systeminside.net", nil)
	wfRec := httptest.NewRecorder()
	app.ServeHTTP(wfRec, wfReq)
	if wfRec.Code != 200 {
		t.Fatalf("webfinger expected 200, got %d", wfRec.Code)
	}
	if !strings.Contains(wfRec.Body.String(), `/users/post`) {
		t.Fatalf("webfinger missing /users/post: %s", wfRec.Body.String())
	}
}
