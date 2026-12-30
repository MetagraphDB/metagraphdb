// Only typed cells carry topology. Keep original rows intact for the table.
const scalar = (v) =>
  v.stringValue ??
  v.integer ??
  v.graphIdText ??
  v.graphId ??
  v.boolValue ??
  v.floatValue ??
  v.decimalValue ??
  v.dateValue ??
  v.datetimeValue ??
  v.durationValue ??
  v.bytesValue ??
  null;
function displayValue(v) {
  if (v.list) return (v.list.values || []).map(displayValue);
  if (v.properties) return props(v);
  return v.node || v.edge || v.fragment || v.path || scalar(v);
}
function props(obj) {
  return Object.fromEntries(
    Object.entries(obj.properties?.values || {}).map(([k, v]) => [k, displayValue(v)]),
  );
}
function* cells(values) {
  for (const v of values) {
    if (v.list) yield* cells(v.list.values || []);
    else yield v;
  }
}
function rowHasGraph(row) {
  for (const cell of cells(row.values)) if (cell.node || cell.edge || cell.fragment || cell.path) return true;
  return false;
}
function model(rows, limit = 350, primaryRows = rows.length) {
  let invalidTopology = false;
  const nodes = new Map(),
    edges = new Map(),
    fragments = new Map();
  function node(id) {
    if (!nodes.has(id)) nodes.set(id, { id, kind: "node", stub: true });
    return nodes.get(id);
  }
  function fragment(id) {
    if (!fragments.has(id))
      fragments.set(id, {
        id,
        kind: "fragment",
        members: new Set(),
        parents: new Set(),
        depths: new Set(),
      });
    return fragments.get(id);
  }
  const validId = (id) => typeof id === "string" && id.length > 0;
  function edge(x, primary) {
    if (![x.id, x.fromId, x.toId].every(validId)) {
      invalidTopology = true;
      return;
    }
    const old = edges.get(x.id);
    if (old) {
      // A later expansion can read a different snapshot after REWIRE.
      // It cannot establish the orientation of an earlier path.
      if (!primary && old.unknownDirection) return;
      const same = old.fromId === x.fromId && old.toId === x.toId;
      const reverse = old.fromId === x.toId && old.toId === x.fromId;
      if (!same && !(reverse && (old.unknownDirection || x.unknownDirection))) {
        invalidTopology = true;
        old.unknownDirection = true;
        old.conflict = true;
        return;
      }
      if (old.conflict || x.unknownDirection || (x.stub && !old.stub)) return;
    }
    node(x.fromId);
    node(x.toId);
    edges.set(x.id, { ...x, kind: "edge" });
  }
  for (let i = 0; i < rows.length; i++) {
    for (const cell of cells(rows[i].values)) {
      const x = cell.node || cell.edge;
      if (x) {
        if (cell.node) Object.assign(node(x.id), x, { stub: false });
        else edge(x, i < primaryRows);
        if (x.memberOfId) fragment(x.memberOfId).members.add(x.id);
      }
      if (cell.fragment) {
        const f = cell.fragment;
        const target = fragment(f.id);
        if (f.ownerId) target.ownerId = f.ownerId;
        for (const id of f.memberIds || []) target.members.add(id);
        if (f.depth) target.depths.add(Number(f.depth));
        if (f.parentId) target.parents.add(f.parentId);
        if (f.matchedMemberId) fragment(f.id).members.add(f.matchedMemberId);
      }
      if (cell.path) {
        const { nodeIds: ids, edgeIds = [], directions = [] } = cell.path;
        if (!Array.isArray(ids) || !Array.isArray(edgeIds) || !Array.isArray(directions) ||
            !ids.every(validId) || !edgeIds.every(validId) || ids.length !== edgeIds.length + 1 ||
            (directions.length && directions.length !== edgeIds.length)) {
          invalidTopology = true;
          continue;
        }
        ids.forEach(node);
        edgeIds.forEach((id, step) => {
          const dir = directions[step];
          const reverse = dir === "REVERSE";
          edge({
            id,
            fromId: ids[step + Number(reverse)],
            toId: ids[step + Number(!reverse)],
            unknownDirection: !reverse && dir !== "FORWARD",
            stub: true,
          }, i < primaryRows);
        });
      }
    }
    if (nodes.size + edges.size + fragments.size > limit) {
      // Rebuild the bounded prefix without any part of the overflowing row.
      return { ...model(rows.slice(0, i), limit, primaryRows), truncatedAt: i };
    }
  }
  const all = new Map([...nodes, ...edges, ...fragments]);
  for (const x of [...nodes.values(), ...edges.values()]) {
    if (fragments.has(x.fragmentId)) fragments.get(x.fragmentId).ownerId = x.id;
  }
  for (const f of fragments.values()) {
    if (all.has(f.ownerId)) all.get(f.ownerId).fragmentId = f.id;
  }
  return { nodes, edges, fragments, all, invalidTopology };
}

