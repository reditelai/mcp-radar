# mcp-radar

MCP server, který hlídá zdroje novinek (úřady, legislativa, vydání softwaru) a asistentovi vrátí jen to, co jsi ještě neviděl. Co z toho se tě týká, posoudí asistent podle tvého vaultu.

*[English version: `README.en.md`](README.en.md)*

**Je to doplněk [Miládky](https://miladka.cz)**, AI asistentky, která běží v Claude Code nad tvým vaultem, **a běží jen v ní**: vydaný server se spustí jen ze složky doplňků Miládky. Návod pro asistenta, jak s tebou radar nainstalovat, vybrat zdroje a hlásit novinky, je v [`docs/pro-asistenta.md`](docs/pro-asistenta.md). Stavba a rozhodnutí jsou v [`SPEC.md`](SPEC.md).

## Co umí

- Kanály RSS a Atom, i ty, na které web viditelně neodkazuje.
- Veřejná API: REST s JSON a SPARQL (třeba e-Sbírka).
- Pamatuje si, co jsi viděl, a nic neohlásí dvakrát.
- Hlásí ve dny, které si vybereš: jako bod ranního přehledu, nebo samostatnou zprávou (chat, mail, WhatsApp).
- Drží limity dotazů, aby ho veřejné servery nezablokovaly.

## Licence

[PolyForm Shield 1.0.0](LICENSE), autorská práva Evermind Technologies s.r.o. Kód smíš používat, upravovat i sdílet, jen ne v produktu, který konkuruje Miládce.
