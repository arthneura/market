package main

import (
	"encoding/hex"
	"encoding/json"
	"flag"
	"log"
	"os"
	"time"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/vedhavyas/go-subkey/v2"
	"github.com/vedhavyas/go-subkey/v2/sr25519"
)

func main() {
	id := flag.String("id", "", "commitment id hex")
	url := flag.String("url", "http://127.0.0.1:8090", "deliver url")
	exp := flag.Int64("exp", time.Now().Unix()+3600, "unix expiry")
	baseURL := flag.String("base-url", "", "v2: delivery base URL (https://host[:port][/path]); switches to the descriptor format")
	seq := flag.Uint64("seq", 0, "v2: announcement counter, must grow with every announcement (default: current unix time)")
	ttl := flag.Duration("ttl", time.Hour, "v2: how long the descriptor stays valid (max 24h)")
	flag.Parse()
	if *baseURL != "" {
		runV2(*id, *baseURL, *seq, *ttl)
		return
	}
	if *id == "" {
		log.Fatal("-id required")
	}
	log.Print("warning: the single-URL format is deprecated; use -base-url (docs/delivery.md)")
	if err := announce.ValidateURL(*url); err != nil {
		log.Fatal(err)
	}
	if *exp > time.Now().Add(announce.MaxLifetime).Unix() {
		log.Fatalf("-exp is more than %s from now", announce.MaxLifetime)
	}
	msg := announce.Message(*id, *url, *exp)
	sig, pub, err := sign(msg)
	if err != nil {
		log.Fatal(err)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"url":        *url,
		"expires_at": *exp,
		"signature":  hex.EncodeToString(sig[:]),
		"public":     hex.EncodeToString(pub[:]),
	})
}

func sign(msg []byte) ([64]byte, [32]byte, error) {
	who := os.Getenv("SIGNER")
	if who == "alice" || who == "bob" {
		uri := "//Alice"
		if who == "bob" {
			uri = "//Bob"
		}
		kp, err := subkey.DeriveKeyPair(sr25519.Scheme{}, uri)
		if err != nil {
			return [64]byte{}, [32]byte{}, err
		}
		sigb, err := kp.Sign(msg)
		if err != nil {
			return [64]byte{}, [32]byte{}, err
		}
		var sig [64]byte
		var pub [32]byte
		copy(sig[:], sigb)
		copy(pub[:], kp.Public())
		return sig, pub, nil
	}
	seedHex := os.Getenv("ANNOUNCE_SEED")
	if seedHex == "" {
		return [64]byte{}, [32]byte{}, errSeed{}
	}
	sb, err := hex.DecodeString(seedHex)
	if err != nil || len(sb) != 32 {
		return [64]byte{}, [32]byte{}, errSeed{}
	}
	var seed [32]byte
	copy(seed[:], sb)
	return announce.Sign(seed, msg)
}

type errSeed struct{}

func (errSeed) Error() string { return "set SIGNER=alice|bob or ANNOUNCE_SEED" }
