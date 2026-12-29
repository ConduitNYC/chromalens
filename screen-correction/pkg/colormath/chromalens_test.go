package colormath

import (
	"math"
	"testing"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestMachadoAndVienotRowSumsPreserveNeutralGray(t *testing.T) {
	profiles := []Profile{ProfileProtan, ProfileDeutan, ProfileTritan}
	models := []Model{ModelMachado, ModelVienot}
	severities := []float64{0.0, 0.25, 0.5, 0.65, 0.85, 1.0}
	intensities := []float64{0.0, 0.5, 0.8, 1.0}

	for _, p := range profiles {
		for _, m := range models {
			for _, sev := range severities {
				for _, inten := range intensities {
					d, err := DaltonizeMatrix3x3(p, m, sev, inten)
					if err != nil {
						t.Fatalf("DaltonizeMatrix3x3(%s,%s,%.2f,%.2f): %v", p, m, sev, inten, err)
					}
					for row := 0; row < 3; row++ {
						sum := d[row*3] + d[row*3+1] + d[row*3+2]
						if !almostEqual(sum, 1.0, 1e-4) {
							t.Errorf("%s/%s sev=%.2f int=%.2f row %d sum=%.6f, want 1.0", p, m, sev, inten, row, sum)
						}
					}

					// Verify neutral grays (black, mid-gray, white) are invariant through MAGCOLOREFFECT.
					mag := ToMagColorEffect5x5(d)
					for _, g := range []float64{0.0, 0.25, 0.5, 0.75, 1.0} {
						in := RGB{R: g, G: g, B: g}
						out := ApplyMagColorEffect(mag, in)
						if !almostEqual(out.R, g, 1e-4) || !almostEqual(out.G, g, 1e-4) || !almostEqual(out.B, g, 1e-4) {
							t.Errorf("%s/%s gray %.2f drifted to %+v", p, m, g, out)
						}
					}
				}
			}
		}
	}
}

func TestMagColorEffectTransposeMatchesColumnVectorMultiply(t *testing.T) {
	// Deliberately asymmetric matrix so missing transpose would immediately fail.
	d := Mat3{
		1.0, 0.2, 0.0,
		0.3, 0.8, 0.1,
		0.4, 0.0, 0.7,
	}
	mag := ToMagColorEffect5x5(d)
	in := RGB{R: 0.6, G: 0.3, B: 0.2}

	want := MulVec3(d, in)
	got := ApplyMagColorEffect(mag, in)

	if !almostEqual(got.R, Clamp01(want.R), 1e-5) ||
		!almostEqual(got.G, Clamp01(want.G), 1e-5) ||
		!almostEqual(got.B, Clamp01(want.B), 1e-5) {
		t.Fatalf("row-vector MAGCOLOREFFECT mismatch: got %+v, want %+v", got, want)
	}

	// Verify alpha and affine homogeneous coordinates remain identity.
	if mag[3][3] != 1 || mag[4][4] != 1 {
		t.Fatalf("expected mag[3][3]==1 and mag[4][4]==1, got %v, %v", mag[3][3], mag[4][4])
	}
}

func TestZeroIntensityAndZeroSeverityReturnIdentity(t *testing.T) {
	d0, err := DaltonizeMatrix3x3(ProfileDeutan, ModelMachado, 1.0, 0.0)
	if err != nil {
		t.Fatal(err)
	}
	if d0 != Identity3 {
		t.Fatalf("intensity=0 should yield Identity3, got %v", d0)
	}
	d1, err := DaltonizeMatrix3x3(ProfileProtan, ModelMachado, 0.0, 1.0)
	if err != nil {
		t.Fatal(err)
	}
	if d1 != Identity3 {
		t.Fatalf("severity=0 should yield Identity3, got %v", d1)
	}
}

func TestConfusingColorPairsBecomeMoreDistinguishable(t *testing.T) {
	cases := []struct {
		name    string
		profile Profile
		c1      RGB
		c2      RGB
		minGain float64
	}{
		{"Protan Red vs Dark Brown", ProfileProtan, RGB{0.80, 0.12, 0.12}, RGB{0.45, 0.30, 0.10}, 5.0},
		{"Protan Iso Red vs Olive", ProfileProtan, RGB{0.78, 0.22, 0.18}, RGB{0.42, 0.44, 0.18}, 2.5},
		{"Deutan Iso Red vs Green", ProfileDeutan, RGB{0.80, 0.36, 0.22}, RGB{0.42, 0.58, 0.24}, 3.0},
		{"Deutan Chart Error vs OK", ProfileDeutan, RGB{0.82, 0.24, 0.22}, RGB{0.28, 0.62, 0.28}, 2.0},
		{"Tritan Blue vs Teal-Green", ProfileTritan, RGB{0.12, 0.52, 0.82}, RGB{0.12, 0.62, 0.56}, 3.0},
		{"Tritan Cyan vs Sky Blue", ProfileTritan, RGB{0.15, 0.72, 0.75}, RGB{0.25, 0.65, 0.92}, 4.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := DaltonizeMatrix3x3(tc.profile, ModelMachado, 1.0, 1.0)
			if err != nil {
				t.Fatal(err)
			}
			mag := ToMagColorEffect5x5(d)

			sim1Before, _ := SimulateCVD(tc.profile, ModelMachado, 1.0, tc.c1)
			sim2Before, _ := SimulateCVD(tc.profile, ModelMachado, 1.0, tc.c2)
			distBefore := RedmeanDistance(sim1Before, sim2Before)

			corr1 := ApplyMagColorEffect(mag, tc.c1)
			corr2 := ApplyMagColorEffect(mag, tc.c2)
			sim1After, _ := SimulateCVD(tc.profile, ModelMachado, 1.0, corr1)
			sim2After, _ := SimulateCVD(tc.profile, ModelMachado, 1.0, corr2)
			distAfter := RedmeanDistance(sim1After, sim2After)

			gain := distAfter / math.Max(distBefore, 1.0)
			if gain < tc.minGain {
				t.Errorf("%s: separation gain %.2fx (%.1f -> %.1f) below minimum %.2fx",
					tc.name, gain, distBefore, distAfter, tc.minGain)
			}
		})
	}
}

