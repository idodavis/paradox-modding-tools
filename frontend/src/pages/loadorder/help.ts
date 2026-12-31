export const LOAD_ORDER_START = [
  "The game reads the mods from top to bottom. Where two mods have the same file, it uses the lower one's copy.",
  "Drag a mod by its handle to move it. The new order is saved at once.",
  "Pick a mod to see its problems, its conflicts and its settings.",
];

export const LOAD_ORDER_HELP = [
  {
    heading: "The List",
    text: "Game Version is the version a mod says it is made for, orange where the game has another. Updated is when the Workshop copy on this computer was published; a local mod has no date. Problems counts what Health finds in the mod, with the conflicts it loses to another mod.",
  },
  {
    heading: "Moving a Mod",
    text: "Drag a mod by its handle, or press Alt with the up or down arrow. Every page uses the new order at once. A mod keeps its color wherever it stands.",
  },
  {
    heading: "Adding Mods",
    text: "Add mods lists the launcher's playsets, the local mods of the game's mod folder, and the Workshop copies that Steam has downloaded. Browse for a folder adds a local mod from anywhere else. Copy to a new workspace, in the page's menu, opens New Workspace with these mods filled in.",
  },
  {
    heading: "Missing Dependencies",
    text: "Load Order Issues lists each dependency that is not in the workspace. Add to workspace puts one that is on this computer right before the mod that needs it. Open in Workshop shows its item, or a search for its name; once Steam has downloaded it, the button is Add to workspace.",
  },
  {
    heading: "Auto-Order",
    text: "Auto-order puts each mod after the mods it lists as dependencies, and leaves every other mod in its place. It shows the new order first, with the files and definitions that change winner. Nothing is saved until you press Apply order.",
  },
  {
    heading: "Disabling a Mod",
    text: "A disabled mod keeps its place, and its files can still be edited. Neither the game nor PMT loads it: it wins nothing, and its definitions and problems show nowhere but in its own files.",
  },
  {
    heading: "Launch",
    text: "Launch starts the game in debug mode with the mods of this workspace, in this order. For that PMT writes the list of mods that the game reads, so close the game and the Paradox Launcher first. Launch without mods, in the button's menu, starts the game with none.",
  },
];
