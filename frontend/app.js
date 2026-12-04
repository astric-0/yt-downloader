import { initThumbnail } from "./thumbnail.js";

const appAPI = () => window.go && window.go.app && window.go.app.App;

let thumbnailModule = null;

const state = {
  view: "download",
  outputDir: "",
  videoInfo: null,
  isDownloading: false,
  isUpdating: false,
  updateInfo: null,
  userCancelled: false,
  clipStoppedAny: false,
  clips: [],
};

// --- Initialization ---
async function initApp() {
  bindNavigation();
  bindEvents();
  thumbnailModule = initThumbnail({
    state,
    appAPI,
    isValidHttpUrl,
    showBanner,
    formatError,
  });
  subscribeRuntimeEvents();
  await initAppData();
  renderClips();
  updateOptionStates();
}

if (document.readyState === "loading") {
  window.addEventListener("DOMContentLoaded", initApp);
} else {
  initApp();
}

async function initAppData() {
  const api = appAPI();
  if (!api) return;

  try {
    const dir = await api.DefaultDownloadDir();
    setOutputDir(dir || ".");
  } catch (err) {
    setOutputDir(".");
  }

  try {
    const version = await api.GetAppVersion();
    document.getElementById("app-version-label").textContent = version || "dev";
  } catch (err) {
    document.getElementById("app-version-label").textContent = "unknown";
  }

  await refreshDependencies();
}

function setOutputDir(dir) {
  state.outputDir = dir;
  const sidebarPath = document.getElementById("sidebar-folder-path");
  const settingsInput = document.getElementById("settings-folder-input");
  sidebarPath.textContent = dir;
  sidebarPath.title = dir;
  settingsInput.value = dir;
}

// --- Navigation ---
function bindNavigation() {
  document.querySelectorAll(".nav-btn").forEach((btn) => {
    btn.addEventListener("click", () => switchView(btn.dataset.view));
  });
}

function switchView(viewName) {
  state.view = viewName;
  document.querySelectorAll(".nav-btn").forEach((btn) => {
    btn.classList.toggle("active", btn.dataset.view === viewName);
  });
  document.querySelectorAll(".view").forEach((view) => {
    view.classList.toggle("active", view.id === `view-${viewName}`);
  });
  document.getElementById("video-source-card").classList.toggle("hidden", viewName === "settings");
}

// --- Event Bindings ---
function bindEvents() {
  document.getElementById("recheck-deps-btn").addEventListener("click", refreshDependencies);
  document.getElementById("settings-recheck-btn").addEventListener("click", refreshDependencies);
  document.getElementById("check-updates-btn").addEventListener("click", checkForUpdates);
  document.getElementById("apply-update-btn").addEventListener("click", applyAvailableUpdate);
  document.getElementById("update-open-release-btn").addEventListener("click", openUpdateReleasePage);

  document.getElementById("sidebar-browse-btn").addEventListener("click", chooseFolder);
  document.getElementById("settings-browse-btn").addEventListener("click", chooseFolder);

  document.getElementById("fetch-info-btn").addEventListener("click", fetchVideoInfo);
  document.getElementById("reset-video-btn").addEventListener("click", resetForNewVideo);
  document.getElementById("use-title-full-btn").addEventListener("click", () => {
    if (state.videoInfo?.title) {
      document.getElementById("full-name-input").value = state.videoInfo.title;
    }
  });

  document.getElementById("download-btn").addEventListener("click", startDownload);
  document.getElementById("cancel-btn").addEventListener("click", cancelActiveDownload);

  document.getElementById("add-clip-btn").addEventListener("click", () => {
    state.clips.push({ start: "", end: "", name: "", validation: null, showProgress: false, isActive: false, progressPct: 0, progressText: "" });
    renderClips();
  });

  document.getElementById("opt-audio-only").addEventListener("change", updateOptionStates);

  syncSettingsPairs();
}

function syncSettingsPairs() {
  const pairs = [
    ["opt-quality-select", "settings-quality-select", "value"],
    ["opt-format-select", "settings-format-select", "value"],
    ["opt-audio-only", "settings-audio-only", "checked"],
    ["opt-audio-format", "settings-audio-format-select", "value"],
    ["clip-padding", "settings-padding-input", "value"],
    ["clip-force-keyframes", "settings-force-keyframes", "checked"],
  ];

  pairs.forEach(([aId, bId, prop]) => {
    const a = document.getElementById(aId);
    const b = document.getElementById(bId);
    a.addEventListener("change", () => {
      b[prop] = a[prop];
      updateOptionStates();
    });
    b.addEventListener("change", () => {
      a[prop] = b[prop];
      updateOptionStates();
    });
  });
}

