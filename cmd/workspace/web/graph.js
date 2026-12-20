const $ = (id) => document.getElementById(id);
const esc = (s) =>
  String(s).replace(
    /[&<>"']/g,
    (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c],
  );
const colors = {
  Клиент: "#138d89",
  Шлюз: "#1879bc",
  Хранилище: "#d48a1a",
  Партнёр: "#cf5579",
  edge: "#66819f",
  fragment: "#7c5cd5",
};

for (const [ru, en] of Object.entries({
  Клиент: "Client",
  Шлюз: "Gateway",
  Хранилище: "Storage",
  Партнёр: "Partner",
})) {
  paths[en] = paths[ru];
  colors[en] = colors[ru];
}
const typeOf = (x) => (x.kind === "node" ? props(x).kind || "node" : x.kind);
const color = (x) => (Object.hasOwn(colors, typeOf(x)) ? colors[typeOf(x)] : "#5264d9");
const labelKeys = { node: "auto", edge: "auto" };
const label = (x) => caption(x, labelKeys[x.kind]);
const title = (x) => label(x) || x.id;
const short = (s, max = 19) => esc(s.length > max ? s.slice(0, max - 1) + "…" : s);
const svg = $("canvas");
let positions, bounds, factor, camera, drag;
// Canvas and exported SVG need literal colours, including for hidden tabs.
let paint;
function setTheme(dark) {
  document.body.classList.toggle("dark", dark);
  const css = getComputedStyle(document.body);
  const token = (name) => css.getPropertyValue("--" + name).trim();
  paint = {
    ink: token("ink"),
    muted: token("muted"),
    canvas: token("canvas"),
    paper: token("paper"),
    border: token("border"),
    accent: token("blue"),
    edge: dark ? "#8392ac" : "#8399b6",
    part: dark ? "#80a6e8" : "#4778ba",
    zones: Array.from({ length: 5 }, (_, i) => token("zone-" + i)),
  };
  if (!graph?.scene) return;
  graph.scene.mapDirty = true;
  draw();
}
function zoneColor(id) {
  const f = graph.fragments.get(id);
  return f && f.index !== undefined ? paint.zones[f.ink] : "#8495ae";
}
function fit() {
  const scene = graph.scene.virtual ? sceneBounds() : svg.getBBox();
  bounds = { w: scene.width + 38, h: scene.height + 32 };
  camera = { x: scene.x + scene.width / 2, y: scene.y + scene.height / 2 };
  factor = 1;
  view();
}
function baseScale() {
  return Math.max(
    0.00001,
    Math.min(1.25, (svg.clientWidth - 34) / bounds.w, (svg.clientHeight - 112) / bounds.h),
  );
}
function view() {
  if (!svg.clientWidth || !bounds || !graph?.scene) return;
  const base = baseScale();
  const w = svg.clientWidth / (factor * base),
    h = svg.clientHeight / (factor * base);
  svg.setAttribute("viewBox", `${camera.x - w / 2} ${camera.y - h / 2 + 5 / (factor * base)} ${w} ${h}`);
  svg.style.setProperty("--node-font", Math.min(26, Math.max(19, 12 / (factor * base))) + "px");
  if (graph.scene.virtual) paintViewport(factor * base);
  updateMinimap();
  $("scale").textContent = Math.round(factor * 100) + "%";
}
function zoom(ratio, event) {
  if (!bounds) return;
  const before = factor;
  factor = Math.min(Math.max(12, bounds.w / 150, bounds.h / 150), Math.max(0.3, factor * ratio));
  if (event) {
    const r = svg.getBoundingClientRect();
    const delta = (1 / before - 1 / factor) / baseScale();
    camera.x += (event.clientX - r.left - r.width / 2) * delta;
    camera.y += (event.clientY - r.top - r.height / 2 + 5) * delta;
  }
  view();
}
$("plus").onclick = () => zoom(1.25);
$("minus").onclick = () => zoom(0.8);
$("fit").onclick = fit;
new ResizeObserver(view).observe(svg);
svg.onwheel = (e) => {
  e.preventDefault();
  zoom(e.deltaY < 0 ? 1.12 : 1 / 1.12, e);
};
svg.onpointerdown = (e) => {
  if (e.button !== 0) return;
  const id = e.target.closest("[data-id]")?.dataset.id;
  drag = {
    id,
    aggregate: overviewHit(e)?.id,
    toggle: e.target.closest("[data-toggle]")?.dataset.toggle,
    open: e.target.closest("[data-open]")?.dataset.open,
    x: e.clientX,
    y: e.clientY,
  };
  svg.setPointerCapture(e.pointerId);
};
svg.onpointermove = (e) => {
  if (!drag || !svg.hasPointerCapture(e.pointerId)) {
    if (hits.length) {
      const b = overviewHit(e);
      svg.style.cursor = b ? "zoom-in" : "";
      svg.setAttribute("title", b ? title(b.object) : "");
    }
    return;
  }
  const dx = e.clientX - drag.x,
    dy = e.clientY - drag.y;
  if (!drag.moved && Math.hypot(dx, dy) < 4) return;
  drag.moved = true;
  drag.x = e.clientX;
  drag.y = e.clientY;
  const point = positions.get(drag.id),
    k = svg.viewBox.baseVal.width / svg.clientWidth;
  if (point && !response.pins?.has(point.id)) {
    moveBox(point, dx * k, dy * k);
    graph.scene.mapDirty = true;
    draw();
  } else {
    camera.x -= dx * k;
    camera.y -= dy * k;
    view();
  }
};
svg.onpointercancel = () => (drag = null);
svg.onpointerup = () => {
  const action = drag;
  drag = null;
  if (!action || action.moved) return;
  if (action.aggregate) focusOn(action.aggregate);
  else if (action.toggle) toggleOwner(action.toggle);
  else if (action.open) openFragment(action.open);
  else select(action.id);
};

function badge(id, x, y) {
  if (id) {
    const box = positions.get(graph.fragments.get(id)?.ownerId);
    if (box?.fragment) return toggleMark(box, x, y);
  }
  return id
    ? `<g transform="translate(${x} ${y})" data-open="${esc(id)}"><circle r="23" fill="transparent"/><title>${tr("Открыть")} ${esc(id)}</title><circle r="13" fill="#7954d5" stroke="white" stroke-width="2.5"/><path d="M-5 0H5M0-5V5" stroke="white" stroke-width="2" stroke-linecap="round"/></g>`
    : "";
}
function inFocus(id) {
  if (graph.scene.highlight?.has(id) || selected === id || graph.fragments.get(selected)?.members.has(id))
    return true;
  const edge = graph.edges.get(selected);
  const anchor = graph.scene.anchor;
  return !!edge && (anchor.get(edge.fromId) === id || anchor.get(edge.toId) === id);
}
function item(x) {
  const p = positions.get(x.id);
  const groups = p.contours?.length > 1 ? [] : [...x.groups].filter((id) => id !== p.parent?.fragment?.id);
  const bands = groups
    .map(
      (id, i) =>
        `<circle r="${38 + 5 * i}" stroke="${zoneColor(id)}" stroke-width="4" fill="none"><title>${tr("Входит в")} ${esc(id)}</title></circle>`,
    )
    .join("");
  const ring = inFocus(x.id)
    ? `<circle r="${44 + groups.length * 5}" fill="${color(x)}15" stroke="${color(x)}" stroke-width="2"/>`
    : "";
  return `<g data-id="${esc(x.id)}" transform="translate(${p.x} ${p.y})"><title>${esc(title(x))}</title>
    ${ring}${bands}<circle class="body" r="33" fill="${x.stub ? paint.paper : color(x)}" stroke="${x.stub ? paint.muted : paint.canvas}" stroke-width="2" stroke-dasharray="${x.stub ? "5 4" : "none"}"/>
    <g transform="translate(-15 -15)" color="${x.stub ? "#8397b6" : "white"}">${glyph(typeOf(x), 30)}</g>
    <text y="62" class="caption">${short(label(x))}</text>${badge(x.fragmentId, 28, -25)}</g>`;
}
function draw() {
  if (graph.scene.virtual) {
    if (bounds) view();
    return;
  }
  drawSVG();
  updateMinimap();
}
function drawSVG(visible, links) {
  const content = `<defs><marker id="arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0L10 5 0 10Z" fill="${paint.edge}"/></marker></defs>`;

  svg.innerHTML =
    content +
    `<defs><marker id="active" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="5" markerHeight="5" orient="auto"><path d="M0 0L10 5 0 10Z" fill="${paint.accent}"/></marker></defs>` +
    sceneSVG(visible, links);
  for (const id of response.hiddenIds || []) {
    for (const item of svg.querySelectorAll('[data-id="' + CSS.escape(id) + '"]'))
      item.style.display = "none";
  }
}
