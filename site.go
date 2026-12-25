package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/xml"
	"errors"
	"fmt"
	appkit "github.com/SORNISITH/app-kit"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	contactapi "github.com/SORNISITH/contact-api"
	dbtable "github.com/SORNISITH/db-table"
	mailapi "github.com/SORNISITH/mail-api"
	"github.com/gin-gonic/gin"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

//go:embed web
var webFS embed.FS

var (
	pages = template.Must(template.New("").Funcs(template.FuncMap{
		"small": func(link string) string { return sized(link, 800) },
		"big":   func(link string) string { return sized(link, 1600) },
		"date":  func(ms int64) string { return time.UnixMilli(ms).Format("2 January 2006") },
	}).ParseFS(webFS, "web/*.html"))
	// Raw HTML in a text is not shown.
	markdown   = goldmark.New(goldmark.WithExtensions(extension.GFM))
	dashes     = regexp.MustCompile(`-{2,}`)
	errProject = errors.New("project not found")
)

// Project [Public]: one work on the site; a new field with a db tag becomes a column.
type Project struct {
	ID        string `db:"id,key,size=40"`
	Slug      string `db:"slug,size=191,unique"`
	Title     string `db:"title,size=200"`
	Year      string `db:"year,size=20"` // "2026", "2024 to 2026"
	Summary   string `db:"summary,size=500"`
	Body      string `db:"body"` // Markdown
	Image     string `db:"image,size=1000"`
	Link      string `db:"link,size=500"` // "https://example.com"
	Place     int64  `db:"place,index"`   // 1 is first
	Public    bool   `db:"public"`
	UpdatedAt int64  `db:"updated_at"`
}

// openSite [Private]: creates the table and mounts the pages.
func (a *app) openSite(ctx context.Context) error {
	a.projects = dbtable.Table[Project]{DB: a.DB.DB, Dialect: string(a.DB.Dialect), Name: "projects"}
	if err := a.projects.Sync(ctx); err != nil {
		return err
	}
	a.contact = contactapi.New(contactapi.Config{
		Router: a.Router, DB: a.DB.DB, Dialect: string(a.DB.Dialect),
		OnMessage: func(ctx context.Context, m contactapi.Message) {
			to := appkit.EnvOr("CONTACT_EMAIL", "")
			if to == "" {
				return
			}
			if err := a.Jobs.Add(ctx, "message", mailapi.Message{To: to, Subject: "Message from " + m.Name, Text: strings.Join([]string{m.Text, "", m.Name, m.Email, m.Phone}, "\n")}); err != nil {
				slog.Error("contact email", "error", err)
			}
		},
	})
	if err := a.contact.Init(); err != nil {
		return err
	}
	a.Jobs.Handle("message", a.mailJob)
	a.Router.GET("/", a.home)
	a.Router.GET("/work/:slug", a.work)
	a.Router.GET("/sitemap.xml", a.sitemap)
	a.Router.GET("/robots.txt", func(c *gin.Context) {
		c.String(http.StatusOK, "User-agent: *\nDisallow: /admin/\nSitemap: %s/sitemap.xml\n", a.URL)
	})
	for _, name := range []string{"site.css", "edit.js", "contact.js"} {
		a.Router.GET("/web/"+name, func(c *gin.Context) {
			c.Header("Cache-Control", "no-cache")
			c.FileFromFS("web/"+name, http.FS(webFS))
		})
	}
	admin := a.Router.Group("/admin", a.Auth.RequireAuth(), a.Perms.Require("site", "manage"))
	admin.GET("/work", a.adminWork)
	admin.GET("/work/:id", a.editWork)
	admin.POST("/work/:id", a.saveWork)
	admin.POST("/work/:id/delete", a.deleteWork)
	admin.GET("/messages", a.adminMessages)
	admin.POST("/messages/:id", a.checkMessage)
	return nil
}

// list [Private]: returns the projects in their order, with hidden ones for the owner.
func (a *app) list(ctx context.Context, hidden bool) ([]Project, error) {
	return a.projects.Find(ctx, "WHERE public = ? OR public = ? ORDER BY place, updated_at DESC, id", true, !hidden)
}

// project [Private]: returns one project by slug or id.
func (a *app) project(ctx context.Context, column, value string) (Project, error) {
	found, err := a.projects.Find(ctx, "WHERE "+column+" = ?", value)
	if err == nil && len(found) == 0 {
		err = errProject
	}
	if err != nil {
		return Project{}, err
	}
	return found[0], nil
}

// badInput [Private]: a message for the owner.
type badInput string

// Error [Public]: returns the message.
func (e badInput) Error() string { return string(e) }