function updateOptionStates() {
  const audioOnly = document.getElementById("opt-audio-only").checked;
  document.getElementById("opt-audio-format").disabled = !audioOnly;
  document.getElementById("opt-quality-select").disabled = audioOnly;
  document.getElementById("opt-format-select").disabled = audioOnly;
  updateDownloadButtonLabel();
}

function updateDownloadButtonLabel() {
  const btn = document.getElementById("download-btn");
  if (!btn) return;
  const count = state.clips.filter((c) => !c.removed).length;
  const audioOnly = document.getElementById("opt-audio-only").checked;
  if (count === 0) {
    btn.textContent = audioOnly ? "Download Full Audio" : "Download Full Video";
  } else if (count === 1) {
    btn.textContent = "Download 1 Clip";
  } else {
    btn.textContent = `Download ${count} Clips`;
  }
}

function startDownload() {
  const activeClips = state.clips.filter((c) => !c.removed);
  if (activeClips.length === 0) {
    return startFullDownload();
  }
  return startClipDownload();
}

function subscribeRuntimeEvents() {
  if (!window.runtime || !window.runtime.EventsOn) return;

  window.runtime.EventsOn("download:progress", (p) => {
    const box = document.getElementById("full-progress-box");
    box.classList.remove("hidden");
    const pct = Math.max(0, Math.min(100, Number(p.Percent || 0)));
    document.getElementById("full-progress-status").textContent = p.Status || "Downloading";
    document.getElementById("full-progress-pct").textContent = `${pct.toFixed(1)}%`;
    document.getElementById("full-progress-fill").style.width = `${pct}%`;
    document.getElementById("full-progress-meta").textContent =
      [p.Downloaded && p.Total ? `${p.Downloaded} / ${p.Total}` : "", p.Speed, p.ETA ? `ETA ${p.ETA}` : ""]
        .filter(Boolean)
        .join("  •  ");
  });

  window.runtime.EventsOn("clip:progress", async (evt) => {
    const idx = evt.clipIndex;
    const p = evt.progress || {};
    if (!state.clips[idx]) return;
    const pct = Math.max(0, Math.min(100, Number(p.Percent || 0)));
    const status = p.Status || "downloading";
    const done = status === "finished" || status === "stopped" || status === "skipped";
    state.clips[idx].showProgress = true;
    state.clips[idx].isActive = !done;
    state.clips[idx].progressPct = pct;
    state.clips[idx].progressText = `${status} ${pct.toFixed(1)}%${p.Speed ? ` (${p.Speed})` : ""}${p.ETA ? ` • ETA ${p.ETA}` : ""}`;

    if (status === "stopped" && !state.userCancelled) {
      state.clips[idx].removed = true;
      const row = document.querySelector(`[data-clip-row="${idx}"]`);
      if (row) row.remove();
      await promptCleanupClipArtifacts(idx);
      return;
    }

    const box = document.querySelector(`[data-clip-progress-box="${idx}"]`);
    if (box) box.classList.remove("hidden");
    const fill = document.querySelector(`[data-clip-fill="${idx}"]`);
    if (fill) fill.style.width = `${pct}%`;
    const el = document.querySelector(`[data-clip-progress="${idx}"]`);
    if (el) el.textContent = state.clips[idx].progressText;
    const stopBtn = document.querySelector(`[data-clip-stop="${idx}"]`);
    if (stopBtn) stopBtn.classList.toggle("hidden", done);
  });

  window.runtime.EventsOn("update:progress", (p) => {
    if (!p) return;
    const box = document.getElementById("update-progress-box");
    box.classList.remove("hidden");
    const pct = Math.max(0, Math.min(100, Number(p.percent || 0)));
    document.getElementById("update-progress-status").textContent = p.status || "Updating...";
    document.getElementById("update-progress-pct").textContent = `${pct.toFixed(1)}%`;
    document.getElementById("update-progress-fill").style.width = `${pct}%`;
    const meta = p.totalBytes > 0
      ? `${formatBytes(p.downloadedBytes)} / ${formatBytes(p.totalBytes)}`
      : (p.downloadedBytes > 0 ? formatBytes(p.downloadedBytes) : "");
    document.getElementById("update-progress-meta").textContent = meta;
  });
}

