// Command water-watch serves the Water Watch web app.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/Zalameri/water-watch/internal/server"
	"github.com/Zalameri/water-watch/internal/store"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on")
	dbPath := flag.String("db", "waterwatch.db", "SQLite database file")
	flag.Parse()

	st, err := store.Open(*dbPath, time.Now)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer st.Close()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           server.New(st),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("Water Watch listening on http://%s (database %s)", *addr, *dbPath)
	log.Fatal(srv.ListenAndServe())
}
