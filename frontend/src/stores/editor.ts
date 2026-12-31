import { defineStore } from "pinia";
import { useMutation } from "@pinia/colada";
import { StorageSerializers, until, useLocalStorage, watchDebounced } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import { partition, sortBy, uniqBy } from "es-toolkit";
import type { IPosition, IRange } from "monaco-editor";
import { ref, shallowReactive, shallowRef, watch } from "vue";
import { useRouter } from "vue-router";

import { IS_MAIN_WINDOW, THIS_WINDOW } from "@/app/windows";
import { isWithin } from "@/lib/file";
import { loadQuery } from "@/lib/query";
import { workspaceKey } from "@/lib/storage";
import {
  applyChanges,
  askToSave,
  closeModel,
  findModel,
  keepDisk,
  openModel,
  renameModel,
  takeTurn,
  unsavedModels,
  type Model,
} from "@/pages/code/editor/models";
import { VIEWS } from "@/pages/code/editor/tabs";
import { placeQuery } from "@/queries/workspace";
import { Format } from "@internal/engine/game/models";
import type { LayoutPart } from "@services/app/models";
import * as app from "@services/app/service";
import type { Fix } from "@services/editor/models";
import type { Place } from "@services/workspace/models";
import * as workspaceApi from "@services/workspace/service";

import { useSettingsStore } from "./settings";
import { useUndoStore, type Step } from "./undo";
import { useWindowsStore } from "./windows";
import { useWorkspaceStore } from "./workspace";

/** A View is what a tab shows of its file, by the name of the button that leads to it. */
export type View = "Script" | "Visual" | "Rich Text";

/** A DiffSide names the two revisions a diff tab compares. */
export type DiffSide = "changes" | "staged" | "conflict" | "commit";

/** A Tab is one tab in a group. It shows a file or a diff of a file. */
export interface Tab {
  id: string;
  key: string;
  side?: DiffSide;
  root?: string;
  hash?: string;
  from?: string; // in a diff of a renamed file, its old path in the repository
  preview: boolean;
  visual?: true; // the tab shows its other view; absent shows the script
  line?: number; // where the caret was after its last rest
}
/** A Group is one column of tabs, one of them active, or none with "". */
export interface Group {
  id: string;
  tabs: Tab[];
  active: string;
}

/** A Side is a side of a group where a new group goes. */
export type Side = "left" | "right" | "up" | "down";

/** A Layout is the groups laid out in rows of columns. */
export interface Layout {
  rows: { columns: Group[] }[];
}

/**
 * A Source is what showed a place: the explorer, a list of changed files
 * (Source control's, or the files under review), the Search view, a jump,
 * the history, Follow the agent, or an agent's tool that shows the user a file.
 */
export type Source = "explorer" | "changes" | "search" | "navigate" | "history" | "agent" | "tool";

/** A Visit is one place the user was in: a file and a caret position in it. */
interface Visit {
  place: Place;
  position: IPosition;
}

/** HISTORY is how many places the history keeps. */
const HISTORY = 50;
/** RECENT is how many recent files are kept. */
const RECENT = 5;

/**
 * SOURCES holds what each source does to the place it shows: preview tab, history record, Follow the agent, and
 * whether its editor takes the keyboard.
 */
const SOURCES: Record<Source, { preview?: true; focuses?: true; record?: false; follow?: true }> = {
  explorer: { preview: true },
  changes: { preview: true },
  search: { preview: true },
  navigate: { focuses: true },
  history: { focuses: true, record: false },
  agent: { preview: true, follow: true },
  tool: {},
};

/** What the next editor to show a file does: go to a range, and take the keyboard. */
interface Request {
  key: string;
  range?: IRange;
  focuses?: true;
}

