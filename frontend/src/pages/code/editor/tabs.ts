import { useEditorStore, type Tab } from "@/stores/editor";
import type { Format } from "@internal/engine/game/models";
import type { Place } from "@services/workspace/models";
import animIcon from "../fileicons/paradox-anim.svg?url";
import assetIcon from "../fileicons/paradox-asset.svg?url";
import audioIcon from "../fileicons/paradox-audio.svg?url";
import bbcodeIcon from "../fileicons/paradox-bbcode.svg?url";
import binaryIcon from "../fileicons/paradox-binary.svg?url";
import csvIcon from "../fileicons/paradox-csv.svg?url";
import fontIcon from "../fileicons/paradox-font.svg?url";
import gfxIcon from "../fileicons/paradox-gfx.svg?url";
import guiIcon from "../fileicons/paradox-gui.svg?url";
import infoIcon from "../fileicons/paradox-info.svg?url";
import jsonIcon from "../fileicons/paradox-json.svg?url";
import locIcon from "../fileicons/paradox-loc.svg?url";
import logIcon from "../fileicons/paradox-log.svg?url";
import mdIcon from "../fileicons/paradox-md.svg?url";
import meshIcon from "../fileicons/paradox-mesh.svg?url";
import modIcon from "../fileicons/paradox-mod.svg?url";
import scriptIcon from "../fileicons/paradox-script.svg?url";
import shaderIcon from "../fileicons/paradox-shader.svg?url";
import textIcon from "../fileicons/paradox-text.svg?url";
import textureIcon from "../fileicons/paradox-texture.svg?url";
import videoIcon from "../fileicons/paradox-video.svg?url";
import { findModel } from "./models";

/** VIEWS gives the view and the icon of each file format. A null view means the format is not opened. */
export const VIEWS: Readonly<Record<Format, { view: "code" | "image" | null; icon: string }>> = {
  "": { view: "code", icon: textIcon },
  script: { view: "code", icon: scriptIcon },
  gui: { view: "code", icon: guiIcon },
  asset: { view: "code", icon: assetIcon },
  font: { view: "code", icon: fontIcon },
  gfx: { view: "code", icon: gfxIcon },
  localization: { view: "code", icon: locIcon },
  image: { view: "image", icon: textureIcon },
  "web-image": { view: "image", icon: textureIcon },
  table: { view: "code", icon: csvIcon },
  descriptor: { view: "code", icon: modIcon },
  shader: { view: "code", icon: shaderIcon },
  readme: { view: "code", icon: infoIcon },
  markdown: { view: "code", icon: mdIcon },
  text: { view: "code", icon: textIcon },
  binary: { view: null, icon: binaryIcon },
};

/** EXTENSION_ICONS gives some extensions an icon of their own, within one file format. */
const EXTENSION_ICONS: Partial<Record<Format, Readonly<Record<string, string>>>> = {
  text: { ".json": jsonIcon, ".bbcode": bbcodeIcon, ".log": logIcon },
  binary: {
    ".ogg": audioIcon,
    ".wav": audioIcon,
    ".mp3": audioIcon,
    ".bk2": videoIcon,
    ".mesh": meshIcon,
    ".anim": animIcon,
  },
};

/** Returns what a list of tabs shows for one: its file, label, icon and marks. */
export function describeTab(tab: Tab) {
  const tabPlace = useEditorStore().placeOf(tab.key);
  const path = tabPlace?.relativePath ?? tab.key;

  return {
    tab,
    tabPlace,
    path,
    label: tab.start ? "Start" : (tabPlace?.name ?? path),
    symbol: tab.start ? "i-lucide-house" : tab.side ? "i-lucide-git-compare" : "",
    icon: tabPlace ? findIcon(tabPlace) : "",
    suffix: tab.side ? (tab.hash?.slice(0, 7) ?? tab.side) : "",
    readOnly: !!tabPlace?.readOnly && !tab.side,
    unsaved: !!findModel(tab.key)?.unsaved,
    stale: !!findModel(tab.key)?.diskFile,
  };
}

/** findIcon returns the icon of a file: its extension's icon if its format has one, else its format's icon. */
export function findIcon(place: Place): string {
  const name = place.name.toLowerCase();
  const extensions = Object.entries(EXTENSION_ICONS[place.format] ?? {});

  return (
    extensions.find(([extension]) => name.endsWith(extension))?.[1] ?? VIEWS[place.format].icon
  );
}

/** listIcons lists every file icon once. */
export function listIcons(): string[] {
  const extensions = Object.values(EXTENSION_ICONS).flatMap((icons) => Object.values(icons));

  return [...new Set([...Object.values(VIEWS).map(({ icon }) => icon), ...extensions])];
}
