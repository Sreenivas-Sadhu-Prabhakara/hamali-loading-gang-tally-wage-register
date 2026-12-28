// Command hamali-loading-gang-tally-wage-register keeps the tally of a
// godown's or mandi's loading and unloading gangs: every truck job, each
// hamal's piece-rate share of it, advances and deductions within the legal
// limits, the daily gang wage sheet, the Mathadi or hamali Board levy where a
// Board applies, and the register of wages paid.
//
// One binary, standard library only. It serves a small web interface on the
// loopback address, keeps everything in one JSON file on this machine, and
// makes no outbound network connection of any kind.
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
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./hamali-loading-gang-tally-wage-register-data.json", "path to the local data file")
	flag.Parse()
	if err := run(*addr, *data); err != nil {
		log.Fatalf("hamali-loading-gang-tally-wage-register: %v", err)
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
		Handler:           NewServer(store, ui, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("Hamali loading-gang tally and wage register")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