// --- Dependency Check ---
async function refreshDependencies() {
  const api = appAPI();
  if (!api) return;

  const banner = document.getElementById("deps-banner");
  const title = document.getElementById("deps-banner-title");
  const details = document.getElementById("deps-banner-details");
  const settingsList = document.getElementById("settings-deps-list");

  try {
    const status = await api.CheckDependencies();
    if (status.allAvailable) {
      banner.className = "deps-banner ok hidden";
    } else {
      banner.className = "deps-banner warn";
      title.textContent = "Missing required dependencies";
      const missingHtml = [status.ytdlp, status.ffmpeg]
        .filter((d) => !d.available)
        .map((d) => `${escapeHtml(d.name)} — run <code>${escapeHtml(d.installHint)}</code>`)
        .join("  |  ");
      details.innerHTML = missingHtml;
    }

    settingsList.innerHTML = [status.ytdlp, status.ffmpeg]
      .map((d) => `
        <div class="dep-item">
          <div>
            <strong>${escapeHtml(d.name)}</strong>
            <div class="field-help">${d.available ? escapeHtml(d.path) : escapeHtml(d.error || "Not found")}</div>
          </div>
          <span class="${d.available ? "clip-valid" : "clip-invalid"}">
            ${d.available ? `v${escapeHtml(d.version)}` : escapeHtml(d.installHint)}
          </span>
        </div>
      `)
      .join("");
  } catch (err) {
    banner.className = "deps-banner warn";
    title.textContent = "Dependency check failed";
    details.textContent = String(err);
  }
}

// --- Folder Picker ---
async function chooseFolder() {
  const api = appAPI();
  if (!api) return;
  try {
    const selected = await api.SelectDownloadDir(state.outputDir);
    if (selected) setOutputDir(selected);
  } catch (err) {
    console.error("Folder picker error:", err);
  }
}

// --- Fetch Video Info ---
async function fetchVideoInfo() {
  const api = appAPI();
  const url = document.getElementById("video-url-input").value.trim();
  const errEl = document.getElementById("video-info-error");
  const card = document.getElementById("video-info-card");
  errEl.classList.add("hidden");

  if (!url || !isValidHttpUrl(url)) {
    errEl.textContent = "Please enter a valid YouTube URL (starting with http:// or https://).";
    errEl.classList.remove("hidden");
    return;
  }

  const btn = document.getElementById("fetch-info-btn");
  btn.disabled = true;
  btn.textContent = "Fetching...";
  try {
    const info = await api.FetchVideoInfo(url);
    state.videoInfo = info;
    document.getElementById("meta-title").textContent = info.title || "(Untitled)";
    document.getElementById("meta-channel").textContent = info.channel || info.uploader || "-";
    document.getElementById("meta-duration").textContent = formatDuration(info.duration);
    document.getElementById("meta-date").textContent = info.upload_date || "-";
    card.classList.remove("hidden");
    await validateAllClips();
  } catch (err) {
    errEl.textContent = `Could not fetch video info: ${err}`;
    errEl.classList.remove("hidden");
  } finally {
    btn.disabled = false;
    btn.textContent = "Fetch Info";
  }
}

// --- Full Video Download ---
async function startFullDownload() {
  if (state.isDownloading) return;
  const api = appAPI();
  const url = document.getElementById("video-url-input").value.trim();
  const resultEl = document.getElementById("full-result-banner");
  resultEl.classList.add("hidden");
  document.getElementById("clips-summary-box").classList.add("hidden");

  if (!url || !isValidHttpUrl(url)) {
    showBanner(resultEl, "error", "Please enter a valid video URL above (starting with http:// or https://).");
    return;
  }

  const req = {
    url,
    outputDir: state.outputDir,
    name: document.getElementById("full-name-input").value.trim(),
    videoTitle: state.videoInfo?.title || "",
    videoId: state.videoInfo?.id || "",
    maxHeight: Number(document.getElementById("opt-quality-select").value) || 0,
    mergeFormat: document.getElementById("opt-format-select").value,
    audioOnly: document.getElementById("opt-audio-only").checked,
    audioFormat: document.getElementById("opt-audio-format").value,
    forceOverwrite: false,
  };

  try {
    const conflict = await api.CheckFullVideoConflict(req);
    if (conflict && conflict.exists) {
      const choice = await showFullConflictModal(conflict);
      if (!choice) return;
      req.forceOverwrite = true;
    }
  } catch (err) {
    // If metadata check fails, let the main download surface the error cleanly.
  }

  state.userCancelled = false;
  setDownloading(true, "full");
  document.getElementById("full-progress-box").classList.remove("hidden");
  document.getElementById("full-progress-fill").style.width = "0%";
  document.getElementById("full-progress-pct").textContent = "0%";
  document.getElementById("full-progress-status").textContent = "Starting download...";

  try {
    await api.DownloadFullVideo(req);
    document.getElementById("full-progress-fill").style.width = "100%";
    document.getElementById("full-progress-pct").textContent = "100%";
    document.getElementById("full-progress-status").textContent = "Finished";
    showBanner(resultEl, "success", `Saved to ${state.outputDir}`);
  } catch (err) {
    if (state.userCancelled) {
      resetFullProgressUI();
      showBanner(resultEl, "error", "Download stopped.");
    } else {
      showBanner(resultEl, "error", `Download failed: ${err}`);
    }
  } finally {
    setDownloading(false, "full");
    if (state.userCancelled) {
      await promptCleanupArtifacts();
    }
  }
}

