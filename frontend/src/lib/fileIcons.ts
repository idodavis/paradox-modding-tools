import type { FileTreeIconConfig } from "@pierre/trees";

import { splitPath } from "@/lib/path";

/** The address of each of the app's own file icons, by the name of its file. */
const ICON_ADDRESSES = Object.fromEntries(
  Object.entries(
    import.meta.glob<string>("@/assets/fileicons/*.svg", {
      eager: true,
      query: "?url",
      import: "default",
    }),
  ).map(([path, address]) => [splitPath(path).name.replace(".svg", ""), address]),
);

/** The icon of the files that end in each extension. A file of no row has the plain file's. */
const EXTENSION_ICONS: Record<string, string> = {
  txt: "script",
  yml: "loc",
  gui: "gui",
  gfx: "gfx",
  asset: "asset",
  mod: "mod",
  info: "info",
  md: "md",
  csv: "csv",
  json: "json",
  log: "log",
  map: "map",
  bbcode: "bbcode",
  mesh: "mesh",
  anim: "anim",
  animsm: "anim",
  particle: "particle",
  particle2: "particle",
  shader: "shader",
  fxh: "shader",
  settings: "settings",
  shortcuts: "settings",
  ini: "settings",
  font: "font",
  fnt: "font",
  ttf: "font",
  otf: "font",
  dds: "texture",
  png: "texture",
  tga: "texture",
  jpg: "texture",
  bmp: "texture",
  psd: "texture",
  bk2: "video",
  webm: "video",
  wav: "audio",
  ogg: "audio",
  mp3: "audio",
  flac: "audio",
  bank: "audio",
  bnk: "audio",
  wem: "audio",
  bin: "binary",
  dat: "binary",
  dll: "binary",
  exe: "binary",
};

/** The icon of the files of each name, whatever their extension says. */
const NAME_ICONS: Record<string, string> = { "metadata.json": "mod" };

/** Returns the address of the app's own icon of a file, and undefined where it has the plain one. */
export function findFileIcon(path: string) {
  const name = splitPath(path).name.toLowerCase();
  const icon = NAME_ICONS[name] ?? EXTENSION_ICONS[name.slice(name.lastIndexOf(".") + 1)];

  return icon === undefined ? undefined : ICON_ADDRESSES[icon];
}

function nameSymbol(icon: string) {
  return `pmt-file-${icon}`;
}

function nameSymbols(icons: Record<string, string>) {
  return Object.fromEntries(Object.entries(icons).map(([key, icon]) => [key, nameSymbol(icon)]));
}

/** The same icons for a tree of files, which draws a row's icon from a symbol of its own sheet. */
export const TREE_FILE_ICONS: FileTreeIconConfig = {
  // The sheet stands in the tree's own column of rows, so it has no size, as the tree's own has.
  spriteSheet:
    '<svg xmlns="http://www.w3.org/2000/svg" aria-hidden="true" width="0" height="0">' +
    Object.entries(ICON_ADDRESSES)
      .map(
        ([icon, address]) =>
          `<symbol id="${nameSymbol(icon)}" viewBox="0 0 16 16">` +
          `<image href="${address}" width="16" height="16" /></symbol>`,
      )
      .join("") +
    "</svg>",
  byFileExtension: nameSymbols(EXTENSION_ICONS),
  byFileName: nameSymbols(NAME_ICONS),
};