// Direct inclusion is independent for an edge and for each endpoint.
// Compute cuts only on the complete scan: missing rows in a projection
// cannot establish that an endpoint is outside a fragment.
function completeModel(rows) {
  return withContainers(model(rows, Infinity), true);
}
function withContainers(g, complete = false) {
  g.complete = complete;

  for (const x of g.all.values()) x.groups = new Set();
  const groups = [...g.fragments.values()].sort((a, b) => b.members.size - a.members.size);
  for (const [index, f] of groups.entries()) {
    f.index = index;
    f.crossings = [];
    for (const id of f.members) g.all.get(id)?.groups.add(f.id);
  }
  // Keep intersecting regions distinguishable even if their indices wrap
  // around the palette. Track used colours by member instead of all pairs.
  const used = new Map();
  for (const f of groups) {
    let forbidden = 0;
    for (const id of f.members) forbidden |= used.get(id) || 0;
    f.ink = f.index % 5;
    for (let i = 0; i < 5 && forbidden & (1 << f.ink); i++) f.ink = (f.ink + 1) % 5;
    for (const id of f.members) {
      if (g.all.get(id)?.groups.size > 1) used.set(id, (used.get(id) || 0) | (1 << f.ink));
    }
  }
  if (!complete) return g;
  for (const e of g.edges.values()) {
    if (e.unknownDirection) continue;
    const from = g.nodes.get(e.fromId).groups,
      to = g.nodes.get(e.toId).groups;
    e.exits = [...from].filter((id) => !to.has(id));
    e.enters = [...to].filter((id) => !from.has(id));
    for (const id of [...e.exits, ...e.enters]) g.fragments.get(id).crossings.push(e.id);
  }
  return g;
}

// Bind display fields to the original typed properties. An explicit choice
// never silently substitutes a different property, even for a sparse column.
function caption(x, key = "auto") {
  if (key === "none") return "";
  if (key === "id") return x.id;
  const values = props(x);
  for (const k of key === "auto" ? ["name", "title"] : [key.slice(5)]) {
    if (Object.hasOwn(values, k) && values[k] != null && values[k] !== "") return String(values[k]);
  }
  return x.id;
}

