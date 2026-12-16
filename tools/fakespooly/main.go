// Command fakespooly startet den Testserver für den Ende-zu-Ende-Test.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/blanus-1/spooly-connect/internal/fakespooly"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18080", "Adresse, nur lokal")
	logDatei := flag.String("log", "fakespooly.jsonl", "Protokoll, eine JSON-Zeile je Anfrage mit Schreibzugriff")
	flag.Parse()

	f, err := os.Create(*logDatei)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()

	srv := &http.Server{Addr: *addr, Handler: fakespooly.New(f).Handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("fakespooly lauscht auf %s", *addr)
	log.Fatal(srv.ListenAndServe())
}
