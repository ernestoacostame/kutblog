package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/smtp"
	"os"
	"path/filepath"
	"strings"
)

type SMTPConfig struct {
	Enabled   bool   `json:"enabled"`
	Host      string `json:"host"`
	Port      string `json:"port"`
	User      string `json:"user"`
	Pass      string `json:"pass"`
	FromEmail string `json:"from_email"`
	FromName  string `json:"from_name"`
}

func (app *App) sendNewsletterBroadcast(subject, bodyHTML string, subs []map[string]any) (int, error) {
	b, err := os.ReadFile(filepath.Join(app.svcCfg.DataDir, "config.json"))
	if err != nil {
		return 0, err
	}
	var raw struct {
		SMTP SMTPConfig `json:"smtp"`
	}
	_ = json.Unmarshal(b, &raw)
	if raw.SMTP.Host == "" {
		return 0, fmt.Errorf("SMTP no configurado en config.json")
	}
	if raw.SMTP.Port == "" {
		raw.SMTP.Port = "587"
	}
	from := raw.SMTP.FromEmail
	if from == "" {
		from = raw.SMTP.User
	}
	addr := raw.SMTP.Host + ":" + raw.SMTP.Port
	var auth smtp.Auth
	if raw.SMTP.User != "" {
		auth = smtp.PlainAuth("", raw.SMTP.User, raw.SMTP.Pass, raw.SMTP.Host)
	}
	sent := 0
	for _, s := range subs {
		status, _ := s["status"].(string)
		em, _ := s["email"].(string)
		if status != "confirmed" || !strings.Contains(em, "@") {
			continue
		}
		msg := fmt.Sprintf("From: %s <%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s",
			raw.SMTP.FromName, from, em, subject, bodyHTML)
		if err := smtp.SendMail(addr, auth, from, []string{em}, []byte(msg)); err == nil {
			sent++
		}
	}
	return sent, nil
}

func (app *App) runSearchReplace(findStr, replaceStr string) (int, error) {
	if findStr == "" {
		return 0, nil
	}
	updated := 0
	for _, ct := range []string{"articles", "pages"} {
		dir := app.store.typeDir(ct)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			fp := filepath.Join(dir, e.Name())
			b, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			var item ContentItem
			if json.Unmarshal(b, &item) != nil {
				continue
			}
			if strings.Contains(item.Content, findStr) || strings.Contains(item.Title, findStr) {
				item.Title = strings.ReplaceAll(item.Title, findStr, replaceStr)
				item.Content = strings.ReplaceAll(item.Content, findStr, replaceStr)
				if _, err := app.store.Save(ct, &item, item.Slug); err == nil {
					updated++
				}
			}
		}
	}
	return updated, nil
}

type wpRSS struct {
	Channel struct {
		Items []struct {
			Title    string `xml:"title"`
			PostName string `xml:"post_name"`
			PostType string `xml:"post_type"`
			Status   string `xml:"status"`
			PubDate  string `xml:"pubDate"`
			Encoded  string `xml:"encoded"`
		} `xml:"item"`
	} `xml:"channel"`
}

func (app *App) importWordPressWXR(r *http.Request) (int, error) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		return 0, err
	}
	f, _, err := r.FormFile("wxr")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var doc wpRSS
	if err := xml.NewDecoder(f).Decode(&doc); err != nil {
		return 0, err
	}
	cnt := 0
	for _, it := range doc.Channel.Items {
		if it.PostType != "" && it.PostType != "post" && it.PostType != "page" {
			continue
		}
		ct := "articles"
		if it.PostType == "page" {
			ct = "pages"
		}
		st := "draft"
		if it.Status == "publish" {
			st = "published"
		}
		slug := it.PostName
		if slug == "" {
			slug = slugFromTitle(it.Title)
		}
		item := &ContentItem{
			Title:   it.Title,
			Slug:    slug,
			Status:  st,
			Content: it.Encoded,
		}
		if _, err := app.store.Save(ct, item, ""); err == nil {
			cnt++
		}
	}
	return cnt, nil
}
