package main

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var reMastodonStatusURL = regexp.MustCompile(`^(https://[^/]+)/@[^/]+/(\d+)$`)

// ── Public API: /api/mastodon(.php) ───────────────────────────────────────────

var reLocalAPNotePath = regexp.MustCompile(`^/users/[^/]+/notes/([^/]+)$`)

func (app *App) handleMastodonAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	postURL := strings.TrimSpace(r.URL.Query().Get("url"))
	u, err := url.Parse(postURL)
	if postURL == "" || err != nil || u.Scheme == "" || u.Host == "" {
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "Invalid URL"})
		return
	}

	// Intercept local ActivityPub Note URLs when native fediverse plugin is active
	if mLocal := reLocalAPNotePath.FindStringSubmatch(u.Path); len(mLocal) == 2 && app.blogCfg.HasPlugin("fediverse") {
		base := strings.TrimRight(app.blogCfg.BaseURL, "/")
		baseParsed, _ := url.Parse(base)
		if (baseParsed != nil && strings.EqualFold(u.Host, baseParsed.Host)) || strings.EqualFold(u.Host, r.Host) {
			slug := mLocal[1]
			if base == "" {
				base = u.Scheme + "://" + u.Host
			}
			comments, favs, reblogs := app.apGetCommentsAndStats(base, app.apBlogHandle(), slug)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":           postURL,
				"favourites":    favs,
				"reblogs":       reblogs,
				"replies_count": len(comments),
				"comments":      comments,
			})
			return
		}
	}

	m := reMastodonStatusURL.FindStringSubmatch(postURL)
	if len(m) < 3 {
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "Not a valid Mastodon status URL", "url": postURL})
		return
	}
	instance := m[1]
	statusID := m[2]

	sum := md5.Sum([]byte(postURL))
	cacheDir := filepath.Join(app.svcCfg.DataDir, "cache")
	_ = os.MkdirAll(cacheDir, 0o755)
	cacheFile := filepath.Join(cacheDir, "mastodon_"+hex.EncodeToString(sum[:])+".json")
	if info, err := os.Stat(cacheFile); err == nil && time.Since(info.ModTime()) < 180*time.Second {
		if b, err := os.ReadFile(cacheFile); err == nil {
			_, _ = w.Write(b)
			return
		}
	}

	client := &http.Client{Timeout: 8 * time.Second}
	fetchJSON := func(endpoint string, dst any) bool {
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		if err != nil {
			return false
		}
		req.Header.Set("User-Agent", "KutBlog/1.0")
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return false
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dst) == nil
	}

	var statusData map[string]any
	if !fetchJSON(instance+"/api/v1/statuses/"+statusID, &statusData) {
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "Could not reach " + instance})
		return
	}
	var contextData struct {
		Descendants []map[string]any `json:"descendants"`
	}
	_ = fetchJSON(instance+"/api/v1/statuses/"+statusID+"/context", &contextData)

	comments := make([]map[string]any, 0, len(contextData.Descendants))
	for _, rep := range contextData.Descendants {
		if rep["reblog"] != nil {
			continue
		}
		acct, _ := rep["account"].(map[string]any)
		comments = append(comments, map[string]any{
			"id":           rep["id"],
			"url":          rep["url"],
			"content":      rep["content"],
			"created_at":   rep["created_at"],
			"author_name":  acct["display_name"],
			"author_acct":  acct["acct"],
			"author_url":   acct["url"],
			"avatar":       acct["avatar"],
			"favourites":   rep["favourites_count"],
			"reblogs":      rep["reblogs_count"],
			"in_reply_to":  rep["in_reply_to_id"],
		})
	}

	res := map[string]any{
		"url":           postURL,
		"favourites":    statusData["favourites_count"],
		"reblogs":       statusData["reblogs_count"],
		"replies_count": statusData["replies_count"],
		"comments":      comments,
	}
	out, _ := json.Marshal(res)
	_ = os.WriteFile(cacheFile, out, 0o644)
	_, _ = w.Write(out)
}

// ── Public API: /api/img(.php) ────────────────────────────────────────────────

var allowedImgExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".gif":  true,
	".webp": true,
	".avif": true,
	".svg":  true,
}

func isWithinDir(realPath, realDir string) bool {
	if realPath == "" || realDir == "" {
		return false
	}
	cleanDir := filepath.Clean(realDir)
	sep := string(os.PathSeparator)
	if !strings.HasSuffix(cleanDir, sep) {
		cleanDir += sep
	}
	return strings.HasPrefix(filepath.Clean(realPath), cleanDir)
}

