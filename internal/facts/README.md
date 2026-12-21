# Writing a fact of the games

A fact is something PMT knows of a game by hand, written as a row of a YAML file in this folder. A
person writes one where the game says nothing of it or says it wrong, and reads the rows again after
a game patch. This page says how a row is written and what each section and member means.

## Steps to write a fact

1.  Look for what the game itself says first: its dumps, the note beside the files (`_traits.info`),
    the definition's own line. A fact the game declares gets no row.

2.  Look for what every writing in the game's files agrees on. The build counts that, and it gets no
    row either. A row is for what is left: what no source says, and what a source says wrong.

3.  Write the row in the file of its game, or in `shared.yaml` where it is the same in all three.
    Give the row a comment of a sentence or two, in plain words: what the row says of the game, or
    why the game does not tell it. Name the game's file that shows it, where one does, by its path
    and not its line, which the next patch moves.

4.  Run the checks. A member this page does not name fails there, with the name of its file:

    ```sh
    task check
    ```

## Steps after a game patch

1.  Run the generator of the patches, which builds the schema of the new version and prints each row
    that no longer holds, with its game and the reason. `internal/patch/README.md` says what else it
    does:

    ```sh
    go generate ./internal/patch
    ```

2.  Look for what the row named in the game's files. Where the game renamed it, write the new name
    in the row. Where the game took it out, delete the row.

3.  For a placeholder with no row, find the database whose definitions stand in its place and write
    its row under `placeholders`. Where the words are the game's own and no database has them, write
    `none`.

4.  Run the generator again, until it prints none.

## The files

| File | Holds | Read by |
|---|---|---|
| `ck3.yaml`, `vic3.yaml`, `eu5.yaml` | one game: `game`, and the game's part of `schema` and of `coats` | `install` reads `game`, `schema` reads `schema`, and the service `visual` reads `coats` |
| `shared.yaml` | the parts of `game`, `schema` and `coats` the three games share | the same three |
| `pmt.yaml` | what PMT says of its own work: the severities, the checks, the words for what it works out, and under `dds_formats` the formats it saves a DDS in | `schema` and `visual` |

A game's file stands over `shared.yaml` where both write one member of one row. Every row that names
a database gives its `folder` or its `file`, in whichever file it is written.

## The sections of `schema`

| Section | Says | Written as |
|---|---|---|
| `winner_rule` | which copy of a definition the game uses where no row says | one word of `winner_rule` below |
| `localization_winner_rule` | the same for a localization key, where it is not the default | `first` |
| `entry_modes` | the game's entry modes, in the order it applies them | a row for each, keyed by its word |
| `entry_modes_folder` | the folder whose databases take every entry mode, for a definition at the top of a file | a folder |
| `entry_modes_winner_rule` | which plain copy is kept in a database that takes entry modes | `first` |
| `title_fields`, `description_fields`, `icon_fields` | the keys a definition writes its title, description and texture under | a list of keys, the first written wins |
| `icon_names` | the icon PMT draws a database with | a list of rows, the first that takes a database first: an icon's `name`, and the `words` that take it, each a database's key or one word of a key. A row with no words takes every database |
| `empty_values` | the values that mean nothing, as `none` in `holding = none`, and link to no definition | a list of values |
| `defines_folder` | the folder of the defines | a folder |
| `namespace_key` | the key a file of events declares a namespace under | a key |
| `scripted_databases` | the folders whose definitions make words for script | a row for each, keyed by its name |
| `leads` | what a statement defines, by the word written before it | a row for each lead |
| `placeholders` | the database each placeholder of CK3's `modifiers.log` stands for | the placeholder, then a database, or `none` where the game has fixed the words |
| `databases` | the databases | a row for each, keyed by its name |
| `severities` | how much the game loses by a finding | a list of rows, the worst first |
| `checks` | the table of checks | a row for each, keyed by its ID |
| `copy_states` | what one copy of a definition is in the load order | the state's ID, then its label and its sentence |
| `key_states` | what a key is over all its copies | the state's ID, then its label and its sentence |
| `winner_reasons` | why the game uses the winning copy | the reason's ID, then its label and its sentence |
| `unknown_causes` | why a scope or a key is not known, in a hover card's words | the cause's ID, then its sentence |
| `hover_card_words` | what a hover card calls a word that is no definition of a database | the word's ID, as `keyword`, then what it is called |
| `hover_card_facts` | the facts a hover card lists | a list of rows, in the order a card lists them: the fact's `key`, its `label`, and a `sentence` where PMT words the fact itself, its braces filled in order |
| `value_labels` | what a key takes, in a hover card's words | a field's `value`, then the words. A database's key is said by its `singular_label` |
| `block_labels` | what a key's block holds, in a hover card's words | a field's `value`, then the words |
| `differences` | what a game version did to a key or a file | `added`, `removed`, `changed` or `renamed`, then its sentence |
| `dumps_states` | whose copy of the game's documentation PMT reads | `own`, `older`, `digest`, `snapshot` or `none`, then its label and its sentence |

