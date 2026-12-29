# Platform Research & ChromaLens Reuse Audit: Device Screen Color Correction

## Executive Summary

Extending ChromaLens from camera/web-based color correction to **device screen color correction** requires understanding each operating system's compositor architecture and security boundaries.

| Platform | Genuine System-Wide 3×3 Matrix (No Root/ADB/Private APIs) | Supported Third-Party Mechanism | Built-in OS Accessibility Filter | Scope Classification |
|---|---|---|---|---|
| **Windows 10/11 (64-bit)** | **YES — Supported** | `Magnification.dll` (`MagSetFullscreenColorEffect`, 5×5 DWM matrix, real-time, no admin) & MHC2 ICC profiles (3×3 CIEXYZ hardware pipeline, HDR/per-monitor) | Fixed presets only (no third-party custom matrix API) | **Genuine System-Wide** |
| **Android (12–16)** | **NO** | App-scoped only (`View.setRenderEffect` + `ColorMatrixColorFilter`, AGSL `RuntimeShader`, CameraX/OpenGL) | Protanomaly / Deuteranomaly / Tritanomaly / Grayscale (+ Intensity slider added in Android 15+) | **App-Only** (without root/ADB `WRITE_SECURE_SETTINGS`) |
| **iOS / iPadOS (17–26)** | **NO** | App-scoped only (SwiftUI `.colorEffect` Metal shaders, Core Image `CIColorMatrix`, Safari Web Extension for web pages) | Protanopia / Deuteranopia / Tritanopia (with Intensity slider) + Color Tint | **App-Only** (strict sandbox) |
| **Linux / Web Preview** | Compositor-dependent (DRM/KMS `CTM` requires privileged display master; Wayland lacks generic third-party global filter API) | App-scoped preview via Canvas2D / WebGL2 / SVG `<feColorMatrix>` | Desktop-environment specific | **App-Only Preview** |

**Selected Prototype Platform:** **Windows 10/11 (native 64-bit x64 / ARM64)** using the official **Windows Magnification API (`Magnification.dll`)**, paired with a cross-platform **App-Only Live Preview & Accessibility QA Workbench** so the exact ChromaLens matrices can be inspected, tested, and verified reproducibly on any machine.

---

## 1. Windows — Genuine System-Wide Correction

### Primary API: Windows Magnification API (`Magnification.dll`)
- **Functions:** `MagInitialize()`, `MagSetFullscreenColorEffect(PMAGCOLOREFFECT)`, `MagGetFullscreenColorEffect(PMAGCOLOREFFECT)`, `MagUninitialize()`.
- **How it works:** Applies a 5×5 `MAGCOLOREFFECT` (`float transform[5][5]`) directly in the Desktop Window Manager (DWM) GPU composition pass across all visible windows without magnifying the screen (zoom remains `1.0`).
- **Row-Vector Matrix Convention (Critical):** `MAGCOLOREFFECT` follows GDI+ `ColorMatrix` **row-vector** multiplication (`[R, G, B, A, 1] × M`), whereas ChromaLens's mathematical 3×3 matrices use **column-vector** multiplication (`D × [R, G, B]^T`). Therefore, the upper-left 3×3 block of `MAGCOLOREFFECT.transform` **must be the transpose of `D`** (`transform[r][c] = D[c][r]`), with `transform[3][3] = 1.0` and `transform[4][4] = 1.0`.
- **Permissions:** Runs in a normal desktop user session with **no Administrator/UAC elevation**, no kernel drivers, and no undocumented hooks.
- **Safe Rollback & Crash Safety:**
  - Applying the 5×5 Identity matrix via `MagSetFullscreenColorEffect` immediately restores unmodified screen colors.
  - Calling `MagUninitialize()`—or terminating the owning process—automatically tears down the magnifier runtime and restores normal screen colors.

