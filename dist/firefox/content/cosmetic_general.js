(() => {
  "use strict";

  const api = globalThis.browser ?? globalThis.chrome;

  function isHostAllowlisted(allowlist, hostname) {
    const h = (hostname || "").toLowerCase();
    return allowlist.some((entry) => {
      const e = String(entry || "").toLowerCase();
      return h === e || h.endsWith(`.${e}`);
    });
  }

  async function syncCosmeticState() {
    try {
      const data = await api.storage.local.get(["enabled", "allowlist"]);
      const enabled = typeof data.enabled === "boolean" ? data.enabled : true;
      const allowlist = Array.isArray(data.allowlist) ? data.allowlist : [];
      const disabled = !enabled || isHostAllowlisted(allowlist, location.hostname);
      const root = document.documentElement;
      if (root) {
        root.classList.toggle("ab-disabled", disabled);
      }
    } catch {
      // Default to enabled.
    }
  }

  syncCosmeticState();

  api.storage.onChanged.addListener((changes, areaName) => {
    if (areaName === "local" && (changes.enabled || changes.allowlist)) {
      syncCosmeticState();
    }
  });
})();
