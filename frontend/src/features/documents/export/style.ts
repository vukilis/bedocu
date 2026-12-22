// Stylesheet of an exported note (HTML file and Print): light, readable,
// self-contained (no fonts or images to fetch). Scoped to .bx so it can sit
// in the app's page while printing without touching the app's styles.
export const EXPORT_CSS = `
.bx{color-scheme:light;--fg:#1f2328;--muted:#59636e;--border:#d1d9e0;--soft:#f6f8fa;--accent:#0969da;
--pele-bg:#fff;--pele-fg:#1f2328;--pele-muted:#59636e;--pele-line:#59636e;--pele-surface:#f6f8fa;--pele-surface-alt:#eef1f4;--pele-border:#9198a1;--pele-accent:#0969da;--pele-radius:4px;
max-width:46rem;margin:0 auto;padding:2rem 1.25rem;background:#fff;color:var(--fg);
font:16px/1.6 system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",Arial,sans-serif;word-wrap:break-word}
.bx *{box-sizing:border-box}
.bx>.bx-title{font-size:2em;margin:0 0 1rem;padding-bottom:.3em;border-bottom:1px solid var(--border)}
.bx h1,.bx h2,.bx h3,.bx h4,.bx h5,.bx h6{font-weight:600;line-height:1.25;margin:1.5em 0 .6em;break-after:avoid}
.bx h1{font-size:1.75em}.bx h2{font-size:1.45em;padding-bottom:.2em;border-bottom:1px solid var(--border)}
.bx h3{font-size:1.2em}.bx h4{font-size:1em}.bx h5{font-size:.9em}.bx h6{font-size:.85em;color:var(--muted)}
.bx p,.bx ul,.bx ol,.bx blockquote,.bx table,.bx pre,.bx figure,.bx dl{margin:0 0 1em}
.bx a{color:var(--accent);text-decoration:underline;text-underline-offset:2px}
.bx strong{font-weight:600}
.bx ul,.bx ol{padding-left:2em}.bx ul{list-style:disc}.bx ol{list-style:decimal}
.bx li+li{margin-top:.25em}.bx li>ul,.bx li>ol{margin:.25em 0 0}
.bx li.task-list-item{list-style:none}.bx li.task-list-item>p{margin:0}
.bx .task-list-item-checkbox{margin:0 .4em 0 -1.4em;vertical-align:middle}
.bx blockquote{margin-left:0;padding:0 1em;color:var(--muted);border-left:.25em solid var(--border)}
.bx hr{height:0;margin:1.5em 0;border:0;border-top:1px solid var(--border)}
.bx img{max-width:100%;height:auto}
.bx img.emoji{height:1.25em;width:auto;vertical-align:-.25em}
.bx code,.bx pre{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,"Liberation Mono",monospace;font-size:.875em}
.bx code{padding:.15em .35em;border-radius:4px;background:var(--soft)}
.bx pre{padding:.85em 1em;overflow-x:auto;line-height:1.45;border-radius:6px;background:var(--soft);white-space:pre}
.bx pre code{padding:0;background:none;font-size:1em}
.bx table{border-collapse:collapse;display:block;max-width:100%;overflow-x:auto}
.bx th,.bx td{padding:.4em .8em;border:1px solid var(--border)}
.bx th{font-weight:600;background:var(--soft)}
.bx tr:nth-child(2n) td{background:#fbfcfd}
.bx .mention{padding:0 .2em;border-radius:4px;background:#ddf4ff;color:#0550ae;font-weight:500}
.bx .tag{color:var(--accent)}
.bx .code-figure{border:1px solid var(--border);border-radius:6px;overflow:hidden}
.bx .code-figure>pre{margin:0;border-radius:0}
.bx .code-figure-head{display:flex;gap:.6em;align-items:center;padding:.35em .8em;font-size:.8em;color:var(--muted);border-bottom:1px solid var(--border);background:var(--soft)}
.bx .code-step-num{font-weight:600;color:var(--fg)}
.bx .diagram-svg{display:flex;justify-content:center;padding:1em;overflow-x:auto;background:#fff}
.bx .diagram-svg svg{max-width:100%;height:auto}
.bx .diagram-rendered>pre{display:none}
.bx .diagram-error{margin:0;padding:.4em .8em;font-size:.85em;color:#cf222e}
.bx pre,.bx figure,.bx img,.bx tr{break-inside:avoid}
`;
