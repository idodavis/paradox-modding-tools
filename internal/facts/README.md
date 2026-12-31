# Writing a fact of the games

PMT learns a game's script from its dumps, its `.info` files and its own script. Some things the
game never says, or says wrongly. Those are written here, by hand.

## The files

`shared` and each game, `ck3`, `vic3` and `eu5`, has a folder with these files:

| File | Says |
|---|---|
| `script.yaml` | what effects, triggers and the rest of the language accept |
| `databases.yaml` | what PMT knows of each database: traits, events, buildings |
| `types.yaml` | the blocks and lists of words that have a name |
| `load_order.yaml` | which copy the game uses where two files define the same key |

`groups.yaml` stands in `shared` alone and holds the groups databases are listed in. `pmt.yaml`
stands beside the folders and holds the words PMT shows.

What is in `shared` holds for all three games. Where a game's folder has the same name, the two are
joined, `fields` one by one, and the game's wins. The game's folder says only what differs.

## One entry

The section says what a thing is. Under it stands its name, and under the name what PMT knows of it.
Everything a modder can write after a key is said with the same four words, in every file:

```yaml
effects:
  stress_impact:
    accepts: open block
    fields:
      key from traits: number
    source: dump
```

In script: `stress_impact = { brave = 20 shy = -10 }`

| Word | Says |
|---|---|
| `accepts` | the type of what stands after the `=` |
| `fields` | the keys its block has of its own, each with its type |
| `description` | in `script.yaml` alone: what the hover card says of it, where the game says nothing |
| `source` | how PMT knows what `accepts` and `fields` say |

A type is left blank where PMT does not know it, as in `default:`. The game's files then say what it
is, if they do.

`*` in a name stands for any word: `any_*` is `any_vassal`, `any_child` and all the others.

In `fields` a name can also be `key from traits`, `any number`, `any date` or `"*"`, for keys that
are no fixed words. A block with `any number` or `"*"` holds nothing but its `fields`: the cases of
a `random_list` are numbers, and no effect stands between them.

### `accepts`

| Type | In script |
|---|---|
| `boolean`, `number`, `date`, `string`, `color` | `hidden = yes`, `count = 3` |
| `key from traits`, or from any database | `has_trait = brave` |
| `new key in variables` | `set_variable = rivals` |
| `earlier key from advances` | a key the game must have read before this one. That is a wiki's word, whatever the `source`: PMT reports a warning |
| `scope` | `target = root` |
| `file path` | `texture = "gfx/a.dds"` |
| `trigger block` | `limit = { is_adult = yes }` |
| `effect block` | `immediate = { add_gold = 50 }` |
| `modifier block` | `brave = { martial = 2 }` |
| `formula block`, `weight block`, `text block` | `{ value = 10 multiply = 2 }`, `{ base = 10 }`, `{ first_valid = { } }` |
| `block` | `option = { name = my_text }`. PMT reports a key that neither `fields` nor the game's files know |
| `open block` | `stress_impact = { brave = 20 }`. PMT reports no key in it |
| `list of keys from countries` | `tags = { FRA ENG }` |
| the name of a block or an enum of `types.yaml` | `modifier = { add = 5 }`, a `weight_modifier` |
| `anything` | `value = 5`, `value = root`: whatever stands there is right |

- `or` joins two that may both stand there: `number or formula block`. `block or effect block` is
  one block with both in it, as a date in a character's history:
  `1066.1.1 = { trait = brave add_gold = 50 }`.
- A `formula block` and a `weight block` have only `min` and `max` in common, and PMT reports a step
  of one in the other. A block that may be either is `weight block or formula block`.
- A word written exactly so stands in quotes: `number or "all"`.
- `required`, alone or before a type, says that the key must be written: `category: required`.
- `as` after a database says how its key is written there: with `key from localization as *_title`,
  `key = hunt` means the text `hunt_title`.

### `source`

| `source` | Who says so | Where a mod differs, PMT reports |
|---|---|---|
| `dump` | the game, in its dumps and log | an error |
| `docs` | people, in `.info` and readme files | a warning at most |
| `wiki` | modders | a warning at most |
| `observed` | nobody. The game's own script does it | nothing |

## `script.yaml`

| Section | A thing in it | In script |
|---|---|---|
| `conditionals` | `if`, `else`, `switch` | `if = { limit = { is_adult = yes } add_gold = 50 }` |
| `logical_operators` | `AND`, `OR`, `NOT` | `OR = { is_adult = yes is_ruler = yes }` |
| `control_flow` | `while`, `random_list`, `hidden_effect` | `hidden_effect = { add_gold = 50 }` |
| `iterators` | `any_*`, `every_*` | `every_child = { add_gold = 50 }` |
| `effects`, `triggers` | `add_gold`, `has_trait` | `has_trait = brave` |
| `event_targets` | `root`, `scope`, `var` | `var:rivals` |
| `data_functions` | `GetTerrain` | `[GetTerrain('hills').GetName]` |
| `widget_properties` | `size`, `alpha` | `size = { 10 10 }` in a GUI file |

