package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var apMu sync.Mutex

type apKeypair struct {
	PublicPEM  string `json:"public_pem"`
	PrivatePEM string `json:"private_pem"`
}

func (app *App) ensureBlogKeypair() (pubPEM, privPEM string, err error) {
	apMu.Lock()
	defer apMu.Unlock()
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
	fp := filepath.Join(app.svcCfg.DataDir, "content", "fediverse_followers.json")
	var list []map[string]string
	if b, err := os.ReadFile(fp); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	return list
}

func (app *App) saveAPFollowers(list []map[string]string) {
	fp := filepath.Join(app.svcCfg.DataDir, "content", "fediverse_followers.json")
	_ = os.MkdirAll(filepath.Dir(fp), 0o755)
	out, _ := json.MarshalIndent(list, "", "  ")
	_ = os.WriteFile(fp, out, 0o644)
}

func writeAPJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/activity+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (app *App) apBlogHandle() string {
	if h, ok := app.blogCfg.raw["fediverse_handle"].(string); ok && h != "" {
		return strings.TrimPrefix(strings.Split(h, "@")[0], "@")
	}
	return "blog"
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
	handle := segs[0]
	actorURL := base + "/users/" + handle

	if len(segs) == 1 {
		pubPEM, _, err := app.ensureBlogKeypair()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeAPJSON(w, http.StatusOK, map[string]any{
			"@context": []string{
				"https://www.w3.org/ns/activitystreams",
				"https://w3id.org/security/v1",
			},
			"id":                        actorURL,
			"type":                      "Person",
			"preferredUsername":         handle,
			"name":                      app.blogCfg.SiteTitle,
			"summary":                   app.blogCfg.SiteDesc,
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
		})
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
				apMu.Lock()
				followers := app.loadAPFollowers()
				found := false
				for _, f := range followers {
					if f["actor"] == actor {
						found = true
						break
					}
				}
				if !found {
					inbox := actor + "/inbox"
					followers = append(followers, map[string]string{"actor": actor, "inbox": inbox})
					app.saveAPFollowers(followers)
				}
				apMu.Unlock()
				// Send signed Accept asynchronously
				go app.sendAPAccept(actorURL, actor, act)
			}
		case "Undo":
			if obj, ok := act["object"].(map[string]any); ok && obj["type"] == "Follow" && actor != "" {
				apMu.Lock()
				followers := app.loadAPFollowers()
				var kept []map[string]string
				for _, f := range followers {
					if f["actor"] != actor {
						kept = append(kept, f)
					}
				}
				app.saveAPFollowers(kept)
				apMu.Unlock()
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
		it := app.store.Get("articles", segs[2])
		if it == nil || it.Status != "published" {
			http.NotFound(w, r)
			return
		}
		writeAPJSON(w, http.StatusOK, app.buildAPNote(base, actorURL, handle, it))

	default:
		http.NotFound(w, r)
	}
}

func (app *App) buildAPNote(base, actorURL, handle string, it *ContentItem) map[string]any {
	noteID := actorURL + "/notes/" + it.Slug
	artURL := base + "/article/" + it.Slug
	pub := it.CreatedAt
	if pub == "" {
		pub = time.Now().UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"@context":     "https://www.w3.org/ns/activitystreams",
		"id":           noteID,
		"type":         "Note",
		"published":    pub,
		"attributedTo": actorURL,
		"url":          artURL,
		"content":      fmt.Sprintf("<p><strong>%s</strong></p><p>%s</p><p><a href=\"%s\">%s</a></p>", it.Title, it.PlainExcerpt, artURL, artURL),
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
		return err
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
	if !app.blogCfg.HasPlugin("fediverse") || it == nil || it.Status != "published" {
		return
	}
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	handle := app.apBlogHandle()
	actorURL := base + "/users/" + handle
	act := app.buildAPCreateActivity(base, actorURL, handle, it)
	followers := app.loadAPFollowers()
	for _, f := range followers {
		if inbox := f["inbox"]; inbox != "" {
			_ = app.signAndSendAPBlog(actorURL, inbox, act)
		}
	}
}
