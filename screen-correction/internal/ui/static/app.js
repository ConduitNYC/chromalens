(() => {
  "use strict";

  const csrfToken = document.querySelector('meta[name="chromalens-token"]')?.content || "";
  let currentStatus = null;
  let previewMode = "corrected"; // "corrected" | "sim-compare" | "original"
  let activeTab = "pairs";
  let peekHeld = false;
  let applyTimer = null;

  const el = (id) => document.getElementById(id);

  function clamp01(v) {
    return v < 0 ? 0 : v > 1 ? 1 : v;
  }

  function srgbToLinear(c) {
    c = clamp01(c);
    return c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
  }

  function linearToSrgb(c) {
    c = clamp01(c);
    return c <= 0.0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - 0.055;
  }

  function mulMat3(m, rgb) {
    return {
      r: clamp01(m[0] * rgb.r + m[1] * rgb.g + m[2] * rgb.b),
      g: clamp01(m[3] * rgb.r + m[4] * rgb.g + m[5] * rgb.b),
      b: clamp01(m[6] * rgb.r + m[7] * rgb.g + m[8] * rgb.b),
    };
  }

  function applyLinearMat3(m, rgb) {
    const lin = {
      r: srgbToLinear(rgb.r),
      g: srgbToLinear(rgb.g),
      b: srgbToLinear(rgb.b),
    };
    const out = mulMat3(m, lin);
    return {
      r: linearToSrgb(out.r),
      g: linearToSrgb(out.g),
      b: linearToSrgb(out.b),
    };
  }

  function rgbCss(c) {
    const r = Math.round(clamp01(c.r) * 255);
    const g = Math.round(clamp01(c.g) * 255);
    const b = Math.round(clamp01(c.b) * 255);
    return `rgb(${r}, ${g}, ${b})`;
  }

  function inkForBg(c) {
    const lum = 0.2126 * srgbToLinear(c.r) + 0.7152 * srgbToLinear(c.g) + 0.0722 * srgbToLinear(c.b);
    return lum > 0.36 ? "#0b0f17" : "#f8fafc";
  }

  function shouldSoftwareFilterPreview() {
    if (!currentStatus) return false;
    // Prevent double-filtering when genuine system-wide Windows DWM filter is active.
    if (currentStatus.appliedToSystem) return false;
    if (previewMode === "original") return false;
    if (currentStatus.peekSuspended) return false;
    return true;
  }

  function transformColorForPreview(rgb, modeOverride) {
    const mode = modeOverride || previewMode;
    if (!currentStatus || mode === "original" || currentStatus.peekSuspended) {
      return rgb;
    }
    const corrMat = currentStatus.matrix3x3;
    const simMat = currentStatus.simMatrix3x3;
    if (mode === "sim-before") {
      return applyLinearMat3(simMat, rgb);
    }
    if (mode === "sim-after") {
      const corr = mulMat3(corrMat, rgb);
      return applyLinearMat3(simMat, corr);
    }
    if (!shouldSoftwareFilterPreview()) {
      return rgb;
    }
    return mulMat3(corrMat, rgb);
  }

  async function apiRequest(path, method = "GET", body = null) {
    const headers = { "Accept": "application/json" };
    if (method === "POST") {
      headers["Content-Type"] = "application/json";
      headers["X-ChromaLens-Token"] = csrfToken;
    }
    const res = await fetch(path, {
      method,
      headers,
      body: body ? JSON.stringify(body) : undefined,
    });
    const raw = await res.text();
    let data = {};
    try {
      data = raw ? JSON.parse(raw) : {};
    } catch {
      data = { error: raw.slice(0, 200) || `HTTP ${res.status}` };
    }
    if (!res.ok) {
      throw new Error(data.error || `Request failed (${res.status})`);
    }
    return data;
  }

  function announce(msg) {
    el("status-announcement").textContent = msg;
  }

  function formatMat3(m) {
    const row = (i) => m.slice(i, i + 3).map((v) => v.toFixed(4).padStart(8)).join(" ");
    return `[${row(0)}]\n[${row(3)}]\n[${row(6)}]`;
  }

  function formatMat5(m) {
    return m.map((r) => "[" + r.map((v) => v.toFixed(3).padStart(7)).join(" ") + "]").join("\n");
  }

  function renderStatus(st) {
    currentStatus = st;
    const caps = st.capabilities;
    const cfg = st.config;

    // Scope badge (explicit distinction: system-wide vs app-only)
    const scopeBadge = el("scope-badge");
    scopeBadge.classList.remove("badge-system", "badge-app-only");
    if (caps.systemWideSupported) {
      scopeBadge.classList.add("badge-system");
      el("scope-badge-text").textContent = `SYSTEM-WIDE · ${caps.platform}`;
    } else {
      scopeBadge.classList.add("badge-app-only");
      el("scope-badge-text").textContent = `APP-ONLY PREVIEW · ${caps.platform}`;
    }

    // Warnings banner
    const warnEl = el("warning-region");
    if (caps.warnings && caps.warnings.length > 0) {
      el("warning-text").textContent = caps.warnings.join(" ");
      warnEl.classList.remove("hidden");
    } else {
      warnEl.classList.add("hidden");
    }

    // Double-filter guard banner
    el("double-filter-banner").classList.toggle("hidden", !st.appliedToSystem);

    // State pill & toggle button
    const pill = el("live-state-pill");
    const toggleBtn = el("toggle-btn");
    const toggleLabel = el("toggle-btn-label");
    pill.classList.remove("state-on", "state-off", "state-peek");

    if (st.peekSuspended) {
      pill.classList.add("state-peek");
      pill.querySelector(".state-glyph").textContent = "◎";
      el("live-state-text").textContent = "PEEK (Temporarily Unfiltered)";
    } else if (st.effectActive) {
      pill.classList.add("state-on");
      pill.querySelector(".state-glyph").textContent = "●";
      el("live-state-text").textContent = st.appliedToSystem
        ? `ACTIVE SYSTEM-WIDE (${cfg.profile.toUpperCase()})`
        : `ACTIVE PREVIEW (${cfg.profile.toUpperCase()})`;
    } else {
      pill.classList.add("state-off");
      pill.querySelector(".state-glyph").textContent = "○";
      el("live-state-text").textContent = "OFF (Identity)";
    }

    toggleBtn.setAttribute("aria-checked", String(cfg.enabled));
    toggleBtn.querySelector(".toggle-indicator").textContent = cfg.enabled ? "●" : "○";
    toggleLabel.textContent = cfg.enabled ? "Turn Filter OFF" : "Turn Filter ON";

    // Profile cards
    document.querySelectorAll(".profile-card").forEach((btn) => {
      const selected = btn.dataset.profile === cfg.profile;
      btn.setAttribute("aria-checked", String(selected));
    });

    // Sliders & readouts
    const intensityPct = Math.round(cfg.intensity * 100);
    const slider = el("intensity-slider");
    slider.value = String(intensityPct);
    slider.setAttribute("aria-valuenow", String(intensityPct));
    el("intensity-output").textContent = `${intensityPct}%`;

    document.querySelectorAll(".preset-chips .chip").forEach((chip) => {
      const match = Number(chip.dataset.intensity) === intensityPct;
      chip.classList.toggle("chip-active", match);
    });

    const sevPct = Math.round(cfg.severity * 100);
    const sevSlider = el("severity-slider");
    sevSlider.value = String(sevPct);
    sevSlider.setAttribute("aria-valuenow", String(sevPct));
    el("severity-output").textContent = `${sevPct}%`;

    el("model-select").value = cfg.model;

    // Technical details
    el("backend-name").textContent = caps.backendName;
    el("backend-scope").textContent = caps.systemWideSupported
      ? "Genuine System-Wide OS Display Filter (Windows Magnification API)"
      : "App-Only Preview (External OS windows are not modified)";
    el("matrix-3x3").textContent = formatMat3(st.matrix3x3);
    el("matrix-5x5").textContent = formatMat5(st.magEffect5x5);

    const limList = el("limitations-list");
    limList.innerHTML = "";
    (caps.limitations || []).forEach((item) => {
      const li = document.createElement("li");
      li.textContent = item;
      limList.appendChild(li);
    });

    renderPairs(st);
    renderContrast(st);
    renderCharts(st);
    renderAppsMockup(st);
  }

  function renderPairs(st) {
    const container = el("pairs-list");
    container.innerHTML = "";
    const swFilter = shouldSoftwareFilterPreview();

    st.qa.pairs.forEach((p) => {
      const card = document.createElement("article");
      card.className = "pair-card";

      const gainLabel = p.improved
        ? `↑ ${p.gainMultiplier.toFixed(2)}× clearer`
        : `${p.gainMultiplier.toFixed(2)}× delta`;

      const displayCorrA = swFilter ? p.correctedA : p.colorA;
      const displayCorrB = swFilter ? p.correctedB : p.colorB;

      const leftGroupTitle = previewMode === "sim-compare"
        ? "CVD Sim: Before"
        : "Original Colors";
      const leftA = previewMode === "sim-compare" ? p.simBeforeA : p.colorA;
      const leftB = previewMode === "sim-compare" ? p.simBeforeB : p.colorB;

      const rightGroupTitle = previewMode === "sim-compare"
        ? "CVD Sim: After Correction"
        : (st.appliedToSystem ? "Shown to Windows DWM" : "ChromaLens Corrected");
      const rightA = previewMode === "sim-compare" ? p.simAfterA : displayCorrA;
      const rightB = previewMode === "sim-compare" ? p.simAfterB : displayCorrB;

      card.innerHTML = `
        <div class="pair-title-row">
          <span class="pair-title">${p.name}</span>
          <span class="gain-badge">${gainLabel}</span>
        </div>
        <div class="swatch-grid">
          <div class="swatch-group">
            <span class="swatch-label">${leftGroupTitle}</span>
            <div class="swatch-pair">
              <div class="swatch-cell" style="background:${rgbCss(leftA)};color:${inkForBg(leftA)}">A</div>
              <div class="swatch-cell" style="background:${rgbCss(leftB)};color:${inkForBg(leftB)}">B</div>
            </div>
          </div>
          <div class="swatch-group">
            <span class="swatch-label">${rightGroupTitle}</span>
            <div class="swatch-pair">
              <div class="swatch-cell" style="background:${rgbCss(rightA)};color:${inkForBg(rightA)}">A</div>
              <div class="swatch-cell" style="background:${rgbCss(rightB)};color:${inkForBg(rightB)}">B</div>
            </div>
          </div>
        </div>
        <div class="pair-metrics">
          Category: ${p.category} · CVD Dist: ${p.distanceBefore.toFixed(1)} → ${p.distanceAfter.toFixed(1)}
        </div>
      `;
      container.appendChild(card);
    });
  }

  function renderContrast(st) {
    const container = el("contrast-list");
    container.innerHTML = "";
    const swFilter = shouldSoftwareFilterPreview();

    const belowAA = st.qa.textSamples.filter((s) => !s.meetsAAAfter);
    if (belowAA.length > 0) {
      const note = document.createElement("div");
      note.className = "banner banner-warning";
      note.style.gridColumn = "1 / -1";
      note.style.margin = "0";
      note.setAttribute("role", "status");
      note.innerHTML = `<strong class="banner-prefix"><span aria-hidden="true">⚠</span> CONTRAST ADVISORY:</strong> <span>At ${Math.round(st.config.intensity * 100)}% intensity, ${belowAA.length} saturated colored-text sample(s) on white dipped slightly below WCAG AA (4.5:1). Neutral body text remains AAA (&gt;16:1); lower intensity to ≤80% or use Dark Theme to preserve ≥4.5:1 on all colored text.</span>`;
      container.appendChild(note);
    }

    st.qa.textSamples.forEach((sample) => {
      const card = document.createElement("article");
      card.className = "contrast-card";
      const fg = swFilter ? sample.correctedFg : sample.foreground;
      const bg = swFilter ? sample.correctedBg : sample.background;
      const badge = sample.meetsAAAAfter
        ? "✓ PASS AAA"
        : (sample.meetsAAAfter ? "✓ PASS AA" : "! BELOW AA");

      card.innerHTML = `
        <div class="contrast-preview" style="color:${rgbCss(fg)};background:${rgbCss(bg)}">
          ${sample.label}: Quick brown fox 12345
        </div>
        <div class="contrast-meta">
          <span>WCAG ${sample.ratioBefore.toFixed(2)}:1 → ${sample.ratioAfter.toFixed(2)}:1</span>
          <strong>${badge}</strong>
        </div>
      `;
      container.appendChild(card);
    });
  }

  function drawHatch(ctx, x, y, w, h, kind, strokeColor) {
    ctx.save();
    ctx.beginPath();
    ctx.rect(x, y, w, h);
    ctx.clip();
    ctx.strokeStyle = strokeColor;
    ctx.lineWidth = 1.5;
    if (kind === "diag") {
      for (let i = -h; i < w + h; i += 8) {
        ctx.beginPath();
        ctx.moveTo(x + i, y);
        ctx.lineTo(x + i + h, y + h);
        ctx.stroke();
      }
    } else if (kind === "dots") {
      for (let px = x + 5; px < x + w; px += 9) {
        for (let py = y + 5; py < y + h; py += 9) {
          ctx.beginPath();
          ctx.arc(px, py, 1.4, 0, Math.PI * 2);
          ctx.fillStyle = strokeColor;
          ctx.fill();
        }
      }
    } else if (kind === "horiz") {
      for (let py = y + 4; py < y + h; py += 7) {
        ctx.beginPath();
        ctx.moveTo(x, py);
        ctx.lineTo(x + w, py);
        ctx.stroke();
      }
    }
    ctx.restore();
  }

  function renderCharts(st) {
    const series = [
      { label: "Errors (▲)", color: { r: 0.84, g: 0.20, b: 0.18 }, pattern: "diag", values: [72, 54, 65, 48] },
      { label: "Healthy (●)", color: { r: 0.20, g: 0.62, b: 0.28 }, pattern: "none", values: [84, 91, 78, 94] },
      { label: "Pending (■)", color: { r: 0.16, g: 0.48, b: 0.84 }, pattern: "dots", values: [42, 60, 52, 68] },
      { label: "Warn (◆)", color: { r: 0.88, g: 0.68, b: 0.18 }, pattern: "horiz", values: [36, 44, 58, 30] },
    ];

    // Canvas 1: Grouped Bar Chart (Left: Original, Right: Active Preview)
    const barCanvas = el("bar-chart-canvas");
    const bctx = barCanvas.getContext("2d");
    bctx.fillStyle = "#ffffff";
    bctx.fillRect(0, 0, barCanvas.width, barCanvas.height);

    const drawBarHalf = (offsetX, width, title, mode) => {
      bctx.fillStyle = "#111827";
      bctx.font = "bold 12px system-ui, sans-serif";
      bctx.fillText(title, offsetX + 12, 20);

      const baseY = 205;
      const chartH = 145;
      bctx.strokeStyle = "#94a3b8";
      bctx.lineWidth = 1;
      bctx.beginPath();
      bctx.moveTo(offsetX + 12, baseY);
      bctx.lineTo(offsetX + width - 12, baseY);
      bctx.stroke();

      const groups = ["Q1", "Q2", "Q3", "Q4"];
      const groupW = (width - 36) / groups.length;
      const barW = Math.floor((groupW - 10) / series.length);

      groups.forEach((gLabel, gi) => {
        const gx = offsetX + 18 + gi * groupW;
        series.forEach((s, si) => {
          const val = s.values[gi];
          const bh = (val / 100) * chartH;
          const bx = gx + si * barW;
          const by = baseY - bh;
          const col = transformColorForPreview(s.color, mode);
          bctx.fillStyle = rgbCss(col);
          bctx.fillRect(bx, by, barW - 2, bh);
          bctx.strokeStyle = "#0f172a";
          bctx.lineWidth = 1;
          bctx.strokeRect(bx, by, barW - 2, bh);
          drawHatch(bctx, bx, by, barW - 2, bh, s.pattern, inkForBg(col));
        });
        bctx.fillStyle = "#111827";
        bctx.font = "11px system-ui, sans-serif";
        bctx.fillText(gLabel, gx + 14, baseY + 16);
      });
    };

    const rightBarMode = previewMode === "sim-compare" ? "sim-after" : previewMode;
    drawBarHalf(0, 280, "Original", "original");
    drawBarHalf(280, 280, previewMode === "sim-compare" ? "CVD Sim (After)" : "Active Preview", rightBarMode);

    // Legend along bottom
    bctx.font = "bold 11px system-ui, sans-serif";
    series.forEach((s, idx) => {
      const lx = 14 + idx * 136;
      const col = transformColorForPreview(s.color, rightBarMode);
      bctx.fillStyle = rgbCss(col);
      bctx.fillRect(lx, 230, 12, 12);
      bctx.strokeStyle = "#0f172a";
      bctx.strokeRect(lx, 230, 12, 12);
      bctx.fillStyle = "#111827";
      bctx.fillText(s.label, lx + 17, 240);
    });

    // Canvas 2: Line Chart (Simulated CVD Before vs After)
    const lineCanvas = el("line-chart-canvas");
    const lctx = lineCanvas.getContext("2d");
    lctx.fillStyle = "#ffffff";
    lctx.fillRect(0, 0, lineCanvas.width, lineCanvas.height);

    const drawLineHalf = (offsetX, width, title, mode) => {
      lctx.fillStyle = "#111827";
      lctx.font = "bold 12px system-ui, sans-serif";
      lctx.fillText(title, offsetX + 12, 20);

      const x0 = offsetX + 20;
      const y0 = 200;
      const chartW = width - 40;
      const chartH = 150;
      lctx.strokeStyle = "#cbd5e1";
      lctx.lineWidth = 1;
      for (let g = 0; g <= 4; g++) {
        const gy = y0 - (g / 4) * chartH;
        lctx.beginPath();
        lctx.moveTo(x0, gy);
        lctx.lineTo(x0 + chartW, gy);
        lctx.stroke();
      }

      const dashes = [[], [6, 4], [2, 3], [8, 3, 2, 3]];
      series.forEach((s, si) => {
        const col = transformColorForPreview(s.color, mode);
        lctx.save();
        lctx.strokeStyle = rgbCss(col);
        lctx.lineWidth = 3;
        lctx.setLineDash(dashes[si]);
        lctx.beginPath();
        s.values.forEach((v, vi) => {
          const px = x0 + (vi / (s.values.length - 1)) * chartW;
          const py = y0 - (v / 100) * chartH;
          if (vi === 0) lctx.moveTo(px, py);
          else lctx.lineTo(px, py);
        });
        lctx.stroke();
        lctx.setLineDash([]);
        // Distinct point shapes
        s.values.forEach((v, vi) => {
          const px = x0 + (vi / (s.values.length - 1)) * chartW;
          const py = y0 - (v / 100) * chartH;
          lctx.fillStyle = rgbCss(col);
          lctx.strokeStyle = "#0f172a";
          lctx.lineWidth = 1.2;
          lctx.beginPath();
          if (si === 0) {
            lctx.moveTo(px, py - 5);
            lctx.lineTo(px + 5, py + 4);
            lctx.lineTo(px - 5, py + 4);
            lctx.closePath();
          } else if (si === 1) {
            lctx.arc(px, py, 4.5, 0, Math.PI * 2);
          } else if (si === 2) {
            lctx.rect(px - 4, py - 4, 8, 8);
          } else {
            lctx.moveTo(px, py - 5);
            lctx.lineTo(px + 5, py);
            lctx.lineTo(px, py + 5);
            lctx.lineTo(px - 5, py);
            lctx.closePath();
          }
          lctx.fill();
          lctx.stroke();
        });
        lctx.restore();
      });
    };

    drawLineHalf(0, 280, `CVD Sim BEFORE (${st.config.profile})`, "sim-before");
    drawLineHalf(280, 280, `CVD Sim AFTER (${Math.round(st.config.intensity * 100)}%)`, "sim-after");
  }

  function renderAppsMockup(st) {
    const canvas = el("apps-canvas");
    const ctx = canvas.getContext("2d");
    ctx.fillStyle = "#f8fafc";
    ctx.fillRect(0, 0, canvas.width, canvas.height);

    const drawDesktopSide = (offsetX, width, heading, mode) => {
      const c = (r, g, b) => rgbCss(transformColorForPreview({ r, g, b }, mode));

      // Header bar
      ctx.fillStyle = c(0.10, 0.13, 0.18);
      ctx.fillRect(offsetX, 0, width, 34);
      ctx.fillStyle = c(0.95, 0.97, 1.0);
      ctx.font = "bold 12px system-ui, sans-serif";
      ctx.fillText(heading, offsetX + 12, 21);

      // Section 1: Code Diff (Red - vs Green +)
      ctx.fillStyle = c(1, 1, 1);
      ctx.fillRect(offsetX + 10, 44, width - 20, 92);
      ctx.strokeStyle = c(0.75, 0.80, 0.86);
      ctx.strokeRect(offsetX + 10, 44, width - 20, 92);
      ctx.fillStyle = c(0.10, 0.12, 0.16);
      ctx.font = "bold 11px system-ui, sans-serif";
      ctx.fillText("Code Diff (Git PR #42)", offsetX + 18, 60);

      ctx.fillStyle = c(0.96, 0.82, 0.82);
      ctx.fillRect(offsetX + 16, 68, width - 32, 26);
      ctx.fillStyle = c(0.74, 0.12, 0.14);
      ctx.font = "11px ui-monospace, monospace";
      ctx.fillText("- if (status == FAILED) retry();", offsetX + 22, 85);

      ctx.fillStyle = c(0.80, 0.95, 0.84);
      ctx.fillRect(offsetX + 16, 100, width - 32, 26);
      ctx.fillStyle = c(0.10, 0.48, 0.18);
      ctx.fillText("+ if (status == OK) commit();", offsetX + 22, 117);

      // Section 2: Status Pills (Dashboard)
      ctx.fillStyle = c(1, 1, 1);
      ctx.fillRect(offsetX + 10, 146, width - 20, 86);
      ctx.strokeStyle = c(0.75, 0.80, 0.86);
      ctx.strokeRect(offsetX + 10, 146, width - 20, 86);
      ctx.fillStyle = c(0.10, 0.12, 0.16);
      ctx.font = "bold 11px system-ui, sans-serif";
      ctx.fillText("Service Health & Inbox Tags", offsetX + 18, 163);

      const pills = [
        { text: "▲ OUTAGE", bg: [0.82, 0.18, 0.18] },
        { text: "● HEALTHY", bg: [0.18, 0.60, 0.26] },
        { text: "◆ DEGRADED", bg: [0.84, 0.62, 0.14] },
        { text: "■ INFO", bg: [0.14, 0.44, 0.82] },
      ];
      pills.forEach((p, idx) => {
        const px = offsetX + 18 + (idx % 2) * 142;
        const py = 174 + Math.floor(idx / 2) * 26;
        const bgRgb = transformColorForPreview({ r: p.bg[0], g: p.bg[1], b: p.bg[2] }, mode);
        ctx.fillStyle = rgbCss(bgRgb);
        ctx.fillRect(px, py, 132, 20);
        ctx.fillStyle = inkForBg(bgRgb);
        ctx.font = "bold 10px system-ui, sans-serif";
        ctx.fillText(p.text, px + 8, py + 14);
      });

      // Section 3: Calendar Blocks
      ctx.fillStyle = c(1, 1, 1);
      ctx.fillRect(offsetX + 10, 242, width - 20, 106);
      ctx.strokeStyle = c(0.75, 0.80, 0.86);
      ctx.strokeRect(offsetX + 10, 242, width - 20, 106);
      ctx.fillStyle = c(0.10, 0.12, 0.16);
      ctx.font = "bold 11px system-ui, sans-serif";
      ctx.fillText("Calendar Blocks", offsetX + 18, 259);

      const events = [
        { label: "09:00 Design Review [Team]", rgb: [0.84, 0.30, 0.24] },
        { label: "11:00 Focus Block [Green]", rgb: [0.22, 0.58, 0.30] },
        { label: "14:00 Sync [Blue]", rgb: [0.18, 0.45, 0.84] },
      ];
      events.forEach((ev, idx) => {
        const ey = 268 + idx * 25;
        const bgRgb = transformColorForPreview({ r: ev.rgb[0], g: ev.rgb[1], b: ev.rgb[2] }, mode);
        ctx.fillStyle = rgbCss(bgRgb);
        ctx.fillRect(offsetX + 18, ey, width - 36, 20);
        ctx.fillStyle = inkForBg(bgRgb);
        ctx.font = "bold 10px system-ui, sans-serif";
        ctx.fillText(ev.label, offsetX + 26, ey + 14);
      });
    };

    const leftMode = previewMode === "sim-compare" ? "sim-before" : "original";
    const rightMode = previewMode === "sim-compare" ? "sim-after" : previewMode;
    drawDesktopSide(0, 320, leftMode === "sim-before" ? "CVD Sim: Before" : "Original Desktop UI", leftMode);
    drawDesktopSide(320, 320, rightMode === "sim-after" ? "CVD Sim: After Correction" : "Active Preview", rightMode);

    ctx.strokeStyle = "#0f172a";
    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(320, 0);
    ctx.lineTo(320, canvas.height);
    ctx.stroke();
  }

  async function applyConfigPatch(patch, immediate = true) {
    if (!currentStatus) return;
    const nextCfg = { ...currentStatus.config, ...patch };
    const run = async () => {
      try {
        const st = await apiRequest("/api/apply", "POST", nextCfg);
        renderStatus(st);
        announce(`Applied ${st.config.profile} (${Math.round(st.config.intensity * 100)}%, ${st.config.enabled ? "ON" : "OFF"}).`);
      } catch (err) {
        announce(`Error: ${err.message}`);
      }
    };
    if (immediate) {
      clearTimeout(applyTimer);
      await run();
    } else {
      clearTimeout(applyTimer);
      applyTimer = setTimeout(run, 40);
    }
  }

  async function init() {
    const st = await apiRequest("/api/status");
    renderStatus(st);

    el("toggle-btn").addEventListener("click", async () => {
      const next = await apiRequest("/api/toggle", "POST");
      renderStatus(next);
      announce(next.config.enabled ? "Screen color correction turned ON." : "Screen color correction turned OFF (restored to identity).");
    });

    el("reset-btn").addEventListener("click", async () => {
      const next = await apiRequest("/api/reset", "POST");
      renderStatus(next);
      announce("Reset to defaults (Deutan, 80% intensity, OFF / identity).");
    });

    el("rollback-btn").addEventListener("click", async () => {
      const next = await apiRequest("/api/rollback", "POST");
      renderStatus(next);
      announce("Rollback verified: screen matrix restored to 5x5 identity.");
    });

    // Hold-to-Peek
    const setPeek = async (suspended) => {
      if (peekHeld === suspended) return;
      peekHeld = suspended;
      el("peek-btn").setAttribute("aria-pressed", String(suspended));
      const next = await apiRequest("/api/peek", "POST", { suspended });
      renderStatus(next);
      announce(suspended ? "Peek active: showing unmodified colors." : "Peek released.");
    };

    const peekBtn = el("peek-btn");
    peekBtn.addEventListener("pointerdown", () => setPeek(true));
    peekBtn.addEventListener("pointerup", () => setPeek(false));
    peekBtn.addEventListener("pointerleave", () => { if (peekHeld) setPeek(false); });
    peekBtn.addEventListener("pointercancel", () => { if (peekHeld) setPeek(false); });

    // Profiles
    document.querySelectorAll(".profile-card").forEach((btn) => {
      btn.addEventListener("click", () => applyConfigPatch({ profile: btn.dataset.profile }));
    });

    // Intensity slider & buttons
    el("intensity-slider").addEventListener("input", (e) => {
      const pct = Number(e.target.value);
      el("intensity-output").textContent = `${pct}%`;
      applyConfigPatch({ intensity: pct / 100 }, false);
    });

    el("intensity-dec").addEventListener("click", () => {
      const next = Math.max(0, Math.round(currentStatus.config.intensity * 100) - 10);
      applyConfigPatch({ intensity: next / 100 });
    });

    el("intensity-inc").addEventListener("click", () => {
      const next = Math.min(100, Math.round(currentStatus.config.intensity * 100) + 10);
      applyConfigPatch({ intensity: next / 100 });
    });

    document.querySelectorAll(".preset-chips .chip").forEach((chip) => {
      chip.addEventListener("click", () => applyConfigPatch({ intensity: Number(chip.dataset.intensity) / 100 }));
    });

    // Model & Severity
    el("model-select").addEventListener("change", (e) => applyConfigPatch({ model: e.target.value }));
    el("severity-slider").addEventListener("input", (e) => {
      const pct = Number(e.target.value);
      el("severity-output").textContent = `${pct}%`;
      applyConfigPatch({ severity: pct / 100 }, false);
    });

    // Preview mode buttons
    document.querySelectorAll(".preview-mode-toggle .chip").forEach((chip) => {
      chip.addEventListener("click", () => {
        previewMode = chip.dataset.previewMode;
        document.querySelectorAll(".preview-mode-toggle .chip").forEach((b) => {
          const active = b === chip;
          b.classList.toggle("chip-active", active);
          b.setAttribute("aria-pressed", String(active));
        });
        renderStatus(currentStatus);
      });
    });

    // Tabs
    document.querySelectorAll(".tab").forEach((tab) => {
      tab.addEventListener("click", () => {
        activeTab = tab.dataset.tab;
        document.querySelectorAll(".tab").forEach((t) => {
          const sel = t === tab;
          t.classList.toggle("tab-active", sel);
          t.setAttribute("aria-selected", String(sel));
        });
        document.querySelectorAll(".tab-panel").forEach((panel) => {
          panel.classList.toggle("hidden", panel.id !== `panel-${activeTab}`);
        });
      });
    });

    // Theme switch
    el("theme-toggle").addEventListener("click", () => {
      const root = document.documentElement;
      const nextTheme = root.dataset.theme === "dark" ? "light" : "dark";
      root.dataset.theme = nextTheme;
      el("theme-toggle-text").textContent = nextTheme === "dark" ? "Light Theme" : "Dark Theme";
    });

    // WAI-ARIA arrow-key navigation for radiogroup and tablist
    const radioButtons = Array.from(document.querySelectorAll('.profile-card[role="radio"]'));
    radioButtons.forEach((btn, idx) => {
      btn.addEventListener("keydown", (e) => {
        if (e.key === "ArrowDown" || e.key === "ArrowRight") {
          e.preventDefault();
          const next = radioButtons[(idx + 1) % radioButtons.length];
          next.focus();
          applyConfigPatch({ profile: next.dataset.profile });
        } else if (e.key === "ArrowUp" || e.key === "ArrowLeft") {
          e.preventDefault();
          const prev = radioButtons[(idx - 1 + radioButtons.length) % radioButtons.length];
          prev.focus();
          applyConfigPatch({ profile: prev.dataset.profile });
        }
      });
    });

    const tabButtons = Array.from(document.querySelectorAll('.tab[role="tab"]'));
    tabButtons.forEach((tab, idx) => {
      tab.addEventListener("keydown", (e) => {
        if (e.key === "ArrowRight") {
          e.preventDefault();
          const next = tabButtons[(idx + 1) % tabButtons.length];
          next.focus();
          next.click();
        } else if (e.key === "ArrowLeft") {
          e.preventDefault();
          const prev = tabButtons[(idx - 1 + tabButtons.length) % tabButtons.length];
          prev.focus();
          prev.click();
        }
      });
    });

    // Keyboard shortcuts (never hijack native keyboard behavior on interactive elements)
    window.addEventListener("keydown", async (e) => {
      const tag = e.target?.tagName;
      const isFormOrInteractive =
        tag === "INPUT" || tag === "SELECT" || tag === "TEXTAREA" ||
        tag === "BUTTON" || tag === "A" || tag === "SUMMARY";
      if (e.key === "Escape") {
        e.preventDefault();
        const next = await apiRequest("/api/rollback", "POST");
        renderStatus(next);
        announce("Escape pressed: filter turned OFF and rolled back to identity.");
      } else if ((e.key === "r" || e.key === "R") && !isFormOrInteractive && !e.ctrlKey && !e.metaKey) {
        e.preventDefault();
        const next = await apiRequest("/api/reset", "POST");
        renderStatus(next);
        announce("Reset to defaults via keyboard shortcut.");
      } else if (e.code === "Space" && !e.repeat && !isFormOrInteractive) {
        e.preventDefault();
        setPeek(true);
      }
    });

    window.addEventListener("keyup", (e) => {
      if (e.code === "Space" && peekHeld) {
        e.preventDefault();
        setPeek(false);
      }
    });
  }

  init().catch((err) => {
    announce(`Initialization error: ${err.message}`);
  });
})();
