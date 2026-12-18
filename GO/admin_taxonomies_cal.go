package main

import (
	"encoding/json"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type TaxTerm struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	Count       int    `json:"-"`
	NameJSON    string `json:"-"`
	SlugJSON    string `json:"-"`
	DescJSON    string `json:"-"`
}

type TaxonomiesStore struct {
	Categories map[string]TaxTerm `json:"categories"`
	Tags       map[string]TaxTerm `json:"tags"`
}

func (app *App) loadTaxonomiesStore() TaxonomiesStore {
	ts := TaxonomiesStore{
		Categories: map[string]TaxTerm{},
		Tags:       map[string]TaxTerm{},
	}
	p := filepath.Join(app.svcCfg.DataDir, "content", "taxonomies.json")
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &ts)
		if ts.Categories == nil {
			ts.Categories = map[string]TaxTerm{}
		}
		if ts.Tags == nil {
			ts.Tags = map[string]TaxTerm{}
		}
	}
	return ts
}

func (app *App) saveTaxonomiesStore(ts TaxonomiesStore) error {
	dir := filepath.Join(app.svcCfg.DataDir, "content")
	_ = os.MkdirAll(dir, 0o755)
	b, err := json.MarshalIndent(ts, "", "    ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "taxonomies.json"), b, 0o644)
}

func (app *App) collectAllTerms() (cats []TaxTerm, tags []TaxTerm) {
	ts := app.loadTaxonomiesStore()
	catCounts := map[string]int{}
	tagCounts := map[string]int{}

	for _, ct := range []string{"articles", "pages"} {
		items, _, _ := app.store.List(ct, false, 1, 9999)
		for _, it := range items {
			for _, c := range it.Categories {
				c = strings.TrimSpace(c)
				if c != "" {
					catCounts[c]++
					if _, ok := ts.Categories[c]; !ok {
						ts.Categories[c] = TaxTerm{Name: c, Slug: slugFromTitle(c)}
					}
				}
			}
			for _, tg := range it.Tags {
				tg = strings.TrimSpace(tg)
				if tg != "" {
					tagCounts[tg]++
					if _, ok := ts.Tags[tg]; !ok {
						ts.Tags[tg] = TaxTerm{Name: tg, Slug: slugFromTitle(tg)}
					}
				}
			}
		}
	}

	jsonStr := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b)
	}

	for name, t := range ts.Categories {
		if t.Name == "" {
			t.Name = name
		}
		if t.Slug == "" {
			t.Slug = slugFromTitle(t.Name)
		}
		t.Count = catCounts[name]
		t.NameJSON = jsonStr(t.Name)
		t.SlugJSON = jsonStr(t.Slug)
		t.DescJSON = jsonStr(t.Description)
		cats = append(cats, t)
	}
	for name, t := range ts.Tags {
		if t.Name == "" {
			t.Name = name
		}
		if t.Slug == "" {
			t.Slug = slugFromTitle(t.Name)
		}
		t.Count = tagCounts[name]
		t.NameJSON = jsonStr(t.Name)
		t.SlugJSON = jsonStr(t.Slug)
		t.DescJSON = jsonStr(t.Description)
		tags = append(tags, t)
	}

	sort.Slice(cats, func(i, j int) bool { return strings.ToLower(cats[i].Name) < strings.ToLower(cats[j].Name) })
	sort.Slice(tags, func(i, j int) bool { return strings.ToLower(tags[i].Name) < strings.ToLower(tags[j].Name) })
	return
}

