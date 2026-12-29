const DEFAULTS = {
  gatewayUrl: "http://127.0.0.1:4817",
  token: "",
  budget: 4000,
  mode: "map"
};

const urlEl = document.getElementById("gateway-url");
const tokenEl = document.getElementById("token");
const budgetEl = document.getElementById("budget");
const modeEl = document.getElementById("mode");
const pillEl = document.getElementById("status-pill");
const msgEl = document.getElementById("message");

function setStatus(ok, text, isErr = false) {
  pillEl.textContent = ok ? "online" : "offline";
  pillEl.className = ok ? "pill ok" : "pill off";
  msgEl.textContent = text || "";
  msgEl.className = isErr ? "msg err" : "msg";
}

async function checkConnection() {
  const gatewayUrl = (urlEl.value || DEFAULTS.gatewayUrl).trim();
  const token = tokenEl.value.trim();

  const health = await chrome.runtime.sendMessage({
    type: "cos_fetch",
    gatewayUrl,
    token,
    path: "/health",
    method: "GET"
  });
  if (!health || !health.ok) {
    setStatus(false, (health && health.error) || "Cannot reach cos bridge.", true);
    return;
  }
  const st = await chrome.runtime.sendMessage({
    type: "cos_fetch",
    gatewayUrl,
    token,
    path: "/v1/status",
    method: "GET"
  });
  if (!st || !st.ok) {
    setStatus(false, (st && st.error) || "Health OK, but token rejected.", true);
    return;
  }
  const d = st.data || {};
  setStatus(true, `${d.project} (${d.branch}) · ${d.files} files · ${d.symbols} symbols · ${d.rejected || 0} avoid notes`);
}

document.getElementById("save-btn").addEventListener("click", async () => {
  await chrome.storage.local.set({
    gatewayUrl: (urlEl.value || DEFAULTS.gatewayUrl).trim(),
    token: tokenEl.value.trim(),
    budget: Math.max(500, Math.min(32000, Number(budgetEl.value) || 4000)),
    mode: modeEl.value === "code" ? "code" : "map"
  });
  await checkConnection();
});

document.getElementById("test-btn").addEventListener("click", checkConnection);

(async () => {
  const saved = await chrome.storage.local.get(Object.keys(DEFAULTS));
  const cfg = { ...DEFAULTS, ...saved };
  urlEl.value = cfg.gatewayUrl;
  tokenEl.value = cfg.token;
  budgetEl.value = cfg.budget;
  modeEl.value = cfg.mode;
  await checkConnection();
})();
