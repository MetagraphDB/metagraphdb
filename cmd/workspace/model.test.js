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
      row(
        a,
        { fragment: { id, matchedMemberId: "a" } },
        { fragment: { id: "h", parentId: id, depth: "2" } },
      ),
    ),
  );
  assert.equal(g.nodes.size, 1);
  assert.deepEqual([...g.fragments.get("h").parents], ["f", "g"]);
  assert.equal(overviewLayout(withContainers(g)).size, 4);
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