func (app *App) handleAdminTaxonomies(w http.ResponseWriter, r *http.Request, user string) {
	tab := r.URL.Query().Get("tab")
	if tab != "tags" {
		tab = "categories"
	}

	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if csrf := r.FormValue("csrf"); csrf != "" && !app.auth.VerifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/taxonomies.php?tab="+tab+"&err=csrf", http.StatusSeeOther)
			return
		}
		taxType := r.FormValue("tax_type")
		if taxType != "tags" {
			taxType = "categories"
		}
		act := r.FormValue("action")
		ts := app.loadTaxonomiesStore()

		targetMap := ts.Categories
		if taxType == "tags" {
			targetMap = ts.Tags
		}

		replaceInPosts := func(oldName, newName string, removeOnly bool) {
			for _, ct := range []string{"articles", "pages"} {
				items, _, _ := app.store.List(ct, false, 1, 9999)
				for _, it := range items {
					changed := false
					slicePtr := &it.Categories
					if taxType == "tags" {
						slicePtr = &it.Tags
					}
					var next []string
					seen := map[string]bool{}
					for _, v := range *slicePtr {
						if strings.EqualFold(v, oldName) {
							changed = true
							if !removeOnly && newName != "" && !seen[strings.ToLower(newName)] {
								next = append(next, newName)
								seen[strings.ToLower(newName)] = true
							}
						} else if !seen[strings.ToLower(v)] {
							next = append(next, v)
							seen[strings.ToLower(v)] = true
						}
					}
					if changed {
						*slicePtr = next
						it.UpdatedAt = time.Now().Format(time.RFC3339)
						_, _ = app.store.Save(ct, it, it.Slug)
					}
				}
			}
		}

		switch act {
		case "save":
			orig := strings.TrimSpace(r.FormValue("original_name"))
			name := strings.TrimSpace(r.FormValue("name"))
			slug := strings.TrimSpace(r.FormValue("slug"))
			desc := strings.TrimSpace(r.FormValue("description"))
			if name != "" {
				if slug == "" {
					slug = slugFromTitle(name)
				}
				if orig != "" && orig != name {
					delete(targetMap, orig)
					replaceInPosts(orig, name, false)
				}
				targetMap[name] = TaxTerm{Name: name, Slug: slug, Description: desc}
				_ = app.saveTaxonomiesStore(ts)
			}
			http.Redirect(w, r, "/admin/taxonomies.php?tab="+taxType+"&msg=saved", http.StatusSeeOther)
			return

		case "merge":
			src := strings.TrimSpace(r.FormValue("source_name"))
			dst := strings.TrimSpace(r.FormValue("target_name"))
			if src != "" && dst != "" && src != dst {
				delete(targetMap, src)
				if _, ok := targetMap[dst]; !ok {
					targetMap[dst] = TaxTerm{Name: dst, Slug: slugFromTitle(dst)}
				}
				replaceInPosts(src, dst, false)
				_ = app.saveTaxonomiesStore(ts)
			}
			http.Redirect(w, r, "/admin/taxonomies.php?tab="+taxType+"&msg=merged", http.StatusSeeOther)
			return

		case "delete":
			name := strings.TrimSpace(r.FormValue("name"))
			if name != "" {
				delete(targetMap, name)
				if r.FormValue("remove_from_posts") == "1" {
					replaceInPosts(name, "", true)
				}
				_ = app.saveTaxonomiesStore(ts)
			}
			http.Redirect(w, r, "/admin/taxonomies.php?tab="+taxType+"&msg=deleted", http.StatusSeeOther)
			return
		}
	}

	cats, tags := app.collectAllTerms()
	terms := cats
	if tab == "tags" {
		terms = tags
	}
	used, unused := 0, 0
	for _, t := range terms {
		if t.Count > 0 {
			used++
		} else {
			unused++
		}
	}

	msgSuccess := ""
	switch r.URL.Query().Get("msg") {
	case "saved":
		msgSuccess = "Término guardado correctamente."
	case "merged":
		msgSuccess = "Términos fusionados correctamente."
	case "deleted":
		msgSuccess = "Término eliminado correctamente."
	}

	btnLabel := "+ Nueva categoría"
	if tab == "tags" {
		btnLabel = "+ Nueva etiqueta"
	}

	app.renderAdmin(w, "admin_taxonomies.html", "taxonomies", "Categorías y Etiquetas", user, map[string]any{
		"Tab":           tab,
		"Terms":         terms,
		"CatCount":      len(cats),
		"TagCount":      len(tags),
		"ActiveCount":   len(terms),
		"UsedCount":     used,
		"UnusedCount":   unused,
		"MsgSuccess":    msgSuccess,
		"TopbarActions": template.HTML(`<button type="button" class="btn btn-primary" onclick="openNewModal()">` + btnLabel + `</button>`),
	})
}

