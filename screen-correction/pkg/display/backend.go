// Package display manages screen color correction state, platform display-filter
// backends, conflict detection, and guaranteed rollback to identity.
package display

import (
	"errors"
	"fmt"
	"sync"

	"github.com/ConduitNYC/chromalens/screen-correction/pkg/colormath"
)

// Scope explicitly distinguishes genuine system-wide OS display filtering from
// app-only preview filtering.
type Scope string

const (
	ScopeSystemWide Scope = "system-wide"
	ScopeAppOnly    Scope = "app-only"
)

// Capabilities describes what the active host platform backend supports.
type Capabilities struct {
	Platform            string   `json:"platform"`
	BackendName         string   `json:"backendName"`
	Scope               Scope    `json:"scope"`
	SystemWideSupported bool     `json:"systemWideSupported"`
	RequiresAdmin       bool     `json:"requiresAdmin"`
	Limitations         []string `json:"limitations"`
	Warnings            []string `json:"warnings"`
}

// Config holds the user-configurable screen correction settings.
type Config struct {
	Enabled   bool              `json:"enabled"`
	Profile   colormath.Profile `json:"profile"`
	Model     colormath.Model   `json:"model"`
	Severity  float64           `json:"severity"`  // 0.0 .. 1.0 (default 1.0)
	Intensity float64           `json:"intensity"` // 0.0 .. 1.0 (default 0.80, matching ChromaLens)
}

// DefaultConfig returns ChromaLens's safe starting defaults (disabled until
// toggled on, Deutan profile, Machado 2009 model, 100% severity, 80% intensity).
func DefaultConfig() Config {
	return Config{
		Enabled:   false,
		Profile:   colormath.ProfileDeutan,
		Model:     colormath.ModelMachado,
		Severity:  1.0,
		Intensity: 0.80,
	}
}

// Validate checks that cfg has valid profile/model values and clamps numeric bounds.
func (c *Config) Validate() error {
	if !colormath.ValidProfile(c.Profile) {
		return fmt.Errorf("invalid profile %q (must be protan, deutan, or tritan)", c.Profile)
	}
	if !colormath.ValidModel(c.Model) {
		return fmt.Errorf("invalid model %q (must be machado or vienot)", c.Model)
	}
	c.Severity = colormath.Clamp01(c.Severity)
	c.Intensity = colormath.Clamp01(c.Intensity)
	return nil
}

// Status is the full runtime snapshot exposed to the UI, CLI, and QA tools.
type Status struct {
	Config          Config                    `json:"config"`
	PeekSuspended   bool                      `json:"peekSuspended"`
	EffectActive    bool                      `json:"effectActive"`
	AppliedToSystem bool                      `json:"appliedToSystem"`
	Matrix3x3       colormath.Mat3            `json:"matrix3x3"`
	MagEffect5x5    colormath.MagColorEffect5x5 `json:"magEffect5x5"`
	Capabilities    Capabilities              `json:"capabilities"`
}

// Backend is implemented per OS (Windows Magnification API vs non-Windows preview).
type Backend interface {
	Initialize() error
	ApplyMatrix(effect colormath.MagColorEffect5x5) error
	ResetToIdentity() error
	Shutdown() error
	Capabilities() Capabilities
}

// Controller coordinates configuration, matrix calculation, peek bypass, and
// guaranteed rollback on reset/shutdown.
type Controller struct {
	mu            sync.Mutex
	backend       Backend
	cfg           Config
	peekSuspended bool
	initialized   bool
	closed        bool
}

// NewController initializes the provided display backend with safe defaults
// (filter OFF, identity matrix).
func NewController(backend Backend) (*Controller, error) {
	if backend == nil {
		return nil, errors.New("display backend must not be nil")
	}
	if err := backend.Initialize(); err != nil {
		return nil, fmt.Errorf("initialize display backend: %w", err)
	}
	return &Controller{
		backend:     backend,
		cfg:         DefaultConfig(),
		initialized: true,
	}, nil
}

