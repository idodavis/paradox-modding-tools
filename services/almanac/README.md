# almanac

[Architecture](../../docs/ARCHITECTURE.md) › [Services](../../docs/ARCHITECTURE.md#the-services) › almanac

The almanac service answers the Almanac page: what a definition of the game is tied to, drawn as one canvas of nodes and
edges, with the detail of a node and the lists the page offers. It keeps nothing between calls.

It reads no rule of the games on its own. What fires what, which copy of a name the game keeps and which definitions
a key links are the [index](../../internal/index/README.md)'s. What a statement means is
[lang](../../internal/lang/README.md)'s walk. A definition's title, picture and painting, a text as one line and a
script value as a number are the [workspace](../workspace/README.md) session's. Almanac chooses what to draw of a
subject, words its amounts and conditions, and sends the page an answer it renders as it comes. The rules every
answer keeps are in the package's doc.

**Uses** [files](../../internal/files/README.md), [game](../../internal/game/README.md),
[index](../../internal/index/README.md), [jomini](../../internal/jomini/README.md),
[lang](../../internal/lang/README.md), [loc](../../internal/loc/README.md), [lsp](../lsp/README.md),
[workspace](../workspace/README.md) · **Used by** [mcp](../mcp/README.md).

## One answer for every canvas

```mermaid
flowchart TD
  subject["A node's id, database:name"] --> kept["The copy the game keeps"]
  kept --> what{"What it is"}
  what -->|"event, on_action, decision,<br/>message, scripted effect"| reach["reach.go: what fires it<br/>and what it fires"]
  what -->|"good, category"| good["reach.go: what produces it<br/>and what consumes it"]
  what -->|"building, production method"| building["building.go: the line,<br/>its methods, its goods"]
  what -->|"technology"| tree["tree.go: its tree"]
  reach & good & building & tree --> canvas(["Canvas"])
```

`BuildCanvas` answers every subject with a `Canvas`: the nodes, each with its distance from the subject and the drawn
node one step nearer, and the edges between them. The page lays it out; the answer has no coordinates.

- **An event's canvas** follows the index's firings both ways, a step at a time, to the filter's depth and limit.
  A kind the filter leaves out is passed through, but a firer of a kind it cannot choose, as a Vic3 journal entry,
  is drawn: nothing is known to fire it. A node past the fanout folds into a `more:` node, firers that come round a
  loop into a `loop:` node, and a firing back into its own chain is a `back:` marker. Each edge carries its delay and the blocks the firing sits in, with
  their conditions in words.
- **A good's canvas** has the building lines that produce it on the left, with the goods they consume one step
  further out, and the lines and needs that consume it on the right. A side of more than twelve draws a node for each widest
  group, which the filter's `Expand` opens. A heading over each column comes as a `Column`. A category of goods
  has its goods as its `Members`.
- **A building's canvas** is the first level of its line, with the line as a table (`Line`): a column for each
  level, a row for each thing the levels say, the production method groups and what the picked methods come to
  against the first ones. A CK3 line's Needs band says how many times each need can be met, and keeps a need's row
  only where its levels differ or a cell names its times. The goods it consumes and produces stand beside it as pills, a CK3 need's edge with
  the conditions every need of its good on the line shares, and the technologies that unlock it in a column of their
  own, one step further out. They are those of the whole line, or of one level: the filter's `Level`, else the
  subject where it is a later level.
- **A technology's canvas** is its tree: every technology with what it requires, gives and unlocks, the game's
  trees and eras, and how many technologies the subject needs and leads to. CK3's innovations require nothing of
  each other, so its trees come together as one grid. An EU5 age draws the advances every country can have, those
  of the subject's own audience and those of the audience the filter picks. An EU5 advance stands in the tree its
  first requirements lead back to; one that requires none and writes `in_tree_of` stands in that advance's tree
  (32 advances, a key the game's readme leaves out).

`BuildDetail` gives one node's detail: the facts under its name, what it gives, its texts by the conditions that
choose them, what it fires and what fires it, every link it has, the modifiers set on it, the game rules it reads,
the copy it replaces and its script. A building's detail also carries the line of that one level. A description the
definition does not write is the one the game builds from its name.

Two things come from the rest of the game and from no link row. A `checks` link runs from each definition whose
script names the node. The modifiers built on the node's name, or on the name of what it is part of, two steps up,
are its `Modified` groups: the node's own, then one for each group a key is built through, nearest first. Each
modifier is in the game's words, with the least and the most it is set to and its sources, the strongest first.
Measured: Vic3 979 modifiers on 184 nodes, CK3 165 on 84, EU5 231 on 84. A modifier the index reads as a link, as a
production method's `goods_input_grain_add`, is that link and no modifier; the same key set elsewhere, as a Vic3
combat unit's upkeep, is one. A data call in a text carries what it puts there in plain words (`loc.Segment.Meaning`,
from `workspace.Session.ExplainCall`).

## Lists

`ListCatalogs` names the open game's catalogs, the tabs of the page's browser, each in the game's word, with its
first row's picture and what its rows are drawn as, so a subject shows its tab. `ListCatalog` answers one tab as
sections, at most two levels of headings: every heading with its count, its mods and its picture, and rows only under
the headings asked for, those that hold the subject and, with a query, each one a match stands under. A heading is
asked for by its key, the ids of the headings down to it, since one heading, as an era, stands under several others.
Nothing is kept between answers: every tab answers in at most 125 ms on the three installs. `ListOwnSubjects` lists
what the workspace's mods define. `FindSubjects` is the agent's search over everything Almanac draws. `Defaults` is
the filter a canvas starts with.

## Words and numbers

A canvas says amounts and conditions the way the game does, and each is worded once, in Go.

- A text is the one line a player reads (`workspace.Session.FlattenText`). A part the game fills in at run time is
  an ellipsis.
- A number is written with a comma between each three digits and two decimals at most. Several amounts of one
  fact are a range, as "60–465"; a share of what is produced is a signed percentage. A time in days is said in
  years, months or days.
- A Vic3 production method's amount below zero takes away from what the other groups give, so it lowers the least
  of a range by the most its group takes away.
- A modifier is named and formatted as the game's own format for it says.
- A condition is its trigger in words, with the operator as the language's word and a negating block said as
  "not". A tooltip the script gives stands for the block it explains.
- A key a CK3 building's block or need is written under is what the index holds at it: the definitions that grant a
  parameter, the definition the key names, a government key's own text, or else the key and its value in words. A
  `not_` key says "not".
- A CK3 building's block is titled by the building tooltip's own header, `BUILDING_EFFECT_<place>_HEADER`, as "This
  County". What a met need gives is headed `BUILDING_TRADE_GOOD_NEED`, "Supplied with 10 Alcohol", or
  `BUILDING_TRADE_GOOD_REPEATING_NEED`, "For every 10 Alcohol", for a need met more than once. A need only imports
  meet ends in `BUILDING_NEED_IMPORTS_ONLY`.

## What the games write, measured

The rows Almanac reads beside its functions were measured on the installs of the three games:

- A plain fact is a key at the top of a definition, said by its key in words. `factRows` holds the keys the games'
  own notes document for a good, a building, an era and a group.
- A group written as a plain value has no definition: Vic3's and EU5's `category` of a good, CK3's `type` of a
  district and `group` of an innovation, Vic3's `category` of a technology (`writtenGroups`).
- The browser's headings are the game's own groups. CK3 lists a trade good under the one category that writes
  `need = yes`: 13 categories, the 7 goods alone in theirs under "In a category of their own", and the 5 wider
  categories as rows under "Wider categories". It lists 974 buildings, a line once, under their districts, the 76
  domicile buildings under their 7 domicile types (`allowed_domicile_types`) and 3 under "In no district"; the six
  that only draw a holding's walls (`is_graphical_background = yes`) are left out. CK3's innovations (Civic 46,
  Cultural and Regional 59, Military 28) and Vic3's technologies (Military 58, Production 57, Society 64) stand under
  their group alone, by era and then in the game's order. EU5's advances stand under their age, then their audience,
  the advances every country can have first. Events stand under their folder, then their namespace: CK3 96 folders and 536
  namespaces, Vic3 14 and 379, EU5 17 and 414.
- A scripted effect's canvas draws what calls it, found as the detail's "Referenced by" finds it. Called by nothing the
  canvas draws, and so drawn alone: CK3 637 of 4,735 scripted effects, Vic3 344 of 1,382, EU5 213 of 582.
- Only EU5's advances are for an audience. An advance's `potential` names a country, a culture or a religion,
  itself or through a scripted trigger; one that names nobody stands under "Other conditions".
- Where a good is found: CK3 lists the counties under each good, and for the other two games the places that name
  the good are counted (`foundPlaces`).
- A modifier key is built on a definition's name (`modifierOwners`). Vic3: 54 of 122 buildings
  (`building_rye_farm_throughput_add`, set by 494 sources), 25 building groups, every good, every pop type. CK3: no
  building; 5 holdings (`castle_holding_build_gold_cost`), which a building takes through its district, 31
  districts, every trade good and 34 categories. EU5: 39 of 501 building types (`allow_<name>`,
  `<name>_max_level`), no building category, every good and pop type. A key belongs to the longest name it holds.
- Only CK3's buildings write their effects in blocks and needs under keys. Of those keys, a parameter and its `not_`
  form (6,187 statements) name `common.parameter`, a dynasty perk (4) its perk, and a terrain (537) and a potential
  trade good (484) are references through CK3's building declaration. A government key (1,940) or `government_flag`
  (31) names nothing: 1,921 have the game's own text, and the rest are said in words.
- A kind of definition belongs to a family by the words of what it is called (`families`). Of the kinds named
  around the boards' subjects in the three games, only CK3's GUI `type` has none.

Whether a later game version adds a key these tables lack is not known; a key no row names is not shown.

## Files

| file | what it holds |
|---|---|
| `almanac.go` | The service, the canvas's types, `BuildCanvas` and `Defaults`, and what a node says of its definition. |
| `reach.go` | The walk from a subject: an event's firings with their folds and loops, and what produces and consumes a good. |
| `building.go` | A building's canvas: its line as a table, its production methods and what the picked ones come to, and a CK3 line's needs. |
| `tree.go` | A technology's tree: the trees and eras, what each technology requires, and whom an EU5 advance is for. |
| `conditions.go` | A trigger in words, what a CK3 building's block or need holds under, and a firing's blocks, delay and weight. |
| `amounts.go` | What a definition gives, and how a number, a range, a modifier and a time are worded. |
| `detail.go` | `BuildDetail`: a node's facts, texts, links, modifiers, game rules and script. |
| `catalogs.go` | The browser's tabs and their headings, the search, and what the mods define. |

## Terms

- **Subject**: the definition a canvas is about, by its node's id.
- **Node**: one definition on a canvas or in a list, or a node that stands for several: a fold, a group or a
  loop's marker.
- **Edge**: one firing or one link between two nodes.
- **Family**: the group of kinds the page colors a node by, as politics for a law and a journal entry.
- **Filter**: what a canvas draws: the databases, origins, depth and limit of an event's canvas, the folds and
  groups opened, the era things must be available by, an EU5 audience, the production methods picked, and the
  level of a building's line whose goods are drawn.
- **Canvas**: what `BuildCanvas` answers for a subject: the nodes and edges around it.
- **Column**: the heading over the nodes one distance from the subject on a good's or a building's canvas.
- **Line**: a building's levels, first to last, as a table.
- **Tie**: what one building line has to do with a good: how it produces it or how much it consumes.
- **Fact**: one thing a definition says of itself: a label, its text and, where it has them, where and when it
  holds.
- **Condition**: one trigger in words, with the conditions inside it, or one key a CK3 building's block or need is
  written under.
- **Modifier group**: the modifiers that apply to a node through one owner of their keys: the node, or a group it is
  part of.
- **Source**: a definition that sets a modifier.
- **Step**: one block a firing sits in, with its conditions.
- **Tree**: one of a game's technology trees.
- **Audience**: whom an EU5 advance is for: a country, a culture, a religion or one of their groups.
- **Catalog**: one tab of the page's browser, of every definition of some types.
- **Section**: one heading of a catalog, with the headings under it and its own rows.
- **Detail**: everything the detail pane shows of one node.
