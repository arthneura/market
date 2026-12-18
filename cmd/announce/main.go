package main

import (
	"flag"
	"log"
	"time"
)

func main() {
	id := flag.String("id", "", "commitment id hex")
	baseURL := flag.String("base-url", "", "delivery base URL (https://host[:port][/path])")
	seq := flag.Uint64("seq", 0, "announcement counter, must grow with every announcement (default: current unix time)")
	ttl := flag.Duration("ttl", time.Hour, "how long the descriptor stays valid (max 24h)")
	flag.Parse()
	if *id == "" {
		log.Fatal("-id required")
	}
	if *baseURL == "" {
		log.Fatal("-base-url required (the single-URL format was removed, see docs/delivery.md)")
	}
	runV2(*id, *baseURL, *seq, *ttl)
}

type errSeed struct{}

func (errSeed) Error() string { return "set SIGNER=alice|bob or ANNOUNCE_SEED" }
