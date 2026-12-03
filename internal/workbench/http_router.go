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

	// Detector real-shot vs forecast workbench.
	mux.HandleFunc("POST /api/detector/run", detectorRunHTTP)
	mux.HandleFunc("GET /api/detector/demo", detectorDemoHTTP)
	for _, path := range detectorRouteAliases {
		mux.HandleFunc("POST "+path, detectorRunHTTP)
	}
	for _, path := range detectorDemoAliases {
		mux.HandleFunc("GET "+path, detectorDemoHTTP)
	}

	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
