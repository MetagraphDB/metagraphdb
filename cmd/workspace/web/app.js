const query = $("query");
const membersQuery = (id) => `FROM FRAGMENT('${id}') AS f
MATCH MEMBER m IN FRAGMENT f
RETURN f, m
ORDER BY m._id LIMIT 100`;
const overviewQuery = "FROM METAGRAPH AS x\nRETURN x";
let nestingAvailable = false;
const nestingExamples = {
  "Рёбра внутри рёбер":
    "FROM EDGE AS payment\nMATCH [payment] >> [step]\nRETURN payment.name AS paymentName, step.name AS operation, step.latency_ms AS ms LIMIT 50",
  "Узлы по уровням":
    "FROM NODE('node-1:1') AS root\nMATCH (root) >>{1,4} (n) WITH DEPTH AS d\nRETURN n.name AS item, d AS depth ORDER BY depth, item LIMIT 100",
};
const examples = {
  "Вся структура": overviewQuery,
  "Группы узлов": "FROM NODE AS n\nRETURN n.kind, COUNT(*) AS total\nGROUP BY n.kind ORDER BY total DESC",
  "Соседи участников":
    "FROM FRAGMENT('fragment-1:1') AS f\nMATCH MEMBER NODE n IN FRAGMENT f\nOPTIONAL MATCH (n)-->(b)\nRETURN n, COLLECT(DISTINCT b) AS neighbors GROUP BY n LIMIT 50",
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
  (a {kind: '${tr("Сервис")}'})-[e]->(b {kind: '${tr("Хранилище")}'})
}
RETURN f LIMIT 50`;
  },
  get "Сервисы по фрагментам"() {
    return `FROM FRAGMENT AS f
