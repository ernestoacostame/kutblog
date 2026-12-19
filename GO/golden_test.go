package main

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKutBlogGoldenRoutesAndSecurity(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "articles"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "pages"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmpDir, "content", "users"), 0o755)
	_ = os.WriteFile(filepath.Join(tmpDir, "config.json"), []byte(`{
		"site_title":"SystemInside",
		"tagline":"Nuestro idioma es la Tecnología",
		"base_url":"https://www.systeminside.net",
		"theme":"calendar",
		"site_logo":"/media/logo.png",
		"active_plugins":["fediverse"],
		"fediverse_username":"post"
	}`), 0o644)

	app := NewApp(&ServiceConfig{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       tmpDir,
		SessionSecret: "golden-secret",
	})
	_, _ = app.store.Save("articles", &ContentItem{
		Title:     "Guia Go",
		Slug:      "guia-go",
		Status:    "published",
		Content:   "<p>Hola <strong>Go</strong></p><ul><li>Uno</li><li>Dos</li></ul>",
		CreatedAt: "2026-12-18T12:00:00Z",
		UpdatedAt: "2026-12-18T12:00:00Z",
	}, "")
	_, _ = app.store.Save("pages", &ContentItem{
		Title:   "Sobre",
		Slug:    "sobre",
		Status:  "published",
		Content: "<p>Acerca del sitio</p>",
	}, "")

	// 1. Home HTML: 200, RSS link, no duplicate SiteTitle next to SiteLogo
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 200 {
		t.Fatalf("home expected 200, got %d", rec.Code)
	}
	homeBody := rec.Body.String()
	if !strings.Contains(homeBody, "Guia Go") || !strings.Contains(homeBody, `rel="alternate" type="application/rss+xml"`) {
		t.Fatalf("home missing expected content or RSS link")
	}
	if strings.Contains(homeBody, `<span>SystemInside</span>`) {
		t.Fatalf("home duplicated SiteTitle alongside SiteLogo")
	}

	// 2. Single article HTML: 200, no duplicate SiteTitle, contains article content
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/article/guia-go", nil))
	if rec.Code != 200 {
		t.Fatalf("article expected 200, got %d", rec.Code)
	}
	artBody := rec.Body.String()
	if !strings.Contains(artBody, "Guia Go") || !strings.Contains(artBody, "<li>Uno</li>") {
		t.Fatalf("article missing expected content")
	}
	if strings.Contains(artBody, `<span>SystemInside</span>`) {
		t.Fatalf("article duplicated SiteTitle alongside SiteLogo")
	}

	// 3. Page HTML: 200
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/page/sobre", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Acerca del sitio") {
		t.Fatalf("page unexpected: %d", rec.Code)
	}

	// 4. Golden RSS XML
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rss.xml", nil))
	if rec.Code != 200 {
		t.Fatalf("rss expected 200, got %d", rec.Code)
	}
	var rssDoc struct {
		Version string `xml:"version,attr"`
		Channel struct {
			Title string `xml:"title"`
			Items []struct {
				Title string `xml:"title"`
				Link  string `xml:"link"`
				GUID  string `xml:"guid"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(rec.Body.Bytes(), &rssDoc); err != nil {
		t.Fatalf("invalid RSS XML: %v", err)
	}
	if rssDoc.Version != "2.0" || rssDoc.Channel.Title != "SystemInside" || len(rssDoc.Channel.Items) != 1 || rssDoc.Channel.Items[0].Link != "https://www.systeminside.net/article/guia-go" {
		t.Fatalf("unexpected RSS golden structure: %+v", rssDoc)
	}

	// 5. Golden sitemap.xml
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<loc>https://www.systeminside.net/article/guia-go</loc>") {
		t.Fatalf("sitemap unexpected: %d %s", rec.Code, rec.Body.String())
	}

	// 6. robots.txt
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "User-agent:") {
		t.Fatalf("robots.txt unexpected: %d", rec.Code)
	}

	// 7. 404 for missing article
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/article/does-not-exist", nil))
	if rec.Code != 404 {
		t.Fatalf("missing article expected 404, got %d", rec.Code)
	}

	// 8. Path traversal blocked
	for _, bad := range []string{"/media/../config.json", "/uploads/../../etc/passwd", "/assets/../config.json"} {
		rec = httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, bad, nil))
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound && rec.Code != http.StatusMovedPermanently {
			t.Fatalf("traversal %s expected 400/403/404/301, got %d", bad, rec.Code)
		}
	}
}
