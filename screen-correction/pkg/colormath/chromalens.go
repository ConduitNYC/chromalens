// Package colormath implements the exact color vision deficiency (CVD) simulation
// and daltonization algorithms extracted verbatim from the ChromaLens web app
// (assets/index-C2gyOuf7.js, line 354), extended with 5x5 row-vector conversion
// for the Windows Magnification API (MAGCOLOREFFECT) and WCAG/perceptual QA metrics.
package colormath

import (
	"fmt"
	"math"
)

// Profile identifies a color vision deficiency correction profile.
type Profile string

const (
	ProfileProtan Profile = "protan"
	ProfileDeutan Profile = "deutan"
	ProfileTritan Profile = "tritan"
)

// Model identifies the CVD simulation model used to derive the confusion error.
type Model string

const (
	ModelMachado Model = "machado" // Machado et al. 2009 (ChromaLens default)
	ModelVienot  Model = "vienot"  // Vienot et al. 1999
)

// Mat3 is a 3x3 matrix stored in row-major order for column-vector multiplication:
//
//	out.R = m[0]*R + m[1]*G + m[2]*B
//	out.G = m[3]*R + m[4]*G + m[5]*B
//	out.B = m[6]*R + m[7]*G + m[8]*B
type Mat3 [9]float64

// MagColorEffect5x5 mirrors Win32 MAGCOLOREFFECT (`float transform[5][5]`).
// Per Microsoft Learn (GDI+ ColorMatrix / Magnification API), MAGCOLOREFFECT uses
// ROW-VECTOR multiplication: `[R, G, B, A, 1] * M`.
type MagColorEffect5x5 [5][5]float32

// RGB represents a normalized color in [0, 1].
type RGB struct {
	R float64 `json:"r"`
	G float64 `json:"g"`
	B float64 `json:"b"`
}

// Identity3 is the 3x3 identity matrix.
var Identity3 = Mat3{
	1, 0, 0,
	0, 1, 0,
	0, 0, 1,
}

// IdentityMag5x5 returns the 5x5 identity MAGCOLOREFFECT matrix used for
// bypass/off state and guaranteed screen color rollback.
func IdentityMag5x5() MagColorEffect5x5 {
	return MagColorEffect5x5{
		{1, 0, 0, 0, 0},
		{0, 1, 0, 0, 0},
		{0, 0, 1, 0, 0},
		{0, 0, 0, 1, 0},
		{0, 0, 0, 0, 1},
	}
}

// Verbatim Machado 2009 11-step severity lookup tables (0.0 .. 1.0 in 0.1 increments)
// extracted from ChromaLens assets/index-C2gyOuf7.js (`zm`, `_m`, `ib`).
var machadoProtan = [11]Mat3{
	{1, 0, 0, 0, 1, 0, 0, 0, 1},
	{0.856167, 0.182038, -0.038205, 0.029342, 0.955115, 0.015544, -0.00288, -0.001563, 1.004443},
	{0.734766, 0.334872, -0.069637, 0.05184, 0.919198, 0.028963, -0.004928, -0.004209, 1.009137},
	{0.630323, 0.465641, -0.095964, 0.069181, 0.890046, 0.040773, -0.006308, -0.007724, 1.014032},
	{0.539009, 0.579343, -0.118352, 0.082546, 0.866121, 0.051332, -0.007136, -0.011959, 1.019095},
	{0.458064, 0.679578, -0.137642, 0.092785, 0.846313, 0.060902, -0.007494, -0.016807, 1.024301},
	{0.38545, 0.769005, -0.154455, 0.100526, 0.829802, 0.069673, -0.007442, -0.02219, 1.029632},
	{0.319627, 0.849633, -0.169261, 0.106241, 0.815969, 0.07779, -0.007025, -0.028051, 1.035076},
	{0.259411, 0.923008, -0.18242, 0.110296, 0.80434, 0.085364, -0.006276, -0.034346, 1.040622},
	{0.203876, 0.990338, -0.194214, 0.112975, 0.794542, 0.092483, -0.005222, -0.041043, 1.046265},
	{0.152286, 1.052583, -0.204868, 0.114503, 0.786281, 0.099216, -0.003882, -0.048116, 1.051998},
}

