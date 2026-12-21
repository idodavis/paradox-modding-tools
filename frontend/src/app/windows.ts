import { Window } from "@wailsio/runtime";

import type { Page } from "@/app/pages";
import { Service } from "@services/app";
import type { AppWindow } from "@services/app";

/** A type of app window that opens beside the main one, by what lives in it. */
interface AppWindowType {
  /** Names the type to Go, and begins the name of each app window of the type. */
  name: string;
  /** Whether its app windows hold a page, which the main window then shows no longer. */
  holdsPage: boolean;
}

/** The types of app window: a page's own, and a part of Code with its own editors. */
const APP_WINDOW_TYPES = {
  page: { name: "page", holdsPage: true },
  editors: { name: "editors", holdsPage: false },
  explorer: { name: "explorer", holdsPage: false },
} as const satisfies Record<string, AppWindowType>;

/** The name of the main window, which Go gives for no name. */
export const MAIN_WINDOW_NAME = (await Service.LookupAppWindow("")).name;

/** The name of the app window that this copy of the frontend runs in. */
export const APP_WINDOW_NAME = await Window.Name();

export const IS_MAIN_WINDOW = APP_WINDOW_NAME === MAIN_WINDOW_NAME;

/** Returns whether an app window holds a page, as the main window and a page's own do. */
export function holdsPage(appWindow: AppWindow | undefined) {
  return (
    appWindow === undefined ||
    Object.values(APP_WINDOW_TYPES).some(
      (windowType) => windowType.name === appWindow.windowType && windowType.holdsPage,
    )
  );
}

/** Returns the app window that a page opens in by itself, on an address of the page. */
export function describePageWindow(page: Page, address: string): AppWindow {
  const windowType = APP_WINDOW_TYPES.page;

  return {
    name: `${windowType.name}-${page.name}`,
    title: page.title,
    windowType: windowType.name,
    page: page.name,
    address,
    editorGroups: null,
    activeGroup: 0,
  };
}

/**
 * Returns an app window of editors alone, on an address of Code. Any number of them can be open,
 * each with the tabs it is opened with.
 */
export function describeEditorsWindow(address: string): AppWindow {
  const windowType = APP_WINDOW_TYPES.editors;

  return {
    name: `${windowType.name}-${crypto.randomUUID()}`,
    title: "Editors",
    windowType: windowType.name,
    page: "",
    address,
    editorGroups: null,
    activeGroup: 0,
  };
}

function nameExplorerWindow(explored: string) {
  return `${APP_WINDOW_TYPES.explorer.name}-${explored}`;
}

/** Returns the app window that an explorer of something has to itself, or undefined for none. */
export function findExplorerWindow(appWindows: AppWindow[], explored: string) {
  return appWindows.find((appWindow) => appWindow.name === nameExplorerWindow(explored));
}

/**
 * Returns the app window of an explorer with its own editors, on an address of Code. One is open
 * for each thing explored, by its name.
 * @param explored What it lists, as the address says it: a section's name, or a folder's path.
 */
export function describeExplorerWindow(
  address: string,
  explored: string,
  title: string,
): AppWindow {
  return {
    name: nameExplorerWindow(explored),
    title,
    windowType: APP_WINDOW_TYPES.explorer.name,
    page: "",
    address,
    editorGroups: null,
    activeGroup: 0,
  };
}