// save [Private]: checks and saves a project, a new one without ID.
func (a *app) save(ctx context.Context, p Project) (Project, error) {
	for _, field := range []struct {
		name string
		text *string
		most int
	}{{"title", &p.Title, 200}, {"year", &p.Year, 20}, {"summary", &p.Summary, 500}, {"text", &p.Body, 100_000}, {"image", &p.Image, 1000}, {"link", &p.Link, 500}} {
		*field.text = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(*field.text, ""), "\x00", ""))
		if len([]rune(*field.text)) > field.most {
			return p, badInput(fmt.Sprintf("The %s is too long, %d letters at most.", field.name, field.most))
		}
	}
	if p.Title == "" {
		return p, badInput("Write a title.")
	}
	if p.Link != "" && !strings.HasPrefix(p.Link, "https://") && !strings.HasPrefix(p.Link, "http://") {
		return p, badInput("The link starts with https://")
	}
	if p.Slug = slugify(p.Slug); p.Slug == "" {
		p.Slug = slugify(p.Title)
	}
	if p.Slug == "" {
		p.Slug = strings.ToLower(rand.Text()[:10])
	}
	if other, err := a.project(ctx, "slug", p.Slug); err == nil && other.ID != p.ID {
		return p, badInput("Another project has this address, change it.")
	} else if err != nil && !errors.Is(err, errProject) {
		return p, err
	}
	p.UpdatedAt = time.Now().UnixMilli()
	if p.ID == "" {
		p.ID = strings.ToLower(rand.Text())
		return p, a.projects.Insert(ctx, p)
	}
	_, err := a.projects.Exec(ctx, "UPDATE {t} SET slug = ?, title = ?, year = ?, summary = ?, body = ?, image = ?, link = ?, place = ?, public = ?, updated_at = ? WHERE id = ?",
		p.Slug, p.Title, p.Year, p.Summary, p.Body, p.Image, p.Link, p.Place, p.Public, p.UpdatedAt, p.ID)
	return p, err
}

// slugify [Private]: makes a text ready for a link, Khmer letters stay.
func slugify(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return '-'
	}, text)
	letters := []rune(strings.Trim(dashes.ReplaceAllString(text, "-"), "-"))
	return strings.Trim(string(letters[:min(len(letters), 100)]), "-")
}

// sized [Private]: returns the link of a smaller image from file-api.
func sized(link string, width int) string {
	if strings.HasPrefix(link, "/api/files/") && !strings.Contains(link, "?") {
		return link + "?w=" + strconv.Itoa(width)
	}
	return link
}

// html [Private]: changes Markdown to HTML.
func html(text string) (template.HTML, error) {
	var out bytes.Buffer
	err := markdown.Convert([]byte(text), &out)
	return template.HTML(out.String()), err
}

// show [Private]: writes a page with the values that every page needs.
func (a *app) show(c *gin.Context, status int, name string, view gin.H) {
	user, ok := a.Auth.CurrentUser(c)
	view["Site"], view["About"], view["URL"] = a.Name, appkit.EnvOr("SITE_ABOUT", ""), a.URL
	view["Lang"], view["Theme"], view["CSS"] = appkit.EnvOr("SITE_LANG", "en"), appkit.EnvOr("SITE_THEME", "auto"), template.CSS(appkit.EnvOr("SITE_CSS", ""))
	view["Owner"] = ok && a.Perms.Can(user.ID, "site", "manage")
	var page bytes.Buffer
	if err := pages.ExecuteTemplate(&page, name, view); err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-cache")
	c.Data(status, "text/html; charset=utf-8", page.Bytes())
}

// fail [Private]: answers with an error page.
func (a *app) fail(c *gin.Context, err error) {
	if errors.Is(err, errProject) {
		a.show(c, http.StatusNotFound, "message.html", gin.H{"Title": "Project not found"})
		return
	}
	slog.Error("site", "path", c.FullPath(), "error", err)
	c.String(http.StatusInternalServerError, "Something went wrong, try again.")
}

// home [Route]: GET /
func (a *app) home(c *gin.Context) {
	all, err := a.list(c.Request.Context(), false)
	if err != nil {
		a.fail(c, err)
		return
	}
	about, err := webFS.ReadFile("web/about.md")
	if err != nil {
		a.fail(c, err)
		return
	}
	text, err := html(string(about))
	if err != nil {
		a.fail(c, err)
		return
	}
	a.show(c, http.StatusOK, "home.html", gin.H{"Title": a.Name, "Projects": all, "Text": text})
}