// An owner IS the box. The forest is only for placement; groups retain all
// direct memberships (including cycles and additional parents).
function overviewLayout(
  g,
  portrait = false,
  closed = new Set(),
  mode = "containers",
  scope = null,
  shape = "rect",
) {
  const flat = mode === "flat" || mode === "radial";
  const owners = new Map(),
    objects = new Map([...g.nodes, ...g.edges]);
  if (!flat)
    for (const f of g.fragments.values()) {
      // A partial result may contain the fragment without its owner's record.
      const owner = objects.get(f.ownerId) || f;
      owners.set(owner.id, f);
      if (owner === f) objects.set(f.id, f);
    }
  // Hierarchy projections may show only the owner IDs. Nest those references
  // for display without inferring extra query results or changing membership.
  const children = new Map();
  for (const [id, f] of owners) children.set(id, new Set(f.members));
  for (const [id, f] of owners) {
    for (const parentId of f.parents) {
      const parent = g.fragments.get(parentId);
      if (parent) children.get(owners.has(parent.ownerId) ? parent.ownerId : parent.id)?.add(id);
    }
  }
  // Isolate the loaded closure, keeping external edge endpoints as references.
  // The source model and all direct memberships stay intact.
  if (scope && owners.has(scope)) {
    const included = new Set([scope]),
      endpoints = new Set();
    for (const id of included) {
      const obj = objects.get(id);
      if (obj?.kind === "edge") {
        endpoints.add(obj.fromId);
        endpoints.add(obj.toId);
      }
      for (const child of children.get(id) || []) included.add(child);
    }
    for (const id of objects.keys()) {
      if (included.has(id)) continue;
      owners.delete(id);
      if (!endpoints.has(id)) objects.delete(id);
    }
  }
  const roots = [],
    members = new Map();
  for (const ownerId of owners.keys()) {
    const owner = objects.get(ownerId);
    for (const id of children.get(ownerId)) {
      // Keep a metaedge's own endpoints accessible outside it.
      if (id === scope || id === ownerId || id === owner.fromId || id === owner.toId || !objects.has(id))
        continue;
      if (!members.has(id)) members.set(id, new Set());
      members.get(id).add(ownerId);
    }
  }
  for (const id of objects.keys()) if (!members.has(id)) roots.push(id);
  const parent = new Map(),
    anchor = new Map(),
    order = [],
    deferred = [];
  function visit(id, outer, proxy) {
    if (anchor.has(id)) return;
    anchor.set(id, proxy ?? id);
    parent.set(id, outer);
    order.push(id);
  }
  function expand(id) {
    const f = owners.get(id);
    if (!f) return;
    const proxy = anchor.get(id) !== id || closed.has(id) ? anchor.get(id) : null;
    for (const child of children.get(id)) {
      if (members.get(child)?.has(id)) visit(child, id, proxy);
    }
  }
  // Prefer a visible occurrence for shared objects. A closed back-reference
  // cannot make the currently visible owner disappear.
  let cursor = 0;
  function drain() {
    while (cursor < order.length) {
      const id = order[cursor++];
      if (closed.has(id) && anchor.get(id) === id) deferred.push(id);
      else expand(id);
    }
    for (const id of deferred) expand(id);
    deferred.length = 0;
    while (cursor < order.length) expand(order[cursor++]);
  }
  for (const id of roots) visit(id, null);
  drain();
  for (const id of owners.keys())
    if (!anchor.has(id)) {
      visit(id, null);
      drain();
    }
  const root = { id: null, children: [], arcs: [], level: 0 };
  const boxes = new Map();
  for (const id of order) {
    const x = objects.get(id);
    if (anchor.get(id) !== id || (x.kind === "edge" && !owners.has(id) && (flat || x.groups.size < 2)))
      continue;
    const container = boxes.get(parent.get(id)) || root;
    const f = owners.get(id);
    const box = {
      id,
      x: 0,
      y: 0,
      object: x,
      fragment: f,
      expanded: !!f && !closed.has(id),
      parent: container,
      level: container.level + 1,
      children: [],
      arcs: [],
    };
    container.children.push(box);
    boxes.set(id, box);
  }
  const links = [];
  function link(edge, from, to, part) {
    if (!boxes.has(from) || !boxes.has(to)) return;
    links.push({ edge, from, to, part });
    // Project the connection to the first pair of sibling boxes.
    let a = boxes.get(from),
      b = boxes.get(to);
    while (a.level > b.level) a = a.parent;
    while (b.level > a.level) b = b.parent;
    while (a.parent !== b.parent) {
      a = a.parent;
      b = b.parent;
    }
    if (a !== b) a.parent.arcs.push([a.id, b.id]);
  }
  for (const e of g.edges.values()) {
    if (!objects.has(e.id)) continue;
    const a = anchor.get(e.fromId),
      b = anchor.get(e.toId);
    if (boxes.has(e.id)) {
      link(e, a, e.id, "in");
      link(e, e.id, b, "out");
    } else if (a !== b || (a === e.fromId && b === e.toId)) {
      link(e, a, b, null);
    }
  }
  // Membership is many-to-many even though the placement tree has one parent.
  // Also include a metaedge's own endpoints when they are explicit members.
  for (const b of boxes.values()) {
    if (!b.expanded) continue;
    b.shared = [];
    for (const id of children.get(b.id)) {
      const child = boxes.get(id);
      if (!child || child === b || (child.object.groups.size < 2 && !(members.get(id)?.size > 1))) continue;
      (child.contours ??= []).push(b);
      if (child.parent !== b) b.shared.push(child);
    }
  }
  for (const b of [...boxes.values()].reverse()) measure(b, portrait, shape === "circle");
  measure(root, portrait, shape === "circle");
  for (const b of boxes.values()) {
    b.x += b.parent.x || 0;
    b.y += b.parent.y || 0;
  }
  if (mode === "radial") {
    const r = Math.max(130, boxes.size * 32);
    let index = 0;
    for (const b of boxes.values()) {
      const angle = (2 * Math.PI * index++) / boxes.size;
      b.x = r * Math.cos(angle);
      b.y = r * Math.sin(angle);
    }
  }
  let depth = 0;
  for (const b of [...boxes.values()].reverse()) {
    depth = Math.max(depth, b.level);
    b.overlaps = b.contours?.length > 1 ? 1 : 0;
    for (const child of b.children) b.overlaps += child.overlaps;
  }
  g.scene = { boxes, links, anchor, owners, parent, root, depth };
  return boxes;
}

