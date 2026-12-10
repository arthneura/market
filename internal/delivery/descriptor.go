// Package delivery defines the Delivery Descriptor: the signed statement a
// provider publishes to say where (and until when) a commitment's data can be
// fetched. Version 1 knows one method, HTTPS. The market stores and relays the
// descriptor; it never fetches data and never holds keys or funds.
//
// Canonical form (what gets hashed and signed): the JSON object with fields in
// this exact order and no whitespace:
//
//	{"v":1,"method":"https","base_url":"...","seq":7,"expires_at":1796603600}
package delivery

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/blake2b"
)

const (
	// Version is the only descriptor version this package understands.
	Version = 1
	// MethodHTTPS fetches chunks from base_url over HTTPS.
	MethodHTTPS = "https"
	// methodHTTP exists only for local development (see Options.AllowLocal).
	methodHTTP = "http"

	// MaxBaseURLLen is the longest base_url accepted.
	MaxBaseURLLen = 2048
	// MaxDescriptorBytes is the largest serialized descriptor accepted.
	MaxDescriptorBytes = 4096
	// MaxLifetime is how far in the future expires_at may be.
	MaxLifetime = 24 * time.Hour
)

// ErrInvalid is wrapped by every validation error.
var ErrInvalid = errors.New("invalid delivery descriptor")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Descriptor says where a commitment's data can be fetched.
type Descriptor struct {
	V         int    `json:"v"`
	Method    string `json:"method"`
	BaseURL   string `json:"base_url"`
	Seq       uint64 `json:"seq"`
	ExpiresAt int64  `json:"expires_at"`
}

// Options controls validation.
type Options struct {
	// AllowLocal permits http, localhost and private addresses. Development only.
	AllowLocal bool
	// Now overrides the clock (zero means time.Now()).
	Now time.Time
}

func (o Options) now() time.Time {
	if o.Now.IsZero() {
		return time.Now()
	}
	return o.Now
}

// Parse decodes a descriptor strictly: unknown fields and trailing data are
// rejected. It does not validate field values; call Validate for that.
func Parse(raw []byte) (Descriptor, error) {
	if len(raw) == 0 || len(raw) > MaxDescriptorBytes {
		return Descriptor{}, invalid("size must be between 1 and %d bytes", MaxDescriptorBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var d Descriptor
	if err := dec.Decode(&d); err != nil {
		return Descriptor{}, invalid("bad json: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Descriptor{}, invalid("trailing data after descriptor")
	}
	return d, nil
}

// Validate checks every field. A nil error means the descriptor is acceptable
// for announcement right now.
func (d Descriptor) Validate(opt Options) error {
	if d.V != Version {
		return invalid("v must be %d, got %d", Version, d.V)
	}
	switch {
	case d.Method == MethodHTTPS:
	case d.Method == methodHTTP && opt.AllowLocal:
	default:
		return invalid("method must be %q, got %q", MethodHTTPS, d.Method)
	}
	if d.Seq > math.MaxInt64 {
		return invalid("seq is too large")
	}
	if d.Seq == 0 {
		return invalid("seq must be at least 1")
	}
	now := opt.now()
	if d.ExpiresAt <= now.Unix() {
		return invalid("expires_at is in the past")
	}
	if d.ExpiresAt > now.Add(MaxLifetime).Unix() {
		return invalid("expires_at is more than %s ahead", MaxLifetime)
	}
	return validateBaseURL(d.BaseURL, d.Method, opt.AllowLocal)
}

// Expired reports whether the descriptor is past its expires_at.
func (d Descriptor) Expired(now time.Time) bool {
	return d.ExpiresAt <= now.Unix()
}

// Canonical returns the canonical byte form (see the package comment).
func (d Descriptor) Canonical() []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	// A struct of strings and integers cannot fail to encode.
	_ = enc.Encode(d)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// Hash is the blake2b-256 of the canonical form. Signatures cover this hash.
func (d Descriptor) Hash() [32]byte {
	return blake2b.Sum256(d.Canonical())
}

// safeURLChar limits base_url to characters that need no JSON escaping and
// cannot smuggle userinfo, query or fragment.
func safeURLChar(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune("-._~:/[]%", r)
}

func validateBaseURL(raw, method string, allowLocal bool) error {
	if raw == "" {
		return invalid("base_url is required")
	}
	if len(raw) > MaxBaseURLLen {
		return invalid("base_url longer than %d bytes", MaxBaseURLLen)
	}
	for _, r := range raw {
		if !safeURLChar(r) {
			return invalid("base_url contains a character that is not allowed: %q", r)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return invalid("base_url does not parse: %v", err)
	}
	if !strings.HasPrefix(raw, method+"://") || u.Scheme != method {
		return invalid("base_url must start with %s:// (lowercase) to match method %q", method, method)
	}
	if u.User != nil {
		return invalid("base_url must not contain credentials")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return invalid("base_url must not contain a query or fragment")
	}
	host := u.Hostname()
	if host == "" {
		return invalid("base_url has no host")
	}
	if host != strings.ToLower(host) {
		return invalid("host must be lowercase")
	}
	if strings.HasSuffix(u.Host, ":") {
		return invalid("port is empty")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return invalid("port must be between 1 and 65535")
		}
	}
	if u.Path != "" {
		if strings.HasSuffix(u.Path, "/") {
			return invalid("base_url must not end with /")
		}
		for _, seg := range strings.Split(strings.TrimPrefix(u.Path, "/"), "/") {
			if seg == "" || seg == "." || seg == ".." {
				return invalid("base_url path has an empty or relative segment")
			}
		}
	}
	return CheckHost(host, allowLocal)
}
