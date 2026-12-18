package main

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func parseRFC3339OrNow(s string) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Now().UTC()
}

func writeCachedXML(w http.ResponseWriter, r *http.Request, contentType, body string) {
	sum := md5.Sum([]byte(body))
	etag := fmt.Sprintf(`"%s"`, hex.EncodeToString(sum[:]))
	w.Header().Set("Cache-Control", "public, max-age=600")
	w.Header().Set("ETag", etag)
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && inm == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write([]byte(body))
}

func (app *App) handleRSS(w http.ResponseWriter, r *http.Request) {
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	if base == "" {
		scheme := "https"
		if r.Header.Get("X-Forwarded-Proto") == "http" {
			scheme = "http"
		}
		base = scheme + "://" + r.Host
	}
	items, _, _ := app.store.List("articles", true, 1, app.blogCfg.RSSPostsLimit)

	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	sb.WriteString(`<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">` + "\n")
	sb.WriteString("  <channel>\n")
	sb.WriteString("    <title>" + xmlEscape(app.blogCfg.SiteTitle) + "</title>\n")
	sb.WriteString("    <link>" + xmlEscape(base+"/") + "</link>\n")
	sb.WriteString("    <description>" + xmlEscape(app.blogCfg.Tagline) + "</description>\n")
	sb.WriteString("    <language>es</language>\n")
	sb.WriteString("    <lastBuildDate>" + time.Now().UTC().Format(time.RFC1123Z) + "</lastBuildDate>\n")
	sb.WriteString(`    <atom:link href="` + xmlEscape(base+"/rss.xml") + `" rel="self" type="application/rss+xml"/>` + "\n")
	sb.WriteString("    <generator>KutBlog Go</generator>\n")

	for _, post := range items {
		postURL := base + "/article/" + url.PathEscape(post.Slug)
		pub := parseRFC3339OrNow(post.CreatedAt).UTC().Format(time.RFC1123Z)
		bodyCDATA := strings.ReplaceAll(post.RenderedHTML, "]]>", "]]]]><![CDATA[>")
		sb.WriteString("    <item>\n")
		sb.WriteString("      <title>" + xmlEscape(post.Title) + "</title>\n")
		sb.WriteString("      <link>" + xmlEscape(postURL) + "</link>\n")
		sb.WriteString(`      <guid isPermaLink="true">` + xmlEscape(postURL) + "</guid>\n")
		sb.WriteString("      <pubDate>" + pub + "</pubDate>\n")
		sb.WriteString("      <description>" + xmlEscape(post.PlainExcerpt) + "</description>\n")
		sb.WriteString("      <content:encoded><![CDATA[" + bodyCDATA + "]]></content:encoded>\n")
		for _, cat := range post.Categories {
			sb.WriteString("      <category>" + xmlEscape(cat) + "</category>\n")
		}
		if post.FeaturedImage != "" {
			sb.WriteString(`      <enclosure url="` + xmlEscape(post.FeaturedImage) + `" type="image/jpeg" length="0"/>` + "\n")
		}
		sb.WriteString("    </item>\n")
	}

	sb.WriteString("  </channel>\n</rss>\n")
	writeCachedXML(w, r, "application/rss+xml; charset=utf-8", sb.String())
}

func (app *App) handleSitemap(w http.ResponseWriter, r *http.Request) {
	base := strings.TrimRight(app.blogCfg.BaseURL, "/")
	if base == "" {
		base = "https://" + r.Host
	}
	articles, _, _ := app.store.List("articles", true, 1, 9999)
	pages, _, _ := app.store.List("pages", true, 1, 999)

	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	sb.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	sb.WriteString("  <url><loc>" + xmlEscape(base+"/") + "</loc><changefreq>daily</changefreq><priority>1.0</priority></url>\n")
	for _, p := range pages {
		lm := parseRFC3339OrNow(p.UpdatedAt).Format("2006-01-02")
		sb.WriteString("  <url><loc>" + xmlEscape(base+"/page/"+url.PathEscape(p.Slug)) + "</loc><lastmod>" + lm + "</lastmod><changefreq>monthly</changefreq><priority>0.7</priority></url>\n")
	}
	for _, a := range articles {
		lm := parseRFC3339OrNow(a.UpdatedAt).Format("2006-01-02")
		sb.WriteString("  <url><loc>" + xmlEscape(base+"/article/"+url.PathEscape(a.Slug)) + "</loc><lastmod>" + lm + "</lastmod><changefreq>monthly</changefreq><priority>0.8</priority></url>\n")
	}
	sb.WriteString("</urlset>\n")
	writeCachedXML(w, r, "application/xml; charset=utf-8", sb.String())
}
