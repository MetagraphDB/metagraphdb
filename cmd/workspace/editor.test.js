const test = require("node:test");
const assert = require("node:assert/strict");
const { queryMarkup, querySuggestions, enableQueryCompletion } = require("./web/editor.js");

test("MDB collection operators are highlighted without changing properties, literals or comments", () => {
  const html = queryMarkup(
    "where f CONTAINS PATTERN { (n) } AND n.any = 'it\\'s ANY' // MAP <tag>\nRETURN $FILTER",
    (s) => s.replaceAll("<", "&lt;").replaceAll(">", "&gt;"),
  );
  assert.equal(
    html,
    "<b>where</b> f <b>CONTAINS</b> <b>PATTERN</b> { (n) } <b>AND</b> n.any = <i>'it\\'s ANY'</i> " +
      "<i>// MAP &lt;tag&gt;</i>\n<b>RETURN</b> $FILTER",
  );
});

test("manual completion respects word boundaries and code context", () => {
  const suggest = (s) => querySuggestions(s, s.length);
  assert.deepEqual(suggest("x INTE").words, ["INTERSECT", "INTERSECTS"]);
  for (const text of ["n.filter", "$map", "'FILTER", "WHERE true // ANY", "n.", "nothing"]) {
    assert.equal(suggest(text), null);
  }
  assert.deepEqual(querySuggestions("WHERE f patterX {}", 12), { start: 8, end: 15, words: ["PATTERN"] });
});

test("type completion distinguishes declarations, names, expressions and literals", () => {
  const suggest = (text) => querySuggestions(text, text.length);
  assert.deepEqual(suggest("CREATE TYPE Order ON NODE ex").words, ["EXPLICIT"]);
  assert.deepEqual(suggest("WRITE { CREATE EDGE OF t").words, ["TYPE"]);
  for (const before of [
    "FROM TYPE(",
    "MATCH (n:",
    "MATCH (n)-[e: ",
    "MATCH (n)-[:",
    "WHERE n IS NOT TYPE ",
    "DROP TYPE ",
    "CREATE NODE OF TYPE ",
    "CREATE NODE OF TYPE First, ",
    "ADD IF NOT EXISTS TYPE ",
    "REMOVE IF EXISTS TYPE ",
  ]) {
    assert.deepEqual(suggest(before + "or"), {
      typePrefix: "OR",
      start: before.length,
      end: before.length + 2,
    });
  }
  assert.equal(suggest("'FROM TYPE(o"), null);
  assert.equal(suggest("// MATCH (n:o"), null);
  assert.equal(
    queryMarkup("n.explicit IS TYPE Foo RETURN TYPES(n) // EXPLICIT", (s) => s),
    "n.explicit <b>IS</b> <b>TYPE</b> Foo <b>RETURN</b> <b>TYPES</b>(n) <i>// EXPLICIT</i>",
  );
});

function mockEditor(text, loadTypes) {
  const input = Object.assign(new EventTarget(), {
    value: text,
    selectionStart: text.length,
    selectionEnd: text.length,
    setRangeText(text, start, end) {
      this.value = this.value.slice(0, start) + text + this.value.slice(end);
    },
    removeAttribute() {},
    setAttribute() {},
  });
  const menu = {
    hidden: true,
    ownerDocument: { createElement: () => ({ setAttribute() {}, scrollIntoView() {} }) },
    replaceChildren(...items) {
      this.children = items;
    },
  };
  enableQueryCompletion(input, menu, loadTypes);
  const press = (keys) => input.dispatchEvent(Object.assign(new Event("keydown"), keys));
  return { input, menu, press };
}

test("Ctrl+Space uses catalog names only in type positions and filters unsafe text", async () => {
  let count = 0;
  const loadTypes = async () => {
    count++;
    return ["ORDER", "Parcel", "ORDER); DELETE", "", undefined];
  };
  const { input, press } = mockEditor("FROM TYPE(or", loadTypes);
  press({ ctrlKey: true, code: "Space" });
  await Promise.resolve();
  assert.equal(input.value, "FROM TYPE(ORDER");
  mockEditor("SHOW TYP", loadTypes).press({ ctrlKey: true, code: "Space" });
  assert.equal(count, 1);
});

test("an obsolete catalog response cannot overwrite edits", async () => {
  const { input, menu, press } = mockEditor("MATCH (n:", async () => ["ORDER"]);
  press({ ctrlKey: true, code: "Space" });
  input.value += "My";
  input.dispatchEvent(new Event("input"));
  await Promise.resolve();
  assert.equal(input.value, "MATCH (n:My");
  assert.equal(menu.hidden, true);
});

test("Ctrl+Space completes an unambiguous keyword and refreshes the overlay", () => {
  const { input, menu, press } = mockEditor("RETURN red");
  let refreshed = false;
  input.addEventListener("input", () => {
    refreshed = true;
  });
  press({ ctrlKey: true, code: "Space" });
  assert.equal(input.value, "RETURN REDUCE");
  assert.equal(menu.hidden, true);
  assert.equal(refreshed, true);
});

test("Escape dismisses suggestions and Enter inserts the selected option", () => {
  const { input, menu, press } = mockEditor("x INTE");
  press({ ctrlKey: true, code: "Space" });
  assert.equal(menu.hidden, false);
  press({ key: "Escape" });
  assert.equal(menu.hidden, true);
  assert.equal(input.value, "x INTE");
  press({ ctrlKey: true, code: "Space" });
  press({ key: "ArrowDown" });
  press({ key: "Enter" });
  assert.equal(input.value, "x INTERSECTS");
  assert.equal(menu.hidden, true);
});

const { statementAt } = require("./web/tools.js");
test("statement execution respects quoted semicolons, comments and WRITE blocks", () => {
  const text = "SHOW TYPES; WRITE { // ;\n CREATE NODE AS n SET name='a;\\'b'; RETURN n; }; SHOW SCHEMA";
  assert.equal(statementAt(text, 0), "SHOW TYPES");
  assert.equal(
    statementAt(text, text.indexOf("RETURN")).trim(),
    "WRITE { // ;\n CREATE NODE AS n SET name='a;\\'b'; RETURN n; }",
  );
  assert.equal(statementAt(text, text.length).trim(), "SHOW SCHEMA");
});

test("nesting operators respect the server version, literals and comments", () => {
  const { supportsNesting } = require("./web/editor.js");
  for (const version of ["0.12", "0.9", undefined]) assert.equal(supportsNesting(version), false);
  for (const version of ["0.13", "0.14", "1.0"]) assert.equal(supportsNesting(version), true);
  const input = "MATCH [payment] ";
  assert.deepEqual(querySuggestions(input, input.length).words.slice(0, 2), [">>", "<<"]);
  assert.ok(!querySuggestions(input, input.length, false).words.includes(">>"));
  assert.equal(
    queryMarkup("[a] >> (n) << [b] '>>' // <<", (s) => s.replaceAll("<", "&lt;").replaceAll(">", "&gt;")),
    "[a] <b>&gt;&gt;</b> (n) <b>&lt;&lt;</b> [b] <i>'&gt;&gt;'</i> <i>// &lt;&lt;</i>",
  );
});
