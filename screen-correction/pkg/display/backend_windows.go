//go:build windows

package display

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/ConduitNYC/chromalens/screen-correction/pkg/colormath"
)

const (
	hkeyCurrentUser = 0x80000001
	keyQueryValue   = 0x0001
	regDword        = 4
)

type magReq struct {
	fn   func() error
	done chan error
}

// WindowsMagnificationBackend implements genuine system-wide Windows display
// color correction using the official Win32 Magnification API (Magnification.dll).
// All Magnification.dll calls are serialized onto a single runtime.LockOSThread()
// worker goroutine to preserve Win32 thread affinity across HTTP/CLI callers.
type WindowsMagnificationBackend struct {
	magDLL            *syscall.LazyDLL
	procMagInit       *syscall.LazyProc
	procMagUninit     *syscall.LazyProc
	procMagSetEffect  *syscall.LazyProc
	procMagGetEffect  *syscall.LazyProc
	reqCh             chan magReq
	initialized       bool
	builtInFilterWarn bool
}

// NewPlatformBackend creates the native Windows Magnification API backend.
func NewPlatformBackend() Backend {
	mag := syscall.NewLazyDLL("Magnification.dll")
	return &WindowsMagnificationBackend{
		magDLL:           mag,
		procMagInit:      mag.NewProc("MagInitialize"),
		procMagUninit:    mag.NewProc("MagUninitialize"),
		procMagSetEffect: mag.NewProc("MagSetFullscreenColorEffect"),
		procMagGetEffect: mag.NewProc("MagGetFullscreenColorEffect"),
	}
}

func (b *WindowsMagnificationBackend) startWorker() {
	b.reqCh = make(chan magReq)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		for req := range b.reqCh {
			req.done <- req.fn()
		}
	}()
}

func (b *WindowsMagnificationBackend) doOnThread(fn func() error) error {
	if b.reqCh == nil {
		return errors.New("Magnification API worker is not running")
	}
	done := make(chan error, 1)
	b.reqCh <- magReq{fn: fn, done: done}
	return <-done
}

// isRunningUnderWOW64 checks whether a 32-bit process is running on 64-bit Windows.
// Microsoft explicitly documents that Magnification.dll is unsupported under WOW64.
func isRunningUnderWOW64() bool {
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		return false
	}
	k32 := syscall.NewLazyDLL("kernel32.dll")
	getCurrentProcess := k32.NewProc("GetCurrentProcess")
	isWow64 := k32.NewProc("IsWow64Process")
	if err := isWow64.Find(); err != nil {
		return false
	}
	handle, _, _ := getCurrentProcess.Call()
	var wow64 int32
	r1, _, _ := isWow64.Call(handle, uintptr(unsafe.Pointer(&wow64)))
	return r1 != 0 && wow64 != 0
}

// isWindowsBuiltInColorFilterActive inspects HKCU\Software\Microsoft\ColorFiltering\Active.
func isWindowsBuiltInColorFilterActive() bool {
	advapi := syscall.NewLazyDLL("advapi32.dll")
	regOpen := advapi.NewProc("RegOpenKeyExW")
	regQuery := advapi.NewProc("RegQueryValueExW")
	regClose := advapi.NewProc("RegCloseKey")

	subkey, err := syscall.UTF16PtrFromString(`Software\Microsoft\ColorFiltering`)
	if err != nil {
		return false
	}
	valName, err := syscall.UTF16PtrFromString("Active")
	if err != nil {
		return false
	}

	var hKey uintptr
	r1, _, _ := regOpen.Call(
		uintptr(hkeyCurrentUser),
		uintptr(unsafe.Pointer(subkey)),
		0,
		uintptr(keyQueryValue),
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 {
		return false
	}
	defer regClose.Call(hKey)

	var valType uint32
	var valData uint32
	dataLen := uint32(unsafe.Sizeof(valData))
	r2, _, _ := regQuery.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		uintptr(unsafe.Pointer(&valType)),
		uintptr(unsafe.Pointer(&valData)),
		uintptr(unsafe.Pointer(&dataLen)),
	)
	return r2 == 0 && valType == regDword && valData != 0
}

