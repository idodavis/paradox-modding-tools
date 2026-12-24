import { Window } from "@wailsio/runtime";

import type { Page } from "@/app/pages";
import { splitPath } from "@/lib/path";
import { findActivePath } from "@/lib/tabs";
import { Service } from "@services/app";
import type { AppWindow } from "@services/app";

/** A type of app window that opens beside the main one, by what lives in it. */
interface AppWindowType {
  /** Whether its app windows hold a page, which the main window then shows no longer. */
  holdsPage: boolean;
  /** Whether its app windows have editors of their own. One that holds Code has them besides. */
  hasEditors: boolean;
}

/**
 * The types of app window, each named to Go by its key: a page's own, a part of Code with its own
 * editors, and a part of Code alone, the terminal or the Wiki pane.
 */
const APP_WINDOW_TYPES = {
  page: { holdsPage: true, hasEditors: false },
  editors: { holdsPage: false, hasEditors: true },
  explorer: { holdsPage: false, hasEditors: true },
  terminal: { holdsPage: false, hasEditors: false },
  wiki: { holdsPage: false, hasEditors: false },
} as const satisfies Record<string, AppWindowType>;

/** The name of the main window, which Go gives for no name. */
export const MAIN_WINDOW_NAME = (await Service.LookupAppWindow("")).name;

/** The name of the app window that this copy of the frontend runs in. */
export const APP_WINDOW_NAME = await Window.Name();

export const IS_MAIN_WINDOW = APP_WINDOW_NAME === MAIN_WINDOW_NAME;

/** Returns this app window among those beside the main one, and undefined in the main one. */
export function findOwnWindow(appWindows: AppWindow[] | undefined) {
  return appWindows?.find((appWindow) => appWindow.name === APP_WINDOW_NAME);
}

/** Returns whether an app window holds a page, as the main window and a page's own do. */
export function holdsPage(appWindow: AppWindow | undefined) {
  return (
    appWindow === undefined ||
    Object.entries(APP_WINDOW_TYPES).some(
      ([name, windowType]) => name === appWindow.windowType && windowType.holdsPage,
    )
  );
}

/** Returns the name of the app window that holds Code: its own, else the main one. */
export function findCodeHolder(appWindows: AppWindow[] | undefined) {
  return appWindows?.find((other) => other.page === "workbench")?.name ?? MAIN_WINDOW_NAME;
}

/**
 * Returns the name of the app window that a tab asked for in this one opens in: this one where it
 * has editors, else the one that holds Code.
 */
export async function findEditorsWindow() {
  const { windowType } = await Service.LookupAppWindow(APP_WINDOW_NAME);
  const hasEditors = Object.entries(APP_WINDOW_TYPES).some(
    ([name, appWindowType]) => name === windowType && appWindowType.hasEditors,
  );

  return hasEditors ? APP_WINDOW_NAME : Service.FindPageHolder("workbench");
}

/** Returns what an app window is called: one of editors by the file the user works in there. */
export function nameAppWindow(appWindow: AppWindow): string {
  const path = appWindow.windowType === "editors" ? findActivePath(appWindow) : "";

  return splitPath(path).name || appWindow.title;
}

/** Returns the app window that a page opens in by itself, on an address of the page. */
export function makePageWindow(page: Page, address: string) {
  return makeAppWindow(`page-${page.name}`, page.title, "page", address, page.name);
}

/**
 * Returns an app window of editors alone, on an address of Code. Any number of them can be open,
 * each with the tabs it is opened with.
 */
export function makeEditorsWindow(address: string) {
  return makeAppWindow(`editors-${crypto.randomUUID()}`, "Editors", "editors", address);
}

/** A part of Code that can have an app window to itself, by its title. */
const CODE_PARTS = { terminal: "Terminal", wiki: "Wiki" };

/** A part of Code that can have an app window to itself, of which one is open at most. */
export type CodePart = keyof typeof CODE_PARTS;

/** Returns the app window that a part of Code has to itself, on an address of Code. */
export function makePartWindow(codePart: CodePart, address: string) {
  return makeAppWindow(codePart, CODE_PARTS[codePart], codePart, address);
}

/** Returns the app window that a part of Code has to itself, or undefined while it has none. */
export function findPartWindow(appWindows: AppWindow[], codePart: CodePart) {
  return appWindows.find((appWindow) => appWindow.name === codePart);
}

/** Returns the app window that an explorer of something has to itself, or undefined for none. */
export function findExplorerWindow(appWindows: AppWindow[], explored: string) {
  return appWindows.find((appWindow) => appWindow.name === `explorer-${explored}`);
}

/**
 * Returns the app window of an explorer with its own editors, on an address of Code. One is open
 * for each thing explored, by its name.
 * @param explored What it lists, as the address says it: a section's name, or a folder's path.
 */
export function makeExplorerWindow(address: string, explored: string, title: string) {
  return makeAppWindow(`explorer-${explored}`, title, "explorer", address);
}

function makeAppWindow(
  name: string,
  title: string,
  windowType: keyof typeof APP_WINDOW_TYPES,
  address: string,
  page = "",
): AppWindow {
  return { name, title, windowType, page, address, editorGroups: null, activeGroup: 0 };
}
