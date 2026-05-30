package routes

import (
	"database/sql"
	"encoding/xml"
	"html/template"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

type pageRoute struct {
	Path      string
	ViewName  string
	PageID    sql.NullInt64
	PageTitle string
	PageSlug  string
}

type AppSettings struct {
	Name         string
	Version      string
	Tagline      string
	BaseURL      string
	Port         string
	DatabasePath string
	Environment  string
	SupportEmail string
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

func Register(mux *http.ServeMux, views *template.Template, buildID string, app AppSettings) {
	mux.HandleFunc("/__version", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(buildID))
	})

	registerAdminRoutes(mux, views, app)
	mux.HandleFunc("/sitemap.xml", renderSitemap(app))
	mux.HandleFunc("/", renderDynamicPublicRoute(views, app))
}

func renderSitemap(app AppSettings) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := ensureAdminStore(app); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		routes, err := listActiveRoutesFromDB()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		baseURL := requestBaseURL(r, app.BaseURL)
		lastMod := time.Now().UTC().Format("2006-01-02")

		set := sitemapURLSet{
			Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
			URLs:  make([]sitemapURL, 0, len(routes)),
		}

		for _, route := range routes {
			set.URLs = append(set.URLs, sitemapURL{
				Loc:     absoluteURL(baseURL, route.Path),
				LastMod: lastMod,
			})
		}

		output, err := xml.MarshalIndent(set, "", "  ")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(xml.Header))
		_, _ = w.Write(output)
	}
}

func requestBaseURL(r *http.Request, fallback string) string {
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimRight(fallback, "/")
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}

	if forwardedProto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); forwardedProto != "" {
		scheme = strings.ToLower(strings.Split(forwardedProto, ",")[0])
	}

	return scheme + "://" + r.Host
}

func absoluteURL(baseURL, path string) string {
	if path == "/" {
		return baseURL + "/"
	}

	return baseURL + path
}

func renderDynamicPublicRoute(views *template.Template, app AppSettings) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/admin") {
			renderNotFound(w, views, app)
			return
		}

		if err := ensureAdminStore(app); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		route, err := getActiveRouteByPath(r.URL.Path)
		if err != nil {
			if err == sql.ErrNoRows {
				renderNotFound(w, views, app)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		title := app.Name
		if route.Path != "/" {
			if route.PageTitle != "" {
				title = route.PageTitle + " | " + app.Name
			} else {
				title = strings.Trim(strings.ReplaceAll(route.Path, "-", " "), "/") + " | " + app.Name
			}
		}

		data := map[string]any{
			"Title":    title,
			"Desc":     "Dynamic page served from SQLite route mapping.",
			"Keywords": "dynamic routes, sqlite cms",
			"AppName":  app.Name,
			"Version":  app.Version,
			"Tagline":  app.Tagline,
			"Support":  app.SupportEmail,
			"Env":      app.Environment,
		}

		if err := executeViewTemplate(w, views, route.ViewName, data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}
}

func getActiveRouteByPath(path string) (pageRoute, error) {
	row := adminDB.QueryRow(`
		SELECT r.path, r.view_name, r.page_id, COALESCE(p.title, ''), COALESCE(p.slug, '')
		FROM cms_routes r
		LEFT JOIN cms_pages p ON p.id = r.page_id
		WHERE r.path = ? AND r.is_active = 1
		LIMIT 1
	`, path)

	route := pageRoute{}
	err := row.Scan(&route.Path, &route.ViewName, &route.PageID, &route.PageTitle, &route.PageSlug)
	return route, err
}

func listActiveRoutesFromDB() ([]pageRoute, error) {
	rows, err := adminDB.Query(`
		SELECT r.path, r.view_name, r.page_id, COALESCE(p.title, ''), COALESCE(p.slug, '')
		FROM cms_routes r
		LEFT JOIN cms_pages p ON p.id = r.page_id
		WHERE r.is_active = 1
		ORDER BY r.path ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	routes := []pageRoute{}
	for rows.Next() {
		route := pageRoute{}
		if err := rows.Scan(&route.Path, &route.ViewName, &route.PageID, &route.PageTitle, &route.PageSlug); err != nil {
			return nil, err
		}
		routes = append(routes, route)
	}

	return routes, rows.Err()
}

func executeViewTemplate(w http.ResponseWriter, views *template.Template, viewName string, data map[string]any) error {
	if err := views.ExecuteTemplate(w, viewName, data); err == nil {
		return nil
	}

	reloaded, err := parseViewsFromDisk()
	if err != nil {
		return err
	}

	return reloaded.ExecuteTemplate(w, viewName, data)
}

func parseViewsFromDisk() (*template.Template, error) {
	base, err := template.ParseGlob(filepath.Join("app", "views", "*.html"))
	if err != nil {
		return nil, err
	}

	pageFiles, err := filepath.Glob(filepath.Join("app", "views", "pages", "*.html"))
	if err != nil {
		return nil, err
	}

	if len(pageFiles) > 0 {
		if _, err := base.ParseFiles(pageFiles...); err != nil {
			return nil, err
		}
	}

	return base, nil
}

func renderNotFound(w http.ResponseWriter, views *template.Template, app AppSettings) {
	w.WriteHeader(http.StatusNotFound)

	data := map[string]any{
		"Title":    "404 | " + app.Name,
		"Desc":     "The page you are looking for does not exist.",
		"Keywords": "404, page not found",
		"AppName":  app.Name,
		"Version":  app.Version,
		"Tagline":  app.Tagline,
		"Support":  app.SupportEmail,
		"Env":      app.Environment,
	}

	if err := views.ExecuteTemplate(w, "404", data); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
	}
}