- `accepts` of an event target is what follows its colon. `var` accepts a `key from variables`.
- `accepts` of a data function is what stands in its brackets. Where it takes two, it is a list of
  both.
- An effect stands in effect blocks and a trigger in trigger blocks. One that stands in both, as
  `save_temporary_scope_as`, is in both sections. The others stand in the kind of block they accept,
  but for `limit`, which stands in any.
- Four iterators of Victoria 3, as `any_province`, are missing in its dumps. They have two more
  words, `scopes` and `leads_to`: the scope types they work in, and the one they lead to.

```yaml
conditionals:
  if:
    accepts: effect block or formula block
    fields:
      limit: trigger block
    source: docs

event_targets:
  var:
    accepts: key from variables
    source: dump

widget_properties:
  size:
    description: Sets the widget's width and height.
    source: wiki
```

## `types.yaml`

A block with a block inside it gives the inner one a name, so that nothing is written deeper than
`fields`:

```yaml
control_flow:                       # in script.yaml
  random_list:                      # random_list = { 10 = { } 20 = { } }
    accepts: effect block
    fields:
      any number: random_list_case
    source: docs

blocks:
  random_list_case:                 # 10 = { trigger = { } add_gold = 50 }
    accepts: effect block
    fields:
      trigger: trigger block
      modifier: weight_modifier
    source: docs

enums:
  coat_color: [color1, color2, color3, color4, color5]
```

`formula block`, `weight block` and `text block` are described here too, with `value`, `add` and
`multiply`, `base` and `factor`, or `first_valid` and `desc` as their `fields`.

## `databases.yaml`

Each database has one entry, with everything PMT knows of it. Most need few of these words, and a
database that needs none has no entry: PMT finds it by its folder.

```yaml
databases:
  traits:                           # common/traits: brave = { category = personality martial = 2 }
    accepts: modifier block
    source: docs
    picture:                        # the first that exists
      - gfx/interface/icons/traits/{icon}
      - gfx/interface/icons/traits/*
    subgroup: category

  tracks:                           # lifestyle_hunter = { tracks = { hunter = { } } }
    files: common/traits
    inside: "*/tracks"
    label: trait track
```

The words of an entry stand in the order of the tables below. The database `"*"` in `shared` says
what holds for every database: its `group`, `title_key` and `description_key` where the database has
none, and its pictures after the database's own.

**What a definition accepts:** `accepts`, `fields` and `source`, as everywhere. An entry with
neither of the first two has no `source`.

**Where its definitions are:**

| Word | Says | Example |
|---|---|---|
| `files` | the folder, where the database is not called by it. `**` is any folder below | `common/buildings/**` |
| `inside` | the keys above a definition, where it is not at the top of the file | `"*/tracks"` |
| `key` | where a definition's key is written, where it is not the word before the `=` | the next table |

| `key` | For |
|---|---|
| `field name` | `{ name = my_variation }` |
| `file name`, `first column`, `value` | one definition a file; a table; a list of keys |
| `key from landed_titles` | a history file, which adds to definitions of another database |
| `file name from culture_cultures` | the same, where the file is called by it: `history/cultures/acehnese.txt` |
| `"[hekdcb]_*"` | only keys that look so, as `k_france` of `landed_titles` |
| `none` | files with no definitions |

`files` and `inside` can be lists, where `""` is the top of the file. `key: key or value` is a list
that has both:

```yaml
  coat_of_arms:                     # my_coat = { }  and  template = { my_coat = { } }
    files: common/coat_of_arms/coat_of_arms
    inside: ["", template]
    skip: [template]

  parameters:                       # parameters = { my_parameter = yes other_parameter }
    files: common/**
    inside: ["**/parameters", "**/*_parameters"]
    key: key or value
```

What is the same in the files of every game is not written here, since PMT's code knows it:
`type x = window { }` and `template x { }` in a GUI file, `scripted_trigger x = { }` in an event
file, `entity = { name = x }`, and a define's key, `NGame|START_DATE`.

**Which copy the game uses:**

| Word | Says |
|---|---|
| `keep` | `last`, `first`, `last mod`, `all`, `joined`, or `highest` and the field with the number: `highest id_override_priority` |
| `entry_modes` | `all`, `replace`, `replace only` or `none`, where it is not as its folder has it; with a `keep`, the folder's do not count |
| `any_case` | `true` where `Brave` and `brave` are the same key |

**What users see:**

| Word | Says |
|---|---|
| `label`, `plural` | its name, where its folder's word reads badly |
| `group` | the group of `groups.yaml` it is listed in |
| `icon`, `color` | its own, where it has not those of its group |
| `title_key`, `description_key` | the localization keys of a definition. `*` is its key: `building_type_*` |
| `picture`, `silhouette`, `painting` | the game's picture of a definition. `*` is its key, `{icon}` the value of its field `icon` |
| `subgroup` | the field its definitions are listed by |
| `kind` | what the Almanac and the checks treat it as, below |
| `relations` | how a field ties it to another definition, below |
| `fires` | its fields that fire an event or an on action, where they are no effects |

