package main

import (
	"example.com/voxel-aperture/internal/workbench"
	"flag"
	"log"
	"net/http"
	"time"
)

func main() {
	address := flag.String("addr", "127.0.0.1:8166", "listen address")
	flag.Parse()
	server := &http.Server{Addr: *address, Handler: workbench.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 120 * time.Second, WriteTimeout: 300 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("Open http://%s", *address)
	log.Fatal(server.ListenAndServe())
}
