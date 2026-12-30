# Social network analysis

[All models](README.en.md) · [Setup](../payment.en.md) · [MDB Query](../query.en.md) · [Русский](social.md)

Which project relies on Mira for every recorded exchange between Studio and Lab? Each project is an edge between the two organizations. Its fragment holds people and their exchanges. Both fragments share Mira’s node. Only Design includes Sam.

An analyst compares team membership and observed exchanges. Filtering out Mira’s outgoing messages leaves a Design contact between Sam and Ari. This is a snapshot of recorded interactions.

![Mira contacts Lee on Research and Ari on Design. Sam also contacts Ari on Design.](../brand/social.en.png)

## Sample data

Start the [demo and Workspace](../payment.en.md). Execute the write block once, then run each read query separately. All data is fictional.

```text
WRITE {
  CREATE NODE AS a SET org = 'Studio';
  CREATE NODE AS b SET org = 'Lab';
  CREATE NODE AS x SET person = 'Mira';
  CREATE NODE AS y SET person = 'Lee';
  CREATE NODE AS z SET person = 'Ari';
  CREATE NODE AS u SET person = 'Sam';
  CREATE NODE AS project SET program = 'Atlas';
  CREATE EDGE FROM a TO b AS p SET channel = 'Research';
  CREATE EDGE FROM a TO b AS q SET channel = 'Design';
  CREATE EDGE FROM x TO y AS e SET contact = 'review';
  CREATE EDGE FROM x TO z AS e2 SET contact = 'brief';
  CREATE EDGE FROM u TO z AS e3 SET contact = 'sync';
  ADD (a) >> (x);
  ADD (a) >> (u);
  ADD (b) >> (y);
  ADD (b) >> (z);
  ADD [p] >> (x);
  ADD [p] >> (y);
  ADD [p] >> [e];
  ADD [q] >> (x);
  ADD [q] >> (z);
  ADD [q] >> (u);
  ADD [q] >> [e2];
  ADD [q] >> [e3];
  ADD (project) >> [p];
  ADD (project) >> [q];
  RETURN a, b, p, q, project
}
```

## Who heard from Mira and why?

```text
FROM NODE AS person WHERE person.person = 'Mira'
MATCH (person)-[e]->(peer)
MATCH FRAGMENT f CONTAINING e DIRECTLY
RETURN peer.person AS colleague, e.contact AS contact
ORDER BY colleague
```

| colleague | contact |
| --- | --- |
| Ari | brief |
| Lee | review |

## Which projects retain exchanges from other senders?

```text
FROM EDGE AS e WHERE e.contact IS NOT NULL AND NODE(e._from).person <> 'Mira'
MATCH [e] << [container]
MATCH (srcNode)-[e]->(dstNode)
RETURN container.channel AS channel, srcNode.person AS sender,
       dstNode.person AS recipient
```

| channel | sender | recipient |
| --- | --- | --- |
| Design | Sam | Ari |

[All models](README.en.md) · [Fragments and nesting](../fragments.en.md) · [MDB Query](../query.en.md)
