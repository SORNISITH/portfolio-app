package main

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type visitor struct {
	a       *app
	cookies map[string]*http.Cookie
}

func (v *visitor) do(t *testing.T, method, path, kind string, body io.Reader, status int) string {
	t.Helper()
	r := httptest.NewRequest(method, path, body)
	r.Header.Set("Content-Type", kind)
	for _, c := range v.cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	v.a.Router.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		v.cookies[c.Name] = c
	}
	if w.Code != status {
		t.Fatalf("%s %s: %d, want %d: %s", method, path, w.Code, status, w.Body)
	}
	return w.Header().Get("Location") + w.Body.String()
}

func (v *visitor) get(t *testing.T, path string, status int) string {
	t.Helper()
	return v.do(t, "GET", path, "", nil, status)
}

func (v *visitor) post(t *testing.T, path string, form url.Values, status int) string {
	t.Helper()
	return v.do(t, "POST", path, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), status)
}

func (v *visitor) upload(t *testing.T, status int) string {
	t.Helper()
	var body, picture bytes.Buffer
	_ = png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 900, 900)))
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", "a.png")
	_, _ = part.Write(picture.Bytes())
	form.Close()
	return v.do(t, "POST", "/api/files?public=1", form.FormDataContentType(), &body, status)
}

func TestSiteStory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, value := range map[string]string{"DATA_DIR": t.TempDir(), "SESSION_KEY": strings.Repeat("k", 32), "ADMIN_EMAILS": "root@example.com", "ADMIN_PASSWORD": "password1",
		"PUBLIC_BASE_URL": "http://localhost:8080", "DATABASE_URL": "", "S3_ENDPOINT": "", "SMTP_HOST": "", "CONTACT_EMAIL": "me@example.com"} {
		t.Setenv(name, value)
	}
	a, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(t.Context()) })
	for range 2 {
		if err := a.Seed(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	user, err := a.Auth.AdminCreateUser(t.Context(), "ann@example.com", "ann", "password1")
	if err != nil {
		t.Fatal(err)
	}
	root, ann, guest := &visitor{a, map[string]*http.Cookie{}}, &visitor{a, map[string]*http.Cookie{}}, &visitor{a, map[string]*http.Cookie{}}
	root.post(t, "/api/login", url.Values{"email": {"root@example.com"}, "password": {"password1"}}, 303)
	ann.post(t, "/api/login", url.Values{"email": {"ann@example.com"}, "password": {"password1"}}, 303)
	guest.get(t, "/admin/work", 303)
	ann.get(t, "/admin/work", 403)
	ann.get(t, "/admin/messages", 403)
	ann.post(t, "/admin/work/new", url.Values{"title": {"x"}}, 403)
	ann.upload(t, 403)
	root.upload(t, 201)

	form := url.Values{"title": {"ផ្ទះ <b>House</b>"}, "body": {"Hi **you** <script>alert(1)</script>"}, "link": {"javascript:alert(1)"}, "place": {"0"}, "public": {"no"}}
	if text := root.post(t, "/admin/work/new", form, 400); !strings.Contains(text, "https://") || !strings.Contains(text, "Hi **you**") {
		t.Error("the text is lost: ", text)
	}
	form.Set("link", "https://example.com")
	page := root.post(t, "/admin/work/new", form, 303)
	guest.get(t, page, 404)
	if strings.Contains(guest.get(t, "/", 200), "House") || strings.Contains(guest.get(t, "/sitemap.xml", 200), "house") {
		t.Error("a hidden project is public")
	}
	edit := regexp.MustCompile(`/admin/work/\w+`).FindString(root.get(t, page, 200))
	form.Set("public", "yes")
	root.post(t, edit, form, 303)
	if text := guest.get(t, page, 200); !strings.Contains(text, "<strong>you</strong>") || strings.Contains(text, "<script>alert") || strings.Contains(text, "<b>House") || strings.Contains(text, "/admin/") {
		t.Error(text)
	}
	home := guest.get(t, "/", 200)
	if strings.Count(home, `class="work`) != 4 || strings.Index(home, "House") > strings.Index(home, "River chair") {
		t.Error("wrong order: ", home)
	}
	if text := root.post(t, "/admin/work/new", url.Values{"title": {"River chair"}}, 400); !strings.Contains(text, "Another project") {
		t.Error(text)
	}
	root.post(t, edit+"/delete", nil, 303)
	guest.get(t, page, 404)

	guest.do(t, "POST", "/api/contact", "application/json", strings.NewReader(`{"name":"Bob","email":"bob@example.com","text":"a <b>table</b>"}`), 200)
	inbox := root.get(t, "/admin/messages", 200)
	if !strings.Contains(inbox, "bob@example.com") || strings.Contains(inbox, "<b>table") {
		t.Error(inbox)
	}
	message := regexp.MustCompile(`/admin/messages/\w+`).FindString(inbox)
	root.post(t, message, url.Values{"do": {"done"}}, 303)
	root.post(t, message, url.Values{"do": {"delete"}}, 303)
	if strings.Contains(root.get(t, "/admin/messages", 200), "bob@") {
		t.Error("the message is not deleted")
	}
	for _, path := range []string{"/web/site.css", "/web/contact.js", "/web/edit.js", "/robots.txt", "/healthz"} {
		guest.get(t, path, 200)
	}
	if err := a.Auth.AdminDeleteUser(t.Context(), user.ID); err != nil {
		t.Fatal(err)
	}
}
