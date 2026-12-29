// Editing and result actions live inside the originating query tab.
function selectedText() {
  return query.value.slice(query.selectionStart, query.selectionEnd) || query.value;
}
function statementAt(text, cursor) {
  let start = 0,
    depth = 0;
  for (const match of text.matchAll(/\/\/[^\n]*|'(?:\\.|[^'\\])*'?|[{};]/g)) {
    if (match[0] === "{") depth++;
    if (match[0] === "}") depth--;
    if (match[0] === ";" && !depth) {
      if (cursor <= match.index) return text.slice(start, match.index);
      start = match.index + 1;
    }
  }
  return text.slice(start);
}
function markChanges() {
  const button = $("executed");
  button.hidden = !response;
  if (!response) return;
  const changed = response.text !== query.value || params.value.trim() !== response.parameters;
  button.hidden = !changed;
  button.textContent = tr("Запрос изменён · открыть выполненный");
  button.classList.toggle("changed", changed);
}
function showOffset(message, text) {
  const match = /позиция (\d+)/i.exec(message);
  if (!match || !query.value.includes(text)) return;
  const offset = Number(match[1]) - 1;
  const prefix = new TextDecoder().decode(new TextEncoder().encode(text).slice(0, offset));
  const pos = query.value.indexOf(text) + prefix.length;
  query.focus();
  query.setSelectionRange(pos, pos + 1);
  query.scrollTop = Math.max(0, (query.value.slice(0, pos).split("\n").length - 2) * 23);
}
function action(parent, label, fn) {
  const b = document.createElement("button");
  b.textContent = label;
  b.className = "jump";
  b.onclick = (e) => {
    e.stopPropagation();
    fn(b);
  };
  parent.append(b);
  return b;
}
function objectActions(x) {
  const entries = [];
  const add = (label, run) => entries.push([label, run]);
  add(tr("Копировать GraphID"), async () => {
    try {
      await navigator.clipboard.writeText(x.id);
    } catch {
      prompt("GraphID", x.id);
    }
  });
  const box = positions.get(x.id);
  const scope = x.kind === "fragment" ? ownerKey(x) : x.id;
  if (box?.fragment)
    add(box.expanded ? tr("Свернуть фрагмент") : tr("Раскрыть фрагмент"), () => toggleOwner(x.id));
  if (graph.scene.owners.has(scope) && response.scope !== scope)
    add(tr("Изолировать фрагмент"), () => isolate(scope));
  if (box) {
    const pins = (response.pins ??= new Map());
    add(pins.has(x.id) ? tr("Открепить") : tr("Закрепить положение"), () => {
      if (pins.has(x.id)) pins.delete(x.id);
      else pins.set(x.id, { x: box.x, y: box.y });
      select(x.id);
    });
  }
  if (!box?.expanded && x.kind !== "fragment")
    add(tr("Скрыть до сброса"), () => {
      (response.hiddenIds ??= new Set()).add(x.id);
      for (const e of graph.edges.values())
        if (e.fromId === x.id || e.toId === x.id) response.hiddenIds.add(e.id);
      graph.scene.mapDirty = true;
      select(null);
    });
  if (offline || x.kind === "fragment") return entries;
  if (x.kind === "node") {
    const from = "FROM NODE('" + x.id + "') AS a\n";
    for (const [name, match] of [
      [tr("Исходящие"), "(a)-[e]->(b)"],
      [tr("Входящие"), "(a)<-[e]-(b)"],
    ])
      add(name, () =>
        workspace.open({
          text: from + "MATCH " + match + "\nRETURN a, e, b LIMIT 100",
          run: true,
          readOnly: true,
        }),
      );
    add(tr("Соседи на N шагов"), () => {
      const n = prompt(tr("Глубина обхода, от 1 до 9"), "2");
      if (n && /^[1-9]$/.test(n))
        workspace.open({
          text: from + "MATCH p = ACYCLIC (a)--{1," + n + "}(b)\nRETURN a, p, b LIMIT 100",
          run: true,
          readOnly: true,
        });
    });
    add(tr("Кратчайший путь"), () => {
      const id = prompt(tr("GraphID конечной вершины"));
      if (id && /^node-\d+:\d+$/.test(id))
        workspace.open({
          text:
            from + "MATCH p = SHORTEST PATH (a)-->(b)\nWHERE b._id = '" + id + "'\nRETURN a, p, b LIMIT 10",
          readOnly: true,
        });
    });
    add(tr("Создать ребро…"), () => {
      const id = prompt(tr("GraphID конечной вершины"));
      if (id && /^node-\d+:\d+$/.test(id))
        workspace.open({
          text:
            "WRITE {\n  LET a = NODE('" +
            x.id +
            "');\n  LET b = NODE('" +
            id +
            "');\n  CREATE EDGE FROM a TO b AS e;\n  RETURN e\n}",
        });
    });
  }
  const ref = x.kind.toUpperCase() + "('" + x.id + "')";
  add(tr("Изменить свойство…"), () => {
    const field = prompt(tr("Свойство"), Object.keys(props(x))[0] || "name");
    if (!field || !/^[a-z_]\w*$/i.test(field)) return;
    const value = prompt(tr("Строковое значение"), props(x)[field] ?? "");
    if (value != null)
      workspace.open({
        text: "WRITE {\n  LET x = " + ref + ";\n  UPDATE x SET " + field + " = $value;\n  RETURN x\n}",
        parameters: JSON.stringify({ value: { stringValue: value } }, null, 2),
      });
  });
  add(tr("Добавить во фрагмент…"), () => {
    const id = prompt(tr("GraphID фрагмента"));
    if (id && /^fragment-\d+:\d+$/.test(id))
      workspace.open({
        text: "WRITE {\n  LET x = " + ref + ";\n  LET f = FRAGMENT('" + id + "');\n  ADD x TO f;\n}",
      });
  });
  return entries;
}
function inspectActions(x, panel) {
  const trigger = document.createElement("button");
  trigger.textContent = "⋯";
  trigger.title = tr("Действия с объектом");
  trigger.setAttribute("aria-label", trigger.title);
  panel.querySelector(".aside-title").insertBefore(trigger, $("close"));
  menus.bind(trigger, () => objectActions(x));
  const raw = document.createElement("details");
  raw.innerHTML =
    "<summary>JSON</summary><pre>" +
    esc(JSON.stringify(x, (_, v) => (v instanceof Set ? [...v] : v), 2)) +
    "</pre>";
  panel.append(raw);
  if (x.kind === "fragment") {
    if (response.more?.get(x.id))
      action(panel, tr("Загрузить ещё 100"), () => openFragment(x.id, true, true));
    for (const other of graph.fragments.values()) {
      if (other === x) continue;
      const [small, large] = x.members.size < other.members.size ? [x, other] : [other, x];
      const intersection = [...small.members].filter((id) => large.members.has(id));
      if (!intersection.length) continue;
      action(panel, "∩ " + other.id + " · " + intersection.length, () => {
        showIntersection([x, other], intersection);
      });
    }
    return;
  }
  if (x.groups.size > 1) {
    const fs = [...x.groups].map((id) => graph.fragments.get(id));
    action(panel, tr("∩ Общая область"), () =>
      showIntersection(
        fs,
        [...fs[0].members].filter((id) => fs.every((f) => f.members.has(id))),
      ),
    );
  }
}
function inspectList(name) {
  const panel = $("details");
  panel.hidden = false;
  panel.replaceChildren();
  const heading = document.createElement("div");
  heading.className = "aside-title";
  heading.textContent = name;
  action(heading, "×", () => select(null));
  panel.append(heading);
  panel.scrollTop = 0;
  return panel;
}
function showIntersection(fs, ids) {
  const panel = inspectList(graph.complete ? tr("Состав") : tr("Состав в ответе"));
  const names = fs.map((f) => title(graph.all.get(f.ownerId) || f));
  const sets = [
    [" ∩ ", ids],
    [" ∪ ", [...new Set(fs.flatMap((f) => [...f.members]))]],
  ];
  if (fs.length === 2) sets.push([" − ", [...fs[0].members].filter((id) => !fs[1].members.has(id))]);
  for (const [op, items] of sets) {
    const section = document.createElement("details");
    section.open = op === " ∩ ";
    section.innerHTML = "<summary>" + esc(names.join(op)) + " · " + items.length + "</summary>";
    panel.append(section);
    pagedActions(section, items, (id) =>
      action(section, graph.all.has(id) ? title(graph.all.get(id)) : id, () => focusOn(id)),
    );
  }
}
function ownerKey(f) {
  return graph.all.has(f.ownerId) ? f.ownerId : f.id;
}
function highlightIntersection(x) {
  const ids = new Set();
  graph.scene.highlight = ids;
  if (!x || x.groups.size < 2) return;
  const groups = [...x.groups].map((id) => graph.fragments.get(id));
  for (const f of groups) ids.add(ownerKey(f));
  for (const id of groups[0].members) if (groups.every((f) => f.members.has(id))) ids.add(id);
}
function isolate(id) {
  if (!id && !response.scope) return;
  if (id) {
    const ancestors = response.scopePath || [];
    if (ancestors.includes(id)) response.scopePath = ancestors.slice(0, ancestors.indexOf(id));
    else {
      const path = [];
      for (let p = graph.scene.parent.get(id); p; p = graph.scene.parent.get(p)) path.unshift(p);
      response.scopePath = ancestors.concat(path);
    }
    response.closed.delete(id);
    response.scope = id;
  } else response.scope = response.scopePath = null;
  repaint(id);
}
function renderCrumbs(x) {
  const nav = $("crumbs");
  nav.replaceChildren();
  if (!x && !response.scope) return;
  const path = [];
  let id = x?.kind === "fragment" ? ownerKey(x) : x?.id;
  while (id) {
    if (graph.scene.owners.has(id)) path.unshift(id);
    id = graph.scene.parent.get(id);
  }
  if (response.scope && !path.includes(response.scope)) path.unshift(response.scope);
  if (response.scope) path.unshift(...(response.scopePath || []));
  if (!path.length) return;
  action(nav, tr("Весь граф"), () => (response.scope ? isolate(null) : fit()));
  for (const key of path) {
    nav.append("›");
    const button = action(nav, title(graph.all.get(key)), () => isolate(key));
    button.title = tr("Изолировать ") + title(graph.all.get(key));
    if (key === response.scope) button.setAttribute("aria-current", "true");
  }
  nav.scrollLeft = nav.scrollWidth;
}
function focusOn(id) {
  const x = graph.all.get(id);
  if (!x) return;
  const key = x.kind === "fragment" ? ownerKey(x) : id;
  const owners = [...x.groups].map((f) => ownerKey(graph.fragments.get(f)));
  if (response.scope && !graph.scene.anchor.has(key)) {
    response.scope = response.scopePath = null;
    applyLayout();
  }
  let changed = revealParents(graph, response.closed, id);
  if (owners.length > 1) {
    for (const owner of owners) {
      if (response.closed.delete(owner)) changed = true;
      if (revealParents(graph, response.closed, owner)) changed = true;
    }
  }
  if (changed) applyLayout();
  $("unfold").hidden = !response.closed.size;
  select(id);
  if (!bounds) fit();
  const b = positions.get(key);
  const points = b
    ? [b]
    : x.kind === "edge"
      ? [x.fromId, x.toId].map((k) => positions.get(graph.scene.anchor.get(k))).filter(Boolean)
      : [];
  if (!points.length || !svg.clientWidth) return;
  const area = points.slice();
  if (b && owners.length > 1) {
    for (const member of graph.scene.highlight) {
      if (!owners.includes(member) && positions.has(member)) area.push(positions.get(member));
    }
  }
  let l = Infinity,
    r = -Infinity,
    t = Infinity,
    bottom = -Infinity;
  for (const p of area) {
    l = Math.min(l, p.x - p.w / 2);
    r = Math.max(r, p.x + p.w / 2);
    t = Math.min(t, p.y - p.h / 2);
    bottom = Math.max(bottom, p.y + p.h / 2);
  }
  const scale = Math.min(
    1,
    (svg.clientWidth - 60) / (r - l + 100),
    (svg.clientHeight - 124) / (bottom - t + 80),
  );
  const center = { x: (l + r) / 2, y: (t + bottom) / 2 };
  // Very distant peers must not shrink the selected node back to a dot.
  camera = b && !b.expanded && scale < 0.65 ? { x: b.x, y: b.y } : center;
  factor = Math.max(1, Math.max(b && !b.expanded ? 0.65 : 0.04, scale) / baseScale());
  view();
}

