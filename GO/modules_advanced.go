package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/smtp"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reEmailRelAttr      = regexp.MustCompile(`(?i)\b(src|href)=(["'])(/[^/"'][^"']*)(["'])`)
	reEmailRelMedia     = regexp.MustCompile(`(?i)\bsrc=(["'])((?:media|uploads|api)/[^"']*)(["'])`)
	reEmailImgLazy      = regexp.MustCompile(`(?i)\s+(?:loading|decoding)=["'][^"']*["']`)
	reEmailImgTag       = regexp.MustCompile(`(?i)<img\b([^>]*)>`)
	reEmailStyleAttr    = regexp.MustCompile(`(?i)\bstyle=(["'])([^"']*)(["'])`)
	reEmailCarouselBtn  = regexp.MustCompile(`(?is)<button\b[^>]*class=["'][^"']*kutblog-carousel-(?:btn|dot)[^"']*["'][^>]*>.*?</button>`)
	reEmailCarouselDots = regexp.MustCompile(`(?is)<div\b[^>]*class=["'][^"']*kutblog-carousel-dots[^"']*["'][^>]*>.*?</div>`)
	reEmailGalleryWrap  = regexp.MustCompile(`(?i)<div\b[^>]*class=["'][^"']*kutblog-gallery(?:\s+[^"']*)?["'][^>]*>`)
	reEmailGalleryFig   = regexp.MustCompile(`(?i)<figure\b[^>]*class=["'][^"']*kutblog-gallery-item[^"']*["'][^>]*>`)
	reEmailFigcaption   = regexp.MustCompile(`(?i)<figcaption\b[^>]*>`)
)

func formatNewsletterHTMLForEmail(bodyHTML, baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	out := bodyHTML
	if base != "" {
		out = reEmailRelAttr.ReplaceAllString(out, `$1=$2`+base+`$3$4`)
		out = reEmailRelMedia.ReplaceAllString(out, `src=$1`+base+`/$2$3`)
	}
	// Email clients break or skip lazy-loaded images and JS carousel controls.
	out = reEmailCarouselDots.ReplaceAllString(out, "")
	out = reEmailCarouselBtn.ReplaceAllString(out, "")
	out = reEmailGalleryWrap.ReplaceAllString(out, `<div style="margin:20px 0;">`)
	out = reEmailGalleryFig.ReplaceAllStringFunc(out, func(tag string) string {
		if reEmailStyleAttr.MatchString(tag) {
			return tag
		}
		return `<figure style="margin:0 0 18px 0;padding:0;text-align:center;">`
	})
	out = reEmailFigcaption.ReplaceAllStringFunc(out, func(tag string) string {
		if reEmailStyleAttr.MatchString(tag) {
			return tag
		}
		return `<figcaption style="font-size:13px;color:#a1a1aa;margin-top:6px;text-align:center;">`
	})
	out = reEmailImgTag.ReplaceAllStringFunc(out, func(tag string) string {
		m := reEmailImgTag.FindStringSubmatch(tag)
		if len(m) < 2 {
			return tag
		}
		attrs := reEmailImgLazy.ReplaceAllString(m[1], "")
		if reEmailStyleAttr.MatchString(attrs) {
			attrs = reEmailStyleAttr.ReplaceAllStringFunc(attrs, func(st string) string {
				sm := reEmailStyleAttr.FindStringSubmatch(st)
				if len(sm) < 4 {
					return st
				}
				val := strings.TrimSpace(sm[2])
				if val != "" && !strings.HasSuffix(val, ";") {
					val += ";"
				}
				lower := strings.ToLower(val)
				if !strings.Contains(lower, "max-width") {
					val += "max-width:100%;"
				}
				if !strings.Contains(lower, "height") {
					val += "height:auto;"
				}
				return `style=` + sm[1] + val + sm[3]
			})
		} else {
			attrs += ` style="max-width:100%;height:auto;border-radius:8px;margin:16px auto;display:block;"`
		}
		return "<img" + attrs + ">"
	})
	return out
}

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
		BaseURL string     `json:"base_url"`
		SMTP    SMTPConfig `json:"smtp"`
	}
	_ = json.Unmarshal(b, &raw)
	baseURL := strings.TrimSpace(app.blogCfg.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(raw.BaseURL)
	}
	bodyHTML = formatNewsletterHTMLForEmail(bodyHTML, baseURL)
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
