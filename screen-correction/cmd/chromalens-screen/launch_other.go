//go:build !windows

package main

import "github.com/ConduitNYC/chromalens/screen-correction/pkg/display"

func launchUI(_ string) {}

func registerPlatformShutdownHook(_ *display.Controller) {}
