# Writing a fact of the games

PMT learns most of a game's script language from the game's console dumps, its `.info` and `.md` doc
files, and its vanilla script files. The YAML files in `internal/facts` hold the facts those three
sources do not give PMT, or state wrongly, along with the wording PMT shows for checks and hover
cards.

## The files

| File | Holds |
|---|---|
| `shared.yaml` | Facts shared across all three games |
| `ck3.yaml`, `vic3.yaml`, `eu5.yaml` | Facts specific to one game, merged over `shared.yaml` |
| `pmt.yaml` | PMT's own checks, severities, topics, DDS formats, languages, and hover-card labels |

Every game-fact row carries its provenance in `by` (`doc`, `dump`, `log`, `wiki`, or `seen`),
either on the row itself or as a section default (`by:` above `rows:`), with an optional `doubt`
note. Rows sharing the same `name` (or `name`, `kind`, `owner_type`, and `colon` in `symbols` and
`functions`) merge `shared.yaml` first and the game's file second. Multiple keys sharing identical
properties may be listed once with `names: [...]`.

## Sections in `shared.yaml` and `<game>.yaml`

- `game`: game identity, launcher descriptor, Steam id and shared library, stages, dump and playset
  paths, mod folders, guide copy, and sample keys.
- `overlay` and `modes`: default winner rule, entry-mode folder, and entry-mode order.
- `localization`: localization winner rule and replace folders.
- `doc_types`: developer doc type names mapped to `value` specification strings.
- `databases`: database folders, inner paths, roles, override rules, aliases, and display metadata.
- `keys`: field expectations (`value`) and hover sentences (`prose`) by `database.field` path.
- `functions`, `patterns`, `nulls`, `symbols`: data-call argument types, title/description key
  patterns, empty sentinel words, and script constructs/list iterators/steps/generated symbols.
- `coats`: Coat of Arms atlas path, color keys, mask channels, layer blend recipes, cloth shading,
  and preview frame masks.
- `relations`, `pictures`, `firing_fields`: Almanac definition relations, icon/painting rules, and
  non-effect fields that fire events, on_actions, or decisions.

## Add or update a fact

1. Check the game's dumps, `.info`/`.md` doc files, and vanilla script files first. Add a row only
   when the game does not state the fact or states it wrongly.
2. Add the row to `shared.yaml` when it holds identically across CK3, Vic3, and EU5, or to the
   game's own `<game>.yaml` file otherwise, setting `by:` to its source (`doc`, `dump`, `log`,
   `wiki`, or `seen`).
3. Run the verification suite:

   ```sh
   task check
   ```

   `internal/facts/facts_test.go` verifies that every YAML section decodes with zero unknown fields,
   duplicate keys, or missing check definitions.
