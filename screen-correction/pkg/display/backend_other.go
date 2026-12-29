//go:build !windows

package display

import (
	"fmt"
	"runtime"

	"github.com/ConduitNYC/chromalens/screen-correction/pkg/colormath"
)

// PreviewOnlyBackend is used on non-Windows platforms (Linux, macOS) where this
// binary provides an honest app-only live preview & accessibility QA workbench
// rather than claiming system-wide OS display filtering.
type PreviewOnlyBackend struct {
	initialized bool
	lastMatrix  colormath.MagColorEffect5x5
}

// NewPlatformBackend returns the honest app-only preview backend on non-Windows hosts.
func NewPlatformBackend() Backend {
	return &PreviewOnlyBackend{
		lastMatrix: colormath.IdentityMag5x5(),
	}
}

func (b *PreviewOnlyBackend) Initialize() error {
	b.initialized = true
	b.lastMatrix = colormath.IdentityMag5x5()
	return nil
}

func (b *PreviewOnlyBackend) ApplyMatrix(effect colormath.MagColorEffect5x5) error {
	if !b.initialized {
		return fmt.Errorf("preview backend not initialized")
	}
	b.lastMatrix = effect
	return nil
}

func (b *PreviewOnlyBackend) ResetToIdentity() error {
	b.lastMatrix = colormath.IdentityMag5x5()
	return nil
}

func (b *PreviewOnlyBackend) Shutdown() error {
	b.lastMatrix = colormath.IdentityMag5x5()
	b.initialized = false
	return nil
}

func (b *PreviewOnlyBackend) Capabilities() Capabilities {
	return Capabilities{
		Platform:            runtime.GOOS + "/" + runtime.GOARCH,
		BackendName:         "App-Only Preview Backend (Non-Windows Host)",
		Scope:               ScopeAppOnly,
		SystemWideSupported: false,
		RequiresAdmin:       false,
		Limitations: []string{
			"Running in APP-ONLY PREVIEW MODE on " + runtime.GOOS + ": external OS windows are NOT modified.",
			"Genuine system-wide screen correction without unsupported permissions is supported on Windows 10/11 (64-bit) via Magnification.dll.",
			"Android and iOS restrict third-party apps from installing system-wide color matrices; use app-scoped filters or built-in OS Accessibility Color Correction.",
		},
		Warnings: []string{
			"System-wide display filtering is inactive on " + runtime.GOOS + ". Build and run the Windows amd64/arm64 binary for genuine system-wide DWM filtering.",
		},
	}
}
