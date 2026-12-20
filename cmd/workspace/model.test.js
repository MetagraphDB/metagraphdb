const test = require("node:test");
const assert = require("node:assert/strict");
const { model, withContainers, caption } = require("./web/model.js");

const row = (...values) => ({ values });
const a = { node: { id: "a" } };
const b = { node: { id: "b" } };
const e = { edge: { id: "e", fromId: "a", toId: "b" } };

test("only typed objects create a graph, even in mixed columns", () => {
  const scalars = row(
    { graphIdText: "node-1:1" },
    { stringValue: "edge-1:1" },
    { properties: {} },
    { null: true },
  );
  assert.equal(model([scalars]).all.size, 0);
  const g = model([scalars, row(e, { integer: "10" }), row(a, a, e)]);
  assert.equal(g.all.size, 3);
  assert.equal(g.nodes.get("a").stub, false);
  assert.equal(g.nodes.get("b").stub, true);
});
test("a returned edge does not imply inclusion of its endpoints or owner", () => {
  const f = { fragment: { id: "f", ownerId: "a" } };
  const member = { edge: { ...e.edge, memberOfId: "f" } };
  const g = model([row(f, member, a)]);
  assert.equal(g.nodes.get("a").fragmentId, "f");
  assert.deepEqual([...g.fragments.get("f").members], ["e"]);
  const both = [a, b].map((x) => ({ node: { ...x.node, memberOfId: "f" } }));
  assert.equal(model([row(f, member, ...both)]).fragments.get("f").members.size, 3);
});
test("a shared child and member are drawn once and retain both parents", () => {
  const g = model(
    ["f", "g"].map((id) =>
      row(a, { fragment: { id, matchedMemberId: "a" } }, { fragment: { id: "h", parentId: id, depth: "2" } }),
    ),
  );
  assert.equal(g.nodes.size, 1);
  assert.deepEqual([...g.fragments.get("h").parents], ["f", "g"]);
  const layout = overviewLayout(withContainers(g));
  assert.equal(layout.size, 4);
  assert.equal(layout.get("h").contours.length, 2);
});
test("paths, parallel edges and cycles preserve identity and stop at complete rows", () => {
  const path = { path: { nodeIds: ["a", "b", "a"], edgeIds: ["e", "back"] } };
  const rows = [row(path), row(e), row({ edge: { ...e.edge, id: "parallel" } }, { node: { id: "c" } })];
  const g = model(rows, 5);
  assert.equal(g.truncatedAt, 2);
  assert.equal(g.edges.size, 2);
  assert.equal(g.edges.get("e").stub, undefined);
  assert.equal(overviewLayout(withContainers(g)).size, 2);
  assert.equal(model(rows).edges.size, 3);
});

const { completeModel, overviewLayout, revealParents } = require("./web/model.js");
test("crossings depend on endpoint membership, not on edge ownership or inclusion", () => {
  const rows = [
    row(a, b, e),
    row({ node: { id: "shared" } }, { node: { id: "outside" } }),
    row(
      { edge: { id: "loop", fromId: "a", toId: "a" } },
      { edge: { id: "inside", fromId: "shared", toId: "b" } },
      { edge: { id: "reverse", fromId: "b", toId: "a" } },
    ),
    row(
      { fragment: { id: "f", memberIds: ["a", "shared", "reverse"] } },
      { fragment: { id: "g", ownerId: "e", memberIds: ["b", "shared", "loop"] } },
      { fragment: { id: "empty" } },
    ),
  ];
  const graph = completeModel(rows);
  assert.deepEqual(graph.fragments.get("f").crossings, ["e", "inside", "reverse"]);
  assert.deepEqual(graph.edges.get("e").enters, ["g"]);
  assert.deepEqual(graph.edges.get("e").exits, ["f"]);
  assert.equal(graph.edges.get("e").groups.size, 0);
  assert.deepEqual(graph.edges.get("inside").enters, []);
  assert.deepEqual(graph.edges.get("inside").exits, ["f"]);
  assert.deepEqual(graph.edges.get("reverse").enters, ["f"]);
  assert.deepEqual(graph.fragments.get("g").crossings, ["e", "reverse"]);
  const p = overviewLayout(graph);
  assert.equal(p.size, 7);
  assert.equal(graph.nodes.get("shared").groups.size, 2);
  assert.ok(p.has("empty") && p.has("outside"));
});
test("complete scan keeps entities after row 350", () => {
  const g = completeModel(Array.from({ length: 370 }, (_, i) => row({ node: { id: String(i) } })));
  assert.equal(overviewLayout(g).size, 370);
});

