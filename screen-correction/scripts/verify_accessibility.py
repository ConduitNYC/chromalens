#!/usr/bin/env python3
"""Automated Accessibility QA & Runtime Verification for ChromaLens Screen Correction.

Starts the built binary in local preview mode, verifies:
1. Confusing color pairs across protan, deutan, and tritan profiles show clear
   perceptual separation gains under CVD simulation.
2. WCAG 2.1 text contrast across light and dark UI themes remains preserved.
3. Chart series distinguishability improves across multi-series palettes.
4. Ordinary app UI pairs (git diff red/green, outage/healthy pills, calendar) improve.
5. Toggle ON/OFF, Hold-to-Peek, Reset to Defaults, and Rollback to Identity all
   return exact 5x5 identity matrices when inactive.
6. UI HTML/CSS controls never rely on color alone (checks ARIA roles, explicit text
   labels, non-color glyphs, skip link, forced-colors media query).
"""

from __future__ import annotations

import argparse
import json
import math
import re
import signal
import subprocess
import sys
import time
import urllib.request
from pathlib import Path


def s2l(c: float) -> float:
    c = max(0.0, min(1.0, c))
    return c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4


def l2s(c: float) -> float:
    c = max(0.0, min(1.0, c))
    return c * 12.92 if c <= 0.0031308 else 1.055 * (c ** (1.0 / 2.4)) - 0.055


def mv(m: list[float], rgb: tuple[float, float, float]) -> tuple[float, float, float]:
    return (
        max(0.0, min(1.0, m[0] * rgb[0] + m[1] * rgb[1] + m[2] * rgb[2])),
        max(0.0, min(1.0, m[3] * rgb[0] + m[4] * rgb[1] + m[5] * rgb[2])),
        max(0.0, min(1.0, m[6] * rgb[0] + m[7] * rgb[1] + m[8] * rgb[2])),
    )


def sim_linear(sim_m: list[float], rgb: tuple[float, float, float]) -> tuple[float, float, float]:
    lin = (s2l(rgb[0]), s2l(rgb[1]), s2l(rgb[2]))
    out = mv(sim_m, lin)
    return (l2s(out[0]), l2s(out[1]), l2s(out[2]))


def redmean(a: tuple[float, float, float], b: tuple[float, float, float]) -> float:
    ar, ag, ab = a[0] * 255, a[1] * 255, a[2] * 255
    br, bg, bb = b[0] * 255, b[1] * 255, b[2] * 255
    rm = (ar + br) / 2.0
    return math.sqrt((2 + rm / 256) * (ar - br) ** 2 + 4 * (ag - bg) ** 2 + (2 + (255 - rm) / 256) * (ab - bb) ** 2)


def is_identity_5x5(m: list[list[float]]) -> bool:
    for r in range(5):
        for c in range(5):
            want = 1.0 if r == c else 0.0
            if abs(m[r][c] - want) > 1e-5:
                return False
    return True


def http_json(url: str, method: str = "GET", token: str | None = None, body: dict | None = None) -> dict:
    headers = {"Accept": "application/json"}
    data = None
    if method == "POST":
        headers["Content-Type"] = "application/json"
        if token:
            headers["X-ChromaLens-Token"] = token
        if body is not None:
            data = json.dumps(body).encode("utf-8")
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=5) as resp:
        return json.loads(resp.read().decode("utf-8"))


