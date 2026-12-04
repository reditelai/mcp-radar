# Změny

Formát vychází z [Keep a Changelog](https://keepachangelog.com/cs/1.1.0/),
čísla verzí ze [Semantic Versioning](https://semver.org/lang/cs/).

## [Nevydáno]

První verze na vyzkoušení: novinky z kanálů RSS a Atom a z API (JSON, SPARQL).

- Nástroje `rd_next_pass`, `rd_get_item`, `rd_mark_seen`, `rd_check`, `rd_list_sources`.
- Config `system/radar.json`, stav vedle něj, klíče v `.miladka/secrets/radar/`.
- Limity dotazů na hostitele, nejvyšší počet položek na průchod, retence stavu.
- `rd_check` u webové stránky najde kanál webu, i když na něj stránka viditelně neodkazuje.
- Zpráva o zdroji ukazuje, kolik položek zdroj vrátil a kolik prošlo filtrem.

### Při aktualizaci

- První verze, nic se nemění.
