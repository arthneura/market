package announce

import (
	"fmt"
	"net/url"
	"time"
)

// MaxLifetime is how far in the future a provider may set the expiry of a
// delivery announcement. A leaked signature stops being replayable after this.
const MaxLifetime = 24 * time.Hour

// MaxURLLen is the longest delivery URL the market accepts.
const MaxURLLen = 2048

// VerifyBounded is Verify plus an upper limit on how far expiresAt may be
// in the future. maxLifetime <= 0 disables the upper limit.
func VerifyBounded(controllerPub [32]byte, sigBytes [64]byte, msg []byte, expiresAt int64, maxLifetime time.Duration) error {
	if maxLifetime > 0 && expiresAt > time.Now().Add(maxLifetime).Unix() {
		return fmt.Errorf("announce expiry too far in the future (max %s)", maxLifetime)
	}
	return Verify(controllerPub, sigBytes, msg, expiresAt)
}

// ValidateURL checks a delivery URL. It does not change it, because the
// provider signs the exact string. Localhost is NOT rejected here.
func ValidateURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("url required")
	}
	if len(raw) > MaxURLLen {
		return fmt.Errorf("url longer than %d bytes", MaxURLLen)
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f {
			return fmt.Errorf("url contains whitespace or control characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("bad url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("url scheme must be http or https")
	}
	if u.Hostname() == "" {
		return fmt.Errorf("url host required")
	}
	if u.User != nil {
		return fmt.Errorf("url must not contain credentials")
	}
	return nil
}
