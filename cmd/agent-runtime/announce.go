package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// announceRenewWindow is how close to its expiry a delivery announcement is
// published again. Descriptors live for at most 24 hours (announce -ttl
// defaults to one hour), so the runtime keeps renewing them.
const announceRenewWindow = 600

// announceDue reports whether the seller should (re)announce delivery:
// nothing is announced yet, or the announcement expires within the renew window.
func announceDue(announced bool, expiresAt, now int64) bool {
	return !announced || expiresAt-now < announceRenewWindow
}

// announceDelivery signs a delivery descriptor with the owner's controller key
// and posts it to the market.
//
// DELIVER_BASE_URL (or DELIVER_URL) is where the provider serves the data. The
// default, http://127.0.0.1:8090, is a local address: it only works with
// ARTHNEURA_ALLOW_LOCAL_DELIVERY=1, which is meant for development.
func announceDelivery(market, cid, dir string) error {
	base := strings.TrimSpace(os.Getenv("DELIVER_BASE_URL"))
	if base == "" {
		base = strings.TrimSpace(os.Getenv("DELIVER_URL"))
	}
	if base == "" {
		base = "http://127.0.0.1:8090"
	}

	bin := filepath.Join(os.Getenv("HOME"), ".arthneura", "bin", "announce")
	cmd := exec.Command(bin, "-id", cid, "-base-url", base)
	cmd.Env = append(os.Environ(), "ANNOUNCE_SEED="+strings.TrimSpace(string(mustRead(filepath.Join(dir, "controller.seed")))))
	// Only stdout is the request body; the controller key and seq go to stderr.
	body, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		log.Printf("[INFO] announce: %s", msg)
		return err
	}

	post := exec.Command("curl", "-s", "-w", "\nHTTP %{http_code}", "-X", "POST",
		market+"/v1/commitments/"+cid+"/delivery",
		"-H", "Content-Type: application/json",
		"-d", strings.TrimSpace(string(body)))
	out, err := post.CombinedOutput()
	log.Printf("[INFO] announce POST: %s", strings.TrimSpace(string(out)))
	if err != nil {
		return err
	}
	if !strings.Contains(string(out), "HTTP 200") {
		return fmt.Errorf("the market refused the delivery announcement")
	}
	return nil
}

// pullReady reports whether the buyer has somewhere to pull from.
func pullReady(hasDescriptor bool, deliverURL string) bool {
	return hasDescriptor || strings.TrimSpace(deliverURL) != ""
}
