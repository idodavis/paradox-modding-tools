# workspace

[Architecture](../../docs/ARCHITECTURE.md) › [Services](../../docs/ARCHITECTURE.md#the-services) › workspace

The workspace service holds the one open workspace: a game install and the mods being edited, in load order. Opening
one loads the install's schema and index, or builds them, scans the mods on top and watches their folders. Every other
service asks it for the open session at each call, so the workspace's state exists once.

It also keeps the records of installs, workspaces and mods, reads and writes the mods' files, keeps the review of the
files a coding agent edits, holds the game's patches for the open session, and serves files to the page. What a key
means is [lang](../../internal/lang/README.md)'s; what each version of the game changed is
[patch](../../internal/patch/README.md)'s;
where a name is defined is the [index](../../internal/index/README.md)'s.

**Uses** [app](../app/README.md), [files](../../internal/files/README.md), [game](../../internal/game/README.md),
[jomini](../../internal/jomini/README.md), [lang](../../internal/lang/README.md), [loc](../../internal/loc/README.md),
[schema](../../internal/schema/README.md),
[index](../../internal/index/README.md), [texture](../../internal/texture/README.md) · **Used by** every other service
but app.

## Opening a workspace

```mermaid
flowchart TD
  open["Open"] --> close["Close the session that was open"]
  close --> fresh{"Caches for this install version,<br/>these dumps and this build?"}
  fresh -->|yes| load["Load the schema and the install's index"]
  fresh -->|no| build["Build the schema, scan the install,<br/>save both"]
  load --> mods["Scan the mods on top of the install's index"]
  build --> mods
  mods --> watch["Watch the mods' folders"]
  watch --> opened(["workspace:opened"])
```

- The open runs in the background and holds the service's lock, so a call that needs the session waits for it.
  `install:scanning` reports each stage in words, and `workspace:opened` or `workspace:failed` ends it.
- The schema and the install's index are cached as two gob files, in a folder named for the install's version, the
  time of its dumps, the time of the digest's dumps of that version (0 for none) and PMT's version. A game patch, fresh
  dumps, digest dumps saved later or a new build of PMT each scan again, and the open deletes the game's older cache
  folders.
- Whenever the open builds the schema or the install's index, it hands [patch](../../internal/patch/README.md) a
  snapshot of the version (`patch.KeepSnapshot`), which compares it with the one before and keeps PMT's own patch.
- The open loads the game's patches into the session (`LoadPatches`, which is `patch.Load`), and the load order is
  stored with each mod's range (`storeOrder`): `Mod.Start`, the version its patches are counted from, and
  `Mod.Judged`, whether its supported version decides that. `LoadPatches` stores the order again, so every answer
  kept for a load order (lsp's problems, Health's report) is made again when the patches change.
- Changing what the open read (the install, the language, or the mods and their order) opens the workspace again. So
  does moving or rescanning its install.

## Game files under a mod's files

A mod's file at the path of a game file replaces it (`findReplaced`; a DLC's file is read over the base game's, so the
last one in load order is the game's). `FindGameChange` says what the patches of a mod's range did to the game file
under one of the mod's files, and in which version. A change no patch lists is not known.

## The session

A `Session` is the open workspace as the services read it: the game's row, the schema, the install's index, the mods'
index, the mods in load order and the language.

- **No locks for readers.** The mods' index sits in an atomic pointer. A reader loads it once and keeps that copy to
  its end, and a rescan changes a clone and swaps it in.
- **Each file parsed once.** A `Document` is one file parsed in its format's dialect. An open file's document is the
  editor's text, its buffer, which the lsp service hands over as the user types; `Edits` counts each change to the
  buffers. Any other file is parsed when asked and kept in a bounded cache.
- **Texts.** A localization key's text comes in the workspace's language, else the base language, with the message
  the game keeps. A definition's title and description are the texts the game shows it by: the keys it writes, else
  the keys `lang.DefinitionTexts` builds from its name. `FlattenText` gives a text as the one line a player reads: a
  data call is the name it shows, or "…" where only the running game can fill it in.
- **Pictures.** `FindPicture` and `FindPainting` return the file a definition shows, by `lang.DefinitionPictures`
  and, for an event, by its game's picture chains. A row's value is a path or an icon's name (`index.FindIcon`). A
  definition with none shows a building's earlier level's, or the picture of the definition its picture's name
  names, as EU5's production methods name goods. A video, as Vic3's events show, is no picture.
- **Other load orders.** `PreviewOrder` returns the mods' index as another load order would have it, for Health's
  preview. It is `index.Index.Reorder`: the same files and occurrences mounted in the other order, with no file read
  again, and it is kept nowhere.

## Places

A `Place` is where one file sits in the workspace: its root (the game or a mod), its path from that root, its
database, whether it is read only and whether the Visual view draws it. Every payload that names a file carries a
place, and the page shows its fields as they are. The game's own files and an external mod's are read only.

`ListReadOnlyFolders` lists the folders nothing may change, the install's and each external mod's, which the agent
service gives an agent as deny rules. `FindReadOnlyOrigin` returns the origin of the one a text names, such as a shell
command an agent asks to run.

A place's `Language` is the editor's language for the file: the one of its format, else the one of its ending for a
JavaScript, TypeScript or Python file (`extensionLanguages`), which the editor only colors, else plain text.

## The agent folder

A workspace has one folder that its agents start in and keep their instructions, plans and scripts in, and it never
moves by itself. `Workspace.AgentFolder` gives it to the pages, and the session holds it as `AgentFolder`.

- It is the folder the record names (`app.Workspace.AgentFolder`), which Settings sets. `UpdateWorkspace` refuses one
  that is a mod's folder or inside one, where the game would load what agents write, and one under the system's Temp
  folder, where Claude reads no instruction file. A folder that holds mods is fine: their files stay theirs.
- A record that names none has `Documents/Paradox Modding Tools/<name>/agent_notes`, with a number after the name,
  ` (2)`, where another workspace has recorded that folder. `Workspace.DefaultAgentFolder` gives that folder to the
  pages, and Settings goes back to it by clearing the record's.
- `CreateAgentFolder` makes it when an agent starts, and records it, so renaming the workspace leaves the folder where
  it is. `CreateAgentFile` returns the place of a file under it, or under one of the user's own mods, such as
  `AGENTS.md` or a skill's, and makes the file with a given text if it is missing; it refuses a path that leads out of
  the folder.
- Its files have the origin `OriginAgentFolder`. They can be changed and reviewed, the watcher reports them, and
  `ListRoots` lists the folder first while it is on disk. A `FileChange` of the folder itself has `Root` set, so the
  pages list the roots again: the watcher reports it deleted, and `reportAgentFolder` reports it where PMT makes,
  trashes or restores it. The index never reads them, since the game does not: a file written as script
  there is plain text, and one at a path the game would load in a mod has the hiding `unmounted`.
- The explorer shows it as Agent Notes, in `app.Workspace`'s `AgentFolderColor`.
- `DeleteWorkspace` can take the folder to PMT's trash too, with the workspace's folder around it once that is empty.
  It keeps a folder that holds one of the workspace's mods or that another workspace's agents start in.
- An agent's own instructions file in the user's home (`app.AgentFiles`) can be written like a workspace file.

## Reading and writing

- Writes are refused outside the workspace's mods and its folder, except to a file under review. A write is atomic
  and keeps the file's encoding.
- `CreateCopy` copies a file of the game or of another mod to the same path in a mod, where it overrides the original.
- `Delete` moves a file into PMT's trash, which empties at the next start, so `Restore` can bring it back.
- `TrackEdits` starts the review of a file a coding agent edits, once. The review's baseline is the file's text on
  disk with the agent's edits undone, in the file's own line endings. A file the agent created that is not on disk
  yet has the baseline "". It is refused if an edit's lines are not in the file once, and for the game's files and
  an external mod's. A file outside the workspace is reviewed like any other: its folder is watched from then on, and
  it can be written while its review lasts, so Keep and Undo work on it. Each call names the agent's turn by the
  page's id for it, and the review keeps the file's text from before each turn that changed it. A file under review
  whose edits cannot be undone keeps no text for that turn.
- `ListReviews` lists the files under review, each a `Review`: its place and the lines its text adds and removes
  against its baseline (`files.CountLines`). `Baseline` returns a file's baseline, and `SetBaseline`
  replaces it, which is how the page keeps one change. `KeepFile` ends a review and leaves the file as it is.
  `UndoFile` writes the baseline back, or moves a file the agent created to the trash, and ends the review. Given a
  turn's id it writes the file's text from before that turn, which takes back the later turns' changes too, and the
  review goes on; the review's first turn is undone as the whole review is. It refuses while the editor holds unsaved
  text for the file.
- A review ends on `KeepFile` (which Source control's Discard calls for each file it discards), on `UndoFile`, on
  `SetBaseline` with the file's text on disk, and when the watcher
  reports the file with lines on disk equal to its baseline's, whatever their line endings (a file the agent created:
  when it is deleted). The counts compare lines the same way. The
  reviews live in the session, so closing the workspace drops them and leaves the files as the agent wrote them.
- `ServeHTTP` serves files to the page at `/files`. A DDS or TGA is decoded to PNG first, since the browser cannot
  show it: at the `size` the page draws it, from the smallest mip level that large, else at the `level` it asks
  for. The page keeps its copy while the file's time is unchanged.

## The watcher

The watcher reports a burst of changes on disk together:

```mermaid
sequenceDiagram
  participant Disk as A mod's folder
  participant Watcher
  participant Session
  participant Page as The frontend
  Disk->>Watcher: a burst of changes
  Note over Watcher: the first change starts a timer,<br/>later ones do not reset it
  Watcher->>Session: every path the burst touched, once
  Session->>Session: scan them again into a clone of the mods' index
  Session-->>Page: fs:changed for each path
```

It watches the mods' folders and every folder made under them. Hidden folders are left out, but for the coding agents'
`.claude`, `.codex` and `.github`, and the Workshop listing's `.workshop`.
Renaming or deleting a folder stops watching under it for the move, since Windows refuses to move a folder that is
being watched.

## Mods

A `Mod` is the config's record of a mod with its `Descriptor`, its thumbnail, and whether it is broken (its folder is
missing) or a Workshop mod's copy. The descriptor is the mod's own description: CK3's `.mod` file, or Vic3's and EU5's
`.metadata/metadata.json`. Writing it back keeps the fields PMT does not model. The thumbnail is the picture the
descriptor names, else the mod's `thumbnail.*` file (`findThumbnail`): the one rule for the picture the app shows for
the mod and the one an upload sends.

