(() => {
  "use strict";

  const AD_KEYS = [
    "adPlacements",
    "playerAds",
    "adSlots",
    "adBreakHeartbeatParams",
    "adInfoRenderer"
  ];

  function isPaused() {
    return document.documentElement?.dataset?.abPaused === "true";
  }

  function notifyPruned(count) {
    if (count <= 0) return;
    try {
      window.postMessage({ source: "shieldflow-yt", type: "AD_PRUNED", count }, "*");
    } catch {
      // Ignore postMessage failures in restricted subframes.
    }
  }

  function pruneAdFields(obj) {
    if (!obj || typeof obj !== "object") return 0;
    let removed = 0;

    for (const key of AD_KEYS) {
      if (key in obj) {
        const val = obj[key];
        const hadAds = Array.isArray(val) ? val.length > 0 : Boolean(val);
        if (hadAds) removed++;
        if (Array.isArray(val)) {
          obj[key] = [];
        } else {
          delete obj[key];
        }
      }
    }

    if (obj.playerResponse && typeof obj.playerResponse === "object") {
      removed += pruneAdFields(obj.playerResponse);
    }

    if (Array.isArray(obj.onResponseReceivedEndpoints)) {
      for (const ep of obj.onResponseReceivedEndpoints) {
        removed += pruneAdFields(ep);
      }
    }

    return removed;
  }

  function isPlayerEndpoint(url) {
    if (!url) return false;
    const s = String(url);
    return (
      s.includes("/youtubei/v1/player") ||
      s.includes("/youtubei/v1/next") ||
      s.includes("/get_watch")
    );
  }

  // 1. Intercept window.ytInitialPlayerResponse assignment.
  let storedInitialPlayerResponse;
  try {
    const desc = Object.getOwnPropertyDescriptor(window, "ytInitialPlayerResponse");
    if (!desc || desc.configurable) {
      if (desc && "value" in desc && desc.value && !isPaused()) {
        const count = pruneAdFields(desc.value);
        notifyPruned(count);
        storedInitialPlayerResponse = desc.value;
      }
      Object.defineProperty(window, "ytInitialPlayerResponse", {
        configurable: true,
        enumerable: true,
        get() {
          return storedInitialPlayerResponse;
        },
        set(val) {
          if (val && typeof val === "object" && !isPaused()) {
            const count = pruneAdFields(val);
            notifyPruned(count);
          }
          storedInitialPlayerResponse = val;
        }
      });
    }
  } catch {
    // Fallback gracefully if property is non-configurable.
  }

  // 2. Patch Response.prototype.json to clean player API payloads.
  const origResponseJson = Response.prototype.json;
  Response.prototype.json = async function patchedJson() {
    const data = await origResponseJson.call(this);
    try {
      if (!isPaused() && isPlayerEndpoint(this.url) && data && typeof data === "object") {
        const count = pruneAdFields(data);
        notifyPruned(count);
      }
    } catch {
      // Never break legitimate response parsing.
    }
    return data;
  };

  // 3. Patch window.fetch in case YouTube reads response.text() + JSON.parse().
  const origFetch = window.fetch;
  window.fetch = async function patchedFetch(input, init) {
    const url = typeof input === "string" ? input : input?.url || "";
    const response = await origFetch.call(this, input, init);
    if (isPaused() || !isPlayerEndpoint(url)) {
      return response;
    }

    try {
      const contentType = response.headers.get("content-type") || "";
      if (!contentType.includes("application/json")) {
        return response;
      }
      const cloned = response.clone();
      const text = await cloned.text();
      const parsed = JSON.parse(text);
      const count = pruneAdFields(parsed);
      if (count === 0) {
        return response;
      }
      notifyPruned(count);
      const newHeaders = new Headers(response.headers);
      newHeaders.delete("content-length");
      return new Response(JSON.stringify(parsed), {
        status: response.status,
        statusText: response.statusText,
        headers: newHeaders
      });
    } catch {
      return response;
    }
  };

  // 4. Patch XMLHttpRequest for any legacy player endpoints.
  const origXHROpen = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function patchedOpen(method, url, ...rest) {
    this.__sfUrl = url;
    return origXHROpen.call(this, method, url, ...rest);
  };

  const origXHRSend = XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.send = function patchedSend(...args) {
    if (isPlayerEndpoint(this.__sfUrl)) {
      this.addEventListener("readystatechange", () => {
        if (this.readyState !== 4 || isPaused()) return;
        try {
          if (this.responseType === "" || this.responseType === "text") {
            const parsed = JSON.parse(this.responseText);
            const count = pruneAdFields(parsed);
            if (count > 0) {
              notifyPruned(count);
              const cleaned = JSON.stringify(parsed);
              Object.defineProperty(this, "responseText", { get: () => cleaned });
              Object.defineProperty(this, "response", { get: () => cleaned });
            }
          }
        } catch {
          // Ignore non-JSON payloads.
        }
      });
    }
    return origXHRSend.apply(this, args);
  };
})();