// work [Route]: GET /work/:slug
func (a *app) work(c *gin.Context) {
	p, err := a.project(c.Request.Context(), "slug", c.Param("slug"))
	if err == nil && !p.Public {
		// Only the owner sees a hidden project.
		if user, ok := a.Auth.CurrentUser(c); !ok || !a.Perms.Can(user.ID, "site", "manage") {
			err = errProject
		}
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	text, err := html(p.Body)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.show(c, http.StatusOK, "work.html", gin.H{"Title": p.Title, "Project": p, "Text": text})
}

// sitemap [Route]: GET /sitemap.xml
func (a *app) sitemap(c *gin.Context) {
	all, err := a.list(c.Request.Context(), false)
	if err != nil {
		a.fail(c, err)
		return
	}
	type link struct {
		Loc string `xml:"loc"`
	}
	body := struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		Links   []link   `xml:"url"`
	}{Links: []link{{a.URL + "/"}}}
	for _, p := range all {
		body.Links = append(body.Links, link{a.URL + "/work/" + url.PathEscape(p.Slug)})
	}
	text, err := xml.Marshal(body)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Data(http.StatusOK, "application/xml; charset=utf-8", append([]byte(xml.Header), text...))
}

// adminWork [Route]: GET /admin/work
func (a *app) adminWork(c *gin.Context) {
	all, err := a.list(c.Request.Context(), true)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.show(c, http.StatusOK, "admin.html", gin.H{"Title": "Projects", "Projects": all})
}

// editWork [Route]: GET /admin/work/:id
func (a *app) editWork(c *gin.Context) {
	if c.Param("id") == "new" {
		a.show(c, http.StatusOK, "edit.html", gin.H{"Title": "New project", "Project": Project{Place: 1}, "ID": "new"})
		return
	}
	p, err := a.project(c.Request.Context(), "id", c.Param("id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	a.show(c, http.StatusOK, "edit.html", gin.H{"Title": p.Title, "Project": p, "ID": p.ID})
}

// saveWork [Route]: POST /admin/work/:id
func (a *app) saveWork(c *gin.Context) {
	p, id := Project{}, c.Param("id")
	if id != "new" {
		var err error
		if p, err = a.project(c.Request.Context(), "id", id); err != nil {
			a.fail(c, err)
			return
		}
	}
	p.Title, p.Slug, p.Year, p.Summary, p.Body, p.Image, p.Link = c.PostForm("title"), c.PostForm("slug"), c.PostForm("year"), c.PostForm("summary"), c.PostForm("body"), c.PostForm("image"), c.PostForm("link")
	p.Place, _ = strconv.ParseInt(c.PostForm("place"), 10, 64)
	p.Public = c.PostForm("public") == "yes"
	saved, err := a.save(c.Request.Context(), p)
	var bad badInput
	if errors.As(err, &bad) {
		// The text stays in the form.
		a.show(c, http.StatusBadRequest, "edit.html", gin.H{"Title": "Not saved", "Project": saved, "ID": id, "Error": bad.Error()})
		return
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/work/"+url.PathEscape(saved.Slug))
}

// deleteWork [Route]: POST /admin/work/:id/delete
func (a *app) deleteWork(c *gin.Context) {
	if _, err := a.projects.Exec(c.Request.Context(), "DELETE FROM {t} WHERE id = ?", c.Param("id")); err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/admin/work")
}

// adminMessages [Route]: GET /admin/messages
func (a *app) adminMessages(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	all, err := a.contact.List(c.Request.Context(), page)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.show(c, http.StatusOK, "messages.html", gin.H{"Title": "Messages", "Messages": all, "Next": max(page, 1) + 1, "More": len(all) == 50})
}

// checkMessage [Route]: POST /admin/messages/:id
func (a *app) checkMessage(c *gin.Context) {
	var err error
	if c.PostForm("do") == "delete" {
		err = a.contact.Delete(c.Request.Context(), c.Param("id"))
	} else {
		err = a.contact.Done(c.Request.Context(), c.Param("id"), c.PostForm("do") == "done")
	}
	if err != nil && !errors.Is(err, contactapi.ErrNotFound) {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/admin/messages")
}

// Seed [Public]: adds example projects to an empty site.
func (a *app) Seed(ctx context.Context) error {
	if all, err := a.list(ctx, true); err != nil || len(all) > 0 {
		fmt.Println("the site has projects already, nothing added")
		return err
	}
	for i, p := range []Project{
		{Title: "River chair", Year: "2026", Summary: "A folding chair made from one plank.", Body: "The chair folds flat and weighs **three kilograms**.\n\n## What I did\n\n- drawings\n- two test chairs\n- the final chair\n"},
		{Title: "Market stand", Year: "2025", Summary: "A stand that one person can build in ten minutes.", Body: "Change or delete this example in **Projects**."},
		{Title: "Lamp for reading", Year: "2024", Summary: "Warm light, no glare.", Body: "Change or delete this example in **Projects**."},
	} {
		p.Place, p.Public = int64(i+1), true
		if _, err := a.save(ctx, p); err != nil {
			return err
		}
	}
	fmt.Println("example projects added")
	return nil
}
