(() => {
  if (document.getElementById("cos-bridge-fab")) return;

  const MARKER_START = "<!-- cos:context:start -->";
  const MARKER_END = "<!-- cos:context:end -->";

  const COMPOSER_SELECTORS = [
    'textarea#prompt-textarea',
    'div[contenteditable="true"]#prompt-textarea',
    'rich-textarea div[contenteditable="true"]',
    'div.ProseMirror[contenteditable="true"]',
    'fieldset div[contenteditable="true"]',
    'main textarea',
    'main div[contenteditable="true"]'
  ];

  function findComposer() {
    const active = document.activeElement;
    if (active && (active.tagName === "TEXTAREA" || active.isContentEditable)) {
      return active;
    }
    for (const sel of COMPOSER_SELECTORS) {
      const el = document.querySelector(sel);
      if (el && el.offsetParent !== null) return el;
    }
    return null;
  }

  function readText(el) {
    if (!el) return "";
    return (el.tagName === "TEXTAREA" ? el.value : el.innerText || "").trim();
  }

  function stripExistingContext(text) {
    const s = text.indexOf(MARKER_START);
    const e = text.indexOf(MARKER_END);
    if (s >= 0 && e > s) {
      return (text.slice(0, s) + text.slice(e + MARKER_END.length)).trim();
    }
    return text.trim();
  }

  function writeText(el, fullText) {
    el.focus();
    if (el.tagName === "TEXTAREA") {
      const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")?.set;
      if (setter) setter.call(el, fullText);
      else el.value = fullText;
      el.dispatchEvent(new Event("input", { bubbles: true }));
      el.dispatchEvent(new Event("change", { bubbles: true }));
      return;
    }
    // Contenteditable editors (ProseMirror / Quill / Gemini rich-textarea)
    const selection = window.getSelection();
    const range = document.createRange();
    range.selectNodeContents(el);
    selection.removeAllRanges();
    selection.addRange(range);
    const inserted = document.execCommand("insertText", false, fullText);
    if (!inserted) {
      el.textContent = fullText;
      el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText", data: fullText }));
    }
  }

  // Build UI safely with DOM APIs (no innerHTML).
  const fab = document.createElement("button");
  fab.id = "cos-bridge-fab";
  fab.type = "button";
  fab.textContent = ".cos";
  fab.title = "Inject ContextOS context into prompt (Alt+Shift+C)";
  Object.assign(fab.style, {
    position: "fixed",
    right: "18px",
    bottom: "88px",
    zIndex: "2147483640",
    padding: "6px 12px",
    borderRadius: "999px",
    border: "1px solid #22c55e",
    background: "#0b1220",
    color: "#e2f9ea",
    fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace",
    fontSize: "12px",
    fontWeight: "700",
    cursor: "pointer",
    boxShadow: "0 4px 16px rgba(0, 0, 0, 0.35)"
  });

  const toast = document.createElement("div");
  toast.id = "cos-bridge-toast";
  Object.assign(toast.style, {
    position: "fixed",
    right: "18px",
    bottom: "128px",
    zIndex: "2147483640",
    maxWidth: "320px",
    padding: "8px 12px",
    borderRadius: "8px",
    background: "#0f172a",
    color: "#f8fafc",
    border: "1px solid #334155",
    fontFamily: "system-ui, -apple-system, sans-serif",
    fontSize: "12px",
    display: "none",
    boxShadow: "0 4px 18px rgba(0, 0, 0, 0.4)"
  });

  let toastTimer = null;
  function showToast(message, isError = false) {
    toast.textContent = message;
    toast.style.borderColor = isError ? "#ef4444" : "#22c55e";
    toast.style.display = "block";
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toast.style.display = "none";
    }, 3500);
  }

  let busy = false;
  async function injectContext() {
    if (busy) return;
    const composer = findComposer();
    if (!composer) {
      showToast("No chat input box found on this page.", true);
      return;
    }
    const rawPrompt = stripExistingContext(readText(composer));
    if (!rawPrompt) {
      showToast("Type your task/question first, then click .cos.", true);
      return;
    }

    busy = true;
    const prevLabel = fab.textContent;
    fab.textContent = "...";
    fab.disabled = true;
    try {
      const settings = await chrome.storage.local.get({ budget: 4000, mode: "map" });
      const res = await chrome.runtime.sendMessage({
        type: "cos_fetch",
        path: "/v1/context",
        method: "POST",
        body: {
          query: rawPrompt,
          budget: Number(settings.budget) || 4000,
          include_code: settings.mode === "code"
        }
      });
      if (!res || !res.ok) {
        showToast((res && res.error) || "Failed to fetch ContextOS context.", true);
        return;
      }
      const d = res.data || {};
      const block = `${MARKER_START}\n${(d.prompt || "").trim()}\n${MARKER_END}`;
      writeText(composer, `${block}\n\n${rawPrompt}`);
      const tok = d.used_tokens || 0;
      const saved = typeof d.saved_pct === "number" && d.saved_pct > 0
        ? ` · ${Math.round(d.saved_pct)}% smaller`
        : "";
      showToast(`ContextOS injected: ${tok} tok (${d.mode || "map"}${saved})`);
    } catch {
      showToast("Extension bridge error. Reload the tab after updating.", true);
    } finally {
      busy = false;
      fab.textContent = prevLabel;
      fab.disabled = false;
    }
  }

  fab.addEventListener("click", injectContext);
  document.addEventListener("keydown", (e) => {
    if (e.altKey && e.shiftKey && e.key.toLowerCase() === "c") {
      e.preventDefault();
      injectContext();
    }
  });

  document.body.appendChild(fab);
  document.body.appendChild(toast);
})();