type CalendarPost struct {
	Title   string
	Slug    string
	Status  string
	TimeStr string
}

type CalendarDay struct {
	Day     int
	DateISO string
	IsToday bool
	Posts   []CalendarPost
}

func (app *App) handleAdminCalendar(w http.ResponseWriter, r *http.Request, user string) {
	now := time.Now()
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	month, _ := strconv.Atoi(r.URL.Query().Get("month"))
	if year < 1970 || year > 2100 {
		year = now.Year()
	}
	if month < 1 || month > 12 {
		month = int(now.Month())
	}

	prevYear, prevMonth := year, month-1
	if prevMonth < 1 {
		prevMonth = 12
		prevYear--
	}
	nextYear, nextMonth := year, month+1
	if nextMonth > 12 {
		nextMonth = 1
		nextYear++
	}

	firstOfMonth := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, now.Location())
	daysInMonth := firstOfMonth.AddDate(0, 1, -1).Day()
	// Monday=1 .. Sunday=7
	wd := int(firstOfMonth.Weekday())
	if wd == 0 {
		wd = 7
	}
	leadingCount := wd - 1
	trailingCount := (7 - ((leadingCount + daysInMonth) % 7)) % 7

	articles, _, _ := app.store.List("articles", false, 1, 9999)
	postsByDay := map[int][]CalendarPost{}
	pubCount, schedCount, draftCount := 0, 0, 0

	for _, a := range articles {
		t, err := time.Parse(time.RFC3339, a.CreatedAt)
		if err != nil {
			continue
		}
		// Auto-publish matured scheduled posts
		if a.Status == "scheduled" && !t.After(now) {
			a.Status = "published"
			_, _ = app.store.Save("articles", a, a.Slug)
		}
		if t.Year() == year && int(t.Month()) == month {
			postsByDay[t.Day()] = append(postsByDay[t.Day()], CalendarPost{
				Title:   a.Title,
				Slug:    a.Slug,
				Status:  a.Status,
				TimeStr: t.Format("15:04"),
			})
			switch a.Status {
			case "published":
				pubCount++
			case "scheduled":
				schedCount++
			default:
				draftCount++
			}
		}
	}

	var days []CalendarDay
	for d := 1; d <= daysInMonth; d++ {
		dateISO := time.Date(year, time.Month(month), d, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
		isToday := year == now.Year() && month == int(now.Month()) && d == now.Day()
		days = append(days, CalendarDay{
			Day:     d,
			DateISO: dateISO,
			IsToday: isToday,
			Posts:   postsByDay[d],
		})
	}

	monthNames := []string{"", "Enero", "Febrero", "Marzo", "Abril", "Mayo", "Junio", "Julio", "Agosto", "Septiembre", "Octubre", "Noviembre", "Diciembre"}
	monthTitle := monthNames[month] + " " + strconv.Itoa(year)

	app.renderAdmin(w, "admin_calendar.html", "calendar", "Calendario de publicaciones", user, map[string]any{
		"MonthTitle":    monthTitle,
		"PrevYear":      prevYear,
		"PrevMonth":     prevMonth,
		"NextYear":      nextYear,
		"NextMonth":     nextMonth,
		"TodayYear":     now.Year(),
		"TodayMonth":    int(now.Month()),
		"LeadingEmpty":  make([]int, leadingCount),
		"TrailingEmpty": make([]int, trailingCount),
		"Days":          days,
		"PubCount":      pubCount,
		"SchedCount":    schedCount,
		"DraftCount":    draftCount,
		"TopbarActions": template.HTML(`<a href="/admin/articles.php" class="btn btn-secondary">Lista de artículos</a><a href="/admin/editor.php?type=articles" class="btn btn-primary">+ Nuevo artículo</a>`),
	})
}