func (b *WindowsMagnificationBackend) Initialize() error {
	if isRunningUnderWOW64() {
		return errors.New("Windows Magnification API is not supported under 32-bit WOW64; use a native 64-bit (amd64/arm64) build")
	}
	if err := b.magDLL.Load(); err != nil {
		return fmt.Errorf("failed to load Magnification.dll: %w", err)
	}
	b.startWorker()

	err := b.doOnThread(func() error {
		r1, _, callErr := b.procMagInit.Call()
		if r1 == 0 {
			return fmt.Errorf("MagInitialize failed: %w", callErr)
		}
		id := colormath.IdentityMag5x5()
		r2, _, setErr := b.procMagSetEffect.Call(uintptr(unsafe.Pointer(&id)))
		if r2 == 0 {
			_, _, _ = b.procMagUninit.Call()
			return fmt.Errorf("failed to reset screen color effect to identity: %w", setErr)
		}
		b.initialized = true
		b.builtInFilterWarn = isWindowsBuiltInColorFilterActive()
		return nil
	})
	if err != nil {
		close(b.reqCh)
		b.reqCh = nil
		return err
	}
	return nil
}

func (b *WindowsMagnificationBackend) ApplyMatrix(effect colormath.MagColorEffect5x5) error {
	if !b.initialized {
		return errors.New("Magnification API is not initialized")
	}
	return b.doOnThread(func() error {
		b.builtInFilterWarn = isWindowsBuiltInColorFilterActive()
		r1, _, callErr := b.procMagSetEffect.Call(uintptr(unsafe.Pointer(&effect)))
		if r1 == 0 {
			return fmt.Errorf("MagSetFullscreenColorEffect failed: %w", callErr)
		}
		return nil
	})
}

func (b *WindowsMagnificationBackend) ResetToIdentity() error {
	if !b.initialized {
		return nil
	}
	return b.doOnThread(func() error {
		id := colormath.IdentityMag5x5()
		r1, _, callErr := b.procMagSetEffect.Call(uintptr(unsafe.Pointer(&id)))
		if r1 == 0 {
			return fmt.Errorf("failed to reset screen color effect to identity: %w", callErr)
		}
		return nil
	})
}

func (b *WindowsMagnificationBackend) Shutdown() error {
	if !b.initialized {
		return nil
	}
	err := b.doOnThread(func() error {
		id := colormath.IdentityMag5x5()
		_, _, _ = b.procMagSetEffect.Call(uintptr(unsafe.Pointer(&id)))
		r1, _, callErr := b.procMagUninit.Call()
		b.initialized = false
		if r1 == 0 {
			return fmt.Errorf("MagUninitialize failed: %w", callErr)
		}
		return nil
	})
	if b.reqCh != nil {
		close(b.reqCh)
		b.reqCh = nil
	}
	return err
}

func (b *WindowsMagnificationBackend) Capabilities() Capabilities {
	warnings := []string{}
	if b.builtInFilterWarn || isWindowsBuiltInColorFilterActive() {
		warnings = append(warnings,
			"Windows built-in Color Filters appears to be enabled (Settings > Accessibility > Color filters). Turn it off to prevent conflicts because both use the DWM color-matrix path.")
	}
	return Capabilities{
		Platform:            "windows/" + runtime.GOARCH,
		BackendName:         "Windows Magnification API (Magnification.dll / MagSetFullscreenColorEffect)",
		Scope:               ScopeSystemWide,
		SystemWideSupported: true,
		RequiresAdmin:       false,
		Limitations: []string{
			"Requires a native 64-bit process on 64-bit Windows (no WOW64).",
			"Applies globally across all monitors in DWM SDR space (no per-monitor matrix; HDR mode may clip highlights).",
			"Legacy Fullscreen Exclusive DirectX/Vulkan games, hardware-protected DRM video overlays, and Secure Desktop (UAC/Lock Screen) bypass DWM composition.",
			"Conflicts with Windows built-in Color Filters (last writer wins); composes independently with Night Light.",
			"Filter automatically resets to normal colors when turned off, reset, or when ChromaLens exits.",
		},
		Warnings: warnings,
	}
}