### Documented Windows Limitations & Caveats
1. **Native 64-bit Process Required (No WOW64):** Microsoft explicitly documents that the Magnification API is unsupported under WOW64 (a 32-bit process on 64-bit Windows will fail or behave unpredictably). ChromaLens Screen Correction enforces native 64-bit (`amd64` / `arm64`) builds and guards against WOW64 at startup.
2. **DWM SDR Space vs. HDR:** `MagSetFullscreenColorEffect` operates in DWM's SDR composition space (gamma-encoded sRGB). In Windows HDR mode, it can clip or wash out highlights. *(Future Phase 2 enhancement for HDR and per-monitor matrices: Windows Hardware Calibration **MHC2 ICC profiles** via `ColorProfileAddDisplayAssociation`, which program a linear 3×3 CIEXYZ hardware matrix per display.)*
3. **Legacy Fullscreen Exclusive (FSE) Applications:** Legacy DirectX/Vulkan games that bypass DWM to flip directly to display hardware bypass `MagSetFullscreenColorEffect`. Modern Borderless Fullscreen / DXGI Flip Model apps fall back to DWM composition and remain filtered (disabling Independent Flip / Multi-Plane Overlay optimizations while active, adding ~1 frame of composition latency).
4. **Hardware-Protected DRM Content:** PlayReady/Widevine L1 hardware-protected video paths may bypass DWM filtering or blank out depending on GPU driver policies.
5. **Secure Desktop:** UAC elevation prompts, Lock Screen, and `Ctrl+Alt+Del` run on the isolated `Winlogon` desktop and are intentionally unaffected by user-session filters.
6. **Interaction with Windows Built-in Color Filters & Night Light:**
   - **Windows Color Filters** (`Settings > Accessibility > Color filters`, registry `HKCU\Software\Microsoft\ColorFiltering\Active`) shares the same DWM color-matrix path: **last writer wins**. ChromaLens detects active Windows Color Filters and warns the user to avoid conflicts.
   - **Windows Night Light** runs lower in the display driver LUT pipeline and composes independently with `MagSetFullscreenColorEffect`.
7. **Global Virtual Desktop Scope:** Applies uniformly across all connected monitors; `MagSetFullscreenColorEffect` does not offer per-monitor matrices.
8. **Why `SetDeviceGammaRamp` Was Rejected:** `SetDeviceGammaRamp` only supports three independent 1D per-channel LUTs (`R'=f(R)`, `G'=f(G)`, `B'=f(B)`). It is mathematically incapable of cross-channel daltonization (`aR + bG + cB`), and Microsoft officially deprecates its use due to silent heuristic rejections, HDR incompatibility, and blocking calls.

---

## 2. Android — Why System-Wide Third-Party Filtering Is Not Feasible

Verified against AOSP `android-14.0.0_r1`, `android-15.0.0_r1`, and `android-16.0.0_r1`:
- **`Settings.Secure` Daltonizer Keys Are `@hide` & Privileged:** `ACCESSIBILITY_DISPLAY_DALTONIZER_ENABLED`, `ACCESSIBILITY_DISPLAY_DALTONIZER`, and `ACCESSIBILITY_DISPLAY_DALTONIZER_SATURATION_LEVEL` (added in Android 15) require `android.permission.WRITE_SECURE_SETTINGS` (`protectionLevel="signature|privileged|development|role|installer"`), which is strictly unavailable to standard Play Store apps (requiring unsupported ADB/Shizuku or root grants).
- **`ColorDisplayManager` / `SurfaceFlinger` Are System-Only:** `ColorDisplayManager` is `@SystemApi` gated by `CONTROL_DISPLAY_COLOR_TRANSFORMS` (`signature|privileged`). `SurfaceFlinger`'s `Daltonizer.cpp` exposes no public third-party custom matrix hook.
- **Overlays Cannot Daltonize Underlying Pixels:** `TYPE_APPLICATION_OVERLAY` and `TYPE_ACCESSIBILITY_OVERLAY` only composite alpha-blended tint layers on top; they cannot sample and matrix-transform underlying framebuffer pixels.
- **`MediaProjection` Capture Workaround Is Unacceptable:** Re-rendering captured frames over the screen triggers visual recursion/feedback loops, blacks out `FLAG_SECURE` windows (banking, password managers, DRM), requires per-session consent dialogs, drains battery, and breaks touch/latency guarantees.
- **Supported Android Path:** App-scoped correction (`View.setRenderEffect` with `ColorMatrixColorFilter` on API 31+, AGSL `RuntimeShader` on API 33+, CameraX/OpenGL) plus guiding users to **Settings > Accessibility > Color & motion > Color correction** (which natively includes an Intensity slider on Android 15+).

