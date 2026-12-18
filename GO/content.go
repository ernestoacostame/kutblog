package main

import (
	"bytes"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

type PodcastMeta struct {
	AudioURL   string `json:"audio_url,omitempty"`
	Duration   string `json:"duration,omitempty"`
	Transcript string `json:"transcript,omitempty"`
}

type ContentItem struct {
	Title         string       `json:"title"`
	Slug          string       `json:"slug"`
	Status        string       `json:"status"`
	Content       string       `json:"content"`
	Excerpt       string       `json:"excerpt,omitempty"`
	FeaturedImage string       `json:"featured_image,omitempty"`
	Categories    []string     `json:"categories,omitempty"`
	Tags          []string     `json:"tags,omitempty"`
	Author        string       `json:"author,omitempty"`
	CreatedAt     string       `json:"created_at"`
	UpdatedAt     string       `json:"updated_at"`
	MastodonURL         string       `json:"mastodon_url,omitempty"`
	KutpodURL           string       `json:"kutpod_url,omitempty"`
	SeriesID            string       `json:"series_id,omitempty"`
	Section             string       `json:"section,omitempty"`
	NewsletterSentAt    string       `json:"newsletter_sent_at,omitempty"`
	NewsletterBroadcast bool         `json:"newsletter_broadcast,omitempty"`
	PodcastMeta         *PodcastMeta `json:"podcast_meta,omitempty"`

	// Computed fields
	RenderedHTML string `json:"-"`
	PlainExcerpt string `json:"-"`
	WordCount    int    `json:"-"`
	SearchText   string `json:"-"`
}

type ContentStore struct {
	dataDir string
	mu      sync.RWMutex
	cache   map[string][]*ContentItem
	md      goldmark.Markdown
}

var (
	reNonAlnum   = regexp.MustCompile(`[^a-z0-9]+`)
	reValidSlug  = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	reHTMLTags   = regexp.MustCompile(`<[^>]*>`)
	reWhitespace = regexp.MustCompile(`\s+`)
)

func NewContentStore(dataDir string) *ContentStore {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Table, extension.Strikethrough),
		goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
	)
	return &ContentStore{
		dataDir: dataDir,
		cache:   make(map[string][]*ContentItem),
		md:      md,
	}
}

func slugFromTitle(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	repl := strings.NewReplacer(
		"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
		"à", "a", "è", "e", "ì", "i", "ò", "o", "ù", "u",
	)
	s = repl.Replace(s)
	s = reNonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "untitled"
	}
	return s
}

func (cs *ContentStore) typeDir(contentType string) string {
	return filepath.Join(cs.dataDir, "content", contentType)
}

func (cs *ContentStore) Invalidate(contentType string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if contentType == "" {
		cs.cache = make(map[string][]*ContentItem)
	} else {
		delete(cs.cache, contentType)
	}
}

func (cs *ContentStore) renderBody(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	// If content already starts with an HTML block tag, keep as HTML
	if strings.HasPrefix(trimmed, "<p>") || strings.HasPrefix(trimmed, "<div") ||
		strings.HasPrefix(trimmed, "<h1") || strings.HasPrefix(trimmed, "<h2") ||
		strings.HasPrefix(trimmed, "<figure") || strings.HasPrefix(trimmed, "<!--") {
		return raw
	}
	var buf bytes.Buffer
	if err := cs.md.Convert([]byte(raw), &buf); err != nil {
		return raw
	}
	return buf.String()
}

func (cs *ContentStore) enrich(item *ContentItem) {
	item.RenderedHTML = cs.renderBody(item.Content)
	exSrc := item.Excerpt
	if strings.TrimSpace(exSrc) == "" {
		exSrc = item.RenderedHTML
	}
	plain := strings.TrimSpace(reWhitespace.ReplaceAllString(html.UnescapeString(reHTMLTags.ReplaceAllString(exSrc, " ")), " "))
	runes := []rune(plain)
	if len(runes) > 300 {
		item.PlainExcerpt = string(runes[:300]) + "…"
	} else {
		item.PlainExcerpt = plain
	}
	bodyPlain := reHTMLTags.ReplaceAllString(item.RenderedHTML, " ")
	item.WordCount = len(strings.Fields(bodyPlain))
	var sb strings.Builder
	sb.WriteString(strings.ToLower(item.Title))
	sb.WriteByte(' ')
	sb.WriteString(strings.ToLower(plain))
	sb.WriteByte(' ')
	sb.WriteString(strings.ToLower(bodyPlain))
	if item.PodcastMeta != nil && item.PodcastMeta.Transcript != "" {
		sb.WriteByte(' ')
		sb.WriteString(strings.ToLower(item.PodcastMeta.Transcript))
	}
	item.SearchText = sb.String()
}

