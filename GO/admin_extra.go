package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type TaxCount struct {
	Name  string
	Count int
}

type MediaFile struct {
	Name string
	URL  string
	Size int64
}

type ThemeInfo struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Version     string `json:"version"`
	Active      bool   `json:"-"`
}

type PluginInfo struct {
	Slug        string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Author      string `json:"author"`
	Active      bool   `json:"-"`
	HasOptions  bool   `json:"-"`
}

func (app *App) collectTaxonomies() (cats []TaxCount, tags []TaxCount) {
	articles, _, _ := app.store.List("articles", false, 1, 9999)
	catMap := map[string]int{}
	tagMap := map[string]int{}
	for _, a := range articles {
		for _, c := range a.Categories {
			if c != "" {
				catMap[c]++
			}
		}
		for _, t := range a.Tags {
			if t != "" {
				tagMap[t]++
			}
		}
	}
	for k, v := range catMap {
		cats = append(cats, TaxCount{Name: k, Count: v})
	}
	for k, v := range tagMap {
		tags = append(tags, TaxCount{Name: k, Count: v})
	}
	sort.Slice(cats, func(i, j int) bool { return cats[i].Count > cats[j].Count })
	sort.Slice(tags, func(i, j int) bool { return tags[i].Count > tags[j].Count })
	return
}

func (app *App) listMediaFiles() []MediaFile {
	var files []MediaFile
	for _, sub := range []string{"media", "uploads"} {
		root := filepath.Join(app.svcCfg.DataDir, sub)
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(info.Name()))
			switch ext {
			case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".svg", ".mp3", ".mp4":
				rel, _ := filepath.Rel(app.svcCfg.DataDir, path)
				files = append(files, MediaFile{
					Name: info.Name(),
					URL:  "/" + filepath.ToSlash(rel),
					Size: info.Size(),
				})
			}
			return nil
		})
	}
	if len(files) > 120 {
		files = files[:120]
	}
	return files
}

func (app *App) listThemes() []ThemeInfo {
	dir := filepath.Join(app.svcCfg.DataDir, "themes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []ThemeInfo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		ti := ThemeInfo{Slug: e.Name(), Name: e.Name(), Active: e.Name() == app.blogCfg.Theme}
		if b, err := os.ReadFile(filepath.Join(dir, e.Name(), "theme.json")); err == nil {
			_ = json.Unmarshal(b, &ti)
			ti.Slug = e.Name()
			if ti.Name == "" && ti.Label != "" {
				ti.Name = ti.Label
			}
			if ti.Name == "" {
				ti.Name = e.Name()
			}
		}
		out = append(out, ti)
	}
	return out
}

func (app *App) listPlugins() []PluginInfo {
	dir := filepath.Join(app.svcCfg.DataDir, "plugins")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []PluginInfo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pDir := filepath.Join(dir, e.Name())
		_, errOp1 := os.Stat(filepath.Join(pDir, "opciones.php"))
		_, errOp2 := os.Stat(filepath.Join(pDir, "options.php"))
		pi := PluginInfo{
			Slug:       e.Name(),
			Name:       e.Name(),
			Active:     app.blogCfg.HasPlugin(e.Name()),
			HasOptions: errOp1 == nil || errOp2 == nil,
		}
		if b, err := os.ReadFile(filepath.Join(pDir, "plugin.json")); err == nil {
			_ = json.Unmarshal(b, &pi)
			if pi.Slug == "" {
				pi.Slug = e.Name()
			}
			if pi.Name == "" {
				pi.Name = e.Name()
			}
		}
		pi.Active = app.blogCfg.HasPlugin(pi.Slug)
		out = append(out, pi)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (app *App) listUsers() []User {
	dir := filepath.Join(app.svcCfg.DataDir, "content", "users")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []User
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
			var u User
			if json.Unmarshal(b, &u) == nil {
				out = append(out, u)
			}
		}
	}
	return out
}

