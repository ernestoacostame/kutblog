package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandleImgAPIConfinesToMediaAndUploads(t *testing.T) {
	dataDir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dataDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("config.json", `{"smtp_pass":"SECRET"}`)
	mustWrite("content/users/admin.json", `{"password":"HASH","two_factor_secret":"TOTP"}`)
	mustWrite("content/newsletter/subscribers.json", `["a@example.com"]`)
	mustWrite("media_secret/leak.png", "secret")
	mustWrite("media/evil.json", `{"x":1}`)
	mustWrite("media/ok.png", "fake-png")
	mustWrite("uploads/vector.svg", `<svg xmlns="http://www.w3.org/2000/svg"></svg>`)

	if err := os.Symlink(filepath.Join(dataDir, "config.json"), filepath.Join(dataDir, "media", "escape.png")); err != nil {
		t.Fatal(err)
	}

	app := &App{svcCfg: &ServiceConfig{DataDir: dataDir}}

	blocked := []string{
		"config.json",
		"content/users/admin.json",
		"content/newsletter/subscribers.json",
		"media_secret/leak.png",
		"media/evil.json",
		"media/escape.png",
		"../config.json",
		"media/../config.json",
	}
	for _, src := range blocked {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/img.php?src="+src, nil)
		app.handleImgAPI(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("src=%q expected 403, got %d (body=%q)", src, rec.Code, rec.Body.String())
		}
	}

	recOK := httptest.NewRecorder()
	app.handleImgAPI(recOK, httptest.NewRequest(http.MethodGet, "/api/img.php?src=media/ok.png", nil))
	if recOK.Code != http.StatusOK || recOK.Body.String() != "fake-png" {
		t.Fatalf("expected 200 fake-png, got %d %q", recOK.Code, recOK.Body.String())
	}
	if recOK.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff on image response")
	}

	recSVG := httptest.NewRecorder()
	app.handleImgAPI(recSVG, httptest.NewRequest(http.MethodGet, "/api/img.php?src=uploads/vector.svg", nil))
	if recSVG.Code != http.StatusOK {
		t.Fatalf("expected 200 for svg, got %d %q", recSVG.Code, recSVG.Body.String())
	}
	if !strings.Contains(recSVG.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("expected sandbox CSP for svg, got %q", recSVG.Header().Get("Content-Security-Policy"))
	}
	if recSVG.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff for svg")
	}
}
