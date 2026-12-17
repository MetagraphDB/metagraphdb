# Магистральная сеть на 1 000 направлений

[Как устроена модель](twin.md) · [Пакетная запись](../write.md#пакетная-запись) · [English](#english)

У оператора 1 000 пар каналов. Для каждой пары в реестре записано, где проходят основной и резервный кабели. Выведем число направлений, которые потеряют оба пути при отключении моста.

В этой модели 1 000 городов соединены с центральным узлом. У каждого канала есть свой фрагмент с кабелем, переходом и ребром между ними. Две тысячи кабелей используют всего три перехода. Схема показывает два города из тысячи. Назовём их Севером (`city-0000`) и Востоком (`city-0001`).

![Оба северных канала идут по мосту. Восточный резерв проложен в тоннеле.](../brand/twin.png)

## English

Start a fresh [demo](../payment.md#english) and run the first block. Copy the four returned IDs into the Python 3 snippet in column order. Paste its JSON output into the Workspace parameters field. Run the batch once and clear the field. Each of the 2,000 circuit edges now contains a cable connected to one of three shared crossings.

The diagram shows two of the 1,000 destinations. North (`city-0000`) loses both circuits. East (`city-0001`) keeps its backup. The first read counts the cities that need a bypass. The second lists the first five. To test a different plan, start a fresh demo and replace the first pair `(bridge, bridge)` with `(bridge, rail)`. The count should drop from 250 to zero.

![North loses both circuits. East keeps its tunnel route.](../brand/twin.en.png)

## 1. Создайте общий узел связи и три перехода

Запустите [новую демобазу](../payment.md). Вставьте в Workspace первый запрос.

```text
WRITE {
  CREATE NODE AS hub SET site_id = 'HQ';
  CREATE NODE AS bridge SET access_point = 'Bridge';
  CREATE NODE AS tunnel SET access_point = 'Tunnel';
  CREATE NODE AS rail SET access_point = 'Rail';
  RETURN hub._id AS hub_id, bridge._id AS bridge_id,
         tunnel._id AS tunnel_id, rail._id AS rail_id
}
```

## 2. Подготовьте данные

Замените значения `hub, bridge, tunnel, rail` четырьмя GraphID из результата первого запроса в том же порядке. Запустите код в Python 3. Он печатает JSON для поля «Параметры» в Workspace.

```python
import json

hub, bridge, tunnel, rail = 'node-12:1', 'node-13:1', 'node-14:1', 'node-15:1'
pairs = [(bridge, bridge), (bridge, tunnel), (rail, bridge), (rail, tunnel)]
columns = [{"name": "code", "type": "QUERY_INPUT_TYPE_STRING"}]
columns += [{"name": k, "type": "QUERY_INPUT_TYPE_GRAPH_ID"}
            for k in ("hub", "primary_id", "backup_id")]
rows = []
for i in range(1000):
    a, b = pairs[i % len(pairs)]
    rows.append({"values": [{"stringValue": f"city-{i:04d}"},
                            {"graphId": hub}, {"graphId": a}, {"graphId": b}]})
params = {"routes": {"rowBatch": {"columns": columns, "rows": rows}}}
print(json.dumps(params))
```

## 3. Загрузите 1 000 пар каналов

Выполните блок с готовыми параметрами один раз. Каждая строка задаёт город и два пути от общего узла. Повторный запуск создаст новые объекты.

```text
WRITE FOR r IN $routes {
  LET origin = NODE(r.hub);
  LET first = NODE(r.primary_id);
  LET second = NODE(r.backup_id);
  CREATE NODE AS dest SET site_id = r.code;
  CREATE EDGE FROM origin TO dest AS a SET circuit = r.code, path_role = 'main';
  CREATE EDGE FROM origin TO dest AS b SET circuit = r.code, path_role = 'backup';
  CREATE NODE AS primaryCable SET fiber_role = 'main';
  CREATE NODE AS backupCable SET fiber_role = 'backup';
  CREATE EDGE FROM primaryCable TO first AS spanA SET link_kind = 'crosses';
  CREATE EDGE FROM backupCable TO second AS spanB SET link_kind = 'crosses';
  CREATE FRAGMENT FOR a AS fa;
  ADD primaryCable TO fa; ADD spanA TO fa; ADD first TO fa;
  CREATE FRAGMENT FOR b AS fb;
  ADD backupCable TO fb; ADD spanB TO fb; ADD second TO fb;
  RETURN dest.site_id AS city
}
```

## 4. Проверьте последствия отключения

Очистите поле «Параметры». Запрос проверяет, входит ли мост во фрагмент каждого канала. У каждого города ровно два канала с разными ролями. Если на мосту встречаются обе роли, город потеряет связь с центром.

```text
FROM EDGE AS link WHERE link.circuit IS NOT NULL
MATCH MEMBER NODE x IN FRAGMENT FRAGMENT_BY_ID(link._fragment)
WHERE x.access_point = 'Bridge'
WITH link.circuit AS city, COUNT(DISTINCT link.path_role) AS lost
GROUP BY city HAVING lost = 2
RETURN COUNT(*) AS disconnected
```

| disconnected |
| ---: |
| 250 |

Из каждых четырёх городов один использует мост дважды, два — один раз, ещё один обходится без моста. Значит, 250 городов теряют оба канала, 500 теряют один и 250 сохраняют оба.

## 5. Составьте список для переключения

Теперь пойдём от узла моста к фрагментам, в которые он входит. Владелец каждого фрагмента — ребро канала. Выведем первые пять городов, для которых нужно заранее проложить обходной путь. Чтобы получить весь список, уберите `LIMIT 5`.

```text
FROM NODE AS bridge WHERE bridge.access_point = 'Bridge'
MATCH FRAGMENT f CONTAINING bridge DIRECTLY
RETURN EDGE(f._owner).circuit AS city,
       COUNT(DISTINCT EDGE(f._owner).path_role) AS lost
GROUP BY city HAVING lost = 2
ORDER BY city
LIMIT 5
```

| city | lost |
| --- | ---: |
| city-0000 | 2 |
| city-0004 | 2 |
| city-0008 | 2 |
| city-0012 | 2 |
| city-0016 | 2 |

**Проверка плана работ.** В новой демобазе повторите опыт. В списке `pairs` замените первую пару `(bridge, bridge)` на `(bridge, rail)`. Так резервные кабели у этих 250 городов пройдут по железнодорожному переходу. Счётчик должен показать 0, а список городов будет пустым.

[Все модели](README.md) · [All models](README.en.md)