func TestMonochromeTextContrastPreserved(t *testing.T) {
	white := RGB{1, 1, 1}
	black := RGB{0, 0, 0}
	darkBg := RGB{0.07, 0.08, 0.10}
	lightText := RGB{0.94, 0.95, 0.97}

	if got := ContrastRatio(black, white); !almostEqual(got, 21.0, 0.01) {
		t.Fatalf("black/white contrast = %.2f, want 21.0", got)
	}

	for _, p := range []Profile{ProfileProtan, ProfileDeutan, ProfileTritan} {
		d, err := DaltonizeMatrix3x3(p, ModelMachado, 1.0, 0.85)
		if err != nil {
			t.Fatal(err)
		}
		mag := ToMagColorEffect5x5(d)

		before := ContrastRatio(darkBg, lightText)
		after := ContrastRatio(ApplyMagColorEffect(mag, darkBg), ApplyMagColorEffect(mag, lightText))
		if math.Abs(after-before) > 0.25 {
			t.Errorf("%s monochrome dark UI contrast shifted too much: %.2f -> %.2f", p, before, after)
		}
	}
}

func TestInvalidProfileAndModelRejected(t *testing.T) {
	if _, err := DaltonizeMatrix3x3("invalid", ModelMachado, 1.0, 0.8); err == nil {
		t.Error("expected error for invalid profile")
	}
	if _, err := DaltonizeMatrix3x3(ProfileDeutan, "invalid", 1.0, 0.8); err == nil {
		t.Error("expected error for invalid model")
	}
}