func (app *App) handleAdminExtra(w http.ResponseWriter, r *http.Request, user string) bool {
	p := r.URL.Path
	switch p {
	case "/admin/taxonomies.php", "/admin/taxonomies":
		app.handleAdminTaxonomies(w, r, user)
		return true

	case "/admin/calendar.php", "/admin/calendar":
		app.handleAdminCalendar(w, r, user)
		return true

	case "/admin/media.php", "/admin/media":
		app.handleAdminMedia(w, r, user)
		return true

	case "/admin/upload_image.php", "/admin/upload_media.php":
		w.Header().Set("Content-Type", "application/json")
		_ = r.ParseMultipartForm(256 << 20)
		field := "upload"
		if _, _, err := r.FormFile("file"); err == nil {
			field = "file"
		} else if _, _, err := r.FormFile("image"); err == nil {
			field = "image"
		}
		urlPath, rel, size, err := app.handleMediaUploadFile(r, field)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "url": urlPath, "filename": filepath.Base(rel), "size": size,
		})
		return true

	case "/admin/newsletter.php", "/admin/newsletter":
		app.handleAdminNewsletter(w, r, user)
		return true

	case "/admin/users.php", "/admin/users":
		app.handleAdminUsers(w, r, user)
		return true

	case "/admin/themes.php", "/admin/themes":
		app.handleAdminThemes(w, r, user)
		return true

	case "/admin/plugins.php", "/admin/plugins":
		subAction := r.URL.Query().Get("action")
		pluginID := r.URL.Query().Get("plugin")
		var msg, errMsg string
		if r.Method == http.MethodPost {
			if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
				_ = r.ParseMultipartForm(64 << 20)
				act := r.FormValue("action")
				if act == "upload_archive" || act == "upload_folder" {
					if err := app.handlePluginUpload(r); err != nil {
						errMsg = err.Error()
					} else {
						msg = "Plugin instalado correctamente."
					}
				} else if cnt, err := app.importWordPressWXR(r); err == nil {
					msg = fmt.Sprintf("Importados %d contenidos desde WordPress XML", cnt)
				}
			} else {
				_ = r.ParseForm()
				act := r.FormValue("action")
				pid := r.FormValue("plugin_id")
				switch act {
				case "activate":
					cur := append([]string(nil), app.blogCfg.ActivePlugins...)
					found := false
					for _, x := range cur {
						if x == pid {
							found = true
						}
					}
					if !found && pid != "" {
						cur = append(cur, pid)
						_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{"active_plugins": cur})
					}
					msg = "Plugin activado."
				case "deactivate":
					var kept []string
					for _, x := range app.blogCfg.ActivePlugins {
						if x != pid {
							kept = append(kept, x)
						}
					}
					if kept == nil {
						kept = []string{}
					}
					_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{"active_plugins": kept})
					msg = "Plugin desactivado."
				case "search_replace":
					cnt, _ := app.runSearchReplace(r.FormValue("find"), r.FormValue("replace"))
					msg = fmt.Sprintf("Actualizados %d artículos/páginas", cnt)
				}
			}
		}
		if subAction == "settings" && pluginID != "" {
			if pluginID == "newsletter" {
				http.Redirect(w, r, "/admin/newsletter.php", http.StatusSeeOther)
				return true
			}
			if r.Method == http.MethodPost && !strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
				_ = r.ParseForm()
				switch pluginID {
				case "fediverse":
					fedForm := r.FormValue("_form")
					dbPath := filepath.Join(app.svcCfg.DataDir, "content", "fediverse.db")
					switch fedForm {
					case "fediverse_block":
						dom := strings.ToLower(strings.TrimSpace(r.FormValue("block_domain")))
						if dom != "" {
							if db, err := sql.Open("sqlite", dbPath); err == nil {
								_, _ = db.Exec(`INSERT OR IGNORE INTO ap_blocks (domain) VALUES (?)`, dom)
								_ = db.Close()
							}
							msg = fmt.Sprintf("Dominio '%s' bloqueado.", dom)
						}
					case "fediverse_unblock":
						dom := r.FormValue("unblock_domain")
						if dom != "" {
							if db, err := sql.Open("sqlite", dbPath); err == nil {
								_, _ = db.Exec(`DELETE FROM ap_blocks WHERE domain = ?`, dom)
								_ = db.Close()
							}
							msg = fmt.Sprintf("Dominio '%s' desbloqueado.", dom)
						}
					case "fediverse_refresh_followers":
						updated := 0
						if db, err := sql.Open("sqlite", dbPath); err == nil {
							var actors []string
							if rows, err := db.Query(`SELECT actor_url FROM ap_followers`); err == nil {
								for rows.Next() {
									var au string
									if rows.Scan(&au) == nil && au != "" {
										actors = append(actors, au)
									}
								}
								_ = rows.Close()
							}
							for _, au := range actors {
								nm, fh, ib, av := app.apFetchActorInfo(au)
								if av != "" || ib != "" {
									_, _ = db.Exec(`UPDATE ap_followers SET name = COALESCE(NULLIF(?, ''), name), handle = COALESCE(NULLIF(?, ''), handle), inbox = COALESCE(NULLIF(?, ''), inbox), avatar = COALESCE(NULLIF(?, ''), avatar) WHERE actor_url = ?`,
										nm, fh, ib, av, au)
									updated++
								}
							}
							_ = db.Close()
						}
						msg = fmt.Sprintf("Perfiles de seguidores actualizados (%d).", updated)
					case "fediverse_reset":
						if db, err := sql.Open("sqlite", dbPath); err == nil {
							_, _ = db.Exec(`DELETE FROM ap_followers`)
							_, _ = db.Exec(`DELETE FROM ap_outbox`)
							_, _ = db.Exec(`DELETE FROM ap_keys`)
							_ = db.Close()
						}
						msg = "Federación reiniciada."
					default:
						_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{
							"fediverse_username":    r.FormValue("fediverse_username"),
							"fediverse_name":        r.FormValue("fediverse_name"),
							"fediverse_bio":         r.FormValue("fediverse_bio"),
							"fediverse_avatar":      r.FormValue("fediverse_avatar"),
							"fediverse_cover":       r.FormValue("fediverse_cover"),
							"mastodon_url":          r.FormValue("admin_mastodon_url"),
							"admin_mastodon_handle": r.FormValue("admin_mastodon_handle"),
						})
						go app.apBroadcastActorUpdate()
						msg = "Ajustes y perfil del Fediverso actualizados."
					}
				case "kutpod":
					kpFile := filepath.Join(app.svcCfg.DataDir, "content", "kutpod_config.json")
					kpCfg := map[string]any{
						"connection_mode":    r.FormValue("connection_mode"),
						"instance_url":       strings.TrimRight(r.FormValue("instance_url"), "/"),
						"local_db_path":      r.FormValue("local_db_path"),
						"webhook_secret":     r.FormValue("webhook_secret"),
						"default_status":     r.FormValue("default_status"),
						"default_category":   r.FormValue("default_category"),
						"categorize_by_show": r.FormValue("categorize_by_show") == "1",
						"auto_update_notes":  r.FormValue("auto_update_notes") == "1",
						"player_position":    r.FormValue("player_position"),
						"player_theme":       r.FormValue("player_theme"),
						"enable_directory":   r.FormValue("enable_directory") == "1",
						"directory_slug":     r.FormValue("directory_slug"),
					}
					if out, err := json.MarshalIndent(kpCfg, "", "    "); err == nil {
						_ = os.WriteFile(kpFile, out, 0o644)
					}
					msg = "Configuración de KutPod guardada correctamente."
				case "umami":
					umFile := filepath.Join(app.svcCfg.DataDir, "content", "umami.json")
					um := map[string]any{
						"enabled":    r.FormValue("enabled") == "1",
						"script_url": strings.TrimSpace(r.FormValue("script_url")),
						"website_id": strings.TrimSpace(r.FormValue("website_id")),
					}
					if out, err := json.MarshalIndent(um, "", "    "); err == nil {
						_ = os.WriteFile(umFile, out, 0o644)
					}
					msg = "Configuración de Umami guardada correctamente."
				case "fediverse-account":
					faFile := filepath.Join(app.svcCfg.DataDir, "content", "fediverse_account.json")
					fa := map[string]any{
						"instance_url": strings.TrimRight(strings.TrimSpace(r.FormValue("instance_url")), "/"),
						"access_token": strings.TrimSpace(r.FormValue("access_token")),
						"visibility":   r.FormValue("visibility"),
						"auto_publish": r.FormValue("auto_publish") == "1",
					}
					if out, err := json.MarshalIndent(fa, "", "    "); err == nil {
						_ = os.WriteFile(faFile, out, 0o644)
					}
					msg = "Cuenta Fediverso guardada."
				case "series":
					serFile := filepath.Join(app.svcCfg.DataDir, "content", "series.json")
					var serList []map[string]any
					if b, err := os.ReadFile(serFile); err == nil {
						_ = json.Unmarshal(b, &serList)
					}
					op := r.FormValue("ser_op")
					if op == "create" {
						nm := strings.TrimSpace(r.FormValue("name"))
						sl := slugFromTitle(nm)
						if nm != "" {
							serList = append(serList, map[string]any{
								"slug": sl, "name": nm, "description": r.FormValue("description"), "posts": []any{},
							})
							msg = "Serie creada correctamente."
						}
					} else if op == "delete" {
						tgt := r.FormValue("target_slug")
						var kept []map[string]any
						for _, s := range serList {
							if s["slug"] != tgt {
								kept = append(kept, s)
							}
						}
						serList = kept
						msg = "Serie eliminada."
					}
					if out, err := json.MarshalIndent(serList, "", "    "); err == nil {
						_ = os.WriteFile(serFile, out, 0o644)
					}
				case "secciones":
					secFile := filepath.Join(app.svcCfg.DataDir, "content", "secciones.json")
					var secList []map[string]any
					if b, err := os.ReadFile(secFile); err == nil {
						_ = json.Unmarshal(b, &secList)
					}
					op := r.FormValue("sec_op")
					if op == "create" {
						nm := strings.TrimSpace(r.FormValue("name"))
						sl := slugFromTitle(r.FormValue("slug"))
						if r.FormValue("slug") == "" {
							sl = slugFromTitle(nm)
						}
						if nm != "" {
							secList = append(secList, map[string]any{
								"slug": sl, "name": nm, "description": r.FormValue("description"), "created_at": time.Now().UTC().Format(time.RFC3339),
							})
							msg = "Sección creada correctamente."
						}
					} else if op == "delete" {
						tgt := r.FormValue("target_slug")
						var kept []map[string]any
						for _, s := range secList {
							if s["slug"] != tgt {
								kept = append(kept, s)
							}
						}
						secList = kept
						msg = "Sección eliminada."
					}
					if out, err := json.MarshalIndent(secList, "", "    "); err == nil {
						_ = os.WriteFile(secFile, out, 0o644)
					}
				case "media-folders":
					mfFile := filepath.Join(app.svcCfg.DataDir, "content", "media_folders.json")
					var mfData struct {
						Folders     []map[string]any  `json:"folders"`
						Assignments map[string]string `json:"assignments"`
					}
					if b, err := os.ReadFile(mfFile); err == nil {
						_ = json.Unmarshal(b, &mfData)
					}
					if nm := strings.TrimSpace(r.FormValue("folder_name")); nm != "" {
						mfData.Folders = append(mfData.Folders, map[string]any{"id": fmt.Sprintf("f_%d", time.Now().Unix()), "name": nm})
						if out, err := json.MarshalIndent(mfData, "", "    "); err == nil {
							_ = os.WriteFile(mfFile, out, 0o644)
						}
						msg = fmt.Sprintf("Carpeta '%s' creada correctamente.", nm)
					}
				case "fediverse-repost":
					frAct := r.FormValue("fr_action")
					if frAct == "run_now" {
						gen, sent, failed := app.frRunDueQueue(10)
						msg = fmt.Sprintf("Cola ejecutada: %d generados, %d enviados, %d fallidos.", gen, sent, failed)
					} else {
						app.frMu.Lock()
						frData := app.frLoadData()
						switch frAct {
						case "add_rule":
							newRule := frSanitizeRuleFromRequest(r, nil)
							if newRule.Enabled {
								app.frGenerateForRule(&frData, &newRule, false, time.Now())
							}
							frData.Rules = append(frData.Rules, newRule)
							_ = app.frSaveData(frData)
							msg = "Regla de republicación añadida."
						case "toggle_rule":
							rid := r.FormValue("rule_id")
							for i := range frData.Rules {
								if frData.Rules[i].ID == rid {
									frData.Rules[i].Enabled = !frData.Rules[i].Enabled
									frData.Rules[i].UpdatedAt = time.Now().Format(time.RFC3339)
									break
								}
							}
							_ = app.frSaveData(frData)
							msg = "Estado de regla actualizado."
						case "generate_rule":
							rid := r.FormValue("rule_id")
							added := 0
							for i := range frData.Rules {
								if frData.Rules[i].ID == rid {
									added = app.frGenerateForRule(&frData, &frData.Rules[i], true, time.Now())
									break
								}
							}
							_ = app.frSaveData(frData)
							msg = fmt.Sprintf("Cola regenerada (%d elementos programados).", added)
						case "delete_rule":
							rid := r.FormValue("rule_id")
							var kept []FRRule
							for _, rl := range frData.Rules {
								if rl.ID != rid {
									kept = append(kept, rl)
								}
							}
							var keptQ []FRQueueItem
							for _, q := range frData.Queue {
								if q.RuleID == rid && q.Status == "pending" {
									continue
								}
								keptQ = append(keptQ, q)
							}
							frData.Rules = kept
							frData.Queue = keptQ
							_ = app.frSaveData(frData)
							msg = "Regla eliminada."
						case "delete_queue_item":
							qid := r.FormValue("queue_id")
							var keptQ []FRQueueItem
							for _, q := range frData.Queue {
								if q.ID != qid {
									keptQ = append(keptQ, q)
								}
							}
							frData.Queue = keptQ
							_ = app.frSaveData(frData)
							msg = "Elemento de cola eliminado."
						}
						app.frMu.Unlock()
					}
				}
			}

			kpCfg := map[string]any{}
			if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "kutpod_config.json")); err == nil {
				_ = json.Unmarshal(b, &kpCfg)
			}
			umCfg := map[string]any{}
			if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "umami.json")); err == nil {
				_ = json.Unmarshal(b, &umCfg)
			}
			faCfg := map[string]any{}
			if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "fediverse_account.json")); err == nil {
				_ = json.Unmarshal(b, &faCfg)
			}
			var serList, secList []map[string]any
			if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "series.json")); err == nil {
				_ = json.Unmarshal(b, &serList)
			}
			if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "secciones.json")); err == nil {
				_ = json.Unmarshal(b, &secList)
			}
			var mfData struct {
				Folders []map[string]any `json:"folders"`
			}
			if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "content", "media_folders.json")); err == nil {
				_ = json.Unmarshal(b, &mfData)
			}
			frData := app.frLoadData()
			frBackend := app.frFediverseBackend()
			var fedFollowers []map[string]string
			var fedBlocks []string
			if pluginID == "fediverse" {
				dbPath := filepath.Join(app.svcCfg.DataDir, "content", "fediverse.db")
				if db, err := sql.Open("sqlite", dbPath); err == nil {
					if rows, err := db.Query(`SELECT COALESCE(name,''), COALESCE(handle,''), COALESCE(actor_url,''), COALESCE(avatar,'') FROM ap_followers ORDER BY followed_at DESC`); err == nil {
						for rows.Next() {
							var nm, h, au, av string
							if rows.Scan(&nm, &h, &au, &av) == nil {
								initSrc := strings.TrimSpace(nm)
								if initSrc == "" {
									initSrc = strings.TrimPrefix(strings.TrimSpace(h), "@")
								}
								initial := "?"
								for _, r := range initSrc {
									initial = strings.ToUpper(string(r))
									break
								}
								fedFollowers = append(fedFollowers, map[string]string{"name": nm, "handle": h, "actor_url": au, "avatar": av, "initial": initial})
							}
						}
						_ = rows.Close()
					}
					if rows, err := db.Query(`SELECT domain FROM ap_blocks ORDER BY created_at DESC`); err == nil {
						for rows.Next() {
							var d string
							if rows.Scan(&d) == nil {
								fedBlocks = append(fedBlocks, d)
							}
						}
						_ = rows.Close()
					}
					_ = db.Close()
				}
			}
			fedUser := app.blogCfg.FediverseUsername
			if fedUser == "" {
				fedUser = "blog"
			}
			fedDomain := r.Host
			if u, err := url.Parse(app.blogCfg.BaseURL); err == nil && u.Host != "" {
				fedDomain = u.Host
			}
			kpDBFound := false
			if p, ok := kpCfg["local_db_path"].(string); ok && p != "" {
				if _, err := os.Stat(p); err == nil {
					kpDBFound = true
				}
			}
			app.renderAdmin(w, "admin_plugin_settings.html", "plugins", "Configurar "+pluginID, user, map[string]any{
				"PluginID":     pluginID,
				"Message":      msg,
				"Error":        errMsg,
				"RawCfg":       app.blogCfg.raw,
				"KutPod":       kpCfg,
				"KutPodDBOk":   kpDBFound,
				"WebhookURL":   strings.TrimRight(app.blogCfg.BaseURL, "/") + "/api/kutpod/webhook",
				"Umami":        umCfg,
				"FedAccount":   faCfg,
				"Series":       serList,
				"Secciones":    secList,
				"MediaFolders": mfData.Folders,
				"FRRules":      frData.Rules,
				"FRQueue":      frData.Queue,
				"FRBackend":    frBackend,
				"FedFollowers": fedFollowers,
				"FedBlocks":    fedBlocks,
				"FedUser":      fedUser,
				"FedDomain":    fedDomain,
				"FedActorURL":  strings.TrimRight(app.blogCfg.BaseURL, "/") + "/users/" + fedUser,
			})
			return true
		}
		app.renderAdmin(w, "admin_plugins.html", "plugins", "Plugins", user, map[string]any{
			"Plugins": app.listPlugins(), "Message": msg, "Error": errMsg,
		})
		return true

	case "/admin/analytics.php", "/admin/analytics":
		app.handleAdminAnalytics(w, r, user)
		return true

	case "/admin/trash.php", "/admin/trash":
		app.handleAdminTrash(w, r, user)
		return true

	case "/admin/markdown_preview.php":
		_ = r.ParseForm()
		raw := r.FormValue("md")
		if raw == "" {
			raw = r.FormValue("content")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(app.store.renderBody(raw)))
		return true

	case "/admin/autosave.php":
		w.Header().Set("Content-Type", "application/json")
		_ = r.ParseForm()
		slug := r.FormValue("slug")
		isNew := slug == ""
		if slug == "" {
			slug = slugFromTitle(r.FormValue("title"))
		}
		bdir := filepath.Join(app.svcCfg.DataDir, "cache", "autosave")
		_ = os.MkdirAll(bdir, 0o755)
		_ = os.WriteFile(filepath.Join(bdir, slug+".json"), []byte(r.FormValue("content")), 0o644)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "new": isNew, "slug": slug})
		return true

	case "/admin/backup_preview.php":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		csrf := r.URL.Query().Get("csrf")
		if csrf == "" {
			csrf = r.FormValue("csrf")
		}
		if !app.auth.VerifyCSRF(user, csrf) {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Error de verificación CSRF."})
			return true
		}
		ct := r.URL.Query().Get("type")
		if ct != "pages" {
			ct = "articles"
		}
		slug := filepath.Base(strings.TrimSpace(r.URL.Query().Get("slug")))
		if !reValidSlug.MatchString(slug) {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Parámetro slug inválido."})
			return true
		}
		action := strings.TrimSpace(r.URL.Query().Get("action"))
		if action == "" {
			action = "preview"
		}
		bdir := filepath.Join(app.svcCfg.DataDir, "cache", "content_backups", ct)
		switch action {
		case "clear_all":
			matches, _ := filepath.Glob(filepath.Join(bdir, slug+"_*.json"))
			count := 0
			for _, f := range matches {
				if os.Remove(f) == nil {
					count++
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "count": count})
		case "delete":
			ts := filepath.Base(strings.TrimSpace(r.URL.Query().Get("timestamp")))
			if !reValidSlug.MatchString(ts) {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Timestamp inválido."})
				return true
			}
			bf := filepath.Join(bdir, slug+"_"+ts+".json")
			if _, err := os.Stat(bf); err != nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Copia de seguridad no encontrada."})
				return true
			}
			if os.Remove(bf) != nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "No se pudo eliminar el archivo."})
				return true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "timestamp": ts})
		default:
			ts := filepath.Base(strings.TrimSpace(r.URL.Query().Get("timestamp")))
			if !reValidSlug.MatchString(ts) {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Timestamp inválido."})
				return true
			}
			bf := filepath.Join(bdir, slug+"_"+ts+".json")
			b, err := os.ReadFile(bf)
			if err != nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Copia de seguridad no encontrada."})
				return true
			}
			var data map[string]any
			if json.Unmarshal(b, &data) != nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Archivo de respaldo corrupto o inválido."})
				return true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":   true,
				"content":   data["content"],
				"title":     data["title"],
				"timestamp": ts,
			})
		}
		return true

	case "/admin/export.php", "/admin/export":
		app.handleAdminExport(w, r, user)
		return true

	case "/admin/preview.php", "/admin/preview":
		app.handleAdminPreview(w, r)
		return true

	case "/admin/search_replace.php":
		if app.blogCfg.HasPlugin("search-replace") {
			http.Redirect(w, r, "/admin/plugins.php?action=settings&plugin=search-replace", http.StatusSeeOther)
		} else {
			http.Redirect(w, r, "/admin/plugins.php?error=inactive", http.StatusSeeOther)
		}
		return true

	case "/admin/import.php", "/admin/import_images.php":
		if app.blogCfg.HasPlugin("wp-import") {
			http.Redirect(w, r, "/admin/plugins.php?action=settings&plugin=wp-import", http.StatusSeeOther)
		} else {
			http.Redirect(w, r, "/admin/plugins.php?error=inactive", http.StatusSeeOther)
		}
		return true

	case "/admin/update.php", "/admin/update":
		app.handleAdminUpdate(w, r, user)
		return true
	}
	return false
}
