# portfolio-app: A portfolio website in one folder

Show your work with big pictures, write about yourself and get messages. Projects, images, contact form, inbox, login and backups are connected in one Go program.

## Configuration

```bash
make project TEMPLATE=portfolio DIR=../my-site # in nzshare, keys come from nzs.pri
cd ../my-site
make run  # http://localhost:8080
make seed # in a second terminal: example projects
```

- Needs Go, Docker and `make`.
- `make run` starts PostgreSQL and MinIO, and makes `.env` with new passwords when it is missing.
- Owner: open `/login` with `ADMIN_EMAILS` and `ADMIN_PASSWORD` from `.env`.

### Change a setting

- `app.config`, or http://localhost:8080/settings-dev: titles, limits and more, then start the app again.
- `make settings`: shows every setting for `app.config`, its value now and what it does.
- Another value online: `{"online": {"file-api": {"MaxFiles": 500}}}` in `app.config`.
- `make check`: says what is wrong in `app.config` and missing in `.env` before you go online.

### Config

| Variable | Purpose | Default |
| --- | --- | --- |
| `APP_NAME` / `SITE_ABOUT` | your name / the big sentence on the first page | `My name` |
| `TZ` | time of your country, for dates in emails | `Asia/Phnom_Penh` |
| `ADMIN_EMAILS` / `ADMIN_PASSWORD` | owner account, change it before the first start | `owner@example.com` / random |
| `CONTACT_EMAIL` | gets the messages; without it they are only in the inbox | none |
| `SITE_LANG` | language of the pages | `en` |
| `SITE_THEME` / `SITE_CSS` | `auto` `light` `dark` / `:root{--primary:#a30}` | `auto` / none |
| `DATABASE_URL` | PostgreSQL; empty = SQLite in `DATA_DIR` | made by `make setup` |
| `S3_*` | MinIO, Amazon S3 or Cloudflare R2; empty `S3_ENDPOINT` = folder in `DATA_DIR` | made by `make setup` |
| `SMTP_*` | email server | log only; required online |
| `ALERT_EMAIL` | gets app errors | off |
| `PHONE_LOGIN` / `HUMAN_CHECK` | `true` = login by phone number, free with `TELEGRAM_BOT_TOKEN` / task for the browser before sign-up | off / on when online |
| `WHATSAPP_*` `TELEGRAM_GATEWAY_TOKEN` | paid codes for the phone login | off |
| `DOMAIN` | your domain | required online |

## Custom

| File | Change |
| --- | --- |
| `web/about.md` | the text about you |
| `web/*.html` `web/site.css` | pages and colors |
| `site.go` | projects; a new field in `Project` becomes a column |
| `app.go` | modules and their settings |

## Commands

| Command | Does |
| --- | --- |
| `make run` | starts everything |
| `make dev` | like `make run`, and starts again after every change, also in the modules |
| `make seed` | example projects, only in an empty site |
| `make test` | checks the code |
| `make stop` | stops everything, the data stays |
| `make psql` | opens the database |
| `make backup` | saves the database in `backups/` |
| `make restore FILE= SURE=yes` | replaces the database with a backup |
| `make deploy` / `make logs` | online with HTTPS / its log |

## Endpoints

| Method | Path | Returns |
| --- | --- | --- |
| `GET` | `/` `/work/:slug` | first page, one project |
| `POST` | `/api/contact` | saves a message |
| `GET` `POST` | `/admin/work` `/admin/work/:id` | change projects, owner only |
| `GET` `POST` | `/admin/messages` | inbox, owner only |
| `GET` | `/admin/monitor` | errors and slow pages, owner only |
| `GET` | `/sitemap.xml` `/robots.txt` | search engines |
| `GET` | `/healthz` | `200`, or `503` when the database is down |

## Limits

- Without the other modules next to this folder: `sed -i '/=> \.\.\//d' go.mod && go mod tidy`, then Go downloads the released versions.
- `make backup` saves the database. The daily backup also saves the images, the newest 7 days stay.
- Copy in another place: set `BACKUP_S3_*` and `BACKUP_PASSWORD` in `.env`. Read a copy: `openssl enc -d -aes-256-cbc -pbkdf2 -pass env:BACKUP_PASSWORD -in x.sql.gz.enc -out backups/x.sql.gz`, then `make restore`.
- Images that no project uses are deleted after 30 days.
- Messages are deleted after a year.
- Other people can also make an account, it has no rights on the site.
- One server.
- MinIO has the license AGPL-3.0; it runs as its own program and is not changed.

## License

| Use | Allowed |
| --- | --- |
| Learning, testing, private projects, schools, charities | yes: [PolyForm Noncommercial 1.0.0](LICENSE) |
| Selling it, or using it for a business | only with a paid license: open an issue at <https://github.com/SORNISITH/portfolio-app/issues> |

- The modules from `github.com/SORNISITH` in `go.mod` keep their own license.
