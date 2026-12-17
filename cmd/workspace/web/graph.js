const $ = (id) => document.getElementById(id);
const esc = (s) =>
  String(s).replace(
    /[&<>"']/g,
    (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c],
  );
const paths = {
  network:
    "M7 7l10 4M7 17l10-4M5 9v6 M8 6a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M8 18a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M22 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0",
  book: "M12 6Q8 3 2 5v14q6-2 10 1 4-3 10-1V5Q16 3 12 6v14",
  play: "M6 4l13 8-13 8z",
  table: "M3 4h18v16H3zM3 10h18M3 15h18M10 10v10",
  fit: "M4 9V4h5m6 0h5v5m0 6v5h-5M9 20H4v-5",
  node: "M4 8l8-5 8 5v9l-8 5-8-5zM4 8l8 5 8-5m-8 5v9",
  edge: "M3 12h17m-6-6 6 6-6 6",
  fragment: "M4 8V4h4m8 0h4v4m0 8v4h-4m-8 0H4v-4M8 8h8v8H8z",
  Клиент: "M16 8a4 4 0 1 1-8 0 4 4 0 0 1 8 0M4 21v-2q0-5 8-5t8 5v2",
  Шлюз: "M3 8h17l-4-4M21 16H4l4 4",
  Партнёр: "M2 9l10-6 10 6zM5 12v6m5-6v6m4-6v6m5-6v6M3 21h18",
  Хранилище: "M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0",
};
const glyph = (name, size = 17) =>
  `<svg width="${size}" height="${size}" viewBox="0 0 24 24" stroke="currentColor" fill="none" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="${Object.hasOwn(paths, name) ? paths[name] : paths.node}"/></svg>`;
document.querySelectorAll("[data-icon]").forEach((el) => (el.innerHTML = glyph(el.dataset.icon)));
const colors = {
  Клиент: "#096e73",
  Шлюз: "#276183",
  Хранилище: "#b57517",
  Партнёр: "#af5061",
  edge: "#5587a1",
  fragment: "#276183",
};
for (const [ru, en] of Object.entries({
  Клиент: "Client", Шлюз: "Gateway", Хранилище: "Storage", Партнёр: "Partner",
})) {
  paths[en] = paths[ru];
  colors[en] = colors[ru];
}
const typeOf = (x) => (x.kind === "node" ? props(x).kind || "node" : x.kind);
const color = (x) => (Object.hasOwn(colors, typeOf(x)) ? colors[typeOf(x)] : "#103b59");
const labelKeys = { node: "auto", edge: "auto" };
const label = (x) => caption(x, labelKeys[x.kind]);
const title = (x) => label(x) || x.id;
const short = (s, max = 19) => esc(s.length > max ? s.slice(0, max - 1) + "…" : s);
const svg = $("canvas");
let positions, bounds, factor, camera, drag;
const zonePalette = ["#276183", "#096e73", "#16536a", "#ba5984", "#997026"];
function zoneColor(id) {
  const f = graph.fragments.get(id);
  return f && f.index !== undefined ? zonePalette[f.index % zonePalette.length] : "#8495ae";
}
function fit() {
  const paint = svg.getBBox();
  bounds = { w: paint.width + 38, h: paint.height + 32 };
  camera = { x: paint.x + paint.width / 2, y: paint.y + paint.height / 2 };
  factor = 1;
  view();
}
function view() {
  if (!svg.clientWidth || !bounds) return;
  const base = Math.max(
    0.00001,
    Math.min(1.25, (svg.clientWidth - 34) / bounds.w, (svg.clientHeight - 72) / bounds.h),
  );
  const w = svg.clientWidth / (factor * base),
    h = svg.clientHeight / (factor * base);
  svg.setAttribute("viewBox", `${camera.x - w / 2} ${camera.y - h / 2 + 21 / (factor * base)} ${w} ${h}`);
  $("scale").textContent = Math.round(factor * 100) + "%";
}
function zoom(ratio) {
  factor = Math.min(Math.max(12, bounds.w / 150, bounds.h / 150), Math.max(0.3, factor * ratio));
  view();
}
$("plus").onclick = () => zoom(1.25);
$("minus").onclick = () => zoom(0.8);
$("fit").onclick = fit;
new ResizeObserver(view).observe(svg);
svg.onwheel = (e) => {
  e.preventDefault();
  zoom(e.deltaY < 0 ? 1.12 : 1 / 1.12);
};
svg.onpointerdown = (e) => {
  if (e.button !== 0) return;
  const id = e.target.closest("[data-id]")?.dataset.id;
  drag = {
    id,
    toggle: e.target.closest("[data-toggle]")?.dataset.toggle,
    open: e.target.closest("[data-open]")?.dataset.open,
    x: e.clientX,
    y: e.clientY,
  };
  svg.setPointerCapture(e.pointerId);
};
svg.onpointermove = (e) => {
  if (!drag || !svg.hasPointerCapture(e.pointerId)) return;
  const dx = e.clientX - drag.x,
    dy = e.clientY - drag.y;
  if (!drag.moved && Math.hypot(dx, dy) < 4) return;
  drag.moved = true;
  drag.x = e.clientX;
  drag.y = e.clientY;
  const point = positions.get(drag.id),
    k = svg.viewBox.baseVal.width / svg.clientWidth;
  if (point) {
    moveBox(point, dx * k, dy * k);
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
  if (action.toggle) toggleOwner(action.toggle);
  else if (action.open) openFragment(action.open);
  else select(action.id);
};

function badge(id, x, y) {
  if (id) {
    const box = positions.get(graph.fragments.get(id)?.ownerId);
    if (box?.fragment) return toggleMark(box, x, y);
  }
  return id
    ? `<g transform="translate(${x} ${y})" data-open="${esc(id)}"><circle r="23" fill="transparent"/><title>${t("Открыть")} ${esc(id)}</title><circle r="13" fill="#276183" stroke="white" stroke-width="2.5"/><path d="M-5 0H5M0-5V5" stroke="white" stroke-width="2" stroke-linecap="round"/></g>`
    : "";
}
function inFocus(id) {
  if (selected === id || graph.fragments.get(selected)?.members.has(id)) return true;
  const edge = graph.edges.get(selected);
  const anchor = graph.scene.anchor;
  return !!edge && (anchor.get(edge.fromId) === id || anchor.get(edge.toId) === id);
}
function item(x) {
  const p = positions.get(x.id);
  const groups = [...x.groups].filter((id) => id !== p.parent?.fragment?.id);
  const bands = groups
    .map(
      (id, i) =>
        `<circle r="${38 + 5 * i}" stroke="${zoneColor(id)}" stroke-width="4" fill="none"><title>${t("Входит в")} ${esc(id)}</title></circle>`,
    )
    .join("");
  const ring = inFocus(x.id)
    ? `<circle r="${44 + groups.length * 5}" fill="${color(x)}15" stroke="${color(x)}" stroke-width="2"/>`
    : "";
  return `<g data-id="${esc(x.id)}" transform="translate(${p.x} ${p.y})"><title>${esc(title(x))}</title>
    ${ring}${bands}<circle class="body" r="33" fill="${x.stub ? "#fff" : color(x)}" stroke="${x.stub ? "#658da3" : "white"}" stroke-width="2" stroke-dasharray="${x.stub ? "5 4" : "none"}"/>
    <g transform="translate(-15 -15)" color="${x.stub ? "#658da3" : "white"}">${glyph(typeOf(x), 30)}</g>
    <text y="62" class="caption">${short(label(x))}</text>${badge(x.fragmentId, 28, -25)}</g>`;
}
function draw() {
  const content = `<defs><marker id="arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0L10 5 0 10Z" fill="#658da3"/></marker></defs>`;

  svg.innerHTML =
    content +
    `<defs><marker id="active" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="5" markerHeight="5" orient="auto"><path d="M0 0L10 5 0 10Z" fill="#084058"/></marker></defs>` +
    sceneSVG();
}
