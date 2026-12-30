# Software dependencies

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](dependencies.md)

## How did a library enter the build?

The `checkout` build contains direct and transitive dependencies. The path to `codec@1.2` goes through `client@3`. The other branch uses a different version.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS bundle SET artifact = 'checkout-linux';
  CREATE NODE AS app SET pkg = 'checkout';
  CREATE NODE AS client SET pkg = 'client@3';
  CREATE NODE AS other SET pkg = 'metrics@2';
  CREATE NODE AS lib SET pkg = 'codec@1.2';
  CREATE NODE AS newlib SET pkg = 'codec@2.0';
  CREATE EDGE FROM app TO client AS a SET kind = 'requires';
  CREATE EDGE FROM client TO lib AS b SET kind = 'requires';
  CREATE EDGE FROM app TO other AS c SET kind = 'requires';
  CREATE EDGE FROM other TO newlib AS e SET kind = 'requires';
  ADD (bundle) >> (app); ADD (bundle) >> (client); ADD (bundle) >> (other); ADD (bundle) >> (lib); ADD (bundle) >> (newlib); ADD (bundle) >> [a]; ADD (bundle) >> [b]; ADD (bundle) >> [c]; ADD (bundle) >> [e];
  RETURN bundle
}
```

### 2. Query

```text
FROM NODE AS build WHERE build.artifact = 'checkout-linux'
MATCH (build) >> (app)
WHERE app.pkg = 'checkout'
MATCH (app)-[a]->(via)-[b]->(lib)
WHERE lib.pkg = 'codec@1.2'
RETURN via.pkg AS dependency
```

### 3. Result

| dependency |
| --- |
| `client@3` |
