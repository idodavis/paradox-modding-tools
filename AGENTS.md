# AGENTS.md

The conventions for changing Paradox Modding Tools, for contributors and the coding agents they bring. Setting up a
machine, running the app and opening a pull request are in [CONTRIBUTING.md](docs/CONTRIBUTING.md). How the app is built,
and where each feature lives, is in [ARCHITECTURE.md](docs/ARCHITECTURE.md), which links every package's README.

## What PMT is

- A desktop app for Paradox modders, built with [Wails](https://v3.wails.io/) at the versions `go.mod` names: a Go
  backend, and a Vue 3, Nuxt UI, Pinia and Pinia Colada frontend. It is licensed under Apache-2.0.
- It is built around a workspace, one game install and its mods. Its pages are Library, Home, Code, Almanac (questions
  about events, goods, buildings, techs and every other database), Health, Patch Center (what the game's patches
  changed under each mod, and each version's notes), Load order, Publish (the Steam and Paradox Mods copy, collections,
  and a compare with Steam) and Settings. It supports CK3, Vic3 and EU5.
- It runs on Windows and Linux (traditional desktop distros, with GTK 4 and WebKitGTK 6). **macOS is not supported**:
  add no Mac downloads, Mac user docs, macOS issue-template option or macOS build files.

## Commands

- `task dev` runs the app with live reload (`wails3 dev`). If port 9245 is taken, use `WAILS_VITE_PORT=9246 task dev`.
- `task check` is everything a change must pass: Go's format, vets, linters and tests, then the frontend's type
  check, lint and tests.
- `task test:gate` runs the tests over real installs. Set `PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` and
  `PMT_TEST_INSTALL_EU5`, each to a game's install root; a game whose variable is unset is skipped. The
  engine's tests read a game's dumps from the Documents folder that `PMT_TEST_DOCUMENTS` names. `PKGS=` limits it to
  the packages a change reaches (`go list -deps`), and texture's picture encoding also needs `PMT_TEST_ENCODE`.
- `task common:generate:bindings` regenerates the frontend's bindings after a Go type or method the frontend sees
  changes. Never edit `frontend/bindings/` by hand.
- `task build VERSION=…` builds the app into `bin/`.

## Conventions

- Parser and semantics logic is game-agnostic and shared. A game fact is data, never code: what the game itself
  declares is read from its dumps, doc files and own files, and what PMT has to know by hand is a row of a YAML file
  in `internal/facts`. Two things stand in Go instead: what is the same in every game's files, and a table that one
  function alone reads. No code outside a table asks which game it is. No game file is shipped. A game's text may be
  kept on the user's own computer, in memory and in the engine's caches.
- Display fields (relative paths, origin) are on Go payloads (`workspace.Place`). Pages render a payload's fields as
  they are: no path helper, no view-model re-derived from what Go computed. Where client-side path math is
  unavoidable, use the standard library (`filepath.Rel`, Node `node:path`).
- What PMT stores is JSON (`config.json`) and gob caches; no SQLite for PMT's own data.
- Every field the frontend sees has a camelCase JSON tag.
- **The frontend** is appearance and interaction only. `styles/themes.css` is the only palette: a block of tokens per
  `data-theme`, a dark and a light one per family, and the `@theme` / `--ui-*` bridge; the code's colors are the twelve
  `--syn-<category>` tokens, and nested brackets take the three `--bracket-<n>` tokens, which are no token's color.
  Table filters live in UTable column state; fetch state in Pinia Colada.
- Nuxt UI component patterns (`:items` and similar) over ad-hoc `v-if`/`v-model` control flow where Nuxt UI fits.

## Code rules

Each rule says what checks it; "review" means nothing does, so the author and the reviewer do.
Before reporting a wave or task done, audit the full diff against every `(review)` rule below (blank lines,
no line-golfing or crammed multi-assignments, doc comments on exported and non-trivial unexported types and
helpers, 100-column comment width, and idiomatic Go names).

- **Functions.** No rule limits a function's length: one that is too long has its boundaries in the wrong place, and
  the linter stops one over 100 lines, as a net and not a goal. Four nesting levels at most. A function that does two
  jobs is two functions; a loop body moved out to shed a level is not a helper, and no function is cut to pass the
  linter. Write normal, idiomatic Go with one statement or entry per line; never pack unrelated multi-assignments or
  cram literals onto one line to reduce line count. (golangci-lint `funlen` at 100 lines, and `nestif`; the rest review)
- **Blank lines.** A blank line ends each thought inside a function: after a block that ends in `return`, `continue` or
  `break` when more code follows it, before the final `return` of a function of more than one statement, and between
  the cases of a switch once any case holds more than one statement. A declaration stays with the line that checks or
  adjusts it, and a comment never stands in for the blank line. Constants and fields that carry a comment have a blank
  line before and after them. (review)
- **Loops** are a `for`, or a `slices` or `maps` call that names the operation. No `samber/lo`. (review)
- **Names.** One domain term per Paradox or PMT concept across Go, JSON and TypeScript (`.claude/skills/pmt-standard/dictionary.md`).
  Other identifiers use idiomatic Go and Vue/TypeScript conventions: zero-argument Go accessors are plain nouns
  (`w.Mods()`, `db.Keys()`), Go package names qualify package-owned types without stutter (`game.File`, `visual.Layer`,
  `index.Options`), and standard Go short locals (`err`, `ok`, `ctx`, `dir`, `rel`, `ext`, `buf`, `src`, `dst`, `pos`,
  `idx`, `fn`, a loop counter, a receiver, and in the engine `f` for a parsed file and `s` for a statement) are fine.
  An exported field says what it holds (`Count`, `Target`), not which way it points. A receiver is one or two letters
  of its type's name (`f *File`, `r *Reader`, `s *Service`); a local holding an `*index.Index` is `index`. American
  spelling (`color`). (golangci-lint `revive` for receivers and exported names, `misspell` for spelling; the rest review)
- **Comments.** A comment is short and written only about what a reading engineer might miss or not understand: how
  or why the thing exists, and context its own lines do not show. It never retells the code's logic or says what the
  code plainly shows, and no comment goes inside a function, struct or other body unless it is really warranted.
  Every exported name has a doc comment, since the linter requires one; non-trivial unexported types and helper
  functions should also carry a short doc comment stating what they hold or why they exist. Any other comment exists
  only where the rule above calls for it. A doc is written the way Go's own are, in plain English: short sentences, one fact each,
  ordinary words, as you would say it to a colleague. It begins with the name (`Winner is`, not `A Winner is`) and
  says what a reader needs that the name and signature do not tell, such as why it exists or a special case that
  would surprise. Where the reason is the game's or a limit's, it says why, and it says what is not known and what
  the code does about it. An example is written in the game's own syntax. A parameter may be named where the sentence can only
  mean it ("kind names the definition in diagnostics"); where its name is also an ordinary word, it is described in
  words ("one layer of a coat", "the given role") and never dropped in as a noun ("the layer at index layer", "the
  file at path"). A type's comment says what an instance is, not its fields. A package's says what the package reads
  and does, lists the game's rules it applies, and says under a `# Robustness` heading what input it refuses and what
  it reads past. A Vue or TS header is one or two plain sentences on what the file shows or does. Never who calls it,
  never a library inventory, and no history, plan, stage, ruling, date or person. A comment line fits in 100 columns.
  A struct field takes a comment only where its name and type do not say what it holds; it sits
  above the field, begins with the field's name and says what its special value means, and fields read together
  share one. A comment that restates the next line is deleted. The samples are the `report`, `folders` and `database` packages of
  [pdx-parser-go](https://github.com/kaiser-chris/pdx-parser-go). Before and after: "ResolveWindow resolves a window
  of a file: its types and templates the ones the game keeps, block overrides applied, each property by the last
  written" became "ResolveWindow resolves one window in a GUI file. It applies the window's type and templates, looks
  up its texts and finds its textures. It returns an error if the file is not in the workspace or does not define the
  window." (`revive`'s `exported` for the leading name; the rest review)
- **Tests.** One test file per package, `<package>_test.go`; a test is named for what it tests. A real-install gate
  lives in the package's test file behind its environment variable. (review)

## Pull requests

- Say what you changed and why, which games and system you tried it on, and add a screenshot when something on
  screen changed. The pull request template asks for each.
- `task check` passes.
- A push to `main` drafts a release. The maintainer writes its notes and publishes it.