test("node and edge owners expand in place, retaining the real endpoints on collapse", () => {
  const g = completeModel([
    row(
      a,
      b,
      e,
      { node: { id: "inner" } },
      { node: { id: "check" } },
      { fragment: { id: "fa", ownerId: "a", memberIds: ["inner"] } },
      { fragment: { id: "fe", ownerId: "e", memberIds: ["check", "b"] } },
      { edge: { id: "cut", fromId: "inner", toId: "check" } },
    ),
  ]);
  const positions = overviewLayout(g);
  assert.equal(positions.get("inner").parent.id, "a");
  assert.equal(positions.get("check").parent.id, "e");
  assert.equal(positions.get("b").parent.id, null);
  assert.equal(positions.size, 5);
  const arcs = () => g.scene.links.map((l) => [l.edge.id, l.from, l.to]);
  assert.deepEqual(arcs(), [
    ["e", "a", "e"],
    ["e", "e", "b"],
    ["cut", "inner", "check"],
  ]);
  const closed = overviewLayout(g, false, new Set(["a", "e"]));
  assert.equal(closed.size, 3);
  assert.equal(closed.get("e").expanded, false);
  assert.deepEqual(arcs()[2], ["cut", "a", "e"]);
  assert.equal(g.edges.get("cut").fromId, "inner");
  assert.equal(g.edges.get("cut").toId, "check");
  assert.equal(overviewLayout(g, true).size, 5);
});
test("shared members stay visible through another parent and cycles terminate", () => {
  const g = completeModel([
    row(
      a,
      b,
      { node: { id: "shared" } },
      { fragment: { id: "fa", ownerId: "a", memberIds: ["a", "shared"] } },
      { fragment: { id: "fb", ownerId: "b", memberIds: ["shared"] } },
    ),
  ]);
  const p = overviewLayout(g, false, new Set(["a"]));
  assert.equal(p.get("shared").parent.id, "b");
  assert.equal(g.nodes.get("shared").groups.size, 2);
  const cyclic = completeModel([
    row(
      a,
      b,
      { fragment: { id: "fa", ownerId: "a", memberIds: ["b"] } },
      { fragment: { id: "fb", ownerId: "b", memberIds: ["a"] } },
    ),
  ]);
  assert.equal(overviewLayout(cyclic).size, 2);
});
test("a partial hierarchy renders nested owner references without inventing returned nodes", () => {
  const g = withContainers(
    model([
      row({ fragment: { id: "f", ownerId: "a" } }, { fragment: { id: "g", ownerId: "e", parentId: "f" } }),
    ]),
  );
  assert.equal(overviewLayout(g).get("g").parent.id, "f");
  assert.equal(g.nodes.size, 0);
  assert.equal(g.edges.size, 0);
  assert.equal(g.complete, false);
});
test("captions use real property values, respect zero and fall back to GraphID", () => {
  const x = {
    id: "e",
    properties: {
      values: { name: { stringValue: "" }, title: { stringValue: "Title" }, latency: { integer: 0 } },
    },
  };
  assert.equal(caption(x), "Title");
  x.properties.values.name.stringValue = "Name";
  assert.equal(caption(x), "Name");
  assert.equal(caption(x, "prop:latency"), "0");
  assert.equal(caption(x, "prop:missing"), "e");
  assert.equal(caption(x, "id"), "e");
  assert.equal(caption(x, "none"), "");
  assert.equal(caption({ id: "a" }), "a");
});

test("inspecting an endpoint reveals only its own nested branch", () => {
  const g = completeModel([
    row(a, b, e, { node: { id: "inner" } }, { node: { id: "outer" } }, { node: { id: "other" } }),
    row(
      { fragment: { id: "f", ownerId: "inner", memberIds: ["a"] } },
      { fragment: { id: "g", ownerId: "outer", memberIds: ["inner"] } },
      { fragment: { id: "h", ownerId: "other", memberIds: ["b"] } },
    ),
  ]);
  const closed = new Set(["inner", "outer", "other"]);
  overviewLayout(g, false, closed);
  assert.equal(revealParents(g, closed, "a"), true);
  assert.deepEqual([...closed], ["other"]);
  overviewLayout(g, false, closed);
  assert.equal(revealParents(g, closed, "a"), false);
  assert.equal(g.scene.links[0].from, "a");
  assert.equal(g.scene.links[0].to, "other");
  assert.equal(revealParents(g, closed, "e"), true);
  assert.equal(closed.size, 0);
});

test("a partial projection never infers that an endpoint is outside a fragment", () => {
  const g = withContainers(model([row({ node: { id: "a", memberOfId: "f" } }, e)]));
  assert.deepEqual([...g.nodes.get("a").groups], ["f"]);
  assert.equal(g.edges.get("e").exits, undefined);
  assert.deepEqual(g.fragments.get("f").crossings, []);
});

