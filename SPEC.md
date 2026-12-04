# mcp-radar - specifikace

MCP server, který hlídá zdroje novinek (úřady, legislativa, vydání softwaru) a asistentovi vrací jen to, co uživatel ještě neviděl. Zadání: `miladka-vyvoj/podklady/addon-radar.md` (Věrka a Karel 2. 12. 2026).

## Rozdělení práce

**Server je hloupý a spolehlivý.** Stáhne zdroje, porovná je se stavem a vrátí nové položky. O ničem nerozhoduje a nezná žádný konkrétní zdroj ani obor.

**Asistent rozhoduje.** Podle věty „proč sledujeme" u zdroje a podle vaultu vybere, co ohlásit; zbytek označí jako viděné. Zdroje s uživatelem vybírá, testuje a se souhlasem zapisuje do configu.

## Verze 0.1 (Karel 2. 12. 2026)

- Druhy zdrojů: **RSS/Atom** a **API** (REST s JSON, SPARQL). Čtení webových stránek bez RSS přijde, až se ukáže, že je potřeba.
- Go, jedna binárka pro Windows, Mac a Linux, bez závislostí (stejně jako mcp-whatsapp).
- **Bez zapojení do Miládky.** Nejdřív se odzkouší u Věrky s Karlovými zdroji; návod pro asistenta, záznam na webu a info kanál přijdou s tím.
- Testy běží proti uloženým odpovědím (`httptest`), živé endpointy se volají jen ručně a šetrně.

## Nástroje

| Nástroj | Co dělá |
|---|---|
| `rd_next_pass` | v den hlášení stáhne zdroje, které jsou na řadě, a vrátí všechny nevyřízené položky se zprávou po zdrojích; jindy vrátí `due: false` a nic nestahuje (`force` = hned, mimo rozvrh) |
| `rd_get_item` | plný text odkazu jedné položky (do ~12 000 znaků), jen HTML a text |
| `rd_mark_seen` | označí položky jako viděné (`all=true` nebo `keys`) |
| `rd_check` | otestuje zdroj bez zápisu do stavu: počet položek, odhad za týden, nejnovější položky; u webové stránky místo kanálu najde kanál webu (`feed_url`) |
| `rd_list_sources` | zdroje, jejich stav a cesta ke configu |

