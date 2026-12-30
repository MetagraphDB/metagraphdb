const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const root = path.resolve(__dirname, "../..");
const read = (file) => fs.readFileSync(path.resolve(root, file), "utf8").replace(/\r\n/g, "\n");
const english = (file) => file.endsWith(".en.md");
const pages = ["README.md", "README.en.md", "CONTRIBUTING.md", "CONTRIBUTING.en.md"];
for (const entry of fs.readdirSync(path.join(root, "docs"), { recursive: true })) {
  if (entry.endsWith(".md")) pages.push(path.join("docs", entry));
}

// GitHub headings in the documentation use ATX syntax. Skip fenced examples.
function headings(text) {
  const ids = new Set();
  for (const [, heading] of text.matchAll(/^#{1,6}\s+(.+)$/gm)) {
    const slug = heading.replace(/\[([^\]]*)\]\([^)]+\)/g, "$1").toLowerCase()
      .replace(/[^\p{L}\p{N}_ -]/gu, "").replaceAll(" ", "-");
    let id = slug;
    for (let i = 1; ids.has(id); i++) id = slug + "-" + i;
    ids.add(id);
  }
  return ids;
}

test("each guide links to its translation and uses its own language for navigation and images", () => {
  const docs = new Map();
  for (const file of pages) {
    const raw = read(file);
    const body = raw.replace(/^```[^\n]*\n[\s\S]*?^```\s*$/gm, "");
    docs.set(file, { raw, body, ids: headings(body) });
  }
  const targets = new Map();
  for (const [file, { raw, body, ids }] of docs) {
    const links = [];
    targets.set(file, links);
    const en = english(file);
    const other = en ? file.replace(/\.en\.md$/, ".md") : file.replace(/\.md$/, ".en.md");
    assert.ok(docs.has(other), "Missing " + other);
    assert.equal(ids.size, docs.get(other).ids.size, "Heading count differs in " + file);
    const link = "[" + (en ? "Русский" : "English") + "](" + path.basename(other) + ")";
    assert.ok(body.includes(link), "Missing language switch in " + file);
    if (en) assert.doesNotMatch(raw.replace(link, ""), /\p{Script=Cyrillic}/u, file);
    for (const [, url] of body.replace(link, "").matchAll(/(?:\]\(|(?:href|src)=")([^"\s)]+)/g)) {
      if (url.startsWith("http://localhost:3000")) {
        assert.equal(new URL(url).searchParams.get("lang"), en ? "en" : "ru", file);
      }
      if (/^[a-z]+:/i.test(url)) continue;
      const [name, hash] = decodeURIComponent(url).split("#");
      const target = name ? path.normalize(path.join(path.dirname(file), name)) : file;
      const error = file + " → " + url;
      assert.ok(fs.existsSync(path.join(root, target)), error);
      if (target.endsWith(".md")) {
        assert.equal(english(target), en, error);
        const headings = [...docs.get(target).ids];
        const section = hash ? headings.indexOf(hash) : -1;
        if (hash) assert.notEqual(section, -1, error);
        // Compare the destination section by position, even when its translated slug differs.
        links.push(target.replace(/\.en\.md$/, ".md") + "#" + section);
      } else if (/\.(png|mdb|ebnf)$/.test(target) && path.basename(target) !== "header.png") {
        assert.equal(target.includes(".en."), en, error);
      }
    }
  }
  for (const [file, links] of targets) {
    if (!english(file)) continue;
    const other = file.replace(/\.en\.md$/, ".md");
    assert.deepEqual(links.sort(), targets.get(other).sort(), "Different destinations in " + file);
  }
});

test("translations preserve the payment graph and MDB Query grammar", () => {
  const seed = (lang) => read("docs/payment" + lang + ".md").split("```text")[1].split("```")[0];
  const structure = (text) => text.replace(/(SET (?:name|kind) = )'[^']*'/g, "$1''");
  assert.equal(structure(seed(".en")), structure(seed("")));
  assert.doesNotMatch(seed(".en"), /\p{Script=Cyrillic}/u);
  const grammar = (lang) => read("docs/metagraph-query" + lang + ".ebnf").replace(/\/\/.*$/gm, "");
  assert.equal(grammar(".en"), grammar(""));
});

test("Workspace strings and localized examples have English labels", () => {
  const source = read("cmd/workspace/web/i18n.js");
  const labels = JSON.parse(source.match(/const english = (\{[\s\S]*?\n\});/)[1]);
  const ui = (name) => read("cmd/workspace/web/" + name);
  for (const file of ["app.js", "write.js", "containers.js", "graph.js", "shell.js", "tools.js", "viewport.js"]) {
    for (const [, literal] of ui(file).matchAll(/\btr\(("(?:[^"\\]|\\.)*")\)/g)) {
      const key = JSON.parse(literal);
      assert.ok(labels[key], file + " → " + key);
    }
  }
  for (const [, key] of (ui("index.html") + ui("tab.html")).matchAll(/(?:>|(?:title|aria-label|placeholder)=")([^"<>]*?\p{Script=Cyrillic}[^"<>]*?)(?=<|")/gu)) {
    const text = key.trim().replace(/\s+/g, " ");
    if (!["Язык / Language", "Русский"].includes(text)) assert.ok(labels[text], text);
  }
  for (const name of ["Банк", "Хранилище", "Сервис"]) {
    assert.ok(read("docs/payment.en.md").includes("'" + labels[name] + "'"), name);
  }
});
