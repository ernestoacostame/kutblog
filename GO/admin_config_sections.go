package main

import (
	"archive/zip"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func generateTOTPSecret() string {
	buf := make([]byte, 20)
	_, _ = rand.Read(buf)
	return strings.TrimRight(base32.StdEncoding.EncodeToString(buf), "=")
}

func verifyTOTP(secret, code string) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return false
	}
	now := time.Now().Unix() / 30
	for offset := int64(-1); offset <= 1; offset++ {
		var msg [8]byte
		binary.BigEndian.PutUint64(msg[:], uint64(now+offset))
		mac := hmac.New(sha1.New, key)
		mac.Write(msg[:])
		sum := mac.Sum(nil)
		idx := sum[len(sum)-1] & 0x0f
		bin := (int(sum[idx])&0x7f)<<24 | (int(sum[idx+1])&0xff)<<16 | (int(sum[idx+2])&0xff)<<8 | (int(sum[idx+3]) & 0xff)
		if fmt.Sprintf("%06d", bin%1000000) == code {
			return true
		}
	}
	return false
}

func generateRecoveryCodes() []string {
	var codes []string
	for i := 0; i < 8; i++ {
		buf := make([]byte, 4)
		_, _ = rand.Read(buf)
		codes = append(codes, fmt.Sprintf("%X-%X", buf[:2], buf[2:]))
	}
	return codes
}

func (app *App) saveUploadedAsset(r *http.Request, fieldName, subdir, prefix string) (string, error) {
	f, hdr, err := r.FormFile(fieldName)
	if err != nil {
		return "", err
	}
	defer f.Close()
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".svg", ".ico":
	default:
		return "", fmt.Errorf("formato no permitido")
	}
	data, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil {
		return "", err
	}
	if ext == ".svg" {
		data = sanitizeSVG(data)
	}
	dir := filepath.Join(app.svcCfg.DataDir, subdir)
	_ = os.MkdirAll(dir, 0o755)
	fname := fmt.Sprintf("%s_%d%s", prefix, time.Now().Unix(), ext)
	if err := os.WriteFile(filepath.Join(dir, fname), data, 0o644); err != nil {
		return "", err
	}
	return "/" + filepath.ToSlash(filepath.Join(subdir, fname)), nil
}

