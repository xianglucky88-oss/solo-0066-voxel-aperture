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
	mux.HandleFunc("POST /api/sample", loadHTTP)
	mux.HandleFunc("POST /api/view", viewHTTP)
	mux.HandleFunc("GET /api/sample.raw", rawHTTP)
	mux.HandleFunc("POST /api/undo", undoHTTP)
	mux.HandleFunc("POST /api/redo", redoHTTP)
	mux.HandleFunc("POST /api/cleanup/preview", previewHTTP)
	mux.HandleFunc("POST /api/cleanup/confirm", confirmHTTP)
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
