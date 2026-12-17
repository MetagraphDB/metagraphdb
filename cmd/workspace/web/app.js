const query = $("query");
const membersQuery = (id) => `FROM FRAGMENT('${id}') AS f
MATCH MEMBER m IN FRAGMENT f
RETURN f, m
LIMIT 100`;
const overviewQuery = "FROM METAGRAPH AS x\nRETURN x";
const examples = {
  "Вся структура": overviewQuery,
  "Группы узлов": "FROM NODE AS n\nRETURN n.kind, COUNT(*) AS total\nGROUP BY n.kind ORDER BY total DESC",
  "Соседи участников": "FROM FRAGMENT('fragment-1:1') AS f\nMATCH MEMBER NODE n IN FRAGMENT f\nOPTIONAL MATCH (n)-->(b)\nRETURN n, COLLECT(DISTINCT b) AS neighbors GROUP BY n LIMIT 50",
  "Свойства в базе": "SHOW PROPERTIES",
  "Объявленные типы": "SHOW TYPES",
  "Профиль запроса": "PROFILE FROM NODE AS n RETURN n._id ORDER BY n._id LIMIT 20",
  "Состав фрагмента": membersQuery("fragment-1:1"),
  "Узлы и рёбра": "FROM NODE AS a\nMATCH (a)-[e]->(b)\nRETURN a, e, b\nLIMIT 50",
  "Общий участник": "FROM NODE('node-6:1') AS n\nMATCH FRAGMENT f CONTAINING n DIRECTLY\nRETURN n, f",
  "Свойства узлов": "FROM NODE AS n\nRETURN n._id, n.name, n.kind\nORDER BY n._id LIMIT 100",
  "Смешанный результат": "FROM EDGE AS e\nRETURN e, e.name AS label\nLIMIT 25",
  Пути: "FROM NODE('node-2:1') AS a\nMATCH p = ACYCLIC (a)-->{1,3}(b)\nRETURN p, b LIMIT 25",
  Вложенность:
    "FROM FRAGMENT('fragment-1:1') AS f\nMATCH OCCURRENCE v IN HIERARCHY OF f WITH DEPTH AS d\nRETURN v, d",
};
// Each example is a separate statement. Let the user inspect the order
// schema and choose when to submit each step, just like write templates.
const typeExamples = {
  "1. Объявить явный тип": {
    text: `CREATE TYPE Order ON NODE EXPLICIT (
  price decimal NOT NULL
)`,
  },
  "2. Объявить вычисляемый тип": {
    text: `CREATE TYPE LargeOrder ON NODE AS n
WHERE n.price > decimal(100)
(price decimal NOT NULL)`,
  },
  "3. Создать заказ": {
    text: `WRITE {
  CREATE NODE OF TYPE Order AS n SET price = decimal('199');
  RETURN n
}`,
  },
  "4. Показать типы заказов": {
    text: `FROM TYPE(Order) AS n
RETURN n, TYPES(n) AS assigned
LIMIT 50`,
  },
  "5. Отобрать крупные заказы": {
    text: `MATCH (n:Order)
WHERE n IS TYPE LargeOrder
RETURN n LIMIT 50`,
  },
  "Назначить тип после создания": {
    text: `WRITE {
  CREATE NODE AS n SET price = decimal('45');
  ADD TYPE Order TO n;
  RETURN n
}`,
  },
};
const collectionExamples = {
  "Фрагменты с обоими узлами": `FROM FRAGMENT AS f
WHERE f CONTAINS ALL ['node-6:1', 'node-9:1']
RETURN f LIMIT 50`,
  get "Связь внутри фрагмента"() {
    return `FROM FRAGMENT AS f
WHERE f CONTAINS PATTERN {
  (a {kind: '${t("Сервис")}'})-[e]->(b {kind: '${t("Хранилище")}'})
}
RETURN f LIMIT 50`;
  },
  get "Сервисы по фрагментам"() {
    return `FROM FRAGMENT AS f
CALL {
  FROM MEMBERS(f) AS m
  WHERE m.kind = '${t("Сервис")}'
  RETURN COLLECT(m.name) AS services
}
RETURN f._id, services LIMIT 50`;
  },
  "Узлы из подзапроса": `FROM NODE AS n
WHERE n._id IN (
  FROM EDGE AS e
  WHERE e.latency_ms > 30
  RETURN e._from
)
RETURN n LIMIT 50`,
  get "Участники по имени"() {
    return `FROM FRAGMENT AS f
WHERE ANY(name IN COLLECT {
  FROM MEMBERS(f) AS m RETURN m.name
} WHERE name = '${t("Банк")}')
RETURN f LIMIT 50`;
  },
  "Медленные связи": `FROM FRAGMENT AS f
WITH f, COLLECT {
  FROM MEMBERS(f) AS m
  WHERE TYPEOF(m) = 'EDGE'
  RETURN m.latency_ms
} AS times
RETURN f._id, FILTER(t IN times WHERE t > 30) AS slow
LIMIT 50`,
};
const offline = window.savedResults;
let graph,
  selected,
  response,
  historyStack = [],
  pending = false;
