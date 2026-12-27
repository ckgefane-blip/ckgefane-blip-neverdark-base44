package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The page the backend serves and the page shipped in the deploy bundle must be
// the same bytes. Run deploy/sync-landing.sh after editing backend/landing.html.
func TestLandingPageInSync(t *testing.T) {
	shipped, err := os.ReadFile("../deploy/landing.html")
	if err != nil {
		t.Fatalf("read deploy/landing.html: %v", err)
	}
	if string(shipped) != landingPageHTML {
		t.Fatal("deploy/landing.html is out of date: run deploy/sync-landing.sh")
	}
}

// The page carries no price and no billing period of its own: both come from
// GET /v1/public/catalog, and orders go through the existing PayService routes.
func TestLandingPageUsesBackendCatalogue(t *testing.T) {
	for _, banned := range []string{"149.99", "359.99", "524.99", "899.99", "6 months", "dur_6m", "Telegram Stars"} {
		if strings.Contains(landingPageHTML, banned) {
			t.Fatalf("landing page hardcodes %q", banned)
		}
	}
	for _, want := range []string{"/v1/public/catalog", "/v2/orders", "/v2/orders/", "/apk-meta", "X-Account-Key", "pricing"} {
		if !strings.Contains(landingPageHTML, want) {
			t.Fatalf("landing page does not use %q", want)
		}
	}
}

// The served page is the embedded source, not a build artefact.
func TestLandingPageServedFromEmbed(t *testing.T) {
	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.handleLandingPage(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `id="plansGrid"`) || !strings.Contains(body, `id="checkout"`) {
		t.Fatal("served page is missing the catalogue-driven pricing or checkout sheet")
	}
	if !strings.Contains(body, "/v1/public/catalog") {
		t.Fatal("served page does not read the public catalogue")
	}
}
