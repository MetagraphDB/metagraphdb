const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

// Run the tab scripts together with a minimal result panel.
function panel() {
  const state = {
    tr: (s) => s,
    esc: (s) => s.replaceAll("&", "&amp;"),
    response: {},
    filter: { value: "" },
    renderTable() {},
  };
  state.$ = () => state.filter;
  vm.createContext(state);
  for (const file of ["model", "tools"])
    vm.runInContext(fs.readFileSync(__dirname + "/web/" + file + ".js", "utf8"), state);
  return state;
}

const row = (...values) => ({ values });
test("path directions reach GraphML, including incoming, mixed and repeated paths", () => {
  const p = panel();
  const path = row({ path: { nodeIds: ["a", "b", "c"], edgeIds: ["e", "r&1"], directions: ["FORWARD", "REVERSE"] } });
  const back = row({ path: { nodeIds: ["b", "a"], edgeIds: ["e"], directions: ["REVERSE"] } });
  p.graph = p.model([path, back]);
  const xml = p.graphXML();
  assert.equal((xml.match(/<edge /g) || []).length, 2);
  assert.match(xml, /<edge id="e" source="a" target="b"/);
  assert.match(xml, /<edge id="r&amp;1" source="c" target="b"/);
});

test("legacy paths need original edge evidence, malformed responses block export", () => {
  const p = panel();
  const path = row({ path: { nodeIds: ["b", "a"], edgeIds: ["e"] } });
  const edge = row({ edge: { id: "e", fromId: "a", toId: "b" } });
  for (const rows of [[path, edge], [edge, path]]) {
    p.graph = p.model(rows);
    assert.match(p.graphXML(), /source="a" target="b"/);
  }
  p.graph = p.model([path, edge], Infinity, 1);
  assert.ok(p.graph.edges.get("e").unknownDirection);
  assert.throws(() => p.graphXML(), /GraphML/);
  for (const invalid of [
    row({ path: { nodeIds: ["a"], edgeIds: ["e"] } }),
    row({ path: { nodeIds: ["b", "a"], edgeIds: ["e"], directions: ["FORWARD", "REVERSE"] } }),
    row({ edge: { id: "e", fromId: "b", toId: "a" } }),
  ]) {
    p.graph = p.model([edge, invalid]);
    assert.throws(() => p.graphXML());
  }
});

test("typed ordering preserves Int64 and Decimal precision, NULL last, CSV and reset", () => {
  const p = panel();
  const th = {};
  const grid = { querySelectorAll: () => [{}, th] };
  for (const [field, expected] of [
    ["integer", ["-10", "-2", "5", "9007199254740992", "9007199254740993"]],
    ["decimalValue", ["-1.11", "-1.05", "0", "1.05", "1.11", "1.2", "1.200000000000000001"]],
    ["floatValue", [-10, -3, -1, 0, 1.11, 1.2]],
  ]) {
    const rows = [row({ null: true }), ...expected.map((v) => row({ [field]: v })).reverse()];
    p.response.result = { rows: { columns: ["value"], rows } };
    p.setupColumns(grid);
    for (const want of [expected, [...expected].reverse()]) {
      th.onclick();
      const sorted = p.filteredRows();
      assert.deepEqual(sorted.slice(0, -1).map((r) => r.values[0][field]), want);
      assert.equal(sorted.at(-1), rows[0]);
      assert.equal(p.delimited(","), ["value", ...want, "NULL"].map((v) => '"' + v + '"').join("\r\n"));
    }
    th.onclick();
    assert.equal(p.filteredRows(), rows);
  }
  p.filter.value = "1.";
  p.response.sort = { i: 0, dir: -1 };
  assert.equal(p.delimited("\t"), "value\r\n1.2\r\n1.11");
});
