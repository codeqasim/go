package main

import (
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"goapp/app/routes"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "watch" {
		runWatcher()
		return
	}

	runServer()
}

func runServer() {
	buildID := strconv.FormatInt(time.Now().UnixNano(), 10)
	views := template.Must(template.ParseGlob(filepath.Join("app", "views", "*.html")))
	mux := http.NewServeMux()

	routes.Register(mux, views, buildID, appConfig)

	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("assets"))))

	log.Println("Go app running on http://localhost:8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}
