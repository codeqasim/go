package routes

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

const adminSessionCookie = "go_admin_session"

var (
	adminInitOnce sync.Once
	adminInitErr  error
	adminDB       *sql.DB
	sessions      = map[string]string{}
	sessionMu     sync.RWMutex
	slugRegex     = regexp.MustCompile(`[^a-z0-9-]+`)
	dashRegex     = regexp.MustCompile(`-+`)
)

type adminDashboardData struct {
	Title      string
	Desc       string
	Keywords   string
	AppName    string
	Version    string
	Tagline    string
	Support    string
	Env        string
	Username   string
	Pages      int
	Menus      int
	Routes     int
	PageItems  []string
	MenuItems  []string
	RouteItems []string
}

type adminPage struct {
	ID       int64
	Title    string
	Slug     string
	ViewName string
}

type adminRoute struct {
	ID       int64
	Path     string
	ViewName string
	PageID   sql.NullInt64
	IsActive bool
}

func registerAdminRoutes(mux *http.ServeMux, views *template.Template, app AppSettings) {
	mux.HandleFunc("/admin/login", func(w http.ResponseWriter, r *http.Request) {
		if err := ensureAdminStore(app); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		if r.Method == http.MethodGet {
			renderAdminLogin(w, views, app, "")
			return
		}

		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if err := r.ParseForm(); err != nil {
			renderAdminLogin(w, views, app, "Invalid form submission")
			return
		}

		username := strings.TrimSpace(r.FormValue("username"))
		password := r.FormValue("password")
		if !isValidAdminCredentials(username, password) {
			renderAdminLogin(w, views, app, "Invalid username or password")
			return
		}

		token, err := createSessionToken()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		sessionMu.Lock()
		sessions[token] = username
		sessionMu.Unlock()

		http.SetCookie(w, &http.Cookie{
			Name:     adminSessionCookie,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})

		http.Redirect(w, r, "/admin/dashboard", http.StatusSeeOther)
	})

	mux.HandleFunc("/admin/logout", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(adminSessionCookie)
		if err == nil && cookie.Value != "" {
			sessionMu.Lock()
			delete(sessions, cookie.Value)
			sessionMu.Unlock()
		}

		http.SetCookie(w, &http.Cookie{
			Name:     adminSessionCookie,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})

		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
	})

	mux.HandleFunc("/admin", requireAdminAuth(views, app, renderAdminDashboard))
	mux.HandleFunc("/admin/dashboard", requireAdminAuth(views, app, renderAdminDashboard))
	mux.HandleFunc("/admin/pages", requireAdminAuth(views, app, handleAdminPages))
	mux.HandleFunc("/admin/pages/delete", requireAdminAuth(views, app, handleAdminPageDelete))
	mux.HandleFunc("/admin/routes", requireAdminAuth(views, app, handleAdminRoutes))
	mux.HandleFunc("/admin/routes/update", requireAdminAuth(views, app, handleAdminRouteUpdate))
	mux.HandleFunc("/admin/routes/delete", requireAdminAuth(views, app, handleAdminRouteDelete))
}

func requireAdminAuth(views *template.Template, app AppSettings, next func(http.ResponseWriter, *http.Request, *template.Template, AppSettings, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := ensureAdminStore(app); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		cookie, err := r.Cookie(adminSessionCookie)
		if err != nil || cookie.Value == "" {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}

		sessionMu.RLock()
		username, ok := sessions[cookie.Value]
		sessionMu.RUnlock()
		if !ok {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}

		next(w, r, views, app, username)
	}
}