var machadoDeutan = [11]Mat3{
	{1, 0, 0, 0, 1, 0, 0, 0, 1},
	{0.866435, 0.177704, -0.044139, 0.049567, 0.939063, 0.01137, -0.003453, 0.007233, 0.99622},
	{0.760729, 0.319078, -0.079807, 0.090568, 0.889315, 0.020117, -0.006027, 0.013325, 0.992702},
	{0.675425, 0.43385, -0.109275, 0.125303, 0.847755, 0.026942, -0.00795, 0.018572, 0.989378},
	{0.605511, 0.52856, -0.134071, 0.155318, 0.812366, 0.032316, -0.009376, 0.023176, 0.9862},
	{0.547494, 0.607765, -0.155259, 0.181692, 0.781742, 0.036566, -0.01041, 0.027275, 0.983136},
	{0.498864, 0.674741, -0.173604, 0.205199, 0.754872, 0.039929, -0.011131, 0.030969, 0.980162},
	{0.457771, 0.731899, -0.18967, 0.226409, 0.731012, 0.042579, -0.011595, 0.034333, 0.977261},
	{0.422823, 0.781057, -0.203881, 0.245752, 0.709602, 0.044646, -0.011843, 0.037423, 0.974421},
	{0.392952, 0.82361, -0.216562, 0.263559, 0.69021, 0.046232, -0.01191, 0.040281, 0.97163},
	{0.367322, 0.860646, -0.227968, 0.280085, 0.672501, 0.047413, -0.01182, 0.04294, 0.968881},
}

var machadoTritan = [11]Mat3{
	{1, 0, 0, 0, 1, 0, 0, 0, 1},
	{0.92667, 0.092514, -0.019184, 0.021191, 0.964503, 0.014306, 0.008437, 0.054813, 0.93675},
	{0.89572, 0.13333, -0.02905, 0.029997, 0.9454, 0.024603, 0.013027, 0.104707, 0.882266},
	{0.905871, 0.127791, -0.033662, 0.026856, 0.941251, 0.031893, 0.01341, 0.148296, 0.838294},
	{0.948035, 0.08949, -0.037526, 0.014364, 0.946792, 0.038844, 0.010853, 0.193991, 0.795156},
	{1.017277, 0.027029, -0.044306, -0.006113, 0.958479, 0.047634, 0.006379, 0.248708, 0.744913},
	{1.104996, -0.046633, -0.058363, -0.032137, 0.971635, 0.060503, 0.001336, 0.317922, 0.680742},
	{1.193214, -0.109812, -0.083402, -0.058496, 0.97941, 0.079086, -0.002346, 0.403492, 0.598854},
	{1.257728, -0.139648, -0.118081, -0.078003, 0.975409, 0.102594, -0.003316, 0.501214, 0.502102},
	{1.278864, -0.125333, -0.153531, -0.084748, 0.957674, 0.127074, -0.000989, 0.601151, 0.399838},
	{1.255528, -0.076749, -0.178779, -0.078411, 0.930809, 0.147602, 0.004733, 0.691367, 0.3039},
}

// Verbatim Vienot 1999 matrices extracted from ChromaLens (`Om`, `Dm`, `sb`).
var (
	vienotProtan = Mat3{0.11238, 0.88762, 0, 0.11238, 0.88762, 0, 0.00401, -0.00401, 1}
	vienotDeutan = Mat3{0.29275, 0.70725, 0, 0.29275, 0.70725, 0, -0.02234, 0.02234, 1}
	vienotTritan = Mat3{1, 0.14461, -0.14461, 0, 0.85924, 0.14076, 0, 0.85924, 0.14076}
)

// Verbatim ChromaLens daltonization error-shift matrices (`Um`).
var (
	daltonizeRG     = Mat3{0, 0, 0, 0.7, 1, 0, 0.7, 0, 1}
	daltonizeTritan = Mat3{1, 0, 0.7, 0, 1, 0.7, 0, 0, 0}
)

// ValidProfile reports whether p is one of protan, deutan, or tritan.
func ValidProfile(p Profile) bool {
	return p == ProfileProtan || p == ProfileDeutan || p == ProfileTritan
}

// ValidModel reports whether m is machado or vienot.
func ValidModel(m Model) bool {
	return m == ModelMachado || m == ModelVienot
}

