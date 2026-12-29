package display

import (
	"errors"
	"math"
	"testing"

	"github.com/ConduitNYC/chromalens/screen-correction/pkg/colormath"
)

type mockSystemBackend struct {
	initCalled     int
	applyCalls     []colormath.MagColorEffect5x5
	resetCalls     int
	shutdownCalls  int
	failOnInit     bool
	failOnApply    bool
	systemWide     bool
}

func (m *mockSystemBackend) Initialize() error {
	m.initCalled++
	if m.failOnInit {
		return errors.New("init boom")
	}
	return nil
}

func (m *mockSystemBackend) ApplyMatrix(effect colormath.MagColorEffect5x5) error {
	if m.failOnApply {
		return errors.New("apply boom")
	}
	m.applyCalls = append(m.applyCalls, effect)
	return nil
}

func (m *mockSystemBackend) ResetToIdentity() error {
	m.resetCalls++
	return nil
}

func (m *mockSystemBackend) Shutdown() error {
	m.shutdownCalls++
	return nil
}

func (m *mockSystemBackend) Capabilities() Capabilities {
	scope := ScopeAppOnly
	if m.systemWide {
		scope = ScopeSystemWide
	}
	return Capabilities{
		Platform:            "windows/amd64",
		BackendName:         "Mock Windows Magnification API",
		Scope:               scope,
		SystemWideSupported: m.systemWide,
	}
}

func TestControllerLifecycleApplyTogglePeekResetRollback(t *testing.T) {
	mock := &mockSystemBackend{systemWide: true}
	ctrl, err := NewController(mock)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if mock.initCalled != 1 {
		t.Fatalf("expected Initialize called once, got %d", mock.initCalled)
	}

	// Default state must be disabled and not applied to system.
	st := ctrl.Status()
	if st.EffectActive || st.AppliedToSystem || st.Config.Enabled {
		t.Fatalf("expected disabled default state, got %+v", st)
	}
	if st.MagEffect5x5 != colormath.IdentityMag5x5() {
		t.Fatalf("expected identity matrix when disabled")
	}

	// Apply protan profile enabled at 85% intensity.
	st, err = ctrl.Apply(Config{
		Enabled:   true,
		Profile:   colormath.ProfileProtan,
		Model:     colormath.ModelMachado,
		Severity:  1.0,
		Intensity: 0.85,
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !st.EffectActive || !st.AppliedToSystem {
		t.Fatalf("expected active system-wide effect, got %+v", st)
	}
	if len(mock.applyCalls) != 1 {
		t.Fatalf("expected 1 ApplyMatrix call, got %d", len(mock.applyCalls))
	}

	// Verify transposed row-vector layout was sent to Magnification API.
	expected3x3, _ := colormath.DaltonizeMatrix3x3(colormath.ProfileProtan, colormath.ModelMachado, 1.0, 0.85)
	sent := mock.applyCalls[0]
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			want := float32(expected3x3[c*3+r])
			if math.Abs(float64(sent[r][c]-want)) > 1e-6 {
				t.Fatalf("sent[%d][%d]=%v, want transposed %v", r, c, sent[r][c], want)
			}
		}
	}

	// Hold-to-Peek suspends effect and resets backend to identity while preserving Config.Enabled.
	resetsBefore := mock.resetCalls
	st, err = ctrl.SetPeek(true)
	if err != nil {
		t.Fatalf("SetPeek(true): %v", err)
	}
	if !st.Config.Enabled || !st.PeekSuspended || st.EffectActive || st.AppliedToSystem {
		t.Fatalf("unexpected peek state: %+v", st)
	}
	if mock.resetCalls != resetsBefore+1 {
		t.Fatalf("expected ResetToIdentity on peek suspend")
	}

	// Releasing peek re-applies matrix.
	st, err = ctrl.SetPeek(false)
	if err != nil {
		t.Fatalf("SetPeek(false): %v", err)
	}
	if !st.EffectActive || len(mock.applyCalls) != 2 {
		t.Fatalf("expected effect re-applied on peek release")
	}

	// Toggle off resets backend to identity.
	st, err = ctrl.Toggle()
	if err != nil {
		t.Fatalf("Toggle: %v", err)
	}
	if st.Config.Enabled || st.EffectActive {
		t.Fatalf("expected disabled after Toggle")
	}

	// Toggle back on, then ResetDefaults must restore defaults and identity.
	if _, err := ctrl.Toggle(); err != nil {
		t.Fatal(err)
	}
	st, err = ctrl.ResetDefaults()
	if err != nil {
		t.Fatalf("ResetDefaults: %v", err)
	}
	if st.Config != DefaultConfig() || st.EffectActive || st.MagEffect5x5 != colormath.IdentityMag5x5() {
		t.Fatalf("ResetDefaults did not restore defaults: %+v", st)
	}

	// Enable again and verify explicit Rollback disables and resets identity.
	if _, err := ctrl.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	st, err = ctrl.Rollback()
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if st.Config.Enabled || st.EffectActive {
		t.Fatalf("Rollback failed to disable effect")
	}

	// Close must reset identity and shut down once (idempotent on second call).
	if err := ctrl.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := ctrl.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if mock.shutdownCalls != 1 {
		t.Fatalf("expected 1 Shutdown call, got %d", mock.shutdownCalls)
	}
	if _, err := ctrl.Toggle(); err == nil {
		t.Fatalf("expected error after Close")
	}
}

func TestAppOnlyBackendNeverClaimsSystemWide(t *testing.T) {
	b := NewPlatformBackend()
	ctrl, err := NewController(b)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()

	st, err := ctrl.SetEnabled(true)
	if err != nil {
		t.Fatal(err)
	}
	if !st.EffectActive {
		t.Fatalf("expected EffectActive=true in preview mode")
	}
	if st.Capabilities.Scope == ScopeAppOnly && st.AppliedToSystem {
		t.Fatalf("app-only backend must NEVER report AppliedToSystem=true")
	}
}
