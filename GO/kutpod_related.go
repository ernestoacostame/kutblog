package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type kutpodCfg struct {
	ConnectionMode string `json:"connection_mode"`
	InstanceURL    string `json:"instance_url"`
	LocalDBPath    string `json:"local_db_path"`
	PlayerPosition string `json:"player_position"`
	PlayerTheme    string `json:"player_theme"`
	EnableRelated  *bool  `json:"enable_related"`
}

type kutpodEp struct {
	ID           int64  `json:"id"`
	Slug         string `json:"slug"`
	Title        string `json:"title"`
	Cover        string `json:"cover"`
	DurationSecs int    `json:"duration_secs"`
	NotesMD      string `json:"notes_md"`
	CustomTags   string `json:"custom_tags"`
	PodcastSlug  string `json:"podcast_slug"`
	PodcastTitle string `json:"podcast_title"`
	Category     string `json:"category"`
	PublishedAt  string `json:"published_at"`
}

var (
	kpCacheMu   sync.Mutex
	kpCacheEps  []kutpodEp
	kpCacheAt   time.Time
	kpCacheKey  string
	kpHTTPClient = &http.Client{Timeout: 3 * time.Second}
)

func (app *App) loadKutpodConfig() kutpodCfg {
	cfg := kutpodCfg{
		ConnectionMode: "local",
		InstanceURL:    "https://www.tupodcast.com",
		PlayerPosition: "top",
		PlayerTheme:    "auto",
	}
	b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "kutpod_config.json"))
	if err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.InstanceURL == "" {
		cfg.InstanceURL = "https://www.tupodcast.com"
	}
	if cfg.PlayerPosition == "" {
		cfg.PlayerPosition = "top"
	}
	if cfg.PlayerTheme == "" {
		cfg.PlayerTheme = "auto"
	}
	return cfg
}

func (app *App) fetchKutpodEpisodes(cfg kutpodCfg) []kutpodEp {
	cacheKey := cfg.LocalDBPath + "|" + cfg.InstanceURL
	kpCacheMu.Lock()
	if kpCacheKey == cacheKey && time.Since(kpCacheAt) < 5*time.Minute && len(kpCacheEps) > 0 {
		out := kpCacheEps
		kpCacheMu.Unlock()
		return out
	}
	kpCacheMu.Unlock()

	var eps []kutpodEp
	if cfg.LocalDBPath != "" {
		if _, err := os.Stat(cfg.LocalDBPath); err == nil {
			dsn := cfg.LocalDBPath + "?mode=ro&_busy_timeout=2000"
			if db, err := sql.Open("sqlite", dsn); err == nil {
				defer db.Close()
				rows, qerr := db.Query(`
					SELECT e.id, e.slug, e.title, COALESCE(NULLIF(e.cover,''), p.cover, ''), COALESCE(e.duration_secs,0),
					       COALESCE(e.notes_md,''), COALESCE(e.custom_tags,'') || ',' || COALESCE(p.custom_tags,''),
					       p.slug, p.title, COALESCE(p.category,'') || ' ' || COALESCE(p.subcategory,''),
					       COALESCE(e.published_at, e.created_at, '')
					FROM episodes e
					JOIN podcasts p ON p.id = e.podcast_id
					WHERE COALESCE(e.hidden,0) = 0 AND e.status = 'published' AND COALESCE(p.hidden,0) = 0
					ORDER BY COALESCE(e.published_at, e.created_at) DESC
					LIMIT 100`)
				if qerr == nil {
					for rows.Next() {
						var ep kutpodEp
						if rows.Scan(&ep.ID, &ep.Slug, &ep.Title, &ep.Cover, &ep.DurationSecs, &ep.NotesMD, &ep.CustomTags, &ep.PodcastSlug, &ep.PodcastTitle, &ep.Category, &ep.PublishedAt) == nil {
							eps = append(eps, ep)
						}
					}
					_ = rows.Close()
				}
			}
		}
	}

	if len(eps) == 0 && cfg.InstanceURL != "" {
		base := strings.TrimRight(cfg.InstanceURL, "/")
		for _, u := range []string{base + "/api/episodes", base + "/episodes?json=1"} {
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			req.Header.Set("Accept", "application/json")
			resp, err := kpHTTPClient.Do(req)
			if err == nil && resp.StatusCode == 200 {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
				_ = resp.Body.Close()
				var payload struct {
					Items []kutpodEp `json:"items"`
				}
				if json.Unmarshal(body, &payload) == nil && len(payload.Items) > 0 {
					eps = payload.Items
					break
				}
			} else if resp != nil {
				_ = resp.Body.Close()
			}
		}
	}

	if len(eps) > 0 {
		kpCacheMu.Lock()
		kpCacheEps = eps
		kpCacheAt = time.Now()
		kpCacheKey = cacheKey
		kpCacheMu.Unlock()
	}
	return eps
}