func (app *App) resolveSafeImgPath(src string) (string, bool) {
	if strings.ContainsRune(src, '\x00') || strings.Contains(src, "\\") {
		return "", false
	}
	clean := filepath.Clean(strings.TrimLeft(src, "/"))
	if clean == "." || clean == "" || strings.HasPrefix(clean, "..") || strings.Contains(clean, string(os.PathSeparator)+"..") {
		return "", false
	}

	mediaDir := filepath.Join(app.svcCfg.DataDir, "media")
	uploadsDir := filepath.Join(app.svcCfg.DataDir, "uploads")
	realMedia, errM := filepath.EvalSymlinks(mediaDir)
	if errM != nil {
		realMedia = ""
	}
	realUploads, errU := filepath.EvalSymlinks(uploadsDir)
	if errU != nil {
		realUploads = ""
	}
	if realMedia == "" && realUploads == "" {
		return "", false
	}

	candidates := []string{
		filepath.Join(app.svcCfg.DataDir, clean),
		filepath.Join(mediaDir, clean),
		filepath.Join(uploadsDir, clean),
	}
	for _, cand := range candidates {
		realPath, err := filepath.EvalSymlinks(cand)
		if err != nil {
			continue
		}
		if !isWithinDir(realPath, realMedia) && !isWithinDir(realPath, realUploads) {
			continue
		}
		info, err := os.Stat(realPath)
		if err != nil || info.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(realPath))
		if !allowedImgExts[ext] {
			continue
		}
		return realPath, true
	}
	return "", false
}

func (app *App) handleImgAPI(w http.ResponseWriter, r *http.Request) {
	src := strings.TrimSpace(r.URL.Query().Get("src"))
	if src == "" {
		http.Error(w, `Parámetro "src" requerido.`, http.StatusBadRequest)
		return
	}
	width, _ := strconv.Atoi(r.URL.Query().Get("w"))
	height, _ := strconv.Atoi(r.URL.Query().Get("h"))
	quality, _ := strconv.Atoi(r.URL.Query().Get("q"))
	if quality <= 0 || quality > 100 {
		quality = 82
	}

	fp, ok := app.resolveSafeImgPath(src)
	if !ok {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	w.Header().Set("Cache-Control", "public, max-age=2592000")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ext := strings.ToLower(filepath.Ext(fp))
	if ext == ".svg" {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	if (width <= 0 && height <= 0) || (ext != ".jpg" && ext != ".jpeg" && ext != ".png") {
		http.ServeFile(w, r, fp)
		return
	}

	f, err := os.Open(fp)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	img, format, err := image.Decode(f)
	if err != nil {
		http.ServeFile(w, r, fp)
		return
	}
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if width <= 0 && height > 0 {
		width = srcW * height / maxInt(1, srcH)
	} else if height <= 0 && width > 0 {
		height = srcH * width / maxInt(1, srcW)
	}
	if width <= 0 || height <= 0 || (width >= srcW && height >= srcH) {
		http.ServeFile(w, r, fp)
		return
	}

	// Nearest-neighbor resize using stdlib only
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		sy := b.Min.Y + y*srcH/height
		for x := 0; x < width; x++ {
			sx := b.Min.X + x*srcW/width
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	if format == "png" {
		w.Header().Set("Content-Type", "image/png")
		_ = png.Encode(w, dst)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_ = jpeg.Encode(w, dst, &jpeg.Options{Quality: quality})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ── Admin/Update JSON API: /api/update(.php) ──────────────────────────────────

func (app *App) handleUpdateAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	user := app.auth.CurrentUser(r)
	if user == "" {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "Acceso denegado. Debes iniciar sesión como administrador."})
		return
	}
	action := r.FormValue("action")
	if action == "" {
		action = r.URL.Query().Get("action")
	}
	if action != "check" {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Método no permitido. Se requiere POST."})
			return
		}
		if !app.auth.VerifyCSRF(user, r.FormValue("csrf")) {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Error de verificación CSRF."})
			return
		}
	}
	switch action {
	case "save_token":
		_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{
			"update_github_token": strings.TrimSpace(r.FormValue("token")),
		})
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
	default:
		repo := "ernestoacostame/kutblog"
		token := ""
		if v, ok := app.blogCfg.raw["update_github_token"].(string); ok {
			token = v
		}
		info, err := app.fetchLatestRelease(repo, token)
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "current": appVersion})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"current":          appVersion,
			"latest":           info.NewVersion,
			"update_available": info.Available,
			"release_notes":    info.Body,
			"csrf":             app.auth.GenerateCSRF(user),
		})
	}
}

// ── ActivityPub WebFinger: /.well-known/webfinger ─────────────────────────────

