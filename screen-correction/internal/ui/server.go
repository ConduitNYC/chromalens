// Package ui serves the embedded, accessible ChromaLens Screen Correction control
// panel, live preview workbench, and local JSON API bound strictly to 127.0.0.1.
package ui

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"strings"

	"github.com/ConduitNYC/chromalens/screen-correction/pkg/colormath"
	"github.com/ConduitNYC/chromalens/screen-correction/pkg/display"
)

//go:embed static/*
var staticFiles embed.FS

// QAPairResult reports perceptual distinguishability before and after correction
// for a classic confusing color pair under the active CVD profile.
type QAPairResult struct {
	Name             string        `json:"name"`
	Category         string        `json:"category"`
	ColorA           colormath.RGB `json:"colorA"`
	ColorB           colormath.RGB `json:"colorB"`
	CorrectedA       colormath.RGB `json:"correctedA"`
	CorrectedB       colormath.RGB `json:"correctedB"`
	SimBeforeA       colormath.RGB `json:"simBeforeA"`
	SimBeforeB       colormath.RGB `json:"simBeforeB"`
	SimAfterA        colormath.RGB `json:"simAfterA"`
	SimAfterB        colormath.RGB `json:"simAfterB"`
	DistanceBefore   float64       `json:"distanceBefore"`
	DistanceAfter    float64       `json:"distanceAfter"`
	GainMultiplier   float64       `json:"gainMultiplier"`
	Improved         bool          `json:"improved"`
}

// QAContrastResult reports WCAG 2.1 text contrast before and after applying the
// active screen color matrix.
type QAContrastResult struct {
	Label           string        `json:"label"`
	Theme           string        `json:"theme"`
	Foreground      colormath.RGB `json:"foreground"`
	Background      colormath.RGB `json:"background"`
	CorrectedFg     colormath.RGB `json:"correctedFg"`
	CorrectedBg     colormath.RGB `json:"correctedBg"`
	RatioBefore     float64       `json:"ratioBefore"`
	RatioAfter      float64       `json:"ratioAfter"`
	MeetsAAAfter    bool          `json:"meetsAAAfter"`
	MeetsAAAAfter   bool          `json:"meetsAAAAfter"`
}

// QASummary holds live automated accessibility QA checks for the current settings.
type QASummary struct {
	Pairs       []QAPairResult     `json:"pairs"`
	TextSamples []QAContrastResult `json:"textSamples"`
}

// StatusResponse extends display.Status with the simulation matrix and live QA metrics.
type StatusResponse struct {
	display.Status
	SimMatrix3x3 colormath.Mat3 `json:"simMatrix3x3"`
	QA           QASummary      `json:"qa"`
}

// Server wraps the display controller with an HTTP handler and CSRF session token.
type Server struct {
	ctrl       *display.Controller
	token      string
	indexHTML  []byte
	staticHTTP http.Handler
}

// NewServer creates a Server using the embedded static assets and a random session token.
func NewServer(ctrl *display.Controller) (*Server, error) {
	tokenBytes := make([]byte, 16)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes)

	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	rawIndex, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return nil, err
	}
	injected := strings.Replace(string(rawIndex), "__CHROMALENS_CSRF_TOKEN__", token, 1)

	return &Server{
		ctrl:       ctrl,
		token:      token,
		indexHTML:  []byte(injected),
		staticHTTP: http.FileServer(http.FS(sub)),
	}, nil
}

// Token returns the per-session CSRF token required in X-ChromaLens-Token for POST API calls.
func (s *Server) Token() string {
	return s.token
}

// Handler returns the configured http.Handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleStatic)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/apply", s.requirePostAuth(s.handleApply))
	mux.HandleFunc("/api/toggle", s.requirePostAuth(s.handleToggle))
	mux.HandleFunc("/api/peek", s.requirePostAuth(s.handlePeek))
	mux.HandleFunc("/api/reset", s.requirePostAuth(s.handleReset))
	mux.HandleFunc("/api/rollback", s.requirePostAuth(s.handleRollback))
	return mux
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(s.indexHTML)
		return
	}
	s.staticHTTP.ServeHTTP(w, r)
}

func (s *Server) requirePostAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			if !strings.HasPrefix(origin, "http://127.0.0.1:") && !strings.HasPrefix(origin, "http://localhost:") {
				writeError(w, http.StatusForbidden, "cross-origin requests are forbidden")
				return
			}
		}
		if r.Header.Get("X-ChromaLens-Token") != s.token {
			writeError(w, http.StatusForbidden, "missing or invalid session token")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.buildStatusResponse(s.ctrl.Status()))
}

