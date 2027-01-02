package cli

import (
	"encoding/json"
	"strings"
)

func renderViewHTML(snap ViewSnapshot) string {
	raw, _ := json.Marshal(snap)
	// Prevent closing </script> tags inside JSON payloads.
	safeJSON := strings.ReplaceAll(string(raw), "</", `<\/`)
	return strings.Replace(viewHTMLTemplate, "__COS_VIEW_DATA__", safeJSON, 1)
}

const viewHTMLTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>ContextOS Visual Overview</title>
<style>
  :root {
    --bg: #f6f2ff;
    --panel: #ffffff;
    --surface: #f4f1fa;
    --ink: #17141f;
    --border: #1d1a26;
    --border-soft: rgba(29, 26, 38, 0.16);
    --text: #17141f;
    --muted: #534c63;
    --subtle: #787089;
    --accent: #10b981;
    --accent-bg: #c6f6d5;
    --accent-ink: #0a2e1a;
    --shadow: 3px 3px 0 #1d1a26;
    --shadow-sm: 2px 2px 0 #1d1a26;
    --warn: #d97706;
    --warn-bg: #fef3c7;
    --danger: #e11d48;
    --danger-bg: #ffe4e6;
    --info: #0284c7;
    --canvas-bg: radial-gradient(circle at 18% 0%, #ede6ff 0%, #f7f4ff 48%, #f1f7f5 100%);
    --mono: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  }
  body.dark {
    --bg: #050a08;
    --panel: #0a1410;
    --surface: #0f1d17;
    --ink: #eaf6f0;
    --border: rgba(34, 229, 139, 0.35);
    --border-soft: rgba(255, 255, 255, 0.1);
    --text: #eaf6f0;
    --muted: #8ea99d;
    --subtle: #5f786d;
    --accent: #22e58b;
    --accent-bg: rgba(34, 229, 139, 0.16);
    --accent-ink: #22e58b;
    --shadow: 0 6px 18px rgba(0, 0, 0, 0.45);
    --shadow-sm: 0 3px 10px rgba(0, 0, 0, 0.35);
    --warn: #fbbf24;
    --warn-bg: rgba(251, 191, 36, 0.14);
    --danger: #fb7185;
    --danger-bg: rgba(251, 113, 133, 0.14);
    --info: #38bdf8;
    --canvas-bg: radial-gradient(600px 300px at 25% 0%, rgba(34,229,139,0.09), transparent 70%), #050a08;
  }
  * { box-sizing: border-box; }
  html, body { margin: 0; height: 100%; background: var(--bg); color: var(--text); font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif; font-size: 13px; -webkit-font-smoothing: antialiased; }
  body { display: flex; flex-direction: column; overflow: hidden; transition: background 0.32s cubic-bezier(0.22,1,0.36,1), color 0.25s ease; }
  @keyframes fadeSlideUp { from { opacity: 0; transform: translateY(8px) scale(0.99); } to { opacity: 1; transform: translateY(0) scale(1); } }
  @keyframes panelSlideIn { from { opacity: 0; transform: translateX(14px); } to { opacity: 1; transform: translateX(0); } }
  @media (prefers-reduced-motion: reduce) {
    *, *::before, *::after { animation-duration: 0.01ms !important; transition-duration: 0.01ms !important; }
  }
  header {
    display: flex; align-items: center; justify-content: space-between; gap: 12px;
    padding: 10px 16px; background: var(--panel); border-bottom: 2px solid var(--border); flex-shrink: 0; flex-wrap: wrap;
  }
  .brand { display: flex; align-items: center; gap: 10px; min-width: 0; }
  .logo-dot {
    width: 28px; height: 28px; border-radius: 9px; background: #a7f3d0; border: 2px solid var(--border);
    box-shadow: var(--shadow-sm); display: grid; place-items: center; font-weight: 900; font-size: 13px; color: #052e16; flex-shrink: 0;
  }
  .title { font-weight: 800; font-size: 15px; letter-spacing: -0.02em; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .meta { color: var(--muted); font-family: var(--mono); font-size: 11px; white-space: nowrap; }
  .tabs { display: flex; background: var(--surface); border: 2px solid var(--border); border-radius: 12px; padding: 3px; gap: 3px; box-shadow: var(--shadow-sm); }
  .tab { background: none; border: 1.5px solid transparent; color: var(--muted); padding: 6px 13px; border-radius: 8px; cursor: pointer; font-weight: 700; font-size: 12px; transition: all 0.22s cubic-bezier(0.22,1,0.36,1); }
  .tab:hover { color: var(--text); }
  .tab:active { transform: scale(0.96); }
  .tab.active { background: var(--accent-bg); color: var(--accent-ink); border: 1.5px solid var(--border); box-shadow: var(--shadow-sm); }
  .actions { display: flex; align-items: center; gap: 8px; }
  .btn {
    background: var(--panel); border: 2px solid var(--border); color: var(--text); padding: 6px 11px;
    border-radius: 10px; cursor: pointer; font-size: 12px; font-weight: 700; box-shadow: var(--shadow-sm);
    transition: transform 0.18s cubic-bezier(0.22,1,0.36,1), box-shadow 0.18s cubic-bezier(0.22,1,0.36,1), background 0.22s ease;
  }
  .btn:hover { transform: translate(-1px, -1.5px); }
  .btn:active { transform: translate(1px, 1px) scale(0.98); box-shadow: none; }
  .btn.primary { background: #a3e635; color: #122103; }
  body.dark .btn.primary { background: var(--accent); color: #04130b; }
  .stats-bar {
    display: flex; align-items: center; gap: 14px; padding: 8px 16px; background: var(--surface);
    border-bottom: 1px solid var(--border-soft); font-size: 12px; color: var(--muted); flex-wrap: wrap;
  }
  .stats-bar strong { color: var(--text); }
  .badge { font-family: var(--mono); font-size: 10px; font-weight: 700; padding: 2px 8px; border-radius: 999px; border: 1.5px solid var(--border); color: var(--accent-ink); background: var(--accent-bg); }
  .badge.plain { color: var(--warn); background: var(--warn-bg); border-color: var(--warn); }
  .badge.avoid { color: var(--danger); background: var(--danger-bg); border-color: var(--danger); }
  main { flex: 1; display: flex; min-height: 0; position: relative; }
  .pane { display: none; flex: 1; min-width: 0; min-height: 0; }
  .pane.active { display: flex; animation: fadeSlideUp 0.28s cubic-bezier(0.22,1,0.36,1); }
  /* Diagram pane */
  .canvas-wrap { flex: 1; display: flex; flex-direction: column; min-width: 0; position: relative; background: var(--canvas-bg); transition: background 0.32s cubic-bezier(0.22,1,0.36,1); }
  .toolbar { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 10px 14px; border-bottom: 1px solid var(--border-soft); flex-wrap: wrap; }
  .search { flex: 1; min-width: 180px; max-width: 340px; background: var(--panel); border: 2px solid var(--border); color: var(--text); border-radius: 10px; padding: 6px 11px; font-size: 12px; outline: none; box-shadow: var(--shadow-sm); transition: box-shadow 0.2s cubic-bezier(0.22,1,0.36,1), transform 0.2s cubic-bezier(0.22,1,0.36,1); }
  .search:focus { transform: translateY(-1px); box-shadow: var(--shadow); }
  .zoom-bar { display: flex; align-items: center; gap: 4px; background: var(--panel); border: 2px solid var(--border); border-radius: 10px; padding: 3px 6px; box-shadow: var(--shadow-sm); }
  .zbtn { background: none; border: 0; color: var(--text); font-weight: 800; font-size: 12px; padding: 4px 8px; border-radius: 6px; cursor: pointer; font-family: var(--mono); transition: background 0.16s ease, transform 0.14s cubic-bezier(0.22,1,0.36,1); }
  .zbtn:hover { background: var(--surface); }
  .zbtn:active { transform: scale(0.92); }
  .zval { font-family: var(--mono); font-size: 11px; min-width: 42px; text-align: center; color: var(--muted); font-weight: 700; }
  .svg-host { flex: 1; overflow: hidden; position: relative; cursor: grab; user-select: none; }
  .svg-host.dragging { cursor: grabbing; }
  .svg-stage { transform-origin: 0 0; position: absolute; top: 0; left: 0; transition: transform 0.28s cubic-bezier(0.22,1,0.36,1); will-change: transform; }
  .svg-host.dragging .svg-stage { transition: none; }
  .group-box { stroke-width: 1.8; stroke-dasharray: 0; rx: 16; transition: fill 0.3s ease, stroke 0.3s ease; }
  .group-label { font-family: var(--mono); font-size: 11px; font-weight: 800; letter-spacing: 0.06em; text-transform: uppercase; opacity: 0.8; }
  .node { cursor: pointer; transition: opacity 0.22s cubic-bezier(0.22,1,0.36,1); }
  .node rect.card-bg { fill: var(--panel); stroke: var(--border); stroke-width: 2; rx: 12; transition: fill 0.2s ease, stroke 0.2s ease, transform 0.2s cubic-bezier(0.22,1,0.36,1); }
  .node:hover rect.card-bg { transform: translate(-1.5px, -1.5px); }
  .node rect.card-sh { fill: var(--border); rx: 12; opacity: 0.9; transition: opacity 0.2s ease; }
  body.dark .node rect.card-sh { opacity: 0.25; }
  .node.ai rect.card-bg { stroke: #059669; }
  body.dark .node.ai rect.card-bg { stroke: #22e58b; }
  .node.selected rect.card-bg { fill: #fef9c3; stroke: #17141f; stroke-width: 2.5; }
  body.dark .node.selected rect.card-bg { fill: #12281e; stroke: #22e58b; stroke-width: 2.5; }
  .node.dim { opacity: 0.22; }
  .node text.name { fill: var(--text); font-size: 12px; font-weight: 800; font-family: var(--mono); }
  .node text.sub { fill: var(--muted); font-size: 10px; font-weight: 600; }
  .edge { fill: none; stroke: rgba(83, 76, 99, 0.45); stroke-width: 1.6; transition: stroke 0.22s ease, stroke-width 0.22s ease, opacity 0.22s ease; }
  body.dark .edge { stroke: rgba(142, 169, 157, 0.35); }
  .edge.out { stroke: #059669; stroke-width: 2.5; }
  body.dark .edge.out { stroke: #22e58b; }
  .edge.in { stroke: #0284c7; stroke-width: 2.5; }
  body.dark .edge.in { stroke: #38bdf8; }
  .edge.dim { opacity: 0.1; }
  .edge-lbl { font-family: var(--mono); font-size: 9.5px; font-weight: 700; fill: var(--muted); }
  /* Side guide panel */
  aside {
    width: 360px; max-width: 45vw; background: var(--panel); border-left: 2px solid var(--border);
    overflow-y: auto; padding: 16px; display: flex; flex-direction: column; gap: 14px; flex-shrink: 0;
    transition: background 0.3s ease;
  }
  aside > * { animation: panelSlideIn 0.24s cubic-bezier(0.22,1,0.36,1); }
  aside h2 { margin: 0; font-size: 16px; font-family: var(--mono); font-weight: 800; color: var(--text); word-break: break-word; }
  aside h3 { margin: 0 0 6px; font-size: 10.5px; text-transform: uppercase; letter-spacing: 0.08em; color: var(--subtle); font-weight: 800; }
  .box { background: var(--surface); border: 1.5px solid var(--border-soft); border-radius: 12px; padding: 11px 12px; line-height: 1.55; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .chip { background: var(--panel); border: 1.5px solid var(--border); color: var(--text); padding: 3px 9px; border-radius: 8px; font-family: var(--mono); font-size: 11px; font-weight: 700; cursor: pointer; box-shadow: 1px 1px 0 var(--border); }
  .chip:hover { background: var(--accent-bg); color: var(--accent-ink); }
  .chip.static { cursor: default; color: var(--muted); border-color: var(--border-soft); box-shadow: none; font-weight: 500; }
  .note-item { padding: 8px 0; border-top: 1px solid var(--border-soft); }
  .note-item:first-child { border-top: 0; padding-top: 0; }
  .empty { color: var(--subtle); font-style: italic; }
  /* Ingest pane */
  .ingest-wrap { flex: 1; display: grid; grid-template-columns: 290px minmax(0, 1fr); min-height: 0; }
  .ingest-side { background: var(--panel); border-right: 2px solid var(--border); padding: 14px; overflow-y: auto; display: flex; flex-direction: column; gap: 12px; }
  .ingest-main { display: flex; flex-direction: column; min-width: 0; min-height: 0; padding: 14px; gap: 10px; background: var(--canvas-bg); }
  select { width: 100%; background: var(--panel); border: 2px solid var(--border); color: var(--text); border-radius: 10px; padding: 7px 9px; font-size: 12px; font-weight: 600; box-shadow: var(--shadow-sm); }
  label.chk { display: flex; align-items: center; gap: 7px; color: var(--muted); font-size: 12px; font-weight: 600; cursor: pointer; }
  textarea {
    flex: 1; width: 100%; background: var(--panel); border: 2px solid var(--border); border-radius: 12px;
    color: var(--text); font-family: var(--mono); font-size: 12px; line-height: 1.55; padding: 14px; resize: none; outline: none; box-shadow: var(--shadow);
  }
  .tree { font-family: var(--mono); font-size: 11px; color: var(--muted); line-height: 1.6; white-space: pre; overflow-x: auto; }
  /* Dashboard pane */
  .dash-wrap { flex: 1; overflow-y: auto; padding: 22px; display: flex; flex-direction: column; gap: 16px; max-width: 1120px; margin: 0 auto; width: 100%; }
  .dash-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 14px; }
  .card {
    background: var(--panel); border: 2px solid var(--border); border-radius: 14px; padding: 14px 16px;
    display: flex; flex-direction: column; gap: 6px; box-shadow: var(--shadow); overflow: hidden; position: relative;
    transition: transform 0.22s cubic-bezier(0.22,1,0.36,1), box-shadow 0.22s cubic-bezier(0.22,1,0.36,1), background 0.3s ease;
  }
  .card:hover { transform: translate(-1.5px, -2px); }
  .card.strip-lime { border-top: 8px solid #a3e635; }
  .card.strip-amber { border-top: 8px solid #fbbf24; }
  .card.strip-sky { border-top: 8px solid #38bdf8; }
  .card.strip-pink { border-top: 8px solid #f472b6; }
  .card-label { font-size: 10.5px; text-transform: uppercase; letter-spacing: 0.08em; color: var(--subtle); font-weight: 800; }
  .card-val { font-size: 26px; font-weight: 900; color: var(--text); font-family: var(--mono); letter-spacing: -0.02em; }
  .card-sub { font-size: 12px; color: var(--muted); font-weight: 600; }
  .bar { height: 10px; border-radius: 999px; background: var(--surface); border: 1.5px solid var(--border); overflow: hidden; margin-top: 4px; }
  .bar > span { display: block; height: 100%; background: linear-gradient(90deg, #a3e635, #10b981); transition: width 0.55s cubic-bezier(0.22,1,0.36,1); }
  /* History pane (professional GitGraph view) */
  .hist-wrap { flex: 1; display: grid; grid-template-columns: minmax(0, 1fr) 360px; min-height: 0; }
  .hist-list { overflow-y: auto; padding: 12px 14px; background: var(--canvas-bg); display: flex; flex-direction: column; gap: 2px; }
  .hist-top { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 10px; flex-wrap: wrap; }
  .commit-row {
    display: grid; grid-template-columns: 78px 66px minmax(0, 1fr) auto; align-items: center; gap: 10px;
    padding: 8px 10px; border-radius: 10px; cursor: pointer; border: 1.5px solid transparent;
    transition: background 0.16s ease, border-color 0.16s ease, transform 0.16s cubic-bezier(0.22,1,0.36,1);
  }
  .commit-row:hover { background: var(--panel); border-color: var(--border-soft); }
  .commit-row.active { background: var(--panel); border-color: var(--border); box-shadow: var(--shadow-sm); }
  .commit-sha { font-family: var(--mono); font-size: 11px; color: var(--muted); font-weight: 700; }
  .commit-msg { font-size: 12.5px; font-weight: 600; color: var(--text); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .commit-refs { display: flex; gap: 4px; flex-wrap: wrap; justify-content: flex-end; }
  .ref-pill { font-family: var(--mono); font-size: 9.5px; font-weight: 700; padding: 2px 6px; border-radius: 6px; border: 1px solid var(--border-soft); background: var(--surface); color: var(--muted); }
  .ref-pill.intent { color: var(--accent-ink); background: var(--accent-bg); border-color: var(--border); }
  .file-row { display: flex; align-items: center; gap: 8px; padding: 5px 0; border-top: 1px solid var(--border-soft); font-family: var(--mono); font-size: 11px; word-break: break-all; }
  .file-row:first-child { border-top: 0; padding-top: 0; }
  .st { width: 18px; height: 18px; border-radius: 5px; display: grid; place-items: center; font-size: 10px; font-weight: 800; flex-shrink: 0; }
  .st.A { background: #dcfce7; color: #166534; }
  .st.M { background: #dbeafe; color: #1e40af; }
  .st.D { background: #ffe4e6; color: #9f1239; }
  .st.R { background: #fef3c7; color: #92400e; }
  body.dark .st.A { background: rgba(34,229,139,0.16); color: #22e58b; }
  body.dark .st.M { background: rgba(56,189,248,0.16); color: #38bdf8; }
  body.dark .st.D { background: rgba(251,113,133,0.16); color: #fb7185; }
  body.dark .st.R { background: rgba(251,191,36,0.16); color: #fbbf24; }
  .focus-banner {
    display: none; align-items: center; justify-content: space-between; gap: 10px;
    padding: 8px 14px; background: var(--accent-bg); border-bottom: 1.5px solid var(--border); font-size: 12px; color: var(--accent-ink); font-weight: 600;
  }
  .focus-banner.show { display: flex; animation: fadeSlideUp 0.2s cubic-bezier(0.22,1,0.36,1); }
  .node.commit-hit rect.card-bg { stroke: #059669; stroke-width: 2.6; }
  @media (max-width: 820px) {
    .hist-wrap { grid-template-columns: 1fr; }
    main { flex-direction: column; overflow-y: auto; }
    aside { width: 100%; max-width: none; border-left: 0; border-top: 2px solid var(--border); }
    .ingest-wrap { grid-template-columns: 1fr; }
  }
</style>
</head>
<body>
<header>
  <div class="brand">
    <div class="logo-dot">C</div>
    <div>
      <div class="title" id="repoTitle">ContextOS Visual Overview</div>
      <div class="meta" id="repoMeta"></div>
    </div>
  </div>
  <div class="tabs">
    <button class="tab active" data-tab="diagram" title="Interactive architecture map — click any module to inspect summary, files, and [AVOID] lessons">Diagram</button>
    <button class="tab" data-tab="history" title="Git branch history with saved ContextOS intents — click Show changes in Diagram to highlight edits">History</button>
    <button class="tab" data-tab="flows" title="Real AST call sequences (sequenceDiagram) and SQL database tables/keys (erDiagram)">Flows &amp; DB</button>
    <button class="tab" data-tab="ingest" title="Gitingest-style clean digest ready to copy or download for any AI chat">Ingest</button>
    <button class="tab" data-tab="dashboard" title="Project health, AI summary coverage, weekly token savings, MCP & skill status">Dashboard</button>
  </div>
  <div class="actions">
    <button class="btn" id="themeBtn" title="Switch Light / Dark theme">Dark</button>
    <button class="btn" id="copyMermaidBtn">Copy Mermaid</button>
    <button class="btn primary" id="refreshBtn">Refresh</button>
  </div>
</header>
<div class="stats-bar" id="statsBar"></div>
<main>
  <section class="pane active" id="pane-diagram">
    <div class="canvas-wrap">
      <div class="toolbar">
        <input id="searchInput" class="search" placeholder="Search modules, symbols, files, or intents…" />
        <div class="zoom-bar">
          <button class="zbtn" id="zoomOutBtn" title="Zoom out">−</button>
          <span class="zval" id="zoomVal">100%</span>
          <button class="zbtn" id="zoomInBtn" title="Zoom in">+</button>
          <button class="zbtn" id="zoomFitBtn" title="Fit diagram">Fit</button>
          <button class="zbtn" id="zoomResetBtn" title="Reset 100%">100%</button>
        </div>
      </div>
      <div class="focus-banner" id="focusBanner">
        <span id="focusText"></span>
        <button class="btn" id="clearFocusBtn">Clear highlight</button>
      </div>
      <div class="svg-host" id="svgHost">
        <div class="svg-stage" id="svgStage"></div>
      </div>
    </div>
    <aside id="guidePanel"></aside>
  </section>
  <section class="pane" id="pane-history">
    <div class="hist-wrap">
      <div class="hist-list">
        <div class="hist-top">
          <div class="meta" id="histCount"></div>
          <button class="btn" id="copyGitGraphBtn">Copy Mermaid gitGraph</button>
        </div>
        <div id="histRows"></div>
      </div>
      <aside id="commitPanel"></aside>
    </div>
  </section>
  <section class="pane" id="pane-flows">
    <div class="hist-wrap">
      <div class="hist-list">
        <div class="hist-top">
          <div class="tabs">
            <button class="tab active" data-sub="seq">Call Sequences</button>
            <button class="tab" data-sub="er">DB Schema (ER)</button>
            <button class="tab" data-sub="api">API Routes</button>
          </div>
          <button class="btn" id="copyFlowMermaidBtn">Copy Mermaid</button>
        </div>
        <div id="flowList"></div>
      </div>
      <aside id="flowPanel"></aside>
    </div>
  </section>
  <section class="pane" id="pane-ingest">
    <div class="ingest-wrap">
      <div class="ingest-side">
        <div>
          <h3>Filter module</h3>
          <select id="modFilter"><option value="">All modules</option></select>
        </div>
        <div style="display:flex;flex-direction:column;gap:6px;">
          <h3>Include in digest</h3>
          <label class="chk"><input type="checkbox" id="incSummaries" checked /> Wiki summaries</label>
          <label class="chk"><input type="checkbox" id="incSymbols" checked /> Key files &amp; symbols</label>
          <label class="chk"><input type="checkbox" id="incNotes" checked /> Decisions &amp; [AVOID] lessons</label>
          <label class="chk"><input type="checkbox" id="incMermaid" /> Mermaid diagram</label>
        </div>
        <div class="meta" id="tokEstimate"></div>
        <button class="btn primary" id="copyDigestBtn">Copy Digest</button>
        <button class="btn" id="dlDigestBtn">Download .md</button>
        <div>
          <h3>Project tree</h3>
          <div class="tree" id="treeView"></div>
        </div>
      </div>
      <div class="ingest-main">
        <textarea id="digestOut" readonly></textarea>
      </div>
    </div>
  </section>
  <section class="pane" id="pane-dashboard">
    <div class="dash-wrap" id="dashHost"></div>
  </section>
</main>
<script>
let DATA = __COS_VIEW_DATA__;
let selectedMod = null;
let selectedCommitSHA = null;
let focusCommit = null;
let flowSubTab = 'seq';
let selectedFlowIdx = 0;
let selectedTableIdx = 0;
let selectedAPIIdx = 0;
let zoom = 1, panX = 16, panY = 16;
let svgW = 800, svgH = 420;
let isDragging = false, dragStartX = 0, dragStartY = 0;

const PASTELS = [
  { bg: 'rgba(209, 250, 229, 0.72)', stroke: '#059669', darkBg: 'rgba(16, 185, 129, 0.08)', darkStroke: 'rgba(34,229,139,0.4)' },
  { bg: 'rgba(219, 234, 254, 0.72)', stroke: '#2563eb', darkBg: 'rgba(56, 189, 248, 0.08)', darkStroke: 'rgba(56,189,248,0.4)' },
  { bg: 'rgba(255, 237, 213, 0.78)', stroke: '#ea580c', darkBg: 'rgba(251, 191, 36, 0.08)', darkStroke: 'rgba(251,191,36,0.4)' },
  { bg: 'rgba(252, 231, 243, 0.78)', stroke: '#db2777', darkBg: 'rgba(244, 114, 182, 0.08)', darkStroke: 'rgba(244,114,182,0.4)' },
];

function esc(s) {
  return String(s || '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
}

function applyTransform() {
  document.getElementById('svgStage').style.transform = 'translate(' + panX + 'px,' + panY + 'px) scale(' + zoom + ')';
  document.getElementById('zoomVal').textContent = Math.round(zoom * 100) + '%';
}

function fitDiagram() {
  const host = document.getElementById('svgHost');
  const hw = Math.max(host.clientWidth - 32, 200);
  const hh = Math.max(host.clientHeight - 32, 200);
  zoom = Math.max(0.35, Math.min(1.25, Math.min(hw / svgW, hh / svgH)));
  panX = Math.max(16, (host.clientWidth - svgW * zoom) / 2);
  panY = Math.max(16, (host.clientHeight - svgH * zoom) / 2);
  applyTransform();
}

function groupOf(modName) {
  const i = modName.indexOf('/');
  return i > 0 ? modName.slice(0, i) : 'root';
}

function renderHeader() {
  document.title = DATA.repo + ' — ContextOS Visual Overview';
  document.getElementById('repoTitle').textContent = DATA.repo;
  const sha = (DATA.head_sha || '').slice(0, 7) || 'local';
  document.getElementById('repoMeta').textContent = DATA.branch + ' · ' + sha + ' · ' + (DATA.generated_at || '');
  const bar = document.getElementById('statsBar');
  const cov = DATA.modules.length ? DATA.enriched_count + '/' + DATA.modules.length + ' AI summaries' : '0 modules';
  const badge = DATA.enriched_count > 0
    ? '<span class="badge">' + esc(cov) + '</span>'
    : '<span class="badge plain">Structural only — run /cos to add AI summaries</span>';
  const fw = (DATA.frameworks && DATA.frameworks.length) ? '<span>Stack: <strong>' + esc(DATA.frameworks.join(', ')) + '</strong></span>' : '';
  bar.innerHTML =
    '<span><strong>' + DATA.total_files + '</strong> files</span>' +
    '<span><strong>' + DATA.total_symbols + '</strong> symbols</span>' +
    '<span><strong>' + DATA.total_edges + '</strong> edges</span>' +
    '<span><strong>' + DATA.modules.length + '</strong> modules</span>' +
    fw + badge + '<span class="meta" style="margin-left:auto">Drag to move · Ctrl+Scroll to zoom · Click a node</span>';
}

function renderDiagram(filterText = '', shouldFit = false) {
  const stage = document.getElementById('svgStage');
  const mods = DATA.modules || [];
  const edges = DATA.edges || [];
  if (!mods.length) {
    stage.innerHTML = '<div class="empty" style="padding:28px">No modules indexed yet. Run <code>cos sync</code> first.</div>';
    return;
  }
  const q = filterText.trim().toLowerCase();
  const matches = new Set();
  mods.forEach(m => {
    const blob = [m.name, m.summary, m.description, ...(m.top_symbols||[]), ...(m.key_files||[]), ...(m.notes||[]).map(n=>n.title)].join(' ').toLowerCase();
    if (!q || blob.includes(q)) matches.add(m.name);
  });

  // Group modules by top-level directory for clean GitDiagram-style pastel boxes.
  const groups = {};
  mods.forEach(m => {
    const g = groupOf(m.name);
    if (!groups[g]) groups[g] = [];
    groups[g].push(m);
  });
  const gNames = Object.keys(groups).sort();
  const dark = document.body.classList.contains('dark');

  const NW = 200, NH = 58, GPAD = 18, GHEAD = 28, GX = 56, GY = 16, COLS = Math.min(3, Math.max(1, Math.ceil(Math.sqrt(gNames.length))));
  const pos = {};
  const gBoxes = [];
  let curX = 28, curY = 28, rowMaxH = 0;

  gNames.forEach((gn, gi) => {
    const list = groups[gn];
    const innerCols = list.length >= 4 ? 2 : 1;
    const innerRows = Math.ceil(list.length / innerCols);
    const bw = GPAD * 2 + innerCols * NW + (innerCols - 1) * 18;
    const bh = GHEAD + GPAD * 2 + innerRows * NH + (innerRows - 1) * GY;
    if (gi > 0 && gi % COLS === 0) {
      curX = 28;
      curY += rowMaxH + 36;
      rowMaxH = 0;
    }
    gBoxes.push({ name: gn, x: curX, y: curY, w: bw, h: bh, pal: PASTELS[gi % PASTELS.length] });
    list.forEach((m, mi) => {
      const col = mi % innerCols;
      const row = Math.floor(mi / innerCols);
      pos[m.name] = { x: curX + GPAD + col * (NW + 18), y: curY + GHEAD + GPAD + row * (NH + GY), m };
    });
    curX += bw + GX;
    if (bh > rowMaxH) rowMaxH = bh;
  });

  svgW = Math.max(760, ...gBoxes.map(b => b.x + b.w + 36));
  svgH = Math.max(400, curY + rowMaxH + 40);

  let svg = '<svg viewBox="0 0 ' + svgW + ' ' + svgH + '" width="' + svgW + '" height="' + svgH + '">';
  svg += '<defs><marker id="arr" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M 0 1 L 10 5 L 0 9 z" fill="' + (dark ? '#8ea99d' : '#534c63') + '"/></marker></defs>';

  // Pastel container boxes
  gBoxes.forEach(b => {
    const fill = dark ? b.pal.darkBg : b.pal.bg;
    const stroke = dark ? b.pal.darkStroke : b.pal.stroke;
    svg += '<rect class="group-box" x="' + b.x + '" y="' + b.y + '" width="' + b.w + '" height="' + b.h + '" fill="' + fill + '" stroke="' + stroke + '"></rect>';
    svg += '<text class="group-label" x="' + (b.x + 14) + '" y="' + (b.y + 20) + '" fill="' + stroke + '">' + esc(b.name) + '</text>';
  });

  // Edges + labels on active selection
  edges.forEach(e => {
    const a = pos[e.from], b = pos[e.to];
    if (!a || !b) return;
    const x1 = a.x + NW / 2, y1 = a.y + NH / 2, x2 = b.x + NW / 2, y2 = b.y + NH / 2;
    const mx = (x1 + x2) / 2, my = (y1 + y2) / 2 - 18;
    let cls = 'edge';
    const isSel = selectedMod && (e.from === selectedMod || e.to === selectedMod);
    if (selectedMod) {
      if (e.from === selectedMod) cls += ' out';
      else if (e.to === selectedMod) cls += ' in';
      else cls += ' dim';
    }
    svg += '<path class="' + cls + '" d="M ' + x1 + ' ' + y1 + ' Q ' + mx + ' ' + my + ' ' + x2 + ' ' + y2 + '" marker-end="url(#arr)"/>';
    if (isSel && e.count > 0) {
      svg += '<text class="edge-lbl" x="' + mx + '" y="' + my + '" text-anchor="middle">' + e.count + ' ref' + (e.count === 1 ? '' : 's') + '</text>';
    }
  });

  // Nodes
  const focusMods = focusCommit ? new Set(focusCommit.modules || []) : null;
  const focusStatus = {};
  if (focusCommit && focusCommit.files) {
    focusCommit.files.forEach(f => {
      const m = f.path.indexOf('/') > 0 ? f.path.slice(0, f.path.indexOf('/')) : '.';
      if (!focusStatus[m] || f.status === 'A') focusStatus[m] = f.status;
    });
  }
  mods.forEach(m => {
    const p = pos[m.name];
    const isHit = focusMods && focusMods.has(m.name);
    let cls = 'node' + (m.has_ai_summary ? ' ai' : '') + (selectedMod === m.name ? ' selected' : '') + (isHit ? ' commit-hit' : '');
    if ((q && !matches.has(m.name)) || (focusMods && !isHit)) cls += ' dim';
    const shortName = m.name.length > 23 ? m.name.slice(0, 21) + '…' : m.name;
    const sub = m.file_count + ' file' + (m.file_count === 1 ? '' : 's') + (m.has_ai_summary ? ' · AI summary' : ' · structural');
    svg += '<g class="' + cls + '" data-mod="' + esc(m.name) + '" transform="translate(' + p.x + ',' + p.y + ')">';
    svg += '<rect class="card-sh" x="3" y="3" width="' + NW + '" height="' + NH + '"></rect>';
    svg += '<rect class="card-bg" width="' + NW + '" height="' + NH + '"></rect>';
    if (isHit) {
      const st = focusStatus[m.name] || 'M';
      const lbl = st === 'A' ? 'ADDED' : st === 'D' ? 'DEL' : 'MOD';
      const fill = st === 'A' ? '#16a34a' : st === 'D' ? '#e11d48' : '#2563eb';
      svg += '<rect x="' + (NW - 52) + '" y="-9" width="46" height="16" rx="6" fill="' + fill + '" stroke="#17141f" stroke-width="1.2"></rect>';
      svg += '<text x="' + (NW - 29) + '" y="2.5" text-anchor="middle" fill="#fff" font-size="8.5" font-weight="800" font-family="ui-monospace,monospace">' + lbl + '</text>';
    } else if (m.avoid_count > 0) {
      svg += '<circle cx="' + (NW - 13) + '" cy="13" r="5" fill="#e11d48" stroke="#17141f" stroke-width="1.2"></circle>';
    }
    svg += '<text class="name" x="13" y="25">' + esc(shortName) + '</text>';
    svg += '<text class="sub" x="13" y="43">' + esc(sub) + '</text>';
    svg += '</g>';
  });
  svg += '</svg>';
  stage.innerHTML = svg;

  stage.querySelectorAll('.node').forEach(el => {
    el.addEventListener('click', (ev) => {
      ev.stopPropagation();
      selectedMod = el.getAttribute('data-mod');
      renderDiagram(document.getElementById('searchInput').value);
      renderGuide();
    });
  });
  if (shouldFit) fitDiagram();
  else applyTransform();
}

function renderGuide() {
  const panel = document.getElementById('guidePanel');
  const mod = (DATA.modules || []).find(m => m.name === selectedMod);
  if (!mod) {
    const summary = DATA.summary ? '<div class="box">' + esc(DATA.summary) + '</div>' : '<div class="box empty">Click any module on the diagram to inspect its intent, wiki summary, files, symbols, and saved [AVOID] lessons.</div>';
    const globalNotes = (DATA.notes || []).slice(0, 8);
    const notesHtml = globalNotes.length
      ? globalNotes.map(n => '<div class="note-item"><span class="badge ' + (n.kind === 'rejected' ? 'avoid' : '') + '">' + esc(n.kind === 'rejected' ? 'AVOID' : n.kind.toUpperCase()) + '</span> <strong>' + esc(n.title) + '</strong>' + (n.body ? '<div style="color:var(--muted);margin-top:4px">' + esc(n.body) + '</div>' : '') + '</div>').join('')
      : '<div class="empty">No saved decisions or intents yet — they appear here automatically as you use ContextOS.</div>';
    panel.innerHTML = '<h2>Project Guide</h2>' + summary + '<div><h3>Recent Decisions &amp; Intents</h3><div class="box">' + notesHtml + '</div></div>';
    return;
  }
  const status = mod.has_ai_summary
    ? '<span class="badge">AI summary ready' + (mod.summary_date ? ' · ' + esc(mod.summary_date) : '') + '</span>'
    : '<span class="badge plain">Structural only (cos init)</span>';
  const sumText = mod.has_ai_summary
    ? esc(mod.summary)
    : '<span class="empty">No AI intent summary saved yet — showing real AST structure from <code>cos init</code>. Run <code>/cos</code> in your AI chat to enrich this module.</span>';
  const jumpChips = (list) => list && list.length
    ? '<div class="chips">' + list.map(name => '<span class="chip" data-jump="' + esc(name) + '">' + esc(name) + '</span>').join('') + '</div>'
    : '<span class="empty">none</span>';
  const staticChips = (list) => list && list.length
    ? '<div class="chips">' + list.slice(0, 12).map(x => '<span class="chip static">' + esc(x) + '</span>').join('') + '</div>'
    : '<span class="empty">none</span>';
  const notesHtml = (mod.notes && mod.notes.length)
    ? mod.notes.map(n => '<div class="note-item"><span class="badge ' + (n.kind === 'rejected' ? 'avoid' : '') + '">' + esc(n.kind === 'rejected' ? 'AVOID' : n.kind.toUpperCase()) + '</span> <strong>' + esc(n.title) + '</strong>' + (n.body ? '<div style="color:var(--muted);margin-top:4px">' + esc(n.body) + '</div>' : '') + '</div>').join('')
    : '<div class="empty">No saved intents or [AVOID] notes for this module yet.</div>';

  panel.innerHTML =
    '<div style="display:flex;justify-content:space-between;align-items:flex-start;gap:8px"><h2>' + esc(mod.name) + '</h2><button class="btn" id="clearSelBtn">Overview</button></div>' +
    '<div>' + status + ' <span class="meta" style="margin-left:6px">' + mod.file_count + ' file(s)</span></div>' +
    '<div><h3>Intent &amp; Summary</h3><div class="box">' + sumText + '</div></div>' +
    '<div><h3>Depends On</h3><div class="box">' + jumpChips(mod.depends_on) + '</div></div>' +
    '<div><h3>Used By</h3><div class="box">' + jumpChips(mod.used_by) + '</div></div>' +
    '<div><h3>Key Files</h3><div class="box">' + staticChips(mod.key_files) + '</div></div>' +
    '<div><h3>Top Symbols</h3><div class="box">' + staticChips(mod.top_symbols) + '</div></div>' +
    '<div><h3>Intents, Decisions &amp; [AVOID]</h3><div class="box">' + notesHtml + '</div></div>';

  panel.querySelector('#clearSelBtn')?.addEventListener('click', () => { selectedMod = null; renderDiagram(document.getElementById('searchInput').value); renderGuide(); });
  panel.querySelectorAll('[data-jump]').forEach(el => {
    el.addEventListener('click', () => {
      selectedMod = el.getAttribute('data-jump');
      renderDiagram(document.getElementById('searchInput').value);
      renderGuide();
    });
  });
}

function populateIngestFilter() {
  const sel = document.getElementById('modFilter');
  sel.innerHTML = '<option value="">All modules</option>' + (DATA.modules || []).map(m => '<option value="' + esc(m.name) + '">' + esc(m.name) + ' (' + m.file_count + ')</option>').join('');
}

function buildDigest() {
  const modName = document.getElementById('modFilter').value;
  const incSum = document.getElementById('incSummaries').checked;
  const incSym = document.getElementById('incSymbols').checked;
  const incNotes = document.getElementById('incNotes').checked;
  const incMer = document.getElementById('incMermaid').checked;

  const mods = (DATA.modules || []).filter(m => !modName || m.name === modName);
  const lines = ['# ' + DATA.repo + ' — ContextOS Digest', 'Branch: ' + DATA.branch + ' | Files: ' + DATA.total_files + ' | Symbols: ' + DATA.total_symbols, ''];
  if (incMer && DATA.mermaid) {
    lines.push('## Architecture Diagram', '\x60\x60\x60mermaid', DATA.mermaid.trim(), '\x60\x60\x60', '');
  }
  mods.forEach(m => {
    lines.push('## Module: ' + m.name + ' (' + m.file_count + ' files)');
    if (incSum) lines.push(m.has_ai_summary ? m.summary : '_No AI summary yet (structural only)._');
    if (incSym) {
      if (m.key_files && m.key_files.length) lines.push('- Key files: ' + m.key_files.join(', '));
      if (m.top_symbols && m.top_symbols.length) lines.push('- Top symbols: ' + m.top_symbols.slice(0, 12).join(', '));
      if (m.depends_on && m.depends_on.length) lines.push('- Depends on: ' + m.depends_on.join(', '));
      if (m.used_by && m.used_by.length) lines.push('- Used by: ' + m.used_by.join(', '));
    }
    if (incNotes && m.notes && m.notes.length) {
      m.notes.forEach(n => lines.push('- [' + (n.kind === 'rejected' ? 'AVOID' : n.kind.toUpperCase()) + '] ' + n.title));
    }
    lines.push('');
  });
  const text = lines.join('\n').trim() + '\n';
  document.getElementById('digestOut').value = text;
  document.getElementById('tokEstimate').textContent = 'Approx. ~' + Math.round(text.length / 4) + ' tokens';

  const treeFiles = (DATA.tree_files || []).filter(p => !modName || modName === '.' ? true : (p === modName || p.startsWith(modName + '/')));
  document.getElementById('treeView').textContent = treeFiles.slice(0, 120).join('\n') + (treeFiles.length > 120 ? '\n… (+' + (treeFiles.length - 120) + ' more)' : '');
}

function renderDashboard() {
  const host = document.getElementById('dashHost');
  const totalMods = (DATA.modules || []).length;
  const pct = totalMods ? Math.round((DATA.enriched_count / totalMods) * 100) : 0;
  const mcp = (DATA.mcp_configs && DATA.mcp_configs.length) ? DATA.mcp_configs.join(', ') : 'none detected';
  const skills = (DATA.skills && DATA.skills.length) ? DATA.skills.join(', ') : 'none (run cos skill install --global)';
  const fw = (DATA.frameworks && DATA.frameworks.length) ? DATA.frameworks.join(', ') : 'none detected';
  const notes = (DATA.notes || []).slice(0, 10);
  const notesHtml = notes.length
    ? notes.map(n => '<div class="note-item"><span class="badge ' + (n.kind === 'rejected' ? 'avoid' : '') + '">' + esc(n.kind === 'rejected' ? 'AVOID' : n.kind.toUpperCase()) + '</span> <strong>' + esc(n.title) + '</strong>' + (n.target_path ? ' <span class="meta">(' + esc(n.target_path) + ')</span>' : '') + '</div>').join('')
    : '<div class="empty">No decisions or [AVOID] lessons saved yet.</div>';

  host.innerHTML =
    '<div class="dash-grid">' +
      '<div class="card strip-lime"><div class="card-label">Sync Status</div><div class="card-val" style="font-size:18px">' + esc(DATA.sync_status || 'unknown') + '</div><div class="card-sub">Branch: ' + esc(DATA.branch) + ' · ' + esc((DATA.head_sha||'').slice(0,7) || 'local') + '</div></div>' +
      '<div class="card strip-amber"><div class="card-label">AI Summary Coverage</div><div class="card-val">' + pct + '%</div><div class="card-sub">' + DATA.enriched_count + ' / ' + totalMods + ' modules enriched</div><div class="bar"><span style="width:' + pct + '%"></span></div></div>' +
      '<div class="card strip-sky"><div class="card-label">Wiki Health</div><div class="card-val">' + (DATA.wiki_stale || 0) + '</div><div class="card-sub">stale module(s) needing refresh</div></div>' +
      '<div class="card strip-pink"><div class="card-label">ContextOS Version</div><div class="card-val" style="font-size:18px">' + esc(DATA.version || 'dev') + '</div><div class="card-sub">Stack: ' + esc(fw) + '</div></div>' +
    '</div>' +
    '<div class="dash-grid">' +
      '<div class="card"><div class="card-label">Indexed Graph</div><div class="card-val">' + DATA.total_files + '</div><div class="card-sub">' + DATA.total_symbols + ' symbols · ' + DATA.total_edges + ' call/import edges</div></div>' +
      '<div class="card"><div class="card-label">Team Decisions (ADRs)</div><div class="card-val">' + (DATA.adrs || 0) + '</div><div class="card-sub">saved architectural decisions</div></div>' +
      '<div class="card"><div class="card-label">[AVOID] Lessons</div><div class="card-val" style="color:var(--danger)">' + (DATA.avoid_lessons || 0) + '</div><div class="card-sub">rejected approaches guarded against</div></div>' +
      '<div class="card"><div class="card-label">Memory &amp; Chats</div><div class="card-val">' + (DATA.conversations || 0) + '</div><div class="card-sub">' + (DATA.commit_intents || 0) + ' commit intent(s) recorded</div></div>' +
    '</div>' +
    '<div class="dash-grid">' +
      '<div class="card strip-lime"><div class="card-label">Weekly Token Savings (7d)</div><div class="card-val">~' + (DATA.weekly_tokens_saved || 0).toLocaleString() + '</div><div class="card-sub">' + (DATA.weekly_queries ? Math.round(DATA.weekly_savings_pct || 0) + '% saved across ' + DATA.weekly_queries + ' packed queries' : 'no packed queries logged yet') + '</div></div>' +
      '<div class="card"><div class="card-label">MCP Integrations</div><div class="card-sub" style="color:var(--text);font-family:var(--mono);font-size:12.5px">' + esc(mcp) + '</div></div>' +
      '<div class="card"><div class="card-label">Installed Slash Skills</div><div class="card-sub" style="color:var(--text);font-family:var(--mono);font-size:12.5px">' + esc(skills) + '</div></div>' +
    '</div>' +
    '<div class="card"><div class="card-label">Recent Decisions, Intents &amp; [AVOID] Lessons</div>' + notesHtml + '</div>';
}

// Zoom & drag-to-pan
const svgHost = document.getElementById('svgHost');
svgHost.addEventListener('mousedown', e => {
  if (e.target.closest('.node')) return;
  isDragging = true;
  dragStartX = e.clientX - panX;
  dragStartY = e.clientY - panY;
  svgHost.classList.add('dragging');
});
window.addEventListener('mousemove', e => {
  if (!isDragging) return;
  panX = e.clientX - dragStartX;
  panY = e.clientY - dragStartY;
  applyTransform();
});
window.addEventListener('mouseup', () => { isDragging = false; svgHost.classList.remove('dragging'); });
svgHost.addEventListener('wheel', e => {
  if (!e.ctrlKey && !e.metaKey) return;
  e.preventDefault();
  zoom = Math.max(0.3, Math.min(2.4, zoom * (e.deltaY < 0 ? 1.12 : 0.9)));
  applyTransform();
}, { passive: false });
document.getElementById('zoomInBtn').addEventListener('click', () => { zoom = Math.min(2.4, zoom * 1.15); applyTransform(); });
document.getElementById('zoomOutBtn').addEventListener('click', () => { zoom = Math.max(0.3, zoom * 0.85); applyTransform(); });
document.getElementById('zoomResetBtn').addEventListener('click', () => { zoom = 1; panX = 16; panY = 16; applyTransform(); });
document.getElementById('zoomFitBtn').addEventListener('click', fitDiagram);

// Theme toggle
document.getElementById('themeBtn').addEventListener('click', (e) => {
  document.body.classList.toggle('dark');
  e.target.textContent = document.body.classList.contains('dark') ? 'Light' : 'Dark';
  renderDiagram(document.getElementById('searchInput').value);
});

const LANE_COLORS = ['#059669', '#2563eb', '#d97706', '#db2777', '#7c3aed', '#0891b2'];

function renderHistory() {
  const rowsHost = document.getElementById('histRows');
  const commits = DATA.history || [];
  document.getElementById('histCount').textContent = commits.length + ' commit(s) across branches · click any commit to inspect intent & changed files';
  if (!commits.length) {
    rowsHost.innerHTML = '<div class="empty" style="padding:18px">No git history found in this folder.</div>';
    renderCommitInspector();
    return;
  }
  if (!selectedCommitSHA) selectedCommitSHA = commits[0].sha;
  rowsHost.innerHTML = commits.map(c => {
    const color = LANE_COLORS[c.lane % LANE_COLORS.length];
    const dotX = 12 + Math.min(c.lane, 4) * 14;
    const laneSvg = '<svg width="76" height="22" viewBox="0 0 76 22" style="display:block">' +
      '<line x1="' + dotX + '" y1="0" x2="' + dotX + '" y2="22" stroke="' + color + '" stroke-width="2" opacity="0.5"/>' +
      '<circle cx="' + dotX + '" cy="11" r="4.8" fill="' + color + '" stroke="var(--panel)" stroke-width="1.6"/>' +
      '</svg>';
    const refPills = (c.refs || []).slice(0, 2).map(r => '<span class="ref-pill">' + esc(r) + '</span>').join('') +
      (c.intent ? '<span class="ref-pill intent">intent</span>' : '');
    return '<div class="commit-row' + (selectedCommitSHA === c.sha ? ' active' : '') + '" data-sha="' + esc(c.sha) + '">' +
      '<div>' + laneSvg + '</div>' +
      '<div class="commit-sha">' + esc(c.short_sha) + '</div>' +
      '<div class="commit-msg" title="' + esc(c.subject) + '">' + esc(c.subject) + '</div>' +
      '<div class="commit-refs">' + refPills + '</div>' +
    '</div>';
  }).join('');
  rowsHost.querySelectorAll('.commit-row').forEach(el => {
    el.addEventListener('click', () => {
      selectedCommitSHA = el.getAttribute('data-sha');
      renderHistory();
    });
  });
  renderCommitInspector();
}

function renderCommitInspector() {
  const panel = document.getElementById('commitPanel');
  const c = (DATA.history || []).find(x => x.sha === selectedCommitSHA);
  if (!c) {
    panel.innerHTML = '<h2>Commit Guide</h2><div class="box empty">Select a commit on the left to inspect its saved ContextOS intent and changed files.</div>';
    return;
  }
  const dateStr = c.date_unix ? new Date(c.date_unix * 1000).toLocaleString() : '';
  const intentHtml = c.intent
    ? '<span class="badge">Intent recorded</span><div style="margin-top:6px">' + esc(c.intent) + '</div>'
    : '<span class="empty">No intent recorded for this commit yet (saved automatically when committing via ContextOS).</span>';
  const filesHtml = (c.files && c.files.length)
    ? c.files.map(f => '<div class="file-row"><span class="st ' + esc(f.status) + '">' + esc(f.status) + '</span><span>' + esc(f.path) + '</span></div>').join('')
    : '<div class="empty">No file diff info available.</div>';
  const refsHtml = (c.refs && c.refs.length) ? '<div class="chips" style="margin-top:6px">' + c.refs.map(r => '<span class="ref-pill">' + esc(r) + '</span>').join('') + '</div>' : '';

  panel.innerHTML =
    '<h2>' + esc(c.short_sha) + '</h2>' +
    '<div class="meta">' + esc(c.author) + (dateStr ? ' · ' + esc(dateStr) : '') + '</div>' +
    refsHtml +
    '<div class="box"><strong>' + esc(c.subject) + '</strong></div>' +
    '<div><h3>ContextOS Intent</h3><div class="box">' + intentHtml + '</div></div>' +
    '<button class="btn primary" id="showInDiagramBtn">Show changes in Diagram →</button>' +
    '<div><h3>Changed Files (' + (c.files ? c.files.length : 0) + ')</h3><div class="box">' + filesHtml + '</div></div>';

  panel.querySelector('#showInDiagramBtn')?.addEventListener('click', () => {
    focusCommit = c;
    document.getElementById('focusText').textContent = 'Viewing commit ' + c.short_sha + ' — ' + c.subject + ' (' + (c.modules ? c.modules.length : 0) + ' module(s) touched)';
    document.getElementById('focusBanner').classList.add('show');
    document.querySelectorAll('.tab[data-tab]').forEach(b => b.classList.remove('active'));
    document.querySelectorAll('.pane').forEach(p => p.classList.remove('active'));
    document.querySelector('.tab[data-tab="diagram"]').classList.add('active');
    document.getElementById('pane-diagram').classList.add('active');
    renderDiagram(document.getElementById('searchInput').value, true);
  });
}

document.getElementById('clearFocusBtn').addEventListener('click', () => {
  focusCommit = null;
  document.getElementById('focusBanner').classList.remove('show');
  renderDiagram(document.getElementById('searchInput').value);
});
document.getElementById('copyGitGraphBtn').addEventListener('click', () => navigator.clipboard?.writeText(DATA.git_graph || ''));

function renderFlowsTab() {
  const listEl = document.getElementById('flowList');
  const panelEl = document.getElementById('flowPanel');
  if (flowSubTab === 'seq') {
    const flows = DATA.flows || [];
    if (!flows.length) {
      listEl.innerHTML = '<div class="empty" style="padding:18px">No resolved AST call chains found yet (run <code>cos sync</code> in a code repo with function calls).</div>';
      panelEl.innerHTML = '<h2>Call Sequence</h2><div class="box empty">Select a traced entry symbol to view its step-by-step call sequence.</div>';
      return;
    }
    if (selectedFlowIdx >= flows.length) selectedFlowIdx = 0;
    listEl.innerHTML = flows.map((f, i) =>
      '<div class="commit-row' + (i === selectedFlowIdx ? ' active' : '') + '" style="grid-template-columns:minmax(0,1fr) auto" data-fidx="' + i + '">' +
        '<div><div class="commit-msg">' + esc(f.entry) + '</div><div class="meta">' + esc(f.file) + '</div></div>' +
        '<span class="ref-pill intent">' + f.steps.length + ' steps</span>' +
      '</div>'
    ).join('');
    listEl.querySelectorAll('[data-fidx]').forEach(el => {
      el.addEventListener('click', () => { selectedFlowIdx = Number(el.dataset.fidx); renderFlowsTab(); });
    });
    const cur = flows[selectedFlowIdx];
    const stepsHtml = cur.steps.map(st =>
      '<div class="file-row"><span class="st M">→</span><span><strong>' + esc(st.from) + '</strong> → <strong>' + esc(st.to) + '</strong><br/><span class="meta">' + esc(st.to_file) + (st.line ? ':' + st.line : '') + '</span></span></div>'
    ).join('');
    panelEl.innerHTML =
      '<h2>' + esc(cur.entry) + '</h2>' +
      '<div class="meta">' + esc(cur.file) + '</div>' +
      '<div><h3>Step-by-step Call Chain</h3><div class="box">' + stepsHtml + '</div></div>' +
      '<div><h3>Mermaid sequenceDiagram</h3><div class="box" style="font-family:var(--mono);font-size:11px;white-space:pre-wrap">' + esc(cur.mermaid) + '</div></div>';
  } else if (flowSubTab === 'er') {
    const tables = DATA.tables || [];
    if (!tables.length) {
      listEl.innerHTML = '<div class="empty" style="padding:18px">No SQL <code>CREATE TABLE</code> schemas detected in this repository.</div>';
      panelEl.innerHTML = '<h2>DB Schema (ER)</h2><div class="box empty">Add or index <code>.sql</code> / schema migration files to inspect real tables and foreign keys.</div>';
      return;
    }
    if (selectedTableIdx >= tables.length) selectedTableIdx = 0;
    listEl.innerHTML = tables.map((t, i) =>
      '<div class="commit-row' + (i === selectedTableIdx ? ' active' : '') + '" style="grid-template-columns:minmax(0,1fr) auto" data-tidx="' + i + '">' +
        '<div><div class="commit-msg">' + esc(t.name) + '</div><div class="meta">' + esc(t.file) + '</div></div>' +
        '<span class="ref-pill">' + (t.columns ? t.columns.length : 0) + ' cols</span>' +
      '</div>'
    ).join('');
    listEl.querySelectorAll('[data-tidx]').forEach(el => {
      el.addEventListener('click', () => { selectedTableIdx = Number(el.dataset.tidx); renderFlowsTab(); });
    });
    const t = tables[selectedTableIdx];
    const colsHtml = (t.columns || []).filter(c => c.type !== 'ref').map(c =>
      '<div class="file-row">' +
        (c.pk ? '<span class="st A">PK</span>' : (c.fk ? '<span class="st M">FK</span>' : '<span class="st R">·</span>')) +
        '<span><strong>' + esc(c.name) + '</strong> <span class="meta">' + esc(c.type) + (c.fk ? ' → ' + esc(c.fk) : '') + '</span></span>' +
      '</div>'
    ).join('') || '<div class="empty">No columns parsed.</div>';
    panelEl.innerHTML =
      '<h2>' + esc(t.name) + '</h2>' +
      '<div class="meta">' + esc(t.file) + '</div>' +
      '<div><h3>Columns</h3><div class="box">' + colsHtml + '</div></div>' +
      '<div><h3>Mermaid erDiagram</h3><div class="box" style="font-family:var(--mono);font-size:11px;white-space:pre-wrap;max-height:240px;overflow:auto">' + esc(DATA.er_mermaid || '') + '</div></div>';
  } else {
    const links = DATA.api_links || [];
    if (!links.length) {
      listEl.innerHTML = '<div class="empty" style="padding:18px">No HTTP routes or <code>fetch</code>/<code>axios</code> calls detected in this repository.</div>';
      panelEl.innerHTML = '<h2>API Routes</h2><div class="box empty">Routes from NestJS, Express, Go, FastAPI/Flask and calls from <code>fetch</code>/<code>axios</code> appear here (read-only, current repo only).</div>';
      return;
    }
    if (selectedAPIIdx >= links.length) selectedAPIIdx = 0;
    listEl.innerHTML = links.map((l, i) =>
      '<div class="commit-row' + (i === selectedAPIIdx ? ' active' : '') + '" style="grid-template-columns:56px minmax(0,1fr) auto" data-aidx="' + i + '">' +
        '<span class="ref-pill">' + esc(l.method) + '</span>' +
        '<div class="commit-msg" style="font-family:var(--mono)">' + esc(l.path) + '</div>' +
        '<span class="ref-pill' + (l.matched ? ' intent' : '') + '">' + (l.matched ? 'linked' : ((l.back && l.back.length) ? 'backend' : 'frontend')) + '</span>' +
      '</div>'
    ).join('');
    listEl.querySelectorAll('[data-aidx]').forEach(el => {
      el.addEventListener('click', () => { selectedAPIIdx = Number(el.dataset.aidx); renderFlowsTab(); });
    });
    const l = links[selectedAPIIdx];
    const fmtList = (arr, cls, tag) => (arr && arr.length)
      ? arr.map(x => '<div class="file-row"><span class="st ' + cls + '">' + tag + '</span><span>' + esc(x.file) + ':' + x.line + ' <span class="meta">(' + esc(x.method) + ')</span></span></div>').join('')
      : '<div class="empty">none detected in this repo</div>';
    panelEl.innerHTML =
      '<h2>' + esc(l.method + ' ' + l.path) + '</h2>' +
      '<div>' + (l.matched ? '<span class="badge">Frontend ↔ Backend linked</span>' : '<span class="badge plain">Single side detected</span>') + '</div>' +
      '<div><h3>Frontend Callers</h3><div class="box">' + fmtList(l.front, 'M', 'FE') + '</div></div>' +
      '<div><h3>Backend Handlers</h3><div class="box">' + fmtList(l.back, 'A', 'BE') + '</div></div>' +
      '<div><h3>Mermaid API Flow</h3><div class="box" style="font-family:var(--mono);font-size:11px;white-space:pre-wrap;max-height:220px;overflow:auto">' + esc(DATA.api_mermaid || '') + '</div></div>';
  }
}

document.querySelectorAll('#pane-flows [data-sub]').forEach(btn => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('#pane-flows [data-sub]').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    flowSubTab = btn.dataset.sub;
    renderFlowsTab();
  });
});
document.getElementById('copyFlowMermaidBtn').addEventListener('click', () => {
  const txt = flowSubTab === 'seq'
    ? ((DATA.flows && DATA.flows[selectedFlowIdx]) ? DATA.flows[selectedFlowIdx].mermaid : '')
    : flowSubTab === 'er' ? (DATA.er_mermaid || '') : (DATA.api_mermaid || '');
  navigator.clipboard?.writeText(txt);
});

document.querySelectorAll('.tab[data-tab]').forEach(btn => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('.tab[data-tab]').forEach(b => b.classList.remove('active'));
    document.querySelectorAll('.pane').forEach(p => p.classList.remove('active'));
    btn.classList.add('active');
    document.getElementById('pane-' + btn.dataset.tab).classList.add('active');
    if (btn.dataset.tab === 'history') renderHistory();
    if (btn.dataset.tab === 'flows') renderFlowsTab();
    if (btn.dataset.tab === 'ingest') buildDigest();
    if (btn.dataset.tab === 'dashboard') renderDashboard();
  });
});

document.getElementById('searchInput').addEventListener('input', e => renderDiagram(e.target.value));
['modFilter','incSummaries','incSymbols','incNotes','incMermaid'].forEach(id => {
  document.getElementById(id).addEventListener('change', buildDigest);
});
document.getElementById('copyMermaidBtn').addEventListener('click', () => navigator.clipboard?.writeText(DATA.mermaid || ''));
document.getElementById('copyDigestBtn').addEventListener('click', () => navigator.clipboard?.writeText(document.getElementById('digestOut').value));
document.getElementById('dlDigestBtn').addEventListener('click', () => {
  const blob = new Blob([document.getElementById('digestOut').value], { type: 'text/markdown' });
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = DATA.repo + '-digest.md';
  a.click();
});
document.getElementById('refreshBtn').addEventListener('click', async () => {
  try {
    const res = await fetch('/api/data');
    if (res.ok) { DATA = await res.json(); renderHeader(); renderDiagram(document.getElementById('searchInput').value); renderGuide(); renderHistory(); renderFlowsTab(); populateIngestFilter(); buildDigest(); renderDashboard(); }
  } catch (_) {}
});

renderHeader();
renderDiagram('', true);
renderGuide();
renderHistory();
renderFlowsTab();
populateIngestFilter();
buildDigest();
renderDashboard();
</script>
</body>
</html>
`
