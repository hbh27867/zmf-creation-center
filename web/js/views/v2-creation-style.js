const STYLE_ID = "zmf-v2-creation-style";
const CSS = `
.v2-darkroom{--v2-ink:#e8e3d7;--v2-muted:#a9aca4;--v2-paper:#202724;--v2-line:#46504a;--v2-celadon:#2e3934;--v2-red:#d18270;background:#181d1b;color:var(--v2-ink);padding:18px;border-radius:12px}
.v2-darkroom .v2-page-head{border-color:var(--v2-line)}.v2-darkroom .v2-eyebrow{color:#b7a780}.v2-darkroom .card,.v2-darkroom .v2-note-card{background:#242b28;border-color:var(--v2-line);color:var(--v2-ink)}
.v2-darkroom input,.v2-darkroom select,.v2-darkroom textarea{background:#1b211f;color:var(--v2-ink);border-color:var(--v2-line)}
.v2-darkroom .v2-art{background:#101412}.v2-darkroom .v2-image-missing{background:#141917;color:#a9aca4}
.v2-darkroom .v2-empty{border-color:var(--v2-line);background:#1c2220}.v2-darkroom .v2-section-head{background:#282f2c}
.v2-darkroom .v2-annotation-stage{background:#101412;border-color:#4b554f}.v2-darkroom .v2-timeline-card{background:#1d2321;border-color:var(--v2-line)}
.v2-darkroom .v2-node{background:#242b28;border-color:#59635c}.v2-darkroom .v2-node-edge{background:#303834;border-color:var(--v2-line)}
.v2-darkroom .v2-compare-card{background:#242b28;border-color:var(--v2-line)}.v2-darkroom .muted{color:var(--v2-muted)}
.v2-review-inspector{display:grid;gap:14px}.v2-annotation-stage{position:relative;overflow:hidden;border:1px solid var(--v2-line);border-radius:10px;background:#111;cursor:crosshair;min-height:220px}
.v2-annotation-stage .v2-art{aspect-ratio:16/9;object-fit:contain}.v2-annotation-dot{position:absolute;width:24px;height:24px;margin:-12px 0 0 -12px;border:2px solid #fff8e8;border-radius:50%;background:#a84b3b;color:#fff;font:600 11px/20px sans-serif;text-align:center;box-shadow:0 1px 6px #0008;pointer-events:none}
.v2-annotation-tools{display:flex;gap:10px;align-items:end;flex-wrap:wrap}.v2-annotation-tools .field{flex:1;min-width:160px}.v2-annotation-list{display:flex;gap:6px;flex-wrap:wrap}.v2-annotation-chip{border:1px solid var(--v2-line);border-radius:12px;padding:3px 7px;background:transparent;color:inherit;font-size:12px}
.v2-timeline-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(190px,1fr));gap:12px}.v2-timeline-card{padding:10px;border:1px solid var(--v2-line);border-radius:9px;background:var(--v2-paper)}.v2-timeline-card .v2-art{aspect-ratio:16/9;margin-bottom:8px}.v2-timeline-card.is-picked{outline:2px solid var(--v2-red)}
.v2-compare-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:14px}.v2-compare-card{display:grid;gap:10px;border:1px solid var(--v2-line);border-radius:10px;padding:12px;background:var(--v2-paper)}.v2-compare-card .v2-art{aspect-ratio:16/9}.v2-compare-card pre{max-height:220px;overflow:auto;white-space:pre-wrap;font-size:11px}
.v2-node-page{display:grid;grid-template-columns:minmax(0,1fr) minmax(270px,340px);gap:18px}.v2-node-board{display:flex;flex-direction:column;gap:12px;padding:18px;border:1px dashed var(--v2-line);border-radius:12px;min-height:420px}
.v2-node{display:grid;gap:8px;padding:12px;border:1px solid var(--v2-line);border-radius:10px;background:var(--v2-paper)}.v2-node header{display:flex;justify-content:space-between;gap:8px}.v2-node-fields{display:flex;gap:8px;flex-wrap:wrap}.v2-node-edge{display:flex;align-items:center;justify-content:center;gap:8px;padding:7px;border:1px solid var(--v2-line);border-radius:8px;background:var(--v2-celadon);font-size:12px}
.v2-node-sidebar{display:grid;gap:14px;align-content:start}.v2-kv{display:flex;justify-content:space-between;gap:12px;padding:5px 0;border-bottom:1px solid var(--v2-line)}
@media(max-width:900px){.v2-node-page{grid-template-columns:1fr}.v2-darkroom{padding:8px}}
@media(prefers-reduced-motion:reduce){.v2-darkroom *{animation:none!important;transition:none!important}}
`;
export function installCreationStyles() {
  if (typeof document === "undefined" || document.getElementById(STYLE_ID)) return;
  const style = document.createElement("style");
  style.id = STYLE_ID;
  style.textContent = CSS;
  document.head.appendChild(style);
}