A mod is the user's own or an external mod: someone else's, which the workspace checks the user's mods against and
PMT never changes or publishes: its files are read only (`Place.ReadOnly`), and every write asks `FindWritable`.
`External` is on its record, set by `AddMod` and `SetExternal`; Steam's copy of a Workshop mod
is always one, whatever its record says, so every page reads the one field. `ListWorkshopMods` lists the mods Steam
has downloaded for an install's game, from the Workshop folder in each of Steam's libraries, to add as external mods.

- `CreateMod` makes a new mod's skeleton: its folder, the folders the game expects, a descriptor, a launcher file
  where the game needs one, and a localization file with only its header. The folder can be any folder, except for a
  game whose launcher reads local mods only from its mod folder (`Game.FixedModFolder`). The launcher file always goes
  in the game's mod folder.
- `ResolveFolder` gives the folder a shell or a program that completes code starts in: the mod that holds the active
  file, else the first mod whose folder exists, else the home folder. A chat starts in the agent folder.
- `Launch` starts the game with its debug flag. When the game exits, `game:exited` says whether it wrote fresher dumps
  than the schema's.

## Files

| file | what it holds |
|---|---|
| `workspace.go` | The service: installs, workspaces, the open, Launch, reading and writing files, serving them. |
| `session.go` | The open session: its documents, buffers, texts and rescans. |
| `definitions.go` | What the game shows of a definition: a text as one line, its picture and painting, a modifier's name, and the number a script value stands for. |
| `mod.go` | Mods, their descriptors, and a new mod's skeleton. |
| `locate.go` | Places: where a file sits, and every copy of a path in load order. |
| `review.go` | The review of a coding agent's edits, and the matching of its hunks to a file's lines. |
| `watcher.go` | The watcher on the mods' folders. |