const kinds = { node: "Узел", edge: "Ребро", fragment: "Фрагмент" };
function editor(text, parameters = "") {
  setParams(parameters);
  query.value = text;
  query.scrollTop = query.scrollLeft = 0;
  highlight();
}
function highlight() {
  const lines = query.value.split("\n");
  document
    .querySelector(".editor")
    .style.setProperty("--query-lines", Math.min(11, Math.max(4, lines.length)));
  $("lines").textContent = lines.map((_, i) => i + 1).join("\n");
  $("highlight").innerHTML = queryMarkup(query.value, esc) + "\n";
  scrollEditor();
}
function scrollEditor() {
  $("lines").scrollTop = $("highlight").scrollTop = query.scrollTop;
  $("highlight").scrollLeft = query.scrollLeft;
}
enableQueryCompletion(query, $("completions"), async () => {
  if (!activeConnection || pending) return [];
  const target = activeConnection;
  const identity = authContext;
  const res = await sendRequest("/query", target, "SHOW TYPES");
  if (!res.ok) return [];
  const { rows } = await res.json();
  if (target !== activeConnection || identity !== authContext) return [];
  return (rows?.rows || []).map((row) => row.values[1].stringValue);
});
query.oninput = highlight;
query.onscroll = scrollEditor;
query.onkeydown = (e) => {
  if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
    e.preventDefault();
    if (!e.repeat) run();
  }
};
params.onkeydown = query.onkeydown;
function populateExamples() {
  const menu = $("examples");
  menu.replaceChildren(menu.firstElementChild);
  for (const [name, text] of Object.entries(examples)) {
    if (!offline || Object.hasOwn(offline, text)) $("examples").add(new Option(t(name), name));
  }
  const collectionsGroup = document.createElement("optgroup");
  collectionsGroup.label = t("Коллекции и подзапросы");
  for (const [name, text] of Object.entries(collectionExamples)) {
    if (!offline || Object.hasOwn(offline, text)) collectionsGroup.append(new Option(t(name), name));
  }
  if (collectionsGroup.childElementCount) $("examples").append(collectionsGroup);
  if (!offline) {
    for (const [label, templates] of [
      [t("Типы заказов · открыть в редакторе"), typeExamples],
      [t("Запись · открыть в редакторе"), writeExamples],
    ]) {
      const group = document.createElement("optgroup");
      group.label = label;
      for (const name of Object.keys(templates)) group.append(new Option(t(name), name));
      $("examples").append(group);
    }
  }
}
populateExamples();
$("examples").onchange = (e) => {
  if (!pending) {
    const template = writeExamples[e.target.value] ?? typeExamples[e.target.value];
    if (template) {
      clearResults();
      editor(template.text, template.params);
      $("error").hidden = true;
      query.focus();
    } else {
      editor(examples[e.target.value] ?? collectionExamples[e.target.value]);
      run();
    }
  }
  e.target.selectedIndex = 0;
};
$("run").onclick = () => run();
async function fetchRows(text, parameters = "") {
  if (offline) {
    if (!Object.hasOwn(offline, text))
      throw Error("Для произвольных запросов запустите go run ./cmd/workspace. В этом файле доступны примеры из меню.");
    return offline[text];
  }
  if (!activeConnection) throw Error("Сначала подключитесь к MetagraphDB.");
  return request("/query", activeConnection, queryBody(text, parameters), !!parameters);
}
async function run(fragmentId) {
  if (pending || !connected()) return;
  const text = fragmentId ? membersQuery(fragmentId) : query.value;
  const parameters = fragmentId ? "" : params.value.trim();
  busy(true);
  $("run").classList.add("busy");
  reportWrite();
  $("error").hidden = true;
  $("error").textContent = "";
  const start = performance.now();
  try {
    const result = await fetchRows(text, parameters);
    const ms = Math.round(performance.now() - start);
    if (!fragmentId) historyStack = [];
    if (fragmentId) editor(text);
    response = {
      result,
      parameters,
      ids: result.write ? returnedIDs(result.rows?.rows || []) : [],
      text,
      ms,
      fragmentId,
      focus: null,
      overview: result.rows?.completeMetagraph,
      closed: new Set(),
      loaded: new Map(),
    };
    historyStack.push(response);
    showResult();
  } catch (e) {
    showError(e, "", response ? " · Ниже показан предыдущий результат." : "");
  } finally {
    busy(false);
    $("run").classList.remove("busy");
  }
}
function back(i) {
  if (pending) return;
  historyStack.length = i + 1;
  response = historyStack[i];
  editor(response.text, response.parameters);
  $("error").hidden = true;
  showResult();
}
function labelChoices() {
  for (const kind of ["node", "edge"]) {
    const selector = $(kind + "Label");
    const keys = new Set();
    for (const x of graph[kind + "s"].values()) for (const k of Object.keys(props(x))) keys.add(k);
    selector.replaceChildren(
      new Option(t("Авто"), "auto"),
      new Option("GraphID", "id"),
      new Option(t("Без подписи"), "none"),
    );
    for (const k of [...keys].sort()) selector.add(new Option(k, "prop:" + k));
    if (labelKeys[kind].startsWith("prop:") && !keys.has(labelKeys[kind].slice(5)))
      selector.add(new Option(labelKeys[kind].slice(5) + t(" (нет в ответе)"), labelKeys[kind]));
    selector.value = labelKeys[kind];
    selector.disabled = !graph[kind + "s"].size;
    selector.onchange = () => {
      labelKeys[kind] = selector.value;
      select(selected);
    };
  }
}
document.addEventListener("click", (e) => {
  if (!$("labels").contains(e.target)) $("labels").open = false;
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") $("labels").open = false;
});
svg.onkeydown = (e) => {
  const id = e.target.closest("[data-toggle]")?.dataset.toggle;
  if (id && (e.key === "Enter" || e.key === " ")) {
    e.preventDefault();
    toggleOwner(id);
  }
};
function repaint(id) {
  positions = overviewLayout(graph, matchMedia("(max-width:740px)").matches, response.closed);
  $("unfold").hidden = !response.closed.size;
  select(id);
  fit();
}
$("unfold").onclick = () => {
  response.closed.clear();
  repaint(selected);
};
function toggleOwner(id) {
  if (pending) return;
  if (response.closed.has(id)) response.closed.delete(id);
  else response.closed.add(id);
  repaint(id);
}
async function openFragment(id, load = false) {
  if (pending || !connected() || !/^fragment-\d+:\d+$/.test(id)) return;
  const owner = [...graph.nodes.values(), ...graph.edges.values()].find((x) => x.fragmentId === id);
  if (!owner && !graph.fragments.has(id)) return inspectFragment(id);
  if (!load && owner && graph.scene?.owners.has(owner.id)) return toggleOwner(owner.id);
  const source = response;
  busy(true);
  $("error").hidden = true;
  try {
    const result = await fetchRows(membersQuery(id));
    if (source !== response) return;
    const rows = result.rows?.rows || [];
    source.loaded.set(id, [
      { values: [{ fragment: { id, ownerId: owner?.id || graph.fragments.get(id)?.ownerId } }] },
      ...rows,
    ]);
    source.focus = owner?.id || id;
    source.closed.delete(source.focus);
    showResult();
  } catch (e) {
    showError(e);
  } finally {
    busy(false);
  }
}
function inspectFragment(id) {
  if (!/^fragment-\d+:\d+$/.test(id)) return;
  const i = historyStack.findIndex((s) => s.fragmentId === id || s.text === membersQuery(id));
  if (i !== -1) back(i);
  else run(id);
}
function showResult() {
  $("empty").hidden = true;
  $("table").disabled = false;
  const rows = response.result.rows?.rows || [];
  reportWrite(response.result.write);
  const sceneRows = response.objectRows || rows;
  graph = response.overview ? completeModel(sceneRows) : model(sceneRows);
  if (!response.overview) {
    if (response.loaded.size) {
      // Additional reads extend the scene only. The result table stays unchanged.
      const prefix = sceneRows.slice(0, graph.truncatedAt ?? sceneRows.length);
      const enlarged = model(prefix.concat(...response.loaded.values()), Infinity);
      enlarged.truncatedAt = graph.truncatedAt;
      graph = enlarged;
    }
    withContainers(graph);
  }
  labelChoices();
  $("unfold").hidden = !response.closed.size;
  const large = graph.truncatedAt !== undefined;
  if (large) {
    $("summary").textContent = graph.truncatedAt
      ? t("Граф по первым ") + graph.truncatedAt + t(" строкам · все строки в таблице")
      : t("Слишком много объектов в первой строке для графа");
  }
  $("timing").textContent =
    (offline ? t("Снимок · ") : "") + t("Строк: ") + rows.length + (offline ? "" : "  ·  " + response.ms + t(" мс"));
  $("graph").disabled = !graph.all.size && !response.ids.length;
  $("graph").title = large ? t("Для просмотра графа сократите результат до 350 объектов с помощью LIMIT") : "";
  if (!large)
    $("summary").textContent = graph.all.size
      ? `${t("Узлы")} ${graph.nodes.size}   ·   ${t("Рёбра")} ${graph.edges.size}   ·   ${t("Фрагменты")} ${graph.fragments.size}`
      : "";
  if (response.result.write) {
    if (!response.objectRows && response.ids.length) $("summary").textContent = t("Граф по GraphID из RETURN");
    if (response.objectRows && !large && response.ids.length > 350)
      $("summary").textContent += t(" · первые 350 GraphID");
    $("timing").textContent = response.result.write.serverPlan
      ? response.ms + t(" мс")
      : t("Входных строк: ") + response.result.write.rows + " · " + response.ms + t(" мс");
  }
  if (rows.length === 100 && response.text.endsWith("LIMIT 100"))
    $("summary").textContent += t(" · Достигнут LIMIT 100");
  $("legend").innerHTML =
    ([...graph.nodes.values()].some((x) => x.groups.size > 1)
      ? '<span class="shared"></span>' + t("Общий узел") + " "
      : "") +
    (graph.fragments.size || [...graph.all.values()].some((x) => x.fragmentId)
      ? '<span class="own">±</span>' + t("Состав")
      : t("<i></i>Узел<b>→</b>Ребро"));
  if (response.loaded.size)
    $("summary").textContent +=
      t(" · с раскрытиями") +
      ([...response.loaded.values()].some((rows) => rows.length === 101) ? " · LIMIT 100" : "");
  $("trail").innerHTML =
    historyStack.length < 2
      ? ""
      : historyStack
          .map(
            (s, i) =>
              `<button data-back="${i}" ${i === historyStack.length - 1 ? "disabled" : ""}>${esc(s.overview ? t("Вся структура") : s.fragmentId || t("Исходный запрос"))}</button>`,
          )
          .join("›");
  $("trail").scrollLeft = $("trail").scrollWidth;
  $("grid").replaceChildren();
  $("grid").scrollTop = $("grid").scrollLeft = 0;
  if (graph.all.size) {
    positions = overviewLayout(graph, matchMedia("(max-width:740px)").matches, response.closed);
    select(response.focus);
    tab(true);
    fit();
  } else tab(false);
}
$("trail").onclick = (e) => {
  if (e.target.dataset.back) back(Number(e.target.dataset.back));
};
function tab(isGraph) {
  $("stage").hidden = !isGraph;
  $("labels").hidden = !isGraph;
  $("unfold").hidden = !isGraph || !response?.closed.size;
  $("grid").hidden = isGraph;
  $("graph").classList.toggle("active", isGraph);
  $("table").classList.toggle("active", !isGraph);
  if (response && !isGraph && !$("grid").firstChild) renderTable();
}
$("graph").onclick = () => (response?.ids.length && !graph?.all.size ? openWriteGraph() : tab(true));
$("table").onclick = () => tab(false);