function pagedActions(panel, items, make) {
  let next = 0;
  function append(button) {
    button?.remove();
    const end = Math.min(next + 80, items.length);
    while (next < end) make(items[next++]);
    if (next < items.length) action(panel, tr("Ещё · осталось ") + (items.length - next), append);
  }
  append();
}
function sharedObjects() {
  const matches = [];
  for (const x of graph.all.values()) {
    if (response.scope && !graph.scene.anchor.has(x.id)) continue;
    if (x.groups.size > 1 || positions.get(x.id)?.contours?.length > 1) matches.push(x);
  }
  return matches;
}
function showShared() {
  const panel = inspectList(tr("Пересечения"));
  const matches = sharedObjects();
  pagedActions(panel, matches, (x) => {
    const group =
      x.groups.size > 1
        ? [...x.groups].map((id) => graph.fragments.get(id))
        : positions.get(x.id).contours.map((b) => b.fragment);
    const names = group.map((f) => title(graph.all.get(f.ownerId) || f));
    action(panel, title(x) + " · " + names.join(" ∩ ") + " · " + x.id, () => focusOn(x.id));
  });
}

const printable = (v) => {
  const data = displayValue(v);
  return data === null ? "NULL" : typeof data === "object" ? JSON.stringify(data) : String(data);
};
function compareDecimals(a, b) {
  const split = (s) => {
    const [integer, fraction = ""] = s.replace(/^[+-]/, "").split(".");
    const whole = integer.replace(/^0+/, "");
    const part = fraction.replace(/0+$/, "");
    return { whole, part, negative: s.startsWith("-") && !!(whole || part) };
  };
  const x = split(a), y = split(b);
  if (x.negative !== y.negative) return x.negative ? -1 : 1;
  const order = x.whole.length - y.whole.length ||
    compareNumbers(x.whole, y.whole) || compareNumbers(x.part, y.part);
  return x.negative ? -order : order;
}

