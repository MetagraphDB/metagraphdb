// SVG for owner-bound containers. Coordinates belong to the presentation only.
// The original edge object is shared by both halves of an expanded metaedge.
function moveBox(box, dx, dy) {
  if (box.parent.id !== null) {
    const p = box.parent;
    dx = Math.max(
      p.x - p.w / 2 + box.w / 2 + 4 - box.x,
      Math.min(dx, p.x + p.w / 2 - box.w / 2 - 4 - box.x),
    );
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
  const action = box.expanded ? t("Свернуть") : t("Раскрыть");
  return `<g data-toggle="${esc(box.id)}" transform="translate(${x} ${y})" tabindex="0" role="button" aria-expanded="${box.expanded}" aria-label="${action} ${esc(title(box.object))}">
    <title>${action} · ${esc(box.fragment.id)}</title>
    <circle r="21" fill="transparent"/><circle r="15" fill="${zoneColor(box.fragment.id)}" stroke="white" stroke-width="2"/>
    <path d="M-6 0H6${box.expanded ? "" : "M0-6V6"}" stroke="white" stroke-width="2.5" stroke-linecap="round"/></g>`;
}

function containerSVG(b) {
  const x = b.object,
    c = zoneColor(b.fragment.id);
  const left = b.x - b.w / 2,
    top = b.y - b.h / 2;
  const edge = x.kind === "edge" || b.fragment.ownerId?.startsWith("edge-");
  const focus = selected === b.fragment.id || inFocus(b.id);
  const name = x.kind === "fragment" ? b.fragment.ownerId || x.id : label(x);
  const kind = edge ? t("Метаребро") : t("Метавершина");
  const w = b.w,
    h = b.h;

  const style = `fill="${c}0b" stroke="${focus ? "#096e73" : c}" stroke-width="${focus ? 3.8 : 2.2}"`;
  const empty = graph.complete || response.loaded.has(b.fragment.id) ? t("Пусто") : t("Состав не загружен");
  return `<g class="owner ${edge ? "metaedge" : "metanode"}" data-id="${esc(b.id)}" data-fragment="${esc(b.fragment.id)}" transform="translate(${left} ${top})">
    <title>${kind} · ${esc(title(x))} · ${esc(b.fragment.id)}</title>
    <rect width="${w}" height="${h}" rx="24" ${style} ${edge ? 'stroke-dasharray="10 4"' : ""}/>
    <g transform="translate(15 11)" color="${c}">${glyph(edge ? "edge" : "node", 25)}</g>
    <text class="owner-name" x="48" y="30" style="fill:${c};text-anchor:start">${short(name, Math.floor((w - 92) / 11))}</text>

    ${b.children.length ? "" : `<text x="${w / 2}" y="${h / 2 + 18}" class="link">${b.fragment.members.size ? t("Состав в инспекторе") : empty}</text>`}
  </g>`;
}

// Place a port on the circle or the owner's border, not at its center.
function port(box, control, gap) {
  const dx = control.x - box.x,
    dy = control.y - box.y;
  const length = Math.hypot(dx, dy) || 1;
  let d = 35;
  if (box.expanded || box.object.kind !== "node") {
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
  if (encloses(a, b)) {
    start = port(a, dx || dy ? b : { x: a.x + 1, y: a.y }, -1);
    end = port(b, start, 5);
  } else if (encloses(b, a)) {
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
function sceneSVG() {
  const place = labelPlacement();
  const { boxes, links } = graph.scene;
  const groups = new Map();
  for (const link of links) {
    const key = [link.from, link.to].sort().join("/");
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(link);
  }
  let frames = "",
    lines = "",
    labels = "",
    nodes = "",
    controls = "";
  for (const b of boxes.values()) {
    if (b.expanded) {
      frames += containerSVG(b);
      place({ x: b.x + b.w / 2 - 23, y: b.y - b.h / 2 + 23 }, 36);
      controls += toggleMark(b, b.x + b.w / 2 - 23, b.y - b.h / 2 + 23);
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
        <rect x="${-b.w / 2}" y="-21" width="${b.w}" height="42" rx="15" fill="white" stroke="${inFocus(b.id) ? "#096e73" : zoneColor(b.fragment.id)}" stroke-width="2"/>
        <text x="-15" y="6" class="link">${short(name, 11)}</text>${toggleMark(b, b.w / 2 - 19, 0)}</g>`;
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
        inFocus(e.id) || selected === graph.scene.anchor.get(e.fromId) || selected === graph.scene.anchor.get(e.toId);
      const ink = active ? "#084058" : part ? "#276183" : "#658da3";
      const marker = active ? "active" : "arrow";
      const attrs = `data-id="${esc(e.id)}"`;
      const tip = part === "in" && !boxes.get(e.id)?.expanded ? "" : `marker-end="url(#${marker})"`;
      lines += `<g ${attrs}><title>${esc(title(e))}</title><path d="${p.d}" stroke="transparent" stroke-width="18" fill="none"/><path d="${p.d}" stroke="${ink}" stroke-width="${active ? 4 : part ? 3 : 2.4}" fill="none" ${tip}/></g>`;
      if (part) return;
      const name = label(e),
        w = Math.min(14, name.length) * 9.3 + 16;
      if (name || e.fragmentId) {
        const pos = place(p, w);
        labels += `<g ${attrs} transform="translate(${pos.x} ${pos.y})"><title>${esc(title(e))}</title>
        ${
          name
            ? `<rect class="body" x="${-w / 2}" y="-14" width="${w}" height="28" rx="8" fill="white" stroke="${active ? ink : "#bfd9e3"}"/>
        <text class="link" y="5" style="fill:${active ? ink : "#264e64"}">${short(name, 14)}</text>`
            : ""
        }${badge(e.fragmentId, 0, -26)}</g>`;
      }
    });
  return frames + lines + labels + nodes + controls;
}
