# mcp-radar

An MCP server that watches news sources (public offices, legislation, software releases) and gives the assistant only what you have not seen yet. The assistant then decides, using your vault, what of it concerns you.

*[Česká verze: `README.md`](README.md) - the project is Czech-first, so the Czech README is the one kept in step with the code.*

**It is an add-on for [Miladka](https://miladka.cz)**, an AI assistant that runs in Claude Code on top of your vault, **and it runs only inside her**: the released server starts only from Miladka's add-on folder. The guide telling the assistant how to install the radar with you, choose sources and report news is in [`docs/pro-asistenta.md`](docs/pro-asistenta.md) (in Czech; the assistant reads it and talks to you in your language). Design and decisions are in [`SPEC.md`](SPEC.md).

## What it does

- RSS and Atom feeds, including feeds a website does not link visibly.
- Public APIs: REST with JSON and SPARQL.
- Remembers what you have seen and never reports anything twice.
- Reports on the days you choose: as a point of the morning brief, or as a separate message (chat, e-mail, WhatsApp).
- Keeps request limits, so public servers do not block it.

## Licence

[PolyForm Shield 1.0.0](LICENSE), copyright Evermind Technologies s.r.o. You may use, modify and share the code, just not in a product that competes with Miladka.