// --- Multi-Clip Builder & Download ---
function renderClips() {
  const list = document.getElementById("clip-list");
  list.innerHTML = "";

  const activeCount = state.clips.filter((c) => !c.removed).length;
  document.getElementById("clip-specific-options").classList.toggle("hidden", activeCount === 0);
  document.getElementById("full-name-group").classList.toggle("hidden", activeCount > 0);
  updateDownloadButtonLabel();

  state.clips.forEach((clip, idx) => {
    if (clip.removed) return;
    const row = document.createElement("div");
    row.className = "clip-row";
    row.dataset.clipRow = String(idx);

    const v = clip.validation;
    const validationHtml = !v
      ? `<span class="hint">Enter Start and End timestamps</span>`
      : v.valid
        ? `<span class="clip-valid">&#10003; Valid (${formatDuration(v.endSec - v.startSec)})</span>`
        : `<span class="clip-invalid">&#10007; ${escapeHtml(v.error)}</span>`;

    row.innerHTML = `
      <div class="clip-row-inputs">
        <span class="clip-index">#${idx + 1}</span>
        <input type="text" data-field="start" value="${escapeHtml(clip.start)}" placeholder="Start (00:10)" />
        <input type="text" data-field="end" value="${escapeHtml(clip.end)}" placeholder="End (01:25)" />
        <input type="text" data-field="name" value="${escapeHtml(clip.name)}" placeholder="Optional clip name (blank = auto)" />
        <button class="btn btn-secondary btn-sm" data-action="prefill" type="button" title="Pre-fill from video title">Title</button>
        <button class="btn btn-danger btn-sm ${clip.isActive ? "" : "hidden"}" data-action="stop" data-clip-stop="${idx}" type="button">Stop</button>
        <button class="btn btn-danger btn-sm ${clip.isActive ? "hidden" : ""}" data-action="remove" type="button" ${state.isDownloading ? "disabled" : ""}>Remove</button>
      </div>
      <div class="clip-row-status">
        <span data-clip-validation="${idx}">${validationHtml}</span>
        <span class="clip-progress-text" data-clip-progress="${idx}">${escapeHtml(clip.progressText || "")}</span>
      </div>
      <div class="progress-track clip-progress-track ${clip.showProgress ? "" : "hidden"}" data-clip-progress-box="${idx}">
        <div class="progress-fill" data-clip-fill="${idx}" style="width: ${Number(clip.progressPct || 0)}%"></div>
      </div>
    `;

    row.querySelector('[data-field="start"]').addEventListener("input", (e) => {
      state.clips[idx].start = e.target.value;
      validateSingleClip(idx);
    });
    row.querySelector('[data-field="end"]').addEventListener("input", (e) => {
      state.clips[idx].end = e.target.value;
      validateSingleClip(idx);
    });
    row.querySelector('[data-field="name"]').addEventListener("input", (e) => {
      state.clips[idx].name = e.target.value;
    });
    row.querySelector('[data-action="prefill"]').addEventListener("click", () => {
      if (state.videoInfo?.title) {
        state.clips[idx].name = `${state.videoInfo.title} - Clip ${idx + 1}`;
        renderClips();
      }
    });
    row.querySelector('[data-action="stop"]').addEventListener("click", async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      btn.textContent = "Stopping...";
      state.clipStoppedAny = true;
      const api = appAPI();
      if (api) await api.CancelClip(idx);
    });
    row.querySelector('[data-action="remove"]').addEventListener("click", () => {
      state.clips.splice(idx, 1);
      applyDuplicateClipCheck();
      renderClips();
    });

    list.appendChild(row);
  });
}

async function validateSingleClip(idx) {
  const api = appAPI();
  const clip = state.clips[idx];
  if (!api || !clip || clip.removed) return;

  if (!clip.start.trim() || !clip.end.trim()) {
    clip.validation = null;
    updateClipValidationUI(idx);
    return;
  }

  const duration = state.videoInfo?.duration || 0;
  try {
    clip.validation = await api.ValidateClip(clip.start, clip.end, duration);
  } catch (err) {
    clip.validation = { valid: false, error: String(err) };
  }
  applyDuplicateClipCheck();
  state.clips.forEach((_, i) => updateClipValidationUI(i));
}

async function validateAllClips() {
  const api = appAPI();
  if (!api) return;
  const duration = state.videoInfo?.duration || 0;
  for (let i = 0; i < state.clips.length; i++) {
    const clip = state.clips[i];
    if (clip.removed) continue;
    if (!clip.start.trim() || !clip.end.trim()) {
      clip.validation = null;
      continue;
    }
    try {
      clip.validation = await api.ValidateClip(clip.start, clip.end, duration);
    } catch (err) {
      clip.validation = { valid: false, error: String(err) };
    }
  }
  applyDuplicateClipCheck();
  state.clips.forEach((_, i) => updateClipValidationUI(i));
}

