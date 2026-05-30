# Go Panel

Go Panel is a lightweight Go + SQLite CMS-style web app with:
- Dynamic public routes from database entries
- Admin authentication and dashboard
- Pages CRUD and Routes CRUD
- Dynamic sitemap generation from active routes
- HTML template rendering with shared header/footer
- Frontend enhancements (Swup transitions, Alpine.js, loading states)
- Development watcher for live restart

## Tech Stack

- Go (net/http, html/template)
- SQLite via modernc.org/sqlite (pure Go driver)
- Tailwind CSS via CDN
- Alpine.js via CDN
- Swup v4 via CDN
- Material Icons (Outlined)

## Project Structure

```text
.
├── app/
│   ├── db/
│   │   └── app.db                # SQLite database
│   ├── routes/
│   │   ├── admin.go              # Admin auth + CMS handlers + DB init/migrations
│   │   └── routes.go             # Public routing + sitemap + 404
│   └── views/
│       ├── header.html
│       ├── footer.html
│       ├── home.html
│       ├── contact.html
│       ├── 404.html
│       ├── admin_login.html
│       ├── admin_dashboard.html
│       ├── admin_pages.html
│       ├── admin_routes.html
│       └── pages/                # Generated page templates from admin page creation
├── assets/
│   ├── css/
│   │   └── app.css               # Global styles + Swup transitions + button loading styles
│   └── js/
│       └── app.js                # Version polling, Swup init, global button loading behavior
├── config.go                     # Global app settings (name, version, db path, etc.)
├── index.go                      # Main entrypoint and server bootstrap
├── watch.go                      # File watcher + rebuild/restart on changes
├── go.mod
├── go.sum
└── .gitignore
```

## Runtime Configuration

App settings are centralized in config.go:

- Name: Go Panel
- Version: 1.0.0
- Tagline: Routes and views starter
- BaseURL: http://localhost:8081
- Port: 8081
- DatabasePath: app/db/app.db
- Environment: development
- SupportEmail: support@example.com

## How It Works

### 1. Server Bootstrap

index.go:
- Parses templates from app/views/*.html
- Registers all routes via routes.Register(...)
- Serves static assets at /assets/
- Starts HTTP server using appConfig.Port (defaults to 8080 if empty)

### 2. Public Routing (Database-Driven)

app/routes/routes.go:
- Catch-all public handler resolves incoming path from cms_routes
- Only is_active = 1 routes are publicly accessible
- Path is mapped to a template name (view_name)
- If route not found, custom 404 template is rendered

### 3. Sitemap

/sitemap.xml is generated dynamically from active routes in cms_routes.
Each URL is built using BaseURL (or request-derived host if not configured).

### 4. Admin Area

app/routes/admin.go provides:
- /admin/login (GET/POST)
- Session-based auth using cookie go_admin_session
- /admin/dashboard
- /admin/pages and /admin/pages/delete
- /admin/routes, /admin/routes/update, /admin/routes/delete
- /admin/logout

### 5. Pages CRUD

When a page is created:
- A cms_pages record is inserted (title, slug, view_name)
- A physical template file is generated in app/views/pages/<slug>.html
- Route records can then map URLs to that page via view_name

### 6. Routes CRUD

Routes include:
- path
- view_name
- page_id (nullable FK-like relation)
- is_active toggle

is_active controls:
- Public accessibility
- Sitemap inclusion

### 7. Database Initialization and Migration Safety

On first use, ensureAdminStore(...):
- Creates DB and directory if needed
- Creates core tables if missing
- Adds missing columns with ALTER TABLE (ensureColumn)
- Backfills defaults where needed
- Seeds default admin/user/pages/routes/menu items

This supports existing databases that may not have newer columns.

## Database Tables

admin_users
- id
- username (unique)
- password

cms_pages
- id
- title
- slug (unique)
- view_name

cms_menus
- id
- label
- url

cms_routes
- id
- path (unique)
- view_name
- page_id (nullable)
- is_active (default 1)

## Default Credentials

- Username: admin
- Password: admin

Change immediately for production.

## Frontend Behavior

header.html includes:
- Tailwind CDN
- Alpine.js CDN
- Swup CDN
- Material Icons stylesheet
- /assets/css/app.css
- /assets/js/app.js

app.js includes:
- Version polling on /__version for dev auto-refresh
- Swup initialization for transitions
- Global loading behavior for button clicks/submits
  - Adds spinner + loading text
  - Prevents duplicate submits/clicks
  - Supports opt-out via data-no-loading="1"

app.css includes:
- Global base palette
- Swup transition classes
- Button loading spinner classes

## Development

Important:
- Run the package, not a single file.
- Use go run . (correct)
- Do not use go run index.go (this causes undefined symbols from other files).

### Run normally

```bash
go run .
```

### Run with watcher (auto rebuild/restart)

```bash
go run . watch
```

Watcher behavior:
- Watches .go, .html, .js, .css
- Rebuilds and restarts app on changes
- Stores dev binary under app/.tmp/

## Build

```bash
go build ./...
```

## Important Endpoints

Public:
- /
- /contact
- /contact-us (seeded)
- /sitemap.xml
- /__version

Admin:
- /admin/login
- /admin/dashboard
- /admin/pages
- /admin/routes
- /admin/logout

## Common Issues

### 1. Port already in use

Symptom:
- listen tcp :PORT: bind: address already in use

Fix (PowerShell, example for 8081):

```powershell
$conn = Get-NetTCPConnection -LocalPort 8081 -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($conn) { Stop-Process -Id $conn.OwningProcess -Force }
```

Fix (Linux, example for 8081):

```bash
fuser -k 8081/tcp
```

### 2. Running go run index.go fails

Symptom:
- undefined: runWatcher
- undefined: appConfig

Cause:
- go run index.go compiles only index.go and excludes other files in package main.

Fix:
- Use go run .

### 3. Login button appears stuck/loading

If browser cached older JS, hard refresh:
- Ctrl+F5

Also verify /assets/js/app.js returns 200.

### 4. Database schema mismatch errors

If older DB exists, current code applies migration guards.
If needed, back up and remove DB:
- app/db/app.db

Restart app to regenerate schema and seed data.

## Production Notes

Current implementation is suitable for local/dev and internal tooling.
For production hardening, prioritize:
- Password hashing (bcrypt/argon2), never plain text
- Persistent session storage (DB/redis) instead of in-memory map
- CSRF protection on admin POST forms
- Rate limiting for login
- HTTPS and secure cookies
- Environment-based config (env vars)
- Structured logging and monitoring

## License

Internal project/workspace usage.
