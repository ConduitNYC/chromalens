package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ConduitNYC/chromalens/screen-correction/pkg/colormath"
	"github.com/ConduitNYC/chromalens/screen-correction/pkg/display"
)

func TestServerEndpointsAndCSRFProtection(t *testing.T) {
	ctrl, err := display.NewController(display.NewPlatformBackend())
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()

	srv, err := NewServer(ctrl)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// 1. Index HTML injects CSRF token.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status=%d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), srv.Token()) {
		t.Fatalf("GET / did not inject CSRF token")
	}

	// 2. GET /api/status succeeds and includes QA summary.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/status status=%d", rec.Code)
	}
	var st StatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if len(st.QA.Pairs) == 0 || len(st.QA.TextSamples) == 0 {
		t.Fatalf("expected non-empty QA pairs and text samples")
	}

	// 3. POST without token is rejected with 403.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/toggle", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /api/toggle without token status=%d, want 403", rec.Code)
	}

	// 4. POST with evil cross-origin header is rejected with 403.
	req := httptest.NewRequest(http.MethodPost, "/api/toggle", nil)
	req.Header.Set("X-ChromaLens-Token", srv.Token())
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST status=%d, want 403", rec.Code)
	}

	// 5. Valid POST /api/apply switches to tritan enabled at 90% intensity.
	payload, _ := json.Marshal(display.Config{
		Enabled:   true,
		Profile:   colormath.ProfileTritan,
		Model:     colormath.ModelMachado,
		Severity:  1.0,
		Intensity: 0.90,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/apply", bytes.NewReader(payload))
	req.Header.Set("X-ChromaLens-Token", srv.Token())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/apply status=%d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.EffectActive || st.Config.Profile != colormath.ProfileTritan {
		t.Fatalf("unexpected apply result: %+v", st.Status)
	}

	// 6. POST /api/peek suspends without changing Config.Enabled.
	req = httptest.NewRequest(http.MethodPost, "/api/peek", strings.NewReader(`{"suspended":true}`))
	req.Header.Set("X-ChromaLens-Token", srv.Token())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/peek status=%d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.PeekSuspended || st.EffectActive {
		t.Fatalf("expected PeekSuspended=true EffectActive=false")
	}

	// 7. POST /api/reset restores defaults and identity matrix.
	req = httptest.NewRequest(http.MethodPost, "/api/reset", nil)
	req.Header.Set("X-ChromaLens-Token", srv.Token())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/reset status=%d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Config != display.DefaultConfig() || st.EffectActive {
		t.Fatalf("expected defaults restored, got %+v", st.Config)
	}
}
