# Změny

Formát vychází z [Keep a Changelog](https://keepachangelog.com/cs/1.1.0/),
čísla verzí ze [Semantic Versioning](https://semver.org/lang/cs/).

## [0.1.1] - 2026-12-10

Cron samostatného hlášení se obnovuje 28. den po založení místo 6. dne, protože aplikace Claude teď nechává pravidelné úlohy vypršet po 30 dnech.

- Návod pro asistenta: sekce Radar ve `.miladka/ulohy.md` nese datum „Obnovit nejpozději", údržba cronu v přehledu se řídí jím. Když `CronCreate` při založení ohlásí jinou lhůtu, obnova je 2 dny před ní.

### Při aktualizaci

- Jen u samostatného hlášení (`report.in` je `own`): do tabulky v sekci Radar ve `.miladka/ulohy.md` přidej sloupec „Obnovit nejpozději" s datem založení + 28 dní a v kroku přehledu „Údržba cronu" přepiš pravidlo pro cron radaru podle návodu (A7, bod 2). U hlášení v přehledu se nastavení nemění.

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