```yaml
winner_rule: last
localization_winner_rule: first
entry_modes:
  INJECT: {found: added, missing: error}
entry_modes_folder: common
entry_modes_winner_rule: first
empty_values: [none, "0"]
scripted_databases:
  scripted_lists: {folder: common/scripted_lists, triggers: [any_%s], effects: [every_%s]}
leads:
  local_template: {database: gui_templates, local: yes}
placeholders:
  TERRAIN_TYPE: terrain_types
```

An entry mode's row says what it does to a definition that exists, under `found` (`added` or
`replaced`), and what comes of it where none exists, under `missing` (`created`, `ignored` or
`error`).

A scripted database's row gives its `folder` and the words one definition makes, by what each word
is: `triggers`, `effects` or `numbers`, with `%s` where the definition's key stands.

A lead's row gives the `database` of what it defines, and `local: yes` where its own file alone
takes the definition.

## A check's row

| Member | Says | Written as |
|---|---|---|
| `title`, `description`, `advice` | what the check is called, what it finds and what to do about it | words |
| `severity` | how much the game loses by it | the `key` of a severity |
| `dependency_severity` | the same where the winning mod depends on the other, so that the conflict is meant | the `key` of a severity |
| `topic` | what it is about | a word |
| `question` | what it answers, where it is not about a mod's own files | `conflicts` or `patch` |
| `sentence` | what one finding says | a sentence with braces |
| `elsewhere_sentence` | the same where a mod that this one does not depend on has what is missing | a sentence with braces |
| `merged_sentence` | the same of copies the game joins, where two write a key that one alone may | a sentence with braces |
| `parse_errors` | the parser's errors it is found by | the error's ID, then the text that fills the braces |
| `fix` | the fix PMT offers for what it finds | a `label`, whose `{}` are filled in order, and `is_guess: yes` where the fix may not be what was meant |

The braces of a sentence are filled in order. The word in them says how the frontend draws that
part: `{code}`, `{path}`, `{language}`, `{mod}` or `{count}`, and `{}` is plain text.

```yaml
removed-by-a-game-patch:
  title: Removed by a game patch
  description: A key the game removed after the version the mod is made for.
  severity: error
  topic: patch
  question: patch
  sentence: "The game removed {code} in version {}."
  advice: Use what the game has in its place. The Patch Center shows what that version changed.
```

## A database's row

A database is keyed by its name, the game's own word for it: its folder's name, else the key of the
block its definitions are written in, else the scope type the dumps list. Two folders of one name
take the folder above in front (`artifacts_types`), but the one directly in `common` keeps the plain
name (`buildings` beside `domiciles_buildings`). Where a folder and a block share a name, the
block's database takes the folder of its files in front (`setup_countries`).

