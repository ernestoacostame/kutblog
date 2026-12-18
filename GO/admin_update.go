package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

var appVersion = "2.3.85"

type UpdateCheckCache struct {
	CheckedAt   string `json:"checked_at"`
	NewVersion  string `json:"new_version"`
	TagName     string `json:"tag_name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	DownloadURL string `json:"download_url"`
	AssetName   string `json:"asset_name"`
	Available   bool   `json:"available"`
}

type UpdateHistoryEntry struct {
	Date   string `json:"date"`
	From   string `json:"from_version"`
	To     string `json:"to_version"`
	Status string `json:"status"`
	Backup string `json:"backup,omitempty"`
}

func compareSemver(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < 3; i++ {
		var va, vb int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &va)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &vb)
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	return 0
}

func (app *App) fetchLatestRelease(repo, token string) (*UpdateCheckCache, error) {
	if repo == "" {
		repo = "ernestoacostame/kutblog"
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "KutBlog-Go/"+appVersion)
	req.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("GitHub API respondió %d", resp.StatusCode)
	}
	var gh struct {
		TagName string `json:"tag_name"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&gh); err != nil {
		return nil, err
	}
	newVer := strings.TrimPrefix(gh.TagName, "v")
	targetOS := runtime.GOOS + "-" + runtime.GOARCH
	var dlURL, assetName string
	for _, a := range gh.Assets {
		low := strings.ToLower(a.Name)
		if strings.Contains(low, targetOS) && (strings.Contains(low, "kutblog") || strings.HasSuffix(low, ".zip")) {
			dlURL = a.BrowserDownloadURL
			assetName = a.Name
			break
		}
	}
	if dlURL == "" && len(gh.Assets) > 0 {
		for _, a := range gh.Assets {
			if strings.Contains(strings.ToLower(a.Name), "kutblog-go") {
				dlURL = a.BrowserDownloadURL
				assetName = a.Name
				break
			}
		}
	}
	cache := &UpdateCheckCache{
		CheckedAt:   time.Now().Format("02/01/2006 15:04"),
		NewVersion:  newVer,
		TagName:     gh.TagName,
		Body:        gh.Body,
		HTMLURL:     gh.HTMLURL,
		DownloadURL: dlURL,
		AssetName:   assetName,
		Available:   compareSemver(newVer, appVersion) > 0,
	}
	cdir := filepath.Join(app.svcCfg.DataDir, "cache")
	_ = os.MkdirAll(cdir, 0o755)
	if b, err := json.MarshalIndent(cache, "", "    "); err == nil {
		_ = os.WriteFile(filepath.Join(cdir, "update_check.json"), b, 0o644)
	}
	return cache, nil
}