function applyDuplicateClipCheck() {
  const seen = new Map();
  for (let i = 0; i < state.clips.length; i++) {
    const c = state.clips[i];
    if (c.removed || !c.validation) continue;
    if (c.validation.isDuplicate) {
      // Re-validate raw range when an earlier duplicate was edited/removed.
      c.validation = { valid: true, startSec: c.validation.startSec, endSec: c.validation.endSec };
    }
    if (!c.validation.valid) continue;
    const key = `${c.validation.startSec}:${c.validation.endSec}`;
    if (seen.has(key)) {
      c.validation = {
        valid: false,
        isDuplicate: true,
        startSec: c.validation.startSec,
        endSec: c.validation.endSec,
        error: `Duplicate timestamp range (same as Clip #${seen.get(key) + 1})`,
      };
    } else {
      seen.set(key, i);
    }
  }
}

function updateClipValidationUI(idx) {
  const el = document.querySelector(`[data-clip-validation="${idx}"]`);
  const clip = state.clips[idx];
  if (!el || !clip) return;

  const v = clip.validation;
  if (!v) {
    el.innerHTML = `<span class="hint">Enter Start and End timestamps</span>`;
  } else if (v.valid) {
    el.innerHTML = `<span class="clip-valid">&#10003; Valid (${formatDuration(v.endSec - v.startSec)})</span>`;
  } else {
    el.innerHTML = `<span class="clip-invalid">&#10007; ${escapeHtml(v.error)}</span>`;
  }
}

async function startClipDownload() {
  if (state.isDownloading) return;
  const api = appAPI();
  const url = document.getElementById("video-url-input").value.trim();
  const summaryBox = document.getElementById("clips-summary-box");
  summaryBox.classList.add("hidden");
  document.getElementById("full-result-banner").classList.add("hidden");
  resetFullProgressUI();

  if (!url || !isValidHttpUrl(url)) {
    summaryBox.innerHTML = `<span class="clip-invalid">Please enter a valid video URL above (starting with http:// or https://).</span>`;
    summaryBox.classList.remove("hidden");
    return;
  }

  if (state.clips.length === 0) {
    summaryBox.innerHTML = `<span class="clip-invalid">Please add at least one clip before downloading.</span>`;
    summaryBox.classList.remove("hidden");
    return;
  }

  await validateAllClips();
  for (let i = 0; i < state.clips.length; i++) {
    const c = state.clips[i];
    if (!c.start.trim() || !c.end.trim()) {
      summaryBox.innerHTML = `<span class="clip-invalid">Clip #${i + 1} is missing Start or End timestamps. Fill it in or remove the empty row.</span>`;
      summaryBox.classList.remove("hidden");
      return;
    }
    if (c.validation && !c.validation.valid) {
      summaryBox.innerHTML = `<span class="clip-invalid">Clip #${i + 1}: ${escapeHtml(c.validation.error)}</span>`;
      summaryBox.classList.remove("hidden");
      return;
    }
  }

  const req = {
    url,
    outputDir: state.outputDir,
    title: state.videoInfo?.title || "",
    maxHeight: Number(document.getElementById("opt-quality-select").value) || 0,
    mergeFormat: document.getElementById("opt-format-select").value,
    duration: state.videoInfo?.duration || 0,
    paddingSeconds: Number(document.getElementById("clip-padding").value) || 0,
    forceKeyframes: document.getElementById("clip-force-keyframes").checked,
    audioOnly: document.getElementById("opt-audio-only").checked,
    audioFormat: document.getElementById("opt-audio-format").value,
    forceOverwrite: false,
    clips: state.clips.map((c) => ({ start: c.start, end: c.end, name: c.name, skip: false })),
  };

  try {
    const conflicts = await api.CheckClipConflicts(req);
    if (conflicts && conflicts.length > 0) {
      const decision = await showClipConflictsModal(conflicts);
      if (!decision) return;
      req.forceOverwrite = true;
      conflicts.forEach((c) => {
        if (decision[c.index] === "skip" && req.clips[c.index]) {
          req.clips[c.index].skip = true;
        }
      });
      if (req.clips.every((c) => c.skip)) {
        summaryBox.innerHTML = `<span class="hint">All clips were skipped.</span>`;
        summaryBox.classList.remove("hidden");
        return;
      }
    }
  } catch (err) {
    // Proceed to DownloadClips if pre-check metadata fetch fails.
  }

  state.userCancelled = false;
  state.clipStoppedAny = false;
  state.clips.forEach((c, idx) => {
    const skipped = Boolean(req.clips[idx]?.skip);
    c.showProgress = true;
    c.isActive = !skipped;
    c.progressPct = 0;
    c.progressText = skipped ? "Skipped" : "Queued...";
  });
  renderClips();
  setDownloading(true, "clips");

  try {
    const results = await api.DownloadClips(req);

    const succeeded = results.filter((r) => r.success).length;
    const skipped = results.filter((r) => r.skipped).length;
    const stopped = results.filter((r) => r.stopped).length;
    const failed = results.length - succeeded - skipped - stopped;

    results.forEach((r) => {
      if (state.clips[r.index]) {
        state.clips[r.index].showProgress = true;
        state.clips[r.index].isActive = false;
        state.clips[r.index].progressPct = r.success ? 100 : 0;
        state.clips[r.index].progressText = r.skipped
          ? "Skipped"
          : r.stopped
            ? "Stopped"
            : r.success
              ? "Done (100%)"
              : "Failed";
      }
    });
    state.clips = state.clips.filter((c) => !c.removed);
    renderClips();

    summaryBox.innerHTML = `
      <div><strong>Batch complete:</strong> ${succeeded} succeeded, ${skipped} skipped, ${stopped} stopped, ${failed} failed</div>
      ${results.map((r) => `
        <div class="summary-item">
          <strong>Clip #${r.index + 1} (${escapeHtml(r.start)} - ${escapeHtml(r.end)}):</strong>
          ${r.skipped
            ? `<span class="hint">Skipped (already exists)</span>`
            : r.stopped
              ? `<span class="hint">Stopped by user</span>`
              : r.success
                ? `<span class="clip-valid">Saved to ${escapeHtml(r.outputPath)}</span>`
                : `<span class="clip-invalid">${escapeHtml(r.error)}</span>`}
        </div>
      `).join("")}
    `;
    summaryBox.classList.remove("hidden");
  } catch (err) {
    state.clips.forEach((c) => { c.isActive = false; });
    state.clips = state.clips.filter((c) => !c.removed);
    renderClips();
    if (state.userCancelled) {
      summaryBox.innerHTML = `<span class="clip-invalid">Download stopped by user.</span>`;
    } else {
      summaryBox.innerHTML = `<span class="clip-invalid">Batch error: ${escapeHtml(String(err))}</span>`;
    }
    summaryBox.classList.remove("hidden");
  } finally {
    setDownloading(false, "clips");
    renderClips();
    if (state.userCancelled) {
      await promptCleanupArtifacts();
    }
  }
}

