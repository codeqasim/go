package main

import "goapp/app/routes"

// appConfig is the single source of truth for app-level branding and runtime settings.
var appConfig = routes.AppSettings{
	Name:         "Go Panel",
	Version:      "1.0.0",
	Tagline:      "Routes and views starter",
	BaseURL:      "http://localhost:8081",
	Port:         "8081",
	DatabasePath: "app/db/app.db",
	Environment:  "development",
	SupportEmail: "support@example.com",
}
