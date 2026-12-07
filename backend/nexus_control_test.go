package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func makeTestCSR(t *testing.T) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: "test-device"},
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))
}

func TestNexusControlLifecycle(t *testing.T) {
	t.Setenv("NEXUS_GATEWAY_TOKEN", "gw-secret-test")
	t.Setenv("NEXUS_ENABLED", "")

	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	acc := store.RegisterAccount("dev-1", "Pixel", "android")
	// Grant 30 days active entitlement.
	if _, err := store.ExtendAccount(acc.Key, 30, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(store)
	h := srv.Handler()

	// 1. Register CSR -> 200 OK, 24h cert, nexusEnabled=false by default.
	csrPEM := makeTestCSR(t)
	body, _ := json.Marshal(map[string]string{"deviceId": "dev-1", "csrPem": csrPEM})
	req := httptest.NewRequest(http.MethodPost, "/v1/nexus/devices/register", bytes.NewReader(body))
	req.Header.Set("X-Account-Key", acc.Key)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("register status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var regResp struct {
		OK            bool   `json:"ok"`
		NexusEnabled  bool   `json:"nexusEnabled"`
		DeviceCertPEM string `json:"deviceCertPem"`
		CAPEM         string `json:"caPem"`
		AssignedIP    string `json:"assignedIp"`
		CertSHA256    string `json:"certSha256"`
		ExpiresAt     string `json:"expiresAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &regResp); err != nil {
		t.Fatal(err)
	}
	if !regResp.OK || regResp.NexusEnabled || regResp.AssignedIP == "" || regResp.CertSHA256 == "" {
		t.Fatalf("unexpected register response: %+v", regResp)
	}
	// Verify issued cert chains to caPem and has ~24h lifetime.
	caBlk, _ := pem.Decode([]byte(regResp.CAPEM))
	caCert, err := x509.ParseCertificate(caBlk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	devBlk, _ := pem.Decode([]byte(regResp.DeviceCertPEM))
	devCert, err := x509.ParseCertificate(devBlk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	if _, err := devCert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("cert chain verify failed: %v", err)
	}
	if ttl := devCert.NotAfter.Sub(devCert.NotBefore); ttl < 23*time.Hour || ttl > 25*time.Hour {
		t.Fatalf("unexpected cert TTL: %v", ttl)
	}
	if len(devCert.IPAddresses) != 1 || devCert.IPAddresses[0].String() != regResp.AssignedIP {
		t.Fatalf("cert SAN IP %v does not carry assigned IP %s", devCert.IPAddresses, regResp.AssignedIP)
	}
	if regResp.AssignedIP != "198.51.100.2" {
		t.Fatalf("first device should get 198.51.100.2, got %s", regResp.AssignedIP)
	}

	// A second device must get a different address.
	acc2 := store.RegisterAccount("dev-2", "Other", "android")
	if _, err := store.ExtendAccount(acc2.Key, 30, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	body2, _ := json.Marshal(map[string]string{"deviceId": "dev-2", "csrPem": makeTestCSR(t)})
	req2b := httptest.NewRequest(http.MethodPost, "/v1/nexus/devices/register", bytes.NewReader(body2))
	req2b.Header.Set("X-Account-Key", acc2.Key)
	rec2b := httptest.NewRecorder()
	h.ServeHTTP(rec2b, req2b)
	var reg2 struct {
		AssignedIP string `json:"assignedIp"`
	}
	_ = json.Unmarshal(rec2b.Body.Bytes(), &reg2)
	if reg2.AssignedIP == "" || reg2.AssignedIP == regResp.AssignedIP {
		t.Fatalf("second device collided or empty: %q vs %q", reg2.AssignedIP, regResp.AssignedIP)
	}

	// 2. Renew keeps assignedIp.
	req2 := httptest.NewRequest(http.MethodPost, "/v1/nexus/devices/renew", bytes.NewReader(body))
	req2.Header.Set("X-Account-Key", acc.Key)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("renew status = %d", rec2.Code)
	}
	var renewResp struct {
		AssignedIP string `json:"assignedIp"`
		CertSHA256 string `json:"certSha256"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &renewResp)
	if renewResp.AssignedIP != regResp.AssignedIP {
		t.Fatalf("renew changed IP from %s to %s", regResp.AssignedIP, renewResp.AssignedIP)
	}

	// 3. Revoke device and verify /v1/nexus/revocations returns it.
	revBody, _ := json.Marshal(map[string]string{"deviceId": "dev-1"})
	req3 := httptest.NewRequest(http.MethodPost, "/v1/nexus/devices/revoke", bytes.NewReader(revBody))
	req3.Header.Set("X-Account-Key", acc.Key)
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("revoke status = %d", rec3.Code)
	}

	// Unauthenticated revocation poll must fail.
	req4Unauth := httptest.NewRequest(http.MethodGet, "/v1/nexus/revocations", nil)
	rec4Unauth := httptest.NewRecorder()
	h.ServeHTTP(rec4Unauth, req4Unauth)
	if rec4Unauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without gateway token, got %d", rec4Unauth.Code)
	}

	req4 := httptest.NewRequest(http.MethodGet, "/v1/nexus/revocations", nil)
	req4.Header.Set("X-Gateway-Token", "gw-secret-test")
	rec4 := httptest.NewRecorder()
	h.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("revocations status = %d", rec4.Code)
	}
	var revList struct {
		Revoked []string `json:"revoked_sha256"`
	}
	_ = json.Unmarshal(rec4.Body.Bytes(), &revList)
	if len(revList.Revoked) == 0 {
		t.Fatal("expected revoked fingerprint in /v1/nexus/revocations")
	}

	// 4. Gateway heartbeat surfaces in /v1/nodes.
	hbBody, _ := json.Marshal(map[string]any{
		"gatewayId":      "lon-lab",
		"egressIp":       "178.128.41.48",
		"activeSessions": 1,
		"labOnly":        true,
		"endpoints":      map[string]string{"h3": "178.128.41.48:443", "h2": "178.128.41.48:443"},
	})
	req5 := httptest.NewRequest(http.MethodPost, "/v1/nexus/gateways/heartbeat", bytes.NewReader(hbBody))
	req5.Header.Set("X-Gateway-Token", "gw-secret-test")
	rec5 := httptest.NewRecorder()
	h.ServeHTTP(rec5, req5)
	if rec5.Code != http.StatusOK {
		t.Fatalf("heartbeat status = %d", rec5.Code)
	}

	req6 := httptest.NewRequest(http.MethodGet, "/v1/nodes", nil)
	req6.Header.Set("X-Account-Key", acc.Key)
	rec6 := httptest.NewRecorder()
	h.ServeHTTP(rec6, req6)
	if rec6.Code != http.StatusOK {
		t.Fatalf("nodes status = %d", rec6.Code)
	}
	var nodesResp map[string]any
	_ = json.Unmarshal(rec6.Body.Bytes(), &nodesResp)
	if nodesResp["nexusEnabled"] != false {
		t.Fatalf("expected nexusEnabled=false by default, got %v", nodesResp["nexusEnabled"])
	}
}

func TestNexusRecipesEndpointSigned(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "/v1/nexus/recipes", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("recipes status = %d", rec.Code)
	}
	var resp struct {
		Pack struct {
			PackID    string `json:"packId"`
			Signature string `json:"signature"`
		} `json:"pack"`
		PublicKeyB64 string `json:"publicKeyB64"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Pack.PackID == "" || resp.Pack.Signature == "" || resp.PublicKeyB64 == "" {
		t.Fatalf("missing pack fields: %+v", resp)
	}
}