func (cs *ContentStore) loadAll(contentType string) ([]*ContentItem, error) {
	cs.mu.RLock()
	if items, ok := cs.cache[contentType]; ok {
		cs.mu.RUnlock()
		return items, nil
	}
	cs.mu.RUnlock()

	dir := cs.typeDir(contentType)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []*ContentItem{}, nil
		}
		return nil, err
	}

	now := time.Now()
	var items []*ContentItem
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		fp := filepath.Join(dir, ent.Name())
		b, err := os.ReadFile(fp)
		if err != nil {
			continue
		}
		var item ContentItem
		if err := json.Unmarshal(b, &item); err != nil {
			continue
		}
		if item.Slug == "" {
			item.Slug = strings.TrimSuffix(ent.Name(), ".json")
		}
		if item.Status == "" {
			item.Status = "draft"
		}
		// Auto-publish scheduled posts whose CreatedAt <= now
		if contentType == "articles" && item.Status == "scheduled" {
			if ts, err := time.Parse(time.RFC3339, item.CreatedAt); err == nil && !ts.After(now) {
				item.Status = "published"
				if out, err := json.MarshalIndent(&item, "", "    "); err == nil {
					_ = os.WriteFile(fp, out, 0o644)
				}
			}
		}
		cs.enrich(&item)
		items = append(items, &item)
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].CreatedAt > items[j].CreatedAt
	})

	cs.mu.Lock()
	cs.cache[contentType] = items
	cs.mu.Unlock()
	return items, nil
}

func (cs *ContentStore) List(contentType string, publishedOnly bool, page, perPage int) ([]*ContentItem, int, int) {
	all, _ := cs.loadAll(contentType)
	var filtered []*ContentItem
	for _, it := range all {
		if publishedOnly && it.Status != "published" {
			continue
		}
		filtered = append(filtered, it)
	}
	total := len(filtered)
	if perPage <= 0 {
		perPage = 10
	}
	if page <= 0 {
		page = 1
	}
	pages := (total + perPage - 1) / perPage
	if pages == 0 {
		pages = 1
	}
	start := (page - 1) * perPage
	if start >= total {
		return []*ContentItem{}, total, pages
	}
	end := start + perPage
	if end > total {
		end = total
	}
	return filtered[start:end], total, pages
}

func (cs *ContentStore) Get(contentType, slug string) *ContentItem {
	if !reValidSlug.MatchString(slug) {
		return nil
	}
	all, _ := cs.loadAll(contentType)
	for _, it := range all {
		if it.Slug == slug {
			return it
		}
	}
	return nil
}

func (cs *ContentStore) Search(query string) []*ContentItem {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	all, _ := cs.loadAll("articles")
	var out []*ContentItem
	for _, it := range all {
		if it.Status == "published" && strings.Contains(it.SearchText, q) {
			out = append(out, it)
		}
	}
	return out
}

func (cs *ContentStore) FilterByTaxonomy(kind, rawSlug string, page, perPage int) ([]*ContentItem, int, int, string) {
	all, _ := cs.loadAll("articles")
	targetSlug := slugFromTitle(rawSlug)
	targetLower := strings.ToLower(rawSlug)
	display := rawSlug

	var filtered []*ContentItem
	for _, it := range all {
		if it.Status != "published" {
			continue
		}
		list := it.Categories
		if kind == "tag" {
			list = it.Tags
		}
		matched := false
		for _, v := range list {
			if v == rawSlug || strings.ToLower(v) == targetLower || slugFromTitle(v) == targetSlug {
				display = v
				matched = true
				break
			}
		}
		if matched {
			filtered = append(filtered, it)
		}
	}
	total := len(filtered)
	pages := (total + perPage - 1) / perPage
	if pages == 0 {
		pages = 1
	}
	start := (page - 1) * perPage
	if start >= total {
		return []*ContentItem{}, total, pages, display
	}
	end := start + perPage
	if end > total {
		end = total
	}
	return filtered[start:end], total, pages, display
}

func (cs *ContentStore) Save(contentType string, item *ContentItem, originalSlug string) (string, error) {
	dir := cs.typeDir(contentType)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	slug := item.Slug
	if slug == "" {
		slug = slugFromTitle(item.Title)
	}
	slug = slugFromTitle(slug)

	base := slug
	i := 1
	for {
		fp := filepath.Join(dir, slug+".json")
		if _, err := os.Stat(fp); os.IsNotExist(err) || slug == originalSlug || slug == item.Slug {
			break
		}
		slug = base + "-" + string(rune('0'+i))
		i++
	}

	if originalSlug != "" && originalSlug != slug {
		_ = os.Remove(filepath.Join(dir, originalSlug+".json"))
	}

	now := time.Now().UTC().Format(time.RFC3339)
	item.Slug = slug
	item.UpdatedAt = now
	if item.CreatedAt == "" {
		item.CreatedAt = now
	}
	if item.Status == "" {
		item.Status = "draft"
	}

	// Backup before write
	bdir := filepath.Join(cs.dataDir, "cache", "content_backups", contentType)
	_ = os.MkdirAll(bdir, 0o755)
	if b, err := json.MarshalIndent(item, "", "    "); err == nil {
		_ = os.WriteFile(filepath.Join(bdir, slug+"_"+time.Now().Format("2006-01-02_15-04-05")+".json"), b, 0o644)
		fp := filepath.Join(dir, slug+".json")
		tmp := fp + ".tmp"
		if err := os.WriteFile(tmp, b, 0o644); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, fp); err != nil {
			return "", err
		}
	}
	cs.Invalidate(contentType)
	return slug, nil
}

func (cs *ContentStore) Delete(contentType, slug string) error {
	if !reValidSlug.MatchString(slug) {
		return os.ErrInvalid
	}
	err := os.Remove(filepath.Join(cs.typeDir(contentType), slug+".json"))
	cs.Invalidate(contentType)
	return err
}
