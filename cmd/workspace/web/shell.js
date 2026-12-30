"use strict";
const $ = (id) => document.getElementById(id);
const profiles = [],
  sessions = [],
  tabs = [],
  log = [],
  saved = [];
let current,
  editing,
  settings,
  serial = 0,
  attempt = 0;
const offline = window.savedResults;
function load(key, fallback) {
  try {
    return JSON.parse(localStorage.getItem("mdb." + key)) ?? fallback;
  } catch {
    return fallback;
  }
}
function save(key, value) {
  try {
    localStorage.setItem("mdb." + key, JSON.stringify(value));
  } catch {
    $("status").textContent = tr("Настройки не удалось сохранить.");
  }
}
function el(parent, tag, text, className) {
  const node = document.createElement(tag);
  if (text != null) node.textContent = text;
  if (className) node.className = className;
  parent.append(node);
  return node;
}
function button(parent, text, click, title = text) {
  const b = el(parent, "button", text);
  b.title = title;
  b.onclick = click;
  return b;
}
function branch(parent, text, open = false) {
  const d = el(parent, "details");
  el(d, "summary", text);
  d.open = open;
  return d;
}
function panel(title) {
  $("contents").replaceChildren();
  $("panelTitle").textContent = title;
  $("panel").showModal();
  return $("contents");
}
$("dismiss").onclick = () => $("panel").close();
function download(name, content, type) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([content], { type }));
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 10000);
}
function profile(raw) {
  const address = String(raw.address || "")
    .trim()
    .replace(/^grpc:\/\//, "")
    .replace(/:0+(\d+)$/, ":$1")
    .toLowerCase();
  if (
    !/^(?:[\w.-]+|\[[a-f\d:.]+\]):\d+$/.test(address) ||
    address.length > 275 ||
    !/^(?:[a-z_]\w*)?$/i.test(raw.domain || "") ||
    !/^(?:[a-z_]\w*)?$/i.test(raw.user || "")
  ) {
    throw Error(tr("Проверьте адрес host:port, пользователя и домен."));
  }
  return {
    address,
    name: String(raw.name || address).slice(0, 64),
    folder: String(raw.folder || "").slice(0, 50),
    domain: String(raw.domain || "").toLowerCase(),
    user: String(raw.user || ""),
    environment: ["Local", "Development", "Staging", "Production"].includes(raw.environment)
      ? raw.environment
      : "Local",
    tls: raw.tls !== false,
    favorite: !!raw.favorite,
  };
}
function describe(s) {
  return [s.p.name, s.domain, s.p.user].filter(Boolean).join(" / ");
}
function headers(s, ro, domain = s.domain) {
  return {
    "X-MDB-Browser": "1",
    "X-MDB-Connection": s.p.address,
    "X-MDB-TLS": String(s.p.tls),
    "X-MDB-Read-Only": String(ro),
    ...(s.auth ? { "X-MDB-Authorization": s.auth } : {}),
    ...(domain ? { "X-MDB-Domain": domain } : {}),
  };
}
async function call(s, text, domain, raw = false) {
  if (s.ended) throw Error(tr("Сессия завершена"));
  const res = await fetch(text ? "/query" : "/connect", {
    method: "POST",
    headers: headers(s, true, domain),
    body: text,
  });
  if (!res.ok) {
    if (res.status === 401 && s.auth && sessions.includes(s)) signOut(s, true);
    throw Error(gatewayMessage((await res.text()).trim()));
  }
  const data = await res.json();
  if (s.ended) throw Error(tr("Сессия завершена"));
  if (raw) return data.rows || {};
  if (text)
    return (data.rows?.rows || []).map((r) =>
      r.values.map((v) => v.stringValue ?? v.integer ?? v.boolValue ?? v.graphIdText ?? JSON.stringify(v)),
    );
  for (const key of ["role", "position", "ready", "epoch"]) {
    const value = res.headers.get("X-MDB-" + key);
    if (value != null) data[key] = value;
  }
  return data;
}
async function login(p, secret, test) {
  const s = { p, domain: p.domain };
  if (p.domain && !p.user) throw Error(tr("Для выбора домена укажите пользователя."));
  if (p.user || secret) {
    if (!p.user || !secret) throw Error(tr("Укажите имя и пароль."));
    if (!window.isSecureContext) throw Error(tr("Для входа откройте Workspace по HTTPS или на localhost."));
    const bytes = new TextEncoder().encode(p.user + ":" + secret);
    s.auth = "Basic " + btoa(Array.from(bytes, (c) => String.fromCharCode(c)).join(""));
  }
  s.info = await call(s);
  if (s.auth && !test) {
    const token = (await call(s, "LOGIN"))[0]?.[0];
    if (!token) throw Error(tr("Сервер не вернул ключ сессии."));
    s.auth = "Bearer " + token;
    try {
      s.domain = (await call(s, "SHOW CURRENT DOMAIN"))[0][0];
    } catch (e) {
      call(s, "LOGOUT").catch(() => {});
      throw e;
    }
    s.domains = await call(s, "SHOW AVAILABLE DOMAINS")
      .then((rows) => rows.flat())
      .catch(() => [s.domain]);
  }
  return s;
}
function signOut(s, expired = false) {
  if (s.ended) return;
  if (!expired && s.auth) call(s, "LOGOUT").catch(() => {});
  menus.close();
  s.ended = true;
  delete s.auth;
  for (const t of tabs) {
    if (t.session !== s) continue;
    delete t.options.text;
    delete t.options.parameters;
    t.api?.disconnect(expired);
  }
  for (const list of [log, saved]) {
    for (let i = list.length - 1; i >= 0; i--) if (list[i].session === s) list.splice(i, 1);
  }
  $("panel").close();
  $("contents").replaceChildren();
  storeDrafts();
  render();
}
function edit(p = {}, original) {
  attempt++;
  editing = original;
  for (const id of ["name", "folder", "user", "domain"]) $(id).value = p[id] || "";
  $("connection").value = p.address || "";
  $("environment").value = p.environment || "Local";
  $("tls").checked = p.tls !== false;
  $("favorite").checked = !!p.favorite;
  $("tls").onchange();
  $("feedback").textContent = "";
  $("secret").value = "";
  $("profileDialog").showModal();
}
$("tls").onchange = () => ($("warning").hidden = $("tls").checked);
$("settings").oninput = (event) => {
  $("feedback").textContent = "";
  attempt++;
  if (event.target === $("connection")) $("secret").value = "";
};
$("new").onclick = () => edit();
$("cancel").onclick = () => $("profileDialog").close();
$("profileDialog").onclose = () => ($("secret").value = "");
$("check").onclick = () => {
  if ($("settings").reportValidity()) submit(true);
};
$("settings").onsubmit = (event) => {
  event.preventDefault();
  submit(false);
};
async function submit(test) {
  const generation = ++attempt;
  $("feedback").textContent = tr("Проверка…");
  $("submit").disabled = $("check").disabled = true;
  try {
    const p = profile({
      address: $("connection").value,
      name: $("name").value.trim(),
      folder: $("folder").value.trim(),
      tls: $("tls").checked,
      environment: $("environment").value,
      domain: $("domain").value,
      user: $("user").value,
      favorite: $("favorite").checked,
    });
    const s = await login(p, $("secret").value, test);
    if (generation !== attempt || !$("profileDialog").open) {
      if (!test && s.auth) signOut(s);
      return;
    }
    if (test) {
      $("feedback").textContent = tr("Доступно · MDB ") + s.info.queryLanguageVersion;
      return;
    }
    const index = profiles.indexOf(editing);
    if (index >= 0) profiles[index] = p;
    else profiles.push(p);
    save("profiles", profiles);
    $("profileDialog").close();
    openSession(s);
  } catch (err) {
    if (generation === attempt) $("feedback").textContent = err.message;
  } finally {
    $("submit").disabled = $("check").disabled = false;
  }
}

// One browsing context per editor. No shared current target, pending flag,
// SVG IDs, parameters or result data between concurrent requests.
function openSession(s, options) {
  s.readOnly = !!s.readOnly || s.p.environment === "Production";
  sessions.push(s);
  return openTab(s, s.domain, options);
}
function openTab(session, domain, options = {}) {
  if (session.ended) return edit({ ...session.p, domain }, session.p);
  $("panel").close();
  const frame = document.createElement("iframe");
  const t = {
    session,
    domain,
    frame,
    options,
    readOnly: !!(options.readOnly || options.run),
    serial: options.name ? null : ++serial,
    get name() {
      return options.example ? tr(options.name) : options.name || tr("Запрос ") + this.serial;
    },
  };
  tabs.push(t);
  frame.title = t.name;
  frame.src = "tab.html?lang=" + language;
  $("views").append(frame);
  activate(t);
  return t;
}
function attach(w) {
  const t = tabs.find((t) => t.frame.contentWindow === w);
  if (!t) throw Error(tr("Откройте главную страницу Workspace"));
  const s = t.session;
  return {
    p: s.p,
    domain: t.domain,
    options: t.options,
    offline,
    readOnly: () => locked(t),
    authenticated: !!s.auth,
    ended: () => s.ended,
    identity: describe({ ...s, domain: t.domain }),
    headers: () => headers(s, locked(t), t.domain),
    unauthorized: () => signOut(s, true),
    login: () => edit({ ...s.p, domain: t.domain, tls: s.p.user ? s.p.tls : true }, s.p),
    logout: () => signOut(s),
    ready(api) {
      t.api = api;
      if (s.ended) api.disconnect(true);
    },
    status(state, info, busy) {
      if (!tabs.includes(t)) return;
      t.state = state;
      t.busy = busy;
      $("language").disabled = tabs.some((item) => item.busy);
      if (info) s.info = { ...s.info, ...info };
      renderTabs();
    },
    open: (options) => openTab(s, t.domain, options),
    save(text) {
      if (!text.trim() || /\b(password|token|login|logout)\b/i.test(text)) return false;
      remember(t, text, tr("Сохранён"), saved);
      return true;
    },
    record(text, ms) {
      remember(t, text, typeof ms === "number" ? ms + tr(" мс") : ms, log);
    },
    shortcut: shortcut,
    download,
    full: () => document.body.classList.toggle("full"),
    get theme() {
      return document.body.classList.contains("dark");
    },
    draft: storeDrafts,
  };
}
function activate(t) {
  current = t;
  document.body.classList.remove("full");
  for (const item of tabs) item.frame.hidden = item !== t;
  if (matchMedia("(max-width:800px)").matches) document.body.classList.add("collapsed");
  renderTabs();
  if (!t.session.branch?.isConnected && !t.session.ended) renderTree();
  else highlightDomain();
  t.api?.visible();
  $("tabs").querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
}
function closeTab(t) {
  if (
    t.busy &&
    !confirm(tr("Остановить запрос и закрыть вкладку? Результат записи может остаться неизвестным."))
  )
    return;
  t.api?.abort();
  const i = tabs.indexOf(t);
  tabs.splice(i, 1);
  $("language").disabled = tabs.some((item) => item.busy);
  t.frame.remove();
  if (!tabs.length) {
    if (!t.session.ended) openTab(t.session, t.domain);
    else openSession({ p: t.session.p, domain: t.domain }, { manual: true });
  } else activate(current === t ? tabs[Math.min(i, tabs.length - 1)] : current);
  storeDrafts();
}
function locked(t) {
  return !!(settings.readOnly || t.session.readOnly || t.readOnly);
}
function connectionProtection(s) {
  if (settings.readOnly || s.ended) return;
  const busy = () => tabs.some((t) => t.session === s && t.busy);
  return [
    tr("Только чтение"),
    () => {
      if (busy() || s.ended) return;
      s.readOnly = !s.readOnly;
      renderTabs();
    },
    busy(),
    s.readOnly,
  ];
}
function renderTabs() {
  const x = $("tabs").scrollLeft;
  $("tabs").replaceChildren();
  for (const t of tabs) {
    const row = el($("tabs"), "div", null, "tab");
    row.dataset.env = t.session.p.environment;
    const tab = button(
      row,
      (t.busy ? "◌ " : "") +
        (t.session.p.environment === "Production" ? "PROD · " : "") +
        [t.session.p.name, t.domain].filter(Boolean).join(" / ") +
        " · " +
        t.name,
      () => activate(t),
      describe({ ...t.session, domain: t.domain }) + " · " + t.session.p.address,
    );
    t.frame.title = t.name;
    tab.setAttribute("role", "tab");
    tab.setAttribute("aria-selected", String(t === current));
    if (locked(t) && !t.session.ended) {
      const reason = settings.readOnly
        ? tr("Только чтение задано при запуске Workspace")
        : t.session.readOnly
          ? tr("Только чтение · меню подключения")
          : tr("Только чтение · меню вкладки");
      tab.title += " · " + reason;
      tab.setAttribute("aria-label", tab.textContent + tr(" · Только чтение"));
      const icon = document.createElement("span");
      icon.className = "lock";
      icon.innerHTML = glyph("lock", 15);
      icon.title = reason;
      tab.prepend(icon);
    }
    const close = button(row, "", () => closeTab(t), tr("Закрыть ") + t.name);
    close.setAttribute("aria-label", close.title);
    close.innerHTML = glyph("close", 14);
    menus.bind(null, () => tabActions(t), row);
  }
  $("tabs").scrollLeft = x;
  if (current) {
    const { p, info } = current.session;
    $("status").textContent = [
      p.environment,
      current.session.ended ? tr("Отключено") : p.address,
      p.user,
      p.tls ? "TLS" : tr("Без TLS"),
      info?.role,
    ]
      .filter(Boolean)
      .join("   ·   ");
  }
}
$("add").onclick = () => current && openTab(current.session, current.domain);
$("toggle").onclick = () => document.body.classList.toggle("collapsed");
$("theme").onclick = () => {
  const dark = document.body.classList.toggle("dark");
  for (const t of tabs) t.api?.setTheme(dark);
  save("dark", dark);
};
$("language").onchange = () => {
  language = $("language").value;
  try {
    localStorage.setItem("mdb.language", language);
  } catch {}
  const url = new URL(location.href);
  url.searchParams.set("lang", language);
  history.replaceState(null, "", url);
  localizePage();
  for (const item of tabs) item.api?.setLanguage(language);
  render();
};
function shortcut(e) {
  if ((e.ctrlKey || e.metaKey) && e.code === "KeyK") {
    e.preventDefault();
    palette();
  }
  if (e.key === "Escape") document.body.classList.remove("full");
}
document.addEventListener("keydown", shortcut);
function remember(t, text, status, list) {
  if (t.session.ended || /\b(password|token|login|logout)\b/i.test(text)) return;
  list.unshift({ session: t.session, domain: t.domain, text, status, time: new Date().toLocaleTimeString() });
  list.splice(100);
  if (list === saved) renderTree();
}
function storeDrafts() {
  // Only keep non-sensitive drafts in this browser tab. Never persist
  // parameters, results, session keys, literals or access-control commands.
  try {
    sessionStorage.setItem(
      "mdb.drafts",
      JSON.stringify(
        tabs.flatMap((t) => {
          const text = t.api?.text();
          if (!text || t.session.ended || /['"]|\/\/|\b(password|token|login|logout)\b/i.test(text))
            return [];
          return [{ p: t.session.p, domain: t.domain, text }];
        }),
      ),
    );
  } catch {}
}
window.addEventListener("pagehide", storeDrafts);

const catalogs = {
  Типы: "TYPES",
  Представления: "VIEWS",
  Функции: "FUNCTIONS",
  Ограничения: "CONSTRAINTS",
  Свойства: "PROPERTIES",
};
function catalog(parent, s, domain) {
  const open = (text, name, run = false) => openTab(s, domain, { text, name, run, readOnly: true });
  for (const [name, kind] of Object.entries(catalogs)) {
    const node = branch(parent, tr(name));
    node.ontoggle = async () => {
      if (!node.open || node.dataset.loaded) return;
      node.dataset.loaded = "true";
      const loading = el(node, "small", tr("Загрузка…"));
      try {
        const rows = await call(s, "SHOW " + kind, domain);
        if (s.ended) return;
        loading.remove();
        button(node, tr("Показать таблицу"), () => open("SHOW " + kind, tr(name), true));
        if (!rows.length) el(node, "small", tr("Нет доступных записей"));
        const groups = new Map();
        for (const [type, id, definition, count] of rows) {
          const entry =
            kind === "PROPERTIES" ? type + " · " + id + " · " + definition + " (" + count + ")" : id;
          let target = node;
          if (type === "TYPE") {
            const group = /\bON\s+EDGE\b/i.test(definition) ? tr("Рёбра") : tr("Узлы");
            if (!groups.has(group)) groups.set(group, branch(node, group, true));
            target = groups.get(group);
          }
          const template =
            type === "TYPE" || type === "VIEW"
              ? "FROM " + type + "(" + id + ") AS x\nRETURN x LIMIT 100"
              : "SHOW " + kind;
          const b = button(target, entry, () => open(template, id), definition);
          b.draggable = true;
          b.ondragstart = (e) => e.dataTransfer.setData("text/plain", template);
          menus.bind(
            null,
            () => [
              [tr("Определение"), () => el(panel(entry), "pre", definition)],
              [tr("Скопировать имя"), () => navigator.clipboard.writeText(id)],
              [tr("Открыть запрос"), () => open(template, id)],
              (type === "TYPE" || type === "VIEW") && [tr("Первые 100"), () => open(template, id, true)],
              type === "TYPE" &&
                /\bON\s+NODE\b/i.test(definition) && [
                  tr("Шаблон создания"),
                  () =>
                    openTab(s, domain, {
                      text: "WRITE {\n  CREATE NODE OF TYPE " + id + " AS n;\n  RETURN n\n}",
                    }),
                ],
            ],
            b,
          );
        }
      } catch (e) {
        loading.textContent = e.message;
        delete node.dataset.loaded;
      }
    };
  }
  if (!s.auth) return;
  const access = branch(parent, tr("Доступ"));
  for (const item of [
    "CURRENT USER",
    "CURRENT ROLES",
    "CURRENT PRIVILEGES",
    "EXPOSURES",
    "INCOMING EXPOSURES",
    "POLICIES",
    "USERS",
    "ROLES",
    "DOMAINS",
  ]) {
    button(access, "SHOW " + item, () => open("SHOW " + item, tr("Доступ"), true));
  }
  button(access, tr("Карта публикаций"), () => securityMap(s, domain));
  button(access, tr("Матрица выдач"), () => privileges(s, domain));
  button(access, tr("Почему нет доступа?"), () =>
    open("EXPLAIN ACCESS FOR " + s.p.user + " READ ON NODE 'node-1:1'", tr("Проверка")),
  );
}
async function privileges(s, domain) {
  const area = el(panel(tr("Права · ") + domain), "div");
  el(
    area,
    "p",
    tr(
      "Каталожные выдачи ваших ролей. Файловые правила и политика владельца могут ограничить доступ. Для проверки конкретного объекта нужен EXPLAIN ACCESS.",
    ),
  );
  try {
    const rules = (await call(s, "SHOW CURRENT PRIVILEGES", domain)).map((r) => JSON.parse(r[0]));
    if (!rules.length) return el(area, "small", tr("Нет выдач ролей в каталоге"));
    const table = el(area, "table");
    const actions = [...new Set(rules.flatMap((r) => r.actions))].sort();
    const header = el(table, "tr");
    for (const col of [tr("Роль"), tr("Ресурс"), tr("Поля"), ...actions]) el(header, "th", col);
    for (const r of rules) {
      const row = el(table, "tr");
      el(row, "td", r.role);
      el(row, "td", [r.scope, r.resource, r.name, r.type].filter(Boolean).join(" "));
      el(row, "td", r.fields?.join(", ") || "—");
      for (const key of actions) el(row, "td", r.actions.includes(key) ? "✓" : "");
    }
  } catch (e) {
    el(area, "p", e.message);
  }
}
async function securityMap(s, domain) {
  const area = el(panel(tr("Публикации · ") + domain), "div");
  try {
    const data = await Promise.all(
      ["SHOW EXPOSURES", "SHOW INCOMING EXPOSURES"].map((q) => call(s, q, domain)),
    );
    if (s.ended) return;
    const links = data.flat().map((row) => JSON.parse(row[0]));
    if (!links.length) el(area, "p", tr("Нет публикаций"));
    for (const x of links) {
      button(area, x.owner + " → " + x.domain + "   ·   " + x.id + "   ·   " + x.policy, () => {
        openTab(s, domain, {
          text: "FROM " + x.id.split("-")[0].toUpperCase() + "('" + x.id + "') AS x RETURN x",
          readOnly: true,
        });
      });
    }
  } catch (e) {
    area.textContent = e.message;
  }
}
function more(parent, title, entries) {
  const trigger = button(parent, "⋯", null, title);
  trigger.className = "more";
  trigger.setAttribute("aria-label", title);
  menus.bind(trigger, entries, parent);
}
function highlightDomain() {
  for (const s of sessions) {
    if (!s.branch?.isConnected) continue;
    const active = current?.session === s;
    s.branch.classList.toggle("active", active);
    if (active) s.branch.open = true;
    for (const [domain, node] of s.domainNodes) {
      const selected = active && current.domain === domain;
      node.classList.toggle("active", selected);
      if (selected) node.open = true;
    }
  }
}
function renderTree() {
  const tree = $("tree");
  tree.replaceChildren();
  for (const s of sessions) {
    delete s.branch;
    delete s.domainNodes;
  }
  for (const s of sessions.filter((s) => !s.ended)) {
    const item = branch(tree, [s.p.name, s.p.user].filter(Boolean).join(" / "), s === current?.session);
    s.branch = item;
    item.className = "session";
    item.firstChild.insertAdjacentHTML("afterbegin", glyph("Хранилище", 16));
    item.dataset.env = s.p.environment;
    item.title = s.p.address + " · " + s.p.environment;
    s.domainNodes = new Map();
    const available = !s.p.user || s.auth;
    more(item.firstChild, tr("Действия с подключением ") + s.p.name, () => {
      const t = current?.session === s ? current : { session: s, domain: s.domain };
      return [
        available && [tr("Новый запрос"), () => openTab(s, t.domain)],
        available && connectionProtection(s),
        compareAction(t),
        t.api && [tr("Переподключить"), t.api.connect, t.busy],
        !s.auth && [
          tr("Войти…"),
          () => edit({ ...s.p, domain: t.domain, tls: s.p.user ? s.p.tls : true }, s.p),
        ],
        [
          tr("Сведения о сервере"),
          () => el(panel(describe(s)), "pre", JSON.stringify(s.info || {}, null, 2)),
        ],
        [tr("Настроить подключение…"), () => edit(s.p, s.p)],
        [s.auth ? tr("Выйти") : tr("Отключить"), () => signOut(s)],
      ];
    });
    if (available) {
      for (const domain of s.domains || [s.domain]) {
        const node = branch(
          item,
          domain || tr("Каталог"),
          s === current?.session && domain === current.domain,
        );
        s.domainNodes.set(domain, node);
        more(node.firstChild, tr("Действия с доменом ") + (domain || tr("по умолчанию")), () => [
          [tr("Новый запрос"), () => openTab(s, domain)],
          [
            tr("Показать схему"),
            () => openTab(s, domain, { name: tr("Схема"), text: "SHOW SCHEMA", run: true, readOnly: true }),
          ],
          compareAction(
            current?.session === s && current.domain === domain ? current : { session: s, domain },
          ),
        ]);
        catalog(node, s, domain);
      }
    } else button(item, tr("Войти"), () => edit(s.p, s.p));
  }
  highlightDomain();
  const list = profiles.length && branch(tree, tr("Профили"), false);
  const folders = new Map();
  for (const p of profiles) {
    const folder = p.favorite ? tr("★ Избранное") : p.folder;
    if (folder && !folders.has(folder)) folders.set(folder, branch(list, folder, true));
    const row = el(folders.get(folder) || list, "div", null, "row");
    button(row, p.name, () => edit(p, p), p.address);
    more(row, tr("Действия с профилем ") + p.name, () => [
      [tr("Подключиться…"), () => edit(p, p)],
      [tr("Дублировать…"), () => edit({ ...p, name: p.name + tr(" · копия") })],
      [
        tr("Удалить профиль…"),
        () => {
          if (confirm(tr("Удалить профиль ") + p.name + tr("? Открытые сессии сохранятся."))) {
            profiles.splice(profiles.indexOf(p), 1);
            save("profiles", profiles);
            renderTree();
          }
        },
      ],
    ]);
  }
  const favorites = saved.length && branch(tree, tr("Сохранённые запросы"), true);
  for (const entry of saved) button(favorites, entry.text, () => restore(entry));
  el(
    tree,
    "small",
    tr("Совпадений среди загруженных объектов нет. Откройте нужную ветку каталога и повторите поиск."),
    "noMatch",
  );
  filterTree();
}
function render() {
  renderTabs();
  renderTree();
}
function filterTree() {
  const q = $("filter").value.trim().toLowerCase();
  for (const node of $("tree").querySelectorAll("details,button:not(.more),small:not(.noMatch),.row")) {
    node.hidden = !!q && ![node.textContent, node.title].join(" ").toLowerCase().includes(q);
    if (q && !node.hidden && node.tagName === "DETAILS" && node.children.length > 1) node.open = true;
  }
  const hint = $("tree").querySelector(".noMatch");
  if (hint) hint.hidden = !q || !!$("tree").querySelector(":scope > details:not([hidden])");
}
$("filter").oninput = filterTree;
$("refresh").onclick = async () => {
  const s = current?.session;
  if (s?.auth) {
    try {
      s.domains = (await call(s, "SHOW AVAILABLE DOMAINS")).flat();
    } catch (e) {
      $("status").textContent = e.message;
    }
  }
  renderTree();
};
function restore(entry) {
  openTab(entry.session, entry.domain, { text: entry.text });
}
function palette(historyOnly = false) {
  const area = panel(historyOnly ? tr("История") : tr("Поиск"));
  const input = el(area, "input");
  input.placeholder = tr("Поиск по запросам и подключениям");
  const matches = el(area, "div");
  input.oninput = () => {
    const has = (text) => text.toLowerCase().includes(input.value.toLowerCase());
    matches.replaceChildren();
    if (!historyOnly) {
      for (const t of tabs) {
        const name = describe(t.session) + " · " + t.name;
        if (has(name))
          button(matches, name, () => {
            $("panel").close();
            activate(t);
          });
      }
      for (const p of profiles)
        if (has(p.name))
          button(matches, tr("Подключить ") + p.name, () => {
            $("panel").close();
            edit(p, p);
          });
    }
    for (const row of historyOnly ? log : [...saved, ...log]) {
      const caption = [row.time, row.session.p.name, row.domain, row.status, row.text]
        .filter(Boolean)
        .join(" · ");
      if (has(caption)) button(matches, caption, () => restore(row));
    }
  };
  input.oninput();
  input.focus();
}
$("history").onclick = () => palette(true);
$("search").onclick = () => palette();
function targets(source) {
  const list = [];
  const key = (s, d) => JSON.stringify([s.p.address, s.p.user || "", d || ""]);
  const seen = new Set([key(source.session, source.domain)]);
  for (const s of sessions) {
    if (s.ended || (s.p.user && !s.auth) || !s.info) continue;
    for (const domain of s.domains || [s.domain]) {
      if (seen.has(key(s, domain))) continue;
      seen.add(key(s, domain));
      list.push({ s, domain });
    }
  }
  return list;
}
function destinations(source, label, callback) {
  const area = panel(label);
  for (const { s, domain } of targets(source))
    button(area, describe({ ...s, domain }), () => callback(s, domain), s.p.address);
}
function tabActions(t) {
  if (!t) return [];
  const text = t.api?.text();
  return [
    !t.session.ended && [tr("Новый запрос"), () => openTab(t.session, t.domain)],
    text && [tr("Дублировать текст запроса"), () => openTab(t.session, t.domain, { text, readOnly: true })],
    text &&
      targets(t).length && [
        tr("Копировать текст в…"),
        () =>
          destinations(t, tr("Копировать только текст запроса"), (s, domain) =>
            openTab(s, domain, { text, readOnly: true }),
          ),
      ],
    !settings.readOnly &&
      !t.session.readOnly &&
      !t.session.ended && [
        tr("Только чтение во вкладке"),
        () => {
          if (t.busy || t.session.readOnly) return;
          t.readOnly = !t.readOnly;
          renderTabs();
        },
        t.busy,
        t.readOnly,
      ],
    [tr("Закрыть вкладку"), () => closeTab(t)],
  ];
}
menus.bind($("tabMore"), () => tabActions(current));
menus.bind($("explorerMore"), () => [
  [tr("Импортировать профили…"), () => $("file").click()],
  [
    tr("Экспортировать профили"),
    () => download("connections.json", JSON.stringify(profiles, null, 2), "application/json"),
    !profiles.length,
  ],
]);
function compareAction(source) {
  if (!source.session.info || !targets(source).length) return;
  return [tr("Сравнить с…"), () => compare(source)];
}
function compare(source) {
  const from = describe({ ...source.session, domain: source.domain });
  const text = source.api?.text().trim();
  const withParams = source.api?.hasParameters();
  destinations(source, tr("Сравнить с ") + from, (s, domain) => {
    $("panelTitle").textContent = from + " ↔ " + describe({ ...s, domain });
    const area = $("contents");
    area.replaceChildren();
    const out = el(area, "pre");
    function diff(left, right) {
      const a = left.rows || [],
        b = right.rows || [];
      const counts = new Map();
      for (const rows of [a, b])
        for (const row of rows) {
          const key = JSON.stringify(row);
          counts.set(key, (counts.get(key) || 0) + (rows === a ? 1 : -1));
        }
      if (JSON.stringify(left.columns) !== JSON.stringify(right.columns)) {
        counts.set(tr("Столбцы ") + JSON.stringify(left.columns || []), 1);
        counts.set(tr("Столбцы ") + JSON.stringify(right.columns || []), -1);
      }
      out.textContent =
        [...counts]
          .filter(([, n]) => n)
          .map(([r, n]) => (n > 0 ? "− " : "+ ") + Math.abs(n) + " × " + r)
          .join("\n") || tr("Совпадают");
    }
    el(area, "small", tr("Только чтение. Знак − показывает избыток строк слева, + справа."));
    if (withParams)
      el(
        area,
        "small",
        tr("Запрос с параметрами недоступен для сравнения. Значения остаются в своей вкладке."),
      );
    for (const [label, q] of [
      [tr("Схема"), "SHOW SCHEMA"],
      [tr("Доступные домены"), "SHOW AVAILABLE DOMAINS"],
      [tr("Права"), "SHOW CURRENT PRIVILEGES"],
      [tr("Результат запроса"), !withParams && text],
    ]) {
      if (!q) continue;
      button(area, label, async () => {
        out.textContent = tr("Чтение…");
        try {
          const rows = await Promise.all([
            call(source.session, q, source.domain, true),
            call(s, q, domain, true),
          ]);
          if (!s.ended && !source.session.ended) diff(...rows);
        } catch (e) {
          out.textContent = e.message;
        }
      });
    }
    button(area, tr("Подготовить недостающие определения → ") + describe({ ...s, domain }), async () => {
      try {
        const [a, b] = await Promise.all([
          call(source.session, "SHOW SCHEMA", source.domain),
          call(s, "SHOW SCHEMA", domain),
        ]);
        const missing = a.filter(([kind, name]) => !b.some((r) => r[0] === kind && r[1] === name));
        out.textContent = missing.length
          ? tr("Проверьте домены и порядок зависимостей. Выполняйте по одной команде.")
          : tr("Новых определений нет.");
        if (missing.length)
          openTab(s, domain, {
            name: tr("Перенос схемы"),
            readOnly: true,
            text: missing.map((row) => row[2].trim().replace(/;$/, "") + ";").join("\n\n"),
          });
      } catch (e) {
        out.textContent = e.message;
      }
    });
    if (text && !withParams)
      button(area, tr("Выполнить в двух вкладках"), () => {
        for (const [session, d] of [
          [source.session, source.domain],
          [s, domain],
        ])
          openTab(session, d, { text, run: true, readOnly: true });
      });
  });
}
$("file").onchange = async () => {
  try {
    const imported = JSON.parse(await $("file").files[0].text()).map(profile);
    profiles.push(...imported);
    save("profiles", profiles);
    renderTree();
  } catch {
    $("status").textContent = tr("Некорректный файл профилей");
  }
  $("file").value = "";
};
async function init() {
  document.body.classList.toggle("dark", !!load("dark", false));
  if (offline) {
    settings = { readOnly: true };
    document.body.classList.add("collapsed");
    return openSession({ p: profile({ address: "snapshot.invalid:1", name: tr("Снимок") }) });
  }
  const config = await fetch("/config");
  if (!config.ok) throw Error(tr("Настройки Workspace недоступны"));
  settings = await config.json();
  const width = load("explorerWidth", 0);
  if (width && !matchMedia("(max-width:800px)").matches) $("explorer").style.width = width + "px";
  $("explorer").onpointerup = () => save("explorerWidth", $("explorer").offsetWidth);
  const stored = load("profiles", []);
  if (Array.isArray(stored))
    for (const raw of stored) {
      try {
        profiles.push(profile(raw));
      } catch {}
    }
  const url = new URLSearchParams(location.search);
  const supplied = url.get("connection");
  let p;
  try {
    p = profile({ address: supplied || settings.connection, tls: settings.tls === true });
  } catch {
    p = profile({ address: settings.connection, tls: settings.tls === true });
    edit();
    $("feedback").textContent = tr("Проверьте адрес из ссылки.");
  }
  openSession(
    { p, domain: "", readOnly: ["1", "true"].includes(url.get("readOnly")) },
    { manual: !!supplied },
  );
  if (!supplied) {
    try {
      const list = JSON.parse(sessionStorage.getItem("mdb.drafts") || "[]");
      for (const draft of list.slice(0, 20)) {
        const p = profile(draft.p);
        if (
          typeof draft.text === "string" &&
          draft.text.trim() &&
          !draft.text.startsWith("FROM NODE AS a\nMATCH (a)-[e]->(b)\nRETURN a, e, b\nLIMIT 50")
        ) {
          openSession({ p, domain: draft.domain }, { manual: true, text: draft.text, readOnly: true });
        }
      }
    } catch {}
  }
}
init().catch((e) => {
  $("status").textContent = e.message;
  renderTree();
});
