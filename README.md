# Paradox Modding Tools

![Paradox Modding Tools — Alpha · CK3 · Vic3 · EU5](docs/images/banner.png)

[![Latest release](https://img.shields.io/github/v/release/idodavis/paradox-modding-tools)](https://github.com/idodavis/paradox-modding-tools/releases)
[![Tests](https://github.com/idodavis/paradox-modding-tools/actions/workflows/test.yml/badge.svg)](https://github.com/idodavis/paradox-modding-tools/actions/workflows/test.yml)
[![Downloads](https://img.shields.io/github/downloads/idodavis/paradox-modding-tools/total)](https://github.com/idodavis/paradox-modding-tools/releases)
[![License](https://img.shields.io/github/license/idodavis/paradox-modding-tools)](LICENSE)

Paradox Modding Tools (PMT) is a free desktop app for making mods for **Crusader Kings III**, **Victoria 3** and
**Europa Universalis V**.

It reads the game's files and your mods together, the way the game does. So it knows every trait, event, building and
localization key in them, which effects and triggers work in which scope, and whose copy the game uses when a mod
changes something vanilla has. You write, check, patch and publish your mod in one window.

- **New to modding?** PMT makes the mod for you, with its folders and its descriptor. It explains how a mod changes
  the game, and shows tips until you turn them off.
- **Already have a mod?** Point PMT at its folder and keep working.

**This is an alpha, so expect bugs.** It runs on Windows and Linux, and is tested on CK3 1.21.1, Victoria 3 1.15.2
and EU5 1.4.9. PMT is unofficial and not affiliated with Paradox Interactive.

[Download](https://github.com/idodavis/paradox-modding-tools/releases) · [Features](docs/FEATURES.md) ·
[Roadmap](docs/ROADMAP.md) · [Contributing](docs/CONTRIBUTING.md) · [All the docs](docs/README.md)

![A CK3 building in PMT's Almanac](docs/images/almanac-building.png)

## What you get

| | |
|---|---|
| [<img src="docs/images/ide.png" width="400" alt="Code">](docs/FEATURES.md#code) | [<img src="docs/images/almanac-good.png" width="400" alt="Almanac">](docs/FEATURES.md#almanac) |
| **[Code](docs/FEATURES.md#code):** write script, localization and GUI files. It completes the effects, triggers and keys that fit where you type, explains any word you hover, and marks mistakes before you start the game. Vanilla's files are beside yours. | **[Almanac](docs/FEATURES.md#almanac):** what fires an event, how a good is made, what needs it, a building's levels and tech trees. |
| [<img src="docs/images/health.png" width="400" alt="Health">](docs/FEATURES.md#health) | [<img src="docs/images/patch-center.png" width="400" alt="Patch Center">](docs/FEATURES.md#patch-center) |
| **[Health](docs/FEATURES.md#health):** which mods conflict and whose copy wins, missing references and localization, and the lines of `error.log` that come from your mods. The worst are first. | **[Patch Center](docs/FEATURES.md#patch-center):** after a game patch, the effects, triggers and modifiers your mod uses that are gone or renamed, and the vanilla files you replace that changed. |
| [<img src="docs/images/agent-subagents.png" width="400" alt="Agents">](docs/FEATURES.md#agents) | [<img src="docs/images/visual-view-coat.png" width="400" alt="Visual view">](docs/FEATURES.md#visual-view) |
| **[Agents](docs/FEATURES.md#agents):** Claude, GitHub Copilot or Codex beside your mod. They look the game up in PMT instead of guessing, work in a folder of their own, show their subagents and background commands as they run, are kept off vanilla's files, and leave each edit for you to keep or undo. | **[Visual view](docs/FEATURES.md#visual-view):** coats of arms drawn as the game draws them, without starting the game. |
| [<img src="docs/images/publish.png" width="400" alt="Publish">](docs/FEATURES.md#publish) | [<img src="docs/images/pop-out.png" width="400" alt="Pop-out windows">](docs/FEATURES.md#pop-out-windows) |
| **[Publish](docs/FEATURES.md#publish):** write your Steam Workshop page, see what an upload will change, and upload it. | **[Pop-out windows](docs/FEATURES.md#pop-out-windows):** put Health, Almanac, the Terminal, the wiki or any tab on your second screen. |

PMT also has git, a terminal, the game's wiki beside your file, PNG and TGA to DDS, and
[external mods](docs/FEATURES.md#external-mods) to check yours against.
[FEATURES.md](docs/FEATURES.md) has all of it, and explains the modding words it uses.

## Download

Get the latest zip from [Releases](https://github.com/idodavis/paradox-modding-tools/releases):

- Windows: `paradox-modding-tools-windows-amd64.zip`
- Linux: `paradox-modding-tools-linux-amd64.zip`

## Getting started

1. **Unzip PMT** into a folder you can write to, such as one in your home folder. Do not use Program Files: PMT
   downloads its updates beside itself.
2. **Run it:** `paradox-modding-tools.exe` on Windows, `paradox-modding-tools` on Linux.
3. **Pick how to start:**
   - **Make a New Mod**, if you have none. Pick the game and name the mod. PMT makes its folder and opens the editor.
   - **Work on a Mod I Have**, if you do. Pick the game and its install, add your mod folders and put them in load
     order. PMT finds the games Steam installed, and you can add one by hand.
4. **Let the first scan finish.** PMT reads the game's files once, and again when the game is patched.
5. **Get the game's script docs** when the Library says they are missing or old. They are the game's own list of its
   effects, triggers and scopes. PMT ships a copy to start from.
   [How to refresh them](docs/FEATURES.md#the-games-script-docs).

PMT keeps itself up to date: the version in the status bar checks for a newer release.

### Windows

PMT runs on Windows 10 and 11.

- The app is not signed yet, so SmartScreen may warn about it. Click **More info**, then **Run anyway**.
- It needs Microsoft Edge WebView2. Windows 11 has it. On Windows 10, install it from Microsoft if PMT does not start.
- Windows on ARM runs the same zip.

### Linux

PMT needs a desktop distro with GTK 4 and WebKitGTK 6:

| Distro family | Install |
|---|---|
| Debian, Ubuntu | `sudo apt install libgtk-4-1 libwebkitgtk-6.0-4` |
| Fedora, RHEL | `sudo dnf install gtk4 webkitgtk6.0` |
| Arch | `sudo pacman -S gtk4 webkitgtk-6.0` |
| openSUSE | `sudo zypper install libgtk-4-1 libwebkitgtk-6_0-4` |
| Gentoo | `sudo emerge gui-libs/gtk net-libs/webkit-gtk:6` |

The Steam Deck, Flatpak and AppImage are not supported, and neither is macOS.

## What PMT changes on your disk

- **The game: nothing.** Vanilla's files and Steam's Workshop copies are read-only in PMT.
- **Your mods: only what you do.** The files you save, make, rename or delete, and the folder of a mod you make. A mod
  you publish also gets a `.workshop` folder, which holds its Workshop page and is never uploaded. A file you delete
  goes to PMT's trash first, so Undo brings it back.
- **The agent folder:** the first time you start an agent in a workspace, PMT makes a folder for it under
  `Documents/Paradox Modding Tools`. You can pick another in Settings.
- **PMT's own folders:** your settings, workspaces, the history of the games' versions, the log and the caches, in the
  two folders under [Uninstall](#uninstall). Updates are downloaded beside the app.
- **Git:** it runs in a mod's folder only when you use Source control there.

An agent's shell commands are the one thing PMT cannot look inside. When an agent asks to run one that names the game's
folder or an external mod's, PMT tells you and never allows it for good. An agent decides itself which commands to ask
about, and one you put in a mode that asks nothing asks about none.

## Troubleshooting

- **Found a bug?** Open Help (F1) and press **Copy diagnostics**. It copies your version, your system, your installs
  and the end of PMT's log. Paste it into a
  [bug report](https://github.com/idodavis/paradox-modding-tools/issues/new/choose).
- **PMT does not open?** Its log is `pmt.log`, in `%LocalAppData%\paradox-modding-tools` on Windows and in
  `~/.cache/paradox-modding-tools` on Linux.
- **Hover or completion lacks something the game has?** The script docs may be older than the game.
  [Refresh them](docs/FEATURES.md#the-games-script-docs).
- **The upload to the Workshop is refused?** Steam must be running, and signed in to the account that owns the item.
- **Want to start over?** On the Library page, **Reset all PMT data** in the status bar removes every workspace,
  install record and cache. Your mods, the game's files, your settings and the history of the games' versions stay.

## Uninstall

PMT installs nothing on your system. To remove it completely:

1. Close PMT and delete the folder you unzipped it into.
2. Delete its two data folders, which **Open PMT's data folder** and **Open PMT's log folder** in Settings, General open:

   | | Windows | Linux |
   |---|---|---|
   | Your settings and workspaces, and the history of the games' versions | `%AppData%\paradox-modding-tools` | `~/.config/paradox-modding-tools` |
   | The log and the caches | `%LocalAppData%\paradox-modding-tools` | `~/.cache/paradox-modding-tools` |

   On Linux, these are under `$XDG_CONFIG_HOME` and `$XDG_CACHE_HOME` instead if you set them. The second folder is
   the large one: it holds what PMT read from the game, and the agents PMT installed.
3. Delete `Documents/Paradox Modding Tools`, if you used agents and want nothing from their folders.
4. If you added PMT's tools to a coding agent yourself, remove the `pmt` server from it the way you added it, such as
   `claude mcp remove pmt` for Claude Code.

Your mods stay as they are. A mod you published keeps its `.workshop` folder, which you can delete if you no longer
want it.

## Check a download

Each release has a `SHA256SUMS` file to check its zips against, and PMT checks every update against it. Each zip is
also attested as built by this repository's workflow; with the [GitHub CLI](https://cli.github.com/),
`gh attestation verify <zip> --repo idodavis/paradox-modding-tools` checks it.

## Community

- **Questions and ideas:** [Discussions](https://github.com/idodavis/paradox-modding-tools/discussions).
- **Bugs and feature requests:** [the issue forms](https://github.com/idodavis/paradox-modding-tools/issues/new/choose).
- **The author on Discord:** [discord.com/users/168438474905616386](https://discord.com/users/168438474905616386).
- **A security problem:** report it privately, as [SECURITY.md](docs/SECURITY.md) says.

Everyone taking part follows the [code of conduct](docs/CODE_OF_CONDUCT.md). To help build PMT, start at
[CONTRIBUTING.md](docs/CONTRIBUTING.md).

## License

[Apache-2.0](LICENSE). See also [NOTICE](NOTICE).