---

## 3. iOS / iPadOS — Why System-Wide Third-Party Filtering Is Not Feasible

Verified against Apple Developer Documentation (iOS 17–26):
- **Strict OS Sandbox:** No public API allows an App Store app to apply a display-level color matrix across other apps or modify **Settings > Accessibility > Display & Text Size > Color Filters**.
- **`UIAccessibility` Is Read-Only:** Exposes inspection flags (`isGrayscaleEnabled`, `isInvertColorsEnabled`, `shouldDifferentiateWithoutColor`) with no setters; `AccessibilitySettings.openSettings(for:)` does not include a Color Filters case.
- **`ReplayKit` Is Output-Only:** Captures screen buffers for recording/streaming only; iOS provides no global overlay or compositor hook to render filtered frames back over the system UI.
- **Supported iOS Path:** In-app GPU correction (SwiftUI `.colorEffect` Metal shaders on iOS 17+, Core Image `CIColorMatrix`, `AVFoundation` camera) and a **Safari Web Extension** for web content, paired with guidance to enable native iOS Color Filters (which support Protanopia, Deuteranopia, Tritanopia, and a continuous Intensity slider).

---

## 4. Existing ChromaLens Repository Audit & Color-Math Reuse

Auditing `/home/antigravity/ConduitNYC/chromalens` (commit `97781a5`) revealed:
- The repository contains a compiled static PWA build (`index.html`, `sw.js`, `manifest.webmanifest`, `assets/index-C2gyOuf7.js`, `assets/index-DoHtzTfH.css`) with no raw source directory or source maps.
- **Preservation Policy:** All 12 existing files in the repository remain **100% untouched** so camera mode, Anti-Glare Polarizer (shader + hardware EV compensation), hybrid Optical/Digital Zoom, 8 procedural scenes, Calibration Wizard, Challenges, Profile QR sharing, and PWA offline caching continue working identically.
- **Reused Exact Color Science (extracted verbatim from `assets/index-C2gyOuf7.js`, line 354):**
  - **Machado 2009** 11-step severity lookup tables (`0.0..1.0` with linear interpolation) for `protan`, `deutan`, and `tritan`.
  - **Viénot 1999** dichromacy matrices for `protan`, `deutan`, and `tritan`.
  - **Brettel 1997** two-plane LMS projection constants (`RGB→LMS`, `LMS→RGB`, anchor pairs).
  - **ChromaLens Daltonization Error-Shift Matrices (`Um`):**
    - Protan & Deutan: `[[0, 0, 0], [0.7, 1, 0], [0.7, 0, 1]]`
    - Tritan: `[[1, 0, 0.7], [0, 1, 0.7], [0, 0, 0]]`
  - **Closed-Form 3×3 Daltonization Matrix:**
    $$D(\text{profile}, \text{severity}, \text{intensity}) = I + \text{intensity} \cdot M_{\text{dalt}} \cdot (I - M_{\text{sim}})$$
  - **Neutral-Gray Invariance:** Every row of ChromaLens's Machado and Viénot matrices sums to `1.000000`, so $(I - M_{\text{sim}}) \cdot (g, g, g)^T = (0, 0, 0)^T$ and $D \cdot (g, g, g)^T = (g, g, g)^T$. Black text, white backgrounds, and grayscale UI chrome remain completely unaltered (zero monochrome contrast loss).
  - **Exact Defaults:** Default daltonization intensity `0.80` (`80%`, matching ChromaLens's `daltonizeStrength: 0.8`), default model `machado`, default profile `deutan`.