func (app *App) handleWebfinger(w http.ResponseWriter, r *http.Request) {
	if !app.blogCfg.HasPlugin("fediverse") {
		http.Error(w, "Fediverso desactivado.", http.StatusNotFound)
		return
	}
	res := strings.TrimSpace(r.URL.Query().Get("resource"))
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	u, _ := url.Parse(base)
	host := u.Host
	if host == "" {
		host = r.Host
	}
	handle := app.apBlogHandle()
	if res != "" {
		if !strings.HasPrefix(res, "acct:") {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		parts := strings.SplitN(strings.TrimPrefix(res, "acct:"), "@", 2)
		if len(parts) < 2 || strings.ToLower(parts[0]) != handle {
			http.Error(w, "Usuario no encontrado.", http.StatusNotFound)
			return
		}
	}
	actorURL := base + "/users/" + handle
	w.Header().Set("Content-Type", "application/jrd+json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"subject": fmt.Sprintf("acct:%s@%s", handle, host),
		"aliases": []string{actorURL},
		"links": []map[string]any{
			{"rel": "self", "type": "application/activity+json", "href": actorURL},
			{"rel": "http://webfinger.net/rel/profile-page", "type": "text/html", "href": base},
		},
	})
}

// ── Plugin Public Routes: /series, /section, /podcasts ────────────────────────

func (app *App) handleSeriesPublic(w http.ResponseWriter, r *http.Request, segs []string) {
	var seriesList []map[string]any
	if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "series.json")); err == nil {
		_ = json.Unmarshal(b, &seriesList)
	}
	all, _, _ := app.store.List("articles", true, 1, 9999)
	if len(segs) >= 2 && segs[1] != "" {
		slug := segs[1]
		title := slug
		for _, s := range seriesList {
			if s["slug"] == slug {
				if nm, ok := s["name"].(string); ok && nm != "" {
					title = nm
				}
			}
		}
		var filtered []*ContentItem
		for _, it := range all {
			if it.SeriesID == slug {
				filtered = append(filtered, it)
			}
		}
		app.render(w, "index.html", map[string]any{
			"Items": filtered, "Total": len(filtered), "Pages": 1, "Page": 1, "Heading": "Serie: " + title,
		})
		return
	}
	app.render(w, "index.html", map[string]any{
		"Items": all, "Total": len(all), "Pages": 1, "Page": 1, "Heading": "Series",
	})
}

func (app *App) handleSectionPublic(w http.ResponseWriter, r *http.Request, segs []string) {
	if len(segs) < 2 || segs[1] == "" {
		w.WriteHeader(http.StatusNotFound)
		app.render(w, "404.html", nil)
		return
	}
	slug := segs[1]
	all, _, _ := app.store.List("articles", true, 1, 9999)
	var filtered []*ContentItem
	for _, it := range all {
		if it.Section == slug {
			filtered = append(filtered, it)
		}
	}
	if len(segs) >= 3 && segs[2] == "rss.xml" {
		app.handleRSS(w, r)
		return
	}
	app.render(w, "index.html", map[string]any{
		"Items": filtered, "Total": len(filtered), "Pages": 1, "Page": 1, "Heading": "Sección: " + slug,
	})
}

func (app *App) handlePodcastsPublic(w http.ResponseWriter, r *http.Request) {
	all, _, _ := app.store.List("articles", true, 1, 9999)
	var episodes []*ContentItem
	for _, it := range all {
		if it.KutpodURL != "" || it.PodcastMeta != nil {
			episodes = append(episodes, it)
		}
	}
	app.render(w, "index.html", map[string]any{
		"Items": episodes, "Total": len(episodes), "Pages": 1, "Page": 1, "Heading": "Podcasts",
	})
}

// ── Admin Preview (/admin/preview.php) ────────────────────────────────────────

func (app *App) handleAdminPreview(w http.ResponseWriter, r *http.Request) {
	ct := r.URL.Query().Get("type")
	if ct != "pages" {
		ct = "articles"
	}
	slug := r.URL.Query().Get("slug")
	var post *ContentItem
	if slug != "" {
		if existing := app.store.Get(ct, slug); existing != nil {
			cp := *existing
			post = &cp
		}
	}
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if post == nil {
			post = &ContentItem{
				Slug:      slug,
				CreatedAt: time.Now().Format(time.RFC3339),
			}
		}
		if t := r.FormValue("title"); t != "" {
			post.Title = t
		}
		if c := r.FormValue("content"); c != "" {
			post.Content = c
			post.RenderedHTML = app.store.renderBody(c)
			plain := strings.TrimSpace(reWhitespace.ReplaceAllString(reHTMLTags.ReplaceAllString(post.RenderedHTML, " "), " "))
			if plain != "" {
				post.WordCount = len(strings.Fields(plain))
			}
		}
		if ex := r.FormValue("excerpt"); ex != "" {
			post.Excerpt = ex
		}
		if st := r.FormValue("status"); st != "" {
			post.Status = st
		}
	}
	if post == nil {
		http.Error(w, "Article not found.", http.StatusNotFound)
		return
	}
	app.render(w, "single.html", map[string]any{
		"Post":      app.withPostExtras(r, post, ct),
		"Type":      ct,
		"IsPreview": true,
		"IsDraft":   post.Status != "published",
	})
}

