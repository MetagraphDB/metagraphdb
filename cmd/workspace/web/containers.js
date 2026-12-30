// SVG for owner-bound containers. Coordinates belong to the presentation only.
// The original edge object is shared by both halves of an expanded metaedge.
function moveBox(box, dx, dy) {
  if (box.parent.round) {
    const p = box.parent;
    const radius = box.round ? box.w / 2 : Math.hypot(Math.max(72, box.w / 2), box.h / 2 + 12);
    const x = box.x + dx - p.x,
      y = box.y + dy - p.y;
    const ratio = Math.min(1, Math.max(0, p.w / 2 - radius - 2) / (Math.hypot(x, y) || 1));
    dx = p.x + x * ratio - box.x;
    dy = p.y + y * ratio - box.y;
  } else if (box.parent.id !== null) {
    const p = box.parent;
    dx = Math.max(p.x - p.w / 2 + box.w / 2 + 4 - box.x, Math.min(dx, p.x + p.w / 2 - box.w / 2 - 4 - box.x));
    dy = Math.max(
      p.y - p.h / 2 + box.h / 2 + 44 - box.y,
      Math.min(dy, p.y + p.h / 2 - box.h / 2 - 4 - box.y),
    );
  }
  const stack = [box];
  while (stack.length) {
    const b = stack.pop();
    b.x += dx;
    b.y += dy;
    for (const child of b.children) stack.push(child);
  }
}

function toggleMark(box, x, y) {
  const action = box.expanded ? tr("Свернуть") : tr("Раскрыть");
  return `<g data-toggle="${esc(box.id)}" transform="translate(${x} ${y})" tabindex="0" role="button" aria-expanded="${box.expanded}" aria-label="${action} ${esc(title(box.object))}">
    <title>${action} · ${esc(box.fragment.id)}</title>
    <circle r="21" fill="transparent"/><circle r="15" fill="${zoneColor(box.fragment.id)}" stroke="${paint.canvas}" stroke-width="2"/>
    <path d="M-6 0H6${box.expanded ? "" : "M0-6V6"}" stroke="${paint.paper}" stroke-width="2.5" stroke-linecap="round"/></g>`;
}

// A shared member may be in another branch (or moved there by dragging).
// Extend the actual filled silhouette around it. Mask out internal seams so
// the frame, bridges and member lobes have one continuous exterior border.
function contour(b, ink, focus, edge, obstacles) {
  const stroke = focus && !graph.scene.highlight?.has(b.id) ? paint.accent : ink;
  const dash = edge ? 'stroke-dasharray="10 4"' : "";
  const width = focus ? 3.6 : 2.5;
  const base = b.round
    ? `<circle cx="${b.w / 2}" cy="${b.h / 2}" r="${b.w / 2}"/>`
    : `<rect width="${b.w}" height="${b.h}" rx="24"/>`;
  let lobes = "",
    bridges = "";
  for (const child of b.shared) {
    if (
      b.round
        ? Math.hypot(child.x - b.x, child.y - b.y) +
            (child.round ? child.w / 2 : Math.hypot(child.w / 2, child.h / 2)) <=
          b.w / 2 + 0.1
        : Math.abs(child.x - b.x) + child.w / 2 <= b.w / 2 && Math.abs(child.y - b.y) + child.h / 2 <= b.h / 2
    )
      continue;
    const pad = 12 + child.contours.indexOf(b) * 6;
    const x = child.x - b.x + b.w / 2,
      y = child.y - b.y + b.h / 2;
    const w = Math.max(child.w + pad * 2, 150),
      h = child.h + pad * 2;
    if (x >= w / 2 && x <= b.w - w / 2 && y >= h / 2 && y <= b.h - h / 2) continue;
    if (b.round) {
      lobes += `<circle cx="${x}" cy="${y}" r="${Math.max(w, h) / 2}"/>`;
      continue;
    }
    lobes += `<rect x="${x - w / 2}" y="${y - h / 2 + 6}" width="${w}" height="${h}" rx="30"/>`;
    if (Math.max(Math.abs(child.x - b.x) - b.w / 2 - w / 2, Math.abs(child.y - b.y) - b.h / 2 - h / 2) > 64)
      continue;
    const route = bridgeRoute(b, child, obstacles);
    if (route.length > 1) {
      const path = route.map((p) => p.x - b.x + b.w / 2 + " " + (p.y - b.y + b.h / 2)).join(" L");
      bridges += `<path d="M${path}" stroke-linejoin="round"/>`;
    }
  }
  if (!lobes)
    return `<g fill="${ink}" fill-opacity="${b.level > 3 ? 0.012 : 0.075}" stroke="${stroke}" stroke-width="${width}" ${dash}>${base}</g>`;
  const id = "contour-" + b.fragment.index;
  const surface = `${base}${lobes}<g fill="none" stroke="currentColor" stroke-width="20">${bridges}</g>`;
  return `<mask id="${id}" x="-10%" y="-10%" width="120%" height="120%">
      <g stroke="white" stroke-width="16">${base}${lobes}</g>
      <g stroke="white" stroke-width="36">${bridges}</g>
      <g color="black" fill="black">${surface}</g></mask>
    <g fill="${ink}" color="${ink}" opacity="${b.level > 3 ? 0.02 : 0.09}">${surface}</g>
    <g mask="url(#${id})" stroke="${stroke}" fill="none" pointer-events="none">
      <g stroke-width="${width * 2}" ${dash}>${base}${lobes}</g>
      <g stroke-width="${20 + width * 2}">${bridges}</g>
    </g>`;
}