// Follow the displayed occurrence of a shared object, leaving unrelated
// collapsed branches untouched when navigating from the inspector.
function revealParents(g, closed, id) {
  const item = g.all.get(id);
  if (!item) return false;
  const targets = [g.all.has(item.ownerId) ? item.ownerId : id];
  if (item.kind === "edge") targets.push(item.fromId, item.toId);
  const before = closed.size;
  for (const target of targets) {
    for (let p = g.scene.parent.get(target); p; p = g.scene.parent.get(p)) closed.delete(p);
  }
  return closed.size !== before;
}

// A cell is a set of siblings sharing a region, never a new graph object.
// Resolve small connected components together. Larger or non-representable
// sets are split greedily, starting with the strongest remaining overlap.
function measure(box, portrait, round) {
  const candidates = new Map();
  for (const b of box.children) {
    if (!b.expanded) continue;
    for (const child of b.shared) {
      const a = child.parent;
      if (a.parent !== box || !a.expanded) continue;
      if (!candidates.has(a)) candidates.set(a, new Map());
      if (!candidates.has(b)) candidates.set(b, new Map());
      candidates.get(a).set(b, (candidates.get(a).get(b) || 0) + 1);
      candidates.get(b).set(a, (candidates.get(b).get(a) || 0) + 1);
    }
  }
  const joined = new Map(),
    cells = [];
  function join(group) {
    const cell = arrangeRegions(group, round);
    if (!cell) return false;
    for (const b of group) joined.set(b, cell);
    cells.push(cell);
    return true;
  }
  const visited = new Set();
  for (const first of candidates.keys()) {
    if (visited.has(first)) continue;
    const component = [first],
      pairs = [];
    visited.add(first);
    for (const b of component) {
      for (const [a, weight] of candidates.get(b)) {
        if (a.id < b.id) pairs.push({ a, b, weight });
        if (visited.has(a)) continue;
        visited.add(a);
        component.push(a);
      }
    }
    if (component.length <= 6 && join(component)) continue;
    for (const { a, b } of pairs.sort((x, y) => y.weight - x.weight))
      if (!joined.has(a) && !joined.has(b)) join([a, b]);
  }
  if (!cells.length) pack(box, portrait);
  else {
    const ids = new Map([...joined].map(([b, c]) => [b.id, c.id]));
    const children = [...new Set(box.children.map((b) => joined.get(b) || b))];
    const arcs = box.arcs.map((pair) => pair.map((id) => ids.get(id) ?? id)).filter(([a, b]) => a !== b);
    const merged = { id: box.id, children, arcs };
    pack(merged, portrait);
    box.w = merged.w;
    box.h = merged.h;
    for (const cell of cells)
      for (const b of cell.group) {
        b.x += cell.x;
        b.y += cell.y;
      }
  }
  if (round && box.expanded) encloseCircle(box);
}

// Bound circular descendants by their radius, not their enclosing square.
// Starting near the largest child prevents exponential growth on deep chains.
function encloseCircle(box) {
  let x = 0,
    y = 0,
    r = 0;
  const children = box.children;
  const radius = (b) => (b.round ? b.w / 2 : Math.hypot(Math.max(72, b.w / 2), b.h / 2 + 12));
  for (const b of children) {
    const d = Math.hypot(b.x - x, b.y - y),
      size = radius(b);
    if (size >= d + r) {
      x = b.x;
      y = b.y;
      r = size;
    } else if (d + size > r) {
      const shift = (d + size - r) / 2;
      x += ((b.x - x) * shift) / d;
      y += ((b.y - y) * shift) / d;
      r += shift;
    }
  }
  for (const b of children) {
    b.x -= x;
    b.y += 36 - y;
  }
  r = Math.max(148, r + 58);
  box.w = box.h = r * 2;
  box.round = true;
  box.header = { x: 0, y: -r + 49, w: 206 };
}

