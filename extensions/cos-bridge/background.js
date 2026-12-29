const DEFAULTS = {
  gatewayUrl: "http://127.0.0.1:4817",
  token: "",
  budget: 4000,
  mode: "map"
};

function isLoopbackUrl(raw) {
  try {
    const u = new URL(raw);
    if (u.protocol !== "http:") return false;
    const h = u.hostname.toLowerCase();
    return h === "127.0.0.1" || h === "localhost" || h === "::1" || h === "[::1]";
  } catch {
    return false;
  }
}

async function getSettings() {
  const stored = await chrome.storage.local.get(Object.keys(DEFAULTS));
  return { ...DEFAULTS, ...stored };
}

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (!msg || msg.type !== "cos_fetch") return false;

  (async () => {
    const settings = await getSettings();
    const baseUrl = (msg.gatewayUrl || settings.gatewayUrl || DEFAULTS.gatewayUrl).replace(/\/+$/, "");
    const token = (msg.token !== undefined ? msg.token : settings.token || "").trim();

    if (!isLoopbackUrl(baseUrl)) {
      sendResponse({ ok: false, status: 0, error: "Gateway URL must use http://127.0.0.1, localhost, or [::1]." });
      return;
    }

    const reqPath = typeof msg.path === "string" && msg.path.startsWith("/") ? msg.path : "";
    if (!reqPath) {
      sendResponse({ ok: false, status: 0, error: "Invalid bridge path." });
      return;
    }

    const headers = { "Content-Type": "application/json" };
    if (token && reqPath !== "/health") {
      headers["Authorization"] = `Bearer ${token}`;
    }

    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 10000);
    try {
      const res = await fetch(baseUrl + reqPath, {
        method: msg.method || "GET",
        headers,
        body: msg.body ? JSON.stringify(msg.body) : undefined,
        signal: controller.signal
      });
      const text = await res.text();
      let data = null;
      try {
        data = text ? JSON.parse(text) : {};
      } catch {
        data = { raw: text };
      }
      if (!res.ok) {
        sendResponse({
          ok: false,
          status: res.status,
          error: (data && data.error) || `Bridge returned HTTP ${res.status}`,
          data
        });
        return;
      }
      sendResponse({ ok: true, status: res.status, data });
    } catch (err) {
      const message = err && err.name === "AbortError"
        ? "Bridge request timed out."
        : "Cannot reach local cos bridge. Run 'cos bridge' in your repo.";
      sendResponse({ ok: false, status: 0, error: message });
    } finally {
      clearTimeout(timer);
    }
  })();

  return true; // keep channel open for async response
});
