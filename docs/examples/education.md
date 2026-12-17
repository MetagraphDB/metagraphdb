# Образование

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](education.en.md)

## В какие программы входит занятие по статистике?

Занятие входит в курс, а курс — в две программы. Поиск по иерархии возвращает курс на первом уровне и обе программы на втором.

### 1. Данные

Выполните блок один раз в демобазе.

```text
WRITE {
  CREATE NODE AS lesson SET lesson_id = 'stats-01';
  CREATE NODE AS course SET title = 'Статистика';
  CREATE NODE AS bio SET title = 'Биология';
  CREATE NODE AS econ SET title = 'Экономика';
  CREATE FRAGMENT FOR course AS f_course;
  ADD lesson TO f_course;
  CREATE FRAGMENT FOR bio AS f_bio;
  ADD course TO f_bio;
  CREATE FRAGMENT FOR econ AS f_econ;
  ADD course TO f_econ;
  RETURN course, bio, econ
}
```

### 2. Запрос

```text
FROM NODE AS lesson WHERE lesson.lesson_id = 'stats-01'
MATCH FRAGMENT f CONTAINING lesson TRANSITIVELY WITH DEPTH AS d
RETURN NODE(f._owner).title AS title, d AS nesting
ORDER BY nesting, title
```

### 3. Результат

| title | nesting |
| --- | --- |
| Статистика | 1 |
| Биология | 2 |
| Экономика | 2 |