func (app *App) handleAdminSettings(w http.ResponseWriter, r *http.Request, user string) {
	section := r.URL.Query().Get("section")
	if section == "" {
		section = "general"
	}

	uObj := app.auth.GetUser(user)
	if uObj == nil {
		uObj = &User{Username: user, Name: user, Role: "admin", Status: "active"}
	}

	if r.Method == http.MethodPost {
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/form-data") {
			_ = r.ParseMultipartForm(16 << 20)
		} else {
			_ = r.ParseForm()
		}
		if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/settings.php?err=csrf", http.StatusSeeOther)
			return
		}
		act := r.FormValue("action")
		switch act {
		case "general", "":
			ppp, _ := strconv.Atoi(r.FormValue("posts_per_page"))
			if ppp <= 0 {
				ppp = 8
			}
			rssLim, _ := strconv.Atoi(r.FormValue("rss_posts_limit"))
			if rssLim <= 0 {
				rssLim = 20
			}
			tocMin, _ := strconv.Atoi(r.FormValue("toc_min_headings"))
			if tocMin < 2 || tocMin > 10 {
				tocMin = 3
			}
			lang := r.FormValue("language")
			if lang != "en" {
				lang = "es"
			}
			_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{
				"site_title":         strings.TrimSpace(r.FormValue("site_title")),
				"tagline":            strings.TrimSpace(r.FormValue("tagline")),
				"base_url":           strings.TrimRight(strings.TrimSpace(r.FormValue("base_url")), "/"),
				"posts_per_page":     ppp,
				"rss_posts_limit":    rssLim,
				"language":           lang,
				"timezone":           strings.TrimSpace(r.FormValue("timezone")),
				"footer_text":        r.FormValue("footer_text"),
				"custom_footer_html": r.FormValue("custom_footer_html"),
				"toc_enabled":        r.FormValue("toc_enabled") == "1",
				"toc_open":           r.FormValue("toc_open") == "1",
				"toc_min_headings":   tocMin,
				"mastodon_url":       strings.TrimSpace(r.FormValue("mastodon_url")),
				"mastodon_handle":    strings.TrimSpace(r.FormValue("mastodon_handle")),
				"fediverse_username": strings.TrimSpace(r.FormValue("fediverse_username")),
			})
			http.Redirect(w, r, "/admin/settings.php?section=general&saved=1", http.StatusSeeOther)
			return

		case "mastodon":
			_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{
				"mastodon_url":       strings.TrimSpace(r.FormValue("mastodon_url")),
				"mastodon_handle":    strings.TrimSpace(r.FormValue("mastodon_handle")),
				"fediverse_username": strings.TrimSpace(r.FormValue("fediverse_username")),
			})
			http.Redirect(w, r, "/admin/settings.php?section=mastodon&saved=1", http.StatusSeeOther)
			return

		case "update_profile":
			uObj.Name = strings.TrimSpace(r.FormValue("name"))
			uObj.Email = strings.TrimSpace(r.FormValue("email"))
			uObj.Bio = strings.TrimSpace(r.FormValue("bio"))
			if r.FormValue("remove_avatar") == "1" {
				uObj.Avatar = ""
			} else if avURL, err := app.saveUploadedAsset(r, "avatar_file", "media/avatars", "av_"+user); err == nil {
				uObj.Avatar = avURL
			}
			_ = app.auth.SaveUser(uObj)
			http.Redirect(w, r, "/admin/settings.php?section=profile&saved=1", http.StatusSeeOther)
			return

		case "security_password":
			cur := r.FormValue("current_password")
			nw := r.FormValue("new_password")
			cf := r.FormValue("confirm_password")
			if len(nw) < 8 || nw != cf {
				http.Redirect(w, r, "/admin/settings.php?section=security&err=pass_mismatch", http.StatusSeeOther)
				return
			}
			if _, ok := app.auth.Authenticate(user, cur, app.blogCfg); !ok {
				http.Redirect(w, r, "/admin/settings.php?section=security&err=pass_current", http.StatusSeeOther)
				return
			}
			h, err := bcrypt.GenerateFromPassword([]byte(nw), bcrypt.DefaultCost)
			if err == nil {
				uObj.Password = string(h)
				_ = app.auth.SaveUser(uObj)
				if strings.EqualFold(user, app.blogCfg.AdminUser) {
					_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{"admin_pass": string(h)})
				}
			}
			http.Redirect(w, r, "/admin/settings.php?section=security&saved=1", http.StatusSeeOther)
			return

		case "enable_2fa":
			sec := strings.TrimSpace(r.FormValue("totp_secret"))
			code := strings.TrimSpace(r.FormValue("totp_code"))
			if verifyTOTP(sec, code) {
				uObj.TwoFactorEnabled = true
				uObj.TwoFactorSecret = sec
				uObj.RecoveryCodes = generateRecoveryCodes()
				_ = app.auth.SaveUser(uObj)
				http.Redirect(w, r, "/admin/settings.php?section=security&saved=1&show_codes=1", http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, "/admin/settings.php?section=security&err=totp", http.StatusSeeOther)
			return

		case "disable_2fa":
			uObj.TwoFactorEnabled = false
			uObj.TwoFactorSecret = ""
			uObj.RecoveryCodes = nil
			_ = app.auth.SaveUser(uObj)
			http.Redirect(w, r, "/admin/settings.php?section=security&saved=1", http.StatusSeeOther)
			return

		case "regenerate_recovery_codes":
			if uObj.TwoFactorEnabled {
				uObj.RecoveryCodes = generateRecoveryCodes()
				_ = app.auth.SaveUser(uObj)
			}
			http.Redirect(w, r, "/admin/settings.php?section=security&saved=1&show_codes=1", http.StatusSeeOther)
			return

		case "save_session_duration":
			days, _ := strconv.Atoi(r.FormValue("remember_me_days"))
			if days <= 0 {
				days = 30
			}
			_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{"remember_me_days": days})
			http.Redirect(w, r, "/admin/settings.php?section=security&saved=1", http.StatusSeeOther)
			return

		case "clear_image_cache":
			cdir := filepath.Join(app.svcCfg.DataDir, "cache", "images")
			if entries, err := os.ReadDir(cdir); err == nil {
				for _, e := range entries {
					if !e.IsDir() {
						_ = os.Remove(filepath.Join(cdir, e.Name()))
					}
				}
			}
			http.Redirect(w, r, "/admin/settings.php?section=cache&saved=1", http.StatusSeeOther)
			return
		}
	}

	var cacheCount int
	var cacheBytes int64
	_ = filepath.Walk(filepath.Join(app.svcCfg.DataDir, "cache", "images"), func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			cacheCount++
			cacheBytes += info.Size()
		}
		return nil
	})

	pendingSecret := generateTOTPSecret()
	issuer := url.QueryEscape(app.blogCfg.SiteTitle)
	otpAuth := fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s", issuer, url.QueryEscape(user), pendingSecret, issuer)

	errMsg := ""
	switch r.URL.Query().Get("err") {
	case "pass_mismatch":
		errMsg = "La nueva contraseña debe tener al menos 8 caracteres y coincidir."
	case "pass_current":
		errMsg = "La contraseña actual es incorrecta."
	case "totp":
		errMsg = "Código 2FA inválido. Verifica la hora de tu dispositivo."
	}

	app.renderAdmin(w, "admin_settings.html", "settings", "Ajustes", user, map[string]any{
		"Section":           section,
		"Saved":             r.URL.Query().Get("saved") == "1",
		"MsgError":          errMsg,
		"UserObj":           uObj,
		"PendingSecret":     pendingSecret,
		"OTPAuthURL":        otpAuth,
		"ShowRecoveryModal": r.URL.Query().Get("show_codes") == "1",
		"CacheCount":        cacheCount,
		"CacheMB":           fmt.Sprintf("%.2f", float64(cacheBytes)/(1024*1024)),
	})
}