| Member | Says | Written as |
|---|---|---|
| `folder` | the folder its files are in, below a root, and in EU5 below a stage | a folder |
| `subfolders` | the folders below hold its files too | `yes` |
| `file` | the one file that is the database, in place of `folder` | a file |
| `nested_in` | the blocks its definitions are written in | paths of keys: `*` any key, `**` any depth, `""` the file's top |
| `keyed_by` | what keys a definition where its statement's key does not | a field's key, `file`, `block` or `none` |
| `sets_up` | the database whose definitions these hold the history or the setup of | a database |
| `read_by` | the database whose definitions each name the folder of these files the game reads for them, as an EU5 bookmark names `setup/1337` | a database |
| `taken_as` | the database in whose place a definition of this one may be named, as a script value is among triggers | a database |
| `text_only` | only the game's texts link to its definitions, and the same word in script is no link | `yes` |
| `any_case` | a key may be written in any letter case, as `p:x90a080` for the province `x90A080` | `yes` |
| `needs_namespace` | its files declare a namespace above their definitions, under `namespace_key` | `yes` |
| `priority_field` | the key a definition writes its override priority under | a key |
| `priority_joins_dated` | the copy with the highest priority replaces the definition's own fields alone, and what the dated blocks of every copy write is joined, so an override leaves the dated blocks out | `yes` |
| `group_field` | the key a definition writes what the game lists it under, as a building's `building_group`. The explorer lists a database's definitions by it. A database whose files declare a namespace needs none: its definitions are listed by namespace | a key |
| `label` | what PMT calls the database, where its key in plain words is not it | words, as a sentence writes them |
| `singular_label` | what PMT calls one of the database's definitions, where its label with its last word in the singular is not it | words, as a sentence writes them |
| `icon_name` | the icon PMT draws the database with, where `icon_names` gives it another | an icon's name |
| `scope_field` | the key a definition writes the scope its script starts in under | a key |
| `scope_values` | the scope each value of that key gives, where the value is not the scope type itself | the value, then a scope type |
| `output_scopes` | the scope its script starts in where the definition writes none | a list of scope types |
| `winner_rule` | which copy the game uses, where it is not the game's default | `last`, `first`, `last_in_load_order` or `merged` |
| `takes_entry_modes` | which entry modes it takes, where it differs from `entry_modes_folder` | `all`, `replace` or `none` |
| `title_key`, `description_key` | the localization key of a definition's title and description | a key with `%s` where the definition's stands, or `none` |
| `icon` | the texture of a definition | a path with `%s` where the definition's key stands |
| `triggers`, `effects`, `numbers`, `modifiers` | the words each definition makes for script | a list of keys with `%s` where the definition's stands |
| `texts` | the same for the game's texts, as EU5's `[policy_with_icon\|e]` for the concept `policy` | a list of keys with `%s` where the definition's stands |
| `key_prefix` | what every key has before it, as `concept_`. The words of the rows above leave it out | the beginning of a key |
| `value` | what a definition's block holds | as a field's `value` below |
| `fields` | the keys a definition's block holds | a field's row for each |
| `definitions` | the definitions of a list the dumps declare | a field's row for each |

```yaml
decisions:        {folder: common/decisions, subfolders: yes}                        # ck3.yaml
province:         {file: map_data/definition.csv}                                    # ck3.yaml
dialects:         {folder: common/languages, nested_in: ["*/dialects"]}              # eu5.yaml
data_binding:     {folder: data_binding, keyed_by: definition}                       # ck3.yaml
titles:           {folder: history/titles, subfolders: yes, sets_up: landed_titles}  # ck3.yaml
trait_groups:     {folder: common/traits, keyed_by: group, taken_as: traits}         # ck3.yaml
scripted_guis:    {folder: common/scripted_guis, scope_field: scope}                 # vic3.yaml
gui_types:        {folder: gui, subfolders: yes, winner_rule: last_in_load_order}    # eu5.yaml
scripted_rules:   {folder: common/scripted_rules, takes_entry_modes: replace}        # vic3.yaml
task_contracts:   {folder: common/task_contracts, title_key: none}                   # ck3.yaml
static_modifiers: {folder: common/static_modifiers, value: modifiers}                # eu5.yaml
flavorization:    {folder: common/flavorization, text_only: yes}                     # ck3.yaml
```

A row has `folder` or `file`, never both. A list the dumps declare (`triggers`, `effects`,
`event_targets`) has neither: its row corrects what the dump says of a definition. The `fields` of
`triggers` and of `effects` are what any block of them may hold beside them, as `count` in
`any_vassal = { count >= 3 }`. A data function of `data_types` whose `value` is a database names a
definition of it by its first argument, as `Concept('culture', 'people')` names the concept
`culture`.

A history or setup database, one whose row says `sets_up`, has no `winner_rule`: its entries are the
beginning state of definitions written elsewhere, and none wins over another.

## A field's row

A field is one key of a definition's block, or one definition of a list the dumps declare.

| Member | Says | Written as |
|---|---|---|
| `value` | what the key is given | `triggers`, `effects`, `modifiers`, `fields`, `yes/no`, `number`, `text`, `localization`, `file`, `saved scope`, `temporary saved scope`, or a database |
| `fields` | the keys its block holds | a field's row for each |
| `keys` | the database whose definitions its block lists, as a decision's `tags` lists countries | a database |
| `scopes` | the scope types it is written in | a list of scope types |
| `output_scopes` | the scope types it leads to | a list of scope types |
| `description` | what it does, where no dump says | a sentence |
| `phrase` | how a keyword is said in a condition | words |
| `relation` | what the definition does with the one this key names | `fires`, `produces`, `needs`, `unlocks` or `parent` |
| `once` | where the game joins the copies of a definition, one copy alone may write it | `yes` |
| `read_first` | what it names must be read before the definition that writes it | `yes` |
| `choices` | the words it takes: beside its `value` where the row gives one, and else no others | a list of words |
| `required` | a block that may hold it must write it | `yes` |