func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	var cfg display.Config
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload: "+err.Error())
		return
	}
	st, err := s.ctrl.Apply(cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.buildStatusResponse(st))
}

func (s *Server) handleToggle(w http.ResponseWriter, r *http.Request) {
	st, err := s.ctrl.Toggle()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.buildStatusResponse(st))
}

func (s *Server) handlePeek(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Suspended bool `json:"suspended"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload: "+err.Error())
		return
	}
	st, err := s.ctrl.SetPeek(body.Suspended)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.buildStatusResponse(st))
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	st, err := s.ctrl.ResetDefaults()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.buildStatusResponse(st))
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	st, err := s.ctrl.Rollback()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.buildStatusResponse(st))
}

func (s *Server) buildStatusResponse(st display.Status) StatusResponse {
	simMat, err := colormath.SimulationMatrix(st.Config.Profile, st.Config.Model, st.Config.Severity)
	if err != nil {
		simMat = colormath.Identity3
	}
	return StatusResponse{
		Status:       st,
		SimMatrix3x3: simMat,
		QA:           computeQASummary(st),
	}
}

type pairSpec struct {
	Name     string
	Category string
	A        colormath.RGB
	B        colormath.RGB
}

func pairsForProfile(p colormath.Profile) []pairSpec {
	switch p {
	case colormath.ProfileProtan:
		return []pairSpec{
			{"Crimson vs. Dark Brown", "Status / Alert", colormath.RGB{R: 0.80, G: 0.12, B: 0.12}, colormath.RGB{R: 0.45, G: 0.30, B: 0.10}},
			{"Iso-Luminant Red vs. Olive", "Charts", colormath.RGB{R: 0.78, G: 0.22, B: 0.18}, colormath.RGB{R: 0.42, G: 0.44, B: 0.18}},
			{"Chart Error Red vs. OK Green", "Dashboard", colormath.RGB{R: 0.86, G: 0.20, B: 0.18}, colormath.RGB{R: 0.20, G: 0.52, B: 0.20}},
			{"Cobalt Blue vs. Purple", "Links / Tags", colormath.RGB{R: 0.15, G: 0.30, B: 0.85}, colormath.RGB{R: 0.55, G: 0.20, B: 0.75}},
		}
	case colormath.ProfileTritan:
		return []pairSpec{
			{"Blue vs. Teal-Green", "Charts", colormath.RGB{R: 0.12, G: 0.52, B: 0.82}, colormath.RGB{R: 0.12, G: 0.62, B: 0.56}},
			{"Cyan vs. Sky Blue", "Maps / Badges", colormath.RGB{R: 0.15, G: 0.72, B: 0.75}, colormath.RGB{R: 0.25, G: 0.65, B: 0.92}},
			{"Yellow vs. Soft Pink", "Highlights", colormath.RGB{R: 0.94, G: 0.88, B: 0.40}, colormath.RGB{R: 0.94, G: 0.76, B: 0.78}},
			{"Deep Blue vs. Forest Green", "UI Accents", colormath.RGB{R: 0.10, G: 0.32, B: 0.74}, colormath.RGB{R: 0.12, G: 0.48, B: 0.36}},
		}
	default: // Deutan
		return []pairSpec{
			{"Iso-Luminant Red vs. Green", "Status / Diffs", colormath.RGB{R: 0.80, G: 0.36, B: 0.22}, colormath.RGB{R: 0.42, G: 0.58, B: 0.24}},
			{"Chart Error vs. Healthy", "Dashboard", colormath.RGB{R: 0.82, G: 0.24, B: 0.22}, colormath.RGB{R: 0.28, G: 0.62, B: 0.28}},
			{"Traffic Red vs. Traffic Green", "Indicators", colormath.RGB{R: 0.86, G: 0.20, B: 0.18}, colormath.RGB{R: 0.18, G: 0.68, B: 0.30}},
			{"Rose Pink vs. Slate Gray", "Tags / Labels", colormath.RGB{R: 0.89, G: 0.53, B: 0.64}, colormath.RGB{R: 0.66, G: 0.68, B: 0.71}},
		}
	}
}

func computeQASummary(st display.Status) QASummary {
	// Preview QA uses the configured profile's daltonization matrix (even when
	// toggled off, so users can inspect expected gains before enabling), while
	// text contrast reports the exact active MAGCOLOREFFECT preview matrix.
	dMat := st.Matrix3x3
	mag := colormath.ToMagColorEffect5x5(dMat)

	specs := pairsForProfile(st.Config.Profile)
	pairs := make([]QAPairResult, 0, len(specs))
	for _, sp := range specs {
		simBeforeA, _ := colormath.SimulateCVD(st.Config.Profile, st.Config.Model, st.Config.Severity, sp.A)
		simBeforeB, _ := colormath.SimulateCVD(st.Config.Profile, st.Config.Model, st.Config.Severity, sp.B)
		distBefore := colormath.RedmeanDistance(simBeforeA, simBeforeB)

		corrA := colormath.ApplyMagColorEffect(mag, sp.A)
		corrB := colormath.ApplyMagColorEffect(mag, sp.B)
		simAfterA, _ := colormath.SimulateCVD(st.Config.Profile, st.Config.Model, st.Config.Severity, corrA)
		simAfterB, _ := colormath.SimulateCVD(st.Config.Profile, st.Config.Model, st.Config.Severity, corrB)
		distAfter := colormath.RedmeanDistance(simAfterA, simAfterB)

		gain := distAfter / math.Max(distBefore, 1.0)
		pairs = append(pairs, QAPairResult{
			Name:           sp.Name,
			Category:       sp.Category,
			ColorA:         sp.A,
			ColorB:         sp.B,
			CorrectedA:     corrA,
			CorrectedB:     corrB,
			SimBeforeA:     simBeforeA,
			SimBeforeB:     simBeforeB,
			SimAfterA:      simAfterA,
			SimAfterB:      simAfterB,
			DistanceBefore: math.Round(distBefore*10) / 10,
			DistanceAfter:  math.Round(distAfter*10) / 10,
			GainMultiplier: math.Round(gain*100) / 100,
			Improved:       distAfter > distBefore+1.0,
		})
	}

	type textSpec struct {
		Label string
		Theme string
		Fg    colormath.RGB
		Bg    colormath.RGB
	}
	samples := []textSpec{
		{"Body text (Light UI)", "light", colormath.RGB{R: 0.09, G: 0.11, B: 0.14}, colormath.RGB{R: 1.0, G: 1.0, B: 1.0}},
		{"Body text (Dark UI)", "dark", colormath.RGB{R: 0.95, G: 0.96, B: 0.98}, colormath.RGB{R: 0.07, G: 0.08, B: 0.11}},
		{"Error alert text (Light UI)", "light", colormath.RGB{R: 0.72, G: 0.11, B: 0.11}, colormath.RGB{R: 1.0, G: 1.0, B: 1.0}},
		{"Success badge text (Light UI)", "light", colormath.RGB{R: 0.08, G: 0.45, B: 0.18}, colormath.RGB{R: 1.0, G: 1.0, B: 1.0}},
		{"Link text (Light UI)", "light", colormath.RGB{R: 0.04, G: 0.34, B: 0.78}, colormath.RGB{R: 1.0, G: 1.0, B: 1.0}},
		{"Error text (Dark UI)", "dark", colormath.RGB{R: 1.0, G: 0.56, B: 0.56}, colormath.RGB{R: 0.07, G: 0.08, B: 0.11}},
	}
	textResults := make([]QAContrastResult, 0, len(samples))
	for _, ts := range samples {
		before := colormath.ContrastRatio(ts.Fg, ts.Bg)
		cFg := colormath.ApplyMagColorEffect(mag, ts.Fg)
		cBg := colormath.ApplyMagColorEffect(mag, ts.Bg)
		after := colormath.ContrastRatio(cFg, cBg)
		textResults = append(textResults, QAContrastResult{
			Label:         ts.Label,
			Theme:         ts.Theme,
			Foreground:    ts.Fg,
			Background:    ts.Bg,
			CorrectedFg:   cFg,
			CorrectedBg:   cBg,
			RatioBefore:   math.Round(before*100) / 100,
			RatioAfter:    math.Round(after*100) / 100,
			MeetsAAAfter:  after >= 4.5,
			MeetsAAAAfter: after >= 7.0,
		})
	}

	return QASummary{
		Pairs:       pairs,
		TextSamples: textResults,
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