// Clamp01 clamps v to [0, 1].
func Clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// SrgbToLinear matches ChromaLens `Ad` / GLSL `srgbToLinear`.
func SrgbToLinear(c float64) float64 {
	c = Clamp01(c)
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// LinearToSrgb matches ChromaLens `xd` / GLSL `linearToSrgb`.
func LinearToSrgb(c float64) float64 {
	c = Clamp01(c)
	if c <= 0.0031308 {
		return c * 12.92
	}
	return 1.055*math.Pow(c, 1.0/2.4) - 0.055
}

// LerpMat3 linearly interpolates between two 3x3 matrices.
func LerpMat3(a, b Mat3, t float64) Mat3 {
	t = Clamp01(t)
	var out Mat3
	for i := 0; i < 9; i++ {
		out[i] = a[i] + (b[i]-a[i])*t
	}
	return out
}

// MulMat3 computes A * B for 3x3 row-major matrices.
func MulMat3(a, b Mat3) Mat3 {
	var out Mat3
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			out[3*r+c] = a[3*r+0]*b[0*3+c] + a[3*r+1]*b[1*3+c] + a[3*r+2]*b[2*3+c]
		}
	}
	return out
}

// MulVec3 computes M * v (column-vector convention matching ChromaLens `di`).
func MulVec3(m Mat3, v RGB) RGB {
	return RGB{
		R: m[0]*v.R + m[1]*v.G + m[2]*v.B,
		G: m[3]*v.R + m[4]*v.G + m[5]*v.B,
		B: m[6]*v.R + m[7]*v.G + m[8]*v.B,
	}
}

func interpMachado(table [11]Mat3, severity float64) Mat3 {
	s := Clamp01(severity) * 10.0
	lo := int(math.Floor(s))
	hi := int(math.Ceil(s))
	if lo < 0 {
		lo = 0
	}
	if hi > 10 {
		hi = 10
	}
	if lo == hi {
		return table[lo]
	}
	return LerpMat3(table[lo], table[hi], s-float64(lo))
}

// SimulationMatrix returns the exact ChromaLens 3x3 CVD simulation matrix
// for the given profile, model, and severity in [0, 1].
func SimulationMatrix(profile Profile, model Model, severity float64) (Mat3, error) {
	if !ValidProfile(profile) {
		return Identity3, fmt.Errorf("unsupported profile %q", profile)
	}
	if !ValidModel(model) {
		return Identity3, fmt.Errorf("unsupported model %q", model)
	}
	sev := Clamp01(severity)
	if sev <= 5e-4 {
		return Identity3, nil
	}

	if model == ModelVienot {
		switch profile {
		case ProfileProtan:
			return LerpMat3(Identity3, vienotProtan, sev), nil
		case ProfileDeutan:
			return LerpMat3(Identity3, vienotDeutan, sev), nil
		case ProfileTritan:
			return LerpMat3(Identity3, vienotTritan, sev), nil
		}
	}

	switch profile {
	case ProfileProtan:
		return interpMachado(machadoProtan, sev), nil
	case ProfileDeutan:
		return interpMachado(machadoDeutan, sev), nil
	case ProfileTritan:
		return interpMachado(machadoTritan, sev), nil
	default:
		return Identity3, fmt.Errorf("unsupported profile %q", profile)
	}
}

// DaltonizeShiftMatrix returns ChromaLens's exact error-shift matrix `Um`.
func DaltonizeShiftMatrix(profile Profile) Mat3 {
	if profile == ProfileTritan {
		return daltonizeTritan
	}
	return daltonizeRG
}

// DaltonizeMatrix3x3 computes ChromaLens's exact closed-form 3x3 daltonization matrix:
//
//	D = I + intensity * M_dalt * (I - M_sim)
//
// Because every row of Machado 2009 and Vienot 1999 sums to 1.0, (I - M_sim) maps
// every neutral gray (g, g, g) to (0, 0, 0), so D strictly preserves white point,
// black point, and all neutral grayscale text contrast.
func DaltonizeMatrix3x3(profile Profile, model Model, severity, intensity float64) (Mat3, error) {
	sim, err := SimulationMatrix(profile, model, severity)
	if err != nil {
		return Identity3, err
	}
	strength := Clamp01(intensity)
	if strength <= 5e-4 {
		return Identity3, nil
	}

	var errMat Mat3
	for i := 0; i < 9; i++ {
		errMat[i] = Identity3[i] - sim[i]
	}
	shift := MulMat3(DaltonizeShiftMatrix(profile), errMat)

	var out Mat3
	for i := 0; i < 9; i++ {
		out[i] = Identity3[i] + strength*shift[i]
	}
	return out, nil
}