type UserRow struct {
	User
	IsSelf   bool
	UserJSON string
}

func (app *App) handleAdminUsers(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method == http.MethodPost {
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/form-data") {
			_ = r.ParseMultipartForm(16 << 20)
		} else {
			_ = r.ParseForm()
		}
		if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/users.php?err=csrf", http.StatusSeeOther)
			return
		}
		act := r.FormValue("action")
		switch act {
		case "create", "create_user":
			uname := slugFromTitle(r.FormValue("username"))
			pw := r.FormValue("password")
			cf := r.FormValue("confirm_password")
			if cf != "" && pw != cf {
				http.Redirect(w, r, "/admin/users.php?err=pass_mismatch", http.StatusSeeOther)
				return
			}
			if uname == "" || len(pw) < 8 {
				http.Redirect(w, r, "/admin/users.php?err=invalid", http.StatusSeeOther)
				return
			}
			if app.auth.GetUser(uname) != nil {
				http.Redirect(w, r, "/admin/users.php?err=exists", http.StatusSeeOther)
				return
			}
			h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
			if err != nil {
				http.Redirect(w, r, "/admin/users.php?err=hash", http.StatusSeeOther)
				return
			}
			role := r.FormValue("role")
			if role != "admin" && role != "editor" {
				role = "author"
			}
			avURL, _ := app.saveUploadedAsset(r, "avatar_file", "media/avatars", "av_"+uname)
			_ = app.auth.SaveUser(&User{
				Username:  uname,
				Name:      strings.TrimSpace(r.FormValue("name")),
				Email:     strings.TrimSpace(r.FormValue("email")),
				Password:  string(h),
				Role:      role,
				Status:    "active",
				Avatar:    avURL,
				CreatedAt: time.Now().Format(time.RFC3339),
			})
			http.Redirect(w, r, "/admin/users.php?msg=created", http.StatusSeeOther)
			return

		case "edit_user":
			uname := filepath.Base(r.FormValue("username"))
			target := app.auth.GetUser(uname)
			if target == nil {
				http.Redirect(w, r, "/admin/users.php?err=notfound", http.StatusSeeOther)
				return
			}
			newRole := r.FormValue("role")
			if newRole != "admin" && newRole != "editor" {
				newRole = "author"
			}
			if target.Role == "admin" && newRole != "admin" {
				admins := 0
				for _, u := range app.auth.ListUsers() {
					if u.Role == "admin" {
						admins++
					}
				}
				if admins <= 1 {
					http.Redirect(w, r, "/admin/users.php?err=last_admin", http.StatusSeeOther)
					return
				}
			}
			target.Name = strings.TrimSpace(r.FormValue("name"))
			target.Email = strings.TrimSpace(r.FormValue("email"))
			target.Role = newRole
			st := r.FormValue("status")
			if st != "suspended" {
				st = "active"
			}
			target.Status = st
			if r.FormValue("remove_avatar") == "1" {
				target.Avatar = ""
			} else if avURL, err := app.saveUploadedAsset(r, "avatar_file", "media/avatars", "av_"+uname); err == nil {
				target.Avatar = avURL
			}
			if pw := r.FormValue("password"); pw != "" {
				if len(pw) >= 8 && (r.FormValue("confirm_password") == "" || pw == r.FormValue("confirm_password")) {
					if h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost); err == nil {
						target.Password = string(h)
					}
				}
			}
			_ = app.auth.SaveUser(target)
			http.Redirect(w, r, "/admin/users.php?msg=updated", http.StatusSeeOther)
			return

		case "delete", "delete_user":
			uname := filepath.Base(r.FormValue("username"))
			if uname != "" && uname != user {
				admins := 0
				for _, u := range app.auth.ListUsers() {
					if u.Role == "admin" {
						admins++
					}
				}
				target := app.auth.GetUser(uname)
				if target != nil && target.Role == "admin" && admins <= 1 {
					http.Redirect(w, r, "/admin/users.php?err=last_admin", http.StatusSeeOther)
					return
				}
				_ = os.Remove(filepath.Join(app.svcCfg.DataDir, "content", "users", uname+".json"))
			}
			http.Redirect(w, r, "/admin/users.php?msg=deleted", http.StatusSeeOther)
			return
		}
	}

	rawUsers := app.auth.ListUsers()
	var rows []UserRow
	for _, u := range rawUsers {
		uSafe := u
		uSafe.Password = ""
		b, _ := json.Marshal(uSafe)
		rows = append(rows, UserRow{
			User:     u,
			IsSelf:   u.Username == user,
			UserJSON: string(b),
		})
	}

	msgSuccess := ""
	switch r.URL.Query().Get("msg") {
	case "created":
		msgSuccess = "Usuario creado correctamente."
	case "updated":
		msgSuccess = "Usuario actualizado correctamente."
	case "deleted":
		msgSuccess = "Usuario eliminado."
	}
	msgError := ""
	switch r.URL.Query().Get("err") {
	case "pass_mismatch":
		msgError = "Las contraseñas no coinciden."
	case "invalid":
		msgError = "Usuario inválido o contraseña menor a 8 caracteres."
	case "exists":
		msgError = "El usuario ya existe."
	case "last_admin":
		msgError = "No puedes eliminar o degradar al último administrador."
	}

	app.renderAdmin(w, "admin_users.html", "users", "Gestión de Usuarios", user, map[string]any{
		"Users":         rows,
		"MsgSuccess":    msgSuccess,
		"MsgError":      msgError,
		"TopbarActions": template.HTML(`<button type="button" class="btn btn-primary" onclick="document.getElementById('modal-create-user').classList.add('open')">+ Nuevo usuario</button>`),
	})
}