function fields(data) {
  return (
    "<dl>" +
    Object.entries(data)
      .map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`)
      .join("") +
    "</dl>"
  );
}
function reveal(id) {
  if (response.closed.size && revealParents(graph, response.closed, id)) return repaint(id);
  select(id);
}
function select(id) {
  selected = id;
  response.focus = id;
  const x = graph.all.get(id),
    panel = $("details");
  panel.hidden = !x;
  draw();
  if (!x) return;
  const chip = (id) => {
    const f = graph.fragments.get(id);
    const owner = graph.all.get(f.ownerId);
    const ink = zoneColor(id);
    return `<button data-select="${esc(id)}" class="jump chip" style="color:${ink};background:${ink}0c"><span style="background:${ink}">${f.index + 1}</span>${owner ? short(title(owner), 16) : esc(id)} <small>${owner ? esc(id) : ""}</small></button>`;
  };
  const jump = (id) =>
    graph.fragments.has(id)
      ? chip(id)
      : graph.all.has(id)
        ? `<button class="jump" data-select="${esc(id)}">${short(title(graph.all.get(id)))} <span>→</span></button>`
        : `<p><code>${esc(id)}</code></p>`;
  const open = (id) =>
    `<button data-open="${esc(id)}" class="jump open">${glyph("fragment")} ${esc(id)} <span>↗</span></button>`;
  let html = `<div class="aside-title">${t(kinds[x.kind])}${x.stub ? " · ссылка" : ""}<button aria-label="${t("Закрыть")}" id="close">×</button></div>
    <div class="identity"><div class="symbol" style="background:${color(x)}">${glyph(typeOf(x), 23)}</div>
    <div><h2>${esc(title(x))}</h2>${title(x) !== x.id ? "<code>" + esc(x.id) + "</code>" : ""}</div></div>`;
  const box = graph.scene?.boxes.get(id);
  if (box?.fragment && x.kind !== "fragment") {
    html += `<button class="jump open" data-toggle="${esc(id)}">${box.expanded ? t("Свернуть") : t("Раскрыть")} ${x.kind === "edge" ? t("метаребро") : t("метавершину")} <span>${box.expanded ? "−" : "+"}</span></button>`;
  }
  if (x.kind === "edge") {
    html +=
      '<h3>' + t("Концы ребра") + '</h3><div class="direction">' + jump(x.fromId) + " → " + jump(x.toId) + "</div>";
    if (x.exits?.length) html += t("<h3>Выходит из</h3>") + x.exits.map(chip).join("");
    if (x.enters?.length) html += t("<h3>Входит в</h3>") + x.enters.map(chip).join("");
  }
  if (x.kind === "fragment") {
    if (x.ownerId) html += t("<h3>Владелец</h3>") + jump(x.ownerId);
    if (x.depths.size) html += fields({ [t("Глубина")]: [...x.depths].join(", ") });
    if (x.parents.size) html += t("<h3>Родительские фрагменты</h3>") + [...x.parents].map(jump).join("");
    const children = [...graph.fragments.values()].filter((f) => f.parents.has(id));
    if (children.length) html += t("<h3>Вложенные фрагменты</h3>") + children.map((f) => jump(f.id)).join("");
    if (x.crossings?.length)
      html += t("<h3>Внешние связи · ") + x.crossings.length + "</h3>" + x.crossings.map(jump).join("");
    if (x.members.size)
      html += t("<h3>Участники в ответе · ") + x.members.size + "</h3>" + [...x.members].map(jump).join("");
    if (!graph.complete && !response.loaded.has(id) && response.text !== membersQuery(id))
      html += `<button class="jump open" data-load="${esc(id)}">${t("Загрузить состав здесь")}</button>`;
    if (response.text !== membersQuery(id))
      html += `<button class="jump" data-inspect="${esc(id)}">${t("Только состав")} ↗</button>`;
  } else {
    html +=
      t("<h3>Свойства</h3>") +
      (Object.keys(props(x)).length
        ? fields(props(x))
        : "<p>" + (x.stub ? t("В ответе есть только ссылка.") : t("Нет свойств")) + "</p>");
    if (x.fragmentId)
      html +=
        t("<h3>Собственный фрагмент</h3>") +
        (graph.fragments.has(x.fragmentId) ? chip(x.fragmentId) : open(x.fragmentId));
    if (x.groups.size) {
      html += x.kind === "edge" ? t("<h3>Само ребро входит в</h3>") : t("<h3>Входит в состав</h3>");
      html += [...x.groups].map(chip).join("");
    } else if (x.kind === "edge" && graph.complete) {
      html += t("<p>Само ребро не входит в состав фрагментов.</p>");
    }
    if (x.kind === "node") {
      const adjacent = [...graph.edges.values()].filter((e) => e.fromId === id || e.toId === id);
      if (adjacent.length)
        html += t("<h3>Рёбра · ") + adjacent.length + "</h3>" + adjacent.map((e) => jump(e.id)).join("");
    }
  }
  panel.innerHTML = html;
  panel.scrollTop = 0;
}
$("details").onclick = (e) => {
  const button = e.target.closest("button");
  if (!button) return;
  if (button.dataset.open) openFragment(button.dataset.open);
  else if (button.dataset.load) openFragment(button.dataset.load, true);
  else if (button.dataset.inspect) inspectFragment(button.dataset.inspect);
  else if (button.dataset.toggle) toggleOwner(button.dataset.toggle);
  else reveal(button.dataset.select);
};

function cell(v) {
  if (v.list) {
    const items = v.list.values || [];
    return `<details><summary>${t("Список")} · ${items.length}</summary>${items.map(cell).join(", ")}</details>`;
  }
  const obj = v.node || v.edge || v.fragment || v.path || v.properties;
  if (!obj) return esc(scalar(v) ?? "NULL");
  const label = obj.id || (v.path ? t("Путь · ") + (obj.edgeIds?.length || 0) : t("Свойства"));
  const data = v.properties ? props(v) : obj.properties ? { ...obj, properties: props(obj) } : obj;
  return `<details><summary>${esc(label)}</summary>${esc(JSON.stringify(data, null, 2))}</details>`;
}
function renderTable() {
  const grid = $("grid"),
    { rows, explanation } = response.result;
  if (response.result.write && !rows.columns?.length) {
    grid.innerHTML = t("<p>Запись выполнена без RETURN. Для просмотра данных выполните запрос чтения.</p>");
    return;
  }
  if (explanation) {
    grid.innerHTML = "<pre>" + esc(explanation.logical + "\n\n" + explanation.physical) + "</pre>";
    return;
  }
  grid.innerHTML =
    "<table><thead><tr><th>#</th>" +
    (rows.columns || []).map((c) => "<th>" + esc(c) + "</th>").join("") +
    "</tr></thead><tbody></tbody></table>";
  if (!rows.rows?.length) {
    grid.insertAdjacentHTML("beforeend", t("<p>Нет строк</p>"));
    return;
  }
  let offset = 0;
  const more = document.createElement("button");
  more.textContent = t("Показать ещё");
  grid.append(more);
  more.onclick = () => {
    const batch = rows.rows.slice(offset, offset + 100);
    grid
      .querySelector("tbody")
      .insertAdjacentHTML(
        "beforeend",
        batch
          .map(
            (row) =>
              "<tr><td>" +
              ++offset +
              "</td>" +
              row.values.map((v) => "<td>" + cell(v) + "</td>").join("") +
              "</tr>",
          )
          .join(""),
      );
    more.hidden = offset === rows.rows.length;
  };
  more.click();
}

// Connection state belongs to this tab. Never mix result rows or fragment
// reads from different databases, even when both use the same GraphIDs.
let activeConnection = "";
const connection = $("connection");
const connected = () => !!(offline || activeConnection);
function busy(value) {
  pending = value;
  $("language").disabled = pending;
  connection.disabled = $("connect").disabled = $("loginButton").disabled = pending;
  readOnly.disabled = pending || forceReadOnly;
  $("run").disabled = $("examples").disabled = pending || !connected();
}
let currentError;
function showError(error, prefix = "", suffix = "") {
  const message = error.message;
  currentError = () => {
    $("error").textContent = t(prefix) + gatewayMessage(message) + t(suffix);
  };
  currentError();
  $("error").hidden = false;
}

let currentStatus;
function statusMessage(state, text, heading, hint, target = "") {
  currentStatus = () => {
    $("mode").textContent = t(text);
    $("emptyTitle").textContent = t(heading) + target;
    $("emptyHint").textContent = gatewayMessage(hint);
  };
  currentStatus();
  $("mode").dataset.state = state;
  $("mode").title = "";
}
function clearResults() {
  currentError = undefined;
  response = graph = selected = positions = bounds = drag = undefined;
  historyStack = [];
  reportWrite();
  for (const id of ["grid", "stage", "error", "unfold", "labels", "details"])
    $(id).hidden = true;
  for (const id of ["summary", "timing", "trail", "grid", "details", "canvas"]) $(id).replaceChildren();
  for (const id of ["table", "graph"]) {
    $(id).disabled = true;
    $(id).classList.remove("active");
  }
  $("empty").hidden = false;
}
// Completion shares the connection headers but must not replace the visible
// query result or update the connection status on a late response.
let authContext;
function sendRequest(path, target, text, json = false) {
  return fetch(path, {
    method: "POST",
    headers: {
      ...(authContext?.target === target && authContext ? authContext.headers : {}),
      "X-MDB-Browser": "1",
      "X-MDB-Connection": target,
      "X-MDB-Read-Only": String(readOnly.checked),
      "Content-Type": json ? "application/json" : "text/plain;charset=UTF-8",
    },
    body: text,
  });
}
async function request(path, target, text, json = false) {
  let res;
  try {
    res = await sendRequest(path, target, text, json);
  } catch {
    activeConnection = "";
    statusMessage("failed", "Нет связи", "Workspace недоступен", "Проверьте запуск сервиса.");
    throw Error("Нет связи с Workspace. Если выполнялась запись, проверьте данные перед повтором.");
  }
  if (!res.ok) {
    const message = (await res.text()).trim();
    if (path === "/query" && res.status === 502) {
      activeConnection = "";
      statusMessage("failed", "Нет связи", "Сервер недоступен", "Проверьте адрес и повторите подключение.");
    }
    throw Error(message);
  }
  let result;
  try {
    result = await res.json();
  } catch {
    throw Error("Не удалось получить ответ сервера. Если выполнялась запись, проверьте данные перед повтором.");
  }
  const write = res.headers.get("X-MDB-Write");
  if (write) result.write = JSON.parse(write);
  return result;
}
async function connect() {
  if (pending) return;
  const target = connection.value.trim();
  activeConnection = "";
  clearResults();
  busy(true);
  statusMessage("waiting", "Проверка…", "Подключение к MetagraphDB", "Запрашиваем версию сервера");
  try {
    if (!target || /[^!-~]/.test(target))
      throw Error("Укажите адрес в формате host:port или grpc://host:port.");
    const info = await request("/connect", target);
    activeConnection = target;
    connection.value = target;
    statusMessage(
      "ok",
      "MDB " + info.queryLanguageVersion,
      "Подключено к ",
      "Выполните запрос или выберите пример в меню.",
      target,
    );
    $("mode").title = "MetagraphDB API v" + info.apiVersion;
    $("connect").textContent = t("Переподключить");
  } catch (error) {
    statusMessage("failed", "Нет связи", "Не удалось подключиться", error.message);
    $("connect").textContent = t("Повторить");
  } finally {
    busy(false);
  }
}
function editConnection() {
  loadAccess();
  activeConnection = "";
  clearResults();
  $("connect").textContent = t("Подключиться");
  statusMessage(
    "idle",
    "Адрес изменён",
    "Подключитесь к MetagraphDB",
    "Введите адрес сервера и нажмите «Подключиться».",
  );
  busy(false);
}
function clearIdentity() {
  authContext = undefined;
  $("loginForm").reset();
  $("loginButton").textContent = t("Вход");
  editConnection();
}
connection.oninput = clearIdentity;
$("loginTLS").onchange = () => { $("tlsWarning").hidden = $("loginTLS").checked; };
let configuredConnection = "";
let configuredTLS = "";
$("loginButton").onclick = () => {
  const currentTarget = connection.value.trim();
  const tlsMode = currentTarget === configuredConnection ? configuredTLS : "";
  $("loginTLS").disabled = !!tlsMode;
  $("loginTLS").checked = (tlsMode || authContext?.headers["X-MDB-TLS"]) !== "false";
  $("loginTLS").onchange();
  $("loginHost").textContent = connection.value.trim();
  $("signOut").hidden = !authContext;
  $("loginDialog").showModal();
};
$("signOut").onclick = () => { clearIdentity(); $("loginDialog").close(); };
$("cancelLogin").onclick = () => $("loginDialog").close();
$("loginDialog").onclose = () => { $("loginSecret").value = ""; };
let allowHTTPLogin = false;
$("loginForm").onsubmit = async (event) => {
  event.preventDefault();
  if (!window.isSecureContext && !allowHTTPLogin) {
    $("loginHost").textContent = t("Откройте Workspace по HTTPS или на localhost");
    return;
  }
  const target = connection.value.trim();
  const user = $("loginName").value;
  const domain = $("domain").value;
  const bytes = new TextEncoder().encode(user + ":" + $("loginSecret").value);
  const headers = {"X-MDB-Authorization": "Basic " + btoa(Array.from(bytes, x => String.fromCharCode(x)).join(""))};
  headers["X-MDB-TLS"] = String($("loginTLS").checked);
  if (domain) headers["X-MDB-Domain"] = domain;
  authContext = { target, headers };
  $("loginDialog").close();
  $("loginSecret").value = "";
  $("loginButton").textContent = domain || user;
  await connect();
  if (!activeConnection) {
    authContext = undefined;
    $("loginButton").textContent = t("Вход");
  }
};
$("connectionForm").onsubmit = (e) => {
  e.preventDefault();
  connect();
};
// Repaint the current snapshot. Never reconnect, rerun a statement or touch the editor.
$("language").onchange = (event) => {
  language = event.target.value;
  try { localStorage.setItem("mdb.language", language); } catch {}
  const url = new URL(location.href);
  url.searchParams.set("lang", language);
  try { history.replaceState(null, "", url); } catch {}
  localizePage();
  populateExamples();
  updateParamsButton();
  accessHint();
  currentStatus?.();
  if (!$("error").hidden) currentError?.();
  if (offline) $("mode").textContent = t("Демо · снимок");
  if (!authContext) $("loginButton").textContent = t("Вход");
  $("connect").textContent = activeConnection ? t("Переподключить")
    : $("mode").dataset.state === "failed" ? t("Повторить") : t("Подключиться");
  if (response) {
    const table = !$("grid").hidden;
    showResult();
    if (table) tab(false);
  }
};

async function start() {
  clearResults();
  editor(offline ? overviewQuery : examples["Узлы и рёбра"]);
  if (offline) {
    $("mode").textContent = t("Демо · снимок");
    return run();
  }
  busy(true);
  $("connectionForm").hidden = false;
  $("access").hidden = $("paramsButton").hidden = false;
  const url = new URLSearchParams(location.search);
  try {
    const config = await fetch("/config");
    if (!config.ok) throw Error("Не удалось загрузить настройки Workspace");
    const defaults = await config.json();
    forceReadOnly = !!defaults.readOnly;
    allowHTTPLogin = !!defaults.allowHTTPLogin;
    connection.readOnly = !!defaults.fixedConnection;
    const supplied = connection.readOnly ? null : url.get("connection");
    configuredConnection = defaults.connection;
    configuredTLS = defaults.connectionTLS || "";
    connection.value = supplied || configuredConnection;
    loadAccess();
    if (["1", "true"].includes(url.get("readOnly"))) {
      readOnly.checked = true;
      readOnly.onchange();
    }
    busy(false);
    // Links may prefill a target, but cannot initiate an arbitrary connection.
    if (supplied) {
      editConnection();
      return;
    }
    await connect();
  } catch (error) {
    busy(false);
    statusMessage("failed", "Нет связи", "Настройки Workspace недоступны", error.message);
  }
}
start();
