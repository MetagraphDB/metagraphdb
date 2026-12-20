// Optional desktop regression test. Run with Playwright and Chromium available:
// CHROMIUM=/usr/bin/chromium node cmd/workspace/browser-check.cjs
// The router supplies local assets and synthetic responses. No database required.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const path = require("node:path");
const fixtures = {
  rows: {
    columns: ["x"],
    completeMetagraph: true,
    rows: [
      ...["Торговля", "Доставка", "Заказ", "Оплата", "Клиент", "Счёт"].map((name, i) => ({
        values: [
          { node: { id: "node-" + (i + 1) + ":1", properties: { values: { name: { stringValue: name } } } } },
        ],
      })),
      {
        values: [
          {
            fragment: {
              id: "fragment-1:1",
              ownerId: "node-1:1",
              memberIds: ["node-3:1", "node-4:1", "node-5:1"],
            },
          },
        ],
      },
      {
        values: [
          {
            fragment: {
              id: "fragment-2:1",
              ownerId: "node-2:1",
              memberIds: ["node-3:1", "node-6:1", "node-5:1"],
            },
          },
        ],
      },
    ],
  },
};
async function check() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM });
  try {
    const p = await browser.newPage({ viewport: { width: 1440, height: 900 } });
    const errors = [],
      requests = [];
    p.on("pageerror", (e) => errors.push(e.message));
    p.setDefaultTimeout(5000);
    let release;
    const slow = new Promise((resolve) => {
      release = resolve;
    });
    const api = "http://localhost:3000";
    await p.route("**/*", async (route) => {
      const r = route.request(),
        { pathname, origin } = new URL(r.url());
      assert.equal(origin, api);
      if (pathname === "/config") return route.fulfill({ json: { connection: "dev:8001" } });
      if (pathname === "/connect")
        return route.fulfill({ json: { apiVersion: 2, queryLanguageVersion: "0.12" } });
      if (pathname === "/query") {
        const body = r.postData(),
          target = r.headers()["x-mdb-connection"];
        requests.push([target, body, r.headers()["x-mdb-read-only"]]);
        if (body === "slow") await slow;
        if (body === "expired") return route.fulfill({ status: 401, body: "Требуется вход" });
        if (body === "large") {
          return route.fulfill({
            json: {
              rows: {
                ...fixtures.rows,
                rows: [
                  ...fixtures.rows.rows,
                  ...Array.from({ length: 1200 }, (_, i) => ({
                    values: [{ node: { id: "node-" + (i + 10) + ":1" } }],
                  })),
                ],
              },
            },
          });
        }
        if (body === "typed") {
          const value = target === "dev:8001" ? { integer: "1" } : { stringValue: "1" };
          return route.fulfill({ json: { rows: { columns: ["value"], rows: [{ values: [value] }] } } });
        }
        if (body === "graph") return route.fulfill({ json: fixtures });
        return route.fulfill({
          json: { rows: { columns: ["server"], rows: [{ values: [{ stringValue: target }] }] } },
        });
      }
      const file = pathname === "/" ? "index.html" : path.basename(pathname);
      return route.fulfill({ path: path.join(__dirname, "web", file) });
    });
    await p.goto(api);
    const tab = p.frameLocator("iframe:not([hidden])");
    const run = async (text) => {
      await tab.locator("#query").fill(text);
      await tab.locator("#run").click();
    };
    await tab.locator("#mode[data-state=ok]").waitFor();
    assert.equal(await tab.locator(".toolbar").isVisible(), false);
    await p.locator(".session > summary").click({ button: "right" });
    assert.equal(await p.getByRole("menuitem", { name: /Сравнить/ }).count(), 0);
    await p.keyboard.press("Escape");
    await p.locator("[role=tab]").first().focus();
    await p.keyboard.press("Shift+F10");
    await p.getByRole("menuitem", { name: "Новый запрос" }).waitFor();
    await p.keyboard.press("ArrowDown");
    assert.match(await p.locator("[role=menuitem]:focus").innerText(), /Дублировать/);
    await p.keyboard.press("Escape");
    await tab.locator("#runMore").click();
    await tab.getByRole("menuitem", { name: /форматировать/i }).waitFor();
    await p.keyboard.press("Escape");
    const protect = async (checked) => {
      await p.locator(".session.active > summary").click({ button: "right" });
      const command = p.getByRole("menuitemcheckbox", { name: "Только чтение", exact: true });
      assert.equal(await command.getAttribute("aria-checked"), String(!checked));
      await command.click();
    };
    await run("slow");
    await p.locator(".session.active > summary .more").click();
    assert.equal(await p.getByRole("menuitemcheckbox").isDisabled(), true);
    await p.keyboard.press("Escape");
    await tab.locator("#stop").waitFor();
    await p.click("#new");
    await p.fill("#connection", "prod:8001");
    await p.selectOption("#environment", "Production");
    await p.click("#submit");
    await p.locator("iframe").nth(1).waitFor();
    await tab.locator("#mode[data-state=ok]").waitFor();
    assert.equal(await tab.locator("#readOnly").count(), 0);
    assert.equal(await p.locator('[role="tab"][aria-selected="true"] .lock').count(), 1);
    assert.equal(await p.locator('[role="tab"][aria-selected="false"] .lock').count(), 0);
    assert.equal(await tab.locator("#parameters").inputValue(), "");
    assert.notEqual(await tab.locator("#query").inputValue(), "slow");
    await p.locator(".session.active > summary .more").click();
    await p.getByRole("menuitem", { name: /Сравнить/ }).click();
    assert.equal(await p.locator("#contents button").count(), 1);
    await p.click("#dismiss");
    await run("fast");
    await tab.locator("tbody").waitFor();
    assert.match(await tab.locator("tbody").innerText(), /prod:8001/);
    release();
    await p.locator("[role=tab]").first().click();
    await tab.locator("tbody").waitFor();
    assert.match(await tab.locator("tbody").innerText(), /dev:8001/);
    assert.deepEqual(requests, [
      ["dev:8001", "slow", "false"],
      ["prod:8001", "fast", "true"],
    ]);
    const lockTab = async () => {
      await p.locator("#tabMore").click();
      await p.getByRole("menuitemcheckbox", { name: "Только чтение во вкладке" }).click();
    };
    await lockTab();
    await protect(true);
    await protect(false);
    assert.equal(await p.locator(".tab .lock").count(), 2);
    await lockTab();
    assert.equal(await p.locator(".tab .lock").count(), 1);
    await protect(true);
    assert.equal(await p.locator(".tab .lock").count(), 2);
    await run("graph");
    await tab.locator("[data-intersection]").first().waitFor();
    assert.equal(await tab.locator("[data-intersection]").count(), 2);
    assert.equal(await tab.locator("#canvas .body").count(), 4);
    assert.deepEqual(requests.at(-1), ["dev:8001", "graph", "true"]);
    await protect(false);
    assert.equal(await p.locator(".tab .lock").count(), 1);
    await p.click("#theme");
    assert.equal(
      await tab.locator("#map").evaluate((el) => getComputedStyle(el).backgroundColor),
      "rgb(18, 20, 25)",
    );
    await p.click("#theme");
    await p.selectOption("#language", "en");
    assert.equal(await tab.locator("#run").innerText(), "Run");
    assert.equal(await tab.locator("#query").inputValue(), "graph");
    assert.equal(await tab.locator("[data-intersection]").count(), 2);
    await p.selectOption("#language", "ru");
    assert.equal(await tab.locator("#run").innerText(), "Выполнить");
    assert.equal(requests.length, 3);
    if (process.env.CAPTURE) await tab.locator("#stage").screenshot({ path: process.env.CAPTURE });
    await tab.locator("#canvas [data-id]:has(> .body)").first().click({ button: "right" });
    await tab.getByRole("menuitem", { name: "Копировать GraphID" }).waitFor();
    await p.keyboard.press("Escape");
    await tab.locator("#labels summary").click();
    await tab.locator("#fold").click();
    assert.equal(await tab.locator("[data-intersection]").count(), 0);
    await tab.locator("#unfold").click();
    assert.equal(await tab.locator("[data-intersection]").count(), 2);
    await tab.locator("#fragmentShape").selectOption("circle");
    assert.equal(await tab.locator("#canvas .owner > g > circle").count(), 2);
    assert.equal(await tab.locator("#canvas mask").count(), 0);
    assert.equal(await tab.locator("[data-intersection]").count(), 2);
    await tab.locator("#fold").click();
    await tab.locator("#unfold").click();
    assert.equal(await tab.locator("#canvas .owner > g > circle").count(), 2);
    await tab.locator("#fragmentShape").selectOption("rect");
    assert.equal(await tab.locator("#canvas .owner > g > rect").count(), 2);
    await tab.locator("#examples").selectOption({ label: "Вся структура" });
    await p.locator("iframe").nth(2).waitFor();
    await tab.locator("#mode[data-state=ok]").waitFor();
    assert.equal(requests.length, 3);
    await protect(true);
    assert.equal(await p.locator(".tab .lock").count(), 3);
    await p.click("#theme");
    await run("large");
    await tab.locator("#overview").waitFor();
    await tab.locator("#minimap").waitFor();
    assert.ok((await tab.locator("#minimap > *").count()) <= 3);
    await p.click("#theme");
    await tab.locator("#overlaps").click();
    await tab.locator("#details > button.jump").first().click();
    await tab.locator("[data-intersection]").first().waitFor();
    assert.ok((await tab.locator("#canvas .body").count()) < 100);
    assert.ok(
      (await tab
        .locator("#canvas .caption")
        .first()
        .evaluate((el) => el.getBoundingClientRect().height)) > 10,
    );
    await tab.locator("#crumbs button").last().click();
    assert.equal(await tab.locator("#canvas [data-fragment]").count(), 1);
    await tab.locator("#crumbs button").first().click();
    await tab.locator("#overview").waitFor();
    await tab.locator("#table").click();
    await tab.locator("tbody td").nth(1).click({ button: "right" });
    await tab.getByRole("menuitem", { name: "Копировать значение" }).waitFor();
    await p.keyboard.press("Escape");
    await tab.locator("tbody input").nth(2).check();
    await tab.locator(".pages button").last().click();
    await tab.locator("tbody input").first().check();
    await tab.locator("#grid th").nth(1).click();
    await tab.locator("#filterRows").fill("Заказ");
    await p.context().grantPermissions(["clipboard-read", "clipboard-write"]);
    await tab.locator("#copyRows").click();
    await p.waitForFunction(
      async () => (await navigator.clipboard.readText()).trim().split("\n").length === 3,
    );
    assert.equal(await tab.locator("tbody input").first().isChecked(), true);
    await tab.locator("#plotRows").click();
    assert.equal(await tab.locator("#canvas .body").count(), 2);
    await tab.locator("#allRows").click();
    await tab.locator("#overview").waitFor();
    await tab.locator("#table").click();
    assert.equal(await tab.locator("#filterRows").inputValue(), "Заказ");
    await tab.locator("#clearRows").click();
    assert.equal(await tab.locator("#plotRows").isDisabled(), true);
    assert.equal(requests.length, 4);
    await tab.locator("#query").fill("typed");
    const compare = async () => {
      await p.locator(".session.active > summary .more").click();
      await p.getByRole("menuitem", { name: /Сравнить/ }).click();
      await p.locator("#contents button").first().click();
    };
    await compare();
    await p.getByRole("button", { name: "Результат запроса" }).click();
    await p.locator("#contents pre").filter({ hasText: "stringValue" }).waitFor();
    assert.match(await p.locator("#contents pre").innerText(), /integer/);
    assert.ok(requests.slice(-2).every((r) => r[2] === "true"));
    await p.click("#dismiss");
    await tab.locator("#paramsButton").click();
    await tab.locator("#parameters").fill('{"id":{"integer":"1"}}');
    await compare();
    assert.equal(await p.getByRole("button", { name: "Результат запроса" }).count(), 0);
    await p.click("#dismiss");
    await tab.locator("#parameters").fill("");
    await tab.locator("#paramsButton").click();
    await protect(false);
    assert.equal(await p.locator(".tab .lock").count(), 1);
    await run("expired");
    await tab.locator("#error").waitFor();
    assert.equal(await tab.locator("#run").isDisabled(), true);
    await tab.locator("#connect").click();
    await tab.locator("#mode[data-state=ok]").waitFor();
    await p.route(
      "**/query",
      async (route) => {
        await new Promise((resolve) => setTimeout(resolve, 300));
        await route.fulfill({ json: fixtures }).catch(() => {});
      },
      { times: 1 },
    );
    await run("cancel");
    await tab.locator("#stop").click();
    await tab.locator("#error").waitFor();
    assert.match(await tab.locator("#error").innerText(), /остановлено/);
    await p.locator(".session.active > summary .more").click();
    await p.getByRole("menuitem", { name: "Отключить" }).click();
    await tab.locator("#loginButton").waitFor();
    assert.equal(await tab.locator("#query").inputValue(), "");
    assert.equal(await tab.locator("#run").isDisabled(), true);
    await p.route("**/config", (route) =>
      route.fulfill({ json: { connection: "test:8001", readOnly: true } }),
    );
    await p.goto(api + "/?connection=test:8001");
    await tab.locator("#connect").click();
    await tab.locator("#mode[data-state=ok]").waitFor();
    await p.locator(".session.active > summary .more").click();
    assert.equal(await p.getByRole("menuitemcheckbox").count(), 0);
    await p.keyboard.press("Escape");
    assert.equal(await p.locator(".tab .lock").count(), 1);
    await run("forced");
    await tab.locator("tbody").waitFor();
    assert.deepEqual(requests.at(-1), ["test:8001", "forced", "true"]);
    await p.selectOption("#language", "en");
    await p.goto(api);
    await tab.locator("#run").waitFor();
    assert.equal(await p.locator("#language").inputValue(), "en");
    assert.equal(await tab.locator("#run").innerText(), "Run");
    assert.deepEqual(errors, []);
    console.log("Workspace browser checks passed");
  } finally {
    await browser.close();
  }
}
check().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
