# ChromaLens — Device Screen Color Correction

A minimal, zero-dependency prototype that extends ChromaLens beyond camera/web color correction to **device screen color correction** by reusing ChromaLens's exact CVD simulation and daltonization matrices (`assets/index-C2gyOuf7.js`, line 354).

## System-Wide vs. App-Only Distinction

| Runtime Environment | Scope | Mechanism |
|---|---|---|
| **Windows 10/11 (64-bit `amd64` / `arm64`)** | **Genuine System-Wide** | Win32 Magnification API (`Magnification.dll`: `MagInitialize`, `MagSetFullscreenColorEffect`, `MagUninitialize`). Transforms all DWM-composited windows across the desktop without Administrator privileges or kernel drivers. |
| **Linux / macOS (Dev & QA Binary)** | **App-Only Preview** | Clearly badged `APP-ONLY PREVIEW` in the UI and API (`systemWideSupported: false`). External OS windows are **not** modified. Used for reproducible verification, color-science testing, and live accessibility QA. |
| **Android (12–16) & iOS (17–26)** | **App-Only (No Unsupported Hacks)** | Third-party Play Store / App Store apps cannot install system-wide display color matrices without root, ADB `WRITE_SECURE_SETTINGS`, or private APIs. See [docs/PLATFORM_RESEARCH.md](docs/PLATFORM_RESEARCH.md) for details. |

## Features
- **Reused ChromaLens Color Math:** Verbatim Machado 2009 11-step lookup tables, Viénot 1999 matrices, and ChromaLens daltonization error-shift matrices (`Um`), preserving neutral grays (`R=G=B`) and monochrome text contrast invariantly.
- **Profiles:** `Protan` (▲), `Deutan` (●), `Tritan` (◆).
- **Adjustable Intensity:** `0%–100%` slider, `±10%` stepper buttons, and quick presets (`25%`, `50%`, `80% Default`, `100%`).
- **Live Preview & QA Workbench:** Real-time Confusing Color Pairs (with Redmean separation gain), Multi-Series Charts (with hatch patterns & dash styles), WCAG 2.1 Text Contrast checker, and Ordinary Desktop App mockups (code diff, status pills, calendar), with an automatic anti-double-filter guard when Windows system-wide filtering is active.
- **Controls Without Color Alone:** Every toggle, profile selector, status badge, warning banner, and chart series pairs explicit text labels with distinct geometric icons, patterns, borders, ARIA roles (`switch`, `radiogroup`, `tablist`), and keyboard shortcuts.
- **Instant Toggle, Hold-to-Peek, Reset & Safe Rollback:**
  - `Esc`: Instant OFF + rollback to 5×5 Identity matrix.
  - `Space` (when not focused on a button/input) or **Hold to Peek**: Temporarily suspend correction to compare unfiltered colors.
  - `R` or **Reset Defaults**: Restores `Deutan`, `Machado 2009`, `80%` intensity, `100%` severity, filter `OFF` (Identity).
  - Process exit, `Ctrl+C`, `SIGTERM`, panic recovery, or Windows Console Close (`SetConsoleCtrlHandler`) all restore Identity and call `MagUninitialize()`.

## Reproducible Build

Requires Go 1.24+ (zero external Go module dependencies):

```bash
cd screen-correction

# Run all unit and HTTP integration tests (with race detector)
make test

# Cross-compile native 64-bit Windows executables (no WOW64!)
make build-windows        # dist/chromalens-screen-windows-amd64.exe
make build-windows-arm64  # dist/chromalens-screen-windows-arm64.exe

# Build Linux preview binary and run automated Accessibility QA
make build-linux
make qa

# Build all targets + SHA256SUMS.txt
make all
```

## Running on Windows (Genuine System-Wide Correction)

```powershell
# Launch the accessible desktop control panel (opens in Edge --app window or default browser)
.\dist\chromalens-screen-windows-amd64.exe

# Or start enabled with a specific profile and intensity
.\dist\chromalens-screen-windows-amd64.exe --profile protan --intensity 0.85 --enable

# Inspect computed ChromaLens 3x3 and transposed Windows 5x5 MAGCOLOREFFECT matrices
.\dist\chromalens-screen-windows-amd64.exe --print-matrix --profile deutan --intensity 0.80
```

## Platform Limitations (Summary)
See [docs/PLATFORM_RESEARCH.md](docs/PLATFORM_RESEARCH.md) for the complete analysis and citations:
- Windows `MagSetFullscreenColorEffect` requires a native 64-bit process (no 32-bit WOW64), operates in DWM SDR space (HDR can clip highlights), applies globally across all monitors, conflicts with Windows built-in Color Filters (detected with a live warning banner), and does not filter legacy Fullscreen Exclusive games, hardware DRM video paths, or Secure Desktop (UAC/Lock Screen).
- Existing ChromaLens static web files (`index.html`, `assets/*`, `sw.js`) are preserved 100% unmodified.