function intersectionSVG(b) {
  const owners = b.contours;
  if (!owners || owners.length < 2) return "";
  const names = owners.map((o) => title(o.object)).join(" ∩ ");
  const colors = owners.map((o) => zoneColor(o.fragment.id));
  const w = Math.max(146, b.w + 24),
    h = b.h + 20;
  const x = b.x - w / 2,
    y = b.y - h / 2 + 6;
  const bars = colors
    .map(
      (color, i) =>
        `<circle cx="${i * 35}" r="10" fill="${color}" stroke="${paint.canvas}" stroke-width="2"/>${i ? `<text x="${i * 35 - 17.5}" y="5" font-weight="bold" font-size="16">∩</text>` : ""}`,
    )
    .join("");
  return `<g data-id="${esc(b.id)}" data-intersection="${esc(owners.map((o) => o.fragment.id).join(" "))}">
    <title>${esc(names)}</title>
    <rect x="${x}" y="${y}" width="${w}" height="${h}" rx="24" fill="url(#intersection-hatch)"/>
    <g transform="translate(${b.x - (colors.length - 1) * 17.5} ${y + 1})">${bars}</g>
    </g>`;
}

function headerBox(b) {
  const { x = 0, y = -b.h / 2 + 23, w = b.w } = b.header || {};
  return { left: b.x + x - w / 2, y: b.y + y, w };
}

function containerSVG(b, obstacles) {
  const x = b.object,
    c = zoneColor(b.fragment.id);
  const left = b.x - b.w / 2,
    top = b.y - b.h / 2;
  const edge = x.kind === "edge" || b.fragment.ownerId?.startsWith("edge-");
  const focus = selected === b.fragment.id || inFocus(b.id);
  const name = x.kind === "fragment" ? b.fragment.ownerId || x.id : label(x);
  const kind = edge ? tr("Метаребро") : tr("Метавершина");
  const w = b.w,
    h = b.h;

  const header = headerBox(b);
  const inset = header.left - left;
  const offset = header.y - top - 23;
  const limit = Math.floor((header.w - 92) / 11);
  const fontCap = Math.max(17, (header.w - 92) / (0.62 * Math.max(1, Math.min(limit, name.length))));
  const empty = graph.complete || response.loaded.has(b.fragment.id) ? tr("Пусто") : tr("Состав не загружен");
  return `<g class="owner ${edge ? "metaedge" : "metanode"}" data-id="${esc(b.id)}" data-fragment="${esc(b.fragment.id)}" transform="translate(${left} ${top})">
    <title>${kind} · ${esc(title(x))} · ${esc(b.fragment.id)}</title>
    ${contour(b, c, focus, edge, obstacles)}
    <g transform="translate(${15 + inset} ${11 + offset})" color="${c}">${glyph(edge ? "edge" : "node", 25)}</g>
    <text class="owner-name" x="${48 + inset}" y="${30 + offset}" style="fill:${c};text-anchor:start;font-size:min(var(--node-font,19px),${fontCap}px)">${short(name, limit)}</text>

    ${b.children.length || b.shared.length ? "" : `<text x="${w / 2}" y="${h / 2 + 18}" class="link">${b.fragment.members.size ? tr("Состав в инспекторе") : empty}</text>`}
  </g>`;
}

