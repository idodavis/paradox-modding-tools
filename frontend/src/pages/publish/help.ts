export const PUBLISH_START = [
  "Publish shows the mod's Workshop page as players see it.",
  "Click the title, tags, dependencies, gallery or description to change them.",
  "Every change is saved in the mod's files as soon as you stop typing, so there is nothing to save.",
];

export const PUBLISH_HELP = [
  {
    heading: "The Workshop Page",
    text: "Publish shows the mod's Workshop page as players see it. Click the title, tags, dependencies, gallery or description to change them. Every change is saved in the mod's files as soon as you stop typing, so there is nothing to save.",
  },
  {
    heading: "The Description",
    text: "The description is written as it looks on Steam, or as BBCode with the BBCode switch. It is kept as BBCode in the mod's .workshop folder, and Steam gets it as written. A description the visual editor cannot hold without losing markup opens as BBCode. Export, above the text, copies or saves it as BBCode or Markdown.",
  },
  {
    heading: "Update",
    text: "The panel on the right holds the version, the game version it is for, and the change note. Changes on Steam lists what the upload changes. Click a change to see it beside Steam's copy.",
  },
  {
    heading: "Upload Contents",
    text: "Review files, at the top, lists the files of the next upload and the files it ignores, each with the rule that ignores it. Write the mod's own ignore rules there.",
  },
  {
    heading: "Uploading",
    text: "Steam must be running and signed in as the item's owner. A new item stays private until you make it public on its Workshop page. Do not load a local copy and a Workshop subscription of the same mod together.",
  },
  {
    heading: "Older Game Versions",
    text: "A mod can have a separate Workshop item for an older game version. Pick it from the mod's name at the top, or add one from the same menu.",
  },
  {
    heading: "Collections",
    text: "Pick the workspace's collection from the mod's name at the top, or Publish as a collection in the menu of Load Order. Each upload puts its mods in load order and writes the order under the description. A mod that is turned off or not on the Workshop is not in it, and a mod added on Steam's page is taken out.",
  },
  {
    heading: "Paradox Mods",
    text: "Paradox Mods has no API: copy the description with Export › Copy as BBCode and paste it in the Paradox Launcher's Upload Mod.",
  },
  {
    heading: "External Mods",
    text: "External mods: add subscribed Workshop mods, or copies of other people's mods, as external mods to check your mods against them. PMT keeps an external mod read only, never publishes it, and keeps it out of your totals.",
  },
];
