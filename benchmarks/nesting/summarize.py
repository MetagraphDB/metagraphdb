"""Generate measurements.md from the completed JSONL series, including repeats."""
import json
import sys
from pathlib import Path
from statistics import median

DATA = Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).parent / "results"
NAMES = {
    "mix": "Смесь, насыщение",
    "fixed": "Смесь, 600 + 200",
    "samewrite": "Смесь, старый MOVE",
    "first": "Один узел, LIMIT 1",
    "direct": "Поиск ребра-владельца",
    "up": "Предок до 3 уровней",
    "edges": "Вложенные рёбра, 32 ID",
    "wide": "Все узлы, 1 024 ID",
    "tree": "Обход 1–3, COUNT",
    "widefixed": "Все узлы, 250 + 200",
    "treefixed": "Обход 1–3, 100 + 200",
    "edgesfixed": "Вложенные рёбра, 600 + 200",
    "hot": "Общая пара, чтение + запись",
    "move": "Разные пары, только MOVE",
    "hotmove": "Общая пара, только MOVE",
}


def load(name):
    return [json.loads(line) for line in (DATA / name).read_text().splitlines()]


runs = load("runs.jsonl")
for extra in ("controls.jsonl", "repeat/runs.jsonl", "fixed/runs.jsonl"):
    if (DATA / extra).exists():
        runs.extend(load(extra))
NAMES = {key: name for key, name in NAMES.items() if any(r["Case"] == key for r in runs)}
paired = "Variant" in runs[0]
timed = [r for r in runs if r.get("WriteStages")]
if not (DATA / "alloc.jsonl").exists():
    alloc = []
elif paired:
    alloc = [dict(r, Variant=variant)
             for variant, name in (("before", "before-alloc.jsonl"), ("after", "alloc.jsonl"))
             for r in load(name) if r["New"]]
else:
    alloc = load("alloc.jsonl")


def is_new(row):
    if "Variant" in row:
        return row["Variant"] == "after"
    return row.get("NewRead", row.get("New"))


def values(case, metric, series=runs):
    return [
        [metric(r) for r in series if r["Case"] == case and is_new(r) == new]
        for new in (False, True)
    ]


def pair(case, metric, series=runs):
    return [median(v) for v in values(case, metric, series)]


def fmt(number, digits=0):
    return f"{number:,.{digits}f}".replace(",", " ").replace(".", ",")


def duo(nums, digits=0):
    return " → ".join(fmt(x, digits) for x in nums)


def diff(nums):
    a, b = nums
    if abs(b / a - 1) < 0.0005:
        return "≈0%"
    text = f"{b/a:.1f}×" if b/a > 3 else f"{100*(b-a)/a:+.1f}%"
    return text.replace(".", ",")


def table(columns, rows):
    print("| " + " | ".join(columns) + " |")
    print("|---|" + "---:|" * (len(columns) - 1))
    for line in rows:
        print("| " + " | ".join(line) + " |")



def speed(op):
    rows = []
    for case, name in NAMES.items():
        qps = pair(case, lambda r: r[op]["QPS"])
        if not qps[0]:
            continue
        p50 = pair(case, lambda r: r[op]["P50us"]/1000)
        p99 = pair(case, lambda r: r[op]["P99us"]/1000)
        rows.append([name, duo(qps), diff(qps), duo(p50, 3), duo(p99, 2), diff(p99)])
    table(["Сценарий", "Запросов/с", "Δ скорости", "p50, мс", "p99, мс", "Δ p99"], rows)


def memory():
    rows = []
    for case, name in NAMES.items():
        rss = pair(case, lambda r: r["Peak"]["RSS"]/2**20)
        heap = pair(case, lambda r: r["Peak"]["Heap"]/2**20)
        gc = pair(case, lambda r: r["GC"]/r["Elapsed"])
        rate = pair(case, lambda r: r["Bytes"]/2**20/r["Elapsed"])
        rows.append([name, duo(rss, 1), duo(heap, 1), duo(rate, 1), duo(gc, 1)])
    table(["Сценарий", "Пик RSS, МиБ", "Пик кучи, МиБ", "Аллокации, МиБ/с", "GC/с"], rows)
    if not alloc:
        return
    print("\n## Аллокации изолированной операции\n")
    rows = []
    for case, name in NAMES.items():
        if not any(r["Case"] == case for r in alloc):
            continue
        size = pair(case, lambda r: r["BytesPerOp"]/1024, alloc)
        objs = pair(case, lambda r: r["ObjectsPerOp"], alloc)
        work = pair(case, lambda r: r["Work"], alloc)
        rows.append([name, duo(size, 1), diff(size), duo(objs), duo(work) if work[0] else "—"])
    table(["Операция", "КиБ на запрос", "Δ байтов", "Объектов на запрос", "Работа по PROFILE"], rows)


def timing():
    print("\n## Время публикации и планировщик\n")
    print("Только прогоны с `--timing`. Все задержки приведены в мс. "
          "Допуск входит в публикацию. Перцентили отдельных фаз не складываются. "
          "Для планировщика указана верхняя граница интервала p99 по всему процессу.\n")
    rows = []
    for case, name in NAMES.items():
        if not any(r["Case"] == case for r in timed):
            continue
        def phase(key):
            return duo(pair(case, lambda r: r["WriteStages"][key + "P99us"] / 1000, timed), 2)
        sched = duo(pair(case, lambda r: r["SchedulerP99UpperUs"] / 1000, timed), 2)
        retries = duo(sum(v) for v in values(case, lambda r: r["WriteStages"]["Retries"], timed))
        rows.append([name, phase("Execute"), phase("Publication"), phase("Admission"),
                     phase("CommitWait"), sched, retries])
    table(["Сценарий", "Исполнение", "Публикация", "Допуск", "CommitWait", "Планировщик", "Повторы записи"], rows)


def spread():
    rows = []
    for case, name in NAMES.items():
        def bounds(op):
            samples = values(case, lambda r: r[op]["P99us"]/1000)
            return " → ".join(f"{fmt(min(v),1)}–{fmt(max(v),1)}" for v in samples)

        def total(op, key):
            return duo(sum(v) for v in values(case, lambda r: r[op][key]))

        read = case not in ("move", "hotmove")
        rows.append([name, total("Read", "Count") if read else "—", total("Write", "Count"),
                     bounds("Read") if read else "—", bounds("Write"), total("Write", "Aborted")])
    table(["Сценарий", "Чтений", "Записей", "p99 чтения, мс", "p99 записи, мс", "Aborted"], rows)


if __name__ == "__main__":
    print("# Измерения MDB Query 0.13\n")
    if timed:
        print("Слева исходная версия, справа версия с ограничением одновременных обходов. "
              "Показаны медианы прогонов. [Методика и выводы](balance.md)\n")
    elif paired:
        print("Слева до оптимизаций, справа после. Обе версии используют операторы вложенности. "
              "Показаны медианы прогонов. [Методика и выводы](p0.md)\n")
    else:
        print("Слева прежний синтаксис, справа новый. Показаны медианы прогонов. "
              "Для скорости лучше больше, для задержки и памяти лучше меньше. "
              "[Методика и выводы](README.md)\n")
    print("## Чтение\n")
    speed("Read")
    print("\n## Запись\n")
    speed("Write")
    print("\n## Память процесса под нагрузкой\n")
    memory()
    if timed:
        timing()
    print("\n## Диапазон p99 и суммарное число успешных операций по всем повторам\n")
    spread()
