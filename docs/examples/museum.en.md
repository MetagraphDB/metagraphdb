# Museums

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](museum.md)

## Which works by an artist appeared in the exhibition?

The query starts with exhibited works and follows authorship links in the wider collection. A second work by the artist is in storage.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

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
  ADD (exhibit) >> (x); ADD (exhibit) >> (y);
  RETURN exhibit
}
```

### 2. Query

```text
FROM NODE AS exhibit WHERE exhibit.show_id = 'winter'
MATCH (exhibit) >> (art)
MATCH (art)-[credit]->(author)
WHERE author.artist_id = 'A1'
RETURN art.work_title AS title
```

### 3. Result

| title |
| --- |
| River |
