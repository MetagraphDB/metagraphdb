# Музейные коллекции

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](museum.en.md)

## Какие работы художника показывали на выставке?

В экспозицию входят произведения разных авторов. Отобрав экспонаты, запрос переходит по их связям с художниками во всём каталоге. Вторая работа того же автора осталась в фондах.

### 1. Данные

Выполните блок один раз в демобазе.

```text
WRITE {
  CREATE NODE AS exhibit SET show_id = 'зима';
  CREATE NODE AS artist SET artist_id = 'A1';
  CREATE NODE AS other SET artist_id = 'A2';
  CREATE NODE AS x SET work_title = 'Река';
  CREATE NODE AS y SET work_title = 'Сад';
  CREATE NODE AS z SET work_title = 'Гавань';
  CREATE EDGE FROM x TO artist AS ax SET credit = 'художник';
  CREATE EDGE FROM y TO other AS ay SET credit = 'художник';
  CREATE EDGE FROM z TO artist AS az SET credit = 'художник';
  CREATE FRAGMENT FOR exhibit AS f_exhibit;
  ADD x TO f_exhibit; ADD y TO f_exhibit;
  RETURN exhibit
}
```

### 2. Запрос

```text
FROM NODE AS exhibit WHERE exhibit.show_id = 'зима'
MATCH MEMBER NODE art IN FRAGMENT FRAGMENT_BY_ID(exhibit._fragment)
MATCH (art)-[credit]->(author)
WHERE author.artist_id = 'A1'
RETURN art.work_title AS title
```

### 3. Результат

| title |
| --- |
| Река |
