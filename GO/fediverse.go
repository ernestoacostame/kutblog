package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var apMu sync.Mutex

type apKeypair struct {
	PublicPEM  string `json:"public_pem"`
	PrivatePEM string `json:"private_pem"`
}

func (app *App) openFediverseDB() (*sql.DB, error) {
	dbPath := filepath.Join(app.svcCfg.DataDir, "content", "fediverse.db")
	_ = os.MkdirAll(filepath.Dir(dbPath), 0o755)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	_, _ = db.Exec(`PRAGMA busy_timeout = 5000`)
	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS ap_keys (
		id          INTEGER PRIMARY KEY DEFAULT 1,
		public_key  TEXT NOT NULL,
		private_key TEXT NOT NULL,
		created_at  TEXT NOT NULL DEFAULT (datetime('now'))
	)`)
	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS ap_followers (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		actor_url   TEXT NOT NULL UNIQUE,
		handle      TEXT NOT NULL,
		inbox       TEXT NOT NULL,
		name        TEXT,
		avatar      TEXT,
		followed_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`)
	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS ap_comments (
		id              TEXT PRIMARY KEY,
		post_slug       TEXT NOT NULL,
		actor_url       TEXT NOT NULL,
		author_name     TEXT NOT NULL,
		author_username TEXT NOT NULL,
		author_avatar   TEXT,
		content         TEXT NOT NULL,
		published_at    TEXT NOT NULL,
		in_reply_to     TEXT,
		depth           INTEGER DEFAULT 0
	)`)
	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS ap_interactions (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		note_id    TEXT NOT NULL,
		actor_url  TEXT NOT NULL,
		type       TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (datetime('now')),
		UNIQUE(note_id, actor_url, type)
	)`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_ap_comments_slug ON ap_comments(post_slug, published_at)`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_ap_comments_reply ON ap_comments(in_reply_to)`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_ap_interactions_note ON ap_interactions(note_id, type)`)
	return db, nil
}

func (app *App) ensureBlogKeypair() (pubPEM, privPEM string, err error) {
	apMu.Lock()
	defer apMu.Unlock()

	if db, dbErr := app.openFediverseDB(); dbErr == nil {
		defer db.Close()
		var dbPub, dbPriv string
		if err := db.QueryRow(`SELECT public_key, private_key FROM ap_keys WHERE id = 1`).Scan(&dbPub, &dbPriv); err == nil && dbPub != "" && dbPriv != "" {
			return dbPub, dbPriv, nil
		}
		kpFile := filepath.Join(app.svcCfg.DataDir, "content", "fediverse_keys.json")
		if b, err := os.ReadFile(kpFile); err == nil {
			var kp apKeypair
			if json.Unmarshal(b, &kp) == nil && kp.PublicPEM != "" && kp.PrivatePEM != "" {
				_, _ = db.Exec(`INSERT OR IGNORE INTO ap_keys (id, public_key, private_key) VALUES (1, ?, ?)`, kp.PublicPEM, kp.PrivatePEM)
				return kp.PublicPEM, kp.PrivatePEM, nil
			}
		}
		priv, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return "", "", err
		}
		privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)}))
		pubDER, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
		if err != nil {
			return "", "", err
		}
		pubPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
		_, _ = db.Exec(`INSERT OR IGNORE INTO ap_keys (id, public_key, private_key) VALUES (1, ?, ?)`, pubPEM, privPEM)
		return pubPEM, privPEM, nil
	}

	kpFile := filepath.Join(app.svcCfg.DataDir, "content", "fediverse_keys.json")
	if b, err := os.ReadFile(kpFile); err == nil {
		var kp apKeypair
		if json.Unmarshal(b, &kp) == nil && kp.PublicPEM != "" && kp.PrivatePEM != "" {
			return kp.PublicPEM, kp.PrivatePEM, nil
		}
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", err
	}
	privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)}))
	pubDER, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return "", "", err
	}
	pubPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	_ = os.MkdirAll(filepath.Dir(kpFile), 0o755)
	out, _ := json.MarshalIndent(apKeypair{PublicPEM: pubPEM, PrivatePEM: privPEM}, "", "  ")
	_ = os.WriteFile(kpFile, out, 0o600)
	return pubPEM, privPEM, nil
}

func (app *App) loadAPFollowers() []map[string]string {
	var list []map[string]string
	seen := map[string]bool{}
	if db, err := app.openFediverseDB(); err == nil {
		defer db.Close()
		if rows, err := db.Query(`SELECT actor_url, COALESCE(inbox, '') FROM ap_followers ORDER BY followed_at DESC`); err == nil {
			defer rows.Close()
			for rows.Next() {
				var actorURL, inbox string
				if rows.Scan(&actorURL, &inbox) == nil && actorURL != "" {
					if inbox == "" {
						inbox = actorURL + "/inbox"
					}
					list = append(list, map[string]string{"actor": actorURL, "inbox": inbox})
					seen[actorURL] = true
				}
			}
		}
	}
	fp := filepath.Join(app.svcCfg.DataDir, "content", "fediverse_followers.json")
	if b, err := os.ReadFile(fp); err == nil {
		var legacy []map[string]string
		if json.Unmarshal(b, &legacy) == nil {
			for _, f := range legacy {
				if a := f["actor"]; a != "" && !seen[a] {
					list = append(list, f)
					seen[a] = true
				}
			}
		}
	}
	return list
}

func (app *App) addAPFollower(actorURL, inbox string) {
	if inbox == "" {
		inbox = actorURL + "/inbox"
	}
	handle := actorURL
	if u, err := url.Parse(actorURL); err == nil && u.Host != "" {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			handle = "@" + parts[len(parts)-1] + "@" + u.Host
		}
	}
	if db, err := app.openFediverseDB(); err == nil {
		defer db.Close()
		_, _ = db.Exec(`INSERT OR IGNORE INTO ap_followers (actor_url, handle, inbox) VALUES (?, ?, ?)`, actorURL, handle, inbox)
	}
}

func (app *App) removeAPFollower(actorURL string) {
	if db, err := app.openFediverseDB(); err == nil {
		defer db.Close()
		_, _ = db.Exec(`DELETE FROM ap_followers WHERE actor_url = ?`, actorURL)
	}
}

func writeAPJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/activity+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (app *App) apBlogHandle() string {
	for _, key := range []string{"fediverse_username", "fediverse_handle"} {
		if h, ok := app.blogCfg.raw[key].(string); ok && strings.TrimSpace(h) != "" {
			return strings.ToLower(strings.TrimPrefix(strings.Split(strings.TrimSpace(h), "@")[0], "@"))
		}
	}
	return "blog"
}

func apImageMIME(rawURL string) string {
	clean := strings.SplitN(rawURL, "?", 2)[0]
	switch strings.ToLower(filepath.Ext(clean)) {
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".avif":
		return "image/avif"
	default:
		return "image/jpeg"
	}
}

func apResolveMediaURL(base, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(raw, "/")
}

func (app *App) handleAPUsers(w http.ResponseWriter, r *http.Request) {
	if !app.blogCfg.HasPlugin("fediverse") {
		http.Error(w, "Fediverso desactivado.", http.StatusNotFound)
		return
	}
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	if base == "" {
		base = "https://" + r.Host
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/users/"), "/")
	segs := strings.Split(rest, "/")
	if len(segs) == 0 || segs[0] == "" {
		http.NotFound(w, r)
		return
	}
	handle := strings.ToLower(segs[0])
	if handle != app.apBlogHandle() {
		http.Error(w, "Usuario no encontrado.", http.StatusNotFound)
		return
	}
	actorURL := base + "/users/" + handle

	if len(segs) == 1 {
		actor, err := app.buildAPActorPayload(base, handle)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeAPJSON(w, http.StatusOK, actor)
		return
	}

	switch segs[1] {
	case "inbox":
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var act map[string]any
		if json.Unmarshal(body, &act) != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		typ, _ := act["type"].(string)
		actor, _ := act["actor"].(string)
		switch typ {
		case "Follow":
			if actor != "" {
				name, fullHandle, inboxURL, avatar := app.apFetchActorInfo(actor)
				if inboxURL == "" {
					inboxURL = actor + "/inbox"
				}
				apMu.Lock()
				app.addAPFollowerFull(actor, fullHandle, inboxURL, name, avatar)
				apMu.Unlock()
				// Send signed Accept asynchronously
				go app.sendAPAccept(actorURL, actor, act)
			}
		case "Undo":
			if obj, ok := act["object"].(map[string]any); ok && actor != "" {
				objType, _ := obj["type"].(string)
				switch objType {
				case "Follow":
					apMu.Lock()
					app.removeAPFollower(actor)
					apMu.Unlock()
				case "Like", "Announce":
					targetID := apExtractObjectID(obj["object"])
					if targetID != "" {
						apMu.Lock()
						app.removeAPInteraction(targetID, actor, strings.ToLower(objType))
						apMu.Unlock()
					}
				}
			}
		case "Like", "Announce":
			targetID := apExtractObjectID(act["object"])
			if targetID != "" && actor != "" {
				apMu.Lock()
				app.addAPInteraction(targetID, actor, strings.ToLower(typ))
				apMu.Unlock()
			}
		case "Create":
			if obj, ok := act["object"].(map[string]any); ok && obj["type"] == "Note" && actor != "" {
				app.handleAPIncomingNote(actorURL, actor, obj)
			}
		case "Delete":
			targetID := apExtractObjectID(act["object"])
			if targetID != "" {
				if targetID == actor {
					apMu.Lock()
					app.removeAPFollower(actor)
					apMu.Unlock()
				} else {
					apMu.Lock()
					app.deleteAPComment(targetID)
					apMu.Unlock()
				}
			}
		}
		w.WriteHeader(http.StatusAccepted)

	case "outbox":
		items, _, _ := app.store.List("articles", true, 1, 20)
		var ordered []map[string]any
		for _, it := range items {
			ordered = append(ordered, app.buildAPCreateActivity(base, actorURL, handle, it))
		}
		writeAPJSON(w, http.StatusOK, map[string]any{
			"@context":     "https://www.w3.org/ns/activitystreams",
			"id":           actorURL + "/outbox",
			"type":         "OrderedCollection",
			"totalItems":   len(ordered),
			"orderedItems": ordered,
		})

	case "followers":
		followers := app.loadAPFollowers()
		var ids []string
		for _, f := range followers {
			ids = append(ids, f["actor"])
		}
		writeAPJSON(w, http.StatusOK, map[string]any{
			"@context":     "https://www.w3.org/ns/activitystreams",
			"id":           actorURL + "/followers",
			"type":         "OrderedCollection",
			"totalItems":   len(ids),
			"orderedItems": ids,
		})

	case "notes":
		if len(segs) < 3 {
			http.NotFound(w, r)
			return
		}
		noteSlug := segs[2]
		it := app.store.Get("articles", noteSlug)
		if it == nil {
			if idx := strings.LastIndex(noteSlug, "-"); idx > 0 {
				if _, err := fmt.Sscanf(noteSlug[idx+1:], "%d", new(int64)); err == nil {
					it = app.store.Get("articles", noteSlug[:idx])
				}
			}
		}
		if it == nil || it.Status != "published" {
			http.NotFound(w, r)
			return
		}
		writeAPJSON(w, http.StatusOK, app.buildAPNote(base, actorURL, handle, it))

	default:
		http.NotFound(w, r)
	}
}

func (app *App) buildAPActorPayload(base, handle string) (map[string]any, error) {
	pubPEM, _, err := app.ensureBlogKeypair()
	if err != nil {
		return nil, err
	}
	actorURL := base + "/users/" + handle
	dispName := app.blogCfg.SiteTitle
	if dispName == "" {
		dispName = "KutBlog"
	}
	if v, ok := app.blogCfg.raw["fediverse_name"].(string); ok && strings.TrimSpace(v) != "" {
		dispName = strings.TrimSpace(v)
	}
	bio := app.blogCfg.Tagline
	if v, ok := app.blogCfg.raw["fediverse_bio"].(string); ok && strings.TrimSpace(v) != "" {
		bio = strings.TrimSpace(v)
	}
	actor := map[string]any{
		"@context": []string{
			"https://www.w3.org/ns/activitystreams",
			"https://w3id.org/security/v1",
		},
		"id":                        actorURL,
		"type":                      "Person",
		"preferredUsername":         handle,
		"name":                      dispName,
		"summary":                   bio,
		"url":                       base,
		"inbox":                     actorURL + "/inbox",
		"outbox":                    actorURL + "/outbox",
		"followers":                 actorURL + "/followers",
		"manuallyApprovesFollowers": false,
		"publicKey": map[string]string{
			"id":           actorURL + "#main-key",
			"owner":        actorURL,
			"publicKeyPem": pubPEM,
		},
	}
	if v, ok := app.blogCfg.raw["fediverse_avatar"].(string); ok && strings.TrimSpace(v) != "" {
		av := apResolveMediaURL(base, v)
		actor["icon"] = map[string]string{
			"type":      "Image",
			"mediaType": apImageMIME(av),
			"url":       av,
		}
	}
	if v, ok := app.blogCfg.raw["fediverse_cover"].(string); ok && strings.TrimSpace(v) != "" {
		cov := apResolveMediaURL(base, v)
		actor["image"] = map[string]string{
			"type":      "Image",
			"mediaType": apImageMIME(cov),
			"url":       cov,
		}
	}
	return actor, nil
}

func (app *App) apBroadcastActorUpdate() {
	if !app.blogCfg.HasPlugin("fediverse") {
		return
	}
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	if base == "" {
		return
	}
	handle := app.apBlogHandle()
	actorURL := base + "/users/" + handle
	actorObj, err := app.buildAPActorPayload(base, handle)
	if err != nil {
		return
	}
	act := map[string]any{
		"@context": []string{
			"https://www.w3.org/ns/activitystreams",
			"https://w3id.org/security/v1",
		},
		"id":     fmt.Sprintf("%s/activities/update-%d", actorURL, time.Now().Unix()),
		"type":   "Update",
		"actor":  actorURL,
		"to":     []string{"https://www.w3.org/ns/activitystreams#Public"},
		"object": actorObj,
	}
	for _, f := range app.loadAPFollowers() {
		if inbox := f["inbox"]; inbox != "" {
			_ = app.signAndSendAPBlog(actorURL, inbox, act)
		}
	}
}

func (app *App) buildAPNote(base, actorURL, handle string, it *ContentItem) map[string]any {
	noteID := actorURL + "/notes/" + it.Slug
	artURL := base + "/article/" + it.Slug
	pub := time.Now().UTC().Format(time.RFC3339)
	if t, ok := frParseTime(it.CreatedAt); ok {
		pub = t.UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"@context":     "https://www.w3.org/ns/activitystreams",
		"id":           noteID,
		"type":         "Note",
		"published":    pub,
		"attributedTo": actorURL,
		"url":          artURL,
		"content":      fmt.Sprintf("<p><strong>%s</strong></p><p>%s</p><p><a href=\"%s\">%s</a></p>", html.EscapeString(it.Title), html.EscapeString(it.PlainExcerpt), html.EscapeString(artURL), html.EscapeString(artURL)),
		"to":           []string{"https://www.w3.org/ns/activitystreams#Public"},
		"cc":           []string{actorURL + "/followers"},
	}
}

func (app *App) buildAPCreateActivity(base, actorURL, handle string, it *ContentItem) map[string]any {
	note := app.buildAPNote(base, actorURL, handle, it)
	return map[string]any{
		"@context":  "https://www.w3.org/ns/activitystreams",
		"id":        actorURL + "/notes/" + it.Slug + "/activity",
		"type":      "Create",
		"actor":     actorURL,
		"published": note["published"],
		"to":        []string{"https://www.w3.org/ns/activitystreams#Public"},
		"cc":        []string{actorURL + "/followers"},
		"object":    note,
	}
}

func (app *App) signAndSendAPBlog(actorURL, inboxURI string, payload any) error {
	_, privPEM, err := app.ensureBlogKeypair()
	if err != nil {
		return err
	}
	block, _ := pem.Decode([]byte(privPEM))
	if block == nil {
		return fmt.Errorf("invalid private key")
	}
	priv, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		if k, err8 := x509.ParsePKCS8PrivateKey(block.Bytes); err8 == nil {
			if rsaKey, ok := k.(*rsa.PrivateKey); ok {
				priv = rsaKey
				err = nil
			}
		}
	}
	if err != nil {
		return fmt.Errorf("parse private key: %w", err)
	}
	body, _ := json.Marshal(payload)
	u, err := url.Parse(inboxURI)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, inboxURI, bytes.NewReader(body))
	if err != nil {
		return err
	}
	dateStr := time.Now().UTC().Format(http.TimeFormat)
	sum := sha256.Sum256(body)
	digest := "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
	signingStr := fmt.Sprintf("(request-target): post %s\nhost: %s\ndate: %s\ndigest: %s", u.RequestURI(), u.Host, dateStr, digest)
	h := sha256.Sum256([]byte(signingStr))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, h[:])
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/activity+json")
	req.Header.Set("Date", dateStr)
	req.Header.Set("Digest", digest)
	req.Header.Set("Signature", fmt.Sprintf(`keyId="%s#main-key",algorithm="rsa-sha256",headers="(request-target) host date digest",signature="%s"`,
		actorURL, base64.StdEncoding.EncodeToString(sig)))
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, inboxURI, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func (app *App) sendAPAccept(actorURL, followerActor string, followAct map[string]any) {
	accept := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       actorURL + "#accept-" + fmt.Sprintf("%d", time.Now().UnixNano()),
		"type":     "Accept",
		"actor":    actorURL,
		"object":   followAct,
	}
	_ = app.signAndSendAPBlog(actorURL, followerActor+"/inbox", accept)
}

func (app *App) apDeliverArticle(it *ContentItem) {
	app.apDeliverArticleWithResend(it, false)
}

func (app *App) apDeliverArticleWithResend(it *ContentItem, resend bool) {
	if !app.blogCfg.HasPlugin("fediverse") || it == nil || it.Status != "published" {
		return
	}
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	handle := app.apBlogHandle()
	actorURL := base + "/users/" + handle
	act := app.buildAPCreateActivity(base, actorURL, handle, it)
	if resend {
		suffix := fmt.Sprintf("-%d", time.Now().Unix())
		act["id"] = actorURL + "/activities/" + it.Slug + suffix
		act["published"] = time.Now().UTC().Format(time.RFC3339)
		if obj, ok := act["object"].(map[string]any); ok {
			obj["id"] = actorURL + "/notes/" + it.Slug + suffix
			obj["published"] = act["published"]
		}
	}
	if db, err := app.openFediverseDB(); err == nil {
		if raw, err := json.Marshal(act); err == nil {
			actID, _ := act["id"].(string)
			_, _ = db.Exec(`INSERT OR REPLACE INTO ap_outbox (activity_id, type, object_json) VALUES (?, 'Create', ?)`, actID, string(raw))
		}
		_ = db.Close()
	}
	followers := app.loadAPFollowers()
	for _, f := range followers {
		if inbox := f["inbox"]; inbox != "" {
			if err := app.signAndSendAPBlog(actorURL, inbox, act); err != nil {
				log.Printf("apDeliverArticle error (%s -> %s): %v", it.Slug, inbox, err)
			}
		}
	}
}

func (app *App) apDeleteArticle(slug string) {
	if !app.blogCfg.HasPlugin("fediverse") || strings.TrimSpace(slug) == "" {
		return
	}
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	handle := app.apBlogHandle()
	actorURL := base + "/users/" + handle

	noteIDs := map[string]bool{
		actorURL + "/notes/" + slug: true,
	}
	if db, err := app.openFediverseDB(); err == nil {
		if rows, err := db.Query(`SELECT activity_id, object_json FROM ap_outbox WHERE type = 'Create' AND (activity_id LIKE ? OR activity_id LIKE ?)`, "%/activities/"+slug, "%/activities/"+slug+"-%"); err == nil {
			for rows.Next() {
				var actID, objJSON string
				if rows.Scan(&actID, &objJSON) == nil {
					var act map[string]any
					if json.Unmarshal([]byte(objJSON), &act) == nil {
						if obj, ok := act["object"].(map[string]any); ok {
							if nid, ok := obj["id"].(string); ok && nid != "" {
								noteIDs[nid] = true
							}
						}
					}
				}
			}
			_ = rows.Close()
		}
		_, _ = db.Exec(`DELETE FROM ap_outbox WHERE type = 'Create' AND (activity_id LIKE ? OR activity_id LIKE ?)`, "%/activities/"+slug, "%/activities/"+slug+"-%")
		_ = db.Close()
	}

	followers := app.loadAPFollowers()
	for nid := range noteIDs {
		delAct := map[string]any{
			"@context": "https://www.w3.org/ns/activitystreams",
			"id":       fmt.Sprintf("%s#delete-%s-%d", actorURL, slug, time.Now().UnixNano()),
			"type":     "Delete",
			"actor":    actorURL,
			"to":       []string{"https://www.w3.org/ns/activitystreams#Public"},
			"object": map[string]any{
				"id":   nid,
				"type": "Tombstone",
			},
		}
		for _, f := range followers {
			if inbox := f["inbox"]; inbox != "" {
				if err := app.signAndSendAPBlog(actorURL, inbox, delAct); err != nil {
					log.Printf("apDeleteArticle error (%s -> %s): %v", slug, inbox, err)
				}
			}
		}
	}
}

func (app *App) withPostExtras(r *http.Request, post *ContentItem, postType string) *ContentItem {
	rendered := app.withKutpodPlayer(post)
	if rendered == nil {
		return nil
	}
	if postType == "articles" && app.blogCfg != nil && app.blogCfg.TOCEnabled {
		cp := *rendered
		body := cp.RenderedHTML
		if body == "" {
			body = cp.Content
		}
		withTOC := injectTOC(body, app.blogCfg)
		cp.RenderedHTML = withTOC
		cp.Content = withTOC
		rendered = &cp
	}
	{
		body := rendered.RenderedHTML
		if body == "" {
			body = rendered.Content
		}
		if strings.Contains(body, "kutblog-gallery") {
			cp := *rendered
			withGal := injectGalleryAssets(body)
			cp.RenderedHTML = withGal
			cp.Content = withGal
			rendered = &cp
		}
	}
	if postType != "articles" || rendered.MastodonURL != "" || !app.blogCfg.HasPlugin("fediverse") {
		return rendered
	}
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	if base == "" && r != nil && r.Host != "" {
		scheme := "https"
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "" {
			scheme = "http"
		} else if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
			scheme = p
		}
		base = scheme + "://" + r.Host
	}
	cp := *rendered
	cp.MastodonURL = base + "/users/" + app.apBlogHandle() + "/notes/" + cp.Slug
	return &cp
}

func apExtractObjectID(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		if id, ok := x["id"].(string); ok {
			return strings.TrimSpace(id)
		}
	}
	return ""
}

func (app *App) apFetchActorInfo(actorURL string) (name, fullHandle, inbox, avatar string) {
	u, err := url.Parse(actorURL)
	host := ""
	if err == nil {
		host = u.Host
	}
	name = "usuario"
	fullHandle = "@" + name
	if host != "" {
		fullHandle += "@" + host
	}
	req, err := http.NewRequest(http.MethodGet, actorURL, nil)
	if err != nil {
		return
	}
	req.Header.Set("Accept", `application/activity+json, application/ld+json; profile="https://www.w3.org/ns/activitystreams", application/json`)
	req.Header.Set("User-Agent", "KutBlog/1.0")
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	var info map[string]any
	if json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&info) != nil {
		return
	}
	if pref, ok := info["preferredUsername"].(string); ok && pref != "" {
		name = pref
		fullHandle = "@" + pref
		if host != "" {
			fullHandle += "@" + host
		}
	}
	if n, ok := info["name"].(string); ok && strings.TrimSpace(n) != "" {
		name = strings.TrimSpace(n)
	}
	if ib, ok := info["inbox"].(string); ok {
		inbox = strings.TrimSpace(ib)
	}
	avatar = apExtractIconURL(info["icon"])
	return
}

func apExtractIconURL(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		if av, ok := x["url"].(string); ok {
			return strings.TrimSpace(av)
		}
	case []any:
		for _, item := range x {
			if u := apExtractIconURL(item); u != "" {
				return u
			}
		}
	}
	return ""
}

func (app *App) addAPFollowerFull(actor, handle, inbox, name, avatar string) {
	db, err := app.openFediverseDB()
	if err != nil {
		return
	}
	defer db.Close()
	_, _ = db.Exec(`INSERT OR REPLACE INTO ap_followers (actor_url, handle, inbox, name, avatar) VALUES (?, ?, ?, ?, ?)`,
		actor, handle, inbox, name, avatar)
}

func (app *App) addAPInteraction(noteID, actorURL, kind string) {
	db, err := app.openFediverseDB()
	if err != nil {
		return
	}
	defer db.Close()
	_, _ = db.Exec(`INSERT OR IGNORE INTO ap_interactions (note_id, actor_url, type) VALUES (?, ?, ?)`,
		noteID, actorURL, kind)
}

func (app *App) removeAPInteraction(noteID, actorURL, kind string) {
	db, err := app.openFediverseDB()
	if err != nil {
		return
	}
	defer db.Close()
	_, _ = db.Exec(`DELETE FROM ap_interactions WHERE note_id = ? AND actor_url = ? AND type = ?`,
		noteID, actorURL, kind)
}

func (app *App) deleteAPComment(commentID string) {
	db, err := app.openFediverseDB()
	if err != nil {
		return
	}
	defer db.Close()
	_, _ = db.Exec(`DELETE FROM ap_comments WHERE id = ?`, commentID)
}

var (
	reAPScriptStyle   = regexp.MustCompile(`(?is)<(script|style|iframe|object|embed)[^>]*>.*?</(script|style|iframe|object|embed)>`)
	reAPEventAttr     = regexp.MustCompile(`(?is)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	reAPJSProto       = regexp.MustCompile(`(?is)javascript\s*:`)
	reAPLeadingPTag   = regexp.MustCompile(`(?is)^\s*<p[^>]*>\s*`)
	reAPLeadingHCard  = regexp.MustCompile(`(?is)^<span[^>]*class="[^"]*h-card[^"]*"[^>]*>.*?</span>\s*`)
	reAPLeadingAnchor = regexp.MustCompile(`(?is)^<a[^>]*>.*?</a>\s*`)
	reAPHTMLTags      = regexp.MustCompile(`(?is)<[^>]+>`)
	reAPEmptyLeadP    = regexp.MustCompile(`(?is)^\s*<p[^>]*>\s*</p>\s*`)
)

