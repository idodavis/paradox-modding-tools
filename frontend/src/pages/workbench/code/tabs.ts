import { MAIN_WINDOW_NAME } from "@/app/windows";
import { splitPath } from "@/lib/path";
import { readQuery } from "@/lib/query";
import { appWindowsQuery, layoutQuery } from "@/queries/app";
import type { AppWindow, CompareSide, EditorGroup, Tab } from "@services/app";

/** The type of a tab that shows a file by its path, which is Go's TabFile. */
export const TAB_FILE = "file";

/** The type of a tab that compares its two sides, which is Go's TabCompare. */
export const TAB_COMPARE = "compare";

/**
 * The type of what a dragged tab carries: where the tab is, as a tab move's first three fields
 * in JSON.
 */
export const TAB_DRAG_TYPE = "application/x-pmt-tab";

export function makeFileTab(path: string, isPreview: boolean): Tab {
  return { tabType: TAB_FILE, id: path, sides: null, isPreview };
}

export function makeCompareTab(left: CompareSide, right: CompareSide): Tab {
  return { tabType: TAB_COMPARE, id: "", sides: [left, right], isPreview: false };
}

/** Returns what tells a tab from every other of its editor group. */
export function toTabKey(tab: Tab) {
  return JSON.stringify([tab.tabType, tab.id, tab.sides]);
}

/** Returns the two sides of a compare's tab, the left one first. */
export function listCompareSides(tab: Tab) {
  return tab.sides as [CompareSide, CompareSide];
}

/** Returns the name a compare's side goes by, which tells the disk's text from the open one. */
export function nameCompareSide(side: CompareSide) {
  return `${splitPath(side.path).name}${side.isOnDisk ? " on disk" : ""}`;
}

/** Returns the path of the file a tab is about: a file's own, and a compare's right side's. */
export function findTabPath(tab: Tab) {
  return tab.tabType === TAB_COMPARE ? listCompareSides(tab)[1].path : tab.id;
}

/** Returns the editor groups of an app window, row by row. */
export function listEditorGroups(appWindow: AppWindow | undefined): EditorGroup[] {
  return (appWindow?.editorGroups ?? []).flatMap((groupRow) => groupRow ?? []);
}

/** Returns the tabs of every app window, the main one's first. */
export async function listEveryTab() {
  const mainWindow = await readQuery(layoutQuery(MAIN_WINDOW_NAME));
  const others = (await readQuery(appWindowsQuery)) ?? [];

  return [mainWindow, ...others]
    .flatMap(listEditorGroups)
    .flatMap((editorGroup) => editorGroup.tabs ?? []);
}

/** Returns the editor group the user works in and the tab it shows, each undefined for none. */
export function findActiveTab(appWindow: AppWindow | undefined) {
  const editorGroup = listEditorGroups(appWindow).find(
    (other) => other.id === appWindow?.activeGroup,
  );

  return { editorGroup, tab: editorGroup?.tabs?.at(editorGroup.activeTab) };
}
