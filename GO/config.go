package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type ServiceConfig struct {
	ListenAddr    string `json:"listen_addr"`
	DataDir       string `json:"data_dir"`
	SessionSecret string `json:"session_secret"`
}

type BlogConfig struct {
	SiteTitle         string   `json:"site_title"`
	Tagline           string   `json:"tagline"`
	BaseURL           string   `json:"base_url"`
	PostsPerPage      int      `json:"posts_per_page"`
	RSSPostsLimit     int      `json:"rss_posts_limit"`
	Theme             string   `json:"theme"`
	ThemeColor        string   `json:"theme_color"`
	AdminScheme       string   `json:"admin_scheme"`
	SiteLogo          string   `json:"site_logo"`
	SiteFavicon       string   `json:"site_favicon"`
	MastodonURL       string   `json:"mastodon_url"`
	MastodonHandle    string   `json:"mastodon_handle"`
	FediverseUsername string   `json:"fediverse_username"`
	ActivePlugins     []string `json:"active_plugins"`
	RememberMeDays    int      `json:"remember_me_days"`
	AdminUser         string   `json:"admin_user"`
	AdminPass         string   `json:"admin_pass"`
	FooterText        string   `json:"footer_text"`
	CustomFooterHTML  string   `json:"custom_footer_html"`
	Language          string   `json:"language"`
	Timezone          string   `json:"timezone"`
	TOCEnabled        bool     `json:"toc_enabled"`
	TOCOpen           bool     `json:"toc_open"`
	TOCMinHeadings    int      `json:"toc_min_headings"`
	mu                sync.RWMutex
	raw               map[string]any
}

func loadServiceConfig(path string) (*ServiceConfig, error) {
	cfg := &ServiceConfig{
		ListenAddr: "127.0.0.1:8092",
		DataDir:    "/var/www/html/comopiensodigo/blog",
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, cfg); err != nil {
		return cfg, err
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8092"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "/var/www/html/comopiensodigo/blog"
	}
	return cfg, nil
}

func loadBlogConfig(dataDir string) *BlogConfig {
	bc := &BlogConfig{
		SiteTitle:      "KutBlog",
		PostsPerPage:   5,
		RSSPostsLimit:  20,
		Theme:          "default",
		ThemeColor:     "#6366f1",
		AdminScheme:    "dark",
		RememberMeDays: 30,
		TOCEnabled:     true,
		TOCOpen:        true,
		TOCMinHeadings: 2,
		raw:            map[string]any{},
	}
	p := filepath.Join(dataDir, "config.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return bc
	}
	_ = json.Unmarshal(b, bc)
	_ = json.Unmarshal(b, &bc.raw)
	bc.normalize()
	return bc
}

func (bc *BlogConfig) normalize() {
	if bc.PostsPerPage <= 0 {
		bc.PostsPerPage = 5
	}
	if bc.RSSPostsLimit <= 0 {
		bc.RSSPostsLimit = bc.PostsPerPage
	}
	if bc.RememberMeDays <= 0 {
		bc.RememberMeDays = 30
	}
	if bc.SiteTitle == "" {
		bc.SiteTitle = "KutBlog"
	}
	if !strings.HasPrefix(bc.ThemeColor, "#") || len(bc.ThemeColor) != 7 {
		bc.ThemeColor = "#6366f1"
	}
	if bc.AdminScheme == "" {
		bc.AdminScheme = "dark"
	}
	if bc.SiteFavicon != "" && !strings.HasPrefix(bc.SiteFavicon, "http://") && !strings.HasPrefix(bc.SiteFavicon, "https://") && !strings.HasPrefix(bc.SiteFavicon, "/") {
		if !strings.Contains(bc.SiteFavicon, "/") {
			bc.SiteFavicon = "/media/favicon/" + bc.SiteFavicon
		} else {
			bc.SiteFavicon = "/" + bc.SiteFavicon
		}
	}
	if bc.SiteLogo != "" && !strings.HasPrefix(bc.SiteLogo, "http://") && !strings.HasPrefix(bc.SiteLogo, "https://") && !strings.HasPrefix(bc.SiteLogo, "/") {
		bc.SiteLogo = "/" + bc.SiteLogo
	}
}

func (bc *BlogConfig) AccentRGB() string {
	c := strings.TrimPrefix(bc.ThemeColor, "#")
	if len(c) != 6 {
		return "99,102,241"
	}
	r, err1 := strconv.ParseInt(c[0:2], 16, 64)
	g, err2 := strconv.ParseInt(c[2:4], 16, 64)
	b, err3 := strconv.ParseInt(c[4:6], 16, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return "99,102,241"
	}
	return fmt.Sprintf("%d,%d,%d", r, g, b)
}

func (bc *BlogConfig) SchemeVars() string {
	schemes := map[string]string{
		"dark":     "--bg:#09090b;--sidebar:#121215;--surface:#18181b;--surface2:#27272a;--border:#27272a;--border2:#3f3f46;--text:#f4f4f5;--text2:#a1a1aa;--muted:#71717a",
		"midnight": "--bg:#030712;--sidebar:#0b0f19;--surface:#111827;--surface2:#1f2937;--border:#1f2937;--border2:#374151;--text:#f9fafb;--text2:#9ca3af;--muted:#6b7280",
		"slate":    "--bg:#0f172a;--sidebar:#1e293b;--surface:#1e293b;--surface2:#334155;--border:#334155;--border2:#475569;--text:#f8fafc;--text2:#94a3b8;--muted:#64748b",
		"warm":     "--bg:#141210;--sidebar:#1a1714;--surface:#231f1c;--surface2:#2e2925;--border:#38322c;--border2:#4a423a;--text:#f5f2ed;--text2:#b8aea4;--muted:#857b70",
		"light":    "--bg:#fafaf9;--sidebar:#ffffff;--surface:#ffffff;--surface2:#f4f4f5;--border:#e4e4e7;--border2:#d4d4d8;--text:#09090b;--text2:#52525b;--muted:#71717a",
	}
	if v, ok := schemes[bc.AdminScheme]; ok {
		return v
	}
	return schemes["dark"]
}

func (bc *BlogConfig) Save(dataDir string, updates map[string]any) error {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	if bc.raw == nil {
		bc.raw = map[string]any{}
	}
	for k, v := range updates {
		bc.raw[k] = v
	}
	b, err := json.MarshalIndent(bc.raw, "", "    ")
	if err != nil {
		return err
	}
	p := filepath.Join(dataDir, "config.json")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return err
	}
	_ = json.Unmarshal(b, bc)
	bc.normalize()
	return nil
}

func (bc *BlogConfig) HasPlugin(name string) bool {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	for _, p := range bc.ActivePlugins {
		if p == name {
			return true
		}
	}
	return false
}