func renderAdminLogin(w http.ResponseWriter, views *template.Template, app AppSettings, loginError string) {
	data := map[string]any{
		"Title":    "Admin Login | " + app.Name,
		"Desc":     "Secure admin login page",
		"Keywords": "admin login",
		"AppName":  app.Name,
		"Version":  app.Version,
		"Tagline":  app.Tagline,
		"Support":  app.SupportEmail,
		"Env":      app.Environment,
		"Error":    loginError,
	}

	if err := views.ExecuteTemplate(w, "admin_login", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func renderAdminDashboard(w http.ResponseWriter, _ *http.Request, views *template.Template, app AppSettings, username string) {
	dashboard, err := loadDashboardData()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	data := adminDashboardData{
		Title:      "Admin Dashboard | " + app.Name,
		Desc:       "Manage pages, menus, and routes",
		Keywords:   "admin dashboard",
		AppName:    app.Name,
		Version:    app.Version,
		Tagline:    app.Tagline,
		Support:    app.SupportEmail,
		Env:        app.Environment,
		Username:   username,
		Pages:      dashboard.Pages,
		Menus:      dashboard.Menus,
		Routes:     dashboard.Routes,
		PageItems:  dashboard.PageItems,
		MenuItems:  dashboard.MenuItems,
		RouteItems: dashboard.RouteItems,
	}

	if err := views.ExecuteTemplate(w, "admin_dashboard", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func handleAdminPages(w http.ResponseWriter, r *http.Request, views *template.Template, app AppSettings, username string) {
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}

		title := strings.TrimSpace(r.FormValue("title"))
		slug := sanitizeSlug(r.FormValue("slug"))
		content := strings.TrimSpace(r.FormValue("content"))
		if title == "" {
			http.Redirect(w, r, "/admin/pages?error=Title+is+required", http.StatusSeeOther)
			return
		}
		if slug == "" {
			slug = sanitizeSlug(title)
		}
		if slug == "" {
			http.Redirect(w, r, "/admin/pages?error=Slug+is+invalid", http.StatusSeeOther)
			return
		}

		viewName := "page_" + strings.ReplaceAll(slug, "-", "_")
		if _, err := adminDB.Exec("INSERT INTO cms_pages (title, slug, view_name) VALUES (?, ?, ?)", title, slug, viewName); err != nil {
			http.Redirect(w, r, "/admin/pages?error=Page+already+exists+or+invalid", http.StatusSeeOther)
			return
		}

		if err := createPageViewFile(slug, viewName, title, content); err != nil {
			http.Redirect(w, r, "/admin/pages?error=Failed+to+create+view+file", http.StatusSeeOther)
			return
		}

		http.Redirect(w, r, "/admin/pages?success=Page+created", http.StatusSeeOther)
		return
	}

	pages, err := listPages()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	data := map[string]any{
		"Title":    "Admin Pages | " + app.Name,
		"Desc":     "Create and manage page templates",
		"Keywords": "admin pages",
		"AppName":  app.Name,
		"Version":  app.Version,
		"Tagline":  app.Tagline,
		"Support":  app.SupportEmail,
		"Env":      app.Environment,
		"Username": username,
		"Pages":    pages,
		"Error":    r.URL.Query().Get("error"),
		"Success":  r.URL.Query().Get("success"),
	}

	if err := views.ExecuteTemplate(w, "admin_pages", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func handleAdminPageDelete(w http.ResponseWriter, r *http.Request, _ *template.Template, _ AppSettings, _ string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	id := strings.TrimSpace(r.FormValue("id"))
	if id == "" {
		http.Redirect(w, r, "/admin/pages?error=Missing+page+id", http.StatusSeeOther)
		return
	}

	if _, err := adminDB.Exec("DELETE FROM cms_pages WHERE id = ?", id); err != nil {
		http.Redirect(w, r, "/admin/pages?error=Failed+to+delete+page", http.StatusSeeOther)
		return
	}

	if _, err := adminDB.Exec("UPDATE cms_routes SET page_id = NULL, view_name = 'home' WHERE page_id = ?", id); err != nil {
		http.Redirect(w, r, "/admin/pages?error=Failed+to+update+linked+routes", http.StatusSeeOther)
		return
	}

	http.Redirect(w, r, "/admin/pages?success=Page+deleted", http.StatusSeeOther)
}

func handleAdminRoutes(w http.ResponseWriter, r *http.Request, views *template.Template, app AppSettings, username string) {
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}

		path := normalizePath(r.FormValue("path"))
		pageID := strings.TrimSpace(r.FormValue("page_id"))
		isActive := 0
		if r.FormValue("is_active") == "on" {
			isActive = 1
		}

		if path == "" {
			http.Redirect(w, r, "/admin/routes?error=Route+path+is+required", http.StatusSeeOther)
			return
		}
		if pageID == "" {
			http.Redirect(w, r, "/admin/routes?error=Please+assign+a+page", http.StatusSeeOther)
			return
		}

		viewName, err := getPageViewNameByID(pageID)
		if err != nil {
			http.Redirect(w, r, "/admin/routes?error=Invalid+page+selection", http.StatusSeeOther)
			return
		}

		if _, err := adminDB.Exec(
			"INSERT INTO cms_routes (path, view_name, page_id, is_active) VALUES (?, ?, ?, ?)",
			path, viewName, pageID, isActive,
		); err != nil {
			http.Redirect(w, r, "/admin/routes?error=Route+already+exists+or+invalid", http.StatusSeeOther)
			return
		}

		http.Redirect(w, r, "/admin/routes?success=Route+created", http.StatusSeeOther)
		return
	}

	routes, err := listRoutes()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	pages, err := listPages()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	data := map[string]any{
		"Title":    "Admin Routes | " + app.Name,
		"Desc":     "Create and manage public routes",
		"Keywords": "admin routes",
		"AppName":  app.Name,
		"Version":  app.Version,
		"Tagline":  app.Tagline,
		"Support":  app.SupportEmail,
		"Env":      app.Environment,
		"Username": username,
		"Routes":   routes,
		"Pages":    pages,
		"Error":    r.URL.Query().Get("error"),
		"Success":  r.URL.Query().Get("success"),
	}

	if err := views.ExecuteTemplate(w, "admin_routes", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func handleAdminRouteUpdate(w http.ResponseWriter, r *http.Request, _ *template.Template, _ AppSettings, _ string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	id := strings.TrimSpace(r.FormValue("id"))
	path := normalizePath(r.FormValue("path"))
	pageID := strings.TrimSpace(r.FormValue("page_id"))
	isActive := 0
	if r.FormValue("is_active") == "on" {
		isActive = 1
	}

	if id == "" || path == "" || pageID == "" {
		http.Redirect(w, r, "/admin/routes?error=Invalid+route+update+payload", http.StatusSeeOther)
		return
	}

	viewName, err := getPageViewNameByID(pageID)
	if err != nil {
		http.Redirect(w, r, "/admin/routes?error=Invalid+page+selection", http.StatusSeeOther)
		return
	}

	if _, err := adminDB.Exec(
		"UPDATE cms_routes SET path = ?, view_name = ?, page_id = ?, is_active = ? WHERE id = ?",
		path, viewName, pageID, isActive, id,
	); err != nil {
		http.Redirect(w, r, "/admin/routes?error=Failed+to+update+route", http.StatusSeeOther)
		return
	}

	http.Redirect(w, r, "/admin/routes?success=Route+updated", http.StatusSeeOther)
}

func handleAdminRouteDelete(w http.ResponseWriter, r *http.Request, _ *template.Template, _ AppSettings, _ string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	id := strings.TrimSpace(r.FormValue("id"))
	if id == "" {
		http.Redirect(w, r, "/admin/routes?error=Missing+route+id", http.StatusSeeOther)
		return
	}

	if _, err := adminDB.Exec("DELETE FROM cms_routes WHERE id = ?", id); err != nil {
		http.Redirect(w, r, "/admin/routes?error=Failed+to+delete+route", http.StatusSeeOther)
		return
	}

	http.Redirect(w, r, "/admin/routes?success=Route+deleted", http.StatusSeeOther)
}

type dashboardResult struct {
	Pages      int
	Menus      int
	Routes     int
	PageItems  []string
	MenuItems  []string
	RouteItems []string
}

func loadDashboardData() (dashboardResult, error) {
	result := dashboardResult{}

	if err := adminDB.QueryRow("SELECT COUNT(*) FROM cms_pages").Scan(&result.Pages); err != nil {
		return result, err
	}
	if err := adminDB.QueryRow("SELECT COUNT(*) FROM cms_menus").Scan(&result.Menus); err != nil {
		return result, err
	}
	if err := adminDB.QueryRow("SELECT COUNT(*) FROM cms_routes").Scan(&result.Routes); err != nil {
		return result, err
	}

	pages, err := listNames("SELECT title FROM cms_pages ORDER BY id ASC LIMIT 6")
	if err != nil {
		return result, err
	}
	menus, err := listNames("SELECT label FROM cms_menus ORDER BY id ASC LIMIT 6")
	if err != nil {
		return result, err
	}
	routes, err := listNames("SELECT path FROM cms_routes ORDER BY id ASC LIMIT 6")
	if err != nil {
		return result, err
	}

	result.PageItems = pages
	result.MenuItems = menus
	result.RouteItems = routes
	return result, nil
}

func listNames(query string) ([]string, error) {
	rows, err := adminDB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []string{}
	for rows.Next() {
		var item string
		if err := rows.Scan(&item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}

	return items, rows.Err()
}

func listPages() ([]adminPage, error) {
	rows, err := adminDB.Query("SELECT id, title, slug, view_name FROM cms_pages ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	pages := []adminPage{}
	for rows.Next() {
		page := adminPage{}
		if err := rows.Scan(&page.ID, &page.Title, &page.Slug, &page.ViewName); err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}

	return pages, rows.Err()
}

func listRoutes() ([]adminRoute, error) {
	rows, err := adminDB.Query("SELECT id, path, view_name, page_id, is_active FROM cms_routes ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	routes := []adminRoute{}
	for rows.Next() {
		var isActiveInt int
		route := adminRoute{}
		if err := rows.Scan(&route.ID, &route.Path, &route.ViewName, &route.PageID, &isActiveInt); err != nil {
			return nil, err
		}
		route.IsActive = isActiveInt == 1
		routes = append(routes, route)
	}

	return routes, rows.Err()
}

func getPageViewNameByID(pageID string) (string, error) {
	var viewName string
	if err := adminDB.QueryRow("SELECT view_name FROM cms_pages WHERE id = ?", pageID).Scan(&viewName); err != nil {
		return "", err
	}
	return viewName, nil
}

func createPageViewFile(slug, viewName, title, content string) error {
	if err := os.MkdirAll(filepath.Join("app", "views", "pages"), 0o755); err != nil {
		return err
	}

	if strings.TrimSpace(content) == "" {
		content = "<p>New dynamic page content.</p>"
	}

	content = strings.ReplaceAll(content, "{{", "&#123;&#123;")
	content = strings.ReplaceAll(content, "}}", "&#125;&#125;")

	fileText := fmt.Sprintf(`{{define %q}}
{{template "header" .}}
  <section class="rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
    <p class="text-xs font-semibold uppercase tracking-[0.2em] text-slate-500">Page</p>
    <h1 class="mt-3 text-3xl font-bold tracking-tight text-slate-950">%s</h1>
    <div class="mt-4 text-sm leading-6 text-slate-700">
      %s
    </div>
  </section>
{{template "footer" .}}
{{end}}
`, viewName, template.HTMLEscapeString(title), content)

	filePath := filepath.Join("app", "views", "pages", slug+".html")
	return os.WriteFile(filePath, []byte(fileText), 0o644)
}

func ensureAdminStore(app AppSettings) error {
	adminInitOnce.Do(func() {
		databasePath := app.DatabasePath
		if databasePath == "" {
			databasePath = "app/db/app.db"
		}

		dbDir := filepath.Dir(databasePath)
		if dbDir != "." {
			if err := os.MkdirAll(dbDir, 0o755); err != nil {
				adminInitErr = fmt.Errorf("create database directory: %w", err)
				return
			}
		}

		adminDB, adminInitErr = sql.Open("sqlite", databasePath)
		if adminInitErr != nil {
			return
		}

		schema := []string{
			`CREATE TABLE IF NOT EXISTS admin_users (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				username TEXT NOT NULL UNIQUE,
				password TEXT NOT NULL
			);`,
			`CREATE TABLE IF NOT EXISTS cms_pages (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				title TEXT NOT NULL,
				slug TEXT NOT NULL UNIQUE
			);`,
			`CREATE TABLE IF NOT EXISTS cms_menus (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				label TEXT NOT NULL,
				url TEXT NOT NULL
			);`,
			`CREATE TABLE IF NOT EXISTS cms_routes (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				path TEXT NOT NULL UNIQUE,
				view_name TEXT NOT NULL
			);`,
		}

		for _, stmt := range schema {
			if _, err := adminDB.Exec(stmt); err != nil {
				adminInitErr = fmt.Errorf("init database: %w", err)
				return
			}
		}

		if err := ensureColumn("cms_pages", "view_name", "TEXT"); err != nil {
			adminInitErr = err
			return
		}
		if err := ensureColumn("cms_routes", "page_id", "INTEGER NULL"); err != nil {
			adminInitErr = err
			return
		}
		if err := ensureColumn("cms_routes", "is_active", "INTEGER NOT NULL DEFAULT 1"); err != nil {
			adminInitErr = err
			return
		}

		_, _ = adminDB.Exec(`UPDATE cms_pages SET view_name = CASE
			WHEN slug = 'home' THEN 'home'
			WHEN slug = 'contact' THEN 'contact'
			ELSE 'page_' || REPLACE(slug, '-', '_')
		END
		WHERE view_name IS NULL OR TRIM(view_name) = ''`)

		_, _ = adminDB.Exec(`UPDATE cms_routes SET is_active = 1 WHERE is_active IS NULL`)

		seed := []string{
			`INSERT OR IGNORE INTO admin_users (username, password) VALUES ('admin', 'admin');`,
			`INSERT OR IGNORE INTO cms_pages (title, slug, view_name) VALUES ('Home', 'home', 'home');`,
			`INSERT OR IGNORE INTO cms_pages (title, slug, view_name) VALUES ('Contact', 'contact', 'contact');`,
			`INSERT OR IGNORE INTO cms_menus (label, url) VALUES ('Home', '/');`,
			`INSERT OR IGNORE INTO cms_menus (label, url) VALUES ('Contact', '/contact');`,
			`INSERT OR IGNORE INTO cms_routes (path, view_name, is_active) VALUES ('/', 'home', 1);`,
			`INSERT OR IGNORE INTO cms_routes (path, view_name, is_active) VALUES ('/contact', 'contact', 1);`,
			`INSERT OR IGNORE INTO cms_routes (path, view_name, is_active) VALUES ('/contact-us', 'contact', 1);`,
		}

		for _, stmt := range seed {
			if _, err := adminDB.Exec(stmt); err != nil {
				adminInitErr = fmt.Errorf("seed database: %w", err)
				return
			}
		}
	})

	return adminInitErr
}

func isValidAdminCredentials(username, password string) bool {
	var stored string
	err := adminDB.QueryRow("SELECT password FROM admin_users WHERE username = ?", username).Scan(&stored)
	if err != nil {
		return false
	}

	return stored == password
}

func createSessionToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	return hex.EncodeToString(raw), nil
}

func sanitizeSlug(input string) string {
	slug := strings.ToLower(strings.TrimSpace(input))
	slug = strings.ReplaceAll(slug, " ", "-")
	slug = slugRegex.ReplaceAllString(slug, "-")
	slug = dashRegex.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	return slug
}

func normalizePath(path string) string {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return ""
	}
	if !strings.HasPrefix(clean, "/") {
		clean = "/" + clean
	}
	clean = strings.ReplaceAll(clean, "//", "/")
	if len(clean) > 1 {
		clean = strings.TrimSuffix(clean, "/")
	}
	return clean
}

func ensureColumn(tableName, columnName, definition string) error {
	has, err := hasColumn(tableName, columnName)
	if err != nil {
		return err
	}
	if has {
		return nil
	}

	_, err = adminDB.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", tableName, columnName, definition))
	if err != nil {
		return fmt.Errorf("add column %s.%s: %w", tableName, columnName, err)
	}

	return nil
}

func hasColumn(tableName, columnName string) (bool, error) {
	rows, err := adminDB.Query(fmt.Sprintf("PRAGMA table_info(%s)", tableName))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid        int
			name       string
			colType    string
			notNull    int
			defaultVal sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultVal, &pk); err != nil {
			return false, err
		}

		if strings.EqualFold(name, columnName) {
			return true, nil
		}
	}

	return false, rows.Err()
}