async function cancelActiveDownload() {
  const api = appAPI();
  state.userCancelled = true;
  const btn = document.getElementById("cancel-btn");
  if (btn && !btn.classList.contains("hidden")) {
    btn.disabled = true;
    btn.textContent = "Stopping...";
  }
  if (api) await api.CancelDownloads();
}

async function promptCleanupArtifacts() {
  const api = appAPI();
  if (!api) return;

  try {
    const artifacts = await api.ListSessionArtifacts();
    if (!artifacts || artifacts.length === 0) return;

    const shouldDelete = await showCleanupModal(artifacts);
    if (shouldDelete) {
      await api.DeleteSessionArtifacts(artifacts);
    }
  } catch (err) {
    console.error("Cleanup error:", err);
  }
}

async function promptCleanupClipArtifacts(clipIndex) {
  const api = appAPI();
  if (!api) return;

  try {
    const artifacts = await api.ListClipArtifacts(clipIndex);
    if (!artifacts || artifacts.length === 0) return;

    const shouldDelete = await showCleanupModal(artifacts);
    if (shouldDelete) {
      await api.DeleteSessionArtifacts(artifacts);
    }
  } catch (err) {
    console.error("Clip cleanup error:", err);
  }
}

function showCleanupModal(artifacts) {
  return new Promise((resolve) => {
    const modal = document.getElementById("conflict-modal");
    const title = document.getElementById("conflict-modal-title");
    const desc = document.getElementById("conflict-modal-desc");
    const list = document.getElementById("conflict-modal-list");
    const cancelBtn = document.getElementById("conflict-cancel-btn");
    const replaceAllBtn = document.getElementById("conflict-replace-all-btn");
    const confirmBtn = document.getElementById("conflict-confirm-btn");

    title.textContent = "Remove Partial / Created Files?";
    desc.textContent = `Download was stopped. Remove ${artifacts.length} file(s) created during this download?`;
    list.innerHTML = artifacts.map((p) => `
      <div class="conflict-item">
        <div class="conflict-item-info">
          <div class="conflict-item-name">${escapeHtml(p)}</div>
        </div>
      </div>
    `).join("");
    list.classList.remove("hidden");
    replaceAllBtn.classList.add("hidden");
    cancelBtn.textContent = "Keep Files";
    confirmBtn.textContent = "Delete Files";
    modal.classList.remove("hidden");

    const cleanup = (val) => {
      modal.classList.add("hidden");
      cancelBtn.textContent = "Cancel";
      cancelBtn.onclick = null;
      confirmBtn.onclick = null;
      resolve(val);
    };

    cancelBtn.onclick = () => cleanup(false);
    confirmBtn.onclick = () => cleanup(true);
  });
}