// Apply updates the configuration and synchronizes the display backend.
func (c *Controller) Apply(cfg Config) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Status{}, errors.New("controller is closed")
	}
	if err := cfg.Validate(); err != nil {
		return Status{}, err
	}
	c.cfg = cfg
	c.peekSuspended = false
	if err := c.syncLocked(); err != nil {
		return c.statusLocked(), err
	}
	return c.statusLocked(), nil
}

// Toggle flips the filter on/off while preserving profile and intensity settings.
func (c *Controller) Toggle() (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Status{}, errors.New("controller is closed")
	}
	c.cfg.Enabled = !c.cfg.Enabled
	c.peekSuspended = false
	if err := c.syncLocked(); err != nil {
		return c.statusLocked(), err
	}
	return c.statusLocked(), nil
}

// SetEnabled explicitly enables or disables the active filter.
func (c *Controller) SetEnabled(enabled bool) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Status{}, errors.New("controller is closed")
	}
	c.cfg.Enabled = enabled
	c.peekSuspended = false
	if err := c.syncLocked(); err != nil {
		return c.statusLocked(), err
	}
	return c.statusLocked(), nil
}

// SetPeek temporarily suspends the active filter ("Hold to Peek" comparison)
// without changing the saved enabled setting.
func (c *Controller) SetPeek(suspended bool) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Status{}, errors.New("controller is closed")
	}
	c.peekSuspended = suspended
	if err := c.syncLocked(); err != nil {
		return c.statusLocked(), err
	}
	return c.statusLocked(), nil
}

// ResetDefaults restores DefaultConfig() (disabled, deutan, machado, 100% severity,
// 80% intensity) and rolls the display backend back to the identity matrix.
func (c *Controller) ResetDefaults() (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Status{}, errors.New("controller is closed")
	}
	c.cfg = DefaultConfig()
	c.peekSuspended = false
	if err := c.backend.ResetToIdentity(); err != nil {
		return c.statusLocked(), err
	}
	return c.statusLocked(), nil
}

// Rollback immediately disables correction and resets the display backend to identity.
func (c *Controller) Rollback() (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Status{}, errors.New("controller is closed")
	}
	c.cfg.Enabled = false
	c.peekSuspended = false
	if err := c.backend.ResetToIdentity(); err != nil {
		return c.statusLocked(), err
	}
	return c.statusLocked(), nil
}

// Status returns the current controller and backend status.
func (c *Controller) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusLocked()
}

// Close guarantees rollback to identity and shuts down the backend. Safe to call repeatedly.
func (c *Controller) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	c.cfg.Enabled = false
	c.peekSuspended = false

	var firstErr error
	if err := c.backend.ResetToIdentity(); err != nil {
		firstErr = err
	}
	if err := c.backend.Shutdown(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func (c *Controller) syncLocked() error {
	if !c.cfg.Enabled || c.peekSuspended || c.cfg.Intensity <= 5e-4 || c.cfg.Severity <= 5e-4 {
		return c.backend.ResetToIdentity()
	}
	d, err := colormath.DaltonizeMatrix3x3(c.cfg.Profile, c.cfg.Model, c.cfg.Severity, c.cfg.Intensity)
	if err != nil {
		return err
	}
	return c.backend.ApplyMatrix(colormath.ToMagColorEffect5x5(d))
}

func (c *Controller) statusLocked() Status {
	caps := c.backend.Capabilities()
	active := c.cfg.Enabled && !c.peekSuspended && c.cfg.Intensity > 5e-4 && c.cfg.Severity > 5e-4

	mat := colormath.Identity3
	if d, err := colormath.DaltonizeMatrix3x3(c.cfg.Profile, c.cfg.Model, c.cfg.Severity, c.cfg.Intensity); err == nil {
		mat = d
	}

	effectiveMat := colormath.Identity3
	if active {
		effectiveMat = mat
	}

	return Status{
		Config:          c.cfg,
		PeekSuspended:   c.peekSuspended,
		EffectActive:    active,
		AppliedToSystem: active && caps.SystemWideSupported,
		Matrix3x3:       mat,
		MagEffect5x5:    colormath.ToMagColorEffect5x5(effectiveMat),
		Capabilities:    caps,
	}
}
