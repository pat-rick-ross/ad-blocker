"use strict";

const api = globalThis.browser ?? globalThis.chrome;

const globalToggle = document.getElementById("global-toggle");
const statusPill = document.getElementById("status-pill");
const siteHostEl = document.getElementById("site-host");
const siteToggleBtn = document.getElementById("site-toggle-btn");
const reloadBanner = document.getElementById("reload-banner");
const reloadTabBtn = document.getElementById("reload-tab-btn");
const statTabEl = document.getElementById("stat-tab");
const statYtEl = document.getElementById("stat-yt");
const statTotalEl = document.getElementById("stat-total");
const customBlockForm = document.getElementById("custom-block-form");
const customDomainInput = document.getElementById("custom-domain-input");
const formErrorEl = document.getElementById("form-error");
const customBlocksList = document.getElementById("custom-blocks-list");
const allowlistEl = document.getElementById("allowlist");
const allowlistEmptyEl = document.getElementById("allowlist-empty");
const resetStatsBtn = document.getElementById("reset-stats-btn");

let activeTab = null;
let activeHost = "";

function normalizeHost(input) {
  if (!input || typeof input !== "string") return "";
  let host = input.trim().toLowerCase();
  host = host.replace(/^https?:\/\//, "").split("/")[0].split(":")[0];
  host = host.replace(/^\*\./, "");
  if (!host || !/^[a-z0-9.-]+$/.test(host) || !host.includes(".")) {
    return "";
  }
  return host;
}

function extractHostFromUrl(rawUrl) {
  try {
    const u = new URL(rawUrl);
    if (u.protocol !== "http:" && u.protocol !== "https:") return "";
    return u.hostname.toLowerCase();
  } catch {
    return "";
  }
}

function showReloadHint() {
  if (activeTab?.id) {
    reloadBanner.classList.remove("hidden");
  }
}

function renderChips(container, items, onRemove) {
  container.innerHTML = "";
  for (const host of items) {
    const li = document.createElement("li");
    li.className = "chip";

    const label = document.createElement("span");
    label.textContent = host;

    const btn = document.createElement("button");
    btn.type = "button";
    btn.textContent = "×";
    btn.title = `Remove ${host}`;
    btn.addEventListener("click", () => onRemove(host));

    li.append(label, btn);
    container.appendChild(li);
  }
}

async function render() {
  const stored = await api.storage.local.get(["enabled", "allowlist", "customBlocks"]);
  const enabled = typeof stored.enabled === "boolean" ? stored.enabled : true;
  const allowlist = Array.isArray(stored.allowlist) ? stored.allowlist : [];
  const customBlocks = Array.isArray(stored.customBlocks) ? stored.customBlocks : [];

  globalToggle.checked = enabled;

  const isSiteAllowlisted = Boolean(activeHost && allowlist.includes(activeHost));
  if (!enabled) {
    statusPill.textContent = "Paused";
    statusPill.className = "pill pill-paused";
  } else if (isSiteAllowlisted) {
    statusPill.textContent = "Site Paused";
    statusPill.className = "pill pill-paused";
  } else {
    statusPill.textContent = "Active";
    statusPill.className = "pill pill-active";
  }

  if (activeHost) {
    siteHostEl.textContent = activeHost;
    siteToggleBtn.disabled = false;
    siteToggleBtn.textContent = isSiteAllowlisted ? "Resume on site" : "Pause on site";
  } else {
    siteHostEl.textContent = "Unsupported page";
    siteToggleBtn.disabled = true;
    siteToggleBtn.textContent = "Pause on site";
  }

  renderChips(customBlocksList, customBlocks, async (host) => {
    const next = customBlocks.filter((h) => h !== host);
    await api.storage.local.set({ customBlocks: next });
    showReloadHint();
    await render();
  });

  renderChips(allowlistEl, allowlist, async (host) => {
    const next = allowlist.filter((h) => h !== host);
    await api.storage.local.set({ allowlist: next });
    showReloadHint();
    await render();
  });
  allowlistEmptyEl.classList.toggle("hidden", allowlist.length > 0);

  const statsRes = await api.runtime.sendMessage({
    type: "GET_TAB_COUNT",
    tabId: activeTab?.id
  });
  statTabEl.textContent = String(statsRes?.tabBlocked ?? 0);
  statYtEl.textContent = String(statsRes?.stats?.youtubeAdsBlocked ?? 0);
  statTotalEl.textContent = String(statsRes?.stats?.totalBlocked ?? 0);
}

async function init() {
  const tabs = await api.tabs.query({ active: true, currentWindow: true });
  activeTab = tabs[0] || null;
  activeHost = activeTab?.url ? extractHostFromUrl(activeTab.url) : "";
  await render();
}

globalToggle.addEventListener("change", async () => {
  await api.storage.local.set({ enabled: globalToggle.checked });
  showReloadHint();
  await render();
});

siteToggleBtn.addEventListener("click", async () => {
  if (!activeHost) return;
  const stored = await api.storage.local.get(["allowlist"]);
  const allowlist = Array.isArray(stored.allowlist) ? stored.allowlist : [];
  const exists = allowlist.includes(activeHost);
  const next = exists
    ? allowlist.filter((h) => h !== activeHost)
    : [...allowlist, activeHost];
  await api.storage.local.set({ allowlist: next });
  showReloadHint();
  await render();
});

reloadTabBtn.addEventListener("click", async () => {
  if (activeTab?.id) {
    await api.tabs.reload(activeTab.id);
    window.close();
  }
});

customBlockForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  formErrorEl.classList.add("hidden");

  const host = normalizeHost(customDomainInput.value);
  if (!host) {
    formErrorEl.textContent = "Enter a valid domain like ads.example.com";
    formErrorEl.classList.remove("hidden");
    return;
  }

  const stored = await api.storage.local.get(["customBlocks"]);
  const customBlocks = Array.isArray(stored.customBlocks) ? stored.customBlocks : [];
  if (!customBlocks.includes(host)) {
    await api.storage.local.set({ customBlocks: [...customBlocks, host] });
    showReloadHint();
  }
  customDomainInput.value = "";
  await render();
});

resetStatsBtn.addEventListener("click", async () => {
  await api.runtime.sendMessage({ type: "RESET_STATS" });
  await render();
});

init();
