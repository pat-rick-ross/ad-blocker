"use strict";

const api = globalThis.browser ?? globalThis.chrome;

const STATIC_RULESETS = ["general_ads", "youtube_ads"];
const ALLOWLIST_ID_BASE = 100000;
const CUSTOM_BLOCK_ID_BASE = 200000;

const DEFAULT_STATE = {
  enabled: true,
  allowlist: [],
  customBlocks: [],
  stats: {
    totalBlocked: 0,
    youtubeAdsBlocked: 0,
    tabCounts: {}
  }
};

const BLOCKABLE_RESOURCE_TYPES = [
  "script",
  "image",
  "xmlhttprequest",
  "sub_frame",
  "media",
  "ping",
  "other",
  "stylesheet",
  "font"
];

let syncQueue = Promise.resolve();
let statsQueue = Promise.resolve();

function enqueueSync(fn) {
  syncQueue = syncQueue.then(fn).catch((err) => {
    console.error("[ShieldFlow] sync error:", err);
  });
  return syncQueue;
}

function enqueueStats(fn) {
  statsQueue = statsQueue.then(fn).catch((err) => {
    console.error("[ShieldFlow] stats error:", err);
  });
  return statsQueue;
}

async function getState() {
  const stored = await api.storage.local.get(Object.keys(DEFAULT_STATE));
  return {
    enabled: typeof stored.enabled === "boolean" ? stored.enabled : DEFAULT_STATE.enabled,
    allowlist: Array.isArray(stored.allowlist) ? stored.allowlist : [],
    customBlocks: Array.isArray(stored.customBlocks) ? stored.customBlocks : [],
    stats: {
      totalBlocked: stored.stats?.totalBlocked ?? 0,
      youtubeAdsBlocked: stored.stats?.youtubeAdsBlocked ?? 0,
      tabCounts: stored.stats?.tabCounts ?? {}
    }
  };
}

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

async function syncDNRState() {
  const state = await getState();

  try {
    if (api.declarativeNetRequest.setExtensionActionOptions) {
      await api.declarativeNetRequest.setExtensionActionOptions({
        displayActionCountAsBadgeText: state.enabled
      });
    }
  } catch {
    // Ignore on browsers/versions that do not support setExtensionActionOptions.
  }

  if (state.enabled) {
    await api.declarativeNetRequest.updateEnabledRulesets({
      enableRulesetIds: STATIC_RULESETS,
      disableRulesetIds: []
    });
  } else {
    await api.declarativeNetRequest.updateEnabledRulesets({
      enableRulesetIds: [],
      disableRulesetIds: STATIC_RULESETS
    });
  }

  const existing = await api.declarativeNetRequest.getDynamicRules();
  const removeRuleIds = existing.map((r) => r.id);

  const addRules = [];
  if (state.enabled) {
    state.allowlist.forEach((rawHost, idx) => {
      const host = normalizeHost(rawHost);
      if (!host) return;
      addRules.push({
        id: ALLOWLIST_ID_BASE + idx,
        priority: 1000,
        action: { type: "allowAllRequests" },
        condition: {
          urlFilter: `||${host}^`,
          resourceTypes: ["main_frame", "sub_frame"]
        }
      });
    });

    state.customBlocks.forEach((rawHost, idx) => {
      const host = normalizeHost(rawHost);
      if (!host) return;
      addRules.push({
        id: CUSTOM_BLOCK_ID_BASE + idx,
        priority: 50,
        action: { type: "block" },
        condition: {
          urlFilter: `||${host}^`,
          resourceTypes: BLOCKABLE_RESOURCE_TYPES
        }
      });
    });
  }

  await api.declarativeNetRequest.updateDynamicRules({
    removeRuleIds,
    addRules
  });
}

async function recordBlock({ tabId, isYouTubeAd = false, count = 1 }) {
  const amount = Math.max(1, Number(count) || 1);
  const state = await getState();
  state.stats.totalBlocked += amount;
  if (isYouTubeAd) {
    state.stats.youtubeAdsBlocked += amount;
  }
  if (typeof tabId === "number" && tabId >= 0) {
    const key = String(tabId);
    state.stats.tabCounts[key] = (state.stats.tabCounts[key] || 0) + amount;
  }
  await api.storage.local.set({ stats: state.stats });
}

api.runtime.onInstalled.addListener(() => {
  enqueueSync(async () => {
    const current = await api.storage.local.get(null);
    const patch = {};
    if (typeof current.enabled !== "boolean") patch.enabled = true;
    if (!Array.isArray(current.allowlist)) patch.allowlist = [];
    if (!Array.isArray(current.customBlocks)) patch.customBlocks = [];
    if (!current.stats) patch.stats = DEFAULT_STATE.stats;
    if (Object.keys(patch).length > 0) {
      await api.storage.local.set(patch);
    }
    await syncDNRState();
  });
});

api.runtime.onStartup.addListener(() => {
  enqueueSync(syncDNRState);
});

api.storage.onChanged.addListener((changes, areaName) => {
  if (areaName !== "local") return;
  if (changes.enabled || changes.allowlist || changes.customBlocks) {
    enqueueSync(syncDNRState);
  }
});

if (api.declarativeNetRequest?.onRuleMatchedDebug) {
  api.declarativeNetRequest.onRuleMatchedDebug.addListener((info) => {
    if (info.rule?.action?.type === "allow" || info.rule?.action?.type === "allowAllRequests") {
      return;
    }
    const tabId = info.request?.tabId;
    enqueueStats(() => recordBlock({ tabId, isYouTubeAd: false, count: 1 }));
  });
}

api.tabs.onRemoved.addListener((tabId) => {
  enqueueStats(async () => {
    const state = await getState();
    const key = String(tabId);
    if (key in state.stats.tabCounts) {
      delete state.stats.tabCounts[key];
      await api.storage.local.set({ stats: state.stats });
    }
  });
});

api.tabs.onUpdated.addListener((tabId, changeInfo) => {
  if (changeInfo.status === "loading" && changeInfo.url) {
    enqueueStats(async () => {
      const state = await getState();
      const key = String(tabId);
      if (state.stats.tabCounts[key]) {
        state.stats.tabCounts[key] = 0;
        await api.storage.local.set({ stats: state.stats });
      }
    });
  }
});

api.runtime.onMessage.addListener((msg, sender, sendResponse) => {
  if (!msg || typeof msg.type !== "string") return;

  if (msg.type === "YT_AD_BLOCKED") {
    const tabId = sender?.tab?.id;
    enqueueStats(() =>
      recordBlock({
        tabId,
        isYouTubeAd: true,
        count: msg.count || 1
      })
    );
    return;
  }

  if (msg.type === "GET_TAB_COUNT") {
    (async () => {
      const state = await getState();
      const tabId = msg.tabId;
      let dnrCount = 0;
      if (api.declarativeNetRequest?.getMatchedRules && typeof tabId === "number") {
        try {
          const matched = await api.declarativeNetRequest.getMatchedRules({ tabId });
          dnrCount = matched?.rulesMatchedInfo?.length || 0;
        } catch {
          dnrCount = 0;
        }
      }
      const recorded = typeof tabId === "number" ? state.stats.tabCounts[String(tabId)] || 0 : 0;
      sendResponse({
        tabBlocked: Math.max(recorded, dnrCount),
        stats: state.stats
      });
    })();
    return true;
  }

  if (msg.type === "RESET_STATS") {
    enqueueStats(async () => {
      await api.storage.local.set({
        stats: { totalBlocked: 0, youtubeAdsBlocked: 0, tabCounts: {} }
      });
      sendResponse({ ok: true });
    });
    return true;
  }
});