## Events

| event | data | sent when |
|---|---|---|
| `workspace:opened` | the workspace's id | a workspace is open with its index built |
| `workspace:failed` | the error's text | a workspace could not be opened |
| `workspace:closed` | nothing | the open workspace closed |
| `install:scanning` | a `Scanning` | an install's scan reports a stage |
| `install:scanned` | the install's id | an install's scan finished |
| `fs:changed` | a `FileChange` | a file of the open workspace changed on disk, and the index has it; or the agent folder came or went |
| `game:exited` | whether the dumps are fresher | the launched game exited |
| `review:changed` | the file's path | a file's review started, its baseline or its text on disk changed, or the review ended |

## Terms

- **Session**: the open workspace as every service reads it.
- **Document**: one file parsed once in the dialect of its format.
- **Buffer**: the document of the editor's text for one open file.
- **Review**: a file a coding agent edited that the user has not kept or undone yet. The session holds it.
- **Baseline**: a reviewed file's text from before the agent's edits that are not kept, in the file's own line endings.
- **Hunk**: one run of lines an agent's edit changed in a file, as its lines before and after the edit.
- **Place**: where one file sits in the workspace.
- **Workspace**: one recorded workspace as the pages list it: its install, its game and its mods.
- **Mod**: one mod of the open workspace: the recorded mod with its descriptor.
- **Descriptor**: a mod's own description, as its game writes it.
- **Broken**: a mod whose folder is missing.
- **External mod**: someone else's mod, which the workspace checks the user's mods against and PMT never changes or
  publishes.
- **AgentFolder**: the workspace's folder that its agents start in.
- **Watcher**: what watches the mods' folders and the agent folder, and reports a burst of changes together.
- **State**: the open workspace as the frontend sees it.
- **FileText**: a file's text in its encoding, with its place and the editor's draft.
- **FileChange**: one file that changed or was deleted on disk.
- **Patches**: the session's copy of the game's patches, which [patch](../../internal/patch/README.md) loads and the
  open and the patch service's refresh each store (`LoadPatches`).
- **Range**: the versions a mod's patches run from and to. The end is the install's version, and the start is
  `Mod.Start`, as `patch.ResolveStart` gives it. `ListModPatches` gives the range's patches.
- **Install versions**: the version each recorded install of a game is on, once each (`ListInstallVersions`), which
  the digest's dumps and the snapshots are kept for.
- **Mod base**: the game version a mod with no readable supported version is compared from, kept in the mod's
  record and written by `UpdateMod`.
- **Scanning**: one stage of an install's scan, in words, with the percent of its files done, or -1 for a stage that
  reports none.
