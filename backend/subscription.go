package main

// Happ-style subscription links for paying customers.
//
// A paying customer gets one private link (/sub/<token>). Clients such as
// Happ, V2RayTun and Hiddify fetch it, get every server route with the
// customer's own key in it, and show the plan's end date from the
// subscription-userinfo header. Exit nodes fetch the list of active customer
// keys (/v1/node/clients) and only accept those, so a link stops working when
// the account expires.

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

var (
	errNotPaying   = errors.New("subscription links are for paying customers with an active plan")
	errNoSubscribe = errors.New("subscription not found")
)

const subscriptionPublicBase = "https://api.otsi.cc"

func newSubToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// isPayingLocked: the account has time left and either an active legacy order,
// a paid plan device limit (set by ApplyPlanGrant / ApplyPlanGrantForOrder),
// or a durable GrantReceipt.
func (s *Store) isPayingLocked(acc *Account, now time.Time) bool {
	if acc == nil || acc.Revoked || !acc.ExpiresAt.After(now) {
		return false
	}
	if acc.PaidDeviceLimit > 0 {
		return true
	}
	for _, r := range s.state.GrantReceipts {
		if r != nil && r.AccountKey == acc.Key {
			return true
		}
	}
	for _, o := range s.state.Orders {
		if o.AccountKey == acc.Key && o.Status == "active" {
			return true
		}
	}
	return false
}

// EnsureSubscription returns the account's link token, creating it (and the
// customer's node key) on first use. rotate replaces both, which cuts off any
// copy of the old link within a minute.
func (s *Store) EnsureSubscription(key string, rotate bool, now time.Time) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return nil, errors.New("account key not found")
	}
	if !s.isPayingLocked(acc, now) {
		return acc, errNotPaying
	}
	if acc.SubToken == "" || rotate {
		acc.SubToken = newSubToken()
		acc.SubUUID = newUUID()
		s.saveLocked()
	}
	cp := *acc
	return &cp, nil
}

// AccountBySubToken finds the account for a link. paying says whether the
// link should still hand out servers.
func (s *Store) AccountBySubToken(token string, now time.Time) (acc *Account, paying bool, err error) {
	if token == "" {
		return nil, false, errNoSubscribe
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.state.Accounts {
		if a.SubToken != "" && subtle.ConstantTimeCompare([]byte(a.SubToken), []byte(token)) == 1 {
			cp := *a
			return &cp, s.isPayingLocked(a, now), nil
		}
	}
	return nil, false, errNoSubscribe
}

// ActiveSubUUIDs lists the node keys of every paying customer, sorted.
func (s *Store) ActiveSubUUIDs(now time.Time) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for _, a := range s.state.Accounts {
		if a.SubUUID != "" && s.isPayingLocked(a, now) {
			out = append(out, a.SubUUID)
		}
	}
	sort.Strings(out)
	return out
}

func subscriptionURL(token string) string {
	return subscriptionPublicBase + "/sub/" + token
}

// countryFlag turns "SG" into the flag emoji.
func countryFlag(cc string) string {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return ""
	}
	return string(rune(0x1F1E6+int(cc[0]-'A'))) + string(rune(0x1F1E6+int(cc[1]-'A')))
}

// routeName gives the "-R<n>" part of a link label, or "".
func routeName(fragment string) string {
	if i := strings.LastIndex(fragment, "-R"); i >= 0 && i+3 == len(fragment) && fragment[i+2] >= '0' && fragment[i+2] <= '9' {
		return fragment[i+1:]
	}
	return ""
}

// subscriptionLinks rewrites every vless:// route of every node to carry the
// customer's own key and a readable name. Other link types are left out so
// no shared key is ever handed out.
func subscriptionLinks(nodes []ExitNode, uuid string) []string {
	var out []string
	for _, n := range nodes {
		place := strings.TrimSpace(n.CountryName)
		if place == "" {
			place = strings.ToUpper(n.CountryCode)
		}
		if c := strings.TrimSpace(n.City); c != "" && !strings.EqualFold(c, place) {
			place += " " + c
		}
		for _, line := range strings.Split(n.URI, "\n") {
			u, err := url.Parse(strings.TrimSpace(line))
			if err != nil || u.Scheme != "vless" || u.Host == "" {
				continue
			}
			u.User = url.User(uuid)
			name := strings.TrimSpace(countryFlag(n.CountryCode) + " " + place)
			if r := routeName(u.Fragment); r != "" {
				name += " · " + r
				if r == "R5" {
					name += " (backup)"
				}
			}
			u.Fragment = name
			out = append(out, u.String())
		}
	}
	return out
}

func b64Header(s string) string {
	return "base64:" + base64.StdEncoding.EncodeToString([]byte(s))
}

// handleSubscription serves /sub/<token> to subscription clients.
func (s *Server) handleSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := strings.Trim(strings.TrimPrefix(r.URL.Path, "/sub/"), "/")
	now := time.Now().UTC()
	acc, paying, err := s.store.AccountBySubToken(token, now)
	if err != nil || acc.Revoked {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("profile-title", b64Header("NEVERDARK"))
	h.Set("profile-update-interval", "6")
	h.Set("profile-web-page-url", subscriptionPublicBase+"/")
	h.Set("support-url", subscriptionPublicBase+"/#download")
	h.Set("subscription-userinfo", fmt.Sprintf("upload=0; download=0; total=0; expire=%d", acc.ExpiresAt.Unix()))

	var links []string
	if paying {
		links = subscriptionLinks(s.store.ListNodes(), acc.SubUUID)
	} else {
		h.Set("announce", b64Header("Your NEVERDARK plan has ended. Renew at api.otsi.cc and this link works again."))
	}
	body := base64.StdEncoding.EncodeToString([]byte(strings.Join(links, "\n")))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(body))
	}
}

// handleAccountSubscription gives a signed-in paying customer their link.
// GET reads it (creating it on first use); POST {"rotate":true} replaces it.
func (s *Server) handleAccountSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := r.Header.Get("X-Account-Key")
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Account-Key"})
		return
	}
	rotate := r.Method == http.MethodPost && r.URL.Query().Get("rotate") == "1"
	acc, err := s.store.EnsureSubscription(key, rotate, time.Now().UTC())
	switch {
	case errors.Is(err, errNotPaying):
		writeJSON(w, http.StatusPaymentRequired, map[string]any{"error": err.Error(), "eligible": false})
		return
	case err != nil:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"eligible":  true,
		"url":       subscriptionURL(acc.SubToken),
		"expiresAt": acc.ExpiresAt,
	})
}

// handleNodeClients lets exit nodes (and the R5 Worker) fetch the keys of
// paying customers. It needs NODE_SYNC_SECRET; without it the endpoint is off.
func (s *Server) handleNodeClients(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("NODE_SYNC_SECRET")
	got := r.Header.Get("X-Node-Secret")
	if secret == "" || subtle.ConstantTimeCompare([]byte(secret), []byte(got)) != 1 {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	uuids := s.store.ActiveSubUUIDs(time.Now().UTC())
	writeJSON(w, http.StatusOK, map[string]any{
		"uuids":   uuids,
		"version": clientListVersion(uuids),
	})
}
