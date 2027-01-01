# Features

Everything Paradox Modding Tools (PMT) does, page by page. To install it, see the [README](../README.md). What is
planned is in the [roadmap](ROADMAP.md).

Each page also has its own Help: press F1, or open the gear menu in the top bar.

## Contents

- [Words to know](#words-to-know)
- [The game's script docs](#the-games-script-docs)
- [Library](#library)
- [New workspace](#new-workspace)
- [Home](#home)
- [Code](#code)
  - [Finding your way](#finding-your-way)
  - [Reading script](#reading-script)
  - [Writing script](#writing-script)
  - [Visual view](#visual-view)
  - [Save as DDS](#save-as-dds)
  - [Source control](#source-control)
  - [Wiki pane](#wiki-pane)
  - [Terminal](#terminal)
- [Agents](#agents)
  - [What PMT gives an agent](#what-pmt-gives-an-agent)
  - [The agent folder](#the-agent-folder)
  - [Subagents](#subagents)
  - [Background commands](#background-commands)
  - [Checklist and plans](#checklist-and-plans)
  - [Reviewing its edits](#reviewing-its-edits)
  - [Sessions and prompts](#sessions-and-prompts)
  - [What an agent may do](#what-an-agent-may-do)
  - [Agents in the rest of PMT](#agents-in-the-rest-of-pmt)
  - [Which agent has what](#which-agent-has-what)
  - [Settings for agents](#settings-for-agents)
- [Almanac](#almanac)
  - [Getting around](#getting-around)
  - [Goods](#goods)
  - [Buildings](#buildings)
  - [Technologies](#technologies)
  - [Events](#events)
- [Health](#health)
- [Patch Center](#patch-center)
- [Publish](#publish)
- [Settings](#settings)
- [Pop-out windows](#pop-out-windows)
- [External mods](#external-mods)
- [Each game](#each-game)
- [Windows and Linux](#windows-and-linux)

## Words to know

| Word | What it means |
|---|---|
| **Vanilla** | The game's own files, without any mod. PMT calls them the game's files and never changes them. |
| **Workspace** | One game install and the mods you want to work on or view together. PMT indexes them together for its editing and compatibility features. |
| **Load order** | The order the game reads your mods in, after its own files. The launcher calls the list a playset. |
| **Disabled mod** | A mod that keeps its place in the load order and is not loaded, neither in PMT nor by Launch. You can still edit its files. Load Order has a switch for each mod. |
| **Descriptor** | The file that names a mod and the game version it is for: `descriptor.mod` in CK3, `.metadata/metadata.json` in Victoria 3 and EU5. |
| **Script** | The `.txt` files that say what is in the game and what it does. |
| **Definition** | One thing written in script: a trait, an event, a building, a decision. Its name in script is its **key**, as `brave` in `brave = { … }`. |
| **Override** | Your mod's version of something vanilla has. Write the same key to change one definition, or put a file at the same path to replace the whole file. |
| **Entry mode** | In Victoria 3 and EU5, the word before a key that changes a vanilla definition: `REPLACE:` takes its place, `INJECT:` adds to it. |
| **Effect** | Script that changes the game, as `add_gold = 100`. |
| **Trigger** | Script that checks something and is true or false, as `is_adult = yes`. |
| **Scope** | What a line of script acts on, such as a character or a country. Each effect and trigger works only in some scopes, and an event target such as `root` moves to another. |
| **On action** | A moment in the game that runs script, such as a birth or a new year. Script writes it `on_action`. |
| **Modifier** | A bonus or a penalty, as `monthly_prestige = 1`. |
| **Localization key** | The name of a text in a `.yml` file. Script names the key, and the game shows the text in the player's language. Modders say loc key. |
| **`error.log`** | Where the game writes what it could not read or run, yours and its own. |

## The game's script docs

The game can write a list of every effect, trigger, scope, modifier, on action and data function it has. Wikis call
these lists the script docs and the data type dumps. PMT reads them to know what fits where you type, what a hover card
says and what to mark as wrong.

PMT ships a copy for each game, so you can start without them. Make your own after a game patch, or when the Library
says they are missing or old:

1. Launch the game from PMT. It starts in debug mode, which turns the console on.
2. Start or load a game. The console does not open in the main menu.
3. Open the console with `` ` `` or `~`, by your keyboard. Type `script_docs`, then `dump_data_types`. Neither prints
   anything, which is normal.
4. Quit the game. PMT sees the new lists and offers to read them.

Go to definition, rename, Health, localization coverage and Almanac work without them.

## Library

![Library](images/library.png)

Your workspaces, grouped by game, with the active one at the top. Click another's card to make it active, and **Open
Code** to start working. Enter and Space open a card too, and a right click shows its menu. The PMT logo in the top bar
comes back here.

- **New workspace** sets one up for a game and its mods. **New mod** makes a new mod with a workspace for it.
- **Game installs…** lists each game's installs. You can add one, change its folder, and remove one that no workspace
  uses. **Updated since** beside a version says the game was updated after PMT last read it: start the game once. Where
  the game's files name no version, you can type it.
- **Launch the game**, in a workspace's menu, starts the game in debug mode (CK3 with `-develop` too, so it reloads
  files as you save them). When the game closes, PMT says what your mods wrote to `error.log`.
- The active card counts your mods' problems and says whether the [script docs](#the-games-script-docs) are current.
- **Remove from PMT** takes a workspace out of PMT. Your mod folders stay on disk. PMT asks whether to keep the files in
  the workspace's own folder, `Documents/Paradox Modding Tools/<workspace>`: its agents' notes and its collection's page.
- **Renaming a workspace**, in its settings, renames that folder too, unless it holds a mod or another
  workspace's agents. Close its agents' sessions first.
- **Reset all PMT data**, in the status bar, removes every workspace, install record and cache. Your mods, the game's
  files, your settings, the history of the games' versions and the workspaces' own folders stay.

The status bar shows the game's version and when PMT last scanned it. Click PMT's own version to check for a newer
release, or to install an older one.

## New workspace

![New workspace](images/new-workspace.png)

Pick the game, add mods, put them in load order, and name the workspace. PMT finds the games Steam installed, and you can
add an install by hand. What you fill in is kept for each game until the workspace is made. You can change all of it
later, in Settings and in Load Order.

- **Add mods** lists the playsets of the game's launcher, the local mods in the game's mod folder, and the Workshop
  copies Steam has downloaded. You can also browse for a mod's folder. A local mod is Yours or
  [External](#external-mods).
- **New mod** makes one with the workspace. Name it, and give it a description, a thumbnail and the mods it needs.
  **Files Created** lists what PMT puts on the disk, and you can leave out the folders you do not want. The mod goes in the
  game's mod folder. CK3 can read a mod from any other folder too; Victoria 3 and EU5 read local mods only from there.
- **Warnings** lists the mods made for another version of the game, and those a playset has off or that are missing.

**How a mod works** explains, with your game's own files as the example, how the game reads a mod beside vanilla and
whose copy it keeps.

## Home

The page a workspace opens on. **Open it in Code instead**, at the bottom, changes that for this workspace.

- **Recent Files** has the file you last worked in, at its line. **Open in Code** goes back to it, with the other files
  that were open.
- **Updates** lists what is newer than when you last left the workspace: the game, and each Workshop mod with its
  **Change notes** on Steam.
- **Problems** has any mod whose folder is missing, then up to three errors of your own mods. Pick one to open it in
  Load Order or Health.
- **Mods** lists the mods in load order, with those that were updated, made for another version, or have problems.
- **New** makes a file or a mod, and **Launch** starts the game with the workspace's mods.

## Code

![Code](images/ide.png)

Where you write your mod: script, localization and GUI files, with vanilla beside them.

### Finding your way

- **The explorer** has two sides. **Files** shows **Your Mods** in load order, **External Mods**, **Folders** and
  **Game Files**. External mods and game files are read-only. Drag a file or a folder from those two onto a mod or a
  folder of yours to copy it there, to the same path. Between your own, a drag moves it, and with Ctrl it copies. You
  can cut, copy and paste files, and drop or paste files from the system's file manager. A right click opens the
  Terminal in any folder. F3 filters a section's files by path. The sections share the height as in VS Code: a folded
  one is its header alone, and **Expand all** and **Collapse all** in a header open or fold everything in it.
- **Folders** holds folders that are no mods, such as scripts, code or assets, beside the
  [agent folder](#the-agent-folder). Editing, search, git, the Terminal and agents work there as in a mod, and each
  file has the colors of its own language. The game reads nothing there, so no check runs on it. Search leaves out what
  a `.gitignore` does.
- **Definitions**, the explorer's other side, lists what each mod and the game define, such as events, traits and
  decisions, in groups, with their titles and keys. A click opens one, and its menu finds its references or overrides
  it in a mod.
- **Find a file** by path with Ctrl P. **Search the text** of every file, and replace it, with Ctrl Shift F.
- **Tabs:** a single click previews a file, and the next click replaces it. A double click or an edit keeps it. Drag a
  tab beside another, or out to a window of its own, or drag files from the explorer onto the editor. Ctrl Tab goes to
  the last tab. Your tabs come back when you open the workspace again.
- **The breadcrumbs** over the script show where you are, with the title the game shows. Click the file's name to find
  one of its definitions by title or key.
- **The command palette** (Ctrl K) runs any command. Type `>` for the commands and settings.

### Reading script

- **Hover** any word of a script, localization or GUI file to see what it is, what it takes, which scopes it works in
  and where it is defined. For a definition it shows the name and description players see, and the comment written above
  it. When several mods define it, the copy the game uses is first. For the path of a texture it shows the picture.
- **Colors** tell apart effects, triggers, event targets, definitions and the rest, in every file and compare.
- **Go to definition** with Ctrl click. **Find references** lists every use of a key. Alt Left and Alt Right step back
  and forward through where you were.
- **What fires this?** Right-click an event, on action, decision or scripted effect to list what fires it.
- **Compare** a file of your mod with vanilla's copy, with another file or with its last commit.

### Writing script

- **Completion** offers the effects, triggers, keys and values that fit the block and the scope you are in, your own
  scripted effects and triggers among them.
- **Problems** are underlined as you type, such as an effect in the wrong scope, a key that nothing defines, a missing
  localization key or a brace left open. Many have a quick fix. The Problems panel (Ctrl J) lists them for the open
  files, with the conflicts Health found in them. **Health Checks**, in Settings, turns each check on or off.
- **Override one definition:** right-click it in a vanilla file to copy just that one into your mod. Where the game has
  entry modes, the copy starts with `REPLACE:`.
- **Rename** (F2) changes a key in every file of your mods, with the localization keys the game makes from it.
- **Undo** (Ctrl Z) takes back a rename, a fix, an override or a Replace all in every file it changed, and Ctrl Y does it
  again. A file you typed in since is left as it is, and PMT names it.
- **The descriptor** says on hover what each of its keys is for, and has a quick fix that sets the game version.
- **Encoding:** a new script or localization file is UTF-8 with a byte order mark, as the games need. The status bar
  can save the open file in another encoding.
- **Delete** moves a file to PMT's trash, and **Undo** in the message brings it back.

### Visual view

![A coat of arms in the Visual view](images/visual-view-coat.png)

Open a coat of arms file as a picture instead of script, without starting the game. Switch with the **Visual** button at
the end of the tabs, or Ctrl Shift V. Each tab keeps its own view, so a coat and its script can stand side by side.

- **The coat** is drawn from its pattern, emblems and colors. The panel lists its layers, and you can add, move and
  remove them.
- **Click a layer** in the picture to see where it is written and to change it.
- **The coat's name** over the picture opens a gallery of the file's coats, to find one by its title or key.
- **Tools:** save the picture, pick the coat's frame, show a grid, or put the code beside the picture.

Your changes are written to the file in the editor, so undo works as always. A Markdown file has a **Rich Text** button
there, to read and edit it as it looks. Only the paragraph, list or table you type in is written again, and all else in
the file stays as it was.

### Save as DDS

![Save as DDS](images/save-as-dds.png)

The games read textures as `.dds`. Right-click a PNG or TGA, or a folder of them, and choose **Save as DDS**. PMT writes
a `.dds` beside each one.

| Format | Good for |
|---|---|
| B8G8R8A8 | Exact, and the largest |
| BC1 | An eighth of the size. Each pixel is solid or clear |
| BC3 | A quarter of the size, with full transparency |
| BC7 | A quarter of the size, and much closer to the picture than BC3 |

Mipmaps are optional. PMT starts from the settings of the DDS already there, or of vanilla's at the same path.

### Source control

![Source control](images/source-control.png)

Git for each of your mods and folders that is a repository, in the sidebar: its branch, its changes, its commit box and its history.
A branch that is only on your computer can be published from here. Diffs open as tabs, and merge conflicts are resolved
in the editor. A merge under way is committed or aborted here, and Git Output shows each command you ran with what git
printed.

PMT uses the git on your computer, so install git first. It never runs git in an external mod.

### Wiki pane

![Wiki pane](images/wiki-pane.png)

The game's modding wiki beside your file. The Wiki button at the end of the tabs (Ctrl Shift W) opens the pages about
the file you are in, and can follow you from file to file.

**The Lexicon**, in the same pane, lists your game version's effects, triggers, event targets, scope types, modifiers,
on actions and data functions, each with where vanilla uses it. Look one up from the editor's right-click menu.
**Changed since** lists only what changed after a game version.

### Terminal

![Terminal](images/terminal.png)

A shell at the bottom of Code (Ctrl `` ` ``), or in a window of its own, started in the folder of the mod you are
editing. A file name with a line number in its output is a link to that line. Windows offers PowerShell, Git Bash and
WSL where they are installed, and Linux your `$SHELL` and the shells in `/etc/shells`.

## Agents

![An agent beside the editor](images/agents.png)

If you use a coding agent, you can run it inside PMT, beside any page. **Claude, GitHub Copilot and Codex** work out of
the box, and Settings can add an agent of your own. Every other part of PMT works without one.

Open the agent pane with **Ctrl Alt I**, or the button beside the search box. PMT installs the agent for you. It runs on
your computer and signs in to your own account with its maker, which PMT never sees.

### What PMT gives an agent

An agent alone can only read files and guess at Paradox script. In PMT it looks things up, with the text you have not
saved yet:

- **In script:** any key's definition, uses and hover card, the problems in a file, every copy of a file in load order,
  and the rules for which one the game keeps.
- **In the game:** `error.log`, the installed DLC, the wiki, the effects, triggers and scopes of your version, and what
  each game patch changed. That last is what it needs to patch a mod.
- **In PMT:** what Health finds and what Almanac draws.
- **In pictures:** textures, and a coat of arms layer by layer.
- **On Steam:** your mod's Workshop page, to write its change note.

It can also open a page or a file in PMT to show you something, and start the game. PMT's tools that change a file,
such as override, rename, fix and format, show the change before they make it. No tool publishes.

What you are looking at goes along with your prompt: the open file and your selection, or the page. The pane suggests
tasks for it, such as fixing a file's problems, explaining why an event fires, or patching your mods for the latest
version.

### The agent folder

![A plan in the agent folder, waiting to be approved](images/agent-plan.png)

Each workspace has a folder of its own for its agents: `Documents/Paradox Modding Tools/<workspace>/agent_notes`. They
start there and keep their **plans, scripts and notes** there, so those never end up in your mod or on the Workshop.

- The explorer shows it under Folders, as Agent Notes, and you open and edit its files like any other.
- **Instructions and skills:** put an `AGENTS.md` in it, or a skill in its `.agents/skills`, and every agent in the
  workspace follows it. Your mods' own instruction files and skills are read on top. A session's first line says what
  the agent follows, as "Claude follows 3 instruction files and 1 skill".
- Where an agent does not read a file by itself, PMT asks it to. [Settings](#settings-for-agents) shows every file and
  what each agent does with it.
- If an agent writes a game file there by mistake, the explorer marks it **not in a mod**, and **Move to a mod** puts it
  at the right path.
- Settings can pick another folder or go back to the default one, and pick its color in the explorer.

### Subagents

![Three subagents at work](images/agent-subagents.png)

An agent can split a big job up and give the parts to subagents, which work at the same time. PMT lists them above the
prompt box as they run:

- Each shows its task, how long it has run, and every file and tool it uses as it uses it.
- **Its whole conversation** opens what it was told, what it found and what it answered.
- Stop one and let the rest go on, where the agent allows it.
- The ones that ended stay in the list, so you can look back at them.

### Background commands

![A command running in the background](images/agent-background.png)

An agent can leave a command running while it goes on with its work, or after it has answered: a long script, or one
that follows `error.log` while you play. PMT keeps each in sight above the prompt box:

- See its last lines as they come, and how long it has run.
- **Whole output** opens all of it.
- Stop one when you no longer need it. On Windows, what Claude started through Git Bash, such as `tail`, can keep running
  until you close the session: Git Bash cuts its programs loose, so Claude's stop misses them.

### Checklist and plans

- **The checklist** is the agent's own list of steps. The row above the prompt box shows the one it is on, and a click
  opens all of them.
- **Plan**, the switch in the prompt box, has the agent write a plan before it changes anything. The plan is a document
  in the [agent folder](#the-agent-folder), pinned at the top of the session.
- Open the plan in the editor, approve it where you type, or write what to change. **Show changes** compares the new
  plan with the one before.

### Reviewing its edits

- A file an agent changed opens as a diff against how it was, with **Keep** and **Undo** over each change and for the
  whole file. What you type outside its changes stays yours.
- **Files to review** in the pane lists every file that waits, to keep or undo one by one or all at once. The explorer
  marks them too.
- **Undo this turn** puts the files back to how they were before one answer. For an earlier answer, what later ones
  changed in the same files goes too.
- When a turn ends, PMT says how long it took, what it cost in tokens and money, which files changed, and **any problems
  it added to your mod**, with a button to fix them.
- **Follow** opens each file as the agent reads or changes it.

### Sessions and prompts

- **Talk to it while it works.** Claude and Codex take your message into the turn they are on. Copilot's waits in a
  queue, unless you stop the turn and send it.
- **Type @** to attach a file or a definition by its key, or **/** for the agent's commands, skills and subagents. The
  same list can make a new skill. Paste a picture, or drop a file on the prompt box.
- **Run several sessions at once**, with a dot for each that is working, done or needs you. Rename, duplicate, archive
  or delete them. Show one over the whole window, or in a window of its own.
- **Edit** an earlier prompt, **Retry** a turn, or compact a long session. The ring in the prompt box shows how full the
  agent's context is. Click it for your plan's usage.
- **Model, effort and mode** are pickers in the prompt box. A new session starts with what you last picked.

### What an agent may do

- **Vanilla and external mods are read-only**, whichever agent asks.
- **It asks first** before it runs a command or changes a file, as its mode says. PMT's own tools that only read do not
  ask. **Always allow** is remembered for that agent and tool, and Settings can remove it.
- **Shell commands:** PMT cannot see what one does. When an agent asks to run one that names the game's folder or an
  external mod's, PMT says so and never offers to allow it for good. Claude runs commands it knows only read, such as
  `ls`, without asking.
- **A file outside the workspace** is asked about first, then reviewed like any other.
- **A mode that asks nothing**, such as Claude's Bypass permissions, is red, and you confirm it in each session. PMT
  cannot protect vanilla's files from an agent in such a mode.

### Agents in the rest of PMT

- **Ask the agent to change this** (Ctrl I) rewrites what you selected in the editor.
- **Fix with** your agent is on problems, quick fixes, Health's rows and the Patch Center's.
- **The commit message** can be drafted by your agent. This and Ctrl I use the **Quick** model you pick for it, so they
  can run on a faster, cheaper one.
- **Tab completion** in the editor comes from GitHub Copilot, with its own sign-in and switch in Settings.

### Which agent has what

PMT makes the three work as alike as they allow. These are the differences:

| | Claude | GitHub Copilot | Codex |
|---|---|---|---|
| Shows its subagents | Yes | No | Yes |
| Shows its background commands | Yes | No | No |
| Message while it works | Joins the turn | Waits for the turn to end | Joins the turn |
| Duplicate a session | Yes | No | Yes |
| Refuses edits to vanilla by its own rules too | Yes | Yes | No. It starts in a mode where it asks PMT |
| Shell rules of yours | Yes | No | No |
| Tab completion in the editor | No | Yes | No |

### Settings for agents

![Settings › Agents](images/settings-agents.png)

**Settings › Agents** has four tabs:

- **Agents:** install or update each, sign in, and pick the models a chat and a quick job start on.
- **Sessions:** the agent folder, and every instruction file and skill, from your home folder, the agent folder and each
  mod, with what each agent does with it.
- **Permissions:** what you always allow, and Claude's shell rules.
- **MCP:** how to give PMT's tools to an agent you run yourself, such as Claude Code in a terminal.

## Almanac

![A CK3 building in Almanac, a need's conditions open](images/almanac-building.png)

Almanac shows how the game fits together, with your mods in it. Pick an event, a good, a building or a technology. It
stands in the middle: what leads to it is on the left, and what it leads to is on the right.

| Pick | You see |
|---|---|
| An event, on action, decision, message or scripted effect | What fires it and what it fires, step by step |
| A good (in CK3 also a category of goods) | The buildings that produce it and what they use up, and the buildings and needs that consume it |
| A building or a production method | Its levels side by side and its production methods, with the goods it takes and makes |
| A Victoria 3 technology or an EU5 advance | The whole tree as the game lays it out, with the path to the one you picked lit |
| A CK3 innovation | A grid of eras by group. CK3 has no prerequisites between innovations, so it has no lines |

### Getting around

- **The browser** on the left lists the game's goods, buildings, technologies and events under the game's own headings,
  such as districts, building groups, eras and event namespaces. Search by key or by title. Colored dots say which mods
  write something under a heading.
- Click a box to select it, and double-click it to put it in the middle. Back and Forward, or Alt Left and Alt Right,
  step through what you opened.
- In the editor, **Ctrl Shift G** opens the key under the cursor here.
- **From** hides what only the mods you uncheck define. **Available by** keeps only what is unlocked by an era.
- **The detail**, opened from the last button over the canvas, says what the thing is, what it gives and what it says
  to the player, every link it has, and its script. **Modified by** lists the modifiers that change it, the least and
  the most they are set to, and what sets them. Click anything it names to open that. If your mod overrides vanilla's
  copy, you can compare the two.

Almanac shows script and does not run it. A weight is the number as written, marked where script changes it, and a
trigger is shown but never worked out.

### Goods

![An EU5 good in Almanac](images/almanac-good.png)

- More than twelve buildings on a side are drawn as the game's own building groups. Click a group to open it.
- In CK3, each building says whether it produces the good, boosts it by a share, or gives it when a need is met.

### Buildings

- A building with levels opens on level I. Click another level's column for what that level gives and the goods it
  draws.
- Click production methods to pick them. **With these methods** adds up your picks and compares them with the first
  ones.
- A CK3 building uses the headings of the game's tooltip, such as "This County". **Needs** says what each need takes
  and what meeting it gives, as "Supplied with 5 Cereals". A good needed only under a condition has a dashed line.
- **Conditions** are short labels beside what they limit, such as "only with", "only if not" or "must be true 2". Hover
  one to read the triggers in full. A line that lists what grants something starts with "with", "without" or "with none
  of". Any other line has a dot: green must be true, red must not.

### Technologies

![An EU5 age's advances in Almanac](images/almanac-tree.png)

- The tree runs top to bottom as in the games, or left to right.
- An EU5 age can also show the advances of one country, culture or religion.

### Events

![A CK3 event's chain in Almanac](images/almanac-event.png)

- Choose what is drawn, which mods it is from, and whether to look through scripted effects for the events they fire.
  **Reach** sets how far it goes and how many boxes it draws.
- A hidden event is hatched, and a message looks like a toast. A dashed line fires after a delay, and a dotted one fires
  through a scripted effect. Hover a line for the triggers it fires under.
- A dashed box is where the reach stopped, and "N more" holds the rest. Click either to open it. What comes round again
  to the same chain is folded into "↺ more firers".
- **The player reads** shows an event's texts. Texts the game chooses between are framed together, joined by "or" where
  it picks at random and "or else" where it takes the first whose trigger is true.
- A CK3 message sent without a type is not drawn.

## Health

![Health](images/health.png)

What is wrong with your mods, and what to do about it. Three panels, the worst first:

- **Compatibility:** where your mods conflict with each other and with vanilla, and whose copy the game uses.
- **Mods:** what is wrong inside each mod.
- **Error Log:** what the game wrote to `error.log` the last time it ran.

| Severity | What it costs you |
|---|---|
| **Critical** | The game loses a whole file, definition or mod. Often, another mod's copy is used in place of yours. |
| **Error** | The game skips one line or value and goes on. |
| **Warning** | It may be fine, or only show the player the wrong text. |
| **Info** | Not a problem. An override of vanilla that works is listed here. |

- **Open any row** to read what is wrong, why the game uses the copy it does, and what to do. You see each copy and can
  compare the two. You can ignore the conflicts between two mods.
- **How the Game Picks a Copy**, at the top of Compatibility, explains the rules of your game. In all three, the load
  order decides only files two mods have at the same path, and in EU5 also GUI types and templates. Most conflicts
  between definitions are decided by other rules, such as file names and entry modes.
- **Try another load order:** drag the mods to see what would change before you save it. Where another order fixes a
  conflict, **Try this order** shows it.
- **A mod's own view** counts what the mod holds and shows how much of its text each language has. **Write the missing
  keys** adds the missing localization keys to a language, with your base language's text to translate.
- **The error log** keeps the lines from your mods apart from vanilla's own. It can follow the log while you play.
- **EU5 starts:** each bookmark's start is checked on its own, a mod's new start and the files it includes among them.
  A character or a country written in two starts is two, never a clash.

## Patch Center

![Patch Center](images/patch-center.png)

What a game patch changed, and what that breaks in your mods.

- **Your Mods** compares each mod's game version with the game's version now, and lists:
  - the effects, triggers, modifiers and other keys the mod uses that were removed or renamed, each with the line it is
    on;
  - the vanilla files the mod replaces and the definitions it overrides that have changed, each beside vanilla's new
    copy;
  - the breaking changes and new features in the patch notes that are about what the mod has.
- The same rows show in the editor and in Health. A dot on the Patch Center tab says one of your own mods is affected.
- A mod that names no game version asks which one to compare from. When you have patched the mod, **Set the game
  version** opens its descriptor, and a quick fix there writes the new version.

![A version's modding digest](images/patch-center-digest.png)

- **Pick a version** to read its patch notes from the wiki. Ctrl F finds in what is shown.
- **The modding digest** lists the breaking changes and new features for modders. Each names those of your mods it
  touches.

![A version's script changes](images/patch-center-changes.png)

- **Script Changes** and **Data Types** list every effect, trigger, event target, scope type, modifier, on action and
  data function the version added, changed or removed. Open one to see what it takes and what changed in each version.
- **Game Files** lists every file the version added, changed or removed, and marks the ones your mods replace.

Victoria 3's and EU5's digests are written by their Modding Co-ops. CK3 has none, so PMT ships its own comparison:
every change from 1.19 on, and the script changes of 1.0.3 to 1.10.2. For any game, PMT also compares the new version
with the old one when the game updates.

## Publish

![Publish](images/publish.png)

Your mod's Steam Workshop page, as players see it. Click the title, tags, dependencies, gallery or description to
change them. What you change is saved in your mod as you type, and reaches Steam only when you upload.

- **The description** is written as it looks on Steam, or as BBCode. Export copies or saves it as BBCode or Markdown.
- **Update**, on the right, holds the mod's version, the game version it is for and the change note. PMT can draft
  the note from the mod's git history. **Changes on Steam** lists what the upload will change, and a click compares a
  change with Steam's copy, script in its colors and pictures side by side.
- **Upload Contents** lists the files that go up and the ones ignored, each with the rule that ignores it, its file and
  its line. Your own rules are in the mod's `.workshop-ignore` file. The page itself is in the mod's `.workshop` folder,
  which is never uploaded.
- **The upload** shows in the status bar and in every app window, and you can stop it from any. PMT asks before it
  closes over one, and before it leaves out text you have not saved. It says beforehand what Steam would refuse, such as
  a description that is too long, and says in words what Steam refused.
- **Older versions:** a mod can have a second Workshop item for players on an older game version.
- **A collection** holds the mods of a workspace as one Workshop item. Pick it from the mod's name at the top, or
  **Publish as a collection** in Load Order's menu. Each upload puts the mods in load order and writes that order under
  the description. A mod that is turned off or not on the Workshop is not in it. The collection's page is in
  `Documents/Paradox Modding Tools/<workspace>/collection`. Removing the workspace leaves the collection on Steam.
- **Paradox Mods** gives tools no way in. Copy the description with Export › Copy as BBCode, and paste it in the
  Paradox Launcher.

Steam must be running, and signed in to the account that owns the item. A new item stays private until you make it
public on its Workshop page, which PMT opens in the Steam app. PMT never uploads to an item someone else owns, and never publishes an
[external mod](#external-mods).

## Settings

![Settings](images/settings.png)

Open it from the gear menu in the top bar, or with Ctrl ,. The gear menu also switches the theme, lists the keyboard
shortcuts and opens Help.

- **General:** tips for new modders, the pages shown, what a workspace opens with, and messages about errors.
- **Appearance:** the theme (PMT, VS Code Modern, Catppuccin, One, Pierre Soft, JetBrains, or one for each game), light or
  dark, with high contrast or without, and the size of everything.
- **Editor:** its font, how you type, what it suggests and what it shows.
- **Health Checks:** each check by its topic, on or off.
- **Tools:** the explorer, the Wiki, the Visual view and the Terminal's shell.
- **Keyboard Shortcuts:** every command with its keys, which you can change.
- **Agents:** see [Settings for agents](#settings-for-agents).
- **The open workspace**, by its name: its name, localization language and game install, and every setting that has a value
  of its own there. The menu at the end of a setting's row gives it one.
- **Load Order** opens the page of that name. A mod's **Mod Settings** there have its color, calendar, Workshop item and
  **External Mod** switch.
- **Modified:** every setting you changed, each with a way back.

## Pop-out windows

![A pop-out window](images/pop-out.png)

Put parts of PMT on a second screen. Drag an editor tab out of the window, or use the window button in the top bar for
any page but Home. The Terminal, the Wiki pane and the agent pane pop out too. Vanilla's files, external mods and a
mod's folder can each open in a window with editors of its own. A window can hand its tabs back.

## External mods

![External mods](images/external-mods.png)

Mods that PMT reads and never changes. Add them to a workspace to check your mod against them, or to read how they do
something. Every mod has two labels: its **Type** is Yours or External, and its **Source** is Workshop or Local.

- **A Workshop copy is always external**, since Steam writes over changes to it. A local mod is yours until you turn on
  **External Mod** in Load Order, under Mod Settings.
- **In Code and for agents** an external mod is read-only, and PMT never runs git in it. Make a mod of your own for your
  changes.
- **Health** finds where your mods conflict with it, and leaves its own problems out of the totals.
- **Patch Center** does not count it among the mods a patch affects.
- **Publish** never publishes it, and says how to publish a version of your own. A mod whose Workshop item belongs to
  another Steam account is held back the same way.

## Each game

| | Crusader Kings III | Victoria 3 | Europa Universalis V |
|---|---|---|---|
| Support | Every page | Every page | Every page, with gaps |
| Descriptor | `descriptor.mod` | `.metadata/metadata.json` | `.metadata/metadata.json` |
| Your files go in | `common`, `events`, `localization` and the game's other folders | The same | The same, inside `in_game`, `main_menu` or `loading_screen` |
| Changing a vanilla definition | Write the key again. The game mostly keeps the copy it reads last | `REPLACE:` or `INJECT:` before the key where the folder takes them, else the last copy | `REPLACE:` or `INJECT:` before the key |
| Two events with one id | The highest `id_override_priority` | The first one read | The first one read |
| The load order decides | Files at the same path | Files at the same path | Files at the same path, and GUI types and templates |
| PMT launches it with | `-debug_mode -develop` | `-debug_mode` | `-debug_mode` |
| Patch Center's script changes | From PMT's own comparison | From the Modding Co-op's digest | From the Modding Co-op's digest |
| Almanac | Events, goods, buildings, innovations | Events, goods, buildings, technologies | Events, goods, buildings, advances |

Health's **How the Game Picks a Copy** has each game's rules in full.

## Windows and Linux

PMT runs on Windows 10 and 11 and on desktop Linux. macOS is not supported.

| | Windows | Linux |
|---|---|---|
| Needs | Microsoft Edge WebView2 | GTK 4 and WebKitGTK 6 |
| Finds Steam's games in | Steam's default and extra libraries | Native Steam, Flatpak Steam and extra libraries |
| Terminal shells | PowerShell, Windows PowerShell, Git Bash, WSL | `$SHELL` and the shells in `/etc/shells` |
| Files from the file manager | Dropped or pasted into the explorer | Dropped into the explorer |
| Launching the game | CK3, Victoria 3 and EU5 | CK3 and Victoria 3 |
| EU5 | Yes | It has no Linux build and runs through Proton. PMT finds its files, but cannot start it. Publishing EU5 from Linux is untested |
| Your settings and caches | `%AppData%` and `%LocalAppData%` | `~/.config` and `~/.cache` |

Everything else is the same on both.