function compareNumbers(a, b) {
  return a < b ? -1 : a > b ? 1 : 0;
}

const textOrder = new Intl.Collator("ru", { numeric: true });
function compareCells(a, b, dir) {
  const x = Object.keys(a)[0] || "null", y = Object.keys(b)[0] || "null";
  if (x === "null" || y === "null") return Number(x === "null") - Number(y === "null");
  if (x !== y) return dir * compareNumbers(x, y);
  switch (x) {
    case "integer":
    case "graphId":
      return dir * compareNumbers(BigInt(a[x]), BigInt(b[y]));
    case "decimalValue":
      return dir * compareDecimals(a[x], b[y]);
    case "floatValue":
      return dir * compareNumbers(a[x], b[y]);
    default:
      return dir * textOrder.compare(printable(a), printable(b));
  }
}

function sortedRows(items) {
  if (!response.sort) return items;
  const { i, dir } = response.sort;
  // Stable sorting retains source order for equal values in both directions.
  return items.slice().sort((a, b) => compareCells(a.values[i], b.values[i], dir));
}

function filteredRows() {
  const q = $("filterRows").value.toLowerCase();
  const rows = response.result.rows?.rows || [];
  const items = q
    ? rows.filter((row) => row.values.some((v) => printable(v).toLowerCase().includes(q)))
    : rows;
  return sortedRows(items);
}
function setupColumns(grid) {
  [...grid.querySelectorAll("th")].slice(1).forEach((th, i) => {
    th.title = tr("Сортировка по столбцу");
    if (response.sort?.i === i) th.textContent += response.sort.dir > 0 ? " ↑" : " ↓";
    th.onclick = () => {
      const dir = response.sort?.i === i ? response.sort.dir : 0;
      response.sort = dir === -1 ? null : { i, dir: dir === 1 ? -1 : 1 };
      renderTable();
    };
  });
}
function delimited(delimiter, rows = filteredRows()) {
  const field = (s) => {
    // Prevent pasted or exported strings from becoming spreadsheet formulas.
    if (/^[\s]*[=+@-]/.test(s) && !/^-?\d+(\.\d+)?$/.test(s)) s = "'" + s;
    return delimiter === "\t" ? s.replace(/[\t\r\n]/g, " ") : '"' + s.replaceAll('"', '""') + '"';
  };
  return [response.result.rows?.columns || [], ...rows.map((r) => r.values.map(printable))]
    .map((row) => row.map(field).join(delimiter))
    .join("\r\n");
}
function graphXML() {
  if (graph.invalidTopology) throw new Error(tr("Противоречивые данные о рёбрах"));
  const unknown = [...graph.edges.values()].filter((e) => e.unknownDirection).length;
  if (unknown)
    throw new Error(tr("GraphML недоступен. Рёбер без направления: ") + unknown +
      tr(". Добавьте объекты рёбер в результат запроса."));
  return (
    '<?xml version="1.0" encoding="UTF-8"?><graphml xmlns="http://graphml.graphdrawing.org/xmlns"><graph edgedefault="directed">' +
    [...graph.nodes.keys()].map((id) => '<node id="' + esc(id) + '"/>').join("") +
    [...graph.edges.values()]
      .map(
        (e) => '<edge id="' + esc(e.id) + '" source="' + esc(e.fromId) + '" target="' + esc(e.toId) + '"/>',
      )
      .join("") +
    "</graph></graphml>"
  );
}
async function exportResult(type) {
  $("export").selectedIndex = 0;
  if (!response || !type) return;
  const save = workspace.download;
  if (type === "CSV") return save("result.csv", "\ufeff" + delimited(","), "text/csv");
  if (type === "JSON")
    return save("result.json", JSON.stringify(response.result, null, 2), "application/json");
  if (type === "GraphML") {
    let xml;
    try {
      xml = graphXML();
    } catch (error) {
      return alert(error.message);
    }
    return save("graph.graphml", xml, "application/graphml+xml");
  }
  if (!graph.all.size || $("stage").hidden) return alert(tr("Сначала откройте граф."));
  const clone = svg.cloneNode(true);
  if (!overview.hidden) {
    const image = document.createElementNS(svg.namespaceURI, "image");
    image.setAttribute("href", overview.toDataURL());
    for (const key of ["x", "y", "width", "height"]) image.setAttribute(key, svg.viewBox.baseVal[key]);
    clone.prepend(image);
  }
  clone.setAttribute("width", svg.clientWidth);
  clone.setAttribute("height", svg.clientHeight);
  const styles = document.createElementNS(svg.namespaceURI, "style");
  styles.textContent = `text{font-family:Arial;text-anchor:middle;fill:${paint.ink}}.caption,.owner-name{font-size:var(--node-font,19px);font-weight:600}.link{font-size:16px}#intersection-hatch path{stroke:${paint.accent}}`;
  if (workspace.theme) {
    const backdrop = document.createElementNS(svg.namespaceURI, "rect");
    const rect = svg.viewBox.baseVal;
    for (const key of ["x", "y", "width", "height"]) backdrop.setAttribute(key, rect[key]);
    backdrop.setAttribute("fill", paint.canvas);
    clone.prepend(backdrop);
  }
  clone.prepend(styles);
  const data = new XMLSerializer().serializeToString(clone);
  if (type === "SVG") return save("graph.svg", data, "image/svg+xml");
  const image = new Image();
  image.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(data);
  await image.decode();
  const canvas = document.createElement("canvas");
  canvas.width = image.width * 2;
  canvas.height = image.height * 2;
  const ctx = canvas.getContext("2d");
  ctx.fillStyle = paint.canvas;
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
  canvas.toBlob((blob) => save("graph.png", blob, "image/png"));
}
function setupTools() {
  setTheme(workspace.theme);
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") document.body.classList.remove("maximized");
    workspace.shortcut(e);
  });
  $("jsonView").onclick = () => {
    $("grid").hidden =
      $("stage").hidden =
      $("labels").hidden =
      $("tableTools").hidden =
      $("unfold").hidden =
        true;
    for (const id of ["graph", "table", "jsonView"]) $(id).classList.toggle("active", id === "jsonView");
    resultOptions(false);
    $("jsonResult").textContent = JSON.stringify(response.result, null, 2);
    $("jsonResult").hidden = false;
  };
  $("filterRows").oninput = renderTable;
  $("copyRows").onclick = () =>
    navigator.clipboard.writeText(
      delimited("\t", response.marked.size ? sortedRows(response.result.rows.rows.filter((row) => response.marked.has(row))) : filteredRows()),
    );
  menus.bind(
    null,
    (e) => {
      $("labels").open = false;
      const id = e.target.closest("[data-id]")?.dataset.id || overviewHit(e)?.id;
      const x = graph.all.get(id);
      if (x) return [[tr("Свойства"), () => select(id)], ...objectActions(x)];
      return [
        [tr("Вписать граф"), () => $("fit").click()],
        [tr("Найти в графе…"), () => $("graphFind").click()],
        !$("overlaps").hidden && [tr("Пересечения"), showShared],
        !$("fold").hidden && [tr("Свернуть всё"), () => $("fold").click()],
        !$("unfold").hidden && [tr("Раскрыть всё"), () => $("unfold").click()],
        [tr("Сбросить расположение"), () => $("resetLayout").click()],
      ];
    },
    svg,
  );
  $("export").onchange = (e) => exportResult(e.target.value);
  $("maximize").onclick = () => {
    document.body.classList.toggle("maximized");
    workspace.full();
  };
  $("overlaps").onclick = showShared;
  $("fold").onclick = () => {
    if (!pending) {
      response.closed = new Set(graph.scene.owners.keys());
      repaint(null);
    }
  };
  $("fragmentShape").onchange = () => {
    const focused = selected && factor > 1;
    response.pins?.clear();
    repaint(selected);
    if (focused) focusOn(selected);
  };
  $("layoutMode").onchange = () => {
    response.mode = $("layoutMode").value;
    response.scope = response.scopePath = null;
    response.closed.clear();
    response.pins?.clear();
    repaint(selected);
  };
  $("resetLayout").onclick = () => {
    response.pins?.clear();
    response.hiddenIds?.clear();
    response.scope = response.scopePath = null;
    repaint(selected);
  };
  $("graphFind").onclick = () => {
    const panel = inspectList(tr("Найти в графе"));
    const input = document.createElement("input"),
      list = document.createElement("div");
    input.placeholder = tr("GraphID или подпись");
    panel.append(input, list);
    input.oninput = () => {
      list.replaceChildren();
      const q = input.value.toLowerCase();
      const items = [...graph.all.values()].filter(
        (x) => !q || x.id.toLowerCase().includes(q) || title(x).toLowerCase().includes(q),
      );
      pagedActions(list, items, (x) => action(list, title(x) + " · " + x.id, () => focusOn(x.id)));
    };
    input.oninput();
    input.focus();
  };
  menus.bind(
    $("runMore"),
    () => {
      const disabled = pending || !connected();
      return [
        [
          tr("Выполнить команду под курсором"),
          () => run(null, statementAt(query.value, query.selectionStart)),
          disabled,
        ],
        [tr("Explain · план запроса"), () => run(null, "EXPLAIN " + selectedText()), disabled],
        [tr("Profile · выполнить с профилированием"), () => run(null, "PROFILE " + selectedText()), disabled],
        [tr("Форматировать"), formatQuery],
        [tr("Найти и заменить…"), findText],
        [
          tr("Сохранить текст до перезагрузки"),
          () => {
            if (!workspace.save(query.value))
              alert(tr("Не сохраняем пустой запрос или команду с учётными данными."));
          },
          workspace.ended(),
        ],
        response && [tr("Открыть выполненный запрос"), () => $("executed").click()],
      ];
    },
    $("run"),
  );
  $("executed").onclick = () =>
    workspace.open({ text: response.text, parameters: response.parameters, readOnly: true });
  params.addEventListener("input", markChanges);
  function findText() {
    const search = prompt(tr("Найти"), query.value.slice(query.selectionStart, query.selectionEnd));
    if (!search) return;
    const i = query.value.indexOf(search);
    if (i < 0) return alert(tr("Совпадений нет"));
    query.focus();
    query.setSelectionRange(i, i + search.length);
    const value = prompt(tr("Заменить все совпадения? Отмена оставит первое выделенным."), search);
    if (value != null) {
      query.value = query.value.replaceAll(search, () => value);
      query.oninput();
    }
  }
  function formatQuery() {
    // Keep identifiers and quoted text byte-for-byte, including RBAC names.
    query.value = query.value.replace(
      /\/\/[^\n]*|'(?:\\.|[^'\\])*'?|[ \t]+(?=(?:MATCH|WHERE|RETURN|GROUP BY|ORDER BY|LIMIT|OFFSET)\b)/gi,
      (match) => (/^[ \t]/.test(match) ? "\n" : match),
    );
    query.oninput();
  }
  query.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.code === "Slash") {
      e.preventDefault();
      const start = query.value.lastIndexOf("\n", query.selectionStart - 1) + 1;
      const end = query.value.indexOf("\n", query.selectionEnd);
      const lines = query.value.slice(start, end < 0 ? undefined : end).split("\n");
      const uncomment = lines.every((line) => line.startsWith("//"));
      query.setRangeText(
        lines.map((line) => (uncomment ? line.replace(/^\/\/ ?/, "") : "// " + line)).join("\n"),
        start,
        end < 0 ? query.value.length : end,
        "select",
      );
      query.oninput();
    }
  });
}
if (typeof module !== "undefined") module.exports = { statementAt };

