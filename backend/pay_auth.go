package main

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// verifyTOTP checks a 6-digit RFC 6238 TOTP code with +/- 1 step (30s) clock skew.
func verifyTOTP(base32Secret, code string, now time.Time) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	norm := strings.ToUpper(strings.TrimRight(strings.ReplaceAll(base32Secret, " ", ""), "="))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(norm)
	if err != nil || len(key) == 0 {
		return false
	}
	step := now.UTC().Unix() / 30
	for delta := int64(-1); delta <= 1; delta++ {
		if totpAt(key, step+delta) == code {
			return true
		}
	}
	return false
}

func totpAt(key []byte, counter int64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(counter))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (int(sum[offset])&0x7f)<<24 |
		(int(sum[offset+1])&0xff)<<16 |
		(int(sum[offset+2])&0xff)<<8 |
		(int(sum[offset+3]) & 0xff)
	return fmt.Sprintf("%06d", code%1000000)
}

// PayRoleAuth supports owner (ADMIN_SECRET + optional ADMIN_TOTP_SECRET) and
// confirmer (CONFIRMER_SECRET, limited to claims/confirm/partial/reject only).
func PayRoleAuth(ownerSecret, totpSecret, confirmerSecret string) PayAdminAuth {
	var mu sync.Mutex
	fails := map[string][]time.Time{}

	return func(r *http.Request) (string, bool) {
		ip := clientIP(r)

		mu.Lock()
		cut := time.Now().Add(-10 * time.Minute)
		kept := fails[ip][:0]
		for _, t := range fails[ip] {
			if t.After(cut) {
				kept = append(kept, t)
			}
		}
		fails[ip] = kept
		blocked := len(kept) >= 10
		mu.Unlock()
		if blocked {
			return "", false
		}

		got := r.Header.Get("X-Admin-Secret")
		if ownerSecret != "" && subtle.ConstantTimeCompare([]byte(got), []byte(ownerSecret)) == 1 {
			if totpSecret != "" && !verifyTOTP(totpSecret, r.Header.Get("X-Admin-TOTP"), time.Now()) {
				mu.Lock()
				fails[ip] = append(fails[ip], time.Now())
				mu.Unlock()
				return "", false
			}
			return "owner", true
		}

		if confirmerSecret != "" && subtle.ConstantTimeCompare([]byte(got), []byte(confirmerSecret)) == 1 {
			// Confirmer is refused on Settings, Codes, Refund, Unmatched, Summary, Ledger, Customers
			p := r.URL.Path
			if strings.Contains(p, "/admin/settings") ||
				strings.Contains(p, "/admin/codes") ||
				strings.Contains(p, "/admin/unmatched") ||
				strings.Contains(p, "/admin/summary") ||
				strings.Contains(p, "/admin/ledger.csv") ||
				strings.Contains(p, "/admin/customers") ||
				strings.HasSuffix(p, "/refund") {
				return "", false
			}
			return "confirmer", true
		}

		mu.Lock()
		fails[ip] = append(fails[ip], time.Now())
		mu.Unlock()
		return "", false
	}
}

func envBool(name string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return v == "1" || v == "true" || v == "yes"
}