func apStripLeadingBlogMention(raw, handle string) string {
	s := strings.TrimSpace(raw)
	if s == "" || handle == "" {
		return s
	}
	leadP := ""
	if loc := reAPLeadingPTag.FindStringIndex(s); loc != nil {
		leadP = s[loc[0]:loc[1]]
		s = s[loc[1]:]
	}
	target := "@" + strings.ToLower(handle)
	for {
		matched := false
		for _, re := range []*regexp.Regexp{reAPLeadingHCard, reAPLeadingAnchor} {
			if m := re.FindString(s); m != "" {
				txt := strings.ToLower(strings.TrimSpace(reAPHTMLTags.ReplaceAllString(m, "")))
				if txt == target || strings.HasPrefix(txt, target+"@") {
					s = strings.TrimSpace(strings.TrimPrefix(s[len(m):], "&nbsp;"))
					matched = true
					break
				}
			}
		}
		if !matched {
			break
		}
	}
	rePlain := regexp.MustCompile(`(?i)^@` + regexp.QuoteMeta(handle) + `(?:@[a-z0-9.-]+)?(?:\s|&nbsp;)*`)
	s = rePlain.ReplaceAllString(s, "")
	out := leadP + strings.TrimSpace(s)
	out = reAPEmptyLeadP.ReplaceAllString(out, "")
	return strings.TrimSpace(out)
}

