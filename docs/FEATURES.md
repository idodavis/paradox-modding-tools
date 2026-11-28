# Features

What Paradox Modding Tools (PMT) does, page by page, for a modder. Getting it and setting it up is in the
[README](../README.md). What comes next is in the [roadmap](ROADMAP.md), and how it is built is in the
[architecture](ARCHITECTURE.md).

PMT works on one workspace at a time: a game install and the mods you load with it, in load order. Every page below
reads that workspace. Each page also has its own Help, in the top bar's gear menu or F1.

- [Features](#features)
  - [Library](#library)
  - [New workspace](#new-workspace)
  - [IDE](#ide)
  - [Almanac](#almanac)
  - [Health](#health)
  - [Patch Center](#patch-center)
  - [Publish](#publish)
  - [Settings](#settings)
  - [The IDE's parts](#the-ides-parts)
    - [Visual view](#visual-view)
      - [GUI](#gui)
      - [CoA](#coa)
    - [Save as DDS](#save-as-dds)
    - [Source control](#source-control)
    - [Wiki pane](#wiki-pane)
    - [Terminal](#terminal)
    - [Assistant](#assistant)
    - [Pop-out windows](#pop-out-windows)
  - [External mods](#external-mods)
  - [Each game](#each-game)
    - [Crusader Kings III](#crusader-kings-iii)
    - [Victoria 3](#victoria-3)
    - [Europa Universalis V](#europa-universalis-v)
  - [Each system](#each-system)

## Library

![Library](images/library.png)

Your workspaces, grouped by game. The active one is at the top. Open another's card to make it active, then press
**Open IDE** to start working. The PMT logo in the top bar goes back here.

- **New workspace** starts the setup, and so does the button on each game's group. **New mod** makes a new mod, or adds
  one to the open workspace.
- Every workspace's menu has **Launch the game**, which starts the game with its debug flag, and **Settings**. When the
  game closes, PMT says what your mods logged. If the game wrote fresher documentation, it offers to scan the install
  again.
- **Remove from PMT** takes a workspace out of PMT. Your mod folders stay on disk.
- A new modder sees a short checklist for a first mod on the card. Settings can turn it off.
- **Reset all PMT data**, in the status bar, removes every workspace, install record and cache. Your mods, the game's
  files and your settings stay.

The status bar also shows the install and its scan, and the version. The version checks for a newer release. Its
Releases list can also install an older one, and PMT restarts into it.

## New workspace

![New workspace](images/new-workspace.png)

Pick the game, the install PMT reads its files from, and the mods you work on. Then name the workspace. PMT finds
Steam's installs itself, and you can add one by hand. Add a mod folder you already have or make a new mod, and drag the
mods into load order. A second list takes mods you only want to check yours against. See
[External mods](#external-mods).

Everything can be changed later in Settings. The new workspace opens on the page you chose to start on.

**Make a new mod** is the short way in for a new modder. Pick the game, name the mod and choose its language, which
starts as the game's base language. The mod goes in the game's mod folder unless you choose another folder. Victoria 3
and Europa Universalis V read local mods only from their mod folder, so they have no choice. PMT shows the folder it
will make, makes a workspace with the mod in it, and opens the IDE. **How a mod works** explains what the mod's folders
are for. Guidance for new modders, in Settings, shows it and the first-mod checklist.

## IDE

![IDE](images/ide.png)

An editor that knows the game's script, localization and GUI files.

- **The explorer** shows your mods in load order, then your external mods, then the game's files. The game's files are
  read only. Edit in a mod folder. The filter on each tree narrows it by path. Ctrl P finds a file by path, and
  Ctrl Shift F searches the text of the files and can replace it.
- **Tabs.** A single click opens a preview tab that the next click replaces. A double click or an edit keeps it. Drag a
  tab to another group, or out to a window of its own. Your open tabs come back when you open the workspace again.
- **Colors.** Every key, value and name is colored by what it is in the game: a command, a field, a definition, a
  link to another scope. A file opens already in its colors, and so does a compare.
- **Hover.** Rest the pointer on a key or a value to see what it is, what it takes and where it is defined. For a
  name, the card shows the copy the game keeps first. For a definition, it also shows the name and description the
  game shows for it, and the comment written above it.
- **A mod's descriptor** (`descriptor.mod`, or `metadata.json`) says what each of its keys is for on hover, and has a
  quick fix that sets the game version it is made for.
- **Go to.** Ctrl click goes to a definition. A search for references finds every use. F2 renames a name in every mod
  file. Alt Left and Alt Right step back and forward through the places you jumped between.
- **Completion** offers what fits the block you are in, and then what fits the value.
- **Problems** show as squiggles with quick fixes. The Problems panel (Ctrl J) lists them for the open files, then the
  compatibility findings from Health about those files. Checks can be switched off one by one in Settings.
- **Override one entry.** In a read-only game file, copy just one entry into your mod. Where the game has entry modes,
  PMT writes the copy with `REPLACE:`.
- **Compare** a mod's file with the game's copy, with another file, or with its last commit.
- **Find what fires an event**, an on_action, a decision or a scripted effect from the editor's right-click menu.
- **Entries**, the sidebar's fourth view, lists the file's entries by type, with their titles and keys.
- **Encoding.** A new script or localization file is UTF-8 with a byte order mark, as the games ask; any other text is
  UTF-8. The encoding in the status bar saves the open file in another one.
- **Delete** moves a file to PMT's trash. **Undo** in the message brings it back.
- **The command palette** (Ctrl K) runs any command. Type `>` for the commands and settings.

## Almanac

![Almanac](images/event-graph.png)

Pick a good, a building, a technology or an event in the browser on the left, or on the start page. The browser has a
tab for each, in the game's words, with the game's art: its goods under their categories, its buildings under their
districts or groups, its technologies under their groups in era order, and its events under their folders and
namespaces. Each heading shows how many it holds and the dots of the mods that write them, and the subject's headings
open down to its row. A heading with a canvas of its own, such as a CK3 good category, opens it from its crosshair,
and a search by name or title opens every heading. Click the open tab again to fold the browser to a rail of its
tabs. Whatever you pick is the subject of one canvas: it stands in the middle, what
leads to it is on its left and what it leads to on its right.

| Pick | Drawn as |
|---|---|
| An event, on_action, decision, message or scripted effect | What fires it and what it fires, step by step |
| A good (CK3 also a good category) | The building lines that produce it, with what they consume, and the buildings and needs that consume it |
| A building or a production method | The building opened: its levels as a table and its production methods, with the goods it consumes and produces beside it |
| A Vic3 technology or an EU5 advance | The whole tree, as the game lays it out, with the path to the one you pick lit |
| A CK3 innovation | A grid of era by group, each innovation with its picture, opened at the one you pick |

- Every node carries the dot of the mod or game that writes it. **From** hides what only the unchecked origins
  define, and **Available by** keeps what a technology of that era or an earlier one unlocks.
- A good's side with more than twelve buildings is drawn as the game's own groups. Click a group to open it to its
  first eight; the detail lists the rest. CK3 says of each building whether it produces a good, boosts it by a share,
  or gives it when a need is met.
- Click a production method of an opened building to run it in its group. The card's last row, **With these
  methods**, totals your picks against the first methods: an amount that differs shows theirs struck after it, and
  one they lack says "new".
- A CK3 building's card titles its blocks as the game's tooltip does, as "This County", and shows what each effect
  holds under as chips: the traditions or other things that grant it, a terrain, a trade good, or the condition in
  words. A need written under a condition is dashed on the canvas, with its conditions under it.
- An event's canvas picks the kinds drawn, the mods shown, and whether scripted effects are walked into for the
  events they fire; **Reach** sets how deep it goes and how many nodes it draws. Whatever else fires an event, such
  as a Vic3 journal entry, is always drawn.
- A tree reads top to bottom, as in the games, or left to right. An EU5 age can also show the advances of one
  religion, culture or country.
- Click a node to select it; on a tree, the path to it lights. Double-click it to make it the subject, and
  double-click the subject, or a node with no canvas of its own, to open its detail. Back and
  Forward, or Alt+Left and Alt+Right, step through what you opened, from the IDE's editor too.
- The start page shows the game's goods, building groups and trees, the ones you opened last and the things your mods
  define. In the IDE, Ctrl Shift G opens the name under the cursor.
- The detail opens from the last button of the row over the canvas. It has an Overview, the links both ways and the
  script. The Overview says what the thing is, what it gives and what it says in the game's words, and leaves out
  what its canvas already shows. **Modified by** lists the modifiers set on it or on its groups, by where they apply,
  each with the least and the most it is set to and what sets it. Click anything it
  names, such as a building a technology unlocks, to open that in Almanac. If it replaces the game's copy, you can
  compare the two.
- A dashed node of an event's canvas is one the depth stopped at, and a group that says "N more" holds the rest; click
  either to open it.
- On an event's canvas, a hidden event is hatched and a message is drawn as a toast. A delayed firing is dashed, one
  through a scripted effect dotted, and hovering a line shows the conditions it fires under. Firers that reach the
  subject only round a loop of its own chain fold into a "↺ more firers" pill.

A weight is the number as written, marked where blocks change it. A trigger is shown, never worked out. A CK3 message
sent without a type is not drawn. CK3 has no prerequisites between innovations, so its grid has no wires.

## Health

![Health](images/health.png)

Three questions, each with its own panel, worst rows first:

- **Compatibility:** how your mods touch the same things.
- **Mods:** whether each mod is sound on its own.
- **Game log:** what the game's last run logged.

Every finding has a level by how much the game loses. **Critical:** the game loses a whole file, definition or mod.
**Error:** it skips one line or value and goes on. **Warning:** it may be fine, or only show the wrong text. **Info:**
how things are.

- **Compatibility** explains how your game picks between two copies, and what the load order can change. Drag the order
  to preview another one, then save it or drop it. A preview reads no file again: the problems inside a file stay
  as the saved order reads them until you save. Where another order would fix a clash, **Try this
  order** previews it. Open a finding to see each copy and put the two side by side. You can ignore the clashes between two mods.
- **A mod's view** says which mods it is judged with, counts what it holds and shows how much of its text each language
  covers. **Write the missing keys** adds the keys a language lacks, with the base language's text as the placeholder.
- **The game log** lists the lines from your mods apart from the game's own. Open it in the IDE, or let it follow the
  log while you play.

## Patch Center

![Patch Center](images/patch-center.png)

What the game's patches changed, for the game of the open workspace, and what that means for your mods.

- **Your mods** counts, for each mod, what changed between the version it is made for and the game's version now:
  names the game renamed or removed that the mod still uses, game files that changed under the mod's copies, and
  the notes that name what the mod holds. Open a name where the mod uses it. A changed game file opens your
  copy by its name, or compares it with the game's file as it is now. The same findings show in the editor and in Health.
- A mod that names no game version asks which version to compare from. Once you have brought a mod up to date,
  **Set the game version** opens its descriptor at the version line, where the editor's quick fix writes the game's
  version. Mods that are not yours are listed and never changed.
- A dot on the Patch Center tab says a patch changed something under a mod of yours. External mods never light it.

![A version's modding digest](images/patch-center-digest.png)

- **A version** shows its patch notes from the wiki, the Modding Co-op's digest where it has written notes, the
  script keys and data functions it changed, and the game files it changed. Ctrl F finds in what is shown.
- **The modding digest** lists the version's breaking changes and new features. Each article names the mods of yours
  it touches, with how many of their files and uses, and the contents beside it mark them by color.

![A version's script changes](images/patch-center-changes.png)

- **Script changes** and **Data types** list every effect, trigger, scope, modifier, on_action and data function the
  version added, changed or removed. Open one for what it takes, what changed in each version, and the game's own
  example.
- **Game files** lists each file the version added, changed or removed, and marks the ones your mods replace.

The notes come from the game's wiki. What each version of Victoria 3 and EU5 changed comes from their Modding
Co-op's digests. Crusader Kings III has no digest, so PMT ships what it compared itself: every change from 1.19 on, and
the script changes of 1.0.3 to 1.10.2. For any game, PMT also compares each new version itself when the game updates.
PMT reads all of it when it starts and keeps it.

## Publish

![Publish](images/publish.png)

The mod's Workshop page, as players see it. Click the name, tags, requirements, pictures or description to change
them. Every change is saved in the mod's files as you stop typing.

- **The description** is written as it looks on Steam, or as BBCode. Export copies or saves it as BBCode or Markdown.
- **The rail** on the right is this update: its version, the game version it is for and its change note. PMT drafts the
  note from the mod's git history. The rail lists what the upload changes on Steam, and a click shows a change
  beside Steam's copy.
- **What an upload sends** shows beside Upload: how many files the upload sends and leaves out. Review lists each file
  left out under the rule that leaves it out, with the mod's own patterns, which are kept in the mod's
  `.workshop-ignore` file. The Workshop page is kept in the mod's `.workshop` folder, which no upload sends.
- **Compare with Steam** is also in the IDE, for the active file's mod.
- **Older versions.** A mod can have a separate Workshop item for an older game version.
- **Paradox Mods** has no way in for tools. Copy the description for it with Export's Copy as BBCode, and paste it in
  the Paradox Launcher.

Steam must be running and signed in as the item's owner. A new item stays private until you make it public on its
Workshop page. PMT never touches an item that belongs to someone else, and never publishes an
[external mod](#external-mods).

## Settings

![Settings](images/settings.png)

Opened from the top bar's gear menu (Ctrl ,), which also switches the theme and light or dark, lists the keyboard
shortcuts and opens Help. It has three groups.

- **App**, for every workspace:
  - Appearance: the theme (PMT, VS Code Modern, Catppuccin, One, Pierre, JetBrains, or a look for each game), light or
    dark, the interface scale, the pages shown, and a simple interface that hides the IDE's advanced parts.
  - Guidance, keyboard shortcuts, the Terminal's default shell, and Agents and tools.
- **IDE**, for every workspace: the editor, the explorer, the language features, the Visual view and the wiki. The
  Health checks, which pick the problems the editor shows, are kept for each workspace.
- **Workspace:**
  - General: the name, the localization language, the page it opens on and the IDE's start.
  - Game install: the install this workspace reads, and **Launch**.
  - Mods and load order: drag to reorder. Each mod's card has its calendar, its Workshop link, what an upload leaves
    out, and its [external mod](#external-mods) switch.

## The IDE's parts

### Visual view
#### GUI
![The GUI Visual view](images/visual-view-gui.png)
#### CoA
![The Coats Visual view](images/visual-view-coat.png)

A GUI file or a coat of arms file can open as a picture instead of code. Switch with the Code and Visual buttons at the
end of the tab, or Ctrl Shift V.

- **A GUI window** is drawn from the game's own files, with the texts, pictures, colors and fonts the game would use.
  Where the game fills in data while it runs, such as a portrait or a number, PMT shows a stand-in.
- **States.** The panel lists the widgets with each property as written, and the states that show or hide them. Pick
  one to see the window change. The window opens as the game opens it.
- **A coat of arms** is drawn from its layers: the pattern, the emblems and the colors. The panel lists the layers and
  lets you add, move and remove them.
- Click a widget or a layer to see where it is written. The Structure list in the sidebar lists everything the file
  draws.
- Tools over the picture: Save picture, the resolution or the coat's frame, Bounds, Grid, and the code beside the
  picture.
- **A Markdown file** has the same switch. Its Visual shows the text as it reads, with a toolbar to edit it there, in
  its own tab.

PMT writes your changes to the code in the editor, so undo works as it always does.

### Save as DDS

![Save as DDS](images/save-as-dds.png)

Right-click a PNG or TGA picture, or a folder of them, and choose **Save as DDS**. PMT writes a `.dds` beside each one,
in B8G8R8A8 (uncompressed and exact), BC1 (an eighth of the size, each pixel opaque or clear), BC3 (a quarter of the
size, with full alpha) or BC7 (a quarter of the size, and much closer to the picture than BC3). Mipmaps are optional.
The image view has the same button. PMT starts from the settings of the DDS already beside the picture, or else of the
game's own DDS at that place, and offers that DDS's format when it is another one.

### Source control

![Source control](images/source-control.png)

The sidebar's third view runs the git installed on your computer on each of your own mods that is a repository. Each
repository has a section with its branch, its commit box and its changes. A branch that is only on your computer shows
Publish, and with nothing to commit the commit button publishes or syncs the branch. The Graph shows the history of
the active file's repository. An external mod is someone else's: PMT shows no repository of it and never starts one
in it.

Diffs open as tabs. Merge conflicts are resolved in the editor. PMT reimplements none of git, so git must be installed.

### Wiki pane

![Wiki pane](images/wiki-pane.png)

The Wiki button at the end of the editor's tabs (Ctrl Shift W) opens the wiki's pages for the file you are in. It
can follow the open file. It also holds the **Lexicon**: the game's triggers, effects and scopes, each with where the
game's own files use it. Look a name up from the editor's right-click menu. **Changed since** lists only what the
game added, changed or removed after a version.

### Terminal

![Terminal](images/terminal.png)

A shell in the IDE's bottom panel, started in the folder of the mod you are editing. It shows file names with a line
number in its output as links to the file. Windows offers PowerShell, Git Bash and WSL where they are installed. Linux
offers your `$SHELL` and the shells in `/etc/shells`. Settings picks the default. The Terminal can also move to a
window of its own.

### Assistant

![Assistant](images/assistant.png)

A pane that chats with a coding agent: Claude, GitHub Copilot, Codex, or one of your own. Each runs on your computer
and signs in to its own account. PMT never sees it. PMT installs the agent for you from the Agent Client Protocol's
registry into its own folder, with Node if your system has none new enough.

- The agent is given PMT's tools, so it finds names, problems, Health's findings and what Almanac draws as PMT does, with
  your unsaved text. It can also read what each game version changed, which is what it needs to bring a mod up to date
  after a patch. The same tools can be added to an agent you run yourself.
- What it asks permission for shows in the session. Nothing opens before you choose. PMT's own tools that only read
  need no asking. **Always allow** is remembered for that agent and tool, and Settings lists what is allowed, to remove.
- A new session starts with the model, effort and mode the agent was last given.
- What the page has in front of you goes with your prompt as an attachment.
- **Follow the agent** opens the files it reads.
- **Review its edits** in the editor. A file the agent changed shows as a diff against how it was, with **Keep** and
  **Undo** over each change and for the whole file. What you type outside the changes stays yours. The pane's **Files
  to review** lists each file still waiting, with Keep and Undo for it and for all of them at once.
- **Tab completion** in the editor comes from GitHub Copilot, which has its own sign-in in Settings › Agents, and a
  switch there. Until you sign in, Settings, the pane and the status bar say so. Claude and Codex do not complete code.
- The ring in the prompt box shows how full the agent's context window is. Click it for the window and for the plan's
  usage.

### Pop-out windows

![A pop-out window](images/pop-out.png)

Drag an editor tab out of the window to make a window of its own for it. Every page but the IDE can open in a window
of its own from the top bar, so Health can sit on a second screen. The Terminal and the Wiki pane can too. Game files,
External mods and a mod's folder open in a window with their own editors: a file of theirs opens there, from their
explorer or from any other page. A window can hand its tabs back to the main window.

## External mods

![External mods](images/external-mods.png)

Some mods in a workspace are not yours: a Workshop mod you subscribe to, or a copy of someone else's work. Add them as
**external mods** to check your own against them. PMT keeps an external mod read only, never publishes it, and keeps
it out of your totals.

- **Adding.** Settings and the IDE have an add menu: a mod of yours, an external mod, or **From the Workshop**, which
  lists the mods Steam has downloaded for your game. Steam does not have to be running. The new workspace setup has a
  second list for them.
- **Read only.** PMT changes nothing in an external mod: no edit, no new file, no copy into it, and no git. To change
  one, make a mod of your own for the changes.
- **A Workshop copy is always external.** Any other mod has an **External mod** switch on its card; switch it off for
  a mod that is yours, and it can be edited again.
- **The explorer** puts external mods under their own heading, "External mods · never published".
- **Health** judges the mods together, so it still finds where yours clash with theirs. Its rail lists "Your mods" and
  "External mods" apart, and the totals count yours only.
- **Publish** greys external mods in its mod menu. If you pick one, the page is blurred under a note that says why and
  how to publish your own version: copy its folder, add the copy as a mod of yours, and give it a new name. A mod of
  yours whose Workshop item belongs to another Steam user is held back the same way.

## Each game

### Crusader Kings III

Every page works. A mod's descriptor is its `.mod` file. When two events share an id, the game keeps the one with the
highest `id_override_priority`, and Health's Compatibility view explains how the game picks. The Visual view draws
CK3's GUI windows and coats of arms. Almanac follows CK3's events, on_actions, decisions and messages, and answers about its goods, building levels and
innovations.

### Victoria 3

Every page works. A mod's descriptor is `.metadata/metadata.json`. A mod changes a definition the game already loaded
by writing `REPLACE:` before its name, and the editor knows the entry modes. Where two events share an id, the game
keeps the first one loaded. The Visual view draws Victoria 3's GUI windows.

### Europa Universalis V

EU5 is partial. All the pages open an EU5 workspace and read EU5's files. The game is the newest of the three and the
least tested here, so you may meet more gaps than in CK3 and Victoria 3: a hover card with nothing in it, a check that
is wrong, a window drawn with stand-ins. Please report them.

What EU5 has:

- The editor, with hover, completion, go to and rename, over EU5's three stages (`in_game`, `main_menu` and
  `loading_screen`).
- Entry modes such as `INJECT:` and `REPLACE:` before a name, which the editor knows and checks.
- Almanac, Health, the Patch Center, the Visual view and Publish.

EU5 has no Linux build. On Linux it runs through Proton, PMT finds its documents folder in Steam's Proton folder, and
PMT cannot start the game for you. See [Each system](#each-system).

## Each system

PMT runs on Windows 10 and 11 and on desktop Linux. macOS is not supported.

| | Windows | Linux |
|---|---|---|
| Needs | Microsoft Edge WebView2 | GTK 4 and WebKitGTK 6 |
| Steam installs | Steam's default and extra libraries | Native Steam, Flatpak Steam and extra libraries |
| Terminal shells | PowerShell, Windows PowerShell, Git Bash, WSL | `$SHELL` and the shells in `/etc/shells` |
| Launch | CK3, Victoria 3 and EU5 | Where the game has a Linux build |
| EU5 | Native | Through Proton. PMT cannot start it, and publishing EU5 to the Workshop from Linux is untested. |
| Your data | `%AppData%` and `%LocalAppData%` | `~/.config` and `~/.cache` |

Everything else is the same on both. Setup and troubleshooting are in the [README](../README.md).