// ── Fediverse Account (Mastodon API Toot Publish / Delete) ────────────────────

func (app *App) loadFediverseAccountConfig() (instanceURL, accessToken, visibility, accountAcct string, autoPublish bool) {
	visibility = "public"
	faFile := filepath.Join(app.svcCfg.DataDir, "content", "fediverse_account.json")
	if b, err := os.ReadFile(faFile); err == nil {
		var m map[string]any
		if json.Unmarshal(b, &m) == nil {
			if v, ok := m["instance_url"].(string); ok {
				instanceURL = strings.TrimRight(strings.TrimSpace(v), "/")
			}
			if v, ok := m["access_token"].(string); ok {
				accessToken = strings.TrimSpace(v)
			}
			if v, ok := m["visibility"].(string); ok && v != "" {
				visibility = v
			}
			if v, ok := m["account_acct"].(string); ok {
				accountAcct = v
			}
			if v, ok := m["auto_publish"].(bool); ok {
				autoPublish = v
			}
		}
	}
	return
}

func (app *App) faUploadFeaturedImage(inst, tok, featImg, altText string) string {
	if featImg == "" {
		return ""
	}
	var imgBytes []byte
	filename := "featured.jpg"
	if strings.HasPrefix(featImg, "http://") || strings.HasPrefix(featImg, "https://") {
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(featImg)
		if err != nil || resp.StatusCode >= 400 {
			return ""
		}
		defer resp.Body.Close()
		imgBytes, _ = io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		if u, err := url.Parse(featImg); err == nil && filepath.Base(u.Path) != "" {
			filename = filepath.Base(u.Path)
		}
	} else {
		rel := strings.TrimPrefix(featImg, "/")
		fp := filepath.Join(app.svcCfg.DataDir, filepath.Clean(rel))
		if !strings.HasPrefix(fp, app.svcCfg.DataDir) {
			return ""
		}
		b, err := os.ReadFile(fp)
		if err != nil {
			return ""
		}
		imgBytes = b
		filename = filepath.Base(fp)
	}
	if len(imgBytes) == 0 {
		return ""
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return ""
	}
	_, _ = fw.Write(imgBytes)
	if altText != "" {
		_ = mw.WriteField("description", altText)
	}
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, inst+"/api/v2/media", &body)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	var res map[string]any
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res) == nil {
		if id, ok := res["id"].(string); ok {
			return id
		}
	}
	return ""
}

func (app *App) faPublishArticle(it *ContentItem, force bool) (string, error) {
	if it == nil || it.Status != "published" {
		return "", fmt.Errorf("el artículo no está publicado")
	}
	if !force && it.MastodonURL != "" {
		return it.MastodonURL, nil
	}
	inst, tok, vis, _, _ := app.loadFediverseAccountConfig()
	if inst == "" || tok == "" {
		return "", fmt.Errorf("fediverse_account sin instance_url o access_token")
	}
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	link := base + "/article/" + url.PathEscape(it.Slug)
	body := strings.TrimSpace(it.Title)
	ex := strings.TrimSpace(it.Excerpt)
	if ex != "" && ex != body {
		body += "\n\n" + ex
	}
	runes := []rune(body)
	if len(runes) > 440 {
		body = strings.TrimSpace(string(runes[:439])) + "…"
	}
	statusText := strings.TrimSpace(body) + "\n\n" + link

	payload := map[string]any{
		"status":     statusText,
		"visibility": vis,
	}
	if it.FeaturedImage != "" {
		if mediaID := app.faUploadFeaturedImage(inst, tok, it.FeaturedImage, it.Title); mediaID != "" {
			payload["media_ids"] = []string{mediaID}
		}
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, inst+"/api/v1/statuses", strings.NewReader(string(b)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var resMap map[string]any
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&resMap)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if u, ok := resMap["url"].(string); ok && u != "" {
			return u, nil
		}
	}
	return "", fmt.Errorf("mastodon HTTP %d: %v", resp.StatusCode, resMap["error"])
}

func (app *App) faDeleteStatus(mastodonURL string) error {
	if mastodonURL == "" {
		return nil
	}
	inst, tok, _, _, _ := app.loadFediverseAccountConfig()
	if inst == "" || tok == "" {
		return fmt.Errorf("fediverse_account sin instance_url o access_token")
	}
	u, err := url.Parse(strings.TrimSpace(mastodonURL))
	if err != nil {
		return err
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segs) == 0 || segs[len(segs)-1] == "" {
		return fmt.Errorf("no se pudo extraer status ID")
	}
	statusID := segs[len(segs)-1]
	req, err := http.NewRequest(http.MethodDelete, inst+"/api/v1/statuses/"+url.PathEscape(statusID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}
