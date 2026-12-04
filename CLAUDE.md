# MCP server Radar

MCP server, který hlídá zdroje novinek a asistentovi vrací jen nové položky.

**Plná specifikace je v `SPEC.md`.** Přečti si ji před první změnou v kódu. Tenhle soubor drží jen to, co se při psaní kódu snadno poruší.

## Zásady, které se snadno poruší

**1. Server nezná žádný konkrétní zdroj.** Zná jen druhy zdrojů (adaptéry v `internal/source`). Nic o e-Sbírce, ČÚZK ani jiném oboru do kódu; patří do configu uživatele nebo do příkladů v `SPEC.md`.

**2. Šetrnost drží kód.** Limity na hostitele, `max_items` a limit velikosti odpovědi se nesmí dát obejít z configu ani z nástroje. Každý nový požadavek na síť jde přes `Gate`.

**3. První průchod a změna zdroje nic nehlásí.** Jen označí, co je, jako viděné. Jinak uživatele zahltí historie.

**4. Chyba zdroje nemění, co bylo viděné.** A nevyřízené položky zůstávají, dokud je asistent neoznačí.

**5. Stav nesmí růst s délkou provozu.** Každý nový záznam ve stavu potřebuje retenci.

**6. Klíče nikam neutečou.** Hlavičky zdroje jen na hostitele zdroje, adresa ani klíč se nedostane do chybové zprávy, asistent klíče nečte.

**7. `stdout` je protokol MCP.** Logy jen na `stderr` (výjimka: vývojový přepínač `--pass`).

**8. Server běží jen v Miládce** (Karel 8. 10. 2026). Vydaná binárka (`-X main.release=yes` v `release.yml`) kontroluje při startu složku doplňků a `.miladka/VERSION` (`internal/config/miladka.go`). Kontrolu neodstraňuj, flag z `release.yml` nevyhazuj a README ani návod nesmí popisovat použití bez Miládky.

## Kde se staví a testuje

- Build a testy běží v GitHub Actions (`ci.yml`). Lokálně: Go z `go.mod`, `CGO_ENABLED=0`.
- Testy jen proti `httptest`. **Živé endpointy jen ručně a šetrně**, e-Sbírka po pár dotazech blokuje.

## Vydání verze

**Kontrolní seznam vydání je jeden pro všechny doplňky Miládky:** `miladka-vyvoj/CLAUDE.md`, pravidlo o doplňcích (na serveru `~/produkt/miladka-vyvoj/CLAUDE.md`). Přečti ho před každým vydáním a projdi ho celý. Pro tenhle doplněk navíc:

- **`id` v info kanálu** je `radar` - stejné, jaké návod zapisuje do `system/moduly-instalovane.json`. `release.yml` po vydání ověří, že ho `miladka.cz/moduly.json` hlásí.
- **Verze** je v `VERSION`, sekce v `CHANGELOG.md` a tag `vX.Y.Z`.
- **Do 1.0.0** se rozhraní může měnit, vždy s „Při aktualizaci".

## Konvence

- **Česky:** `README.md`, `SPEC.md`, tenhle soubor, chyby configu a zdrojů (asistent je tlumočí uživateli).
- **Anglicky:** kód, komentáře, názvy a popisy nástrojů, instrukce serveru.
- **Nástroje mají prefix `rd_`.**