test("typed property captions preserve false, zero, decimal precision and text formats", () => {
  for (const [key, value] of Object.entries({
    boolValue: false,
    floatValue: 0,
    decimalValue: "9007199254740993.01",
    dateValue: "2026-01-01",
    datetimeValue: "2026-01-01T00:00:00Z",
    durationValue: "1h0m0s",
    graphIdText: "node-10:1",
    bytesValue: "AP8=",
  })) {
    const x = { id: "n", properties: { values: { attr: { [key]: value } } } };
    assert.equal(caption(x, "prop:attr"), String(value));
  }
});
test("overlapping siblings reserve one common column for shared nodes and edges", () => {
  const g = completeModel([
    row(
      a,
      b,
      e,
      { node: { id: "left" } },
      { node: { id: "right" } },
      { node: { id: "shared" } },
      { fragment: { id: "f", ownerId: "a", memberIds: ["left", "shared", "e"] } },
      { fragment: { id: "g", ownerId: "b", memberIds: ["right", "shared", "e"] } },
    ),
  ]);
  const p = overviewLayout(g);
  const inside = (outer, inner) =>
    Math.abs(outer.x - inner.x) + inner.w / 2 <= outer.w / 2 &&
    Math.abs(outer.y - inner.y) + inner.h / 2 <= outer.h / 2;
  for (const id of ["shared", "e"]) {
    assert.ok(inside(p.get("a"), p.get(id)));
    assert.ok(inside(p.get("b"), p.get(id)));
    assert.equal(p.get(id).contours.length, 2);
  }
  assert.ok(!inside(p.get("a"), p.get("right")));
  assert.ok(!inside(p.get("b"), p.get("left")));
  assert.equal(g.scene.links.length, 2);
  for (const parent of ["a", "b"]) {
    const collapsed = overviewLayout(g, false, new Set([parent]));
    assert.ok(collapsed.has("shared"));
    assert.equal(collapsed.get("shared").contours.length, 1);
  }
  assert.equal(overviewLayout(g).size, 6);
});

test("three intersecting contours share a single object, including a metaedge endpoint", () => {
  const g = completeModel([
    row(
      a,
      b,
      e,
      { node: { id: "owner" } },
      { fragment: { id: "f", ownerId: "owner", memberIds: ["b", "e", "a"] } },
      { fragment: { id: "g", ownerId: "a", memberIds: ["b"] } },
      { fragment: { id: "h", ownerId: "e", memberIds: ["b"] } },
    ),
  ]);
  const p = overviewLayout(g);
  assert.equal(p.size, 4);
  assert.deepEqual(new Set(p.get("b").contours.map((o) => o.fragment.id)), new Set(["f", "g", "h"]));
  assert.equal(p.get("e").shared[0], p.get("b"));
  assert.equal(overviewLayout(g, false, new Set(), "radial").size, 3);
  assert.equal(overviewLayout(g).get("b").contours.length, 3);
});

test("unrelated containers stay disjoint", () => {
  const g = completeModel([
    row(a, b, { fragment: { id: "f", ownerId: "a" } }, { fragment: { id: "g", ownerId: "b" } }),
  ]);
  const p = overviewLayout(g);
  const x = p.get("a"),
    y = p.get("b");
  assert.ok(Math.abs(x.x - y.x) > (x.w + y.w) / 2 || Math.abs(x.y - y.y) > (x.h + y.h) / 2);
});

test("isolation follows multiple levels and cycles, excluding unrelated edges", () => {
  const g = completeModel([
    row(
      a,
      b,
      e,
      { node: { id: "c" } },
      { node: { id: "d" } },
      { edge: { id: "other", fromId: "a", toId: "b" } },
      { fragment: { id: "outer", ownerId: "a", memberIds: ["c"] } },
      { fragment: { id: "inner", ownerId: "c", memberIds: ["a", "e"] } },
      { fragment: { id: "excluded", ownerId: "b", memberIds: ["d"] } },
    ),
  ]);
  const scoped = overviewLayout(g, false, new Set(), "containers", "a");
  assert.deepEqual([...scoped.keys()].sort(), ["a", "b", "c"]);
  assert.equal(scoped.get("a").parent.id, null);
  assert.equal(scoped.get("b").expanded, false);
  assert.deepEqual(
    g.scene.links.map((l) => l.edge.id),
    ["e"],
  );
  assert.equal(overviewLayout(g).get("b").expanded, true);
  assert.equal(g.scene.links.length, 2);
});