// Sample a unit arrangement once for each shape, arity and spacing. Each
// membership mask gets its safest point: largest clearance from *all*
// boundaries, including those of fragments that must exclude the block.
const regionTemplates = new Map();
function templates(n, round) {
  const key = n + ":" + round;
  if (regionTemplates.has(key)) return regionTemplates.get(key);
  const list = [];
  for (const spacing of [0.45, 0.5, 0.55, 0.6, 0.65, 0.7, 0.8, 0.9, 1.1]) {
    const centres = Array.from({ length: n }, (_, i) => {
      const theta = Math.PI + (i * 2 * Math.PI) / n;
      return { x: Math.cos(theta) * spacing, y: Math.sin(theta) * spacing };
    });
    const seats = [];
    for (let ix = -40; ix <= 40; ix++)
      for (let iy = -40; iy <= 40; iy++) {
        const x = ix / 20,
          y = iy / 20;
        let mask = 0,
          gap = Infinity;
        for (let i = 0; i < n; i++) {
          const dx = Math.abs(x - centres[i].x),
            dy = Math.abs(y - centres[i].y);
          const d = round ? Math.sqrt(dx * dx + dy * dy) : Math.max(dx, dy);
          if (d < 1) mask |= 1 << i;
          gap = Math.min(gap, Math.abs(1 - d));
        }
        if (!mask || gap < 0.055) continue;
        const score = gap - 0.001 * (x * x + y * y);
        if (!seats[mask] || score > seats[mask].score) seats[mask] = { x, y, gap, score };
      }
    list.push({ centres, seats, spacing });
  }
  regionTemplates.set(key, list);
  return list;
}

function regionBlock(items, header, round) {
  // Reserve a separate band for the title and collapse control.
  const cols =
    !header && items.length <= 4
      ? 1
      : header && items.length === 2 && !round
        ? 2
        : Math.max(1, Math.round(Math.sqrt(items.length)));
  let width = header ? 242 : 0,
    height = header ? 52 : 0;
  const points = [];
  for (let i = 0; i < items.length; i += cols) {
    const row = items.slice(i, i + cols);
    const span = (b) => Math.max(170, b.w + 44);
    const w = row.reduce((s, b) => s + span(b), 0);
    const h = row.reduce((v, b) => Math.max(v, b.h + 54), 0);
    let x = -w / 2;
    for (const b of row) {
      points.push({ b, x: x + span(b) / 2, y: height + h / 2 - 5 });
      x += span(b);
    }
    width = Math.max(width, w);
    height += h;
  }
  for (const p of points) p.y -= height / 2;
  let radius = round ? Math.hypot(width, height) / 2 : Math.max(width, height) / 2;
  if (round && !header && items.length === 1) {
    const b = items[0];
    if (b.round) radius = b.w / 2 + 30;
    else if (!b.expanded && b.object.kind === "node") radius = 82;
  }
  return { points, width, height, radius };
}

