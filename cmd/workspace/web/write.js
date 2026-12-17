// Templates only populate the editor. Mutations always need an explicit run.
const writeExamples = {
  "Создать узел": {
    get text() {
      return `WRITE {
  CREATE NODE AS a;
  RETURN a;
}`;
    },
  },
  "Создать маршрут": {
    get text() {
      return `WRITE {
  CREATE NODE AS a SET a.name = '${t("Москва")}';
  CREATE NODE AS b SET b.name = '${t("Казань")}';
  CREATE EDGE FROM a TO b AS e SET
    e.name = '${t("Маршрут")}', e.distance = 820, e.duration = duration('12h');
  RETURN a, e, b
}`;
    },
  },
  "Создать пакет узлов": {
    get text() {
      return `WRITE FOR r IN $rows {
  CREATE NODE AS n SET n.name = r.city, n.active = true;
  RETURN n, n.name AS city
}`;
    },
    get params() {
      return `{
  "rows": {"rowBatch": {
    "columns": [{"name":"city","type":"QUERY_INPUT_TYPE_STRING"}],
    "rows": [
      {"values":[{"stringValue":"${t("Самара")}"}]},
      {"values":[{"stringValue":"${t("Уфа")}"}]}
    ]
  }}
}`;
    },
  },
  "Обновить атрибут": {
    get text() {
      return `WRITE {
  LET n = NODE($id);
  UPDATE n SET n.name = $name;
  RETURN n, n.name AS name
}`;
    },
    get params() {
      return `{
  "id": {"graphId":"node-1:1"},
  "name": {"stringValue":"${t("Новое имя")}"}
}`;
    },
  },
  "Создать фрагмент": {
    get text() {
      return `WRITE {
  CREATE NODE AS ownerNode;
  CREATE FRAGMENT FOR ownerNode WITH MEMBERS $members AS f;
  RETURN ownerNode, f
}`;
    },
    get params() {
      return `{
  "members": {"graphIds":{"ids":["node-1:1","node-2:1"]}}
}`;
    },
  },
};

const readOnly = $("readOnly");
let forceReadOnly = false;
function accessKey() {
  return (
    "mdb.readOnly." +
    $("connection")
      .value.trim()
      .replace(/^grpc:\/\//, "")
      .toLowerCase()
  );
}
function loadAccess() {
  let saved = false;
  try {
    saved = sessionStorage.getItem(accessKey()) === "true";
  } catch {}
  readOnly.checked = forceReadOnly || saved;
  readOnly.disabled = forceReadOnly;
  accessHint();
}
function accessHint() {
  $("access").title = forceReadOnly
    ? t("Запись запрещена при запуске Workspace")
    : t("Действует для этого адреса в текущей вкладке");
}
readOnly.onchange = () => {
  try {
    sessionStorage.setItem(accessKey(), String(readOnly.checked));
  } catch {}
};
const params = $("parameters");
function paramsVisible(visible) {
  $("paramsPanel").hidden = !visible;
  $("paramsButton").setAttribute("aria-expanded", String(visible));
}
function updateParamsButton() {
  $("paramsButton").textContent = params.value.trim() ? t("Параметры •") : t("Параметры");
}
function setParams(value = "") {
  params.value = value;
  paramsVisible(!!value);
  updateParamsButton();
}
params.oninput = updateParamsButton;
$("paramsButton").onclick = () => paramsVisible($("paramsPanel").hidden);

// Send the original JSON to protojson, without rounding int64s in JS.
function queryBody(text, parameters) {
  if (!parameters) return text;
  try {
    const input = JSON.parse(parameters);
    if (!input || typeof input !== "object" || Array.isArray(input)) throw Error(t("Ожидается объект JSON."));
  } catch (err) {
    paramsVisible(true);
    throw Error(t("Проверьте параметры. ") + err.message);
  }
  return '{"text":' + JSON.stringify(text) + ',"typedParameters":' + parameters + "}";
}

const operationNames = {
  CreateNode: "Создание узлов",
  CreateEdge: "Создание рёбер",
  CreateFragment: "Создание фрагментов",
  SetAttribute: "Установка атрибутов",
  RemoveAttribute: "Снятие атрибутов",
  AddMembership: "Добавление в состав",
  RemoveMembership: "Исключение из состава",
  AddType: "Назначение типов",
  RemoveType: "Снятие типов",
  CheckType: "Проверка типов",
  DeleteEntity: "Удаление объектов",
  MatchTargets: "Выбор целей записи",
  MergeNode: "Поиск или создание узлов",
  MergeEdge: "Поиск или создание рёбер",
  RewireEdge: "Изменение концов рёбер",
  CopyEntity: "Копирование объектов",
};
function reportWrite(write) {
  const report = $("writeReport");
  report.hidden = !write;
  report.replaceChildren();
  if (!write) return;
  const title = document.createElement("strong");
  if (write.serverPlan) {
    title.textContent = t("✓ Запрос записи выполнен");
    report.append(title);
    return;
  }
  title.textContent = write.rows ? t("✓ Запись выполнена") : t("Пакет пуст · изменений нет");
  report.append(title);
  if (!write.rows) return;
  const total = document.createElement("span");
  total.textContent = t("Операций по плану · ") + Object.values(write.operations).reduce((a, b) => a + b, 0);
  total.title =
    t("План учитывает входные строки и явные списки участников. Число совпадений MATCH, пропуски по IF и каскадные изменения в нём не отражены.");
  report.append(total);
  for (const [op, label] of Object.entries(operationNames)) {
    const count = write.operations[op];
    if (!count) continue;
    const field = document.createElement("span");
    field.textContent = t(label) + " · " + count;
    report.append(field);
  }
}
function returnedIDs(rows) {
  const ids = new Set();
  for (const row of rows) {
    for (const value of row.values || []) {
      // An object projection already describes the transaction's state.
      // Never replace it with a second snapshot for a mixed RETURN.
      if (value.node || value.edge || value.fragment) return [];
      if (value.graphIdText) ids.add(value.graphIdText);
    }
  }
  return [...ids];
}
// An explicit graph view reads current entities by ID. The original RETURN
// table belongs to the write response and remains intact.
async function openWriteGraph() {
  if (pending || !connected()) return;
  busy(true);
  $("error").hidden = true;
  try {
    const ids = response.ids.slice(0, 350);
    const result = await fetchRows(
      "FROM ENTITIES($ids) AS x RETURN x",
      JSON.stringify({ ids: { graphIds: { ids } } }),
    );
    response.objectRows = result.rows?.rows || [];
    showResult();
    if (!graph.all.size) throw Error(t("Объекты по возвращённым GraphID не найдены."));
  } catch (e) {
    $("error").textContent = t("Запись выполнена. Не удалось открыть граф. ") + e.message;
    $("error").hidden = false;
  } finally {
    busy(false);
  }
}
