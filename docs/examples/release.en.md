# CI/CD

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](release.md)

## Which failed check blocked the release?

The promotion edge owns a graph of checks for one release. Only failed mandatory checks block it. A failed optional lint job is excluded.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS src SET env = 'staging';
  CREATE NODE AS dst SET env = 'production';
  CREATE NODE AS buildjob SET job = 'build', state = 'passed', mandatory = true;
  CREATE NODE AS testjob SET job = 'integration', state = 'failed', mandatory = true;
  CREATE NODE AS lint SET job = 'lint', state = 'failed', mandatory = false;
  CREATE EDGE FROM src TO dst AS run SET release_id = 'v42';
  CREATE EDGE FROM buildjob TO testjob AS dep SET relation = 'precedes';
  ADD [run] >> (buildjob); ADD [run] >> (testjob); ADD [run] >> (lint); ADD [run] >> [dep];
  RETURN run
}
```

### 2. Query

```text
FROM EDGE AS run WHERE run.release_id = 'v42'
MATCH [run] >> (j)
WHERE j.mandatory = true AND j.state = 'failed'
RETURN j.job AS blocker
```

### 3. Result

| blocker |
| --- |
| integration |
