package workbench

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed ui
var assets embed.FS

func Handler() http.Handler {
	ui, err := fs.Sub(assets, "ui")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/demo", func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, demo()) })
	mux.HandleFunc("POST /api/run", runHTTP)
	mux.HandleFunc("GET /api/compare/demo", compareDemoHTTP)
	mux.HandleFunc("POST /api/compare/solve", compareSolveHTTP)
	for _, path := range compareRouteAliases {
		mux.HandleFunc("POST "+path, compareSolveHTTP)
	}
	for _, path := range compareDemoAliases {
		mux.HandleFunc("GET "+path, compareDemoHTTP)
	}
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
