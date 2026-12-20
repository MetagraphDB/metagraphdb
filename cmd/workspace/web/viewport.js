// Keep a single world coordinate system for the overview and editable detail.
const overview = $("overview");
let hits = [];
function prepareViewport() {
  const scene = graph.scene;
  scene.virtual = positions.size + scene.links.length > 110 || scene.depth > 8;
  scene.mapDirty = true;
  bounds = null;
  hits = [];
  svg.style.cursor = "";
  overview.hidden = true;
  svg.replaceChildren();
}

function sceneBounds() {
  let left = Infinity,
    top = Infinity,
    right = -Infinity,
    bottom = -Infinity;
  for (const b of positions.values()) {
    left = Math.min(left, b.x - b.w / 2);
    top = Math.min(top, b.y - b.h / 2);
    right = Math.max(right, b.x + b.w / 2);
    bottom = Math.max(bottom, b.y + b.h / 2);
  }
  return { x: left - 60, y: top - 110, width: right - left + 120, height: bottom - top + 160 };
}

function visibleIn(b, rect, pad = 0) {
  return (
    b.x + b.w / 2 >= rect.x - pad &&
    b.x - b.w / 2 <= rect.x + rect.width + pad &&
    b.y + b.h / 2 >= rect.y - pad &&
    b.y - b.h / 2 <= rect.y + rect.height + pad
  );
}

function paintViewport(scale) {
  const rect = svg.viewBox.baseVal;
  const scene = graph.scene;
  const visible = [];
  const aggregate = scale < 0.46;
  // Descend only into groups intersecting the viewport, in painter's order.
  const queue = [scene.root];
  for (const parent of queue) {
    for (const b of parent.children) {
      if (!visibleIn(b, rect, 130) || response.hiddenIds?.has(b.id)) continue;
      visible.push(b);
      if (b.expanded && (!aggregate || (b.w * scale > 210 && b.h * scale > 88))) queue.push(b);
    }
  }
  hits = [];
  if (aggregate || visible.length > 900) {
    svg.replaceChildren();
    drawOverview(visible, queue, rect, scale);
    return;
  }
  overview.hidden = true;
  svg.style.cursor = "";
  const ids = new Set(visible.map((b) => b.id));
  const links = scene.links.filter((l) => ids.has(l.from) || ids.has(l.to));
  // A high degree hub can have more incident edges than fit in the DOM.
  // Draw its connections underneath the interactive foreground.
  if (links.length > 1200) {
    const ctx = canvasContext();
    ctx.beginPath();
    for (const l of links) {
      if (response.hiddenIds?.has(l.edge.id)) continue;
      const a = positions.get(l.from),
        b = positions.get(l.to);
      ctx.moveTo((a.x - rect.x) * scale, (a.y - rect.y) * scale);
      ctx.lineTo((b.x - rect.x) * scale, (b.y - rect.y) * scale);
    }
    ctx.lineWidth = 1;
    ctx.strokeStyle = paint.edge + "66";
    ctx.stroke();
    drawSVG(
      visible,
      links.filter((l) => l.edge.id === selected || (ids.has(l.from) && ids.has(l.to))).slice(0, 1200),
    );
  } else drawSVG(visible, links);
}

function canvasContext() {
  const dpr = Math.min(2, window.devicePixelRatio || 1);
  overview.hidden = false;
  overview.width = Math.ceil(svg.clientWidth * dpr);
  overview.height = Math.ceil(svg.clientHeight * dpr);
  const ctx = overview.getContext("2d");
  ctx.scale(dpr, dpr);
  return ctx;
}

