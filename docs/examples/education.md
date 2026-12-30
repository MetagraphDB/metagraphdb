# Образование

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](education.en.md)

## В какие программы входит занятие по статистике?

Занятие входит в курс, а курс — в две программы. Поиск по иерархии возвращает курс на первом уровне и обе программы на втором.

### 1. Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните блок записи один раз.

```text
WRITE {
  CREATE NODE AS lesson SET lesson_id = 'stats-01';
  CREATE NODE AS course SET title = 'Статистика';
  CREATE NODE AS bio SET title = 'Биология';
  CREATE NODE AS econ SET title = 'Экономика';
  ADD (course) >> (lesson);
  ADD (bio) >> (course);
  ADD (econ) >> (course);
  RETURN course, bio, econ
}
```

### 2. Запрос

```text
FROM NODE AS lesson WHERE lesson.lesson_id = 'stats-01'
MATCH (lesson) <<{1,2} (container) WITH DEPTH AS d
RETURN container.title AS title, d AS nesting
ORDER BY nesting, title
```

### 3. Результат

| title | nesting |
| --- | --- |
| Статистика | 1 |
| Биология | 2 |
| Экономика | 2 |