function updateMinimap() {
  const map = $("minimap");
  if (!positions || !response || !bounds || !svg.clientWidth) return;
  const visible = positions.size > 18 || factor > 1.5;
  map.toggleAttribute("hidden", !visible);
  if (!visible) return;
  if (graph.scene.mapDirty || !map.lastElementChild) {
    graph.scene.mapDirty = false;
    const box = sceneBounds();
    map.setAttribute("viewBox", [box.x, box.y, box.width, box.height].join(" "));
    // At most one mark per map pixel. A single path keeps the DOM bounded.
    const unit = Math.max(box.width / 130, box.height / 90);
    const used = new Set();
    let d = "",
      outlines = "";
    const items = graph.scene.root.children.length > 100 ? graph.scene.root.children : positions.values();
    for (const b of items) {
      if (response.hiddenIds?.has(b.id)) continue;
      const key = Math.round(b.x / unit) + "," + Math.round(b.y / unit);
      if (used.has(key)) continue;
      used.add(key);
      const w = Math.max(b.w, unit * 1.5),
        h = Math.max(b.h, unit * 1.5);
      const arc = "a" + w / 2 + " " + w / 2 + " 0 1 0 ";
      const mark = b.round
        ? "M" + (b.x - w / 2) + " " + b.y + arc + w + " 0" + arc + -w + " 0Z"
        : "M" + (b.x - w / 2) + " " + (b.y - h / 2) + "h" + w + "v" + h + "h-" + w + "Z";
      if (b.expanded && w > unit * 15) outlines += mark;
      else d += mark;
    }
    map.innerHTML =
      (outlines
        ? '<path fill="none" stroke="#8e9cbd" stroke-width="' + unit * 0.55 + '" d="' + outlines + '"/>'
        : "") +
      '<path fill="#92a4ca" opacity=".65" d="' +
      d +
      '"/>' +
      '<rect fill="#2758dc15" stroke="#2758dc" stroke-width="2" vector-effect="non-scaling-stroke"/>';
    map.onpointerdown = (e) => {
      const point = new DOMPoint(e.clientX, e.clientY).matrixTransform(map.getScreenCTM().inverse());
      camera = { x: point.x, y: point.y };
      view();
    };
  }
  const rect = svg.viewBox.baseVal;
  const min = 4 / map.getScreenCTM().a;
  for (const [axis, size] of [
    ["x", "width"],
    ["y", "height"],
  ]) {
    const span = Math.max(rect[size], min);
    map.lastElementChild.setAttribute(axis, rect[axis] - (span - rect[size]) / 2);
    map.lastElementChild.setAttribute(size, span);
  }
}
