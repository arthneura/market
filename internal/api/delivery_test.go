package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/delivery"
	"github.com/arthneura/arthneura-market/internal/store"
)

func testDB(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("ARTHNEURA_TEST_DSN")
	if dsn == "" {
		t.Skip("ARTHNEURA_TEST_DSN not set; run scripts/test-delivery-api.sh")
	}
	db, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func randBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

type deliveryFixture struct {
	db       *store.Store
	srv      *httptest.Server
	id       [32]byte
	seed     [32]byte
	provider []byte
}

// newDeliveryFixture indexes one provider agent (controlled by a fresh key)
// and one commitment, then starts the API on top of the database. The
// ARTHNEURA_ALLOW_LOCAL_DELIVERY variable is read here, so set it first.
func newDeliveryFixture(t *testing.T) *deliveryFixture {
	t.Helper()
	db := testDB(t)
	f := &deliveryFixture{db: db, provider: randBytes(t, 32)}
	copy(f.id[:], randBytes(t, 32))
	copy(f.seed[:], randBytes(t, 32))

	_, pub, err := announce.Sign(f.seed, []byte("probe"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := db.UpsertAgent(ctx, f.provider, pub[:], 1); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertCommitment(ctx, f.id[:], f.provider, randBytes(t, 32), randBytes(t, 32), 10, 1000, 1, "meta"); err != nil {
		t.Fatal(err)
	}

	f.srv = httptest.NewServer(NewMux(db))
	t.Cleanup(f.srv.Close)
	return f
}

func testDescriptor(seq uint64) delivery.Descriptor {
	return delivery.Descriptor{
		V:         1,
		Method:    "https",
		BaseURL:   "https://provider.example.com:8443",
		Seq:       seq,
		ExpiresAt: time.Now().Unix() + 3600,
	}
}

func (f *deliveryFixture) signed(t *testing.T, seed [32]byte, d delivery.Descriptor) map[string]any {
	t.Helper()
	sig, _, err := announce.SignDescriptor(seed, f.id, d)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"descriptor": d, "signature": hex.EncodeToString(sig[:])}
}

func (f *deliveryFixture) post(t *testing.T, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return f.postRaw(t, hex.EncodeToString(f.id[:]), raw)
}

func (f *deliveryFixture) postRaw(t *testing.T, idHex string, raw []byte) (int, map[string]any) {
	t.Helper()
	resp, err := http.Post(f.srv.URL+"/v1/commitments/"+idHex+"/delivery", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (f *deliveryFixture) get(t *testing.T) map[string]any {
	t.Helper()
	resp, err := http.Get(f.srv.URL + "/v1/commitments/" + hex.EncodeToString(f.id[:]))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// deliverySeqOf returns the announced seq in a commitment JSON, or -1.
func deliverySeqOf(m map[string]any) float64 {
	d, ok := m["delivery"].(map[string]any)
	if !ok {
		return -1
	}
	desc, ok := d["descriptor"].(map[string]any)
	if !ok {
		return -1
	}
	seq, ok := desc["seq"].(float64)
	if !ok {
		return -1
	}
	return seq
}

func mustStatus(t *testing.T, got, want int, resp map[string]any) {
	t.Helper()
	if got != want {
		t.Fatalf("status %d, want %d: %v", got, want, resp)
	}
}

func TestDeliveryAnnounceStoresAndServesTheDescriptor(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	if got := deliverySeqOf(f.get(t)); got != -1 {
		t.Fatalf("a new commitment must have no descriptor, got seq %v", got)
	}

	body := f.signed(t, f.seed, testDescriptor(1))
	status, resp := f.post(t, body)
	mustStatus(t, status, http.StatusOK, resp)

	got := f.get(t)
	if deliverySeqOf(got) != 1 {
		t.Fatalf("seq should be 1: %v", got)
	}
	d := got["delivery"].(map[string]any)
	if d["signature"] != body["signature"] {
		t.Fatal("the stored signature must be the announced one")
	}
	desc := d["descriptor"].(map[string]any)
	if desc["base_url"] != "https://provider.example.com:8443" || desc["method"] != "https" {
		t.Fatalf("unexpected descriptor: %v", desc)
	}
}

func TestDeliveryRefusesStaleAndEqualSeq(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	status, resp := f.post(t, f.signed(t, f.seed, testDescriptor(5)))
	mustStatus(t, status, http.StatusOK, resp)

	for _, seq := range []uint64{5, 4, 1} {
		status, resp := f.post(t, f.signed(t, f.seed, testDescriptor(seq)))
		mustStatus(t, status, http.StatusConflict, resp)
		if resp["current_seq"] != float64(5) {
			t.Fatalf("seq %d: current_seq should be 5: %v", seq, resp)
		}
	}

	status, resp = f.post(t, f.signed(t, f.seed, testDescriptor(6)))
	mustStatus(t, status, http.StatusOK, resp)
	if deliverySeqOf(f.get(t)) != 6 {
		t.Fatal("seq 6 should have replaced seq 5")
	}
}

// Replaying an older, still-valid announcement must not roll the URL back.
func TestDeliveryReplayOfAnOlderAnnouncementIsRefused(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	old := testDescriptor(2)
	old.BaseURL = "https://old.example.com"
	oldBody := f.signed(t, f.seed, old)
	status, resp := f.post(t, oldBody)
	mustStatus(t, status, http.StatusOK, resp)

	fresh := testDescriptor(3)
	fresh.BaseURL = "https://new.example.com"
	status, resp = f.post(t, f.signed(t, f.seed, fresh))
	mustStatus(t, status, http.StatusOK, resp)

	status, resp = f.post(t, oldBody)
	mustStatus(t, status, http.StatusConflict, resp)

	got := f.get(t)["delivery"].(map[string]any)["descriptor"].(map[string]any)
	if got["base_url"] != "https://new.example.com" {
		t.Fatalf("the replay must not roll the URL back: %v", got)
	}
}

func TestDeliveryRejectsAWrongSigner(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	var other [32]byte
	copy(other[:], randBytes(t, 32))
	status, resp := f.post(t, f.signed(t, other, testDescriptor(1)))
	mustStatus(t, status, http.StatusForbidden, resp)
	if deliverySeqOf(f.get(t)) != -1 {
		t.Fatal("nothing must be stored")
	}
}

func TestDeliveryRejectsATamperedDescriptor(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	body := f.signed(t, f.seed, testDescriptor(1))
	changed := testDescriptor(1)
	changed.BaseURL = "https://evil.example.com"
	body["descriptor"] = changed

	status, resp := f.post(t, body)
	mustStatus(t, status, http.StatusForbidden, resp)
}

func TestDeliveryRejectsLocalHostsWithoutTheDevFlag(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	for _, base := range []string{"https://127.0.0.1:8443", "https://localhost", "https://192.168.1.5:8443", "https://169.254.169.254"} {
		d := testDescriptor(1)
		d.BaseURL = base
		status, resp := f.post(t, f.signed(t, f.seed, d))
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status %d, want 400: %v", base, status, resp)
		}
	}
	if deliverySeqOf(f.get(t)) != -1 {
		t.Fatal("nothing must be stored")
	}
}

func TestDeliveryAllowsLocalHostsWithTheDevFlag(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "1")
	f := newDeliveryFixture(t)

	d := delivery.Descriptor{
		V:         1,
		Method:    "http",
		BaseURL:   "http://127.0.0.1:8090",
		Seq:       1,
		ExpiresAt: time.Now().Unix() + 600,
	}
	status, resp := f.post(t, f.signed(t, f.seed, d))
	mustStatus(t, status, http.StatusOK, resp)
}

func TestDeliveryUnknownCommitment(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	raw, err := json.Marshal(f.signed(t, f.seed, testDescriptor(1)))
	if err != nil {
		t.Fatal(err)
	}
	status, resp := f.postRaw(t, hex.EncodeToString(randBytes(t, 32)), raw)
	mustStatus(t, status, http.StatusNotFound, resp)
}

func TestDeliveryRejectsASuspendedProvider(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	if err := f.db.SetAgentStatus(context.Background(), f.provider, "suspended"); err != nil {
		t.Fatal(err)
	}
	status, resp := f.post(t, f.signed(t, f.seed, testDescriptor(1)))
	mustStatus(t, status, http.StatusForbidden, resp)
}

func TestDeliveryRejectsBadBodies(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	exp := time.Now().Unix() + 3600
	desc := func(extra string, seq string) string {
		return fmt.Sprintf(`{"v":1,"method":"https","base_url":"https://provider.example.com:8443","seq":%s,"expires_at":%d%s}`, seq, exp, extra)
	}
	zeroSig := strings.Repeat("00", 64)

	cases := map[string]string{
		"unknown body field":       `{"descriptor":` + desc("", "1") + `,"signature":"` + zeroSig + `","extra":1}`,
		"unknown descriptor field": `{"descriptor":` + desc(`,"token":"x"`, "1") + `,"signature":"` + zeroSig + `"}`,
		"short signature":          `{"descriptor":` + desc("", "1") + `,"signature":"abcd"}`,
		"not hex":                  `{"descriptor":` + desc("", "1") + `,"signature":"` + strings.Repeat("zz", 64) + `"}`,
		"not json":                 `hello`,
		"trailing data":            `{"descriptor":` + desc("", "1") + `,"signature":"` + zeroSig + `"}{}`,
		"missing descriptor":       `{"signature":"` + zeroSig + `"}`,
		"seq too large":            `{"descriptor":` + desc("", "9223372036854775808") + `,"signature":"` + zeroSig + `"}`,
		"seq zero":                 `{"descriptor":` + desc("", "0") + `,"signature":"` + zeroSig + `"}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			status, resp := f.postRaw(t, hex.EncodeToString(f.id[:]), []byte(raw))
			mustStatus(t, status, http.StatusBadRequest, resp)
		})
	}
	if deliverySeqOf(f.get(t)) != -1 {
		t.Fatal("nothing must be stored")
	}
}

func TestDeliveryRejectsAnOversizedBody(t *testing.T) {
	t.Setenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY", "")
	f := newDeliveryFixture(t)

	raw := `{"descriptor":{},"signature":"` + strings.Repeat("a", 20000) + `"}`
	status, resp := f.postRaw(t, hex.EncodeToString(f.id[:]), []byte(raw))
	mustStatus(t, status, http.StatusRequestEntityTooLarge, resp)
}

func TestDeliveryLegacyRouteIsDeprecated(t *testing.T) {
	f := newDeliveryFixture(t)
	for route, want := range map[string]bool{"deliver": true, "delivery": false} {
		resp, err := http.Post(f.srv.URL+"/v1/commitments/"+hex.EncodeToString(f.id[:])+"/"+route, "application/json", bytes.NewReader([]byte("{}")))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Deprecation") != ""; got != want {
			t.Fatalf("%s: Deprecation header present = %v, want %v", route, got, want)
		}
	}
}