func (app *App) listBinaryRollbacks() []string {
	execPath, err := os.Executable()
	if err != nil {
		return nil
	}
	dir := filepath.Dir(execPath)
	base := filepath.Base(execPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	prefix := base + ".bak-"
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			out = append(out, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

func (app *App) appendUpdateHistory(entry UpdateHistoryEntry) {
	app.blogCfg.mu.RLock()
	rawHist, _ := app.blogCfg.raw["update_history"].([]any)
	app.blogCfg.mu.RUnlock()

	var hist []UpdateHistoryEntry
	if b, err := json.Marshal(rawHist); err == nil {
		_ = json.Unmarshal(b, &hist)
	}
	hist = append(hist, entry)
	if len(hist) > 20 {
		hist = hist[len(hist)-20:]
	}
	_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{"update_history": hist})
}

func (app *App) applyBinaryUpdate(dlURL, token, newVer string) error {
	if dlURL == "" {
		return fmt.Errorf("no se encontró binario compatible para %s/%s en la release", runtime.GOOS, runtime.GOARCH)
	}
	execPath, err := os.Executable()
	if err != nil {
		return err
	}
	execDir := filepath.Dir(execPath)

	req, err := http.NewRequest(http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "KutBlog-Go/"+appVersion)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("error descargando binario: HTTP %d", resp.StatusCode)
	}

	tmpNew := filepath.Join(execDir, filepath.Base(execPath)+".new")
	tmpDL, err := os.CreateTemp(execDir, "kutblog-dl-*")
	if err != nil {
		return fmt.Errorf("sin permisos de escritura en %s: %w", execDir, err)
	}
	tmpDLName := tmpDL.Name()
	defer os.Remove(tmpDLName)

	if _, err := io.Copy(tmpDL, io.LimitReader(resp.Body, 128<<20)); err != nil {
		_ = tmpDL.Close()
		return err
	}
	_ = tmpDL.Close()

	if strings.HasSuffix(strings.ToLower(dlURL), ".zip") {
		zr, err := zip.OpenReader(tmpDLName)
		if err != nil {
			return err
		}
		defer zr.Close()
		extracted := false
		for _, zf := range zr.File {
			if !zf.FileInfo().IsDir() && strings.Contains(strings.ToLower(filepath.Base(zf.Name)), "kutblog") {
				rc, err := zf.Open()
				if err != nil {
					continue
				}
				out, err := os.OpenFile(tmpNew, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
				if err == nil {
					_, _ = io.Copy(out, rc)
					_ = out.Close()
					extracted = true
				}
				_ = rc.Close()
				if extracted {
					break
				}
			}
		}
		if !extracted {
			return fmt.Errorf("el archivo ZIP no contiene el binario kutblog")
		}
	} else {
		if err := os.Chmod(tmpDLName, 0o755); err != nil {
			return err
		}
		if err := os.Rename(tmpDLName, tmpNew); err != nil {
			return err
		}
	}

	bakName := fmt.Sprintf("%s.bak-v%s-%s", filepath.Base(execPath), appVersion, time.Now().Format("20060102_150405"))
	bakPath := filepath.Join(execDir, bakName)
	if curBytes, err := os.ReadFile(execPath); err == nil {
		_ = os.WriteFile(bakPath, curBytes, 0o755)
	}
	if err := os.Rename(tmpNew, execPath); err != nil {
		return err
	}
	app.appendUpdateHistory(UpdateHistoryEntry{
		Date:   time.Now().Format("02/01/2006 15:04"),
		From:   "v" + appVersion,
		To:     "v" + newVer,
		Status: "applied",
		Backup: bakName,
	})
	return nil
}

func (app *App) handleAdminUpdate(w http.ResponseWriter, r *http.Request, user string) {
	app.blogCfg.mu.RLock()
	token, _ := app.blogCfg.raw["update_github_token"].(string)
	repo, _ := app.blogCfg.raw["update_github_repo"].(string)
	rawHist, _ := app.blogCfg.raw["update_history"].([]any)
	app.blogCfg.mu.RUnlock()
	if repo == "" {
		repo = "ernestoacostame/kutblog"
	}

	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/update.php?err=csrf", http.StatusSeeOther)
			return
		}
		switch r.FormValue("action") {
		case "save_token":
			newRepo := strings.TrimSpace(r.FormValue("github_repo"))
			if newRepo == "" {
				newRepo = repo
			}
			_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{
				"update_github_token": strings.TrimSpace(r.FormValue("github_token")),
				"update_github_repo":  newRepo,
			})
			http.Redirect(w, r, "/admin/update.php?msg=token_saved", http.StatusSeeOther)
			return

		case "check":
			if _, err := app.fetchLatestRelease(repo, token); err != nil {
				http.Redirect(w, r, "/admin/update.php?err="+urlQueryEscape(err.Error()), http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, "/admin/update.php?msg=checked", http.StatusSeeOther)
			return

		case "apply":
			var cache UpdateCheckCache
			if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "cache", "update_check.json")); err == nil {
				_ = json.Unmarshal(b, &cache)
			}
			if err := app.applyBinaryUpdate(cache.DownloadURL, token, cache.NewVersion); err != nil {
				http.Redirect(w, r, "/admin/update.php?err="+urlQueryEscape(err.Error()), http.StatusSeeOther)
				return
			}
			go func() {
				time.Sleep(500 * time.Millisecond)
				os.Exit(0)
			}()
			http.Redirect(w, r, "/admin/update.php?msg=updated", http.StatusSeeOther)
			return

		case "rollback":
			bak := filepath.Base(r.FormValue("backup"))
			execPath, err := os.Executable()
			if err == nil && strings.HasPrefix(bak, filepath.Base(execPath)+".bak-") {
				bakPath := filepath.Join(filepath.Dir(execPath), bak)
				if _, err := os.Stat(bakPath); err == nil {
					if data, err := os.ReadFile(bakPath); err == nil {
						tmp := execPath + ".rollback"
						if os.WriteFile(tmp, data, 0o755) == nil && os.Rename(tmp, execPath) == nil {
							app.appendUpdateHistory(UpdateHistoryEntry{
								Date:   time.Now().Format("02/01/2006 15:04"),
								From:   "v" + appVersion,
								To:     bak,
								Status: "reverted",
								Backup: bak,
							})
							go func() {
								time.Sleep(500 * time.Millisecond)
								os.Exit(0)
							}()
							http.Redirect(w, r, "/admin/update.php?msg=reverted", http.StatusSeeOther)
							return
						}
					}
				}
			}
			http.Redirect(w, r, "/admin/update.php?err=rollback_failed", http.StatusSeeOther)
			return

		case "delete_backup":
			bak := filepath.Base(r.FormValue("backup"))
			if execPath, err := os.Executable(); err == nil && strings.HasPrefix(bak, filepath.Base(execPath)+".bak-") {
				_ = os.Remove(filepath.Join(filepath.Dir(execPath), bak))
			}
			http.Redirect(w, r, "/admin/update.php?msg=backup_deleted", http.StatusSeeOther)
			return
		}
	}

	var cache *UpdateCheckCache
	if b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "cache", "update_check.json")); err == nil {
		var c UpdateCheckCache
		if json.Unmarshal(b, &c) == nil {
			cache = &c
		}
	}

	var hist []UpdateHistoryEntry
	if b, err := json.Marshal(rawHist); err == nil {
		_ = json.Unmarshal(b, &hist)
	}
	for i, j := 0, len(hist)-1; i < j; i, j = i+1, j-1 {
		hist[i], hist[j] = hist[j], hist[i]
	}

	rollbacks := app.listBinaryRollbacks()
	msgSuccess := ""
	switch r.URL.Query().Get("msg") {
	case "token_saved":
		msgSuccess = "Configuración de GitHub guardada."
	case "checked":
		msgSuccess = "Comprobación de actualizaciones completada."
	case "updated":
		msgSuccess = "Binario actualizado. Reiniciando el servicio..."
	case "reverted":
		msgSuccess = "Versión restaurada. Reiniciando el servicio..."
	case "backup_deleted":
		msgSuccess = "Respaldo eliminado."
	}

	app.renderAdmin(w, "admin_update.html", "update", trAdmin(w.Header().Get("Content-Language"), "update_title", "Actualizaciones"), user, map[string]any{
		"Version":     appVersion,
		"OSArch":      runtime.GOOS + "/" + runtime.GOARCH,
		"HasToken":    token != "",
		"Repo":        repo,
		"Cache":       cache,
		"Rollbacks":   rollbacks,
		"History":     hist,
		"MsgSuccess":  msgSuccess,
		"MsgError":    r.URL.Query().Get("err"),
	})
}
