package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type MediaMetaEntry struct {
	Alt         string `json:"alt,omitempty"`
	Title       string `json:"title,omitempty"`
	Caption     string `json:"caption,omitempty"`
	Description string `json:"description,omitempty"`
	FolderID    string `json:"folder_id,omitempty"`
}

type MediaItem struct {
	Name        string `json:"name"`
	RelPath     string `json:"rel"`
	URL         string `json:"url"`
	Type        string `json:"type"`
	Ext         string `json:"ext"`
	Size        int64  `json:"size"`
	SizeKB      string `json:"size_kb"`
	ModTime     string `json:"date"`
	ModUnix     int64  `json:"-"`
	UsageCount  int    `json:"usage_count"`
	Alt         string `json:"alt"`
	Title       string `json:"title"`
	Caption     string `json:"caption"`
	Description string `json:"description"`
	FolderID    string `json:"folder_id"`
	MetaJSON    string `json:"-"`
}

var reSVGScript = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>|on\w+\s*=`)

func sanitizeSVG(b []byte) []byte {
	return reSVGScript.ReplaceAll(b, []byte(""))
}

func mediaTypeFromExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".svg":
		return "image"
	case ".mp3", ".ogg", ".oga", ".wav", ".m4a", ".weba", ".flac", ".aac":
		return "audio"
	case ".mp4", ".m4v", ".webm", ".ogv", ".mov", ".avi":
		return "video"
	default:
		return ""
	}
}

func (app *App) loadMediaMeta() map[string]MediaMetaEntry {
	out := map[string]MediaMetaEntry{}
	p := filepath.Join(app.svcCfg.DataDir, "content", "media_meta.json")
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (app *App) saveMediaMeta(m map[string]MediaMetaEntry) error {
	dir := filepath.Join(app.svcCfg.DataDir, "content")
	_ = os.MkdirAll(dir, 0o755)
	b, err := json.MarshalIndent(m, "", "    ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "media_meta.json"), b, 0o644)
}

func (app *App) scanMediaUsages() map[string]int {
	usages := map[string]int{}
	for _, ct := range []string{"articles", "pages"} {
		items, _, _ := app.store.List(ct, false, 1, 9999)
		for _, it := range items {
			hay := it.Content + " " + it.FeaturedImage
			if it.PodcastMeta != nil {
				hay += " " + it.PodcastMeta.AudioURL
			}
			// Simple check against /media/ or /uploads/ references
			for _, sub := range []string{"/media/", "/uploads/"} {
				idx := 0
				for {
					pos := strings.Index(hay[idx:], sub)
					if pos < 0 {
						break
					}
					start := idx + pos
					end := start
					for end < len(hay) && !strings.ContainsRune(" \t\r\n\"'()<>", rune(hay[end])) {
						end++
					}
					ref := hay[start:end]
					usages[ref]++
					idx = end
				}
			}
		}
	}
	return usages
}

func (app *App) listAllMedia() ([]MediaItem, int64) {
	metaMap := app.loadMediaMeta()
	usages := app.scanMediaUsages()
	var items []MediaItem
	var totalBytes int64

	for _, sub := range []string{"media", "uploads"} {
		root := filepath.Join(app.svcCfg.DataDir, sub)
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(info.Name()))
			mt := mediaTypeFromExt(ext)
			if mt == "" {
				return nil
			}
			rel, _ := filepath.Rel(app.svcCfg.DataDir, path)
			relSlash := filepath.ToSlash(rel)
			urlPath := "/" + relSlash
			m := metaMap[relSlash]
			if m == (MediaMetaEntry{}) {
				m = metaMap[urlPath]
			}
			totalBytes += info.Size()
			it := MediaItem{
				Name:        info.Name(),
				RelPath:     relSlash,
				URL:         urlPath,
				Type:        mt,
				Ext:         strings.ToUpper(strings.TrimPrefix(ext, ".")),
				Size:        info.Size(),
				SizeKB:      fmt.Sprintf("%.1f KB", float64(info.Size())/1024.0),
				ModTime:     info.ModTime().Format("02/01/2006 15:04"),
				ModUnix:     info.ModTime().Unix(),
				UsageCount:  usages[urlPath],
				Alt:         m.Alt,
				Title:       m.Title,
				Caption:     m.Caption,
				Description: m.Description,
				FolderID:    m.FolderID,
			}
			b, _ := json.Marshal(it)
			it.MetaJSON = string(b)
			items = append(items, it)
			return nil
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ModUnix > items[j].ModUnix })
	return items, totalBytes
}

func (app *App) handleMediaUploadFile(r *http.Request, fieldName string) (string, string, int64, error) {
	f, hdr, err := r.FormFile(fieldName)
	if err != nil {
		return "", "", 0, err
	}
	defer f.Close()
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	mt := mediaTypeFromExt(ext)
	if mt == "" {
		return "", "", 0, fmt.Errorf("tipo de archivo no permitido")
	}
	var maxBytes int64 = 10 << 20
	if mt == "audio" {
		maxBytes = 200 << 20
	} else if mt == "video" {
		maxBytes = 2048 << 20
	}
	if hdr.Size > maxBytes {
		return "", "", 0, fmt.Errorf("archivo demasiado grande")
	}
	ym := time.Now().Format("2006/01")
	dstDir := filepath.Join(app.svcCfg.DataDir, "media", ym)
	_ = os.MkdirAll(dstDir, 0o755)
	clean := slugFromTitle(strings.TrimSuffix(filepath.Base(hdr.Filename), ext))
	if clean == "" {
		clean = "file"
	}
	fname := fmt.Sprintf("%s-%d%s", clean, time.Now().Unix()%100000, ext)
	dst := filepath.Join(dstDir, fname)

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return "", "", 0, err
	}
	if ext == ".svg" {
		data = sanitizeSVG(data)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return "", "", 0, err
	}
	rel := filepath.ToSlash(filepath.Join("media", ym, fname))
	return "/" + rel, rel, int64(len(data)), nil
}

func (app *App) handleAdminMedia(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method == http.MethodPost {
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/form-data") {
			_ = r.ParseMultipartForm(256 << 20)
		} else {
			_ = r.ParseForm()
		}
		if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/media.php?err=csrf", http.StatusSeeOther)
			return
		}
		act := r.FormValue("action")
		switch act {
		case "delete":
			rel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(r.FormValue("rel"))), "/")
			if rel != "" && (strings.HasPrefix(rel, "media/") || strings.HasPrefix(rel, "uploads/")) {
				src := filepath.Join(app.svcCfg.DataDir, rel)
				trashDir := filepath.Join(app.svcCfg.DataDir, "content", "trash", "media")
				_ = os.MkdirAll(trashDir, 0o755)
				dstName := fmt.Sprintf("%d_%s", time.Now().Unix(), filepath.Base(rel))
				_ = os.Rename(src, filepath.Join(trashDir, dstName))
				meta := app.loadMediaMeta()
				delete(meta, rel)
				_ = app.saveMediaMeta(meta)
			}
			http.Redirect(w, r, "/admin/media.php?msg=deleted", http.StatusSeeOther)
			return

		case "save_meta":
			rel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(r.FormValue("rel"))), "/")
			meta := app.loadMediaMeta()
			entry := MediaMetaEntry{
				Alt:         strings.TrimSpace(r.FormValue("alt")),
				Title:       strings.TrimSpace(r.FormValue("title")),
				Caption:     strings.TrimSpace(r.FormValue("caption")),
				Description: strings.TrimSpace(r.FormValue("description")),
				FolderID:    strings.TrimSpace(r.FormValue("folder_id")),
			}
			newName := strings.TrimSpace(r.FormValue("filename"))
			if newName != "" && newName != filepath.Base(rel) && (strings.HasPrefix(rel, "media/") || strings.HasPrefix(rel, "uploads/")) {
				ext := filepath.Ext(rel)
				cleanNew := slugFromTitle(strings.TrimSuffix(newName, ext)) + ext
				if cleanNew != ext {
					newRel := filepath.ToSlash(filepath.Join(filepath.Dir(rel), cleanNew))
					if os.Rename(filepath.Join(app.svcCfg.DataDir, rel), filepath.Join(app.svcCfg.DataDir, newRel)) == nil {
						delete(meta, rel)
						rel = newRel
					}
				}
			}
			meta[rel] = entry
			_ = app.saveMediaMeta(meta)
			if r.FormValue("ajax") == "1" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
				return
			}
			http.Redirect(w, r, "/admin/media.php?msg=saved", http.StatusSeeOther)
			return

		default:
			field := "upload"
			if _, _, err := r.FormFile("file"); err == nil {
				field = "file"
			}
			if _, rel, _, err := app.handleMediaUploadFile(r, field); err == nil {
				alt := strings.TrimSpace(r.FormValue("upload_alt"))
				folder := strings.TrimSpace(r.FormValue("upload_folder"))
				if alt != "" || folder != "" {
					meta := app.loadMediaMeta()
					meta[rel] = MediaMetaEntry{Alt: alt, FolderID: folder}
					_ = app.saveMediaMeta(meta)
				}
				http.Redirect(w, r, "/admin/media.php?msg=uploaded", http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, "/admin/media.php?err=upload", http.StatusSeeOther)
			return
		}
	}

	all, totalBytes := app.listAllMedia()
	typeFilter := r.URL.Query().Get("type")
	if typeFilter == "" {
		typeFilter = "all"
	}
	folderFilter := r.URL.Query().Get("folder")

	counts := map[string]int{"all": len(all), "image": 0, "audio": 0, "video": 0, "used": 0, "unused": 0}
	var visible []MediaItem
	for _, m := range all {
		counts[m.Type]++
		if m.UsageCount > 0 {
			counts["used"]++
		} else {
			counts["unused"]++
		}
		if folderFilter == "__none__" && m.FolderID != "" {
			continue
		} else if folderFilter != "" && folderFilter != "__none__" && m.FolderID != folderFilter {
			continue
		}
		switch typeFilter {
		case "image", "audio", "video":
			if m.Type != typeFilter {
				continue
			}
		case "used":
			if m.UsageCount == 0 {
				continue
			}
		case "unused":
			if m.UsageCount > 0 {
				continue
			}
		}
		visible = append(visible, m)
	}

	if r.URL.Query().Get("json") == "1" || r.URL.Query().Get("ajax") == "1" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": visible})
		return
	}

	var folders []map[string]any
	if fb, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "media_folders.json")); err == nil {
		_ = json.Unmarshal(fb, &folders)
	}
	msgSuccess := ""
	switch r.URL.Query().Get("msg") {
	case "uploaded":
		msgSuccess = "Archivo subido correctamente."
	case "deleted":
		msgSuccess = "Archivo movido a la papelera."
	case "saved":
		msgSuccess = "Metadatos actualizados."
	}

	app.renderAdmin(w, "admin_media.html", "media", "Librería de Media", user, map[string]any{
		"Files":         visible,
		"Counts":        counts,
		"TypeFilter":    typeFilter,
		"FolderFilter":  folderFilter,
		"Folders":       folders,
		"TotalMB":       fmt.Sprintf("%.2f", float64(totalBytes)/(1024*1024)),
		"MsgSuccess":    msgSuccess,
		"TopbarActions": template.HTML(`<label for="media-upload-input" class="btn btn-primary" style="cursor:pointer;margin:0">+ Subir</label>`),
	})
}

// ── Trash / Soft Delete / Backups ──

func (app *App) trashContent(contentType, slug string) error {
	clean := filepath.Base(slug)
	src := filepath.Join(app.svcCfg.DataDir, "content", contentType, clean+".json")
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	var m map[string]any
	if json.Unmarshal(b, &m) == nil {
		m["trashed_at"] = time.Now().Format(time.RFC3339)
		if nb, err := json.MarshalIndent(m, "", "    "); err == nil {
			b = nb
		}
	}
	trashDir := filepath.Join(app.svcCfg.DataDir, "content", "trash", contentType)
	_ = os.MkdirAll(trashDir, 0o755)
	if err := os.WriteFile(filepath.Join(trashDir, clean+".json"), b, 0o644); err != nil {
		return err
	}
	return app.store.Delete(contentType, slug)
}

type TrashItem struct {
	Slug      string
	Title     string
	SizeKB    string
	TrashedAt string
}

func (app *App) listTrashItems(tab string) []TrashItem {
	dir := filepath.Join(app.svcCfg.DataDir, "content", "trash", tab)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []TrashItem
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, _ := e.Info()
		size := int64(0)
		mod := ""
		if info != nil {
			size = info.Size()
			mod = info.ModTime().Format("02/01/2006 15:04")
		}
		ti := TrashItem{
			Slug:      strings.TrimSuffix(e.Name(), ".json"),
			Title:     e.Name(),
			SizeKB:    fmt.Sprintf("%.1f KB", float64(size)/1024.0),
			TrashedAt: mod,
		}
		if tab != "media" && strings.HasSuffix(e.Name(), ".json") {
			if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
				var m map[string]any
				if json.Unmarshal(b, &m) == nil {
					if t, _ := m["title"].(string); t != "" {
						ti.Title = t
					}
					if ta, _ := m["trashed_at"].(string); ta != "" {
						if pt, err := time.Parse(time.RFC3339, ta); err == nil {
							ti.TrashedAt = pt.Format("02/01/2006 15:04")
						}
					}
				}
			}
		} else {
			ti.Slug = e.Name()
		}
		out = append(out, ti)
	}
	return out
}

func (app *App) handleAdminTrash(w http.ResponseWriter, r *http.Request, user string) {
	tab := r.URL.Query().Get("tab")
	if tab != "pages" && tab != "media" && tab != "backups" {
		tab = "articles"
	}

	act := r.URL.Query().Get("action")
	slug := filepath.Base(r.URL.Query().Get("slug"))
	if act != "" && tab != "backups" {
		trashDir := filepath.Join(app.svcCfg.DataDir, "content", "trash", tab)
		switch act {
		case "restore":
			if tab == "media" {
				src := filepath.Join(trashDir, slug)
				ym := time.Now().Format("2006/01")
				dstDir := filepath.Join(app.svcCfg.DataDir, "media", ym)
				_ = os.MkdirAll(dstDir, 0o755)
				_ = os.Rename(src, filepath.Join(dstDir, slug))
			} else {
				src := filepath.Join(trashDir, slug+".json")
				dstDir := filepath.Join(app.svcCfg.DataDir, "content", tab)
				_ = os.MkdirAll(dstDir, 0o755)
				_ = os.Rename(src, filepath.Join(dstDir, slug+".json"))
				app.store.Invalidate(tab)
			}
			http.Redirect(w, r, "/admin/trash.php?tab="+tab+"&msg=restored", http.StatusSeeOther)
			return
		case "purge":
			fname := slug
			if tab != "media" {
				fname += ".json"
			}
			_ = os.Remove(filepath.Join(trashDir, fname))
			http.Redirect(w, r, "/admin/trash.php?tab="+tab+"&msg=purged", http.StatusSeeOther)
			return
		case "empty":
			if entries, err := os.ReadDir(trashDir); err == nil {
				for _, e := range entries {
					if !e.IsDir() {
						_ = os.Remove(filepath.Join(trashDir, e.Name()))
					}
				}
			}
			http.Redirect(w, r, "/admin/trash.php?tab="+tab+"&msg=emptied", http.StatusSeeOther)
			return
		}
	}

	artItems := app.listTrashItems("articles")
	pageItems := app.listTrashItems("pages")
	mediaItems := app.listTrashItems("media")

	var backups []string
	backupDir := filepath.Join(app.svcCfg.DataDir, "cache", "content_backups", "articles")
	if entries, err := os.ReadDir(backupDir); err == nil {
		for i := len(entries) - 1; i >= 0 && len(backups) < 40; i-- {
			if !entries[i].IsDir() {
				backups = append(backups, entries[i].Name())
			}
		}
	}

	activeItems := artItems
	if tab == "pages" {
		activeItems = pageItems
	} else if tab == "media" {
		activeItems = mediaItems
	}

	msgSuccess := ""
	switch r.URL.Query().Get("msg") {
	case "restored":
		msgSuccess = "Elemento restaurado correctamente."
	case "purged":
		msgSuccess = "Elemento eliminado permanentemente."
	case "emptied":
		msgSuccess = "Papelera vaciada correctamente."
	}

	var topActions template.HTML
	if tab != "backups" && len(activeItems) > 0 {
		topActions = template.HTML(`<a href="/admin/trash.php?tab=` + tab + `&action=empty&csrf=` + app.auth.GenerateCSRF(user) + `" class="btn btn-danger btn-sm" onclick="return confirm('¿Vaciar permanentemente esta pestaña de la papelera?')">Vaciar papelera</a>`)
	}

	app.renderAdmin(w, "admin_trash.html", "trash", "Papelera", user, map[string]any{
		"Tab":           tab,
		"Items":         activeItems,
		"ArtCount":      len(artItems),
		"PageCount":     len(pageItems),
		"MediaCount":    len(mediaItems),
		"BackupCount":   len(backups),
		"Backups":       backups,
		"MsgSuccess":    msgSuccess,
		"TopbarActions": topActions,
	})
}

// ── Export (ZIP UI + Download) ──

func (app *App) handleAdminExport(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/export.php?err=csrf", http.StatusSeeOther)
			return
		}
		includeMedia := r.FormValue("include_media") == "1"
		fname := fmt.Sprintf("kutblog-export-%s.zip", time.Now().Format("20060102-150405"))
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment; filename=\""+fname+"\"")

		zw := zip.NewWriter(w)
		defer zw.Close()

		addDirToZip := func(diskDir, zipPrefix string) {
			_ = filepath.Walk(diskDir, func(path string, info os.FileInfo, err error) error {
				if err != nil || info.IsDir() {
					return nil
				}
				rel, _ := filepath.Rel(diskDir, path)
				zf, err := zw.Create(filepath.ToSlash(filepath.Join(zipPrefix, rel)))
				if err != nil {
					return nil
				}
				f, err := os.Open(path)
				if err != nil {
					return nil
				}
				defer f.Close()
				_, _ = io.Copy(zf, f)
				return nil
			})
		}

		addDirToZip(filepath.Join(app.svcCfg.DataDir, "content", "articles"), "content/articles")
		addDirToZip(filepath.Join(app.svcCfg.DataDir, "content", "pages"), "content/pages")

		// config_export.json without admin_pass
		cfgBytes, _ := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "config.json"))
		var cfgMap map[string]any
		if json.Unmarshal(cfgBytes, &cfgMap) == nil {
			delete(cfgMap, "admin_pass")
			if cleanCfg, err := json.MarshalIndent(cfgMap, "", "    "); err == nil {
				if zf, err := zw.Create("config_export.json"); err == nil {
					_, _ = zf.Write(cleanCfg)
				}
			}
		}

		if includeMedia {
			addDirToZip(filepath.Join(app.svcCfg.DataDir, "media"), "media")
		}
		return
	}

	_, totalA, _ := app.store.List("articles", false, 1, 9999)
	_, totalP, _ := app.store.List("pages", false, 1, 9999)
	_, totalBytes := app.listAllMedia()

	app.renderAdmin(w, "admin_export.html", "export", "Exportar todo el contenido", user, map[string]any{
		"TotalArticles": totalA,
		"TotalPages":    totalP,
		"MediaMB":       fmt.Sprintf("%.2f", float64(totalBytes)/(1024*1024)),
		"DataDir":       app.svcCfg.DataDir,
		"Year":          strconv.Itoa(time.Now().Year()),
	})
}