function resetForNewVideo() {
  if (state.isDownloading) return;
  state.videoInfo = null;
  document.getElementById("video-url-input").value = "";
  document.getElementById("video-info-card").classList.add("hidden");
  document.getElementById("video-info-error").classList.add("hidden");

  document.getElementById("full-name-input").value = "";
  document.getElementById("full-result-banner").classList.add("hidden");
  resetFullProgressUI();

  state.clips = [];
  document.getElementById("clips-summary-box").classList.add("hidden");
  renderClips();
  if (thumbnailModule) {
    thumbnailModule.reset();
  }
}

function resetFullProgressUI() {
  document.getElementById("full-progress-box").classList.add("hidden");
  document.getElementById("full-progress-fill").style.width = "0%";
  document.getElementById("full-progress-pct").textContent = "0%";
  document.getElementById("full-progress-status").textContent = "";
  document.getElementById("full-progress-meta").textContent = "";
}

function setDownloading(active, mode) {
  state.isDownloading = active;
  document.getElementById("download-btn").disabled = active;
  document.getElementById("add-clip-btn").disabled = active;
  const btn = document.getElementById("cancel-btn");
  btn.classList.toggle("hidden", !active);
  btn.disabled = false;
  btn.textContent = mode === "full" ? "Stop Download" : "Stop All";
}

// --- Conflict Alert Modal ---
function showFullConflictModal(conflict) {
  return new Promise((resolve) => {
    const modal = document.getElementById("conflict-modal");
    const title = document.getElementById("conflict-modal-title");
    const desc = document.getElementById("conflict-modal-desc");
    const list = document.getElementById("conflict-modal-list");
    const cancelBtn = document.getElementById("conflict-cancel-btn");
    const replaceAllBtn = document.getElementById("conflict-replace-all-btn");
    const confirmBtn = document.getElementById("conflict-confirm-btn");

    title.textContent = "File Already Exists";
    desc.textContent = `"${conflict.filename}" already exists in ${state.outputDir}. Do you want to replace it?`;
    list.classList.add("hidden");
    list.innerHTML = "";
    replaceAllBtn.classList.add("hidden");
    confirmBtn.textContent = "Replace File";
    modal.classList.remove("hidden");

    const cleanup = (val) => {
      modal.classList.add("hidden");
      cancelBtn.onclick = null;
      confirmBtn.onclick = null;
      resolve(val);
    };
    cancelBtn.onclick = () => cleanup(false);
    confirmBtn.onclick = () => cleanup(true);
  });
}

function showClipConflictsModal(conflicts) {
  return new Promise((resolve) => {
    const modal = document.getElementById("conflict-modal");
    const title = document.getElementById("conflict-modal-title");
    const desc = document.getElementById("conflict-modal-desc");
    const list = document.getElementById("conflict-modal-list");
    const cancelBtn = document.getElementById("conflict-cancel-btn");
    const replaceAllBtn = document.getElementById("conflict-replace-all-btn");
    const confirmBtn = document.getElementById("conflict-confirm-btn");

    title.textContent = "Existing Clip Files Found";
    desc.textContent = `${conflicts.length} clip file(s) already exist at the destination. Choose Replace or Skip for each clip:`;
    list.innerHTML = conflicts.map((c) => `
      <div class="conflict-item">
        <div class="conflict-item-info">
          <strong>Clip #${c.index + 1} (${escapeHtml(c.start)} - ${escapeHtml(c.end)})</strong>
          <div class="conflict-item-name">${escapeHtml(c.filename)}</div>
        </div>
        <select data-conflict-idx="${c.index}">
          <option value="replace" selected>Replace</option>
          <option value="skip">Skip</option>
        </select>
      </div>
    `).join("");
    list.classList.remove("hidden");
    replaceAllBtn.classList.remove("hidden");
    confirmBtn.textContent = "Continue";
    modal.classList.remove("hidden");

    const cleanup = (val) => {
      modal.classList.add("hidden");
      cancelBtn.onclick = null;
      replaceAllBtn.onclick = null;
      confirmBtn.onclick = null;
      resolve(val);
    };

    cancelBtn.onclick = () => cleanup(null);
    replaceAllBtn.onclick = () => {
      const map = {};
      conflicts.forEach((c) => { map[c.index] = "replace"; });
      cleanup(map);
    };
    confirmBtn.onclick = () => {
      const map = {};
      list.querySelectorAll("select[data-conflict-idx]").forEach((sel) => {
        map[Number(sel.dataset.conflictIdx)] = sel.value;
      });
      cleanup(map);
    };
  });
}