func apSanitizeCommentHTML(raw string) string {
	s := reAPScriptStyle.ReplaceAllString(raw, "")
	s = reAPEventAttr.ReplaceAllString(s, "")
	s = reAPJSProto.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

func (app *App) handleAPIncomingNote(actorURL, senderActor string, note map[string]any) {
	inReplyTo, _ := note["inReplyTo"].(string)
	if inReplyTo == "" {
		return
	}
	notePrefix := actorURL + "/notes/"
	postSlug := ""
	inReplyToComment := ""
	depth := 0

	if strings.HasPrefix(inReplyTo, notePrefix) {
		cand := strings.TrimPrefix(inReplyTo, notePrefix)
		if app.store.Get("articles", cand) != nil {
			postSlug = cand
		} else if idx := strings.LastIndex(cand, "-"); idx > 0 && app.store.Get("articles", cand[:idx]) != nil {
			postSlug = cand[:idx]
		} else {
			postSlug = cand
		}
	} else {
		db, err := app.openFediverseDB()
		if err == nil {
			var pSlug string
			var pDepth int
			if err := db.QueryRow(`SELECT post_slug, depth FROM ap_comments WHERE id = ?`, inReplyTo).Scan(&pSlug, &pDepth); err == nil {
				postSlug = pSlug
				inReplyToComment = inReplyTo
				depth = pDepth + 1
			}
			db.Close()
		}
	}
	if postSlug == "" {
		return
	}

	noteID, _ := note["id"].(string)
	if noteID == "" {
		return
	}
	contentRaw, _ := note["content"].(string)
	published, _ := note["published"].(string)
	if published == "" {
		published = time.Now().UTC().Format(time.RFC3339)
	}
	authorName, authorHandle, _, authorAvatar := app.apFetchActorInfo(senderActor)
	cleanContent := apSanitizeCommentHTML(contentRaw)

	db, err := app.openFediverseDB()
	if err != nil {
		return
	}
	defer db.Close()
	_, _ = db.Exec(`INSERT OR REPLACE INTO ap_comments (id, post_slug, actor_url, author_name, author_username, author_avatar, content, published_at, in_reply_to, depth) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		noteID, postSlug, senderActor, authorName, authorHandle, authorAvatar, cleanContent, published, inReplyToComment, depth)
}

func (app *App) apGetCommentsAndStats(base, handle, slug string) ([]map[string]any, int, int) {
	db, err := app.openFediverseDB()
	if err != nil {
		return nil, 0, 0
	}
	defer db.Close()

	var comments []map[string]any
	rows, err := db.Query(`SELECT id, actor_url, author_name, author_username, COALESCE(author_avatar,''), content, published_at, COALESCE(in_reply_to,''), depth FROM ap_comments WHERE post_slug = ? ORDER BY published_at ASC`, slug)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, actorURL, aName, aUser, aAvatar, content, pub, replyTo string
			var depth int
			if rows.Scan(&id, &actorURL, &aName, &aUser, &aAvatar, &content, &pub, &replyTo, &depth) == nil {
				comments = append(comments, map[string]any{
					"id":          id,
					"url":         id,
					"content":     apStripLeadingBlogMention(content, handle),
					"created_at":  pub,
					"author_name": aName,
					"author_acct": strings.TrimPrefix(aUser, "@"),
					"author_url":  actorURL,
					"avatar":      aAvatar,
					"depth":       depth,
					"in_reply_to": replyTo,
				})
			}
		}
	}
	if comments == nil {
		comments = []map[string]any{}
	}

	noteID := strings.TrimRight(base, "/") + "/users/" + handle + "/notes/" + slug
	var favs, reblogs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM ap_interactions WHERE (note_id = ? OR note_id LIKE ?) AND type = 'like'`, noteID, noteID+"-%").Scan(&favs)
	_ = db.QueryRow(`SELECT COUNT(*) FROM ap_interactions WHERE (note_id = ? OR note_id LIKE ?) AND type = 'announce'`, noteID, noteID+"-%").Scan(&reblogs)
	return comments, favs, reblogs
}
