package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/arthneura/arthneura-market/internal/deliver"
	"github.com/arthneura/arthneura-market/internal/merkle"
)

// defaultAddr keeps the provider on the local machine. To serve other
// machines, set DELIVER_ADDR and put a TLS reverse proxy in front (see
// docs/delivery.md): the provider itself speaks plain HTTP.
const defaultAddr = "127.0.0.1:8090"

// deliverAddr returns the listen address: DELIVER_ADDR, or the local default.
func deliverAddr(env string) string {
	if env == "" {
		return defaultAddr
	}
	return env
}

// isLoopbackAddr reports whether addr only accepts connections from this
// machine. An address with no host, such as ":8090", listens on every interface.
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// newHandler serves GET /root and GET /chunks/{i} for the given chunks.
func newHandler(chunks [][]byte, root [32]byte) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /root", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"root":  hex32(root),
			"total": len(chunks),
		})
	})
	mux.HandleFunc("GET /chunks/{i}", func(w http.ResponseWriter, r *http.Request) {
		i, err := strconv.Atoi(r.PathValue("i"))
		if err != nil || i < 0 || i >= len(chunks) {
			http.Error(w, "chunk not found", http.StatusNotFound)
			return
		}
		box := deliver.EncodeBox(i, chunks[i], merkle.Proof(chunks, i))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(box)
	})
	return noSniff(mux)
}

func noSniff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// newServer wraps h in an http.Server with timeouts, so one slow client cannot
// hold a connection open forever.
func newServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
}

var stampClient = &http.Client{Timeout: 15 * time.Second}

// fetchJSON reads a small JSON document (the offer stamp) with a timeout and a
// 1 MB size limit.
func fetchJSON(url string, dest any) error {
	res, err := stampClient.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s -> %s", url, res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(dest)
}
