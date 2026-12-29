## ChromaLens — Device Screen Color Correction

### Downloads
- **Windows 10/11 (Intel/AMD 64-bit):** `chromalens-screen-windows-amd64.exe` — **Genuine system-wide** DWM screen color correction via Win32 Magnification API (`Magnification.dll`, no Admin required).
- **Windows 10/11 (ARM64):** `chromalens-screen-windows-arm64.exe` — **Genuine system-wide** screen color correction for Windows on ARM64.
- **Linux (x64 Preview & QA):** `chromalens-screen-linux-amd64` — **App-only** live preview and accessibility QA workbench.
- **Checksums:** `SHA256SUMS.txt`

### Quick Start (Windows)
1. Download the `.exe` matching your Windows architecture and run it (no installer or Administrator privileges needed).
2. Choose **Protan**, **Deutan**, or **Tritan**, adjust **Intensity** (`80%` default preserves WCAG AA ≥ 4.5:1 on tested text samples), and toggle **Turn Filter ON**.
3. Press `Esc` anytime for instant OFF & rollback to normal screen colors; closing or exiting the app automatically restores normal colors.

### Platform Scope Note
- Genuine third-party system-wide color-matrix filtering without unsupported permissions is supported on **Windows 10/11 (64-bit)**.
- **Android** and **iOS** restrict third-party apps from system-wide display color filtering; continue using the ChromaLens web/PWA app or built-in OS Accessibility Color Correction.
