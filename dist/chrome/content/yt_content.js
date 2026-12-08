(() => {
  "use strict";

  const api = globalThis.browser ?? globalThis.chrome;
  let paused = false;
  let savedMuted = null;
  let savedPlaybackRate = null;
  let lastAdCountedAt = 0;

  function isHostAllowlisted(allowlist, hostname) {
    const h = (hostname || "").toLowerCase();
    return allowlist.some((entry) => {
      const e = String(entry || "").toLowerCase();
      return h === e || h.endsWith(`.${e}`);
    });
  }

  function applyPauseState(isPausedNow) {
    paused = isPausedNow;
    const root = document.documentElement;
    if (!root) return;
    if (paused) {
      root.dataset.abPaused = "true";
      root.classList.add("ab-disabled");
    } else {
      delete root.dataset.abPaused;
      root.classList.remove("ab-disabled");
    }
  }

  async function refreshState() {
    try {
      const data = await api.storage.local.get(["enabled", "allowlist"]);
      const enabled = typeof data.enabled === "boolean" ? data.enabled : true;
      const allowlist = Array.isArray(data.allowlist) ? data.allowlist : [];
      const hostPaused = isHostAllowlisted(allowlist, location.hostname);
      applyPauseState(!enabled || hostPaused);
    } catch {
      applyPauseState(false);
    }
  }

  refreshState();

  api.storage.onChanged.addListener((changes, areaName) => {
    if (areaName === "local" && (changes.enabled || changes.allowlist)) {
      refreshState();
    }
  });

  // Bridge AD_PRUNED events from MAIN-world yt_main.js to background stats.
  window.addEventListener("message", (event) => {
    if (event.source !== window) return;
    const msg = event.data;
    if (msg && msg.source === "shieldflow-yt" && msg.type === "AD_PRUNED") {
      if (paused) return;
      api.runtime.sendMessage({ type: "YT_AD_BLOCKED", count: msg.count || 1 }).catch(() => {});
    }
  });

  // Fallback DOM/player ad skipper if an ad video still enters #movie_player.
  function handlePlayerAds() {
    if (paused) return;

    const player = document.getElementById("movie_player");
    const video = player?.querySelector("video.html5-main-video");

    const skipSelectors = [
      ".ytp-skip-ad-button",
      ".ytp-ad-skip-button",
      ".ytp-ad-skip-button-modern",
      ".ytp-ad-overlay-close-button"
    ];
    for (const sel of skipSelectors) {
      const btn = document.querySelector(sel);
      if (btn && btn.offsetParent !== null) {
        btn.click();
        reportSkippedAd();
      }
    }

    const adShowing =
      player &&
      (player.classList.contains("ad-showing") || player.classList.contains("ad-interrupting"));

    if (adShowing && video) {
      if (savedMuted === null) {
        savedMuted = video.muted;
        savedPlaybackRate = video.playbackRate;
      }
      video.muted = true;
      if (Number.isFinite(video.duration) && video.duration > 0) {
        video.currentTime = video.duration;
      } else {
        video.playbackRate = 16;
      }
      reportSkippedAd();
    } else if (!adShowing && video && savedMuted !== null) {
      video.muted = savedMuted;
      if (savedPlaybackRate && Number.isFinite(savedPlaybackRate)) {
        video.playbackRate = savedPlaybackRate;
      }
      savedMuted = null;
      savedPlaybackRate = null;
    }
  }

  function reportSkippedAd() {
    const now = Date.now();
    if (now - lastAdCountedAt < 1500) return;
    lastAdCountedAt = now;
    api.runtime.sendMessage({ type: "YT_AD_BLOCKED", count: 1 }).catch(() => {});
  }

  function startObserver() {
    const target = document.documentElement || document.body;
    if (!target) return;

    let scheduled = false;
    const observer = new MutationObserver(() => {
      if (paused || scheduled) return;
      scheduled = true;
      queueMicrotask(() => {
        scheduled = false;
        handlePlayerAds();
      });
    });

    observer.observe(target, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ["class"]
    });
  }

  if (document.documentElement) {
    startObserver();
  } else {
    document.addEventListener("DOMContentLoaded", startObserver, { once: true });
  }
})();
