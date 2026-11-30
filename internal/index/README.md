# index

[Architecture](../../docs/ARCHITECTURE.md) › [Engine](../../docs/ARCHITECTURE.md#the-engine) › index

The index records what a scan found in the files of an install or of a workspace's mods: every definition, reference
and localization message, with lookups by name. It decides which definition the game keeps when several compete, and it
lists what fires what and what links to what. The rules it applies to the scan, to which copy the game keeps, to what
fires what and to what links what, and what it does with input that breaks them, are its package doc, in
[index.go](index.go).

What a database is and how it matches names is [lang](../lang/README.md)'s. Which file the game reads at a path
is decided by the mounts of [files](../files/README.md), which an index embeds, so their `Files`, `FindLoaded` and
`IsLoaded` are the index's own.

**Uses** [files](../files/README.md), [game](../game/README.md), [jomini](../jomini/README.md),
[lang](../lang/README.md), [loc](../loc/README.md), [texture](../texture/README.md) · **Used by** the
[workspace](../../services/workspace/README.md) service, which builds and holds it, and the services that read it:
[lsp](../../services/lsp/README.md), [almanac](../../services/almanac/README.md), [draw](../../services/draw/README.md),
[health](../../services/health/README.md), [wiki](../../services/wiki/README.md),
[steam](../../services/steam/README.md) and [search](../../services/search/).

## Two indexes

An open workspace has two indexes, and the mods' stands on the install's:

```mermaid
flowchart TD
  installFiles["The install's mounts,<br/>from files.Mount"] -->|Scan| installIndex["The install's index"]
  installIndex -.->|saved as a gob| cache[("Cache")]
  cache -.->|LoadIndex| installIndex
  modFiles["The mods' roots,<br/>mounted on the install's"] -->|ScanMods| modsIndex["The mods' index"]
  installIndex -->|its occurrences, and copies of its tables| modsIndex
  changed["A file changed on disk"] -->|Clone, then ScanFiles| modsIndex
  installIndex --> lookup["A lookup"]
  modsIndex --> lookup
```

## Evidence

Measured on the three installs: the names each install defines, outside the localization, by why the game keeps the
copy `FindKept` returns.

| | CK3 | Vic3 | EU5 |
|---|---|---|---|
| names | 230,387 | 94,697 | 182,585 |
| a lone copy | 228,751 | 93,837 | 167,432 |
| every copy merges | 1,297 | 644 | 14,750 |
| the last by file name | 239 | 134 | 381 |
| the first by file name | 1 | 2 | 19 |
| lower in the load order | 0 | 0 | 1 |
| a file at the same path hides the copy that would win | 79 | 80 | 0 |
| an entry mode | 0 | 0 | 0 |
| open: copies share the highest priority | 20 | 0 | 0 |
| open: an entry mode where the database takes none | 0 | 0 | 2 |
| files the game does not read, all shadowed | 103 | 117 | 84 |

- The scan hashes 8,784 of CK3's 52,641 files, 6,350 of Vic3's 28,213 and 8,043 of EU5's 58,637: the rest are
  pictures, meshes, sounds and the other languages' localization. Two scans of one install give the same hashes in all
  three.
- In EU5, 16 of the first copies have copies merged in by `INJECT:`, 22 in all, which the DLCs write into the game's
  genes, government reforms and laws. No install writes an entry mode that creates a definition or takes another
  copy's place, so those rules come from the Vic3 and EU5 wikis alone.
- No install has a `replace_path`, so no copy wins by `replace` and no file is dropped.

## Files

| file | what it holds |
|---|---|
| `index.go` | The package doc, and the index and its parts: occurrences, tables, sites and postings, and what a site points at. |
| `scan.go` | Scanning an install, scanning the mods on top of it, rescanning changed files, and loading the cache. |
| `lookup.go` | Lookups by name: what a reference resolves to, what uses a name, what a database defines, and every defined key by database. |
| `icons.go` | The file a texture value names: a path, or an icon's name in the folders the game's defines name, the folder of the definition's database first and each read through its overrides file; and a define's value, which the scan keeps. |
| `combine.go` | What the game keeps: the winning definition of a name, found by [lang](../lang/README.md)'s rule over the copies in files the game reads, and kept for each name with several copies until the next scan. |
| `starts.go` | EU5's start setups: the files each start reads, and which copies of a start's names a reference sees. |
| `translation.go` | The game's localization in a second language, scanned once on an install's index and cached by language, and the message the game shows for a key. |
| `problems.go` | The problems of a walked file that need every file: a name nothing defines, a text written twice or missing, a required key no copy writes, an entry mode with nothing to act on, a priority tie and an unknown data call. `ListProblems` returns them with the ones the walk recorded. |
| `fires.go` | What fires what, and the rule that marks a reference as firing, with the fields it lists. |
| `links.go` | What links what: the rows of the links each game writes between goods, buildings, production methods and technologies, the rule that marks a reference as a link, and the links of a definition. |

## Terms

- **Index**: what a scan found in one list of files, with the postings that answer lookups by name.
- **Occurrence**: the stored form of one definition, reference or message.
- **Start**: one of EU5's start setups, the folder a bookmark names; kept where a bookmark the game keeps names it.
- **Site**: a handle to one occurrence: a file's position and the occurrence's position in it.
- **Role**: what an occurrence does with its name: defines it, refers to it or localizes it.
- **Defined key**: a name some file of the index defines in a database, or a localization key under
  `lang.Localization`. `ListDefinedKeys` lists them by database, which is what a new version of the game may add or
  remove, each with a hash of its script definitions' text without white space (`Occurrence.Hash`), which is
  what a new version may change; a table's row and a localization key have none.
- **Hash**: the SHA-256 of a file's bytes, which the scan takes of each script, GUI, font, GFX, table and
  localization file it reads, into the file's `Hash`.
- **Table**: the interned texts of one kind, each given one ordinal.
- **Posting**: one group of occurrences: those of one role in one database.
- **Winner**: the definition the game keeps when several share a name, and why. The reason and the cause are
  [lang](../lang/README.md)'s.
- **Unsettled**: the reason of a winner where no source says which copy the game keeps.
- **Fire**: one firing: a source, a target, the reference that names the target, and the scripted effects between.
- **Link**: one tie between two definitions, in the direction its relation reads: a source, a target, where it is
  written, and how its amount is written.
- **Relation**: what a link says of its two ends: a level, a part, a good consumed, a good produced, a boost, what a
  need gives, an employment, an unlock, a requirement, an era, a resource or an access.
- **Spelled name**: a name written inside a key, as `trade_good_wood` in CK3's `trade_good_wood_production_add`. The
  scan makes a reference for it, which find references and rename leave out.

Measured on the three installs, the 64 link rows each read at least one link on their game: CK3's 20 rows, Vic3's 30
and EU5's 14. The scan took 2.54 s, 0.85 s and 1.74 s before the links were marked and 2.59 s, 0.87 s and 1.83 s after.
No CK3 file writes a `_production_flat` key outside a need or names an innovation under a building's `is_enabled`, and
no Vic3 file defines the company categories that `unlocking_company_categories` names, so no row reads those.