export const useEditorStore = defineStore("editor", () => {
  const workspace = useWorkspaceStore();
  const windows = useWindowsStore();
  const router = useRouter();
  const wiki = useLocalStorage("pmt.code.wiki", false);
  const panel = useLocalStorage("pmt.code.panel", "");
  // The panel opens on Problems with each workspace, so no shell starts until Terminal is picked.
  // The app windows share it, and the main one alone is there each time a workspace opens.
  if (IS_MAIN_WINDOW) {
    watch(
      () => workspace.activeId(),
      () => {
        if (panel.value === "terminal") panel.value = "problems";
      },
      { immediate: true },
    );
  }

  const compareFile = useLocalStorage<Place | null>("pmt.code.compare", null, {
    serializer: StorageSerializers.object,
  });
  /** What was copied or cut in an explorer, for a paste in that of any app window. */
  const copied = useLocalStorage("pmt.code.copied", { places: [] as Place[], isCut: false });
  const recent = useLocalStorage<Place[]>(
    () => workspaceKey(workspace.activeId(), "code.recent"),
    [],
    { writeDefaults: false },
  );
  const state = ref<Layout>(makeLayout());
  const activeId = shallowRef(state.value.rows[0]?.columns[0]?.id ?? "");
  // A tab holds only a file's key, which is not a path, so the place is kept here.
  const places = shallowReactive(new Map<string, Place>());
  // The part of a workspace's layout whose tabs are shown, or null for none and while they load.
  const loaded = shallowRef<{ workspaceId: string; part: string } | null>(null);
  let loads = 0;
  const handing = { turn: Promise.resolve() as Promise<unknown> };
  const request = shallowRef<Request | null>(null);
  const agentTab = shallowRef("");
  const selectedFiles = shallowRef<Place[]>([]);
  const visits = shallowRef<Visit[]>([]);
  const current = shallowRef(-1);
  /**
   * The place in the history at which Code was last entered from another page, by a link, the page bar or the page
   * history. Going back from it leaves Code.
   */
  const entry = shallowRef(-1);
  router.afterEach((to, from) => {
    if (to.name === "code" && from.name !== to.name) entry.value = current.value;
  });

  const { mutate: openPlace } = useMutation({
    mutation: async ({
      place,
      range,
      focuses,
      arrival,
    }: Omit<Request, "key"> & { place: Place; arrival?: Promise<unknown> }) => {
      const model = await openFile(place);
      if (!model) return;
      // An editor takes no keyboard before its page shows.
      await arrival;
      if (range) model.caret = { line: range.startLineNumber, column: range.startColumn };
      request.value = { key: place.foldedPath, range, focuses };
    },
    onError: (_error, { place }) => {
      recent.value = recent.value.filter((other) => other.foldedPath !== place.foldedPath);
    },
  });
  const { mutateAsync: openPath } = useMutation({
    mutation: async (path: string) => {
      const place = await loadQuery(placeQuery(path));
      if (!place) return;
      // A file gone since the workspace was left loses its tab, unless Go holds unsaved text of it.
      const unsaved = place.missing ? await workspaceApi.ListUnsaved() : null;
      const isUnsaved = unsaved?.some(({ foldedPath }) => foldedPath === place.foldedPath);
      if (place.missing && !isUnsaved) return dropFile(place);
      const line = listTabs().find((tab) => tab.key === place.foldedPath)?.line;
      await openFile(place, line).catch((error: unknown) => {
        dropFile(place);
        throw error;
      });
    },
  });

  /** dropFile closes every tab of a file and forgets its place. */
  function dropFile(place: Place): void {
    const id = tabId({ key: place.foldedPath });
    while (find(id)) close(id);
    places.delete(place.foldedPath);
  }

  /** Applies a quick fix or an override as one step, and shows the place it reveals. */
  async function applyFix(fix: Fix): Promise<Step | null> {
    const step = await useUndoStore().edit(fix.title, () => Promise.resolve(fix.edits));
    if (!fix.reveal || !step) return step;
    const group = activeGroup();
    const row = state.value.rows.find((candidate) => !!group && candidate.columns.includes(group));
    const neighbor = group && row?.columns[row.columns.indexOf(group) + 1];
    if (neighbor) activate(neighbor.id);
    else split("row");
    show(fix.reveal.place, fix.reveal.range);

    return step;
  }

  watch([() => workspace.activeId(), windows.ownPart], ([id, part]) => loadPart(id, part), {
    immediate: true,
  });
  watch([state, activeId, places], () => void handIn(), { deep: true });
  watchDebounced(
    () => listTabs().map((tab) => findModel(tab.key)?.caret.line),
    () => listTabs().forEach((tab) => (tab.line = findModel(tab.key)?.caret.line ?? tab.line)),
    { debounce: 500 },
  );
  Events.On("workspace:file-changed", ({ data }) => {
    const [deleted, changed] = partition(data ?? [], (change) => change.deleted);
    deleted.forEach(({ path }) => void closeDeleted(path));
    void applyChanges(changed.map(({ path }) => path));
  });
  Events.On("workspace:folder-renamed", ({ data }) => void follow(data.from, data.to));

  /**
   * Closes the tabs of a deleted file, or of the files of a folder that was deleted or left the
   * workspace, but for those with unsaved text.
   */
  async function closeDeleted(path: string): Promise<void> {
    const place = await loadQuery(placeQuery(path));
    if (!place) return;
    for (const { foldedPath, path: file } of listUnder(place.foldedPath)) {
      const { missing, root } = await workspaceApi.Locate(file);
      // A mod inside a folder that left has its files still.
      if (!missing && root) continue;
      const id = tabId({ key: foldedPath });
      while (!findModel(foldedPath)?.unsaved && find(id)) close(id);
    }
  }

  /** listUnder lists the places of the open files at the given folded path or under it. */
  function listUnder(foldedPath: string): Place[] {
    return [...places.values()].filter((place) => isWithin(foldedPath, place.foldedPath));
  }

  /** Returns a layout of one group with the given tabs, the last of them active. */
  function makeLayout(tabs: Tab[] = []): Layout {
    const active = tabs.at(-1)?.id ?? "";

    return { rows: [{ columns: [{ id: crypto.randomUUID(), tabs, active }] }] };
  }

  /** Shows the tabs of a part of a workspace's layout, or none for no part. */
  async function loadPart(workspaceId: string, name: string): Promise<void> {
    const load = ++loads;
    loaded.value = null;
    // The app window that has the part from now on finds the unsaved text in Go.
    for (const key of places.keys()) closeModel(key, true);
    places.clear();
    selectedFiles.value = [];
    visits.value = [];
    current.value = -1;
    state.value = makeLayout();
    activeId.value = state.value.rows[0]?.columns[0]?.id ?? "";
    if (!workspaceId || !name) return;
    // Go finds a file's place only once the workspace is open.
    await until(() => workspace.isOpen() && windows.layout?.workspaceId === workspaceId).toBe(true);
    if (load !== loads) return;
    const part = windows.layout?.parts?.[name];
    if (part?.groups) {
      // Go keeps the groups unread, as an app window handed them in.
      const { rows, active } = structuredClone(part.groups as Layout & { active: string });
      state.value = { rows };
      activeId.value = active;
      // Handing in before the files are found would lose their paths.
      const paths = Object.values(part.paths ?? {}).flatMap((path) => path ?? []);
      await Promise.allSettled(paths.map((path) => openPath(path)));
      if (load !== loads) return;
    }

    loaded.value = { workspaceId, part: name };
    await handIn();
  }

  /** Gives Go the tabs shown, as they stand once what was given before is in. */
  function handIn(): Promise<void> {
    return takeTurn(handing, async () => {
      if (!loaded.value) return;
      const { workspaceId, part } = loaded.value;
      await app.SetLayoutPart(workspaceId, part, makePart(state.value, activeId.value));
    });
  }

  /** Returns editor groups as a part of the layout, with the paths of their files. */
  function makePart({ rows }: Layout, active = rows[0]?.columns[0]?.id ?? ""): LayoutPart {
    const groups = rows.flatMap((row) => row.columns);
    const tabs = groups.flatMap((group) => group.tabs);
    const shown = tabs.flatMap(({ key }) => places.get(key) ?? []);
    const paths = Object.fromEntries(shown.map(({ foldedPath, path }) => [foldedPath, path]));
    const group = groups.find(({ id }) => id === active);
    const tab = group?.tabs.find(({ id }) => id === group.active);

    return { groups: { rows, active }, paths, file: paths[tab?.key ?? ""] ?? "" };
  }

  /** Remembers a file's place and opens its model, if it is text, with the caret at the line. */
  async function openFile(place: Place, line?: number): Promise<Model | null> {
    places.set(place.foldedPath, place);

    return VIEWS[place.format].view === "code" ? openModel(place, line) : null;
  }

  function listGroups(): Group[] {
    return state.value.rows.flatMap((row) => row.columns);
  }

  function listTabs(): Tab[] {
    return listGroups().flatMap((group) => group.tabs);
  }

  /** find returns the group and index of the tab with the given id, or null. It looks in the given group first. */
  function find(id: string, first = activeGroup()): { group: Group; index: number } | null {
    for (const group of [first, ...listGroups()]) {
      const index = group?.tabs.findIndex((tab) => tab.id === id) ?? -1;
      if (group && index >= 0) return { group, index };
    }

    return null;
  }

  function remove(group: Group, index: number): Tab | undefined {
    const [tab] = group.tabs.splice(index, 1);
    if (tab && group.active === tab.id)
      group.active = (group.tabs[index] ?? group.tabs[index - 1])?.id ?? "";

    return tab;
  }

  /** add makes a tab the active tab of a group. A new preview tab replaces the group's preview tab. */
  function add(group: Group, tab: Tab): void {
    if (!group.tabs.some((other) => other.id === tab.id)) {
      const index = tab.preview ? group.tabs.findIndex((other) => other.preview) : -1;
      const preview = group.tabs[index];
      if (preview && !findModel(preview.key)?.unsaved) {
        group.tabs.splice(index, 1, tab);
        closeFile(preview.key);
      } else {
        if (preview) preview.preview = false;
        group.tabs.splice(group.tabs.findIndex((other) => other.id === group.active) + 1, 0, tab);
      }
    }

    group.active = tab.id;
  }

  /** closeGroup removes a group that has no tabs, unless it is the last. */
  function closeGroup(group: Group): void {
    const all = listGroups();
    const row = state.value.rows.find((candidate) => candidate.columns.includes(group));
    if (group.tabs.length || all.length === 1 || !row) return;
    row.columns.splice(row.columns.indexOf(group), 1);
    if (!row.columns.length) state.value.rows.splice(state.value.rows.indexOf(row), 1);
    if (activeId.value === group.id) {
      activeId.value = listGroups()[Math.min(all.indexOf(group), all.length - 2)]?.id ?? "";
    }
  }

  /** closeFile closes the model and forgets the place of a file no tab shows. */
  function closeFile(key: string, keepsText = false): void {
    if (listGroups().some((group) => group.tabs.some((tab) => tab.key === key))) return;
    places.delete(key);
    if (keepsText) closeModel(key, true);
    else closeModel(key);
  }

  const activeGroup = (): Group | null =>
    listGroups().find((group) => group.id === activeId.value) ?? listGroups()[0] ?? null;

  const activeTab = (): Tab | null => {
    const group = activeGroup();

    return group?.tabs.find((tab) => tab.id === group.active) ?? null;
  };

  // The ids of the tabs that were active, the last one first.
  const used = shallowRef<string[]>([]);
  watch(
    () => activeTab()?.id,
    (id) => id && (used.value = [id, ...used.value.filter((other) => other !== id)]),
  );

  /** Lists the open tabs, each once, the one used last first. */
  function listUsed(): Tab[] {
    const tabs = listTabs();
    const last = used.value.flatMap((id) => tabs.find((tab) => tab.id === id) ?? []);

    return uniqBy([...last, ...tabs], (tab) => tab.id);
  }

  const layout = (): Layout => state.value;

  /** placeOf returns the place of the file with the given key, or null if no open tab shows it. */
  const placeOf = (key: string): Place | null => places.get(key) ?? null;

  /** activeFile returns the place of the active tab's file, for a diff tab too, or null when there is none. */
  const activeFile = (): Place | null => {
    const tab = activeTab();

    return tab ? placeOf(tab.key) : null;
  };

  watch(
    () => (activeTab()?.side ? null : activeFile()),
    (place) => place && remember(place),
  );

  /** Puts a file first among the recent ones. */
  function remember(place: Place): void {
    const others = recent.value.filter((other) => other.foldedPath !== place.foldedPath);
    recent.value = [place, ...others].slice(0, RECENT);
  }

  /** Returns the view a tab can show in place of the script, if its file has one. */
  function findOtherView(tab: Tab | null | undefined): View | undefined {
    const place = tab && !tab.side && placeOf(tab.key);
    if (!place) return undefined;
    if (place.format === Format.FormatMarkdown) return "Rich Text";

    return place.drawable ? "Visual" : undefined;
  }

  function viewOf(tab: Tab | null | undefined): View {
    return (tab?.visual && findOtherView(tab)) || "Script";
  }

  /** Turns the active tab to its other view, if it has one, or back to the script. */
  function showView(isVisual: boolean): void {
    const tab = activeTab();
    if (tab && findOtherView(tab)) tab.visual = isVisual || undefined;
  }

  /** isFollowed reports whether the active tab is the one Follow the agent showed last. */
  const isFollowed = (): boolean => !!agentTab.value && activeTab()?.id === agentTab.value;

  /**
   * open makes a tab of a file or a diff the active one, as the user's pick. A new tab is a preview tab if the given
   * source opens one.
   */
  const open = (
    target: Omit<Tab, "id" | "preview">,
    place?: Place | null,
    groupId?: string,
    source: Source = "navigate",
  ): void => {
    const id = tabId(target);
    const preferred = listGroups().find((candidate) => candidate.id === groupId) ?? activeGroup();
    const group = find(id, preferred)?.group ?? preferred;
    if (!group) return;
    if (place) {
      places.set(place.foldedPath, place);
      record(locate(place));
    }

    add(group, { ...target, id, preview: !!SOURCES[source].preview });
    activeId.value = group.id;
    release(id);
    if (SOURCES[source].focuses) focus();
  };

  /** Gives the keyboard to the editor of the active tab. */
  function focus(): void {
    request.value = { key: activeTab()?.key ?? "", focuses: true };
  }

  /** Opens a file at a position or range, in the app window that is to show it. Skips a folder. */
  const show = (
    place: Place,
    selection?: IPosition | IRange,
    source: Source = "navigate",
  ): void => {
    if (place.isDir) return;
    const holder = windows.findFileHolder(place);
    // The user may be typing here while an agent works.
    windows.ask(holder, { type: "show", place, selection, source }, source !== "agent");
  };

  /** Opens a file at a position or range in this app window. */
  const showHere = (
    place: Place,
    selection?: IPosition | IRange,
    source: Source = "navigate",
  ): void => {
    const group = activeGroup();
    if (!group) return;
    const row = SOURCES[source];
    remember(place);
    const range = selection && toRange(selection);
    const start = range && { lineNumber: range.startLineNumber, column: range.startColumn };
    if (row.record !== false) record(start ? { place, position: start } : locate(place));
    const page = router.currentRoute.value.name;
    const arrival =
      page && page !== "code"
        ? router.push({ name: "code", params: { id: workspace.activeId() } })
        : undefined;

    const id = tabId({ key: place.foldedPath });
    // Follow replaces only its own preview tab, so the user's is pinned.
    if (row.follow && row.preview) {
      group.tabs
        .filter((tab) => tab.preview && tab.id !== agentTab.value)
        .forEach((tab) => pin(tab.id));
    }

    agentTab.value = row.follow ? id : "";
    const tab = group.tabs.find((candidate) => candidate.id === id);
    if (tab && !row.preview) tab.preview = false;
    places.set(place.foldedPath, place);
    // A line that is jumped to shows in the script alone.
    if (tab && range) tab.visual = undefined;
    const isVisual =
      place.drawable && !range && !row.follow && useSettingsStore().isOn("visual.openVisual");
    add(group, {
      id,
      key: place.foldedPath,
      preview: !!row.preview,
      visual: isVisual || undefined,
    });
    openPlace({ place, range, focuses: row.focuses, arrival });
  };

  /** Shows files dropped on a group there, or in a new group on a side of it. Skips the folders. */
  function showDropped(dropped: Place[], groupId: string, side?: Side): void {
    const group = listGroups().find(({ id }) => id === groupId);
    if (!group) return;
    const target = side ? insertGroup(group, side, [], "") : group;
    activeId.value = target.id;
    for (const place of dropped.filter((other) => !other.isDir)) {
      const holder = windows.holderOf(place.foldedPath) || THIS_WINDOW;
      windows.ask(holder, { type: "show", place });
    }

    closeGroup(target);
  }

  /** Shows a place in its other view, if the file is active in this window. */
  const showVisual = (place: Place, selection?: IPosition | IRange, source?: Source): void => {
    show(place, selection, source);
    if (activeFile()?.foldedPath === place.foldedPath) showView(true);
  };

  /** Returns what is asked of a file's editor, or undefined once an editor has done it. */
  const findRequest = (key: string): Request | undefined =>
    request.value?.key === key ? request.value : undefined;

  const clearRequest = (): void => {
    request.value = null;
  };

  const listSelection = (): Place[] => selectedFiles.value;

  /** listRecent lists the last files shown in the active workspace, the newest first. */
  const listRecent = (): Place[] => recent.value;

  const selectFiles = (files: Place[]): void => {
    selectedFiles.value = files;
  };

  /** record records a jump to a place in the history, dropping the places ahead of the current one. */
  const record = (target: Visit | undefined): void => {
    if (!target) return;
    const here = locate();
    const kept = visits.value.slice(0, current.value + 1);
    if (here && kept.at(-1)?.place.foldedPath === here.place.foldedPath) kept.pop();
    for (const visit of here ? [here, target] : [target])
      if (!isSame(kept.at(-1), visit)) kept.push(visit);
    entry.value -= Math.max(0, kept.length - HISTORY);
    visits.value = kept.slice(-HISTORY);
    current.value = visits.value.length - 1;
  };

  /**
   * go moves through the history by the given number of places, -1 back and 1 forward. It returns false at either
   * end, and going back from the place Code was entered at from another page.
   */
  const go = (steps: number): boolean => {
    const here = locate();
    if (here && visits.value[current.value]?.place.foldedPath === here.place.foldedPath) {
      visits.value = visits.value.with(current.value, here);
    } else if (here) {
      record(here);
    }

    const target = visits.value[current.value + steps];
    if (!target || (steps < 0 && current.value <= entry.value)) return false;
    current.value += steps;
    show(target.place, target.position, "history");

    return true;
  };

  /** locate returns a visit to the given file, or the active one, at its caret. It is undefined for no file. */
  function locate(place = activeFile()): Visit | undefined {
    const caret = place && findModel(place.foldedPath)?.caret;

    return place
      ? { place, position: { lineNumber: caret?.line ?? 1, column: caret?.column ?? 1 } }
      : undefined;
  }

  /** isSame reports whether a visit is to the same line of the same file as another. */
  function isSame(visit: Visit | undefined, other: Visit): boolean {
    return (
      !!visit &&
      visit.place.foldedPath === other.place.foldedPath &&
      visit.position.lineNumber === other.position.lineNumber
    );
  }

  const activate = (groupId: string): void => {
    const group = listGroups().find((candidate) => candidate.id === groupId);
    if (!group) return;
    activeId.value = groupId;
    release(group.active);
  };

  /** release ends Follow the agent's hold on its tab, pinning the tab if the user picked it. */
  function release(id: string): void {
    if (id && id === agentTab.value) pin(id);
    agentTab.value = "";
  }

  const pin = (id: string): void => {
    listGroups().forEach((group) =>
      group.tabs.filter((tab) => tab.id === id).forEach((tab) => (tab.preview = false)),
    );
  };

  /** Closes tabs, but first asks whether to save their unsaved files. Returns false if they stay. */
  async function closeTabs(tabs: Tab[]): Promise<boolean> {
    const closing = [...tabs];
    const action = closing.length > 1 ? "Closing the tabs" : "Closing the tab";
    if (!(await askToSave(listUnsaved(closing), action))) return false;
    closing.forEach((tab) => close(tab.id));
    if (closing.length) focus();

    return true;
  }

  /** Drops a file's unsaved text here, after a discard. A file that the discard deleted closes. */
  async function dropUnsaved({ path, foldedPath }: Place): Promise<void> {
    const model = findModel(foldedPath);
    if (!model) return;
    const place = await workspaceApi.Locate(path);
    if (place.missing) return dropFile(place);
    await applyChanges([path]);
    await keepDisk(model);
  }

  /** listUnsaved lists the given tabs' unsaved files that no other tab shows. */
  function listUnsaved(tabs: Tab[]): Place[] {
    const others = listTabs()
      .filter((tab) => !tabs.includes(tab))
      .map((tab) => tab.key);

    return [...new Set(tabs.map((tab) => tab.key))].flatMap((key) => {
      const model = findModel(key);

      return model?.unsaved && !others.includes(key) ? [model.place] : [];
    });
  }

  /**
   * Closes a tab, and its file's model if no other tab shows the file. Where the tab goes to
   * another app window, Go keeps the unsaved text.
   */
  const close = (id: string, keepsText = false): void => {
    const home = find(id);
    if (!home) return;
    const tab = remove(home.group, home.index);
    closeGroup(home.group);
    if (tab) closeFile(tab.key, keepsText);
  };

  /**
   * Closes tabs that go to another app window, and returns them as its part of the layout. Every
   * other tab of their files goes along, since a file is open in one app window alone.
   */
  function takeOut(ids: string[]): LayoutPart {
    // Of a file open in two groups, the active one's tab stands first and so gives its view.
    const all = [...(activeGroup()?.tabs ?? []), ...listTabs()];
    const [picked, others] = partition(all, (tab) => ids.includes(tab.id));
    const keys = picked.map((tab) => tab.key);
    const tabs = [...others.filter((tab) => keys.includes(tab.key)), ...picked];
    const pinned = uniqBy(tabs, (tab) => tab.id).map((tab) => ({ ...tab, preview: false }));
    const part = makePart(makeLayout(pinned));
    tabs.forEach((tab) => close(tab.id, true));

    return part;
  }

  /**
   * Opens the tabs that another app window took out, or that Home opens again, once this one has its
   * own. The one that was active comes last. A file that is gone may still have unsaved text in Go,
   * so it is skipped only where that is asked.
   */
  async function takeIn({ groups, paths, file }: LayoutPart, skipsMissing = false): Promise<void> {
    const id = workspace.activeId();
    const { workspaceId } = await until(loaded).toBeTruthy();
    if (workspaceId !== id) return;
    const columns = (groups as Layout).rows.flatMap((row) => row.columns);
    const tabs = sortBy(
      columns.flatMap((group) => group.tabs),
      [({ key }) => paths?.[key] === file],
    );
    // Found one by one, each would be active for a moment. The explorer follows the active file a
    // little later, and would open an earlier one again over the last.
    const found = await Promise.all(
      tabs.map(async ({ key }) => (paths?.[key] ? loadQuery(placeQuery(paths[key])) : undefined)),
    );
    tabs.forEach((tab, index) => {
      const place = found[index];
      if (!place || (place.missing && skipsMissing)) return;
      if (tab.side) {
        open(tab, place);

        return;
      }

      showHere(place, { lineNumber: tab.line ?? 1, column: 1 });
      showView(!!tab.visual);
    });
  }

  /** insertGroup adds a group with the given tabs on a side of a group and returns it as the layout holds it. */
  function insertGroup(group: Group, side: Side, tabs: Tab[], active: string): Group {
    const rows = state.value.rows;
    const row = rows.find((candidate) => candidate.columns.includes(group)) ?? rows[0];
    const newGroup: Group = { id: crypto.randomUUID(), tabs, active };
    const offset = side === "right" || side === "down" ? 1 : 0;
    if (side === "left" || side === "right")
      row.columns.splice(row.columns.indexOf(group) + offset, 0, newGroup);
    else rows.splice(rows.indexOf(row) + offset, 0, { columns: [newGroup] });

    // Return the reactive copy, so a tab added later is drawn at once.
    return listGroups().find((candidate) => candidate.id === newGroup.id) ?? newGroup;
  }

  /** split copies the active tab into a new group beside it ("row") or below it ("column"). */
  const split = (direction: "row" | "column"): void => {
    const group = activeGroup();
    if (!group?.active) return;
    const active = group.tabs
      .filter((tab) => tab.id === group.active)
      .map((tab) => ({ ...tab, preview: false }));
    activeId.value = insertGroup(
      group,
      direction === "row" ? "right" : "down",
      active,
      group.active,
    ).id;
  };

  /** move moves a tab to an index of a group, or into a new group on a side of it. */
  const move = (id: string, groupId: string, destination: number | Side): void => {
    const home = find(id);
    const group = listGroups().find((candidate) => candidate.id === groupId);
    const tab = home && group && remove(home.group, home.index);
    if (!home || !group || !tab) return;
    const target =
      typeof destination === "number" ? group : insertGroup(group, destination, [], "");
    const existing = target.tabs.findIndex((other) => other.id === id);
    if (existing >= 0) target.tabs.splice(existing, 1);
    target.tabs.splice(
      Math.min(typeof destination === "number" ? destination : 0, target.tabs.length),
      0,
      tab,
    );
    target.active = id;
    activeId.value = target.id;
    closeGroup(home.group);
  };

  /** rename renames or moves a file or folder on disk and retargets its tabs. It throws if Go refuses. */
  const rename = async (source: string, target: string): Promise<void> => {
    await workspaceApi.Rename(source, target);
    await follow(source, target);
  };

  /** Moves the tabs of a renamed file, or of the files of a renamed folder, to their new places. */
  async function follow(source: string, target: string): Promise<void> {
    const foldedPath = (await loadQuery(placeQuery(source)))?.foldedPath;
    if (!foldedPath) return;
    for (const old of listUnder(foldedPath)) {
      const place = await loadQuery(placeQuery(target + old.path.slice(source.length)));
      if (place) retarget(old.foldedPath, place);
    }
  }

  /** retarget moves the tabs, place and model of a renamed file to its new place. */
  function retarget(key: string, place: Place): void {
    for (const group of listGroups()) {
      for (const tab of group.tabs.filter((candidate) => candidate.key === key)) {
        tab.key = place.foldedPath;
        const id = tabId(tab);
        if (group.active === tab.id) group.active = id;
        tab.id = id;
      }
    }

    places.delete(key);
    places.set(place.foldedPath, place);
    visits.value = visits.value.map((visit) =>
      visit.place.foldedPath === key ? { ...visit, place } : visit,
    );
    renameModel(key, place);
  }

  // Typing in a peek leaves an unsaved file with no tab, so it gets one.
  watch(
    () => unsavedModels().filter((model) => !find(tabId({ key: model.place.foldedPath }))),
    (untabbed) => {
      const group = activeGroup();
      if (!group) return;
      for (const model of untabbed) {
        places.set(model.place.foldedPath, model.place);
        const index = group.tabs.findIndex((tab) => tab.id === group.active) + 1;
        const id = tabId({ key: model.place.foldedPath });
        group.tabs.splice(index, 0, { id, key: model.place.foldedPath, preview: false });
        group.active ||= id;
      }
    },
  );

  return {
    wiki,
    panel,
    compareFile,
    copied,
    loaded,
    handIn,
    takeOut,
    takeIn,
    layout,
    listGroups,
    listTabs,
    listUsed,
    activeGroup,
    activeTab,
    activeFile,
    isFollowed,
    placeOf,
    findOtherView,
    viewOf,
    showView,
    show,
    showHere,
    showVisual,
    showDropped,
    open,
    focus,
    findRequest,
    clearRequest,
    listSelection,
    listRecent,
    selectFiles,
    record,
    go,
    activate,
    pin,
    closeTabs,
    dropUnsaved,
    close,
    split,
    move,
    rename,
    applyFix,
  };
});

export function tabId({ key, side, root = "", hash = "" }: Omit<Tab, "id" | "preview">): string {
  return side ? `diff:${side}@${hash}:${root}:${key}` : `file:${key}`;
}

/** toRange returns a position as the empty range at it, and a range as it is. */
function toRange(selection: IPosition | IRange): IRange {
  if ("startLineNumber" in selection) return selection;
  const { lineNumber, column } = selection;

  return {
    startLineNumber: lineNumber,
    startColumn: column,
    endLineNumber: lineNumber,
    endColumn: column,
  };
}