```yaml
databases:
  buildings:                        # Victoria 3
    kind: building
    subgroup: building_group
    relations:
      building_group: part of
      production_method_groups: has part
      unlocking_technologies: unlocked by

  production_methods:
    relations:
      "**/goods_input_*_add": consumes goods  # goods_input_coal_add = 20
```

A `kind` is one of `building`, `building_group`, `production_method`, `production_method_group`,
`good`, `good_category`, `demand`, `technology`, `era`, `event`, `on_action`, `decision`, `message`,
`modifier`, `concept` and `list`.

A relation reads from this definition to the other: a building is `part of` its group. It is one of
`part of`, `has part`, `next level`, `previous level`, `requires`, `unlocks`, `unlocked by`,
`produces`, `consumes`, `boosts`, `gives`, `employs`, `needs access to`, `has resource` and `era`.
After it stands the other database, or two with `or`, where the field's type does not say it.

A field deeper in the definition stands behind the keys above it, as `trade_good_need/trade_good`,
and `**/` is any depth. `picture` and `fires` say it the same way: `{asset/icon}`. Where a database
follows, `*` in the field is the other definition's key.

Where the block has an amount, the relation is written long:

```yaml
  buildings:                        # CK3: trade_good_need = { trade_good = iron amount = 2 }
    relations:
      trade_good_need/trade_good:
        relation: consumes
        amount: amount
```

`amount` is the field with the amount, or `count` where it is how often the other is written. Where
no field names the other definition, `written inside` or `same key` stands in the field's place, as
`written inside: part of building_types`.

**Words few databases need:**

| Word | Says | In script |
|---|---|---|
| `start_scope` | the field that says which scope its script starts in: `type` | `my_event.1 = { type = country_event }` |
| `start_scopes` | the scope for each word of that field: `country_event: country`. `""` is an event that does not write it | the same |
| `second_keys_of` | the database whose definitions its keys are other names of: `game_concepts` | `vassal = { alias = { vassals vassalage } }` |
| `dump_word` | what the dumps call it, where that is not its name: `SITUATION_TYPE` | `$SITUATION_TYPE$_supply_limit_add` in CK3's dump of modifiers |
| `joined_fields` | fields that are joined although one copy is used: `[any date]` | two mods' `1066.1.1 = { }` of one character |
| `single_fields` | fields that are not joined although the copies are: `[trigger, effect]` | two mods' `effect = { }` of one on action |
| `skip` | keys beside its definitions that are none: `[allow, locked]` | `my_law = { allow = { } my_policy = { } }` |
| `parent` | the field that names the definition it takes the rest from: `copy_from` | `my_unit = { copy_from = a_footmen }` |

## `groups.yaml`

`groups` holds each group with its icon and color, and `order` the groups of each game as they are
shown. A database's `group` must be one of its game's.

```yaml
groups:
  Realm:
    icon: i-lucide-landmark         # an icon of Lucide
    color: 340

order:
  ck3:
    - Stories
    - Realm
```

| `color` | Is |
|---|---|
| `340` | a hue, from 0 to 359 |
| `deep 12` | a hue, darker and stronger |
| `white` | the strongest color of a text |
| `red`, `yellow`, `green`, `blue` | the four colors of a map |

## `load_order.yaml`

`load_order` says which copy the game uses where the database says nothing: `keep`, and
`entry_modes_in`, the folder where `REPLACE:` and the like work. `entry_modes` lists those, in the
order the game applies them, each with what it `does` and what happens `when_missing`.

```yaml
localization:                       # localization/my_mod_l_english.yml: brave: "Bold"
  keep: last
  replace_folders:                  # they win over all others, the strongest first
    - localization/replace/*        # * is the language
    - localization/*/replace
  requires_replace_folder: true     # the game logs an error for its own key written anywhere else
  source: wiki
```

PMT names the copy that `keep` picks only where the `source` is `dump`. Elsewhere it says that the
copy is not known.

## `pmt.yaml`

| Section | A thing in it | Its words |
|---|---|---|
| `checks` | `unclosed-block` | `label`, `description`, `message`, `advice`, `severity`, `topic` |
| `labels` | every other word users read, as `iterator` | `label`, `plural`, `description` |

`description` is what Settings says of a check, and `message` what stands at the fault. Two more
words hold a message for one case: `when_elsewhere`, where only a mod this one does not depend on
has the key, and `when_settled`, where the game's rules say which mod's text is shown.

## Adding a fact

1. Look first in the game's dumps, its `.info` files and its script. What stands there, PMT finds
   alone.
2. Find the section and the name. Add the name if it is not there.
3. Write only what you know, with its `source`, and a comment that names the file you read it in.
4. Check it. A mistake is reported with its file and line:

   ```sh
   go test ./internal/facts ./internal/engine/...
   ```
