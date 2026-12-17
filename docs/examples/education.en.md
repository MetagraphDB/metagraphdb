# Education

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](education.md)

## Which programs include a statistics lesson?

A lesson belongs to a course shared by two programs. A transitive lookup returns the course at depth one and both programs at depth two.

### 1. Sample data

Run this block once in the demo database.

```text
WRITE {
  CREATE NODE AS lesson SET lesson_id = 'stats-01';
  CREATE NODE AS course SET title = 'Statistics';
  CREATE NODE AS bio SET title = 'Biology';
  CREATE NODE AS econ SET title = 'Economics';
  CREATE FRAGMENT FOR course AS f_course;
  ADD lesson TO f_course;
  CREATE FRAGMENT FOR bio AS f_bio;
  ADD course TO f_bio;
  CREATE FRAGMENT FOR econ AS f_econ;
  ADD course TO f_econ;
  RETURN course, bio, econ
}
```

### 2. Query

```text
FROM NODE AS lesson WHERE lesson.lesson_id = 'stats-01'
MATCH FRAGMENT f CONTAINING lesson TRANSITIVELY WITH DEPTH AS d
RETURN NODE(f._owner).title AS title, d AS nesting
ORDER BY nesting, title
```

### 3. Result

| title | nesting |
| --- | --- |
| Statistics | 1 |
| Biology | 2 |
| Economics | 2 |
