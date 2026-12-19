import { Window } from "@wailsio/runtime";

import type { Page } from "@/app/pages";
import type { AppWindow } from "@services/app";

/** A type of app window that opens beside the main one, by what lives in it. */
interface AppWindowType {
  /** Names the type to Go, and begins the name of each app window of the type. */
  name: string;
}

/** The types of app window. */
const APP_WINDOW_TYPES = [{ name: "page" }] as const satisfies AppWindowType[];

/** The name of the main window, which is Go's MainWindowName. */
export const MAIN_WINDOW_NAME = "main";

/** The name of the app window that this copy of the frontend runs in. */
export const APP_WINDOW_NAME = await Window.Name();

export const IS_MAIN_WINDOW = APP_WINDOW_NAME === MAIN_WINDOW_NAME;

/** Returns the app window that a page opens in by itself, on an address of the page. */
export function describePageWindow(page: Page, address: string): AppWindow {
  const [windowType] = APP_WINDOW_TYPES;

  return {
    name: `${windowType.name}-${page.name}`,
    title: page.title,
    windowType: windowType.name,
    page: page.name,
    address,
  };
}
