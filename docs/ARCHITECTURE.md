# Architecture

How Paradox Modding Tools is built: what runs, where the code lives, and how a request travels from a page to the
game's files and back. Start here.

## The app in one picture

PMT is one Go program built on [Wails v3](https://v3.wails.io/). Go reads, judges and writes the games' files. Each
app window is a web view running the Vue app in `frontend/`, which shows what Go returns and passes on what you do.

The two sides talk through bindings that Wails generates. A page calls a Go method as if it were a TypeScript
function, and Go sends events back when something changes on its side.

```mermaid
flowchart LR
  subgraph window["Each app window (a web view)"]
    pages["Pages and components<br/>frontend/src"] --> data["Queries and stores<br/>Pinia Colada, Pinia"]
    data --> bindings["Bindings<br/>frontend/bindings"]
  end
  subgraph process["The Go process"]
    services["Services<br/>services/"] --> engine["Engine<br/>internal/engine/"]
  end
  bindings -->|method calls| services
  services -.->|events| data
  engine --> disk[("Game install,<br/>dumps, mods")]
  services --> store[("config.json,<br/>caches")]
```

## Folder layout

```text
paradox-modding-tools/
├── main.go          starts the app: config, log, shared fetch client, services, first app window
├── internal/        the engine and shared utilities, one package per folder
├── services/        the Wails services, one package per folder
├── frontend/
│   ├── src/         the Vue app
│   └── bindings/    generated from the services; never edited by hand
├── build/           Wails' Taskfiles, the icons and each system's build files
├── .github/         CI, the release workflow and the issue forms
└── Taskfile.yml     task dev, task build, task check and the rest
```

## The layers

There are four layers, and each calls only the ones below it.

| Layer | Folder | What it does |
|---|---|---|
| Frontend | `frontend/src/` | Shows what Go returns and handles interaction. [Its README](../frontend/src/README.md) covers its folders. |
| Bindings | `frontend/bindings/` | TypeScript that Wails generates from the services' methods and types: `task common:generate:bindings`. |
| Services | `services/` | One Wails service per feature. Their methods are what the pages call. |
| Engine | `internal/engine/`, `internal/` | Reads and models the games' files (`internal/engine/`) and runs shared utilities (`internal/`): external programs, HTTP fetches, search matching and markup parsing. It knows nothing of Wails, so it builds and tests alone. |

A few rules hold the layers together:

- **The engine is game-agnostic.** Parser and semantics logic is shared across every game. Game facts live in YAML
  files under `internal/facts` (`shared/`, `ck3/`, `vic3/`, `eu5/` and `pmt.yaml`), with engine grammar and single-package
  lookup tables kept beside the code that reads them.
- **One open workspace.** `services/workspace` holds the one open `*workspace.Workspace` snapshot. Other services ask
  `Service.OpenWorkspace()` at every call, so none keeps a copy that could go stale.
- **Go computes, the page shows.** A payload carries what a page displays, such as a file's relative path and its
  origin, and the page renders those fields as they are.
- **No database for PMT's own data.** PMT stores JSON (`config.json`) and gob caches; no SQLite.

### The engine (`internal/engine/`)

| Package | What it does |
|---|---|
| [game](../internal/engine/game/game.go) | The table of supported games, Steam install detection, user-data folders, mod and DLC descriptors, file classification, walking and mounted-file hiding. |
| [jomini](../internal/engine/jomini/tree.go) | Parses Paradox script, GUI and asset files into a flat tree, diagnostics, spans and colors. |
| [loc](../internal/engine/loc/loc.go) | Reads and writes localization files: entries, languages and markup segments. |
| [lang](../internal/engine/lang/model.go) | Models one game version's schema, winner rules, flattened field specs and single-pass document walk. |
| [schema](../internal/engine/schema/schema.go) | Builds a `lang.Schema` from console dumps, `.info`/`.md` doc files, vanilla files and `facts` ([procedure](../internal/engine/schema/README.md)). |
| [index](../internal/engine/index/index.go) | Scans definitions, references and localizations across installs and mod overlays and resolves winners ([procedure](../internal/engine/index/README.md)). |
| [patch](../internal/engine/patch/patch.go) | Merges Modding Co-op digests, shipped patch history and local snapshots across version ranges. |

[`schema/gen`](../internal/engine/schema/gen/) writes the shipped backup schemas and each game's shipped history of patches,
the only game data the app embeds.

### Shared packages (`internal/`)

| Package | What it does |
|---|---|
| [facts](../internal/facts/facts.go) | Loads and validates the YAML game facts and PMT check/UI tables ([procedure](../internal/facts/README.md)). |
| [files](../internal/files/files.go) | Paths, atomic reads and writes, gob caches, ignore rules and text encoding helpers. |
| [texture](../internal/texture/texture.go) | Decodes DDS, TGA and PNG images and headers, shrinks images, and encodes DDS in DXGI formats. |
| [program](../internal/program/program.go) | Runs and streams child processes (`git`, `node`, `npm`, agents, the game) in OS process groups / job objects. |
| [match](../internal/match/match.go) | Finds and ranks what fits a typed search, and guesses the key a misspelled one was meant to be. |
| [fetch](../internal/fetch/fetch.go) | Fetches HTTP URLs with on-disk ETag / `If-Modified-Since` caching, `Retry-After` handling and concurrency caps. |
| [markup](../internal/markup/markup.go) | Parses Markdown and MediaWiki text into sanitized HTML articles with heading outlines and `data-opens` links. |

### The services (`services/`)

| Package | What it does |
|---|---|
| [app](../services/app/app.go) | PMT itself: `config.json`, settings, `pmt.log`, app windows and release updates. |
| [workspace](../services/workspace/workspace.go) | Recorded installs and workspaces, the open `*workspace.Workspace` snapshot, buffers, file serving, watcher and agent file reviews. |
| [editor](../services/editor/editor.go) | Code's language features: hover cards, completions, diagnostics, navigation, renames, formatting, quick fixes and lexicon ([procedure](../services/editor/README.md)). |
| [visual](../services/visual/visual.go) | Coat-of-arms resolution and AST edits for the Visual view, Save as DDS and PNG export ([procedure](../services/visual/README.md)). |
| [almanac](../services/almanac/almanac.go) | Event/decision firing flows, good/building tables, technology trees and subject details ([procedure](../services/almanac/README.md)). |
| [health](../services/health/health.go) | Mod load-order diagnostics, conflicts, patch impact, localization coverage and the game's error log ([procedure](../services/health/README.md)). |
| [search](../services/search/search.go) | Streaming text search, multi-file replace and file search by path. |
| [git](../services/git/git.go) | Source control through the system's `git` binary ([procedure](../services/git/README.md)). |
| [wiki](../services/wiki/wiki.go) | Cached Paradox Wiki modding pages, patch notes and context pages ([procedure](../services/wiki/README.md)). |
| [patchcenter](../services/patchcenter/patchcenter.go) | Modding Co-op digest refreshes, version patch lists and mod article ties for Patch Center. |
| [publish](../services/publish/publish.go) | Workshop listings, BBCode conversion, ignore rules, Steam comparisons and second-copy Workshop uploads. |
| [terminal](../services/terminal/terminal.go) | Pseudo-terminal shells streamed to Code's Terminal panel ([procedure](../services/terminal/README.md)). |
| [mcp](../services/mcp/mcp.go) | Loopback MCP HTTP tool server, starter tool prompts and `mcp:show` navigation for coding agents. |
| [agent](../services/agent/agent.go) | Node runtime and npm installation, agent instruction-file discovery and ACP process streaming. |

## Where each feature lives

| Feature | Frontend | Services | Engine |
|---|---|---|---|
| Library, New workspace, New mod | `pages/library`, `pages/wizard`, `pages/newmod` | workspace, app | facts, game, files |
| Code editor | `pages/code`, `pages/code/editor` | editor, workspace | facts, jomini, loc, lang, schema, index |
| Explorer | `pages/code/ExplorerTree.vue` | workspace | game, index |
| Search, command palette | `pages/code/SearchView.vue`, `app/CommandPalette.vue` | search, editor | index, match |
| Visual view (coats), images, Save as DDS | `pages/code/visual`, `ImageView.vue`, `SaveDdsModal.vue` | visual, workspace | texture, jomini, lang, index |
| Source control | `pages/code/SourceControlView.vue`, `stores/git.ts` | git | program |
| Wiki pane | `pages/code/WikiPane.vue` | wiki, editor | fetch, markup, match |
| Terminal | `pages/code/terminal`, `stores/terminal.ts` | terminal | program |
| Agents | `app/agent/`, `stores/agent.ts` | agent, mcp | program, fetch |
| Almanac | `pages/almanac` | almanac | facts, index, lang, match |
| Health | `pages/health` | health | facts, index, jomini, lang, loc |
| Patch Center | `pages/patch` | patchcenter, wiki, health, editor, workspace | patch, schema, fetch, markup |
| Publish | `pages/publish`, `stores/uploads.ts` | publish | files, game, texture, program, fetch |
| Settings | `app/settings` | app, workspace | fetch, markup |

## Other docs

| Doc | For |
|---|---|
| [README.md](../README.md) | What PMT is, the download, getting started |
| [FEATURES.md](FEATURES.md) | Every page and what it does |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Building from source, the tests, a first change |
| [AGENTS.md](../AGENTS.md) | The code conventions, for people and the coding agents they bring |
| [GLOSSARY.md](GLOSSARY.md) | The one word PMT uses for each of its own things |
| [RELEASING.md](RELEASING.md) | How a release goes out, and its checklist |
| [ROADMAP.md](ROADMAP.md) | What comes next |
| [frontend/src/README.md](../frontend/src/README.md) | The Vue app's folders and patterns |
