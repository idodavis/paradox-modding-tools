import { PAGES, type WorkspacePage } from "./pages";

export const MAIN_WINDOW = "main";

export const WINDOW_QUERY = new URLSearchParams(location.search);

/**
 * Names this app window: the main one, or a key of APP_WINDOWS. Where there may be several of a
 * row, a colon follows and which one it is, as in `files:<path>` and `editor:<number>`.
 */
export const THIS_WINDOW = WINDOW_QUERY.get("window") ?? MAIN_WINDOW;

export const IS_MAIN_WINDOW = THIS_WINDOW === MAIN_WINDOW;

/** What can pop out into an app window of its own. */
interface AppWindowRow {
  title: string;
  /** The page whose route the app window is on. */
  page: WorkspacePage;
  /** The part of Code it shows, which is with Code while it is not popped out. */
  part?: "editor" | "files" | "terminal" | "wiki";
  hasEditors?: true;
  hasSeveral?: true;
}

/** Everything that can pop out. The main app window shows all of it that has not. */
const APP_WINDOWS: Readonly<Partial<Record<string, AppWindowRow>>> = {
  code: { title: PAGES.code.title, page: "code", hasEditors: true },
  almanac: { title: PAGES.almanac.title, page: "almanac" },
  health: { title: PAGES.health.title, page: "health" },
  "patch-center": { title: PAGES["patch-center"].title, page: "patch-center" },
  "load-order": { title: PAGES["load-order"].title, page: "load-order" },
  publish: { title: PAGES.publish.title, page: "publish" },
  editor: { title: "Editor", page: "code", part: "editor", hasEditors: true, hasSeveral: true },
  files: { title: "Folder", page: "code", part: "files", hasEditors: true, hasSeveral: true },
  game: { title: "Game Files", page: "code", part: "files", hasEditors: true },
  external: { title: "External Mods", page: "code", part: "files", hasEditors: true },
  terminal: { title: "Terminal", page: "code", part: "terminal" },
  wiki: { title: "Wiki", page: "code", part: "wiki" },
  agent: { title: "Agent", page: "code" },
};

/** Returns the row of an app window by its name, or undefined for the main one. */
export function findAppWindow(name: string): AppWindowRow | undefined {
  return APP_WINDOWS[name.split(":")[0] ?? ""];
}

/** Holds the row of this app window, or undefined in the main one. */
export const THIS_ROW = findAppWindow(THIS_WINDOW);

/** Says where what this app window shows goes when it closes. */
export const BACK_LABEL = THIS_ROW?.part ? "Back into Code" : "Back into the main window";
