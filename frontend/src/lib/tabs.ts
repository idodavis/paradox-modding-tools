import { splitPath } from "@/lib/path";
import { TabType, TabView } from "@services/app";
import type { AppWindow, CompareSide, EditorGroup, Tab } from "@services/app";

/**
 * The type of what a dragged tab carries: where the tab is, as a tab move's first three fields
 * in JSON.
 */
export const TAB_DRAG_TYPE = "application/x-pmt-tab";

/** The type of what a drag out of the explorer carries: the paths of its files in JSON. */
export const PATHS_DRAG_TYPE = "application/x-pmt-paths";

export function makeFileTab(path: string, isPreview: boolean, view = TabView.$zero): Tab {
  return { tabType: TabType.TabFile, id: path, sides: null, origin: "", view, isPreview };
}

export function makeSheetTab(database: string, origin: string): Tab {
  return {
    tabType: TabType.TabSheet,
    id: database,
    sides: null,
    origin,
    view: TabView.$zero,
    isPreview: false,
  };
}

/** A side of a new compare: a file, as its open text unless it says the disk's or a revision. */
type ComparedSide = Pick<CompareSide, "path"> & Partial<CompareSide>;

export function makeCompareTab(left: ComparedSide, right: ComparedSide): Tab {
  const sides = [left, right].map((side) => ({ isOnDisk: false, revision: "", ...side }));

  return {
    tabType: TabType.TabCompare,
    id: "",
    sides,
    origin: "",
    view: TabView.$zero,
    isPreview: false,
  };
}

/** Returns what tells a tab from every other of its editor group. */
export function toTabKey(tab: Tab) {
  return JSON.stringify([tab.tabType, tab.id, tab.sides, tab.origin]);
}

/** Returns whether a tab shows a Sheet: a database's, or its file's in that view. */
export function showsSheet(tab: Tab | undefined) {
  return (
    tab?.tabType === TabType.TabSheet ||
    (tab?.tabType === TabType.TabFile && tab.view === TabView.ViewSheet)
  );
}

/** Returns the two sides of a compare's tab, the left one first. */
export function listCompareSides(tab: Tab) {
  return tab.sides as [CompareSide, CompareSide];
}

/** The words for a revision of git's that has a name. Any other is a commit's hash. */
const REVISION_WORDS: Record<string, string> = {
  HEAD: "last commit",
  ":0": "staged",
  MERGE_HEAD: "incoming",
};

/**
 * Returns the words that tell a compare's side from the file's open text: the disk's, or the
 * revision git has it at. The open text has none.
 */
export function describeCompareSide(side: CompareSide) {
  if (side.isOnDisk) {
    return "on disk";
  }

  const hash = side.revision.replace(/\^$/, "").slice(0, 7);

  return REVISION_WORDS[side.revision] ?? (side.revision.endsWith("^") ? `before ${hash}` : hash);
}

/** Returns the name a compare's side goes by: its file's, with the words of describeCompareSide. */
export function nameCompareSide(side: CompareSide) {
  return [splitPath(side.path).name, describeCompareSide(side)].filter(Boolean).join(" ");
}

/**
 * Returns the path of the file a tab is about: a file's own, a compare's right side's, and "" for
 * a database's Sheet, which is about no one file.
 */
export function findTabPath(tab: Tab) {
  if (tab.tabType === TabType.TabSheet) {
    return "";
  }

  return tab.tabType === TabType.TabCompare ? listCompareSides(tab)[1].path : tab.id;
}

/** Returns the editor groups of an app window, row by row. */
export function listEditorGroups(appWindow: AppWindow | undefined): EditorGroup[] {
  return (appWindow?.editorGroups ?? []).flatMap((groupRow) => groupRow ?? []);
}

/** Returns the editor group the user works in and the tab it shows, each undefined for none. */
export function findActiveTab(appWindow: AppWindow | undefined) {
  const editorGroup = listEditorGroups(appWindow).find(
    (other) => other.id === appWindow?.activeGroup,
  );

  return { editorGroup, tab: editorGroup?.tabs?.at(editorGroup.activeTab) };
}

/** Returns the path of the file the user works in, as the tab it shows has it, and "" for none. */
export function findActivePath(appWindow: AppWindow | undefined) {
  const { tab } = findActiveTab(appWindow);

  return tab === undefined ? "" : findTabPath(tab);
}