function arrangeRegions(group, round) {
  const blocks = new Map();
  for (const [i, b] of group.entries()) {
    blocks.set(1 << i, []);
    for (const child of b.children) {
      let mask = 1 << i;
      for (const owner of child.contours || []) {
        const index = group.indexOf(owner);
        if (index >= 0) mask |= 1 << index;
      }
      if (!blocks.has(mask)) blocks.set(mask, []);
      blocks.get(mask).push(child);
    }
  }
  const regions = [...blocks].map(([mask, items]) => ({
    mask,
    ...regionBlock(items, (mask & (mask - 1)) === 0, round),
  }));
  const n = group.length;
  let best;
  // Try cyclic orders and centre spacings. Reject any missing membership
  // region, then minimize the diameter required for collision-free blocks.
  function search(order) {
    if (order.length < n) {
      for (let i = 0; i < n; i++) if (!order.includes(i)) search(order.concat(i));
      return;
    }
    const masks = regions.map(({ mask }) =>
      order.reduce((m, index, i) => (mask & (1 << i) ? m | (1 << index) : m), 0),
    );
    for (const t of templates(n, round)) {
      let r = 0;
      for (let j = 0; j < regions.length; j++) {
        const seat = t.seats[masks[j]];
        if (!seat) {
          r = Infinity;
          break;
        }
        r = Math.max(r, regions[j].radius / seat.gap);
      }
      const score = r * (1 + t.spacing);
      if (!Number.isFinite(score) || (best && score >= best.score)) continue;
      best = { score, r, centres: order.map((i) => t.centres[i]), seats: masks.map((m) => t.seats[m]) };
    }
  }
  search([0]);
  if (!best) return null;
  const { r, centres } = best;
  const seats = best.seats.map((p) => ({ x: p.x * r, y: p.y * r }));
  // Tighten unused rows and columns without changing the order of block
  // boundaries. This preserves membership on both axes for rectangles.
  if (!round) {
    for (const [axis, span] of [
      ["x", "width"],
      ["y", "height"],
    ]) {
      const sorted = regions
        .map((block, j) => ({
          j,
          lo: seats[j][axis] - block[span] / 2,
          hi: seats[j][axis] + block[span] / 2,
        }))
        .sort((a, b) => a.lo - b.lo);
      let end = sorted[0].lo,
        shift = 0;
      for (const { j, lo, hi } of sorted) {
        if (lo > end + 30) shift += lo - end - 30;
        seats[j][axis] -= shift;
        end = Math.max(end, hi);
      }
    }
  }
  let left = Infinity,
    right = -Infinity,
    top = Infinity,
    bottom = -Infinity;
  for (const [i, b] of group.entries()) {
    const bit = 1 << i;
    let l = Infinity,
      h = -Infinity,
      t = Infinity,
      d = -Infinity;
    for (const [j, block] of regions.entries()) {
      if (!(block.mask & bit)) continue;
      const { x, y } = seats[j];
      l = Math.min(l, x - block.width / 2);
      h = Math.max(h, x + block.width / 2);
      t = Math.min(t, y - block.height / 2);
      d = Math.max(d, y + block.height / 2);
    }
    if (round) {
      b.round = true;
      b.x = centres[i].x * r;
      b.y = centres[i].y * r;
      b.w = b.h = 2 * r;
    } else {
      b.x = (l + h) / 2;
      b.y = (t + d) / 2; // Stagger coincident sides so both colours remain visible.
      const pad = 4 + i * 3;
      b.w = h - l + 2 * pad;
      b.h = d - t + 2 * pad;
    }
    left = Math.min(left, b.x - b.w / 2);
    right = Math.max(right, b.x + b.w / 2);
    top = Math.min(top, b.y - b.h / 2);
    bottom = Math.max(bottom, b.y + b.h / 2);
  }
  for (const [j, block] of regions.entries()) {
    const { x, y } = seats[j];
    for (const p of block.points) {
      p.b.x = x + p.x - p.b.parent.x;
      p.b.y = y + p.y - p.b.parent.y;
    }
    if (!(block.mask & (block.mask - 1))) {
      const b = group[Math.log2(block.mask)];
      b.header = { x: x - b.x, y: y - block.height / 2 + 26 - b.y, w: Math.min(290, block.width) };
    }
  }
  for (const b of group) {
    b.x -= (left + right) / 2;
    b.y -= (top + bottom) / 2;
  }
  return { group, id: group[0].id, object: group[0].object, w: right - left, h: bottom - top };
}

function pack(box, portrait) {
  if (box.object && !box.expanded) {
    const edge = box.object.kind !== "node";
    box.w = edge ? 154 : 94;
    box.h = edge ? 46 : 106;
    return;
  }
  const children = box.children;
  const next = new Map(children.map((b) => [b.id, new Set()]));
  const targets = new Set();
  for (const [a, b] of box.arcs) {
    next.get(a).add(b);
    targets.add(b);
  }
  const rank = new Map(),
    layers = [];
  function walk(queue) {
    for (const id of queue) rank.set(id, 0);
    for (let i = 0; i < queue.length; i++) {
      const id = queue[i];
      for (const dest of next.get(id))
        if (!rank.has(dest)) {
          rank.set(dest, rank.get(id) + 1);
          queue.push(dest);
        }
    }
  }
  walk(children.map((b) => b.id).filter((id) => !targets.has(id)));
  for (const b of children) if (!rank.has(b.id)) walk([b.id]);
  const cap = Math.ceil(Math.sqrt(children.length) * 1.45);
  const flat = rank.size > 15 && (targets.size < children.length / 3 || rank.size > 100);
  children.forEach((b, i) => (layers[flat ? Math.floor(i / cap) : rank.get(b.id)] ??= []).push(b));
  const vertical = portrait && layers.length > 2;
  const main = vertical ? "h" : "w",
    cross = vertical ? "w" : "h";
  let length = 0,
    breadth = 0,
    previous;
  for (const layer of layers) {
    let thickness = 0,
      span = 0;
    for (const child of layer) {
      thickness = Math.max(thickness, child[main]);
      span += child[cross] + 49;
    }
    span -= 49;
    if (previous) length += layer.concat(previous).some((b) => b.object.kind === "edge") ? 68 : 118;
    let offset = -span / 2;
    for (const child of layer) {
      child[vertical ? "y" : "x"] = length + thickness / 2;
      child[vertical ? "x" : "y"] = offset + child[cross] / 2;
      offset += child[cross] + 49;
    }
    length += thickness;
    breadth = Math.max(breadth, span);
    previous = layer;
  }
  const width = vertical ? breadth : length,
    height = vertical ? length : breadth;
  box.w = Math.max(218, width + 66);
  box.h = Math.max(132, height + 92);
  for (const child of children) {
    child[vertical ? "y" : "x"] -= length / 2;
    child.y += box.id === null ? 0 : 20;
  }
}