```yaml
# ck3.yaml
landed_titles:   {folder: common/landed_titles, fields: {can_create: {value: triggers}}}
on_action:       {folder: common/on_action, fields: {trigger: {once: yes}}}
# vic3.yaml
building_groups: {folder: common/building_groups, fields: {parent_group: {relation: parent}}}
triggers:        {definitions: {any_province: {scopes: [state], output_scopes: [province]}}}
# eu5.yaml
advances:        {folder: common/advances, fields: {requires: {read_first: yes}}}
decisions:       {folder: common/decisions, fields: {tags: {keys: countries}}}
```

Where a mod may name the keys of a block as it likes, as it names its own animations, the row under
`fields` is keyed `case_n`. It says what every key takes that no other row of the block names.

## The members of `game`

| Member | Says | Written as |
|---|---|---|
| `name` | the game's full name, which is also its folder under `Documents/Paradox Interactive` | a name |
| `short_name` | the short name the app shows | a name |
| `stages` | the folders the game mounts in turn below each root | a list of folders |
| `descriptor` | the file that describes a mod | a path from the mod's folder |
| `descriptor_keys` | what each key of a descriptor means, for a hover card | the key, then a sentence |
| `new_descriptor` | the descriptor of a new mod, before its name and version are filled in | the file's text |
| `launcher_descriptor` | the launcher finds a mod by a second descriptor, in its own mod folder | `true` |
| `fixed_mod_folder` | the launcher loads local mods only from its own mod folder | `true` |
| `thumbnail_folder` | where a new mod's thumbnail is written | a path from the mod's folder |
| `steam_app_id` | the game's Steam app ID | a number |
| `digests` | the GitHub repository of the game's Modding Co-op digests | `owner/name` |
| `steam_shared_library` | the game's own copy of Steam's shared library, by system | a path from the install's folder |
| `mod_folders` | the folders a new mod is made with, and what each holds | a list of `folder` and `holds` |
| `playsets` | the file the launcher keeps its playsets in | a path from the user data folder |
| `example` | three definitions of one folder, which How a mod works shows | `folder`, `keys`, and the `entry_mode` a mod writes there |
| `executables` | the game's program, by system | a path from the install's folder |
| `debug_args` | what starts the game in debug mode | a list of arguments |

```yaml
game:
  name: Europa Universalis V
  short_name: EU5
  stages: [loading_screen, main_menu, in_game]
  descriptor: .metadata/metadata.json
```

## The members of `coats`

How the game draws a coat of arms, read from its shaders, and what PMT writes in a new one.

| Member | Says | Written as |
|---|---|---|
| `atlases_file` | the file whose first atlas says how large a coat is drawn | a path |
| `color_keys` | the keys a coat and an emblem give their colors by | a list of keys |
| `mask_channels` | the channels of the pattern's texture that a mask's numbers stand for, the first for 1 | a list of `r`, `g`, `b` and `a` |
| `new_fields` | what a new coat has after its pattern | a list of lines of script |
| `layers` | the layers a coat is made of | a row for each, keyed by its key in script |
| `shading` | the texture the game lays over every coat | a `texture`, and a channel with its strength for `overlay` and for `grain` |
| `frames` | the frames the game's coat designer shows a coat in | a list of rows |

A layer's row says these:

| Member | Says | Written as |
|---|---|---|
| `texture_folder` | where its textures are | a folder |
| `base_color`, `blends` | the color its texture begins with, and the color each channel then blends in | a color's key, and a list of a `channel` with its `color` |
| `overlay` | the channel laid over the result | a `channel` with its `strength` |
| `alpha_channel` | the channel that says where it is clear, where the blends do not | `r`, `g`, `b` or `a` |
| `instance` | the instance the game draws where the layer writes none, and what it reads for a key an instance leaves out | `position_key`, the key of its position, then `position`, `scale` and `depth` |
| `new_texture` | the texture a new one begins with | the beginning of a file's name |
| `new_fields`, `new_instance` | what a new one is written with | lines of script, with `%s` where its texture or its parent stands |

A frame's row gives its `label` and its `mask`, a texture. Where a define names the frame, the row
gives the `define` too, and the mask has `%s` where the define's value stands.

```yaml
# ck3.yaml
frames:
  - label: House
    define: NCoatOfArms|DEFAULT_HOUSE_COA_FRAME_NAME
    mask: gfx/interface/coat_of_arms/frames/%s_mask.dds
```