// --- App Updates ---
async function checkForUpdates() {
  const api = appAPI();
  if (!api || state.isUpdating) return;

  const checkBtn = document.getElementById("check-updates-btn");
  const banner = document.getElementById("update-status-banner");
  const box = document.getElementById("update-available-box");
  const progressBox = document.getElementById("update-progress-box");

  checkBtn.disabled = true;
  checkBtn.textContent = "Checking...";
  banner.classList.add("hidden");
  box.classList.add("hidden");
  progressBox.classList.add("hidden");

  try {
    const info = await api.CheckForUpdates();
    state.updateInfo = info;
    if (info.currentVersion) {
      document.getElementById("app-version-label").textContent = info.currentVersion;
    }

    if (!info.updateAvailable) {
      const msg = info.latestVersion
        ? `You're up to date (${info.currentVersion}).`
        : `No updates available (${info.currentVersion}).`;
      showBanner(banner, "success", msg);
      return;
    }

    document.getElementById("update-version-title").textContent =
      `${info.latestVersion} available (current: ${info.currentVersion})`;
    const sizeText = info.assetSize > 0 ? ` • ${formatBytes(info.assetSize)}` : "";
    document.getElementById("update-asset-meta").textContent = `${info.assetName || "Windows executable"}${sizeText}`;

    const notesEl = document.getElementById("update-release-notes");
    const notes = String(info.releaseNotes || "").trim();
    if (notes) {
      notesEl.textContent = notes;
      notesEl.classList.remove("hidden");
    } else {
      notesEl.textContent = "";
      notesEl.classList.add("hidden");
    }

    document.getElementById("update-open-release-btn").classList.toggle("hidden", !info.releaseUrl);
    box.classList.remove("hidden");
  } catch (err) {
    showBanner(banner, "error", `Update check failed: ${formatError(err)}`);
  } finally {
    checkBtn.disabled = false;
    checkBtn.textContent = "Check for Updates";
  }
}

async function applyAvailableUpdate() {
  const api = appAPI();
  if (!api || !state.updateInfo || state.isUpdating) return;

  const banner = document.getElementById("update-status-banner");
  if (state.isDownloading) {
    showBanner(banner, "error", "Please wait for active downloads to finish or stop them before updating.");
    return;
  }

  const checkBtn = document.getElementById("check-updates-btn");
  const applyBtn = document.getElementById("apply-update-btn");
  const releaseBtn = document.getElementById("update-open-release-btn");
  const progressBox = document.getElementById("update-progress-box");

  state.isUpdating = true;
  checkBtn.disabled = true;
  applyBtn.disabled = true;
  releaseBtn.disabled = true;
  applyBtn.textContent = "Updating...";
  banner.classList.add("hidden");
  document.getElementById("update-progress-status").textContent = "Starting update...";
  document.getElementById("update-progress-pct").textContent = "0%";
  document.getElementById("update-progress-fill").style.width = "0%";
  document.getElementById("update-progress-meta").textContent = "";
  progressBox.classList.remove("hidden");

  try {
    await api.ApplyUpdate({
      downloadUrl: state.updateInfo.downloadUrl,
      sha256: state.updateInfo.sha256 || "",
      totalBytes: state.updateInfo.assetSize || 0,
    });
  } catch (err) {
    state.isUpdating = false;
    checkBtn.disabled = false;
    applyBtn.disabled = false;
    releaseBtn.disabled = false;
    applyBtn.textContent = "Update & Restart";
    progressBox.classList.add("hidden");
    showBanner(banner, "error", `Update failed: ${formatError(err)}`);
  }
}

async function openUpdateReleasePage() {
  const api = appAPI();
  const url = state.updateInfo && state.updateInfo.releaseUrl;
  if (!api || !url) return;
  try {
    await api.OpenExternalURL(url);
  } catch (err) {
    showBanner(document.getElementById("update-status-banner"), "error", `Could not open release page: ${formatError(err)}`);
  }
}

// --- Helpers ---
function isValidHttpUrl(str) {
  return /^https?:\/\/\S+$/i.test(String(str || "").trim());
}

function showBanner(el, type, msg) {
  el.className = `result-banner ${type}`;
  el.textContent = msg;
  el.classList.remove("hidden");
}

function formatDuration(sec) {
  const total = Math.max(0, Math.round(Number(sec) || 0));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const pad = (n) => String(n).padStart(2, "0");
  return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

function formatError(err) {
  const msg = err && typeof err === "object" && err.message ? err.message : String(err ?? "Unknown error");
  return msg.replace(/^Error:\s*/i, "");
}

function formatBytes(bytes) {
  const n = Number(bytes) || 0;
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB"];
  let val = n / 1024;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(1)} ${units[idx]}`;
}

function escapeHtml(str) {
  return String(str ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}