// Place a port on the circle or the owner's border, not at its center.
function port(box, control, gap) {
  const dx = control.x - box.x,
    dy = control.y - box.y;
  const length = Math.hypot(dx, dy) || 1;
  let d = 35;
  if (box.round) d = box.w / 2;
  else if (box.expanded || box.object.kind !== "node") {
    d = length / Math.max(Math.abs(dx) / (box.w / 2), Math.abs(dy) / (box.h / 2), 0.0001);
  }
  return { x: box.x + (dx * (d + gap)) / length, y: box.y + (dy * (d + gap)) / length };
}
function sceneShape(link, bend) {
  const a = positions.get(link.from),
    b = positions.get(link.to);
  if (a === b) {
    const x = a.x,
      y = a.y - (a.expanded ? a.h / 2 : 24);
    const h = 96 + Math.abs(bend);
    return { d: `M${x - 24} ${y} c-77 -${h} 125 -${h} 48 -3`, x, y: y - 24 - 0.75 * h };
  }
  const dx = b.x - a.x,
    dy = b.y - a.y,
    len = Math.hypot(dx, dy) || 1;
  const ctrl = { x: (a.x + b.x) / 2 - (dy * bend) / len, y: (a.y + b.y) / 2 + (dx * bend) / len };
  // For an owner connected to its own contents the arrow runs on the
  // inside of the frame, from the nearest border to the member.
  function encloses(outer, inner) {
    for (let p = inner.parent; p; p = p.parent) if (p === outer) return true;
    return false;
  }
  let start, end;
  if (encloses(a, b) || b.contours?.includes(a)) {
    start = port(a, dx || dy ? b : { x: a.x + 1, y: a.y }, -1);
    end = port(b, start, 5);
  } else if (encloses(b, a) || a.contours?.includes(b)) {
    end = port(b, dx || dy ? a : { x: b.x + 1, y: b.y }, -5);
    start = port(a, end, 1);
  } else {
    start = port(a, ctrl, 1);
    end = port(b, ctrl, 5);
  }
  // Keep labels centered on the visible portion even when a box is wide.
  const mid = {
    x: (start.x + end.x) / 2 - (dy * bend) / len,
    y: (start.y + end.y) / 2 + (dx * bend) / len,
  };
  return {
    d: `M${start.x} ${start.y} Q${mid.x} ${mid.y} ${end.x} ${end.y}`,
    at(t) {
      const u = 1 - t;
      return {
        x: u * u * start.x + 2 * t * u * mid.x + t * t * end.x,
        y: u * u * start.y + 2 * t * u * mid.y + t * t * end.y,
      };
    },
  };
}
// Try nearby points on the curve before covering another edge caption.
// The grid bounds work for graphs with many independent components.
function labelPlacement() {
  const grid = new Map();
  return (curve, w) => {
    let point;
    for (const t of [0.5, 0.56, 0.44, 0.65, 0.35, 0.78, 0.22]) {
      const p = curve.at ? curve.at(t) : curve;
      const cells = [];
      for (let x = Math.floor((p.x - w / 2 - 3) / 16); x <= Math.floor((p.x + w / 2 + 3) / 16); x++)
        for (let y = Math.floor((p.y - 15) / 8); y <= Math.floor((p.y + 15) / 8); y++)
          cells.push(x + "," + y);
      const cost = cells.reduce((n, k) => n + (grid.get(k) || 0), 0);
      if (!point || cost < point.cost) point = { x: p.x, y: p.y, cells, cost };
      if (!cost || !curve.at) break;
    }
    for (const k of point.cells) grid.set(k, (grid.get(k) || 0) + 1);
    return point;
  };
}
function sceneSVG(visible = [...positions.values()], links = graph.scene.links) {
  const place = labelPlacement();
  const boxes = positions;
  const groups = new Map();
  for (const link of links) {
    const key = [link.from, link.to].sort().join("/");
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(link);
  }
  let intersections =
    '<defs><pattern id="intersection-hatch" patternUnits="userSpaceOnUse" width="9" height="9" patternTransform="rotate(35)"><path d="M0 0V9" stroke="#5264ae" stroke-opacity=".19" stroke-width="3"/></pattern></defs>';
  let frames = "",
    lines = "",
    labels = "",
    nodes = "",
    controls = "";
  for (const b of visible) {
    intersections += intersectionSVG(b);
    if (b.contours?.length > 1) place({ x: b.x, y: b.y - b.h / 2 - 4 }, b.contours.length * 35 + 24);
    if (b.expanded) {
      frames += containerSVG(b, visible);
      const header = headerBox(b);
      place({ x: header.left + header.w - 23, y: header.y }, 36);
      controls += toggleMark(b, header.left + header.w - 23, header.y);
    } else if (b.object.kind === "node") {
      nodes += item(b.object);
      place(b, 66);
      place({ x: b.x, y: b.y + 23 }, 52);
      place({ x: b.x, y: b.y - 23 }, 52);
      place({ x: b.x, y: b.y + 56 }, Math.min(19, label(b.object).length) * 10);
    } else {
      place(b, b.w);
      const name = b.object.kind === "fragment" ? b.fragment.ownerId || b.id : label(b.object);
      nodes += `<g data-id="${esc(b.id)}" class="folded-edge" transform="translate(${b.x} ${b.y})">
        <title>${esc(title(b.object))}</title>
        <rect x="${-b.w / 2}" y="-21" width="${b.w}" height="42" rx="15" fill="${paint.paper}" stroke="${inFocus(b.id) ? paint.accent : zoneColor(b.fragment?.id || [...b.object.groups][0])}" stroke-width="2"/>
        <text x="-15" y="6" class="link">${short(name, 11)}</text>${b.fragment ? toggleMark(b, b.w / 2 - 19, 0) : ""}</g>`;
    }
  }
  for (const group of groups.values())
    group.forEach((link, i) => {
      const { edge: e, part, from, to } = link;
      let bend = from === to ? i * 45 : (i - (group.length - 1) / 2) * 94 * (from < to ? 1 : -1);
      // Separate an arrow to the owner from another arrow to an inner member.
      const a = boxes.get(from),
        b = boxes.get(to);
      if (a.parent.id && groups.has([a.parent.id, to].sort().join("/")))
        bend += a.parent.object.kind === "edge" ? 78 : 24;
      if (b.parent.id && groups.has([from, b.parent.id].sort().join("/"))) bend += 78;
      const p = sceneShape(link, bend);
      const active =
        inFocus(e.id) ||
        selected === graph.scene.anchor.get(e.fromId) ||
        selected === graph.scene.anchor.get(e.toId);
      const ink = active ? paint.accent : part ? paint.part : paint.edge;
      const marker = active ? "active" : "arrow";
      const attrs = `data-id="${esc(e.id)}"`;
      const tip = e.unknownDirection || (part === "in" && !boxes.get(e.id)?.expanded) ? "" : `marker-end="url(#${marker})"`;
      lines += `<g ${attrs}><title>${esc(title(e))}</title><path d="${p.d}" stroke="transparent" stroke-width="18" fill="none"/><path d="${p.d}" stroke="${ink}" stroke-width="${active ? 4 : part ? 3 : 2.4}" fill="none" ${tip}/></g>`;
      if (part) return;
      const name = label(e),
        w = Math.min(14, name.length) * 9.3 + 16;
      if (name || e.fragmentId) {
        const pos = place(p, w);
        labels += `<g ${attrs} transform="translate(${pos.x} ${pos.y})"><title>${esc(title(e))}</title>
        ${
          name
            ? `<rect class="body" x="${-w / 2}" y="-14" width="${w}" height="28" rx="8" fill="${paint.paper}" stroke="${active ? ink : paint.border}"/>
        <text class="link" y="5" style="fill:${active ? ink : paint.ink}">${short(name, 14)}</text>`
            : ""
        }${badge(e.fragmentId, 0, -26)}</g>`;
      }
    });
  return frames + intersections + lines + labels + nodes + controls;
}
