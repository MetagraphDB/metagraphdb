// Only typed cells carry topology. Keep original rows intact for the table.
const scalar = (v) => v.stringValue ?? v.integer ?? v.graphIdText ?? v.graphId ??
  v.boolValue ?? v.floatValue ?? v.decimalValue ?? v.dateValue ?? v.datetimeValue ??
  v.durationValue ?? v.bytesValue ?? null;
function displayValue(v) {
  if (v.list) return (v.list.values || []).map(displayValue);
  if (v.properties) return props(v);
  return v.node || v.edge || v.fragment || v.path || scalar(v);
}
function props(obj) {
  return Object.fromEntries(Object.entries(obj.properties?.values || {}).map(([k, v]) => [k, displayValue(v)]));
}
function* cells(values) {
  for (const v of values) {
    if (v.list) yield* cells(v.list.values || []);
    else yield v;
  }
}
function model(rows, limit = 350) {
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
  for (let i = 0; i < rows.length; i++) {
    for (const cell of cells(rows[i].values)) {
      const x = cell.node || cell.edge;
      if (x) {
        if (cell.node) Object.assign(node(x.id), x, { stub: false });
        else {
          node(x.fromId);
          node(x.toId);
          edges.set(x.id, { ...x, kind: "edge" });
        }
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
        const ids = cell.path.nodeIds;
        ids.forEach(node);
        cell.path.edgeIds?.forEach((id, i) => {
          if (!edges.has(id))
            edges.set(id, { kind: "edge", id, fromId: ids[i], toId: ids[i + 1], stub: true });
        });
      }
    }
    if (nodes.size + edges.size + fragments.size > limit) {
      // Rebuild the bounded prefix without any part of the overflowing row.
      return { ...model(rows.slice(0, i), limit), truncatedAt: i };
    }
  }
  const all = new Map([...nodes, ...edges, ...fragments]);
  for (const x of [...nodes.values(), ...edges.values()]) {
    if (fragments.has(x.fragmentId)) fragments.get(x.fragmentId).ownerId = x.id;
  }
  for (const f of fragments.values()) {
    if (all.has(f.ownerId)) all.get(f.ownerId).fragmentId = f.id;
  }
  return { nodes, edges, fragments, all };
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
  if (!complete) return g;
  for (const e of g.edges.values()) {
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
function overviewLayout(g, portrait = false, closed = new Set()) {
  const owners = new Map(),
    objects = new Map([...g.nodes, ...g.edges]);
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
  const roots = [],
    members = new Map();
  for (const ownerId of owners.keys()) {
    const owner = objects.get(ownerId);
    for (const id of children.get(ownerId)) {
      // Keep a metaedge's own endpoints accessible outside it.
      if (id === ownerId || id === owner.fromId || id === owner.toId || !objects.has(id)) continue;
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
    if (anchor.get(id) !== id || (x.kind === "edge" && !owners.has(id))) continue;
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
    const a = anchor.get(e.fromId),
      b = anchor.get(e.toId);
    if (boxes.has(e.id)) {
      link(e, a, e.id, "in");
      link(e, e.id, b, "out");
    } else if (a !== b || (a === e.fromId && b === e.toId)) {
      link(e, a, b, null);
    }
  }
  for (const b of [...boxes.values()].reverse()) measure(b, portrait);
  measure(root, portrait);
  for (const b of boxes.values()) {
    b.x += b.parent.x || 0;
    b.y += b.parent.y || 0;
  }
  g.scene = { boxes, links, anchor, owners, parent, root };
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

function measure(box, portrait) {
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

if (typeof module !== "undefined")
  module.exports = { model, completeModel, withContainers, overviewLayout, revealParents, caption };
