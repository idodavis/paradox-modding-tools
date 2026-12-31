import { useMutation, useQuery } from "@pinia/colada";
import { useColorMode } from "@vueuse/core";
import { defineStore } from "pinia";
import { computed, watchEffect } from "vue";

import ck3Icon from "@assets/Icon_CK3.png";
import eu5Icon from "@assets/Icon_EUV.png";
import vic3Icon from "@assets/Icon_Vic3.png";
import type { Choice, Setting, Workspace } from "@services/app/models";
import * as app from "@services/app/service";
import { TOOL_CHOICES } from "@/app/pages";
import { settingsListQuery, settingsQuery } from "@/queries/app";
import { checksQuery } from "@/queries/health";
import { stateQuery } from "@/queries/workspace";

import { useWorkspaceStore } from "./workspace";

/** Each game's icon, by Go's id. */
export const GAMES: readonly { id: string; icon: string }[] = [
  { id: "ck3", icon: ck3Icon },
  { id: "vic3", icon: vic3Icon },
  { id: "eu5", icon: eu5Icon },
];

const GAME_THEME = "game";

/** The texts of a setting or a command, beside its label, that a search finds it by. */
export const SETTING_TEXTS = [
  { name: "name", getFn: listNames },
  ...["prefix", "section", "heading", "description", "words", "choices.label", "choices.value"].map(
    (name) => ({ name }),
  ),
];

const THEMES: readonly Choice[] = [
  { value: GAME_THEME, label: "Game Theme" },
  { value: "pmt", label: "PMT" },
  { value: "catppuccin", label: "Catppuccin" },
  { value: "one", label: "One" },
  { value: "pierre", label: "Pierre Soft" },
  { value: "jetbrains", label: "JetBrains" },
  { value: "vscode", label: "VS Code Modern" },
  { value: "ck3", label: "Crusader Kings" },
  { value: "eu5", label: "Europa Universalis" },
  { value: "vic3", label: "Victoria" },
];

/** What the simple interface hides, by id: a setting's key, or a name of its own. */
const SIMPLE_HIDES = new Set([
  "code.minimap",
  "code.predict",
  "code.signature",
  "git",
  "entries",
  "output",
  "terminal",
  "hover.details",
]);

/** Returns the full name a row is shown by, as "Theme: Color Mode", with its colon and without. */
function listNames(row: { prefix?: string; heading?: string; label?: string }): string[] {
  const name = `${row.prefix || `${row.heading ?? ""}:`} ${row.label}`;

  return [name, name.replace(":", "")];
}

/** Returns the URL of a game's icon, or "" if the app has none. */
export function gameIcon(id: string): string {
  return GAMES.find((row) => row.id === id)?.icon ?? "";
}