func (app *App) handleAdminThemes(w http.ResponseWriter, r *http.Request, user string) {
	tab := r.URL.Query().Get("tab")
	if tab != "appearance" {
		tab = "themes"
	}

	if r.Method == http.MethodPost {
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/form-data") {
			_ = r.ParseMultipartForm(16 << 20)
		} else {
			_ = r.ParseForm()
		}
		if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/themes.php?tab="+tab+"&err=csrf", http.StatusSeeOther)
			return
		}
		act := r.FormValue("action")
		switch act {
		case "activate_theme":
			th := filepath.Base(r.FormValue("theme"))
			if th != "" {
				_ = app.blogCfg.Save(app.svcCfg.DataDir, map[string]any{"theme": th})
			}
			http.Redirect(w, r, "/admin/themes.php?tab=themes&saved=1", http.StatusSeeOther)
			return

		case "delete_theme":
			th := filepath.Base(r.FormValue("theme"))
			if th != "" && th != "default" && th != app.blogCfg.Theme {
				_ = os.RemoveAll(filepath.Join(app.svcCfg.DataDir, "themes", th))
			}
			http.Redirect(w, r, "/admin/themes.php?tab=themes&saved=1", http.StatusSeeOther)
			return

		case "appearance":
			updates := map[string]any{
				"theme_color":  r.FormValue("theme_color"),
				"admin_scheme": r.FormValue("admin_scheme"),
			}
			if th := filepath.Base(r.FormValue("theme")); th != "" && th != "." {
				updates["theme"] = th
			}
			if r.FormValue("remove_logo") == "1" {
				updates["site_logo"] = ""
			} else if logoURL, err := app.saveUploadedAsset(r, "site_logo_file", "media", "site_logo"); err == nil {
				updates["site_logo"] = logoURL
			}
			if r.FormValue("remove_favicon") == "1" {
				updates["site_favicon"] = ""
			} else if favURL, err := app.saveUploadedAsset(r, "site_favicon_file", "media", "site_favicon"); err == nil {
				updates["site_favicon"] = favURL
			}
			_ = app.blogCfg.Save(app.svcCfg.DataDir, updates)
			http.Redirect(w, r, "/admin/themes.php?tab=appearance&saved=1", http.StatusSeeOther)
			return
		}
	}

	app.renderAdmin(w, "admin_themes.html", "themes", "Temas y Apariencia", user, map[string]any{
		"Tab":    tab,
		"Themes": app.listThemes(),
		"Saved":  r.URL.Query().Get("saved") == "1",
	})
}

