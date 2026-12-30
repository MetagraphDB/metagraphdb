# Указатель MDB Query 0.13

[Справочник по разделам](query.md) · [Точная грамматика](metagraph-query.ebnf) · [Диагностика](query-profile.md#коды-ошибок) · [English](query-index.en.md)

В указателе разные формы одной команды ведут к собственным правилам. Например, `COLLECT(x)` агрегирует входные строки, а `COLLECT { … }` вычисляет подзапрос. Для поиска по названию используйте **Ctrl+F** или поиск по странице на телефоне.

[A](#a) · [B](#b) · [C](#c) · [D](#d) · [E](#e) · [F](#f) · [G](#g) · [H](#h) · [I](#i) · [K](#k) · [L](#l) · [M](#m) · [N](#n) · [O](#o) · [P](#p) · [R](#r) · [S](#s) · [T](#t) · [U](#u) · [W](#w) · [Y](#y)

## Знаки и поля

| Запись | Раздел |
|---|---|
| `>>`, `<<` | [Вложенность](fragments.md#стрелки-вложенности) · [Запись](write.md#запись-вложенных-объектов) |
| `//`, `'…'`, `\`, `\uXXXX` | [Комментарии и строки](query.md#литералы-и-комментарии) |
| `$name` | [Параметр запроса](query-parameters.md) |
| `.`, `_id`, `_from`, `_to`, `_fragment`, `_owner`, `_properties` | [Поля объектов](read.md#системные-поля) |
| `+`, `-`, `*`, `/`, `%` | [Арифметика](query-expressions.md#арифметика) |
| `=`, `<>`, `!=`, `<`, `<=`, `>`, `>=` | [Сравнения](query-predicates.md#сравнения) |
| `(n)-[e]->(m)`, `(n)<--(m)`, `:Type` | [Направления и имена](paths.md#направленные-шаблоны) и [типизация](paths.md#типы-узлов-и-рёбер) |
| `--`, `-[e]-`, `{min,max}` | [Направление и глубина пути](query-paths.md#направление-и-глубина) |
| `[a,b]`, `{key:x}` | [Списки и словари](query-lambdas.md#списки-и-словари) |
| `(FROM …)` | [Скалярный подзапрос](query-subqueries.md#scalar-и-круглые-скобки) |

## A

[`ABS`](query-expressions.md#abs-и-round) · [`ACYCLIC`](query-paths.md#acyclic) · [`ADD TYPE`](query-types.md#назначить-или-снять-явный-тип) · [`ADD … TO`](write.md#изменение-состава) · [`ALL`](query-lambdas.md#any-all-none-и-single) · [`ALL SHORTEST PATHS`](query-paths.md#shortest-и-all-shortest) · [`ALTER POLICY`](query-access.md#публикация-и-отзыв) · [`ALTER SERVICE ACCOUNT`](query-access.md#пользователи-и-роли) · [`ALTER USER`](query-access.md#пользователи-и-роли) · [`AND`](query-predicates.md#логика-и-неизвестный-результат) · [`ANY`](query-lambdas.md#any-all-none-и-single) · [`AS`](query.md#имена-и-области-видимости) · [`ASC`](query-results.md#order-by) · [`AVG`](query-aggregation.md#sum-и-avg)

## B

[`BETWEEN`](query-predicates.md#between) · [`BOOL`](attribute-types.md#строки-байты-и-логические-значения) · [`BOUNDARY_EDGES`](query-fragments.md#граница-и-подграф) · [`BYTES`](attribute-types.md#строки-байты-и-логические-значения)

## C

[`CALL`](query-subqueries.md#call) · [`CASCADE`](write.md#удаление) · [`CASE WHEN THEN ELSE END`](query-expressions.md#case) · [`CHECK`](query-catalog.md#check) · [`COALESCE`](query-expressions.md#coalesce) · [`COLLECT { … }`](query-subqueries.md#collect-в-фигурных-скобках) · [`COLLECT(x)`](query-aggregation.md#collect) · [`COMMON_ANCESTORS`](query-fragments.md#глубина-и-цепочки) · [`CONTAINING`](fragments.md#обратный-поиск) · [`CONTAINS`](query-predicates.md#поиск-по-строкам) · [`CONTAINS ALL`](query-sets.md#contains-all) · [`CONTAINS ANY`](query-sets.md#contains-any-и-intersects) · [`CONTAINS EXACTLY`](query-sets.md#contains-exactly) · [`CONTAINS NONE`](query-sets.md#contains-none) · [`CONTAINS PATTERN`](query-fragment-patterns.md#contains-pattern) · [`COPY`](query-writes.md#copy) · [`COST`](query-paths.md#функции-пути) · [`COUNT { MATCH … }`](paths.md#подсчёт-совпадений) · [`COUNT(*)`](query-aggregation.md#count) · [`COUNT(DISTINCT_x)`](query-aggregation.md#count) · [`COUNT(x)`](query-aggregation.md#count) · [`CREATE CONSTRAINT`](query-catalog.md#ограничения-для-свойств) · [`CREATE DOMAIN`](query-access.md#права-на-данные) · [`CREATE EDGE`](write.md#создание-узлов-и-рёбер) · [`CREATE FRAGMENT`](write.md#владение-и-включения) · [`CREATE FUNCTION`](query-catalog.md#create-function) · [`CREATE NODE`](write.md#создание-узлов-и-рёбер) · [`CREATE POLICY`](query-access.md#публикация-и-отзыв) · [`CREATE ROLE`](query-access.md#пользователи-и-роли) · [`CREATE SERVICE ACCOUNT`](query-access.md#пользователи-и-роли) · [`CREATE TYPE`](query-types.md#create-type) · [`CREATE USER`](query-access.md#пользователи-и-роли) · [`CREATE VIEW`](query-catalog.md#create-view) · [`CYCLE`](query-paths.md#cycle)

## D

[`DATE`](attribute-types.md#дата-и-время) · [`DATETIME`](attribute-types.md#дата-и-время) · [`DAY`](query-expressions.md#дата-и-время) · [`DECIMAL`](attribute-types.md#числа) · [`DEGREE`](query-paths.md#степень-вершины) · [`DELETE`](write.md#удаление) · [`DESC`](query-results.md#order-by) · [`DIRECTLY`](fragments.md#обратный-поиск) · [`DISTINCT`](query-results.md#distinct) · [`DISTINCT(xs)`](query-lambdas.md#distinct-и-list_distinct) · [`DROP CONSTRAINT`](query-catalog.md#drop) · [`DROP DOMAIN`](query-access.md#публикация-и-отзыв) · [`DROP FUNCTION`](query-catalog.md#drop) · [`DROP POLICY`](query-access.md#публикация-и-отзыв) · [`DROP ROLE`](query-access.md#пользователи-и-роли) · [`DROP SERVICE ACCOUNT`](query-access.md#пользователи-и-роли) · [`DROP TYPE`](query-catalog.md#drop) · [`DROP USER`](query-access.md#пользователи-и-роли) · [`DROP VIEW`](query-catalog.md#drop) · [`DURATION`](attribute-types.md#дата-и-время)

## E

[`EACH WHERE`](query-paths.md#each-where) · [`EDGE`](read.md#node-edge-и-fragment) · [`EDGE(id)`](read.md#поиск-по-graphid) · [`EDGES`](query-paths.md#функции-пути) · [`ENDS WITH`](query-predicates.md#поиск-по-строкам) · [`ENTITIES`](read.md#entities) · [`EXCEPT`](query-pipeline.md#union-union-all-intersect-и-except) · [`EXISTS`](query-subqueries.md#exists-и-not-exists) · [`EXISTS { IN FRAGMENT … }`](query-fragment-patterns.md#вложенный-match) · [`EXISTS { MATCH … }`](paths.md#проверка-существования) · [`EXPLAIN`](query-profile.md#explain) · [`EXPLAIN ACCESS`](query-access.md#диагностика) · [`EXPLAIN ANALYZE`](query-profile.md#profile-и-explain-analyze) · [`EXPLAIN WRITE`](query-profile.md#план-записи) · [`EXPLICIT`](query-types.md#create-type) · [`EXPOSE`](query-access.md#публикация-и-отзыв)

## F

[`FALSE`](query.md#литералы-и-комментарии) · [`FILTER`](query-lambdas.md#filter-и-map) · [`FLATTEN`](query-lambdas.md#flatten) · [`FLOAT`](attribute-types.md#числа) · [`FLOAT64`](attribute-types.md#числа) · [`FOR`](write.md#владение-и-включения) · [`FRAGMENT`](read.md#node-edge-и-fragment) · [`FRAGMENT(id)`](read.md#поиск-по-graphid) · [`FRAGMENT_BY_ID(id)`](read.md#поиск-по-graphid) · [`FRAGMENT_CHAIN`](query-fragments.md#глубина-и-цепочки) · [`FRAGMENT_CYCLE`](query-fragments.md#проверка-циклов) · [`FRAGMENT_OCCURRENCES`](fragments.md#потомки-и-вхождения) · [`FROM`](read.md#источники) · [`FROM TYPE`](query-types.md#from-type) · [`FROM VIEW`](query-catalog.md#create-view)

## G

[`GRANT`](query-access.md#права-на-данные) · [`GRAPH_ID`](attribute-types.md#graphid) · [`GROUP BY`](query-aggregation.md#group-by)

## H

[`HAS_FRAGMENT_CYCLE`](query-fragments.md#проверка-циклов) · [`HAS_PROPERTY`](query-predicates.md#наличие-свойства) · [`HAVING`](query-aggregation.md#having) · [`HOUR`](query-expressions.md#дата-и-время)

## I

[`IF EXISTS`](query-writes.md#условные-изменения-и-словари) · [`IF NOT EXISTS`](query-writes.md#условные-изменения-и-словари) · [`IN`](query-predicates.md#in) · [`IN (FROM …)`](query-subqueries.md#in-и-not-in) · [`IN FRAGMENT`](fragments.md#поиск-внутри-фрагмента) · [`IN HIERARCHY OF`](fragments.md#потомки-и-вхождения) · [`INCOMING_EDGES`](query-fragments.md#граница-и-подграф) · [`INT`](attribute-types.md#числа) · [`INT64`](attribute-types.md#числа) · [`INTERSECT`](query-pipeline.md#union-union-all-intersect-и-except) · [`INTERSECTS`](query-sets.md#contains-any-и-intersects) · [`IN_DEGREE`](query-paths.md#степень-вершины) · [`IS MISSING`](query-predicates.md#наличие-свойства) · [`IS NOT MISSING`](query-predicates.md#наличие-свойства) · [`IS NOT NULL`](query-predicates.md#наличие-свойства) · [`IS NOT TYPE`](query-types.md#is-type) · [`IS NULL`](query-predicates.md#наличие-свойства) · [`IS TYPE`](query-types.md#is-type) · [`IS_SUBSET`](query-fragments.md#проверка-отношений)

## K

[`KEY`](query-writes.md#создание-по-ключу)

## L

[`LENGTH`](query-expressions.md#length) · [`LET`](write.md#обращение-к-существующим-объектам) · [`LIKE`](query-predicates.md#like) · [`LIMIT`](query-results.md#limit-и-offset) · [`LIST_DISTINCT`](query-lambdas.md#distinct-и-list_distinct) · [`LOGIN`](query-access.md#вход-и-контекст) · [`LOGOUT`](query-access.md#вход-и-контекст) · [`LOWER`](query-expressions.md#lower-и-upper)

## M

[`MAP`](query-lambdas.md#filter-и-map) · [`MATCH`](paths.md#направленные-шаблоны) · [`MATCH (n:T)`](paths.md#типы-узлов-и-рёбер) · [`MATCH MEMBER`](fragments.md#прямой-состав) · [`MATCH в WRITE`](query-writes.md#как-обновить-каждую-цель-один-раз) · [`MATCH … ADD TYPE`](query-writes.md#назначение-и-снятие-типа-по-выборке) · [`MATCH … REMOVE TYPE`](query-writes.md#назначение-и-снятие-типа-по-выборке) · [`MAX`](query-aggregation.md#min-и-max) · [`MAX DEPTH`](fragments.md#потомки-и-вхождения) · [`MEMBER`](fragments.md#прямой-состав) · [`MEMBERS`](fragments.md#прямой-состав) · [`MEMBER_DIFFERENCE`](query-fragments.md#сравнение-прямых-составов) · [`MEMBER_INTERSECTION`](query-fragments.md#сравнение-прямых-составов) · [`MEMBER_SYMMETRIC_DIFFERENCE`](query-fragments.md#сравнение-прямых-составов) · [`MEMBER_UNION`](query-fragments.md#сравнение-прямых-составов) · [`MERGE`](query-writes.md#создание-по-ключу) · [`METAGRAPH`](read.md#metagraph) · [`MIN`](query-aggregation.md#min-и-max) · [`MINUTE`](query-expressions.md#дата-и-время) · [`MONTH`](query-expressions.md#дата-и-время) · [`MOVE`](query-writes.md#move)

## N

[`NESTED IN`](fragments.md#потомки-и-вхождения) · [`NODE`](read.md#node-edge-и-fragment) · [`NODE(id)`](read.md#поиск-по-graphid) · [`NODES`](query-paths.md#функции-пути) · [`NONE`](query-lambdas.md#any-all-none-и-single) · [`NOT`](query-predicates.md#логика-и-неизвестный-результат) · [`NOT EXISTS`](query-subqueries.md#exists-и-not-exists) · [`NOT IN`](query-predicates.md#in) · [`NOT NULL`](query-catalog.md#not-null) · [`NULL`](attribute-types.md#null-и-nullable) · [`NULLABLE`](attribute-types.md#null-и-nullable) · [`NULLIF`](query-expressions.md#nullif)

## O

[`OCCURRENCE`](fragments.md#потомки-и-вхождения) · [`OF TYPE`](query-types.md#of-type) · [`OFFSET`](query-results.md#limit-и-offset) · [`ON`](query-catalog.md#ограничения-для-свойств) · [`OPTIONAL MATCH`](query-pipeline.md#match-и-optional-match) · [`OR`](query-predicates.md#логика-и-неизвестный-результат) · [`ORDER BY`](query-results.md#order-by) · [`ORDER BY и курсор`](query-results.md#продолжение-по-ключу) · [`OUTGOING_EDGES`](query-fragments.md#граница-и-подграф) · [`OUT_DEGREE`](query-paths.md#степень-вершины) · [`OVERLAPS`](query-fragments.md#проверка-отношений)

## P

[`PROFILE`](query-profile.md#profile-и-explain-analyze)

## R

[`REDUCE`](query-lambdas.md#reduce) · [`REGEX`](query-predicates.md#regex) · [`REMOVE TYPE`](query-types.md#назначить-или-снять-явный-тип) · [`REMOVE свойство`](write.md#удаление-свойства) · [`REMOVE … FROM`](write.md#изменение-состава) · [`REQUIRE`](query-catalog.md#ограничения-для-свойств) · [`RETURN`](query-results.md#return) · [`RETURN DISTINCT`](query-results.md#distinct) · [`REVOKE`](query-access.md#пользователи-и-роли) · [`REWIRE`](query-writes.md#rewire) · [`ROUND`](query-expressions.md#abs-и-round) · [`rowBatch`](write.md#пакетная-запись)

## S

[`SAME_MEMBERS`](query-fragments.md#проверка-отношений) · [`SCALAR`](query-subqueries.md#scalar-и-круглые-скобки) · [`SECOND`](query-expressions.md#дата-и-время) · [`SET`](write.md#несколько-свойств-в-одной-команде) · [`SHORTEST`](query-paths.md#shortest-и-all-shortest) · [`SHORTEST PATH`](query-paths.md#shortest-и-all-shortest) · [`SHOW CONSTRAINTS`](query-catalog.md#просмотр-схемы) · [`SHOW AVAILABLE DOMAINS`](query-access.md#вход-и-контекст) · [`SHOW CURRENT DOMAIN`](query-access.md#вход-и-контекст) · [`SHOW CURRENT PRIVILEGES`](query-access.md#вход-и-контекст) · [`SHOW CURRENT ROLES`](query-access.md#вход-и-контекст) · [`SHOW CURRENT USER`](query-access.md#вход-и-контекст) · [`SHOW DOMAINS`](query-access.md#диагностика) · [`SHOW EFFECTIVE PRIVILEGES`](query-access.md#диагностика) · [`SHOW EXPOSURES`](query-access.md#диагностика) · [`SHOW FUNCTIONS`](query-catalog.md#просмотр-схемы) · [`SHOW GRANTS`](query-access.md#диагностика) · [`SHOW INCOMING EXPOSURES`](query-access.md#диагностика) · [`SHOW POLICIES`](query-access.md#диагностика) · [`SHOW PROPERTIES`](query-catalog.md#show-properties) · [`SHOW PROPERTIES EDGE`](query-catalog.md#show-properties) · [`SHOW PROPERTIES NODE`](query-catalog.md#show-properties) · [`SHOW ROLES`](query-access.md#диагностика) · [`SHOW SCHEMA`](query-catalog.md#просмотр-схемы) · [`SHOW TYPES`](query-catalog.md#просмотр-схемы) · [`SHOW USERS`](query-access.md#диагностика) · [`SHOW VIEWS`](query-catalog.md#просмотр-схемы) · [`SINGLE`](query-lambdas.md#any-all-none-и-single) · [`SIZE`](fragments.md#проверка-и-подсчёт) · [`STARTS WITH`](query-predicates.md#поиск-по-строкам) · [`STRING`](attribute-types.md#строки-байты-и-логические-значения) · [`SUBGRAPH`](query-fragments.md#subgraph) · [`SUBSET OF`](query-sets.md#subset-of-и-отрицание) · [`SUM`](query-aggregation.md#sum-и-avg)

## T

[`TRAIL`](query-paths.md#trail) · [`TRANSITIVELY`](fragments.md#обратный-поиск) · [`TRUE`](query.md#литералы-и-комментарии) · [`TYPE свойства`](query-catalog.md#type) · [`TYPEOF`](query-fragments.md#от-участников-к-связям) · [`TYPES`](query-types.md#types)

## U

[`UNEXPOSE`](query-access.md#публикация-и-отзыв) · [`UNION`](query-pipeline.md#union-union-all-intersect-и-except) · [`UNION ALL`](query-pipeline.md#union-union-all-intersect-и-except) · [`UNIQUE`](query-catalog.md#unique) · [`UNWIND`](query-pipeline.md#unwind) · [`UPDATE`](write.md#несколько-свойств-в-одной-команде) · [`UPPER`](query-expressions.md#lower-и-upper)

## W

[`WALK`](query-paths.md#walk) · [`WEIGHT BY`](query-paths.md#поиск-по-весу) · [`WHERE`](query-predicates.md#where) · [`WITH`](query-pipeline.md#with) · [`WITH DEPTH`](fragments.md#потомки-и-вхождения) · [`WITH MEMBERS`](write.md#владение-и-включения) · [`WITH MEMBERS { … }`](query-writes.md#выборка-для-состава-фрагмента) · [`WRITE`](write.md#блок-write) · [`WRITE FOR`](write.md#пакетная-запись)

## Y

[`YEAR`](query-expressions.md#дата-и-время)

[К началу указателя](#указатель-mdb-query-013) · [Все разделы языка](query.md)
