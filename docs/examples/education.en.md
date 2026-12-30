# Education

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](education.md)

## Which programs include a statistics lesson?

A lesson belongs to a course shared by two programs. A transitive lookup returns the course at depth one and both programs at depth two.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS lesson SET lesson_id = 'stats-01';
  CREATE NODE AS course SET title = 'Statistics';
  CREATE NODE AS bio SET title = 'Biology';
  CREATE NODE AS econ SET title = 'Economics';
  ADD (course) >> (lesson);
  ADD (bio) >> (course);
  ADD (econ) >> (course);
  RETURN course, bio, econ
}
```

### 2. Query

```text
FROM NODE AS lesson WHERE lesson.lesson_id = 'stats-01'
MATCH (lesson) <<{1,2} (container) WITH DEPTH AS d
RETURN container.title AS title, d AS nesting
ORDER BY nesting, title
```

### 3. Result

| title | nesting |
| --- | --- |
| Statistics | 1 |
| Biology | 2 |
| Economics | 2 |
