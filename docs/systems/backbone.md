# Магистральная сеть на 1 000 направлений

[Все модели](README.md) · [Запуск](../payment.md) · [MDB Query](../query.md) · [Малая модель](twin.md) · [Пакетная запись](../write.md#пакетная-запись) · [English](backbone.en.md)

У оператора 1 000 пар каналов. Для каждой пары в реестре записано, где проходят основной и резервный кабели. Выведем число направлений, которые потеряют оба пути при отключении моста.

В этой модели 1 000 городов соединены с центральным узлом. У каждого канала есть свой фрагмент с кабелем, переходом и ребром между ними. Две тысячи кабелей используют всего три перехода. Схема показывает два города из тысячи. Назовём их Севером (`city-0000`) и Востоком (`city-0001`).

![Оба северных канала идут по мосту. Восточный резерв проложен в тоннеле.](../brand/twin.png)

## 1. Создайте общий узел связи и три перехода

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните каждый блок записи один раз, затем запускайте запросы чтения по отдельности. Для генерации входных данных нужен Python 3 со стандартной библиотекой.

```text
WRITE {
  CREATE NODE AS hub SET site_id = 'Центр';
  CREATE NODE AS bridge SET access_point = 'Мост';
  CREATE NODE AS tunnel SET access_point = 'Тоннель';
  CREATE NODE AS rail SET access_point = 'Железная дорога';
  RETURN hub._id AS hub_id, bridge._id AS bridge_id,
         tunnel._id AS tunnel_id, rail._id AS rail_id
}
```

## 2. Подготовьте данные

Замените значения `hub, bridge, tunnel, rail` четырьмя GraphID из результата первого запроса в том же порядке. Запустите код в Python 3. Он печатает JSON для поля «Параметры» в Workspace.

```python
import json

hub, bridge, tunnel, rail = 'node-1:1', 'node-2:1', 'node-3:1', 'node-4:1'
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
  CREATE EDGE FROM origin TO dest AS a SET circuit = r.code, path_role = 'основной';
  CREATE EDGE FROM origin TO dest AS b SET circuit = r.code, path_role = 'резервный';
  CREATE NODE AS primaryCable SET fiber_role = 'основной';
  CREATE NODE AS backupCable SET fiber_role = 'резервный';
  CREATE EDGE FROM primaryCable TO first AS spanA SET link_kind = 'пересекает';
  CREATE EDGE FROM backupCable TO second AS spanB SET link_kind = 'пересекает';
  ADD [a] >> (primaryCable); ADD [a] >> [spanA]; ADD [a] >> (first);
  ADD [b] >> (backupCable); ADD [b] >> [spanB]; ADD [b] >> (second);
  RETURN dest.site_id AS city
}
```

## 4. Проверьте последствия отключения

Очистите поле «Параметры». Запрос проверяет, входит ли мост во фрагмент каждого канала. У каждого города ровно два канала с разными ролями. Если на мосту встречаются обе роли, город потеряет связь с центром.

```text
FROM EDGE AS link WHERE link.circuit IS NOT NULL
MATCH [link] >> (x)
WHERE x.access_point = 'Мост'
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
FROM NODE AS bridge WHERE bridge.access_point = 'Мост'
MATCH (bridge) << [container]
RETURN container.circuit AS city,
       COUNT(DISTINCT container.path_role) AS lost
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

**Проверка плана работ.** Повторите в отдельной пустой базе. В списке `pairs` замените первую пару `(bridge, bridge)` на `(bridge, rail)`. Так резервные кабели у этих 250 городов пройдут по железнодорожному переходу. Счётчик должен показать 0, а список городов будет пустым.

[Все модели](README.md) · [Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md)
