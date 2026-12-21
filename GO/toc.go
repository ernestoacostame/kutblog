package main

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

var (
	reTOCHeading   = regexp.MustCompile(`(?is)<(h[2-4])(\b[^>]*)>(.*?)</(h[2-4])>`)
	reTOCAttrID    = regexp.MustCompile(`(?i)\bid\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reTOCTags      = regexp.MustCompile(`<[^>]+>`)
	reTOCSpaces    = regexp.MustCompile(`\s+`)
	reTOCNonAlnum  = regexp.MustCompile(`[^a-z0-9]+`)
)

func tocSlugify(text string) string {
	s := strings.ToLower(strings.TrimSpace(text))
	replacer := strings.NewReplacer(
		"á", "a", "à", "a", "ä", "a", "â", "a", "ã", "a", "å", "a",
		"é", "e", "è", "e", "ë", "e", "ê", "e",
		"í", "i", "ì", "i", "ï", "i", "î", "i",
		"ó", "o", "ò", "o", "ö", "o", "ô", "o", "õ", "o", "ø", "o",
		"ú", "u", "ù", "u", "ü", "u", "û", "u",
		"ñ", "n", "ç", "c", "ý", "y", "ÿ", "y",
	)
	s = replacer.Replace(s)
	s = reTOCNonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "section"
	}
	return s
}

type tocItem struct {
	level int
	id    string
	title string
}

const kutblogTOCCSS = `<style id="kutblog-toc-css">
html{scroll-behavior:smooth}
.prose h2[id],.prose h3[id],.prose h4[id]{scroll-margin-top:2rem}
.kutblog-toc{margin:0 0 1.75rem 0;padding:0.7rem 1.05rem;border:1px solid var(--border,rgba(128,128,128,.24));border-radius:8px;background:var(--surface,var(--card-bg,rgba(128,128,128,.05)));font-size:.93rem;line-height:1.55}
.kutblog-toc summary{display:flex;align-items:center;gap:.45rem;cursor:pointer;font-weight:600;list-style:none;user-select:none;color:inherit}
.kutblog-toc summary::-webkit-details-marker{display:none}
.kutblog-toc .toc-chevron{display:inline-flex;align-items:center;transition:transform .18s ease;opacity:.7}
.kutblog-toc[open] .toc-chevron{transform:rotate(90deg)}
.kutblog-toc .inner{margin-top:.55rem;padding-top:.45rem;border-top:1px solid var(--border,rgba(128,128,128,.16))}
.kutblog-toc nav ul{margin:0;padding-left:1.15rem;list-style:disc}
.kutblog-toc nav>ul{padding-left:1.1rem}
.kutblog-toc nav li{margin:.24rem 0}
.kutblog-toc nav ul ul{margin:.2rem 0 .25rem 0;list-style:circle}
.kutblog-toc nav a{color:inherit;text-decoration:none;opacity:.85;transition:opacity .15s ease,color .15s ease}
.kutblog-toc nav a:hover{opacity:1;text-decoration:underline;text-underline-offset:3px;color:var(--accent,var(--primary,inherit))}
</style>`

func injectTOC(bodyHTML string, cfg *BlogConfig) string {
	if cfg == nil || !cfg.TOCEnabled || bodyHTML == "" {
		return bodyHTML
	}
	if strings.Contains(bodyHTML, `id="TableOfContents"`) || strings.Contains(bodyHTML, `class="toc`) {
		return bodyHTML
	}

	minHeadings := cfg.TOCMinHeadings
	if minHeadings < 2 {
		minHeadings = 2
	}

	var items []tocItem
	usedIDs := map[string]bool{}

	var out strings.Builder
	lastIdx := 0
	for _, loc := range reTOCHeading.FindAllStringSubmatchIndex(bodyHTML, -1) {
		fullStart, fullEnd := loc[0], loc[1]
		openTag := strings.ToLower(bodyHTML[loc[2]:loc[3]])
		closeTag := strings.ToLower(bodyHTML[loc[8]:loc[9]])
		if openTag != closeTag {
			continue
		}
		attrs := bodyHTML[loc[4]:loc[5]]
		inner := bodyHTML[loc[6]:loc[7]]

		plain := html.UnescapeString(reTOCTags.ReplaceAllString(inner, ""))
		plain = strings.TrimSpace(reTOCSpaces.ReplaceAllString(plain, " "))
		if plain == "" {
			continue
		}

		var id string
		if m := reTOCAttrID.FindStringSubmatch(attrs); len(m) >= 3 {
			if strings.TrimSpace(m[1]) != "" {
				id = strings.TrimSpace(m[1])
			} else if strings.TrimSpace(m[2]) != "" {
				id = strings.TrimSpace(m[2])
			}
		}
		if id == "" {
			base := tocSlugify(plain)
			id = base
			n := 2
			for usedIDs[id] {
				id = fmt.Sprintf("%s-%d", base, n)
				n++
			}
			attrs += fmt.Sprintf(` id="%s"`, html.EscapeString(id))
		}
		usedIDs[id] = true
		lvl, _ := strconv.Atoi(openTag[1:])
		items = append(items, tocItem{level: lvl, id: id, title: plain})

		out.WriteString(bodyHTML[lastIdx:fullStart])
		out.WriteString("<" + openTag + attrs + ">" + inner + "</" + openTag + ">")
		lastIdx = fullEnd
	}
	out.WriteString(bodyHTML[lastIdx:])

	if len(items) < minHeadings {
		return bodyHTML
	}

	minFound := items[0].level
	for _, it := range items {
		if it.level < minFound {
			minFound = it.level
		}
	}

	var nav strings.Builder
	nav.WriteString("<ul>\n")
	stack := []int{minFound}
	firstItem := true

	for _, it := range items {
		lvl := it.level
		if lvl < minFound {
			lvl = minFound
		}
		top := stack[len(stack)-1]
		if lvl > top {
			for stack[len(stack)-1] < lvl {
				nav.WriteString("\n<ul>\n")
				stack = append(stack, stack[len(stack)-1]+1)
			}
		} else if lvl < top {
			for len(stack) > 1 && stack[len(stack)-1] > lvl {
				nav.WriteString("</li>\n</ul>\n")
				stack = stack[:len(stack)-1]
			}
			nav.WriteString("</li>\n")
		} else if !firstItem {
			nav.WriteString("</li>\n")
		}
		firstItem = false
		nav.WriteString(`<li><a href="#` + html.EscapeString(it.id) + `">` + html.EscapeString(it.title) + `</a>`)
	}
	for len(stack) > 1 {
		nav.WriteString("</li>\n</ul>\n")
		stack = stack[:len(stack)-1]
	}
	if !firstItem {
		nav.WriteString("</li>\n")
	}
	nav.WriteString("</ul>")

	title := "Tabla de contenidos"
	if strings.EqualFold(cfg.Language, "en") {
		title = "Table of Contents"
	}
	openAttr := ""
	if cfg.TOCOpen {
		openAttr = " open"
	}
	titleEsc := html.EscapeString(title)

	tocHTML := kutblogTOCCSS + "\n" +
		`<details class="toc kutblog-toc"` + openAttr + `>` + "\n" +
		`  <summary accesskey="c" title="` + titleEsc + ` (Alt + C)">` + "\n" +
		`    <span class="toc-chevron" aria-hidden="true"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 18 15 12 9 6"></polyline></svg></span>` + "\n" +
		`    <span class="toc-title">` + titleEsc + `</span>` + "\n" +
		`  </summary>` + "\n" +
		`  <div class="inner">` + "\n" +
		`    <nav id="TableOfContents" aria-label="` + titleEsc + `">` + "\n" +
		nav.String() + "\n" +
		`    </nav>` + "\n" +
		`  </div>` + "\n" +
		`</details>` + "\n"

	return tocHTML + out.String()
}