CALL {
  FROM MEMBERS(f) AS m
  WHERE m.kind = '${tr("Сервис")}'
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
} WHERE name = '${tr("Банк")}')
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
const offline = workspace.offline;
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
enableQueryCompletion(query, $("completions"), async (field) => {
  if (!activeConnection || pending) return [];
  const target = activeConnection;
  const res = await sendRequest("/query", target, field ? "SHOW PROPERTIES" : "SHOW TYPES");
  if (!res.ok) {
    if (res.status === 401 && workspace.authenticated) workspace.unauthorized();
    return [];
  }
  const { rows } = await res.json();
  if (target !== activeConnection || workspace.ended()) return [];
  return [...new Set((rows?.rows || []).map((row) => row.values[1].stringValue))];
}, () => nestingAvailable);
query.oninput = () => {
  highlight();
  markChanges();
};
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
    if (!offline || Object.hasOwn(offline, text)) $("examples").add(new Option(tr(name), name));
  }
  if (nestingAvailable && !offline) {
    for (const name of Object.keys(nestingExamples)) menu.add(new Option(tr(name), name));
  }
  const collectionsGroup = document.createElement("optgroup");
  collectionsGroup.label = tr("Коллекции и подзапросы");
  for (const [name, text] of Object.entries(collectionExamples)) {
    if (!offline || Object.hasOwn(offline, text)) collectionsGroup.append(new Option(tr(name), name));
  }
  if (collectionsGroup.childElementCount) $("examples").append(collectionsGroup);
  if (!offline) {
    for (const [label, templates] of [
      [tr("Типы заказов · открыть в редакторе"), typeExamples],
      [tr("Запись · открыть в редакторе"), writeExamples],
    ]) {
      const group = document.createElement("optgroup");
      group.label = label;
      for (const name of Object.keys(templates)) group.append(new Option(tr(name), name));
      $("examples").append(group);
    }
  }
}
populateExamples();
$("examples").onchange = (e) => {
  if (!pending) {
    const template = writeExamples[e.target.value] ?? typeExamples[e.target.value];
    const text = template?.text ?? examples[e.target.value] ?? nestingExamples[e.target.value] ?? collectionExamples[e.target.value];
    if (offline) {
      editor(text);
      run();
    } else workspace.open({ text, parameters: template?.params, example: true, name: e.target.value });
  }
  e.target.selectedIndex = 0;
};
$("run").onclick = () => run();
async function fetchRows(text, parameters = "") {
  if (offline) {
    if (!Object.hasOwn(offline, text))
      throw Error(
        tr(
          "Снимок содержит только сохранённые результаты. Для новых запросов откройте Workspace и подключитесь к серверу.",
        ),
      );
    return offline[text];
  }
  if (!activeConnection) throw Error(tr("Сначала подключитесь к MetagraphDB."));
  return request("/query", activeConnection, queryBody(text, parameters), !!parameters);
}
async function run(fragmentId, override, ro = false) {
  if (pending || !connected()) return;
  const text = fragmentId ? membersQuery(fragmentId) : (override ?? selectedText());
  if (!text.trim() || workspace.ended()) return;
  if (
    !fragmentId &&
    !ro &&
    restricted &&
    !workspace.readOnly() &&
    !confirm(
      workspace.p.environment +
        " · " +
        workspace.identity +
        " · " +
        workspace.p.address +
        tr("\nВыполнить с разрешением записи?\n") +
        text.slice(0, 400),
    )
  )
    return;
  const parameters = fragmentId ? "" : params.value.trim();
  busy(true);
  $("run").classList.add("busy");
  reportWrite();
  $("error").hidden = true;
  currentError = null;
  $("error").textContent = "";
  const start = performance.now();
  try {
    const result = await fetchRows(text, parameters);
    const ms = Math.round(performance.now() - start);
    if (!fragmentId) {
      historyStack = [];
      workspace.record(text, ms);
    }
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
    if (workspace.ended()) return;
    workspace.record(text, tr("ошибка"));
    showOffset(e.message, text);
    currentError = () =>
      ($("error").textContent =
        gatewayMessage(e.message) + (response ? tr(" · Ниже показан предыдущий результат.") : ""));
    currentError();
    $("error").hidden = false;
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
      new Option(tr("Авто"), "auto"),
      new Option("GraphID", "id"),
      new Option(tr("Без подписи"), "none"),
    );
    for (const k of [...keys].sort()) selector.add(new Option(k, "prop:" + k));
    if (labelKeys[kind].startsWith("prop:") && !keys.has(labelKeys[kind].slice(5)))
      selector.add(new Option(labelKeys[kind].slice(5) + tr(" (нет в ответе)"), labelKeys[kind]));
    selector.value = labelKeys[kind];
    selector.parentElement.hidden = !graph[kind + "s"].size;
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
function applyLayout() {
  const mode = $("layoutMode").value;
  positions = overviewLayout(
    graph,
    mode === "hierarchy" || matchMedia("(max-width:740px)").matches,
    response.closed,
    mode,
    response.scope,
    $("fragmentShape").value,
  );
  for (const [id, point] of response.pins || []) {
    const b = positions.get(id);
    if (b) moveBox(b, point.x - b.x, point.y - b.y);
  }
  prepareViewport();
  const owners = graph.scene.owners.size;
  $("fragmentShape").parentElement.hidden = !owners || mode === "flat";
  $("fold").hidden = !owners || response.closed.size === owners;
  const shared = sharedObjects().length;
  $("overlaps").hidden = !shared;
  $("overlaps").textContent = tr("Пересечения · ") + shared;
  $("legend").hidden = !owners;
  $("legend").innerHTML =
    ([...(graph.scene?.boxes?.values() || [])].some((b) => b.contours?.length > 1)
      ? '<span class="shared">∩</span>' + tr("Пересечение") + " "
      : "") +
    (graph.fragments.size || [...graph.all.values()].some((x) => x.fragmentId)
      ? '<span class="own">±</span>' + tr("Состав")
      : tr("<i></i>Узел<b>→</b>Ребро"));
}
function repaint(id) {
  applyLayout();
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
async function openFragment(id, load = false, more = false) {
  if (pending || !connected() || !/^fragment-\d+:\d+$/.test(id)) return;
  const owner = [...graph.nodes.values(), ...graph.edges.values()].find((x) => x.fragmentId === id);
  if (!owner && !graph.fragments.has(id)) return inspectFragment(id);
  if (!load && owner && graph.scene?.owners.has(owner.id)) return toggleOwner(owner.id);
  const source = response;
  busy(true);
  $("error").hidden = true;
  try {
    const previous = more ? source.loaded.get(id).slice(1) : [];
    const result = await fetchRows(membersQuery(id) + (previous.length ? " OFFSET " + previous.length : ""));
    if (source !== response) return;
    const rows = result.rows?.rows || [];
    source.loaded.set(id, [
      { values: [{ fragment: { id, ownerId: owner?.id || graph.fragments.get(id)?.ownerId } }] },
      ...previous,
      ...rows,
    ]);
    (source.more ??= new Map()).set(id, rows.length === 100);
    source.focus = owner?.id || id;
    source.closed.delete(source.focus);
    showResult();
  } catch (e) {
    $("error").textContent = e.message;
    $("error").hidden = false;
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
function showResult(keepTable = false) {
  menus.close();
  $("empty").hidden = true;
  if (!response.mode) response.mode = "containers";
  $("layoutMode").value = response.mode;
  $("jsonView").disabled = false;
  $("export").disabled = false;
  if (!keepTable) $("filterRows").value = "";
  markChanges();
  $("table").disabled = false;
  const rows = response.result.rows?.rows || [];
  reportWrite(response.result.write);
  const sceneRows = response.subset || response.objectRows || rows;
  const full = response.overview && !response.subset;
  graph = full ? completeModel(sceneRows) : model(sceneRows, response.subset ? Infinity : 350);
  if (!full) {
    if (response.loaded.size) {
      // Additional reads extend the scene only. The result table stays unchanged.
      const prefix = sceneRows.slice(0, graph.truncatedAt ?? sceneRows.length);
      const enlarged = model(prefix.concat(...response.loaded.values()), Infinity, prefix.length);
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
      ? tr("Граф по первым ") + graph.truncatedAt + tr(" из ") + sceneRows.length + tr(" строк")
      : tr("Слишком много объектов в первой строке для графа");
  }
  $("timing").textContent =
    (offline ? tr("Снимок · ") : "") +
    tr("Строк: ") +
    rows.length +
    (offline ? "" : "  ·  " + response.ms + tr(" мс"));
  $("graph").disabled = !graph.all.size && !response.ids.length;
  $("graph").title = large
    ? tr("Для просмотра графа сократите результат до 350 объектов с помощью LIMIT")
    : "";
  if (!large)
    $("summary").textContent = graph.all.size
      ? `${tr("Узлы")} ${graph.nodes.size}   ·   ${tr("Рёбра")} ${graph.edges.size}   ·   ${tr("Фрагменты")} ${graph.fragments.size}`
      : "";
  if (response.result.write) {
    if (!response.objectRows && response.ids.length)
      $("summary").textContent = tr("Граф по GraphID из RETURN");
    if (response.objectRows && !large && response.ids.length > 350)
      $("summary").textContent += tr(" · первые 350 GraphID");
    $("timing").textContent = response.result.write.serverPlan
      ? response.ms + tr(" мс")
      : tr("Входных строк: ") + response.result.write.rows + " · " + response.ms + tr(" мс");
  }
  if (response.subset)
    $("summary").textContent = tr("Выбрано ") + sceneRows.length + tr(" из ") + rows.length + tr(" строк");
  $("allRows").hidden = !response.subset;
  if (rows.length === 100 && response.text.endsWith("LIMIT 100"))
    $("summary").textContent += tr(" · Достигнут LIMIT 100");
  applyLayout();
  if (response.loaded.size)
    $("summary").textContent +=
      tr(" · с раскрытиями") +
      ([...response.loaded.values()].some((rows) => rows.length >= 101) ? " · LIMIT 100" : "");
  if (graph.invalidTopology) $("summary").textContent += " · " + tr("Противоречивые данные о рёбрах");
  else if ([...graph.edges.values()].some((e) => e.unknownDirection))
    $("summary").textContent += " · " + tr("Направление ребра неизвестно");
  $("trail").innerHTML =
    historyStack.length < 2
      ? ""
      : historyStack
          .map(
            (s, i) =>
              `<button data-back="${i}" ${i === historyStack.length - 1 ? "disabled" : ""}>${esc(s.overview ? tr("Вся структура") : s.fragmentId || tr("Исходный запрос"))}</button>`,
          )
          .join("›");
  $("trail").scrollLeft = $("trail").scrollWidth;
  if (!keepTable) {
    $("grid").replaceChildren();
    $("grid").scrollTop = $("grid").scrollLeft = 0;
    $("plotRows").hidden = $("clearRows").hidden = true;
  }
  $("jsonResult").replaceChildren();
  if (graph.all.size) {
    tab(true);
    select(response.focus);
    fit();
  } else tab(false);
}
$("trail").onclick = (e) => {
  if (e.target.dataset.back) back(Number(e.target.dataset.back));
};
function resultOptions(isGraph) {
  $("summary").hidden = !isGraph;
  for (const option of $("export").options) {
    if (["SVG", "PNG"].includes(option.value)) option.hidden = !isGraph;
    if (option.value === "GraphML") option.hidden = !graph.all.size;
    if (option.value === "CSV") option.hidden = !response?.result.rows?.columns?.length;
  }
}
function tab(isGraph) {
  resultOptions(isGraph);
  $("stage").hidden = !isGraph;
  $("labels").hidden = !isGraph;
  $("unfold").hidden = !isGraph || !response?.closed.size;
  $("grid").hidden = isGraph;
  $("tableTools").hidden = isGraph || !response?.result.rows?.columns?.length;
  $("jsonResult").hidden = true;
  $("jsonView").classList.remove("active");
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
function select(id) {
  selected = id;
  response.focus = id;
  const x = graph.all.get(id),
    panel = $("details");
  panel.hidden = !x;
  highlightIntersection(x);
  renderCrumbs(x);
  draw();
  if (!x) return;
  const chip = (id) => {
    const f = graph.fragments.get(id);
    const owner = graph.all.get(f.ownerId);
    return `<button data-select="${esc(id)}" class="jump chip" style="--zone:var(--zone-${f.ink})"><span>${f.index + 1}</span>${owner ? short(title(owner), 16) : esc(id)} <small>${owner ? esc(id) : ""}</small></button>`;
  };
  const jump = (id) =>
    graph.fragments.has(id)
      ? chip(id)
      : graph.all.has(id)
        ? `<button class="jump" data-select="${esc(id)}">${short(title(graph.all.get(id)))} <span>→</span></button>`
        : `<p><code>${esc(id)}</code></p>`;
  const open = (id) =>
    `<button data-open="${esc(id)}" class="jump open">${glyph("fragment")} ${esc(id)} <span>↗</span></button>`;
  let html = `<div class="aside-title">${tr(kinds[x.kind])}${x.stub ? tr(" · ссылка") : ""}<button aria-label="${tr("Закрыть")}" id="close">×</button></div>
    <div class="identity"><div class="symbol" style="background:${color(x)}">${glyph(typeOf(x), 23)}</div>
    <div><h2>${esc(title(x))}</h2>${title(x) !== x.id ? "<code>" + esc(x.id) + "</code>" : ""}</div></div>`;
  const box = graph.scene?.boxes.get(id);
  if (box?.fragment && x.kind !== "fragment") {
    html += `<button class="jump open" data-toggle="${esc(id)}">${box.expanded ? tr("Свернуть") : tr("Раскрыть")} ${x.kind === "edge" ? tr("метаребро") : tr("метавершину")} <span>${box.expanded ? "−" : "+"}</span></button>`;
  }
  if (x.kind === "edge") {
    html +=
      "<h3>" +
      tr("Концы ребра") +
      '</h3><div class="direction">' +
      jump(x.fromId) +
      (x.unknownDirection ? " — " : " → ") +
      jump(x.toId) +
      "</div>";
    if (x.unknownDirection) html += tr("Направление ребра неизвестно");
    if (x.exits?.length) html += tr("<h3>Выходит из</h3>") + x.exits.map(chip).join("");
    if (x.enters?.length) html += tr("<h3>Входит в</h3>") + x.enters.map(chip).join("");
  }
  if (x.kind === "fragment") {
    if (x.ownerId) html += tr("<h3>Владелец</h3>") + jump(x.ownerId);
    if (x.depths.size) html += fields({ [tr("Глубина")]: [...x.depths].join(", ") });
    if (x.parents.size) html += tr("<h3>Родительские фрагменты</h3>") + [...x.parents].map(jump).join("");
    const children = [...graph.fragments.values()].filter((f) => f.parents.has(id));
    if (children.length)
      html += tr("<h3>Вложенные фрагменты</h3>") + children.map((f) => jump(f.id)).join("");
    if (x.crossings?.length)
      html += tr("<h3>Внешние связи · ") + x.crossings.length + "</h3>" + x.crossings.map(jump).join("");
    if (x.members.size)
      html += tr("<h3>Участники в ответе · ") + x.members.size + "</h3>" + [...x.members].map(jump).join("");
    if (!graph.complete && !response.loaded.has(id) && response.text !== membersQuery(id))
      html += `<button class="jump open" data-load="${esc(id)}">${tr("Загрузить состав здесь")}</button>`;
    if (response.text !== membersQuery(id))
      html += `<button class="jump" data-inspect="${esc(id)}">${tr("Только состав")} ↗</button>`;
  } else {
    html +=
      tr("<h3>Свойства</h3>") +
      (Object.keys(props(x)).length
        ? fields(props(x))
        : "<p>" + (x.stub ? tr("В ответе есть только ссылка.") : tr("Нет свойств")) + "</p>");
    if (x.fragmentId)
      html +=
        tr("<h3>Собственный фрагмент</h3>") +
        (graph.fragments.has(x.fragmentId) ? chip(x.fragmentId) : open(x.fragmentId));
    if (x.groups.size) {
      html += x.kind === "edge" ? tr("<h3>Само ребро входит в</h3>") : tr("<h3>Входит в состав</h3>");
      html += [...x.groups].map(chip).join("");
    } else if (x.kind === "edge" && graph.complete) {
      html += tr("<p>Само ребро не входит в состав фрагментов.</p>");
    }
    if (x.kind === "node") {
      const adjacent = [...graph.edges.values()].filter((e) => e.fromId === id || e.toId === id);
      if (adjacent.length)
        html += tr("<h3>Рёбра · ") + adjacent.length + "</h3>" + adjacent.map((e) => jump(e.id)).join("");
    }
  }
  panel.innerHTML = html;
  inspectActions(x, panel);
  panel.scrollTop = 0;
}
$("details").onclick = (e) => {
  const button = e.target.closest("button");
  if (!button) return;
  if (button.dataset.open) openFragment(button.dataset.open);
  else if (button.dataset.load) openFragment(button.dataset.load, true);
  else if (button.dataset.inspect) inspectFragment(button.dataset.inspect);
  else if (button.dataset.toggle) toggleOwner(button.dataset.toggle);
  else if (button.dataset.select) focusOn(button.dataset.select);
  else select(null);
};

function cell(v) {
  if (v.list) {
    const items = v.list.values || [];
    return `<details><summary>${tr("Список")} · ${items.length}</summary>${items.map(cell).join(", ")}</details>`;
  }
  const obj = v.node || v.edge || v.fragment || v.path || v.properties;
  if (v.graphIdText && /^((node|edge|fragment)-\d+:\d+)$/.test(v.graphIdText))
    return '<button data-jump="' + esc(v.graphIdText) + '">' + esc(v.graphIdText) + "</button>";
  if (!obj) return esc(scalar(v) ?? "NULL");
  const label = obj.id || (v.path ? tr("Путь · ") + (obj.edgeIds?.length || 0) : tr("Свойства"));
  const data = v.properties ? props(v) : obj.properties ? { ...obj, properties: props(obj) } : obj;
  return `<details><summary>${esc(label)}</summary>${esc(JSON.stringify(data, null, 2))}</details>`;
}
function switchRows(subset) {
  if (pending) return;
  // Selection changes the graph only, preserving the table, exports and original layout.
  if (subset && !response.subset) {
    const { closed, pins, hiddenIds, loaded, more, scope, scopePath, focus, mode } = response;
    response.originalView = { closed, pins, hiddenIds, loaded, more, scope, scopePath, focus, mode };
  }
  if (subset)
    Object.assign(response, {
      closed: new Set(),
      pins: new Map(),
      hiddenIds: new Set(),
      loaded: new Map(),
      more: new Map(),
      scope: null,
      scopePath: null,
      focus: null,
    });
  else Object.assign(response, response.originalView);
  response.subset = subset;
  showResult(true);
}
$("allRows").onclick = () => switchRows(null);
$("plotRows").onclick = () => switchRows([...response.marked]);
$("clearRows").onclick = () => {
  response.marked.clear();
  if (response.subset) {
    switchRows(null);
    tab(false);
  }
  refreshMarks();
};
function refreshMarks() {
  const count = response.marked.size;
  $("plotRows").textContent = tr("Граф по выбранным · ") + count;
  $("plotRows").hidden = $("plotRows").disabled = count === 0;
  $("copyRows").textContent = count ? tr("Копировать выбранные · ") + count : tr("Копировать TSV");
  $("clearRows").hidden = !count;
  const checks = [...$("grid").querySelectorAll("tbody input[type=checkbox]")];
  for (const input of checks) input.checked = response.marked.has(input.rowData);
  const page = $("grid").querySelector("th input");
  if (page) {
    page.checked = !!checks.length && checks.every((c) => c.checked);
    page.indeterminate = !page.checked && checks.some((c) => c.checked);
    page.disabled = !checks.length;
  }
}
function renderTable() {
  const grid = $("grid"),
    { rows = {}, explanation } = response.result;
  const filtered = filteredRows();
  const selectable = (response.selectable ??= (rows.rows || []).some((r) => rowHasGraph(r)));
  $("plotRows").hidden = !selectable;
  $("copyRows").textContent = tr("Копировать TSV");
  response.marked ??= new Set();
  grid.onclick = (e) => {
    const id = e.target.dataset.jump;
    if (!id) return;
    if (graph.all.has(id)) {
      tab(true);
      focusOn(id);
    } else if (!offline)
      workspace.open({
        text: "FROM " + id.split("-")[0].toUpperCase() + "('" + id + "') AS x RETURN x",
        readOnly: true,
        run: true,
      });
  };
  if (response.result.write && !rows.columns?.length) {
    grid.innerHTML = tr("<p>Запись выполнена без RETURN. Для просмотра данных выполните запрос чтения.</p>");
    return;
  }
  if (explanation) {
    grid.replaceChildren();
    for (const [name, plan] of [
      [tr("Логический план"), explanation.logical],
      [tr("Физический план"), explanation.physical],
    ]) {
      const block = document.createElement("details");
      block.open = true;
      block.className = "plan";
      block.innerHTML =
        "<summary>" +
        name +
        "</summary><ol>" +
        (plan || "")
          .split(" <- ")
          .map((op) => "<li>" + esc(op) + "</li>")
          .join("") +
        "</ol>";
      grid.append(block);
    }
    return;
  }
  grid.innerHTML =
    "<table><thead><tr><th>#</th>" +
    (rows.columns || []).map((c) => "<th>" + esc(c) + "</th>").join("") +
    "</tr></thead><tbody></tbody></table>";
  setupColumns(grid);
  if (selectable) {
    const page = document.createElement("input");
    page.type = "checkbox";
    page.setAttribute("aria-label", tr("Выбрать графовые строки страницы"));
    grid.querySelector("th").prepend(page);
    page.onchange = () => {
      for (const input of grid.querySelectorAll("tbody input[type=checkbox]"))
        if (page.checked) response.marked.add(input.rowData);
        else response.marked.delete(input.rowData);
      refreshMarks();
    };
    refreshMarks();
  }
  if (!filtered.length) {
    grid.insertAdjacentHTML("beforeend", tr("<p>Нет строк</p>"));
    return;
  }
  let offset = 0;
  // Keep a bounded number of rows in the DOM even for a complete scan.
  const previous = document.createElement("button");
  const more = document.createElement("button");
  const page = document.createElement("div");
  page.className = "pages";
  previous.textContent = tr("Предыдущие 100");
  previous.onclick = () => {
    offset = Math.max(0, Math.floor((offset - 1) / 100) * 100 - 100);
    more.click();
  };
  more.textContent = tr("Следующие 100");
  const range = document.createElement("span");
  page.append(previous, range, more);
  grid.append(page);
  more.onclick = () => {
    previous.hidden = offset === 0;
    grid.querySelector("tbody").replaceChildren();
    grid.scrollTop = 0;
    const batch = filtered.slice(offset, offset + 100);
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
    range.textContent = offset - batch.length + 1 + "–" + offset + tr(" из ") + filtered.length;
    const body = grid.querySelector("tbody");
    batch.forEach((row, i) =>
      menus.bind(
        null,
        (e) => {
          const cell = e.target.closest("td");
          const index = cell?.cellIndex - 1;
          return [
            index >= 0 && [
              tr("Копировать значение"),
              () => navigator.clipboard.writeText(printable(row.values[index])),
            ],
            [
              tr("Копировать строку с заголовками"),
              () => navigator.clipboard.writeText(delimited("\t", [row])),
            ],
            rowHasGraph(row) && [tr("Показать строку на графе"), () => switchRows([row]), pending],
          ];
        },
        body.rows[i],
      ),
    );
    if (selectable) {
      batch.forEach((row, i) => {
        if (!rowHasGraph(row)) return;
        const input = document.createElement("input");
        input.type = "checkbox";
        input.rowData = row;
        input.setAttribute("aria-label", tr("Выбрать строку ") + (offset - batch.length + i + 1));
        input.onchange = () => {
          if (input.checked) response.marked.add(row);
          else response.marked.delete(row);
          refreshMarks();
        };
        body.rows[i].cells[0].prepend(input);
      });
      refreshMarks();
    }
    more.hidden = offset === filtered.length;
    page.hidden = more.hidden && previous.hidden;
  };
  more.click();
}

// Connection state belongs to this tab. Never mix result rows or fragment
// reads from different databases, even when both use the same GraphIDs.
let activeConnection = "";
const connected = () => !!(offline || activeConnection);
function busy(value) {
  pending = value;
  $("connect").disabled = pending || workspace.ended();
  $("stop").hidden = !pending;
  $("run").hidden = pending;
  $("connect").hidden = pending || connected() || workspace.ended();
  $("loginButton").hidden = pending || connected() || offline;
  workspace.status($("mode").dataset.state, null, pending);
  $("run").disabled = $("examples").disabled = pending || !connected();
}
let currentStatus, currentError;
function statusMessage(state, text, heading, hint) {
  currentStatus = () => statusMessage(state, text, heading, hint);
  $("mode").dataset.state = state;
  $("mode").title = "";
  $("mode").textContent = tr(text);
  $("emptyTitle").textContent = tr(heading);
  $("emptyHint").textContent = gatewayMessage(hint);
}
function clearResults() {
  response = graph = selected = positions = bounds = drag = undefined;
  historyStack = [];
  hits = [];
  overview.hidden = true;
  reportWrite();
  for (const id of [
    "grid",
    "jsonResult",
    "tableTools",
    "executed",
    "stage",
    "error",
    "unfold",
    "labels",
    "details",
  ])
    $(id).hidden = true;
  for (const id of ["jsonResult", "summary", "timing", "trail", "grid", "details", "canvas"])
    $(id).replaceChildren();
  for (const id of ["table", "graph", "jsonView", "export"]) {
    $(id).disabled = true;
    $(id).classList.remove("active");
  }
  $("empty").hidden = false;
}

let controller;
function sendRequest(path, target, text, json = false, signal) {
  if (workspace.ended() || target !== workspace.p.address) throw Error("Сессия завершена");
  return fetch(path, {
    method: "POST",
    headers: {
      ...workspace.headers(),
      "Content-Type": json ? "application/json" : "text/plain;charset=UTF-8",
    },
    body: text,
    signal,
  });
}
async function request(path, target, text, json = false) {
  controller = new AbortController();
  const { signal } = controller;
  let res;
  try {
    res = await sendRequest(path, target, text, json, signal);
  } catch {
    if (signal.aborted)
      throw Error("Ожидание остановлено. Если выполнялась запись, проверьте данные перед повтором.");
    activeConnection = "";
    statusMessage("failed", "Нет связи", "Workspace недоступен", "Проверьте запуск сервиса.");
    throw Error("Нет связи с Workspace. Если выполнялась запись, проверьте данные перед повтором.");
  }
  if (!res.ok) {
    const message = (await res.text()).trim();
    if (res.status === 401) {
      if (workspace.authenticated) workspace.unauthorized();
      activeConnection = "";
      statusMessage("failed", "Требуется вход", "Требуется вход", message);
    } else if (res.status === 502) {
      activeConnection = "";
      statusMessage("failed", "Нет связи", "Проверьте соединение", message);
    }
    throw Error(message);
  }
  let result;
  try {
    result = await res.json();
  } catch {
    throw Error("Ответ прерван. Если выполнялась запись, проверьте данные перед повтором.");
  }
  if (signal.aborted || workspace.ended()) throw Error("Запрос остановлен.");
  const write = res.headers.get("X-MDB-Write");
  if (write) result.write = JSON.parse(write);
  if (path === "/connect") {
    for (const key of ["role", "ready", "position", "epoch"]) {
      const value = res.headers.get("X-MDB-" + key);
      if (value !== null) result[key] = value;
    }
  }
  return result;
}
async function connect() {
  if (pending || workspace.ended()) return;
  if (workspace.p.user && !workspace.authenticated) return workspace.login();
  activeConnection = "";
  busy(true);
  statusMessage("waiting", "Проверка…", "Подключение к MetagraphDB", "Запрашиваем версию сервера");
  try {
    const info = await request("/connect", workspace.p.address);
    activeConnection = workspace.p.address;
    nestingAvailable = supportsNesting(info.queryLanguageVersion);
    populateExamples();
    $("error").hidden = true;
    statusMessage(
      "ok",
      "MDB " + info.queryLanguageVersion,
      "Выполните запрос",
      "Ctrl + Enter запускает выделенный фрагмент или весь текст.",
    );
    $("mode").title = JSON.stringify(info, null, 2);
    $("connect").textContent = tr("Переподключить");
    workspace.status("ok", info, false);
  } catch (error) {
    if (workspace.ended()) return;
    if ($("mode").textContent !== tr("Требуется вход"))
      statusMessage("failed", "Нет связи", "Не удалось подключиться", error.message);
    if (response) {
      currentError = () =>
        ($("error").textContent =
          gatewayMessage(error.message) + tr(" · Ниже показан предыдущий результат."));
      currentError();
      $("error").hidden = false;
    }
    $("connect").textContent = tr("Повторить");
  } finally {
    busy(false);
  }
}
function disconnect(expired) {
  menus.close();
  controller?.abort();
  activeConnection = "";
  clearResults();
  editor("");
  $("loginButton").textContent = tr("Вход");
  currentError = null;
  $("error").textContent = "";
  $("filterRows").value = "";
  $("loginButton").onclick = workspace.login;
  statusMessage(
    "failed",
    "Отключено",
    expired ? "Требуется повторный вход" : "Сессия завершена",
    "Откройте новое подключение.",
  );
  busy(false);
}
function setLanguage(next) {
  language = next;
  localizePage();
  populateExamples();
  updateParamsButton();
  currentStatus?.();
  if (!$("error").hidden) currentError?.();
  if (offline) $("mode").textContent = tr("Снимок");
  $("loginButton").textContent = tr(workspace.authenticated && !workspace.ended() ? "Выйти" : "Вход");
  $("connect").textContent = tr(
    activeConnection ? "Переподключить" : $("mode").dataset.state === "failed" ? "Повторить" : "Подключиться",
  );
  if (!response) return;
  const table = !$("grid").hidden,
    json = !$("jsonResult").hidden;
  const saved = { camera, factor };
  showResult(true);
  if (saved.camera && graph.all.size) {
    camera = saved.camera;
    factor = saved.factor;
    view();
  }
  $("grid").replaceChildren();
  if (table) tab(false);
  if (json) $("jsonView").click();
}
async function start() {
  clearResults();
  setupTools();
  const opt = workspace.options;
  editor(opt.text ?? (offline ? overviewQuery : examples["Узлы и рёбра"]), opt.parameters);
  $("connect").onclick = connect;
  $("loginButton").textContent = workspace.authenticated ? tr("Выйти") : tr("Вход");
  $("loginButton").onclick = workspace.authenticated ? workspace.logout : workspace.login;
  $("stop").onclick = () => controller?.abort();
  workspace.ready({
    disconnect,
    connect,
    hasParameters: () => !!params.value.trim(),
    visible: () => {
      if (graph && !$("stage").hidden && bounds?.w <= 38) fit();
    },
    text: () => query.value,
    setTheme,
    setLanguage,
    abort: () => controller?.abort(),
  });
  if (workspace.ended()) return;
  if (offline) {
    $("mode").textContent = tr("Снимок");
    $("loginButton").hidden = $("connect").hidden = true;
    return run();
  }
  $("paramsButton").hidden = false;
  if (opt.manual) {
    $("connect").textContent = tr("Подключиться");
    statusMessage("idle", "Отключено", "Проверьте адрес сервера", workspace.p.address);
    busy(false);
    return;
  }
  await connect();
  if (activeConnection && opt.run) run(undefined, opt.text, true);
}
start();
