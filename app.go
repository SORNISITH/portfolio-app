package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	appkit "github.com/SORNISITH/app-kit"
	authapi "github.com/SORNISITH/auth-api"
	contactapi "github.com/SORNISITH/contact-api"
	dbtable "github.com/SORNISITH/db-table"
	fileapi "github.com/SORNISITH/file-api"
	mailapi "github.com/SORNISITH/mail-api"
	"github.com/gin-gonic/gin"
)

//go:embed app.config
var settingsFile []byte

// app [Private]: the connected modules.
type app struct {
	*appkit.Kit
	files    *fileapi.Module
	contact  *contactapi.Module
	projects dbtable.Table[Project]
}

// newApp [Private]: connects every module, settings come from .env.
func newApp() (*app, error) {
	a := &app{}
	var err error
	if a.Kit, err = appkit.New(appkit.Config{
		Name: "My name", Welcome: "/admin/work", OnDelete: a.deleteUserData, Settings: settingsFile, Monitor: true,
	}); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := a.connect(ctx); err != nil {
		return nil, errors.Join(err, a.Close(ctx))
	}
	return a, nil
}

// connect [Private]: starts the modules of this app and mounts their routes.
func (a *app) connect(ctx context.Context) error {
	db, dialect := a.DB.DB, string(a.DB.Dialect)
	// Only the owner uploads.
	uploads := a.Router.Group("", func(c *gin.Context) {
		if c.Request.Method == http.MethodPost {
			a.Perms.Require("site", "manage")(c)
		}
	})
	files := fileapi.Config{Router: uploads, Auth: a.Auth, DB: db, Dialect: dialect, Store: a.Store, MaxFiles: 100_000, DisableUI: true, Pages: webFS, Keep: appkit.EnvOr("SITE_CSS", "")}
	if err := a.Settings.Read("file-api", &files, "MaxSize", "MaxFiles"); err != nil {
		return err
	}
	a.files = fileapi.New(files)
	if err := a.files.Init(); err != nil {
		return err
	}
	if err := a.openSite(ctx); err != nil {
		return err
	}
	a.Jobs.Every("clean files", 24*time.Hour, func(ctx context.Context) error {
		_, err := a.files.Clean(ctx, 30*24*time.Hour, "SELECT body, image, summary, link FROM projects")
		return err
	})
	a.Jobs.Every("clean messages", 24*time.Hour, func(ctx context.Context) error {
		_, err := a.contact.Clean(ctx, 365*24*time.Hour)
		return err
	})
	return a.Start(a.files)
}

// deleteUserData [Private]: the owner keeps the account, its images are on the site.
func (a *app) deleteUserData(_ context.Context, user authapi.User) error {
	if a.Perms.Can(user.ID, "site", "manage") {
		return authapi.DeleteRefused("The images of the site belong to this account.")
	}
	return nil
}

// mailJob [Private]: sends an email of the contact form, again after an error.
func (a *app) mailJob(ctx context.Context, data []byte) error {
	var message mailapi.Message
	if err := json.Unmarshal(data, &message); err != nil {
		return err
	}
	return a.Mail.Send(ctx, message)
}
