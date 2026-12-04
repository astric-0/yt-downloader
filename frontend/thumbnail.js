/**
 * Standalone thumbnail downloader module bound to the Video Source card.
 * Keeps thumbnail state, visibility, and Wails calls isolated from app.js.
 */
export function initThumbnail({ state, appAPI, isValidHttpUrl, showBanner, formatError }) {
  const urlInput = document.getElementById("video-url-input");
  const bar = document.getElementById("thumbnail-action-bar");
  const formatSelect = document.getElementById("thumb-format-select");
  const downloadBtn = document.getElementById("download-thumb-btn");
  const resultBanner = document.getElementById("thumb-result-banner");

  if (!urlInput || !bar || !formatSelect || !downloadBtn || !resultBanner) {
    return { syncVisibility: () => {}, reset: () => {} };
  }

  let isFetchingThumb = false;

  function syncVisibility() {
    const hasUrl = urlInput.value.trim().length > 0;
    bar.classList.toggle("hidden", !hasUrl);
    if (!hasUrl) {
      resultBanner.classList.add("hidden");
      resultBanner.textContent = "";
    }
  }

  function reset() {
    resultBanner.classList.add("hidden");
    resultBanner.textContent = "";
    syncVisibility();
  }

  async function downloadThumbnail() {
    if (isFetchingThumb) return;
    const api = appAPI();
    if (!api) return;

    const url = urlInput.value.trim();
    resultBanner.classList.add("hidden");

    if (!url || !isValidHttpUrl(url)) {
      showBanner(resultBanner, "error", "Please enter a valid YouTube URL (starting with http:// or https://).");
      return;
    }

    isFetchingThumb = true;
    downloadBtn.disabled = true;
    formatSelect.disabled = true;
    downloadBtn.textContent = "Downloading...";

    try {
      const res = await api.DownloadThumbnail({
        url,
        outputDir: state.outputDir,
        format: formatSelect.value,
      });
      const label = res && res.filename ? `"${res.filename}"` : "thumbnail";
      showBanner(resultBanner, "success", `Saved ${label} to ${state.outputDir}`);
    } catch (err) {
      showBanner(resultBanner, "error", `Thumbnail download failed: ${formatError(err)}`);
    } finally {
      isFetchingThumb = false;
      downloadBtn.disabled = false;
      formatSelect.disabled = false;
      downloadBtn.textContent = "Download Thumbnail";
    }
  }

  urlInput.addEventListener("input", syncVisibility);
  downloadBtn.addEventListener("click", downloadThumbnail);

  syncVisibility();

  return { syncVisibility, reset };
}