function drawOverview(visible, parents, rect, k) {
  const ctx = canvasContext();
  const px = (b) => (b.x - rect.x) * k;
  const py = (b) => (b.y - rect.y) * k;
  const open = new Set(parents);
  const ids = new Set(visible.map((b) => b.id));
  ctx.beginPath();
  for (const parent of parents) {
    for (const [from, to] of parent.arcs) {
      if (!ids.has(from) && !ids.has(to)) continue;
      const a = positions.get(from),
        b = positions.get(to);
      if (response.hiddenIds?.has(from) || response.hiddenIds?.has(to)) continue;
      ctx.moveTo(px(a), py(a));
      ctx.lineTo(px(b), py(b));
    }
  }
  ctx.strokeStyle = paint.edge + "55";
  ctx.stroke();
  ctx.textBaseline = "middle";
  for (const b of visible) {
    const x = px(b),
      y = py(b);
    const ink = b.fragment ? zoneColor(b.fragment.id) : "#5264d9";
    const w = Math.max(3, b.w * k),
      h = Math.max(3, b.h * k);
    const active = inFocus(b.id);
    // Sample intermediate contours on a deep chain. At full detail every
    // boundary is drawn again at its original coordinates.
    const stride = Math.max(1, Math.ceil(20 / (k * 66)));
    if (b.expanded && open.has(b) && graph.scene.depth > 8 && !active && (b.level - 1) % stride) continue;
    const grouped = b.expanded && !open.has(b);
    ctx.beginPath();
    if (b.round) ctx.arc(x, y, w / 2, 0, Math.PI * 2);
    else if (b.expanded) ctx.roundRect(x - w / 2 + 0.5, y - h / 2 + 0.5, w - 1, h - 1, Math.min(6, h / 5));
    else ctx.arc(x, y, Math.max(1.8, 32 * k), 0, 2 * Math.PI);
    ctx.fillStyle = b.expanded ? (grouped ? paint.paper : ink + "09") : ink;
    ctx.fill();
    ctx.lineWidth = active ? 2.5 : 1;
    ctx.strokeStyle = active ? paint.accent : ink + "b8";
    ctx.stroke();
    if (grouped && b.overlaps) {
      ctx.fillStyle = paint.zones[0];
      if (b.round) {
        ctx.beginPath();
        ctx.arc(x, y, w / 2, Math.PI * 0.82, Math.PI * 1.18);
        ctx.strokeStyle = ctx.fillStyle;
        ctx.lineWidth = Math.min(4, w / 5);
        ctx.stroke();
      } else ctx.fillRect(x - w / 2 + 2, y - h / 2 + 2, Math.min(4, w / 5), Math.max(1, h - 4));
    }
    if (b.expanded && !grouped && graph.scene.depth > 8 && w > 128) {
      ctx.fillStyle = ink;
      ctx.font = "600 12px system-ui";
      ctx.fillText(title(b.object), b.round ? x - 36 : x - w / 2 + 9, y - h / 2 + 12, b.round ? 72 : w - 18);
    }
    if (grouped && w >= 84 && h >= 32) {
      const name = title(b.object);
      ctx.fillStyle = paint.ink;
      ctx.font = "600 12px system-ui";
      ctx.fillText(name, x - w / 2 + 10, y - (h >= 48 ? 9 : 0), w - 18);
      if (h >= 48) {
        ctx.font = "11px system-ui";
        ctx.fillStyle = paint.muted;
        ctx.fillText(
          tr("Состав ") + b.fragment.members.size + (b.overlaps ? "   ∩ " + b.overlaps : ""),
          x - w / 2 + 10,
          y + 10,
          w - 18,
        );
      }
    }
    if (b.contours?.length > 1 && !b.expanded) {
      ctx.beginPath();
      ctx.arc(x, y, Math.max(3, 40 * k), 0, 2 * Math.PI);
      ctx.strokeStyle = paint.zones[0];
      ctx.lineWidth = 2;
      ctx.stroke();
    }
    hits.push({ b, x, y, w, h });
  }
}

function overviewHit(e) {
  if (!hits.length) return;
  const r = svg.getBoundingClientRect();
  const x = e.clientX - r.left,
    y = e.clientY - r.top;
  for (let i = hits.length - 1; i >= 0; i--) {
    const h = hits[i];
    if (h.b.round && Math.hypot(x - h.x, y - h.y) > h.w / 2) continue;
    if (Math.abs(x - h.x) <= h.w / 2 && Math.abs(y - h.y) <= h.h / 2) return h.b;
  }
}
