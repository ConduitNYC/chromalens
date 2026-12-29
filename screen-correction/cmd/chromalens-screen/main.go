package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/ConduitNYC/chromalens/screen-correction/internal/ui"
	"github.com/ConduitNYC/chromalens/screen-correction/pkg/colormath"
	"github.com/ConduitNYC/chromalens/screen-correction/pkg/display"
)

const appVersion = "0.1.0-prototype"

func main() {
	var (
		port        = flag.Int("port", 0, "Localhost HTTP port (0 = auto-select ephemeral port)")
		profileFlag = flag.String("profile", string(colormath.ProfileDeutan), "Initial profile: protan, deutan, tritan")
		modelFlag   = flag.String("model", string(colormath.ModelMachado), "Simulation model: machado, vienot")
		intensity   = flag.Float64("intensity", 0.80, "Initial correction intensity (0.0 .. 1.0)")
		severity    = flag.Float64("severity", 1.0, "CVD severity basis (0.0 .. 1.0)")
		enableNow   = flag.Bool("enable", false, "Enable screen correction immediately on startup")
		noBrowser   = flag.Bool("no-browser", false, "Do not automatically open the control panel UI")
		printMatrix = flag.Bool("print-matrix", false, "Print the computed 3x3 and Windows 5x5 MAGCOLOREFFECT matrices as JSON and exit")
		showVersion = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("chromalens-screen %s (%s/%s)\n", appVersion, runtime.GOOS, runtime.GOARCH)
		return
	}

	initCfg := display.Config{
		Enabled:   *enableNow,
		Profile:   colormath.Profile(*profileFlag),
		Model:     colormath.Model(*modelFlag),
		Severity:  *severity,
		Intensity: *intensity,
	}
	if err := initCfg.Validate(); err != nil {
		log.Fatalf("Invalid startup options: %v", err)
	}

	if *printMatrix {
		mat3, err := colormath.DaltonizeMatrix3x3(initCfg.Profile, initCfg.Model, initCfg.Severity, initCfg.Intensity)
		if err != nil {
			log.Fatal(err)
		}
		out := map[string]any{
			"profile":        initCfg.Profile,
			"model":          initCfg.Model,
			"severity":       initCfg.Severity,
			"intensity":      initCfg.Intensity,
			"matrix3x3":      mat3,
			"magColorEffect": colormath.ToMagColorEffect5x5(mat3),
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return
	}

	backend := display.NewPlatformBackend()
	ctrl, err := display.NewController(backend)
	if err != nil {
		log.Fatalf("Failed to initialize display backend: %v", err)
	}
	// Guarantee rollback to identity on every normal or panicked exit path.
	defer func() {
		if r := recover(); r != nil {
			_ = ctrl.Close()
			panic(r)
		}
		if closeErr := ctrl.Close(); closeErr != nil {
			log.Printf("Warning during display rollback/shutdown: %v", closeErr)
		}
	}()

	srv, err := ui.NewServer(ctrl)
	if err != nil {
		_ = ctrl.Close()
		log.Fatalf("Failed to initialize UI server: %v", err)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		_ = ctrl.Close()
		log.Fatalf("Failed to bind %s: %v", addr, err)
	}
	url := fmt.Sprintf("http://%s", ln.Addr().String())

	if _, err := ctrl.Apply(initCfg); err != nil {
		_ = ln.Close()
		_ = ctrl.Close()
		log.Fatalf("Failed to apply initial config: %v", err)
	}

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	caps := ctrl.Status().Capabilities
	fmt.Printf("ChromaLens Screen Correction %s\n", appVersion)
	fmt.Printf("  Platform : %s\n", caps.Platform)
	fmt.Printf("  Backend  : %s\n", caps.BackendName)
	fmt.Printf("  Scope    : %s (system-wide=%v)\n", caps.Scope, caps.SystemWideSupported)
	fmt.Printf("  Control  : %s\n", url)
	fmt.Printf("  Rollback : Press Ctrl+C to safely restore normal screen colors and exit.\n")

	if !*noBrowser {
		launchUI(url)
	}

	errCh := make(chan error, 1)
	go func() {
		if serveErr := httpServer.Serve(ln); serveErr != nil && serveErr != http.ErrServerClosed {
			errCh <- serveErr
		}
	}()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	registerPlatformShutdownHook(ctrl)

	select {
	case sig := <-sigCh:
		fmt.Printf("\nReceived %s — rolling back display filter to identity...\n", sig)
	case serveErr := <-errCh:
		log.Printf("HTTP server error: %v — rolling back display filter...", serveErr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
	_ = ctrl.Close()
	fmt.Println("Display filter restored to normal (identity). Goodbye.")
}