export const useSettingsStore = defineStore("settings", () => {
  const workspace = useWorkspaceStore();
  const { data: listed } = useQuery(settingsListQuery);
  const { data: checks } = useQuery(checksQuery);
  /** Go's settings, with the choices that Go leaves to the frontend. */
  const rows = computed<Setting[]>(() => {
    const choices: Record<string, readonly Choice[] | undefined> = {
      theme: THEMES,
      page: TOOL_CHOICES,
      pages: TOOL_CHOICES,
      // What the game logged itself is listed among the checks with no topic, and has no switch.
      checks: checks.value
        ?.filter(({ topic }) => topic)
        .map(({ code, label }) => ({ value: code, label })),
    };

    return (listed.value ?? []).map((row) => ({
      ...row,
      choices: [...(choices[row.type] ?? row.choices ?? [])],
    }));
  });
  const { data: appValues } = useQuery(settingsQuery(""));
  // The last workspace's values stand in while the next one's are read, so no setting reads as "" during a switch.
  const { data: values } = useQuery(() => ({
    ...settingsQuery(workspace.activeId()),
    placeholderData: (previous) => previous,
  }));
  const { data: state } = useQuery(stateQuery);
  const { mutate: writeFor } = useMutation({
    mutation: ({ id, key, text }: { id: string; key: string; text: string }) =>
      app.WriteSetting(id, key, text),
  });
  const { mutate: resetFor } = useMutation({
    mutation: ({ id, keys }: { id: string; keys: string[] }) => app.ResetSettings(id, keys),
  });
  const colorMode = useColorMode();

  function find(key: string): Setting | undefined {
    return rows.value.find((row) => row.key === key);
  }

  /** Returns the value in force: the active workspace's own, else the app's. */
  function value(key: string): string {
    return values.value?.[key] ?? "";
  }

  /** Returns the value for the app, which a workspace's own may stand over. */
  function appValue(key: string): string {
    return appValues.value?.[key] ?? "";
  }

  /** Returns the value a setting has in any workspace. */
  function valueIn(record: Workspace, key: string): string {
    return record.settings?.[key] ?? appValue(key);
  }

  /** Tells whether the active workspace has a value of its own for a setting. */
  function isOwn(key: string): boolean {
    return workspace.active()?.record.settings?.[key] !== undefined;
  }

  /** Tells whether the user changed a setting, for the app or for the active workspace. */
  function isChanged(setting: Setting): boolean {
    return [value(setting.key), appValue(setting.key)].some((text) => text !== setting.default);
  }

  /** Tells whether the simple interface is on and hides the part with an id. */
  function isHidden(id: string): boolean {
    return value("appearance.simple") === "true" && SIMPLE_HIDES.has(id);
  }

  /** Tells whether a switch is on. One that the simple interface hides is off. */
  function isOn(key: string): boolean {
    return value(key) === "true" && !isHidden(key);
  }

  function isGuided(): boolean {
    return isOn("guidance.newModders");
  }

  /** Changes the value in force, or that of the workspace with an id, or the app's for "". */
  function write(key: string, text: string, id = isOwn(key) ? workspace.activeId() : ""): void {
    writeFor({ id, key, text });
  }

  /** Takes back a workspace's own values, or puts the app's back to PMT's for "", in one write. */
  function reset(keys: string[], id = ""): void {
    resetFor({ id, keys });
  }

  /** Returns the items of a setting that holds a list. */
  function list(key: string): string[] {
    return value(key).split(",").filter(Boolean);
  }

  /** Changes a setting that holds a list, whose items keep the order of the default. */
  function writeList(key: string, items: string[]): void {
    const order = find(key)?.default.split(",") ?? [];
    write(key, items.toSorted((a, b) => order.indexOf(a) - order.indexOf(b)).join(","));
  }

  /**
   * Adds an item to a setting that holds a list, or takes it out. A list that PMT starts with items,
   * as the pages a workspace shows, keeps its last one.
   */
  function writeItem(key: string, item: string, listed: boolean): void {
    const items = list(key).filter((other) => other !== item);
    if (!listed && !items.length && find(key)?.default) return;
    writeList(key, listed ? [...items, item] : items);
  }

  /** Returns the family of the theme with the given value of the setting. */
  function resolveFamily(theme: string): string {
    return (theme === GAME_THEME ? state.value?.game?.id : theme) || "pmt";
  }

  /** Returns the theme in force. */
  function theme(): { family: string; dark: boolean; contrast: boolean } {
    const mode = value("appearance.colorMode");

    return {
      family: resolveFamily(value("appearance.theme")),
      dark: !mode.startsWith("light"),
      contrast: mode.endsWith("-contrast"),
    };
  }

  /** Returns the Monaco options every code view uses. */
  function codeFont(): {
    fontFamily: string;
    fontSize: number;
    lineHeight: number;
    padding: { top: number };
    lineNumbersMinChars: number;
  } {
    return {
      fontFamily: `"${value("code.font").replaceAll('"', "")}", "Geist Mono", monospace`,
      fontSize: Number(value("code.editorTextSize")),
      lineHeight: value("code.lineHeight") === "roomy" ? 1.6 : 1.35,
      padding: { top: 6 },
      lineNumbersMinChars: 4,
    };
  }

  /** Returns the app's scale, 1 at 100 percent. */
  function scale(): number {
    return (Number(value("appearance.scale")) || 100) / 100;
  }

  /** Returns a length given in rem as pixels at the app's scale. */
  function toPixels(rem: number): number {
    return rem * 16 * scale();
  }

  // Puts the theme, the text scale and the panel text size on the page once the settings are read.
  watchEffect(() => {
    if (!values.value) return;
    const { family, dark, contrast } = theme();
    const root = document.documentElement;
    root.dataset.theme = `${family}-${dark ? "dark" : "light"}`;
    root.dataset.contrast = contrast ? "high" : "";
    colorMode.value = dark ? "dark" : "light";
    root.style.fontSize = `${toPixels(1)}px`;
    root.style.setProperty("--code-ui-font", `${value("code.panelTextSize")}px`);
  });

  return {
    rows,
    find,
    value,
    appValue,
    valueIn,
    list,
    isOwn,
    isChanged,
    isHidden,
    isOn,
    isGuided,
    write,
    writeList,
    writeItem,
    reset,
    resolveFamily,
    theme,
    codeFont,
    scale,
    toPixels,
  };
});