func (app *App) renderKutpodRelatedBox(post *ContentItem, cfg kutpodCfg) string {
	// Default enable_related = true unless explicitly false
	if cfg.EnableRelated != nil && !*cfg.EnableRelated {
		return ""
	}
	eps := app.fetchKutpodEpisodes(cfg)
	if len(eps) == 0 {
		return ""
	}

	postTags := make([]string, 0, len(post.Tags))
	for _, t := range post.Tags {
		if s := strings.ToLower(strings.TrimSpace(t)); s != "" {
			postTags = append(postTags, s)
		}
	}
	postCats := make([]string, 0, len(post.Categories))
	for _, c := range post.Categories {
		if s := strings.ToLower(strings.TrimSpace(c)); s != "" {
			postCats = append(postCats, s)
		}
	}
	var titleWords []string
	for _, w := range strings.Fields(strings.ToLower(post.Title)) {
		w = strings.Trim(w, ".,:;!?\"'()[]")
		if len(w) >= 4 {
			titleWords = append(titleWords, w)
		}
	}

	type scoredEp struct {
		ep    kutpodEp
		score int
	}
	var scored []scoredEp
	for _, ep := range eps {
		epTitle := strings.ToLower(ep.Title)
		epNotes := strings.ToLower(ep.NotesMD)
		epCat := strings.ToLower(ep.Category)
		pTitle := strings.ToLower(ep.PodcastTitle)
		epTags := map[string]bool{}
		for _, t := range strings.Split(strings.ToLower(ep.CustomTags), ",") {
			if st := strings.TrimSpace(t); st != "" {
				epTags[st] = true
			}
		}
		sc := 0
		for _, tag := range postTags {
			if epTags[tag] {
				sc += 15
			}
			if strings.Contains(epTitle, tag) {
				sc += 12
			}
			if strings.Contains(pTitle, tag) {
				sc += 8
			}
			if strings.Contains(epCat, tag) {
				sc += 6
			}
			if strings.Contains(epNotes, tag) {
				sc += 4
			}
		}
		for _, cat := range postCats {
			if strings.Contains(epCat, cat) {
				sc += 10
			}
			if strings.Contains(pTitle, cat) || epTags[cat] {
				sc += 8
			}
			if strings.Contains(epTitle, cat) {
				sc += 6
			}
		}
		for _, kw := range titleWords {
			if strings.Contains(epTitle, kw) {
				sc += 5
			}
		}
		if sc > 0 {
			scored = append(scored, scoredEp{ep: ep, score: sc})
		}
	}
	if len(scored) == 0 {
		return ""
	}
	sort.SliceStable(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})
	if len(scored) > 4 {
		scored = scored[:4]
	}

	instanceURL := strings.TrimRight(cfg.InstanceURL, "/")
	main := scored[0].ep
	embedSrc := fmt.Sprintf("%s/embed/@%s/%s?theme=%s",
		instanceURL, url.PathEscape(main.PodcastSlug), url.PathEscape(main.Slug), url.QueryEscape(cfg.PlayerTheme))
	listenURL := fmt.Sprintf("%s/@%s/%s", instanceURL, url.PathEscape(main.PodcastSlug), url.PathEscape(main.Slug))

	var sb strings.Builder
	sb.WriteString(`<section class="kutpod-related-box" style="margin:2rem 0;padding:1.25rem;border-radius:14px;border:1px solid var(--border,rgba(148,163,184,0.22));background:var(--surface,rgba(15,23,42,0.45))">`)
	sb.WriteString(`<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:0.85rem;gap:8px;flex-wrap:wrap">`)
	sb.WriteString(`<strong style="font-size:0.95rem">🎙️ Episodio relacionado en KutPod</strong>`)
	sb.WriteString(`<a id="kp-rel-link" href="` + html.EscapeString(listenURL) + `" target="_blank" rel="noopener noreferrer" style="font-size:0.85rem;color:var(--accent,#ff5f7e);text-decoration:none">Escuchar en KutPod ↗</a>`)
	sb.WriteString(`</div>`)
	sb.WriteString(`<iframe id="kp-rel-iframe" src="` + html.EscapeString(embedSrc) + `" style="width:100%;height:175px;min-height:175px;border:none;border-radius:12px" allow="encrypted-media; fullscreen" loading="lazy"></iframe>`)

	if len(scored) > 1 {
		sb.WriteString(`<div style="margin-top:0.9rem;padding-top:0.8rem;border-top:1px solid var(--border,rgba(148,163,184,0.18))">`)
		sb.WriteString(`<div style="font-size:0.8rem;opacity:0.75;margin-bottom:0.45rem">Más episodios recomendados</div>`)
		for _, item := range scored[1:] {
			ep := item.ep
			u := fmt.Sprintf("%s/@%s/%s", instanceURL, url.PathEscape(ep.PodcastSlug), url.PathEscape(ep.Slug))
			eSrc := fmt.Sprintf("%s/embed/@%s/%s?theme=%s&autoplay=1", instanceURL, url.PathEscape(ep.PodcastSlug), url.PathEscape(ep.Slug), url.QueryEscape(cfg.PlayerTheme))
			sb.WriteString(`<div style="display:flex;justify-content:space-between;align-items:center;gap:10px;padding:6px 0;font-size:0.88rem">`)
			sb.WriteString(`<div style="display:flex;align-items:center;gap:10px;min-width:0">`)
			sb.WriteString(`<button type="button" data-embed="` + html.EscapeString(eSrc) + `" data-link="` + html.EscapeString(u) + `" onclick="var f=document.getElementById('kp-rel-iframe'),l=document.getElementById('kp-rel-link');if(f)f.src=this.dataset.embed;if(l)l.href=this.dataset.link;" style="width:28px;height:28px;border-radius:50%;border:1px solid var(--border,rgba(148,163,184,0.3));background:var(--accent,#ff5f7e);color:#fff;cursor:pointer;display:grid;place-items:center;flex-shrink:0;font-size:11px" title="Reproducir aquí">▶</button>`)
			sb.WriteString(`<a href="` + html.EscapeString(u) + `" target="_blank" rel="noopener noreferrer" style="color:inherit;text-decoration:none;font-weight:500;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">` + html.EscapeString(ep.Title) + `</a>`)
			sb.WriteString(`</div>`)
			sb.WriteString(`<span style="opacity:0.65;font-size:0.78rem;white-space:nowrap">` + html.EscapeString(ep.PodcastTitle) + `</span>`)
			sb.WriteString(`</div>`)
		}
		sb.WriteString(`</div>`)
	}
	sb.WriteString(`</section>`)
	return sb.String()
}
