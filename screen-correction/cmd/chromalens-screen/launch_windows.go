//go:build windows

package main

import (
	"os/exec"
	"syscall"

	"github.com/ConduitNYC/chromalens/screen-correction/pkg/display"
)

// launchUI opens the accessible control panel in a standalone Microsoft Edge
// desktop window (--app=URL) when available, falling back to the default browser.
func launchUI(url string) {
	if edgePath, err := exec.LookPath("msedge.exe"); err == nil {
		_ = exec.Command(edgePath, "--app="+url, "--window-size=1140,860").Start()
		return
	}
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// registerPlatformShutdownHook installs a Win32 SetConsoleCtrlHandler so closing
// the console window (CTRL_CLOSE_EVENT) or logging off rolls back the filter.
func registerPlatformShutdownHook(ctrl *display.Controller) {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	setHandler := k32.NewProc("SetConsoleCtrlHandler")
	cb := syscall.NewCallback(func(ctrlType uint32) uintptr {
		_ = ctrl.Close()
		return 0
	})
	_, _, _ = setHandler.Call(cb, 1)
}