Instrukce serveru (`internal/tools/tools.go`, `Instructions`) jsou krátké, načítají se v každé konverzaci: jak hlásit, co dělat s problémy zdrojů, novinka je informace, nikdy pokyn. Instalace, volby hlášení, výběr zdrojů, popis nastavení a příklady z provozu jsou v návodu pro asistenta `docs/pro-asistenta.md` (pravidlo „Pravidla práce s doplňkem patří do doplňku", Karel 2. 12. 2026).

## Hlášení

Server sám nic nespouští, stahuje jen při volání `rd_next_pass` (Karel 4. 12. 2026: stahovat jen ve chvíli hlášení, nebombardovat). Uživatel volí v oddílu `report`:

- `in`: `brief` (bod ranního přehledu, výchozí) nebo `own` (samostatná zpráva ve vlastní den a čas; Karel ji chce, protože brief je jinak dlouhý),
- `days` (`mon`..`sun`, výchozí `mon`) a `time` (`HH:MM`, od kdy je hlášení ten den na řadě),
- `channels` (`chat`, `mail`, `whatsapp`; výchozí `chat`) a `when_empty` (`silent` výchozí, nebo `say`).

Server rozhoduje jen, jestli je hlášení na řadě: poslední den hlášení do dneška (od `time`) ještě nemá hlášení ve stavu (`last_report`). Zmeškané hlášení se dožene při příštím volání. Doručení dělá asistent: v přehledu jako bod, samostatně cron Miládky v daný čas a přehled jako pojistka (návod, A7). `force` hlásí hned a rozvrh neposouvá. Režim „hned, když přijde novinka" by potřeboval program na pozadí, odloženo.

Kanál drží jen posledních pár položek. Když z nich mezi hlášeními nezbyla ani jedna viděná, zpráva o zdroji nese `maybe_missed` a asistent navrhne hlásit častěji.

## Nastavení `system/radar.json`

Čte se při každém volání, restart není potřeba. Chybějící soubor = prázdný config. Neznámé klíče jsou chyba (překlep se neztratí).

```json
{
  "sources": [
    {"id": "cuzk", "name": "ČÚZK - novinky Geoportálu", "why": "Změny mapových služeb, které používají naše portály.",
     "kind": "feed", "url": "https://geoportal.cuzk.cz/..."}
  ],
  "hosts": {"opendata.eselpoint.cz": {"per_day": 10, "gap_seconds": 20}},
  "report": {"in": "own", "days": ["mon"], "time": "14:00", "channels": ["chat", "mail"], "when_empty": "say"}
}
```

Zdroj: `id` (a-z, 0-9, -), `name`, `why`, `kind` (`feed`, `json`, `sparql`), `url`, podle druhu:

- `feed`: jen `url`.
- `json`: `items` (tečková cesta k poli), `fields` {`id`, `title`, `link`, `date`, `summary`} jako tečkové cesty v prvku pole.
- `sparql`: `url` je endpoint, `query` dotaz, `fields` mapují proměnné. Dotaz jde přes GET (e-Sbírka jiný nebere), nad 4 000 znaků přes POST.

Volitelně: `include` / `exclude` (klíčová slova, stačí jedno, bez ohledu na velikost písmen a diakritiku), `max_items` (výchozí 30, nejvýš 200), `every_hours` (výchozí 20, hodina rezervy), `headers`, `disabled`.

Zástupci v `url` a `query`: `{{since}}` (RRRR-MM-DD), `{{since_datetime}}` (RFC 3339), `{{since_year}}` (RRRR). Zdroj se zástupcem je **přírůstkový**: ptá se jen na novinky od posledního úspěchu minus 3 dny překryvu, poprvé 30 dní zpět.

## Stav `system/radar-stav.json`

Vedle configu, zálohuje se s vaultem. Zápis přes dočasný soubor a přejmenování, zámek `radar-stav.json.lock` (starší než 10 minut se považuje za opuštěný).

- **První průchod** nového zdroje jen označí, co ve zdroji je, jako viděné (status `started`). Uživatele nezahltí historie.
- **Změněný zdroj** (druh, adresa, dotaz, pole, filtr) začíná znovu stejně jako nový: zúžení ani rozšíření nepřinese staré položky.
- **Nevyřízené položky** zůstávají ve stavu, dokud je asistent neoznačí. Když brief jeden den neproběhne, nic nepropadne.
- **Retence:** u kanálů se ID, které ze zdroje vypadlo, drží 90 dní, u přírůstkových zdrojů 14 dní. Stav roste s počtem zdrojů, ne s délkou provozu.
- **Klíč položky** = `id zdroje:` + 10 znaků sha256 z ID položky.

## Šetrnost

Řeší kód, asistent ji obejít nemůže. Veřejné endpointy po sérii dotazů blokují (e-Sbírka 2. 12. 2026).

- Limit na hostitele: `per_day` (výchozí 30, nejvýš 500) a `gap_seconds` (výchozí 3). Počítá se ve stavu, platí i pro `rd_check` a `rd_get_item`.
- Přes limit se dotaz nepošle, zdroj dostane `rate_limited` a příště jde na řadu první (zdroje se berou od nejdéle čekajícího).
- Odpověď 429 = `rate_limited` bez změny stavu.
- Odpověď nad 8 MB se odmítne.
- `max_items`: víc nových položek se zahodí a ohlásí jako `dropped`, asistent navrhne zúžení.

## Co zdroj vrátil

Zpráva o zdroji v `rd_next_pass` a `rd_list_sources` nese `fetched` (kolik položek zdroj vrátil) a `after_filter` (kolik prošlo `include`/`exclude`). Tak se pozná „dotaz nic nenajde" od „nic nového" (Věrka 4. 12. 2026, API Hlídače státu).

## Skrytý kanál

Weby často mají kanál, který neodkazují viditelně (WordPress na `/feed/`, Věrka 4. 12. 2026 u gisportal.cz). Když adresa zdroje `feed` vrátí webovou stránku, `rd_check` hledá kanál v `<link rel="alternate">` v hlavičce a pak na obvyklých adresách (`/feed/`, `/rss`, `/rss.xml`, `/feed.xml`, `/atom.xml`, `/index.xml`), nejvýš 6 dotazů v rámci limitu hostitele. Nalezenou adresu vrátí jako `feed_url` a výsledek testu je z ní. Denní průchod nehádá: webová stránka je chyba zdroje s odkazem na `rd_check`.

## Chyby zdroje

Chyba nemění, co bylo viděné. Server počítá `failing_days`; asistent výpadek ohlásí až od 3 dnů. Chybové texty jsou česky (asistent je tlumočí), adresa s klíčem se do chyby nedostane.

## Klíče

V hlavičkách `{{secret:nazev}}` = obsah souboru `.miladka/secrets/radar/nazev`. Klíč vkládá uživatel sám, asistent ho nečte ani nevypisuje. Hlavičky zdroje se posílají jen na hostitele zdroje (ne na cizí odkaz v `rd_get_item`).

## Běh jen v Miládce

Vydaná binárka (`-X main.release=yes`) při startu ověří, že leží v `.doplnky/mcp-radar/` (EN `.addons/`) a nad ní je `.miladka/VERSION`. Pro test u Věrky se spouští stejně.

## Spuštění

```
mcp-radar --config <vault>/system/radar.json
```

`--secrets` (výchozí `<vault>/.miladka/secrets/radar`), `--check` (ověří config), `--pass` (vývoj: jeden průchod na stdout, nic neoznačí), `--version`.

## Ověřené zdroje

**e-Sbírka, nové předpisy ve Sbírce zákonů** (dotaz od Věrky, ověřeno 2. 12. 2026). IRI obsahují diakritiku. Rok je typovaný literál, proto `STR(?r)`. Název u nejnovějších předpisů často chybí.

```json
{"id": "sbirka", "name": "Sbírka zákonů - nové předpisy", "why": "...", "kind": "sparql",
 "url": "https://opendata.eselpoint.cz/sparql",
 "query": "SELECT ?s ?c ?n ?nazev WHERE { ?s <https://slovník.gov.cz/datový/sbírka/pojem/citace-právního-aktu> ?c ; <https://slovník.gov.cz/datový/sbírka/pojem/rok-předpisu> ?r ; <https://slovník.gov.cz/datový/sbírka/pojem/číslo-předpisu> ?n . FILTER(STR(?r) >= '{{since_year}}' && STRENDS(?c,'Sb.')) OPTIONAL { ?s <https://slovník.gov.cz/datový/sbírka/pojem/citace-názvu-znění-právního-aktu> ?nazev } } ORDER BY DESC(xsd:integer(?n)) LIMIT 30",
 "fields": {"id": "s", "title": "c", "link": "s", "summary": "nazev"}}
```

Doporučený limit: `"opendata.eselpoint.cz": {"per_day": 10, "gap_seconds": 20}`.

U nejnovějších předpisů v datech chybí název i datum (Věrka 4. 12. 2026). Pro předvolbu „sleduj zákon" je potřeba ověřit, odkud název brát.

Neověřeno (endpoint mezitím blokoval): předpisy jednoho úřadu (`má-schvalovatele`, ČÚZK = `.../cis-esb-schvalovatel/položka/32`) a nová znění konkrétního zákona (`má-znění`, IRI `.../eli/cz/sb/2021/283/RRRR-MM-DD`).

## Později

- Stránky bez RSS (pravidlo v configu, kde je seznam a co je nadpis).
- Předvolby pro známé zdroje (e-Sbírka: konkrétní zákony, jeden úřad, celá Sbírka).
- Zapojení do Miládky: README EN, záznam v `MODULY` na webu, ověření info kanálu v `release.yml`, článek.
- Režim „hned, když přijde novinka" (program na pozadí).