// Route a narrow strip from a shared lobe back into its owner. Search a
// local grid, keeping a clearance for the stroke, node labels and badges.
// If the corridor is blocked, leave the lobe marked without a false bridge.
function bridgeRoute(owner, child, obstacles) {
  const step = 16;
  const sx = Math.max(owner.x - owner.w / 2 + 24, Math.min(owner.x + owner.w / 2 - 24, child.x));
  const sy = Math.max(owner.y - owner.h / 2 + 46, Math.min(owner.y + owner.h / 2 - 24, child.y));
  const dx = Math.abs(sx - child.x),
    dy = Math.abs(sy - child.y);
  const cols = Math.ceil(dx / step) + 32,
    rows = Math.ceil(dy / step) + 32;
  if (cols * rows > 45000) return [];
  const left = child.x - (sx < child.x ? cols - 16 : 16) * step;
  const top = child.y - (sy < child.y ? rows - 16 : 16) * step;
  const back = new Int32Array(cols * rows);
  const start = ((child.y - top) / step) * cols + (child.x - left) / step;
  for (const b of obstacles) {
    if (b === owner || b === child || b.contours?.includes(owner)) continue;
    if (b.expanded) {
      const contains = (p) => Math.abs(p.x - b.x) < b.w / 2 && Math.abs(p.y - b.y) < b.h / 2;
      if (contains(owner) || contains(child)) continue;
    }
    let parent = b.parent;
    while (parent && parent !== owner && parent !== child) parent = parent.parent;
    if (parent) continue;
    const pad = Math.max(b.w / 2, b.object.kind === "node" ? 72 : 0) + 16;
    const x0 = Math.max(0, Math.ceil((b.x - pad - left) / step));
    const x1 = Math.min(cols - 1, Math.floor((b.x + pad - left) / step));
    if (x1 < x0) continue;
    const y0 = Math.max(0, Math.ceil((b.y - b.h / 2 - 16 - top) / step));
    const y1 = Math.min(rows - 1, Math.floor((b.y + b.h / 2 + 30 - top) / step));
    for (let j = y0; j <= y1; j++) back.fill(-1, j * cols + x0, j * cols + x1 + 1);
  }
  const queue = [start];
  back[start] = -1;
  const point = (i) => ({ x: left + (i % cols) * step, y: top + Math.floor(i / cols) * step });
  for (const i of queue) {
    const { x, y } = point(i);
    if (
      Math.abs(x - owner.x) < owner.w / 2 - 14 &&
      y > owner.y - owner.h / 2 + 40 &&
      y < owner.y + owner.h / 2 - 14
    ) {
      const path = [];
      let direction;
      for (let j = i; j !== start; j = back[j] - 1) {
        const d = j - back[j] + 1;
        if (d !== direction) path.push(point(j));
        direction = d;
      }
      path.push(point(start));
      return path;
    }
    for (const n of [i - cols, i + cols, i - 1, i + 1]) {
      if (n < 0 || n >= back.length || back[n] || Math.abs((n % cols) - (i % cols)) > 1) continue;
      back[n] = i + 1;
      queue.push(n);
    }
  }
  return [];
}

if (typeof module !== "undefined")
  module.exports = {
    model,
    completeModel,
    withContainers,
    overviewLayout,
    revealParents,
    caption,
    bridgeRoute,
    rowHasGraph,
  };