func (app *App) handlePluginUpload(r *http.Request) error {
	act := r.FormValue("action")
	pluginsRoot := filepath.Join(app.svcCfg.DataDir, "plugins")
	_ = os.MkdirAll(pluginsRoot, 0o755)

	if act == "upload_archive" {
		f, hdr, err := r.FormFile("plugin_archive")
		if err != nil {
			return err
		}
		defer f.Close()
		tmp, err := os.CreateTemp("", "kutplugin-*.zip")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		if _, err := io.Copy(tmp, io.LimitReader(f, 64<<20)); err != nil {
			_ = tmp.Close()
			return err
		}
		_ = tmp.Close()
		if !strings.HasSuffix(strings.ToLower(hdr.Filename), ".zip") {
			return fmt.Errorf("solo se admiten archivos .zip en este entorno")
		}
		zr, err := zip.OpenReader(tmp.Name())
		if err != nil {
			return err
		}
		defer zr.Close()

		// Find plugin.json to determine plugin id and root prefix
		var pluginID, prefix string
		for _, zf := range zr.File {
			if filepath.Base(zf.Name) == "plugin.json" {
				rc, err := zf.Open()
				if err == nil {
					var meta struct {
						ID string `json:"id"`
					}
					if json.NewDecoder(rc).Decode(&meta) == nil && meta.ID != "" {
						pluginID = slugFromTitle(meta.ID)
						dir := filepath.ToSlash(filepath.Dir(zf.Name))
						if dir != "." {
							prefix = dir + "/"
						}
					}
					_ = rc.Close()
				}
				break
			}
		}
		if pluginID == "" {
			return fmt.Errorf("plugin.json no encontrado o sin id válido")
		}
		dstBase := filepath.Join(pluginsRoot, pluginID)
		_ = os.MkdirAll(dstBase, 0o755)
		for _, zf := range zr.File {
			rel := filepath.ToSlash(zf.Name)
			if prefix != "" && strings.HasPrefix(rel, prefix) {
				rel = strings.TrimPrefix(rel, prefix)
			}
			rel = filepath.Clean(rel)
			if rel == "." || strings.HasPrefix(rel, "..") || strings.Contains(rel, "__MACOSX") {
				continue
			}
			target := filepath.Join(dstBase, rel)
			if !strings.HasPrefix(target, dstBase) {
				continue
			}
			if zf.FileInfo().IsDir() {
				_ = os.MkdirAll(target, 0o755)
				continue
			}
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			rc, err := zf.Open()
			if err != nil {
				continue
			}
			out, err := os.Create(target)
			if err == nil {
				_, _ = io.Copy(out, rc)
				_ = out.Close()
			}
			_ = rc.Close()
		}
		return nil
	}

	if act == "upload_folder" && r.MultipartForm != nil {
		files := r.MultipartForm.File["plugin_folder[]"]
		if len(files) == 0 {
			return fmt.Errorf("no se recibieron archivos")
		}
		var pluginID string
		for _, fh := range files {
			if filepath.Base(fh.Filename) == "plugin.json" {
				if f, err := fh.Open(); err == nil {
					var meta struct {
						ID string `json:"id"`
					}
					if json.NewDecoder(f).Decode(&meta) == nil && meta.ID != "" {
						pluginID = slugFromTitle(meta.ID)
					}
					_ = f.Close()
				}
				break
			}
		}
		if pluginID == "" {
			return fmt.Errorf("plugin.json no encontrado")
		}
		dstBase := filepath.Join(pluginsRoot, pluginID)
		_ = os.MkdirAll(dstBase, 0o755)
		for _, fh := range files {
			rel := filepath.ToSlash(fh.Filename)
			if idx := strings.Index(rel, "/"); idx >= 0 {
				rel = rel[idx+1:]
			}
			rel = filepath.Clean(rel)
			if rel == "." || strings.HasPrefix(rel, "..") || strings.Contains(rel, "__MACOSX") || filepath.Base(rel) == ".DS_Store" {
				continue
			}
			target := filepath.Join(dstBase, rel)
			if !strings.HasPrefix(target, dstBase) {
				continue
			}
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			if f, err := fh.Open(); err == nil {
				if out, err := os.Create(target); err == nil {
					_, _ = io.Copy(out, f)
					_ = out.Close()
				}
				_ = f.Close()
			}
		}
		return nil
	}
	return fmt.Errorf("acción de subida desconocida")
}
