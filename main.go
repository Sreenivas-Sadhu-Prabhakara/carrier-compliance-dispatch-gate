// Command carrier-compliance-dispatch-gate keeps a 3PL's or shipper's carrier
// panel in one register: each carrier uploads its RC, insurance, permit or
// LTFRB franchise, LTO registration, PAN/GSTIN or TIN and bank proof through
// its own link; staff verify each document by reading it; and a dispatch gate
// refuses to tender a load to a carrier or truck whose verified documents do
// not cover every day of the trip.
//
// It is one binary with no dependencies outside the Go standard library. It
// stores everything in a JSON file and a folder of uploaded documents on this
// machine, and it makes no outbound network connection of any kind.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; use 0.0.0.0:<port> only to let carriers on your own network reach the upload portal")
	data := flag.String("data", "./carrier-compliance-dispatch-gate-data.json", "path to the local data file; uploaded documents go in a folder beside it")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("carrier-compliance-dispatch-gate: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute, // a 10 MB upload over a slow phone link
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	_, port, _ := net.SplitHostPort(listener.Addr().String())
	out := log.New(os.Stdout, "", 0)
	out.Printf("Carrier compliance and dispatch gate")
	out.Printf("  staff console http://127.0.0.1:%s  (answers only on this computer)", port)
	out.Printf("  data file     %s", store.Path())
	out.Printf("  documents     %s", store.FilesDir())
	if host, _, _ := net.SplitHostPort(addr); host != "127.0.0.1" && host != "localhost" && host != "::1" {
		out.Printf("  carrier links work from your own network at http://<this computer's address>:%s/portal.html#...", port)
	}
	out.Printf("  offline       nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
