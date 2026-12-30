# MetagraphDB model catalog

[Home](../../README.en.md) · [Deploy with Docker](../getting-started.en.md) · [Short MDB Query examples](../examples/README.en.md) · [Русский](README.md)

Each model includes a diagram, synthetic data and queries with expected results. The larger datasets use Python 3 to generate input for Workspace.

[Master data](mdm.en.md) · [Access](access.en.md) · [Knowledge graph](knowledge.en.md) · [Releases](release.en.md) · [Bird migration](biology.en.md) · [Social networks](social.en.md) · [Networks](#network-digital-twin)

<p align="center">
  <a href="mdm.en.md"><img src="../brand/card-mdm.en.png" width="400" alt="Master data. The pump node contains a casing, a seal and a motor. The motor contains linked PLM and ERP records with ratings of 30 and 31 kW."></a>
  <a href="access.en.md"><img src="../brand/card-access.en.png" width="400" alt="Access. The read edge contains two paths from the employee to the log, one direct and one through a group and a role."></a>
</p>

<p align="center">
  <a href="knowledge.en.md"><img src="../brand/card-knowledge.en.png" width="400" alt="Knowledge graph. The guide’s context contains an attribution edge. Inside it, the catalog cites an excerpt from volume A."></a>
  <a href="release.en.md"><img src="../brand/card-release.en.png" width="400" alt="Releases. The deployment edge from the registry to EU contains the orders build, which in turn contains a dependency on runtime:17."></a>
</p>

<p align="center">
  <a href="biology.en.md"><img src="../brand/card-biology.en.png" width="400" alt="Bird migration. Flight edges T1 and T3 contain routes from the lake to the coast and from the ridge to the marsh. Both include the same delta node."></a>
  <a href="social.en.md"><img src="../brand/card-social.en.png" width="400" alt="Social networks. The Studio and Lab nodes contain people. Mira contacts Lee in Research and Ari in Design. Sam contacts Ari only in Design."></a>
</p>

## Network digital twin

Two providers serve the same city. How can a single bridge repair take both links offline? Each link is an edge containing a graph of its physical route. Both routes include the same bridge node.

[![Both northern circuits cross the bridge. The eastern backup runs through a tunnel.](../brand/twin.en.png)](twin.en.md)

[Explore the four-city network](twin.en.md) · [Check redundancy across 2,000 circuits](backbone.en.md)
