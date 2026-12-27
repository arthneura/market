package main

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"github.com/arthneura/arthneura-market/internal/merkle"
)

// commitmentLookup returns the Merkle root (hex) and the chunk count the market
// has for a commitment.
type commitmentLookup func(id string) (root string, total int64, err error)

// newStoreHandler serves many commitments from one chunk store, each under its
// own path:
//
//	GET /c/<commitment id>/root
//	GET /c/<commitment id>/chunks/<i>
//
// So a descriptor announces base_url <host>/c/<commitment id> and pull fetches
// <base_url>/chunks/<i>. For every request the root and chunk count come from
// the market, and nothing is served unless the stored chunks hash to that root
// (chunksFromStore). An id that is not 32-byte hex, an unknown commitment and
// chunks that do not match all answer 404.
func newStoreHandler(dir string, lookup commitmentLookup) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /c/{id}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		id, err := cleanStoreID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "commitment not found", http.StatusNotFound)
			return
		}
		dir := storeFor(dir, id)
		root, total, err := lookup(id)
		if err != nil {
			http.Error(w, "commitment not found", http.StatusNotFound)
			return
		}
		chunks, err := chunksFromStore(dir, id, total, root)
		if err != nil {
			http.Error(w, "chunks not available", http.StatusNotFound)
			return
		}
		if r.PathValue("rest") == "leaves" {
			b, err := os.ReadFile(filepath.Join(dir, id, "leaves.bin"))
			if err != nil || int64(len(b)) != total*32 {
				http.Error(w, "leaves not available", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"leaves": hex.EncodeToString(b)})
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + r.PathValue("rest")
		r2.URL.RawPath = ""
		newHandler(chunks, merkle.Root(chunks)).ServeHTTP(w, r2)
	})
	return noSniff(mux)
}

// storeFor picks ARTHNEURA_SEALED_STORE for ids the main store does not have.
func storeFor(dir, id string) string {
	extra := os.Getenv("ARTHNEURA_SEALED_STORE")
	if extra == "" {
		return dir
	}
	if _, err := os.Stat(filepath.Join(dir, id)); err == nil {
		return dir
	}
	return extra
}
