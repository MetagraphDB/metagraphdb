# Museums

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](museum.md)

## Which works by an artist appeared in the exhibition?

The query starts with exhibited works and follows authorship links in the wider collection. A second work by the artist is in storage.

### 1. Sample data

Run this block once in the demo database.

```text
WRITE {
  CREATE NODE AS exhibit SET show_id = 'winter';
  CREATE NODE AS artist SET artist_id = 'A1';
  CREATE NODE AS other SET artist_id = 'A2';
  CREATE NODE AS x SET work_title = 'River';
  CREATE NODE AS y SET work_title = 'Garden';
  CREATE NODE AS z SET work_title = 'Harbor';
  CREATE EDGE FROM x TO artist AS ax SET credit = 'artist';
  CREATE EDGE FROM y TO other AS ay SET credit = 'artist';
  CREATE EDGE FROM z TO artist AS az SET credit = 'artist';
  CREATE FRAGMENT FOR exhibit AS f_exhibit;
  ADD x TO f_exhibit; ADD y TO f_exhibit;
  RETURN exhibit
}
```

### 2. Query

```text
FROM NODE AS exhibit WHERE exhibit.show_id = 'winter'
MATCH MEMBER NODE art IN FRAGMENT FRAGMENT_BY_ID(exhibit._fragment)
MATCH (art)-[credit]->(author)
WHERE author.artist_id = 'A1'
RETURN art.work_title AS title
```

### 3. Result

| title |
| --- |
| River |