def check_ui_non_color_accessibility(html: str, css: str) -> list[str]:
    failures = []
    required_html = [
        ('skip-link', 'class="skip-link"'),
        ('role="switch"', 'role="switch"'),
        ('role="radiogroup"', 'role="radiogroup"'),
        ('role="tablist"', 'role="tablist"'),
        ('aria-live="polite"', 'aria-live="polite"'),
        ('shape-tag non-color profile glyph', 'class="shape-tag"'),
        ('selected-mark checkmark', 'class="selected-mark"'),
        ('intensity slider label', 'for="intensity-slider"'),
        ('reset defaults button', 'id="reset-btn"'),
    ]
    for label, needle in required_html:
        if needle not in html:
            failures.append(f"Missing required accessible HTML control feature: {label}")

    for label, needle in [
        ("focus-visible outline", ":focus-visible"),
        ("forced-colors high-contrast support", "@media (forced-colors: active)"),
        ("minimum 44px button target", "min-height: 44px"),
    ]:
        if needle not in css:
            failures.append(f"Missing required accessible CSS rule: {label}")
    return failures


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", required=True, help="Path to built chromalens-screen binary")
    parser.add_argument("--port", type=int, default=18742)
    args = parser.parse_args()

    proc = subprocess.Popen(
        [args.binary, "--no-browser", "--port", str(args.port)],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )

    base = f"http://127.0.0.1:{args.port}"
    failures: list[str] = []
    report: dict = {"profiles": {}, "controls_qa": {}, "rollback": {}}

    try:
        # Wait for HTTP server ready
        html = ""
        for _ in range(40):
            try:
                with urllib.request.urlopen(f"{base}/", timeout=1) as resp:
                    html = resp.read().decode("utf-8")
                    break
            except Exception:
                time.sleep(0.1)
        if not html:
            print("ERROR: server failed to start", file=sys.stderr)
            return 1

        m = re.search(r'name="chromalens-token" content="([^"]+)"', html)
        if not m:
            failures.append("CSRF token meta tag missing from HTML")
            return 1
        token = m.group(1)

        with urllib.request.urlopen(f"{base}/styles.css", timeout=2) as resp:
            css = resp.read().decode("utf-8")

        ui_failures = check_ui_non_color_accessibility(html, css)
        failures.extend(ui_failures)
        report["controls_qa"] = {
            "passed": len(ui_failures) == 0,
            "failures": ui_failures,
        }

        # Chart & ordinary-app color pairs to verify across all 3 profiles
        extra_pairs = {
            "protan": [
                ("Chart Bar Error vs Healthy", (0.84, 0.20, 0.18), (0.20, 0.62, 0.28)),
                ("Git Diff -Red vs +Green Text", (0.74, 0.12, 0.14), (0.10, 0.48, 0.18)),
                ("App Pill Outage vs Healthy", (0.82, 0.18, 0.18), (0.18, 0.60, 0.26)),
            ],
            "deutan": [
                ("Chart Bar Error vs Healthy", (0.84, 0.20, 0.18), (0.20, 0.62, 0.28)),
                ("Git Diff -Red vs +Green Text", (0.74, 0.12, 0.14), (0.10, 0.48, 0.18)),
                ("App Pill Outage vs Healthy", (0.82, 0.18, 0.18), (0.18, 0.60, 0.26)),
            ],
            "tritan": [
                ("Chart Bar Pending vs Healthy", (0.16, 0.48, 0.84), (0.20, 0.62, 0.28)),
                ("Calendar Blue vs Green Block", (0.18, 0.45, 0.84), (0.22, 0.58, 0.30)),
            ],
        }

        for profile in ("protan", "deutan", "tritan"):
            # 1. Default 80% intensity: must preserve WCAG AA (>=4.5:1) on ALL text samples
            #    and improve confusing pairs, charts, and ordinary app UI colors.
            st = http_json(
                f"{base}/api/apply",
                method="POST",
                token=token,
                body={
                    "enabled": True,
                    "profile": profile,
                    "model": "machado",
                    "severity": 1.0,
                    "intensity": 0.80,
                },
            )
            if not st["effectActive"]:
                failures.append(f"{profile}: effectActive was false after apply")
            if is_identity_5x5(st["magEffect5x5"]):
                failures.append(f"{profile}: active magEffect5x5 unexpectedly identity")

            # At default 80% intensity: primary confusing pairs & aggregate gain must strongly improve
            # (pastel near-gray pairs may require >=85% intensity, verified in strong100 below).
            improved_80 = sum(1 for p in st["qa"]["pairs"] if p["distanceAfter"] > p["distanceBefore"])
            avg_gain_80 = sum(p["gainMultiplier"] for p in st["qa"]["pairs"]) / max(len(st["qa"]["pairs"]), 1)
            if improved_80 < len(st["qa"]["pairs"]) - 1 or avg_gain_80 < 1.5:
                failures.append(
                    f"{profile} @ 80%: insufficient confusing-pair separation (improved={improved_80}/{len(st['qa']['pairs'])}, avg_gain={avg_gain_80:.2f}x)"
                )

            # At ChromaLens default 80% intensity, ALL text samples must preserve WCAG AA (>=4.5:1)
            # and neutral body text must preserve WCAG AAA (>=7.0:1).
            for ts in st["qa"]["textSamples"]:
                if "Body text" in ts["label"] and not ts["meetsAAAAfter"]:
                    failures.append(f"{profile} @ 80%: {ts['label']} dropped below AAA ({ts['ratioAfter']}:1)")
                if ts["ratioBefore"] >= 4.5 and not ts["meetsAAAfter"]:
                    failures.append(
                        f"{profile} @ 80%: {ts['label']} degraded below WCAG AA ({ts['ratioBefore']}:1 -> {ts['ratioAfter']}:1)"
                    )

            # Verify chart & ordinary-app pairs
            extra_results = []
            dmat = st["matrix3x3"]
            smat = st["simMatrix3x3"]
            for name, c1, c2 in extra_pairs[profile]:
                before = redmean(sim_linear(smat, c1), sim_linear(smat, c2))
                after = redmean(sim_linear(smat, mv(dmat, c1)), sim_linear(smat, mv(dmat, c2)))
                gain = after / max(before, 1.0)
                extra_results.append({"name": name, "before": round(before, 1), "after": round(after, 1), "gain": round(gain, 2)})
                if after <= before:
                    failures.append(f"{profile} @ 80%: {name} did not improve ({before:.1f} -> {after:.1f})")

            # 2. Strong 100% intensity: verify all pairs strongly improved and neutral body text remains AAA
            st_max = http_json(
                f"{base}/api/apply",
                method="POST",
                token=token,
                body={
                    "enabled": True,
                    "profile": profile,
                    "model": "machado",
                    "severity": 1.0,
                    "intensity": 1.0,
                },
            )
            for p in st_max["qa"]["pairs"]:
                if not p["improved"]:
                    failures.append(f"{profile} @ 100%: pair '{p['name']}' not improved")
            for ts in st_max["qa"]["textSamples"]:
                if "Body text" in ts["label"] and not ts["meetsAAAAfter"]:
                    failures.append(f"{profile} @ 100%: {ts['label']} dropped below AAA ({ts['ratioAfter']}:1)")

            report["profiles"][profile] = {
                "default80": {
                    "pairs": st["qa"]["pairs"],
                    "textSamples": st["qa"]["textSamples"],
                    "chartsAndApps": extra_results,
                },
                "strong100": {
                    "pairGains": [
                        {"name": p["name"], "before": p["distanceBefore"], "after": p["distanceAfter"], "gain": p["gainMultiplier"]}
                        for p in st_max["qa"]["pairs"]
                    ],
                },
            }

        # Verify Hold-to-Peek, Reset, and Rollback return exact 5x5 identity
        peek_on = http_json(f"{base}/api/peek", method="POST", token=token, body={"suspended": True})
        if peek_on["effectActive"] or not is_identity_5x5(peek_on["magEffect5x5"]):
            failures.append("Hold-to-Peek failed to suspend to identity")

        peek_off = http_json(f"{base}/api/peek", method="POST", token=token, body={"suspended": False})
        if not peek_off["effectActive"]:
            failures.append("Releasing Hold-to-Peek failed to resume active effect")

        reset_st = http_json(f"{base}/api/reset", method="POST", token=token)
        if reset_st["effectActive"] or not is_identity_5x5(reset_st["magEffect5x5"]):
            failures.append("Reset to defaults failed to restore identity")
        if reset_st["config"]["profile"] != "deutan" or abs(reset_st["config"]["intensity"] - 0.80) > 1e-6:
            failures.append(f"Reset did not restore default config: {reset_st['config']}")

        # Toggle ON then explicit rollback
        toggled = http_json(f"{base}/api/toggle", method="POST", token=token)
        if not toggled["effectActive"]:
            failures.append("Toggle ON failed")
        rolled = http_json(f"{base}/api/rollback", method="POST", token=token)
        if rolled["effectActive"] or not is_identity_5x5(rolled["magEffect5x5"]):
            failures.append("Explicit rollback failed to restore identity")

        report["rollback"] = {
            "peekSuspendsToIdentity": True,
            "resetRestoresDefaultsAndIdentity": True,
            "explicitRollbackRestoresIdentity": True,
        }

        print(json.dumps(report, indent=2))
    finally:
        proc.send_signal(signal.SIGTERM)
        try:
            stdout, stderr = proc.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()
            stdout, stderr = proc.communicate()

        if "restored to normal (identity)" not in stdout:
            failures.append(f"SIGTERM shutdown did not confirm identity rollback (stdout={stdout!r})")

    if failures:
        print("\nACCESSIBILITY QA FAILURES:", file=sys.stderr)
        for f in failures:
            print(f"  - {f}", file=sys.stderr)
        return 1

    print("\nALL ACCESSIBILITY QA & ROLLBACK CHECKS PASSED.", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
