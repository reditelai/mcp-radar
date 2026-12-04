# Změny

Formát vychází z [Keep a Changelog](https://keepachangelog.com/cs/1.1.0/),
čísla verzí ze [Semantic Versioning](https://semver.org/lang/cs/).

## [0.1.0] - 2026-12-04

První verze: hlídá novinky z kanálů RSS a Atom a z veřejných API (JSON, SPARQL) a Miládka z nich hlásí, co se uživatele týká.

- Nástroje `rd_next_pass`, `rd_get_item`, `rd_mark_seen`, `rd_check`, `rd_list_sources`.
- Config `system/radar.json`, stav vedle něj, klíče v `.miladka/secrets/radar/`.
- Limity dotazů na hostitele, nejvyšší počet položek na průchod, retence stavu.
- `rd_check` u webové stránky najde kanál webu, i když na něj stránka viditelně neodkazuje.
- Zpráva o zdroji ukazuje, kolik položek zdroj vrátil a kolik prošlo filtrem.
- Rozvrh hlášení (`report`): v ranním přehledu, nebo samostatně ve vlastní den a čas, kanály a co když nic není. Mimo den hlášení radar nic nestahuje.
- Varování `maybe_missed`, když kanál mezi hlášeními mohl něco ztratit.
- Návod pro asistenta `docs/pro-asistenta.md`, kratší instrukce serveru.

### Při aktualizaci

- První verze, nic se nemění.