test("a bridge detours around a foreign group and its label", () => {
  const { bridgeRoute } = require("./web/model.js");
  const owner = { x: 0, y: 400, w: 300, h: 140 };
  const child = { x: 0, y: 0 };
  const foreign = { x: 0, y: 185, w: 240, h: 100, object: { kind: "node" }, expanded: true };
  const path = bridgeRoute(owner, child, [owner, child, foreign]);
  assert.ok(path.length >= 3);
  assert.deepEqual(path.at(-1), child);
  for (let i = 1; i < path.length; i++) {
    const a = path[i - 1],
      b = path[i];
    assert.ok(a.x === b.x || a.y === b.y);
    assert.ok(
      Math.max(a.x, b.x) < -120 ||
        Math.min(a.x, b.x) > 120 ||
        Math.max(a.y, b.y) < 135 ||
        Math.min(a.y, b.y) > 235,
    );
  }
});

test("overlapping fragments do not reuse the same colour after a palette wrap", () => {
  const g = completeModel([
    row(
      a,
      b,
      ...Array.from({ length: 6 }, (_, i) => ({
        fragment: { id: "f" + i, memberIds: [i === 0 || i === 5 ? "a" : "b"] },
      })),
    ),
  ]);
  assert.notEqual(g.fragments.get("f0").ink, g.fragments.get("f5").ink);
});

test("row selection only offers typed topology, including inside lists", () => {
  const { rowHasGraph } = require("./web/model.js");
  assert.equal(rowHasGraph(row({ list: { values: [a] } })), true);
  assert.equal(rowHasGraph(row({ graphIdText: "node-3:1" })), false);
});

test("four overlapping groups have exact shared regions without extensions in both shapes", () => {
  const sets = [
    [0, 1, 8, 11],
    [2, 3, 8, 9, 10, 11],
    [4, 5, 9, 10, 11],
    [6, 7, 8, 10, 11],
  ];
  const owners = sets.map((indices, i) => ({
    fragment: { id: "f" + i, ownerId: "owner" + i, memberIds: indices.map(String) },
  }));
  const rows = [
    row(
      ...Array.from({ length: 12 }, (_, i) => ({ node: { id: String(i) } })),
      ...sets.map((_, i) => ({ node: { id: "owner" + i } })),
    ),
  ];
  for (const order of [owners, [owners[2], owners[0], owners[3], owners[1]]]) {
    const g = completeModel([...rows, row(...order)]);
    for (const shape of ["rect", "circle"]) {
      const boxes = overviewLayout(g, false, new Set(), "containers", null, shape);
      assert.equal(boxes.size, 16);
      for (const [i, indices] of sets.entries()) {
        const frame = boxes.get("owner" + i);
        if (shape === "circle") assert.equal(frame.w, frame.h);
        for (let j = 0; j < 12; j++) {
          const child = boxes.get(String(j));
          const dx = Math.abs(child.x - frame.x),
            dy = Math.abs(child.y - frame.y);
          const inside =
            shape === "circle" ? Math.hypot(dx, dy) <= frame.w / 2 : dx <= frame.w / 2 && dy <= frame.h / 2;
          assert.equal(inside, indices.includes(j), shape + " / " + i + " / " + j);
          if (inside) {
            if (shape === "circle") assert.ok(Math.hypot(dx, dy) + 67 < frame.w / 2);
            else assert.ok(dx + child.w / 2 < frame.w / 2 && dy + child.h / 2 < frame.h / 2);
          }
        }
      }
      const folded = overviewLayout(g, false, new Set(["owner0"]), "containers", null, shape);
      assert.equal(folded.get("11").contours.length, 3);
      assert.equal(folded.get("owner0").expanded, false);
      assert.equal(folded.has("0"), false);
    }
  }
});

test("circular containers enclose nested circles and scale linearly along a chain", () => {
  const rows = [];
  for (let i = 0; i < 48; i++)
    rows.push(
      row(
        { node: { id: String(i) } },
        { node: { id: "leaf" + i } },
        {
          fragment: {
            id: "f" + i,
            ownerId: String(i),
            memberIds: ["leaf" + i, ...(i === 47 ? [] : [String(i + 1)])],
          },
        },
      ),
    );
  const g = completeModel(rows);
  const boxes = overviewLayout(g, false, new Set(), "containers", null, "circle");
  for (const b of boxes.values()) {
    if (!b.expanded) continue;
    assert.equal(b.w, b.h);
    for (const c of b.children) assert.ok(Math.hypot(c.x - b.x, c.y - b.y) + c.w / 2 <= b.w / 2);
  }
  assert.ok(boxes.get("0").w < 30000);
});