// ToMagColorEffect5x5 converts a column-vector 3x3 matrix D into a Windows
// MAGCOLOREFFECT 5x5 matrix using GDI+ ROW-VECTOR convention ([R,G,B,A,1] * M).
//
// Because MAGCOLOREFFECT uses row vectors, the upper-left 3x3 block is the
// TRANSPOSE of D: transform[r][c] = float32(D[c*3 + r]).
func ToMagColorEffect5x5(d Mat3) MagColorEffect5x5 {
	m := IdentityMag5x5()
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			m[r][c] = float32(d[c*3+r])
		}
	}
	return m
}

// ApplyMagColorEffect simulates the exact Windows DWM MAGCOLOREFFECT row-vector
// multiplication `[R, G, B, 1, 1] * M` in sRGB space with [0, 1] channel clamping.
func ApplyMagColorEffect(m MagColorEffect5x5, c RGB) RGB {
	r := float64(m[0][0])*c.R + float64(m[1][0])*c.G + float64(m[2][0])*c.B + float64(m[4][0])
	g := float64(m[0][1])*c.R + float64(m[1][1])*c.G + float64(m[2][1])*c.B + float64(m[4][1])
	b := float64(m[0][2])*c.R + float64(m[1][2])*c.G + float64(m[2][2])*c.B + float64(m[4][2])
	return RGB{
		R: Clamp01(r),
		G: Clamp01(g),
		B: Clamp01(b),
	}
}

// ApplyMatrixLinear applies a 3x3 matrix in linear RGB space (matching ChromaLens's
// WebGL2 / Canvas2D pipeline: sRGB -> linear -> clamp(M*lin, 0, 1) -> sRGB).
func ApplyMatrixLinear(m Mat3, srgb RGB) RGB {
	lin := RGB{
		R: SrgbToLinear(srgb.R),
		G: SrgbToLinear(srgb.G),
		B: SrgbToLinear(srgb.B),
	}
	out := MulVec3(m, lin)
	return RGB{
		R: LinearToSrgb(Clamp01(out.R)),
		G: LinearToSrgb(Clamp01(out.G)),
		B: LinearToSrgb(Clamp01(out.B)),
	}
}

// SimulateCVD simulates how an sRGB color appears under the given CVD profile
// using ChromaLens's exact linear-space simulation pipeline.
func SimulateCVD(profile Profile, model Model, severity float64, srgb RGB) (RGB, error) {
	sim, err := SimulationMatrix(profile, model, severity)
	if err != nil {
		return srgb, err
	}
	return ApplyMatrixLinear(sim, srgb), nil
}

// RelativeLuminance computes WCAG 2.1 relative luminance in [0, 1].
func RelativeLuminance(c RGB) float64 {
	return 0.2126*SrgbToLinear(c.R) + 0.7152*SrgbToLinear(c.G) + 0.0722*SrgbToLinear(c.B)
}

// ContrastRatio computes WCAG 2.1 contrast ratio in [1, 21].
func ContrastRatio(a, b RGB) float64 {
	la := RelativeLuminance(a)
	lb := RelativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// RedmeanDistance computes the exact redmean perceptual color distance (`ab` in ChromaLens)
// on [0..255] sRGB coordinates.
func RedmeanDistance(a, b RGB) float64 {
	ar, ag, ab := Clamp01(a.R)*255.0, Clamp01(a.G)*255.0, Clamp01(a.B)*255.0
	br, bg, bb := Clamp01(b.R)*255.0, Clamp01(b.G)*255.0, Clamp01(b.B)*255.0
	rMean := (ar + br) / 2.0
	dr := ar - br
	dg := ag - bg
	db := ab - bb
	return math.Sqrt((2.0+rMean/256.0)*dr*dr + 4.0*dg*dg + (2.0+(255.0-rMean)/256.0)*db*db)
}
