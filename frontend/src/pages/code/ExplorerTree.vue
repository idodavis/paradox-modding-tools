<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from "vue";
import { useMutation } from "@pinia/colada";
import { useDebounceFn, useEventBus, watchDebounced } from "@vueuse/core";
import { Clipboard, Events } from "@wailsio/runtime";
import { clamp } from "es-toolkit";
import {
  FileTree,
  prepareFileTreeInput,
  preparePresortedFileTreeInput,
  type FileTreeDensityKeyword,
  type FileTreeDirectoryHandle,
  type FileTreeRowDecoration,
  type GitStatus,
  type GitStatusEntry,
} from "@pierre/trees";
import type { ContextMenuItem } from "@nuxt/ui";

import {
  canCopyToMod,
  canSaveAsDds,
  COMMANDS,
  compare,
  copyToFolder,
  copyToMod,
  findCommand,
  hideDisabled,
  openPage,
  pickMod,
  removeFolder,
  removeMod,
  trashFiles,
} from "@/app/commands";
import { THIS_WINDOW } from "@/app/windows";
import { toast } from "@/lib/feedback";
import { describeItems } from "@/lib/file";
import { keepMovedFocus } from "@/lib/focus";
import { describeError, list } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { gitStatusQuery } from "@/queries/git";
import { allFoldersQuery, folderQuery, placeQuery, rootsQuery } from "@/queries/workspace";
import { useAgentStore } from "@/stores/agent";
import { tabId, useEditorStore } from "@/stores/editor";
import { useGitStore } from "@/stores/git";
import { useSearchStore } from "@/stores/search";
import { useSettingsStore } from "@/stores/settings";
import type { ShellStart } from "@/stores/terminal";
import { useUndoStore, type Move, type Step } from "@/stores/undo";
import { COMMAND_BUS, useWindowsStore } from "@/stores/windows";
import {
  FILE_DRAG,
  isUnmounted,
  loadDragged,
  loadPlaces,
  ORIGIN_AGENT_FOLDER,
  useWorkspaceStore,
  VANILLA,
} from "@/stores/workspace";
import type { FileDrop } from "@services/app/models";
import * as app from "@services/app/service";
import * as editorApi from "@services/editor/service";
import type { FileChange, Place } from "@services/workspace/models";
import * as workspaceApi from "@services/workspace/service";

import { findIcon, listIcons } from "./editor/tabs";
import SaveDdsModal from "./SaveDdsModal.vue";

const { roots } = defineProps<{ roots: Place[] }>();
// Hiding the filter box clears the filter, so a hidden box hides no row.
const filtering = defineModel<boolean>("filtering", { default: false });
/** Whether any folder is open. */
const isUnfolded = defineModel<boolean>("unfolded", { default: false });
defineExpose({ add, reload, reveal, turnAll });

/** GIT_MARKS maps each git status to the mark the tree shows. */
const GIT_MARKS: Record<string, GitStatus> = {
  modified: "modified",
  added: "added",
  deleted: "deleted",
  renamed: "renamed",
  untracked: "untracked",
  conflict: "modified",
};
/** SYMBOLS maps each file icon to its symbol id in the tree's sprite. */
const SYMBOLS = new Map(listIcons().map((icon, index) => [icon, `pmt-${index}`]));
/** PACKAGE_PATHS and LOCK_PATHS draw the package of an external mod and the lock of a read-only root. */
const PACKAGE_PATHS = `<path d="m7.5 4.27 9 5.15"/><path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/>`;
const LOCK_PATHS = `<rect width="18" height="11" x="3" y="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>`;
/** STROKE is how the root marks are drawn: lines in the row's text color. */
const STROKE = `fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"`;
/** EXTERNAL is the root mark of an external mod: a package and a lock. */
const EXTERNAL = { name: "pmt-external", width: 32, height: 16, viewBox: "0 0 32 16" };
/** SPRITE is the SVG sheet of the file icons, one symbol for each, and of the root marks. */
const SPRITE = `<svg xmlns="http://www.w3.org/2000/svg" width="0" height="0" style="position: absolute">${[
  ...SYMBOLS,
]
  .map(
    ([icon, id]) =>
      `<symbol id="${id}" viewBox="0 0 800 800"><image href="${icon}" width="800" height="800"/></symbol>`,
  )
  .join(
    "",
  )}<symbol id="${EXTERNAL.name}" viewBox="0 0 48 24" ${STROKE}>${PACKAGE_PATHS}<g transform="translate(24 0)">${LOCK_PATHS}</g></symbol></svg>`;
const DIMMED = "color: var(--fg-3)";
/** How long letters typed one after another are read as one beginning of a name. */
const LETTERS_MS = 500;
const MAX_NAMED = 5;
/** How many listed folders are listed again one by one. More are listed in one call, with all under them. */
const MANY_FOLDERS = 50;
/** MENU_CONTENT is the context menu's content options, one object so the menu is not drawn again on each render. */
const MENU_CONTENT = { onCloseAutoFocus: resume };

/** A row before and after the tree moved it. */
interface Renamed {
  source: string;
  destination: string;
}

const agent = useAgentStore();
const editor = useEditorStore();
const git = useGitStore();
const search = useSearchStore();
const settings = useSettingsStore();
const undo = useUndoStore();
const windows = useWindowsStore();
const workspace = useWorkspaceStore();
const commandBus = useEventBus(COMMAND_BUS);
const saveDds = useOverlay().create(SaveDdsModal);
const host = useTemplateRef("host");
const view = shallowRef<FileTree>();
const menu = shallowRef<ContextMenuItem[][]>([]);
const filter = shallowRef("");
/** Whether the filter waits for the files. */
const isListing = shallowRef(false);

// Every row of the tree is a path with its root's label first and a slash after each folder.
const places = new Map<string, Place>(); // a row's place: each root's, and each row a folder listing gave
const members = new Map<string, Set<string>>(); // the rows of each listed folder row
// The one listing of every folder, under way or done. It is missing until something needs them all.
let listing: Promise<void> | undefined;
// Each new row's step, the move in it that made the file or folder, and the function that stops
// watching for its naming to be cancelled.
const drafts = new Map<string, { step: Step; made: Move; stop: () => void }>();
const icons: Record<string, { name: string; viewBox: string }> = {}; // a file's icon by its name
// The roots' rows in their origins' colors, in a sheet of their own so a new color needs no new tree.
const rootSheet = new CSSStyleSheet();
// The rows git ignores are dimmed; a git status would count them as changes in every folder above.
const ignoredSheet = new CSSStyleSheet();
const undrawableSheet = new CSSStyleSheet();
// A dot folder or file, and what a dot folder holds, is dimmed as hidden.
const dotSheet = new CSSStyleSheet();
paint(dotSheet, ['[data-item-path*="/."]'], DIMMED);
// The app's scrollbar color, which the tree inherits, would bring back the system's bar with its arrows.
const scrollSheet = new CSSStyleSheet();
paint(scrollSheet, ['[data-file-tree-virtualized-scroll="true"]'], "scrollbar-color: auto");
// A folder in which every change is a new file has the color of a new file.
const newFilesSheet = new CSSStyleSheet();
const cutSheet = new CSSStyleSheet();
// The tree lights the folder of its own moves alone.
const dropSheet = new CSSStyleSheet();
// What a menu item chose to do, run once the menu has closed and released the keyboard.
let deferred: (() => void) | undefined;

const labels = computed(() => {
  const counts = new Map<string, number>();

  return roots.map((root) => {
    // The tree reads a "/" as a folder, so a mod's name writes it as a look-alike slash.
    const label = workspace.originName(root.origin).replaceAll("/", "∕");
    const count = (counts.get(label) ?? 0) + 1;
    counts.set(label, count);

    return count > 1 ? `${label} (${count})` : label;
  });
});
const writable = computed(() => roots.some((root) => !root.readOnly && !root.missing));
// Changes whenever the tree must be built again.
const shape = computed(() =>
  [
    roots.map((root) => `${root.path}${root.missing}`).join("|"),
    labels.value.join("|"),
    writable.value,
    settings.isOn("code.stickyFolders"),
    settings.value("code.density"),
    settings.isOn("code.hideBinaries"),
    settings.isOn("code.hideDotFolders"),
  ].join("\n"),
);

const stops = [
  Events.On("workspace:file-changed", ({ data }) => changed(data ?? [])),
  Events.On("git:changed", () => void markGit()),
  Events.On("app:files-dropped", ({ data, sender }) => {
    if (sender === THIS_WINDOW) void takeDropped(data);
  }),
];
onMounted(mount);
onBeforeUnmount(() => {
  stops.forEach((stop) => stop());
  view.value?.cleanUp();
});
watch(shape, mount);
watch(buildStyles, (css) => rootSheet.replaceSync(css), { immediate: true });
watch(() => git.repositories, markGit);
// Setting the git marks draws the rows again, with their review marks.
watch(() => agent.reviews, markGit);
watch(() => roots.map((root) => workspace.isDisabled(root.origin)).join(), markGit);
watch(() => editor.activeFile()?.foldedPath, follow);
watch(() => editor.viewOf(editor.activeTab()), dimUndrawable);
watch(
  () => (editor.copied.isCut ? listSelectors(editor.copied.places) : []),
  (rows) => paint(cutSheet, rows, "opacity: 0.5"),
  { immediate: true },
);
watchDebounced(filter, filterRows, { debounce: 200 });
watch(filtering, (shown) => {
  if (!shown) filter.value = "";
  void filterRows();
});

/** mount builds the tree of the roots, with nothing listed yet. */
function mount(): void {
  // Cleaning up leaves the old tree's element in the host.
  view.value?.getFileTreeContainer()?.remove();
  view.value?.cleanUp();
  [places, members, drafts].forEach((map) => map.clear());
  listing = undefined;
  Object.keys(icons).forEach((name) => delete icons[name]);
  if (!host.value || !roots.length) return;
  roots.forEach((root, index) => places.set(`${labels.value[index]}/`, root));
  const tree = new FileTree({
    // The roots stay in the workspace's load order; the tree sorts what each root holds.
    preparedInput: preparePresortedFileTreeInput(labels.value.map((label) => `${label}/`)),
    initialExpansion: "closed",
    icons: { set: "none", spriteSheet: SPRITE },
    density: settings.value("code.density") as FileTreeDensityKeyword,
    stickyFolders: settings.isOn("code.stickyFolders"),
    renderRowDecoration: ({ item }) =>
      isRoot(item.path)
        ? markRoot(roots[rootIndex(item.path)])
        : (markReview(item.path) ?? markUnmounted(item.path)),
    onSelectionChange: select,
    renaming: writable.value && {
      canRename: ({ path, isFolder }) => {
        const row = rowOf(path, isFolder);

        return isWritable(row) && !isOwn(row);
      },
      onRename: ({ sourcePath, destinationPath, isFolder }) =>
        rename({
          source: rowOf(sourcePath, isFolder),
          destination: rowOf(destinationPath, isFolder),
        }),
      onError: (words) => {
        const row = view.value?.getFocusedPath() ?? "";
        // Go says it in PMT's words.
        void workspaceApi.CheckName(findPath(row), typed.trim()).then(
          () => refuse(row, words),
          (reason: unknown) => refuse(row, reason),
        );
      },
    },
    dragAndDrop: {
      canDrop: ({ target }) =>
        target.kind === "directory" && isWritable(target.directoryPath ?? ""),
      onDropComplete: ({ draggedPaths, target }) => {
        const rows = draggedPaths
          .map((source) => ({
            source,
            destination: `${target.directoryPath}${takeName(source)}${source.endsWith("/") ? "/" : ""}`,
          }))
          .filter(({ source, destination }) => source !== destination);
        if (rows.length) moveRows(rows);
      },
      onDropError: (words, { draggedPaths, target }) => {
        const isTaken = (name: string) => hasRow(`${target.directoryPath}${name}`);
        const taken = draggedPaths.map(takeName).find(isTaken);
        warn(taken ? `${taken} is here already` : words);
      },
    },
  });
  tree.subscribe(() => {
    isUnfolded.value = labels.value.some((label) => isExpanded(`${label}/`));
    loadExpanded();
  });
  tree.render({ containerWrapper: host.value });
  const shadow = findShadow();
  if (shadow) {
    shadow.adoptedStyleSheets.push(
      rootSheet,
      newFilesSheet,
      ignoredSheet,
      undrawableSheet,
      dotSheet,
      scrollSheet,
      cutSheet,
      dropSheet,
    );
  }

  view.value = tree;
  void markGit();
  follow();
  void filterRows();
}

/**
 * Returns the CSS of the root rows: a bar in the origin's color, and the name too where mods are colored.
 * Their quiet words are set as the section headers' "read-only" is.
 */
function buildStyles(): string {
  return roots
    .map((root, index) => {
      const row = CSS.escape(`${labels.value[index]}/`);
      const color = workspace.markColor(root.origin);
      const colored = workspace.isColored() ? `color: ${color};` : "";
      const isDisabled = workspace.isDisabled(root.origin);
      const text = isDisabled ? "color: var(--fg-3);" : colored;

      return `[data-item-path="${row}"] { font-weight: 600; ${text} border-radius: 0; box-shadow: inset 3px 0 0 ${color}; }
        [data-item-path="${row}"] [data-item-section="content"] { text-decoration: ${isDisabled ? "line-through" : "none"}; }
        [data-item-path="${row}"] [data-item-section="decoration"] { font-size: var(--text-11); font-weight: 400; }`;
    })
    .join("\n");
}

/**
 * markRoot returns the mark at the end of a root's row: quiet words for a folder that is gone, the
 * agent folder and a disabled mod, a package and a lock for an external mod, a lock for the game.
 */
function markRoot(root: Place | undefined): FileTreeRowDecoration | null {
  if (root?.missing) return markWords("missing", `There is no folder ${root.path}`);
  if (root && workspace.isDisabled(root.origin)) return markWords("disabled", "Disabled");
  if (root?.origin === ORIGIN_AGENT_FOLDER)
    return markWords("agent folder", "Where this workspace's agents start");
  if (!root?.readOnly) return null;

  return workspace.isExternal(root.origin)
    ? { icon: EXTERNAL, title: "External mod, read-only" }
    : { icon: "file-tree-icon-lock", title: "Read-only" };
}

function markWords(text: string, title: string, color = "var(--fg-3)"): FileTreeRowDecoration {
  return { text, parts: [{ text, color }], title };
}

/**
 * markReview returns the mark at the end of the row of a file under review,
 * which an agent changed: a dot in the accent color. Any other row has none.
 */
function markReview(row: string): FileTreeRowDecoration | null {
  if (!agent.findReview(findPath(row))) return null;

  return markWords("●", "An agent changed this file. It is under review.", "var(--accent-text)");
}

/**
 * markUnmounted returns the mark at the end of the row of a file in the agent
 * folder at a path the game would load in a mod, where the game never reads it.
 */
function markUnmounted(row: string): FileTreeRowDecoration | null {
  const place = places.get(row);
  if (!place || !isUnmounted(place)) return null;

  return markWords(
    "not in a mod",
    "The game won't load this file here. Move it to the same path in a mod.",
    "var(--orange-text)",
  );
}

/** rootIndex returns the index of the root a row is under, or -1 for a row under none. */
const rootIndex = (row: string) => labels.value.indexOf(row.slice(0, row.indexOf("/")));
/** isRoot reports whether a row is a root's own row. */
const isRoot = (row: string) => row.indexOf("/") === row.length - 1;

/** Tells whether what a row is can be changed. A folder may hold an external mod. */
function isWritable(row: string): boolean {
  const root = roots[rootIndex(row)];

  return !!root && !root.missing && !(places.get(row) ?? root).readOnly;
}

/** Tells whether a row is a mod's or a folder's own row, which it has in a folder that holds it too. */
function isOwn(row: string): boolean {
  return places.get(row)?.relativePath === "";
}

/** Tells whether a row is that of a folder itself which the user added beside the mods. */
function isAdded(row: string): boolean {
  const origin = places.get(row)?.origin ?? "";

  return isOwn(row) && origin !== ORIGIN_AGENT_FOLDER && workspace.isPlainFolder(origin);
}

/** rowOf returns the row of a path the tree hands out. The tree leaves off the slash a folder's row ends in. */
function rowOf(path: string, isFolder: boolean): string {
  return isFolder && !path.endsWith("/") ? `${path}/` : path;
}

/** findPath finds a row's path on disk. It is "" for a row the tree lacks. */
function findPath(row: string): string {
  return places.get(row)?.path ?? drafts.get(row)?.made.to ?? "";
}

/** Lists the rows an act on one is for: all that are picked if it is one of them, but none inside another. */
function listActed(row: string): string[] {
  const picked = view.value?.getSelectedPaths() ?? [];
  if (!picked.includes(row)) return [row];

  return picked.filter(
    (path) =>
      !picked.some((other) => other !== path && other.endsWith("/") && path.startsWith(other)),
  );
}

function listPlaces(rows: string[]): Place[] {
  return rows.flatMap((row) => places.get(row) ?? []);
}

/** The row of the folder that a drag from another tree is over, and where the pointer is. */
const dropTarget = shallowRef<{ folder: string; left: number; top: number; isCopy: boolean }>();
watch(
  () => dropTarget.value?.folder,
  (folder) => {
    const rows = folder ? [buildSelector(folder, false)] : [];
    paint(dropSheet, rows, "background-color: var(--trees-selected-bg)");
  },
);
const isOwnDrag = shallowRef(false);
const dropWords = computed(() => {
  const { folder = "", isCopy = false } = dropTarget.value ?? {};
  const target = places.get(folder);
  const owner = workspace.originName(target?.origin ?? "");
  if (workspace.dragged.every(isOurs))
    return `${isCopy ? "Copy" : "Move"} to ${target?.relativePath || owner}`;
  const folders = new Set(
    workspace.dragged.map(({ isDir, relativePath, folder }) => (isDir ? relativePath : folder)),
  );
  const [only] = folders.size === 1 ? folders : [];

  return `Copy to ${[owner, only].filter(Boolean).join(", ")}`;
});
/** The place of the pointer, for the tooltip that goes with it. */
const pointer = computed(() => {
  const { left = 0, top = 0 } = dropTarget.value ?? {};

  return { getBoundingClientRect: () => new DOMRect(left, top, 0, 0) };
});

/** Puts the rows of a drag in it as files. The tree itself puts in only the row under the pointer, as text. */
function startDrag(event: DragEvent): void {
  const text = event.dataTransfer?.getData("text/plain") ?? "";
  workspace.carry(event, listPlaces(listActed(places.has(text) ? text : `${text}/`)));
  isOwnDrag.value = true;
}

function endDrag(): void {
  workspace.dragged = [];
  isOwnDrag.value = false;
}

/** Tells whether a drop takes a file into the folder. What is read-only is copied to its own path. */
function isOurs({ readOnly }: Place): boolean {
  return !readOnly;
}

/** Follows a drag from another tree, and one of this tree with Ctrl. The tree itself only moves rows. */
function hoverDrop(event: DragEvent): void {
  const folder = findFolder(findRowElement(event)?.dataset.itemPath ?? "");
  const isOutside = isFromOutside(event.dataTransfer);
  const isCopy = isOutside || event.ctrlKey;
  const isFile = (!isOwnDrag.value || isCopy) && event.dataTransfer?.types.includes(FILE_DRAG);
  dropTarget.value =
    (isFile || isOutside) && places.has(folder) && isWritable(folder)
      ? { folder, left: event.clientX, top: event.clientY, isCopy }
      : undefined;
  // Wails would show that files from outside can be dropped on any row.
  if (!event.dataTransfer || (!dropTarget.value && !isOutside)) return;
  event.preventDefault();
  event.stopPropagation();
  const effect = !isCopy && workspace.dragged.every(isOurs) ? "move" : "copy";
  event.dataTransfer.dropEffect = dropTarget.value ? effect : "none";
}

/** Tells whether a drag has files of another program, as the file manager. */
function isFromOutside(drag: DataTransfer | null): boolean {
  return !!drag?.types.includes("Files");
}

function leaveDrop(event: DragEvent): void {
  const to = event.relatedTarget;
  if (!(to instanceof Node && host.value?.contains(to))) dropTarget.value = undefined;
}

async function drop(event: DragEvent): Promise<void> {
  const { folder, isCopy } = dropTarget.value ?? {};
  dropTarget.value = undefined;
  if (!folder) return;
  // Wails takes files from outside, and Go then tells their paths.
  if (isFromOutside(event.dataTransfer)) {
    litFolder = folder;

    return;
  }

  event.preventDefault();
  event.stopPropagation();
  const carried = await loadDragged(event);
  if (!carried.every(isOurs)) copyToMod(carried, places.get(folder)?.origin);
  else if (isCopy) copyToFolder(carried, findPath(folder));
  else moveInto(carried, folder);
}

/** The row of the folder that files from outside were dropped on. It stays "" on Linux, which tells no page of a drop. */
let litFolder = "";

/** Copies the files from outside that were dropped on this tree. */
async function takeDropped({ paths, x, y }: FileDrop): Promise<void> {
  if (!host.value?.contains(document.elementFromPoint(x, y))) return;
  const element = findShadow()?.elementFromPoint(x, y)?.closest<HTMLElement>("[data-item-path]");
  const folder = litFolder || findFolder(element?.dataset.itemPath ?? "");
  litFolder = "";
  if (isWritable(folder)) copyToFolder(await loadPlaces(paths ?? []), findPath(folder));
}

/** Moves files and folders into the folder of a row, but for those that are in it already. */
function moveInto(moved: Place[], folder: string): void {
  const here = `${places.get(folder)?.foldedPath}/`;
  const others = moved.filter(({ foldedPath }) => findParent(foldedPath) !== here);
  const moves = others.map(({ path, name }) => ({ from: path, to: `${findPath(folder)}/${name}` }));
  if (moves.length) void undo.move(`Moved ${describeItems(others)}`, moves);
}

/** listRows lists the rows the explorer knows: each root's, then each row a folder's listing gave. */
function listRows(): string[] {
  return [...places.keys()];
}

/** Tells whether the tree has a file or a folder at a path. */
function hasRow(path: string): boolean {
  return !!(view.value?.getItem(path) ?? view.value?.getItem(`${path}/`));
}

/** findParent finds the folder a row is in. */
function findParent(row: string): string {
  return row.slice(0, row.replace(/\/$/, "").lastIndexOf("/") + 1);
}

/** findFolder finds a row's folder: the row itself for a folder, else the folder it is in. */
function findFolder(row: string): string {
  return row.endsWith("/") ? row : findParent(row);
}

/** takeName returns the last part of a row, without the slash a folder's row ends in. */
function takeName(row: string): string {
  return row.replace(/\/$/, "").split("/").at(-1) ?? "";
}

/** findHandle finds the handle of a folder row in the tree. It is undefined for a file or a row the tree lacks. */
function findHandle(row: string): FileTreeDirectoryHandle | undefined {
  const item = view.value?.getItem(row);

  return item && "expand" in item ? item : undefined;
}

/** loadExpanded lists every folder that has been expanded and not listed yet. */
function loadExpanded(): void {
  for (const row of listRows())
    if (row.endsWith("/") && !members.has(row) && isExpanded(row)) void load(row);
}

/**
 * load lists a folder row and puts its rows in the tree. A folder gone from
 * disk changes nothing. The tree draws a folder that holds only one folder
 * as one row with it. So when such a folder is open, the folder inside it
 * opens too and takes its selection.
 */
async function load(row: string): Promise<void> {
  let children: Place[];
  try {
    children = (await loadQuery(folderQuery(findPath(row)))) ?? [];
  } catch {
    return;
  }

  // The tree may have been built again meanwhile, without the row's root.
  if (!places.has(row)) return;

  const before = members.get(row);
  apply(row, children);
  const made = [...(members.get(row) ?? [])].filter(
    (path) => path.endsWith("/") && !before?.has(path),
  );
  // Once every folder is listed, so is one that is made later.
  if (listing && before && made.length) {
    await loadAll(made);
    draw(listRows().filter((path) => made.some((folder) => path.startsWith(folder))));
  }

  const [only] = children;
  const outer = findHandle(row);
  const inner = children.length === 1 && only.isDir ? findHandle(`${row}${only.name}/`) : undefined;
  if (!inner || !outer?.isExpanded()) return;
  inner.expand();
  if (!outer.isSelected()) return;
  inner.select();
  outer.deselect();
}

/** apply makes a folder row hold the listed rows, adding the new ones and removing those that are gone. */
function apply(row: string, children: Place[]): void {
  const before = [...(members.get(row) ?? [])];
  const held = record(row, children);
  draw(
    [...held],
    before.filter((path) => !held.has(path)),
  );
}

/** Puts the rows in the tree that it lacks, and takes out those that are gone. */
function draw(rows: string[], gone: string[] = []): void {
  const tree = view.value;
  const removed = gone.filter((path) => tree?.getItem(path));
  const added = rows.filter((path) => !tree?.getItem(path));
  tree?.batch([
    ...removed.map((path) => ({ type: "remove" as const, path, recursive: true })),
    ...added.map((path) => ({ type: "add" as const, path })),
  ]);
  tree?.setIcons({ set: "none", spriteSheet: SPRITE, byFileName: icons });
  dimUndrawable();
}

/** Records the rows that a folder row holds, and returns them. */
function record(row: string, children: Place[]): Set<string> {
  const held = new Set<string>();
  for (const child of children) {
    const path = `${row}${child.name}${child.isDir ? "/" : ""}`;
    held.add(path);
    places.set(path, child);
    if (!child.isDir)
      icons[child.name] = { name: SYMBOLS.get(findIcon(child)) ?? "", viewBox: "0 0 800 800" };
  }

  members.set(row, held);

  return held;
}

/** Lists every folder, unless that was done already. */
function listAll(): Promise<void> {
  listing ??= loadAll(listRows().filter(isRoot)).catch((error: unknown) => {
    listing = undefined;
    throw error;
  });

  return listing;
}

/** Lists folder rows, each with every folder under it, in one call. */
async function loadAll(rows: string[]): Promise<void> {
  const found = rows.filter((row) => !places.get(row)?.missing);
  const listed = await loadQuery(allFoldersQuery(found.map(findPath)));
  found.forEach((row, index) => {
    const place = places.get(row);
    // The tree may have been built again meanwhile, without the row's root.
    if (!place) return;
    forget(row);
    places.set(row, place);
    const folders = new Map<string, string>(); // the row of each folder under this one, by its path
    const held = Map.groupBy(listed?.[index] ?? [], ({ path, name, isDir }) => {
      const parent = folders.get(path.slice(0, -name.length - 1)) ?? row;
      if (isDir) folders.set(path, `${parent}${name}/`);

      return parent;
    });
    held.forEach((children, parent) => record(parent, children));
  });
}

/** Puts every row that has been listed in the tree at once, with the folder rows open that isOpen names. */
function showAll(isOpen: (folder: string) => boolean): void {
  const tree = view.value;
  if (!tree) return;
  // With a filter on, the tree opens folders of its own, and goes through every path at each that opens.
  const search = tree.getSearchValue();
  tree.setSearch(null);
  const open = listRows().filter((row) => row.endsWith("/") && isOpen(row));
  // The tree sorts what a root holds, and the roots stay in the workspace's load order.
  const sorted = labels.value.flatMap(
    (label) => prepareFileTreeInput(listRows().filter((row) => row.startsWith(`${label}/`))).paths,
  );
  tree.resetPaths({
    preparedInput: preparePresortedFileTreeInput(sorted),
    initialExpandedPaths: open,
  });
  // The tree misses the folders of a root that is out of the order of names. The inner ones open
  // first, while their root still hides them, so that none is drawn.
  for (const row of open.toReversed()) if (!isExpanded(row)) findHandle(row)?.expand();
  tree.setSearch(search || null);
  tree.setIcons({ set: "none", spriteSheet: SPRITE, byFileName: icons });
  dimUndrawable();
}

function isExpanded(row: string): boolean {
  return !!findHandle(row)?.isExpanded();
}

/** How many times folders were folded with all under them. */
let folds = 0;

/** Opens folder rows, or all without them, with every folder under them, or folds them. */
async function turnAll(isOpen: boolean, rows?: string[]): Promise<void> {
  // A new row that has no name yet would be lost.
  if (drafts.size) return;
  const isUnder = (folder: string) => !rows || rows.some((row) => folder.startsWith(row));
  if (!isOpen) {
    folds++;
    showAll((folder) => !isUnder(folder) && isExpanded(folder));

    return;
  }

  const before = folds;
  await (rows && !listing ? loadAll(rows) : listAll());
  // What was folded while they were listed stays so, and a folder that was not listed stays closed.
  showAll(
    (folder) => isExpanded(folder) || (folds === before && members.has(folder) && isUnder(folder)),
  );
}

/** forget drops a row and the rows under it from places and members, after the tree moved or removed them. */
function forget(row: string): void {
  for (const map of [places, members])
    for (const path of map.keys()) if (path.startsWith(row)) map.delete(path);
}

const pending = new Set<string>();
const refresh = useDebounceFn(() => {
  const rows = [...pending];
  pending.clear();
  rows.forEach((row) => void load(row));

  // git:changed comes only from git's own commands, so a changed file reads the marks again.
  void markGit();
}, 150);

/** Lists every listed folder again, and reads the git marks. */
async function reload(): Promise<void> {
  if (members.size > MANY_FOLDERS) {
    listing = undefined;
    await listAll();
    showAll(isExpanded);
  } else members.forEach((_rows, row) => pending.add(row));
  void refresh();
}

/** Queues the listed folders that hold a changed path to be listed again, and the git marks to be read. */
function changed(changes: FileChange[]): void {
  for (const row of members.keys()) {
    const dir = findPath(row);
    if (dir && changes.some(({ path }) => path.startsWith(dir))) pending.add(row);
  }

  void refresh();
}

/** markGit marks the rows git reports as changed and dims the ones it ignores, for each repository the roots are in. */
async function markGit(): Promise<void> {
  const tree = view.value;
  if (!tree) return;
  const marks: GitStatusEntry[] = [];
  const dimmed: string[] = [];
  const holdsNew = new Map<string, boolean>(); // whether all that changed in a folder is new
  for (const { root: dir } of git.repositories) {
    // git:changed has already marked the status stale, and loadQuery shares a fetch under way. A
    // repository may be gone from the disk since it was listed.
    const data = await loadQuery(gitStatusQuery(dir)).catch(() => null);
    for (const change of data?.changes ?? []) {
      const row = buildRow(change.place);
      if (!row) continue;
      const status = GIT_MARKS[change.status] ?? "modified";
      marks.push({ path: row, status });
      const isNew = status === "added" || status === "untracked";
      for (let folder = findParent(row); folder; folder = findParent(folder))
        holdsNew.set(folder, isNew && (holdsNew.get(folder) ?? true));
    }

    dimmed.push(...listSelectors(data?.ignored ?? []));
  }

  tree.setGitStatus(marks);
  paint(ignoredSheet, dimmed, DIMMED);
  const newFolders = [...holdsNew].flatMap(([row, isAllNew]) => (isAllNew ? [row] : []));
  paint(
    newFilesSheet,
    newFolders.map((row) => `${buildSelector(row, false)} > [data-item-section="git"]`),
    "color: var(--green-text)",
  );
}

/** Sets a sheet to give a style to the rows that the selectors match. No selectors clear the sheet. */
function paint(sheet: CSSStyleSheet, selectors: string[], style: string): void {
  sheet.replaceSync(selectors.length ? `${selectors.join(",")} { ${style}; }` : "");
}

/** buildSelector builds the CSS selector of a row, or of every row under it when it is a folder's. */
function buildSelector(row: string, isFolder: boolean): string {
  return `[data-item-path${isFolder ? "^" : ""}="${row.replaceAll('"', '\\"')}"]`;
}

/** Lists the CSS selectors of the rows that places have here. A folder stands for every row under it. */
function listSelectors(listed: Place[]): string[] {
  return listed.flatMap((place) => {
    const row = buildRow(place);

    return row ? [buildSelector(row + (place.isDir ? "/" : ""), place.isDir)] : [];
  });
}

/** Dims the files listed that Visual cannot draw, while the active tab shows Visual. */
function dimUndrawable(): void {
  const rows =
    editor.viewOf(editor.activeTab()) === "Visual"
      ? [...places].filter(([, place]) => !place.isDir && !place.drawable)
      : [];
  paint(
    undrawableSheet,
    rows.map(([row]) => buildSelector(row, false)),
    DIMMED,
  );
}

/**
 * buildRow returns the row of a place, with no trailing slash for a folder. A file of a root that lies inside a listed
 * root, as a DLC's folder lies inside the game's, has its row below that folder. It is "" if no listed root holds the
 * place.
 */
function buildRow(place: Place): string {
  let index = roots.findIndex((root) => root.path === place.root);
  if (index < 0) {
    index = roots.findIndex(
      (root) =>
        place.root.startsWith(root.path) && /^[\\/]/.test(place.root.slice(root.path.length)),
    );
  }

  const root = roots[index];
  if (!root) return "";
  const folders = place.root.slice(root.path.length).split(/[\\/]/);

  return `${labels.value[index]}/${[...folders, place.relativePath].filter(Boolean).join("/")}`;
}

/** Records the picked files with the editor store, and opens a file picked alone as a preview tab. */
function select(paths: readonly string[]): void {
  const files = paths.flatMap((path) => (path.endsWith("/") ? [] : (places.get(path) ?? [])));
  editor.selectFiles(files);
  const [place] = files;
  const isActive = place?.foldedPath === editor.activeFile()?.foldedPath;
  if (paths.length === 1 && place && !isActive) editor.show(place, undefined, "explorer");
}

/** Opens a file that is clicked while it is picked already, as after one of another tree. The tree tells only of a change. */
function reopen(event: MouseEvent): void {
  const picked = view.value?.getSelectedPaths() ?? [];
  if (picked.length === 1 && findRowElement(event)?.dataset.itemPath === picked[0]) select(picked);
}

/** Opens or folds the folder under a click with all in it, or opens the file to the side. */
function clickWithAlt(event: MouseEvent): void {
  const row = findRowElement(event)?.dataset.itemPath;
  const place = places.get(row ?? "");
  if (!event.altKey || !row || !place) return;
  event.preventDefault();
  event.stopPropagation();
  if (row.endsWith("/")) void turnAll(!isExpanded(row), [row]);
  else openToSide(place);
}

function openToSide(file: Place): void {
  editor.show(file);
  editor.split("row");
}

/** pin opens the selected file as a pinned tab instead of a preview. */
function pin(): void {
  const [only] = view.value?.getSelectedPaths() ?? [];
  const place = only && !only.endsWith("/") ? places.get(only) : undefined;
  if (place) editor.show(place, undefined, "navigate");
}

/** follow reveals the active file in the tree, when the explorer follows the active file. */
function follow(): void {
  if (settings.isOn("code.followFile")) void reveal();
}

/** reveal opens the folders down to the active file and selects it alone. A file with no row changes nothing. */
async function reveal(): Promise<void> {
  const place = editor.activeFile();
  const folders = place ? await loadFolders(place) : [];
  const tree = view.value;
  if (!place || !tree || !folders.length) return;
  folders.forEach((folder) => findHandle(folder)?.expand());
  const row = `${folders.at(-1)}${place.name}`;
  selectAlone(row);
  tree.scrollToPath(row, { focus: false, offset: "nearest" });
}

function selectAlone(row: string): void {
  // select adds to the selection, so the others go after it, and no other file is ever left alone and opened.
  view.value?.getItem(row)?.select();
  for (const selected of [...(view.value?.getSelectedPaths() ?? [])])
    if (selected !== row) view.value?.getItem(selected)?.deselect();
}

/**
 * loadFolders lists the folders from the root down to a file's folder and returns their rows, the root's first. It
 * returns none for a file under none of the roots or under a folder gone from disk.
 */
async function loadFolders(place: Place): Promise<string[]> {
  const row = buildRow(place);
  if (!row) return [];
  const parts = row.split("/").slice(0, -1);
  const folders = parts.map((_, index) => `${parts.slice(0, index + 1).join("/")}/`);
  for (const folder of folders) {
    // A folder has a path once its parent's listing has included it.
    if (!findPath(folder)) return [];
    if (!members.has(folder)) await load(folder);
  }

  return folders;
}

/** Shows only the rows whose path has the filter's text, in folders not yet opened too, or every row without one. */
async function filterRows(): Promise<void> {
  if (filtering.value) {
    isListing.value = true;
    await listAll().finally(() => (isListing.value = false));
    if (listRows().some((row) => !view.value?.getItem(row))) showAll(isExpanded);
  }

  // What was typed while the files were listed counts too.
  view.value?.setSearch(filter.value.trim() || null);
}

function describePicked(rows: string[]): string {
  return describeItems(rows.map((row) => ({ name: takeName(row), isDir: row.endsWith("/") })));
}

// The tree has moved the rows already, and those that Go refuses to move go back.
const { mutate: moveRows } = useMutation({
  mutation: async (rows: Renamed[]) => {
    const moves = rows.map(toMove);
    const moved = describePicked(rows.map(({ source }) => source));
    const making = await undo.move(`Moved ${moved}`, moves);
    rows.forEach(({ source, destination }, index) => {
      if (making?.moves.some((move) => move === moves[index])) forget(source);
      else view.value?.move(destination, source);
    });
  },
});

// The tree has moved the row already. A new row's name is part of the step that made it.
const { mutate: rename } = useMutation({
  mutation: async (row: Renamed) => {
    const { source, destination } = row;
    const move = toMove(row);
    try {
      await workspaceApi.CheckName(move.from, takeName(destination));
    } catch (error) {
      view.value?.move(destination, source);
      refuse(source, error);

      return;
    }

    const draft = drafts.get(source);
    if (draft) {
      await editor.rename(move.from, move.to);
      draft.made.to = move.to;
      void finish(source);
    } else if (!(await undo.move(`Renamed ${takeName(source)}`, [move]))) {
      view.value?.move(destination, source);

      return;
    }

    forget(source);
  },
  onError: (_error, { source, destination }) => view.value?.move(destination, source),
});

function toMove({ source, destination }: Renamed): Move {
  return {
    from: findPath(source),
    to: `${findPath(findParent(destination))}/${takeName(destination)}`,
  };
}

/** The text of the name box as it was last typed. */
let typed = "";
/** A name that was refused, for the box that opens again. */
let refused = "";

function findShadow(): ShadowRoot | null | undefined {
  return host.value?.querySelector("*")?.shadowRoot;
}

/** Opens the box for a row's name. A new row leaves the tree if its naming is cancelled. */
async function startNaming(row: string): Promise<void> {
  findHandle(findParent(row))?.expand();
  // The tree grows by the rows of an opened folder and draws them anew, which would close the box.
  await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
  view.value?.startRenaming(row, { removeIfCanceled: drafts.has(row) });
}

/** Says why a name is refused, and opens its box again with what was typed. */
function refuse(row: string, reason: unknown): void {
  warn(describeError(reason));
  refused = typed;
  void startNaming(row);
}

function warn(title: string): void {
  toast?.add({ title, color: "warning" });
}

/** Fills the name box as it opens, and picks the name without its ending. */
function fillNameBox(event: FocusEvent): void {
  const [box] = event.composedPath();
  if (!(box instanceof HTMLInputElement)) return;
  // The tree picks the whole text right after it gives the box the focus.
  queueMicrotask(() => {
    if (refused) {
      box.value = refused;
      box.dispatchEvent(new InputEvent("input", { bubbles: true }));
      refused = "";
    }

    typed = box.value;
    const isFolder = view.value?.getFocusedPath()?.endsWith("/");
    const ending = isFolder ? 0 : typed.lastIndexOf(".");
    box.setSelectionRange(0, ending > 0 ? ending : typed.length);
  });
}

function keepTyped(event: Event): void {
  const [box] = event.composedPath();
  if (box instanceof HTMLInputElement) typed = box.value;
}

/** Ends the naming of a new row, and opens a new file in a tab that stays. */
async function finish(row: string): Promise<void> {
  const draft = drafts.get(row);
  if (!draft) return;
  draft.stop();
  drafts.delete(row);
  const place = row.endsWith("/") ? undefined : await loadQuery(placeQuery(draft.made.to));
  if (place) editor.show(place, undefined, "navigate");
}

/** Ends the naming of a new row that keeps the name it got, once its box is gone. The tree does not tell of it. */
function finishUnchanged(): void {
  setTimeout(() => {
    if (findShadow()?.querySelector("input")) return;
    for (const row of drafts.keys())
      if (view.value?.getItem(row) && typed === takeName(row)) void finish(row);
  });
}

/** Handles a key pressed in the tree that the tree has not. */
function pressKey(event: KeyboardEvent): void {
  const key = event.key.toLowerCase();
  const isNaming = event.composedPath()[0] instanceof HTMLInputElement;
  const row = view.value?.getFocusedPath();
  const isLetter = /^[^\s]$/.test(key) && !event.ctrlKey && !event.altKey && !event.metaKey;
  const act = KEYS[event.ctrlKey ? `ctrl+${key}` : key];
  if (act) {
    // The app's shortcuts do not see that the name box has the focus, and in Visual they act on the file.
    event.stopPropagation();
    if (isNaming || !row) return;
    event.preventDefault();
    act(listActed(row), event);
  } else if (isLetter && !isNaming) jump(key);
}

const KEYS: Record<string, ((rows: string[], event: KeyboardEvent) => void) | undefined> = {
  "ctrl+c": (rows) => take(rows, false),
  "ctrl+x": (rows) => take(rows, true),
  "ctrl+v": ([row = ""]) => paste(row),
  "ctrl+y": () => void undo.go("redo"),
  "ctrl+z": (_rows, event) => void undo.go(event.shiftKey ? "redo" : "undo"),
  delete: (rows) => rows.every((row) => isWritable(row) && !isAdded(row)) && remove(rows),
  enter: () => openFocused(),
  escape: () => editor.copied.isCut && (editor.copied = { places: [], isCut: false }),
  f3: () => (filtering.value = true),
  pagedown: () => turnPage(1),
  pageup: () => turnPage(-1),
};

/** Opens the focused file in a tab that stays and takes the keyboard, or opens or folds the folder. */
function openFocused(): void {
  const row = view.value?.getFocusedPath() ?? "";
  findHandle(row)?.toggle();
  if (row.endsWith("/")) return;
  selectAlone(row);
  pin();
}

/** Moves the focus by as many rows as the tree shows. */
function turnPage(direction: 1 | -1): void {
  const tree = view.value;
  if (!tree) return;
  const shown = Math.floor((host.value?.clientHeight ?? 0) / tree.getItemHeight()) - 1;
  const index = clamp(tree.getFocusedIndex() + direction * shown, 0, tree.getVisibleCount() - 1);
  const [row] = tree.getVisibleRows(index, index);
  if (row) tree.scrollToPath(row.path, { focus: true, offset: "nearest" });
}

/** Folds the whole tree at Ctrl Left, which the tree itself would take for Left. */
function foldByKey(event: KeyboardEvent): void {
  const isNaming = event.composedPath()[0] instanceof HTMLInputElement;
  if (!event.ctrlKey || event.key !== "ArrowLeft" || isNaming) return;
  event.preventDefault();
  event.stopPropagation();
  void turnAll(false);
}

let letters = "";
const forgetLetters = useDebounceFn(() => (letters = ""), LETTERS_MS);

/** Goes to the next row whose name begins with the letters typed. */
function jump(letter: string): void {
  const tree = view.value;
  if (!tree) return;
  letters += letter;
  void forgetLetters();
  const rows = tree.getVisibleRows(0, tree.getVisibleCount() - 1);
  const start = tree.getFocusedIndex() + (letters.length > 1 ? 0 : 1);
  const next = [...rows.slice(start), ...rows.slice(0, start)].find(({ name }) =>
    name.toLowerCase().startsWith(letters),
  );
  if (next) tree.scrollToPath(next.path, { focus: true, offset: "nearest" });
}

function canTake(rows: string[], isCut: boolean): boolean {
  return rows.every((row) => places.has(row) && !isRoot(row) && (!isCut || isWritable(row)));
}

function take(rows: string[], isCut: boolean): void {
  if (!canTake(rows, isCut)) return;
  editor.copied = { places: listPlaces(rows), isCut };
  // Files that another program copied before leave the clipboard, and a paste takes the newer ones.
  void Clipboard.SetText(rows.map(findPath).join("\n"));
}

/** Finds the folder a paste on a row goes to. A copied folder pasted on itself lands beside itself. */
function findPasted(row: string, copied: Place[]): string {
  const isCopied = copied.some(({ path }) => path === findPath(row));

  return isCopied ? findParent(row) : findFolder(row);
}

const { mutate: paste } = useMutation({
  mutation: async (row: string) => {
    const outside = await loadPlaces((await workspaceApi.ListCopiedFiles()) ?? []);
    const isCut = editor.copied.isCut && !outside.length;
    const copied = outside.length ? outside : editor.copied.places;
    const folder = findPasted(row, copied);
    if (!copied.length || !isWritable(folder)) return;
    // Files from outside were copied later than what an explorer has.
    if (outside.length || isCut) editor.copied = { places: [], isCut: false };
    if (isCut) moveInto(copied, folder);
    else copyToFolder(copied, findPath(folder));
  },
});

/** Makes a file or folder in the picked row's folder, or in a root the user picks. */
function add(dir: boolean): void {
  const [picked] = view.value?.getSelectedPaths() ?? [];
  if (picked && isWritable(picked)) {
    create({ folder: findFolder(picked), dir });

    return;
  }

  const origins = roots
    .filter((_, index) => isWritable(`${labels.value[index]}/`))
    .map((root) => root.origin);
  const label = dir ? "New folder in" : "New file in";
  if (!origins.length) return;
  pickMod(dir ? "file.newFolder" : "file.new", label, origins, (origin) => {
    const folder = `${labels.value[roots.findIndex((root) => root.origin === origin)]}/`;
    create({ folder, dir });
  });
}

/** create makes a new file or folder in a folder row and asks for its name in the tree. */
const { mutate: create } = useMutation({
  mutation: async ({ folder, dir }: { folder: string; dir: boolean }) => {
    if (!members.has(folder)) await load(folder);
    const parent = findPath(folder);
    if (!dir) {
      const draft = await editorApi.DraftFile(parent);

      return { folder, step: await undo.edit("New file", () => Promise.resolve([draft])) };
    }

    let label = "new_folder";
    for (let count = 2; hasRow(`${folder}${label}`); count++) label = `new_folder_${count}`;

    return { folder, step: await undo.makeFolder(`${parent}/${label}`) };
  },
  onSuccess: ({ folder, step: making }, { dir }) => {
    const tree = view.value;
    const [made] = making?.moves ?? [];
    if (!tree || !making || !made) return;
    const row = `${folder}${made.to.split(/[\\/]/).at(-1)}${dir ? "/" : ""}`;
    tree.add(row);
    // A name left empty or cancelled takes the new row away, and the file with it.
    const stop = tree.onMutation("remove", (event) => {
      if (event.path !== row) return;
      stop();
      remove([row]);
    });
    drafts.set(row, { step: making, made, stop });
    void startNaming(row);
  },
});

/** Says what deleting rows does beyond the files, where some are a mod's own or the agent folder's. */
function describeConsequence(rows: string[]): string {
  const origins = listPlaces(rows.filter(isOwn)).map(({ origin }) => origin);
  const mods = origins.filter((origin) => origin !== ORIGIN_AGENT_FOLDER);
  const leaving = `${list(mods.map(workspace.originName))} also ${mods.length > 1 ? "leave" : "leaves"} this workspace.`;

  return [
    mods.length ? ` ${leaving}` : "",
    mods.length < origins.length
      ? " PMT makes the agent folder again when an agent next starts."
      : "",
  ].join("");
}

/** Names the deleting of a mod's own row, or the agent folder's, for the menu. */
function describeOwnDelete(row: string): string | undefined {
  if (!isOwn(row)) return undefined;
  const isAgentFolder = places.get(row)?.origin === ORIGIN_AGENT_FOLDER;

  return isAgentFolder ? "Delete the agent folder" : "Delete the mod's folder";
}

/**
 * Moves rows to PMT's trash once the user agrees. A new row that never got a name, which the tree
 * has taken away, takes back the step that made it.
 */
const { mutate: remove } = useMutation({
  mutation: async (rows: string[]) => {
    const [row = ""] = rows;
    const draft = view.value?.getItem(row) ? undefined : drafts.get(row);
    if (!draft)
      return trashFiles(rows.map(findPath), describeRows(rows), describeConsequence(rows));
    await undo.undo(draft.step);

    return [draft.made.to];
  },
  onSuccess: (paths, rows) => {
    const gone = rows.filter((row) => paths.includes(findPath(row)));
    // All at once, since a row still picked while the others go would be picked alone, and open.
    view.value?.batch(
      gone
        .filter((row) => view.value?.getItem(row))
        .map((path) => ({ type: "remove", path, recursive: true })),
    );
    for (const row of gone) {
      drafts.get(row)?.stop();
      drafts.delete(row);
      forget(row);
    }
  },
});

/** Names one row by its path, a few by their names and more by their count. */
function describeRows(rows: string[]): string {
  if (rows.length === 1) return findPath(rows[0]);

  return rows.length > MAX_NAMED ? describePicked(rows) : list(rows.map(takeName));
}

const { mutate: leaveWorkspace } = useMutation({
  mutation: ({ origin }: Place) =>
    workspace.isPlainFolder(origin)
      ? removeFolder(origin)
      : removeMod(workspace.activeId(), origin, workspace.originName(origin)),
});

/** What a command of the command table does in the context menu. */
interface Action {
  /** Whether it changes files, so that a read-only row has none. */
  writes?: true;
  /** Whether it works on several rows. */
  several?: true;
  kbds?: string[];
  shows?: (row: string, rows: string[]) => boolean;
  label?: (row: string) => string | undefined;
  run: (row: string, rows: string[]) => void;
}

const ACTIONS: Record<string, Action | undefined> = {
  "file.new": {
    writes: true,
    run: (row) => (deferred = () => create({ folder: findFolder(row), dir: false })),
  },
  "file.newFolder": {
    writes: true,
    run: (row) => (deferred = () => create({ folder: findFolder(row), dir: true })),
  },
  "file.rename": {
    writes: true,
    kbds: ["F2"],
    run: (row) => (deferred = () => void startNaming(row)),
  },
  "file.delete": {
    writes: true,
    several: true,
    kbds: ["delete"],
    shows: (_row, rows) => !rows.some(isAdded),
    label: describeOwnDelete,
    run: (_row, rows) => remove(rows),
  },
  "file.copyPath": { run: (row) => void Clipboard.SetText(findPath(row)) },
  "file.copyRelativePath": {
    shows: (row) => !isRoot(row),
    run: (row) => void Clipboard.SetText(places.get(row)?.relativePath ?? ""),
  },
  "file.reveal": { run: (row) => void app.ShowFolder(findPath(row)) },
  "file.copyToMod": {
    several: true,
    shows: (_row, rows) => canCopyToMod(listPlaces(rows)),
    run: (_row, rows) => copyToMod(listPlaces(rows)),
  },
  "image.saveDds": {
    writes: true,
    shows: (row) =>
      !isRoot(row) && (row.endsWith("/") ? holdsPictures(row) : canSaveAsDds(places.get(row))),
    label: (row) => (row.endsWith("/") ? "Save its pictures as DDS…" : undefined),
    run: onPlace((place) => void saveDds.open({ place })),
  },
  "folder.add": {
    shows: (row) => isRoot(row) && workspace.isPlainFolder(places.get(row)?.origin ?? ""),
    run: () => findCommand("folder.add")?.onSelect?.(new Event("select")),
  },
};

/**
 * holdsPictures reports whether a folder row directly holds a picture Save as DDS takes. A folder not yet listed holds
 * none, since the explorer does not know what is in it.
 */
function holdsPictures(row: string): boolean {
  return [...(members.get(row) ?? [])].some((child) => canSaveAsDds(places.get(child)));
}

/** onPlace returns a menu action that runs the given function on the clicked row's place. */
function onPlace(act: (place: Place) => void): (row: string) => void {
  return (row) => {
    const place = places.get(row);
    if (place) act(place);
  };
}

/** Builds the menu items of the commands that work on the rows an act on one is for. */
function buildCommands(row: string, rows: string[]): ContextMenuItem[] {
  return COMMANDS.flatMap(({ id, label, icon, kbds }) => {
    const action = ACTIONS[id];
    const isOffered =
      action &&
      (rows.length === 1 || action.several) &&
      (!action.writes || rows.every(isWritable)) &&
      (action.shows?.(row, rows) ?? true);
    if (!isOffered) return [];

    return [
      {
        label: action.label?.(row) ?? label,
        icon,
        kbds: action.kbds ?? kbds,
        disabled: id === "file.rename" && isOwn(row),
        onSelect: () => action.run(row, rows),
      },
    ];
  });
}

function buildClipboardItems(row: string, rows: string[]): ContextMenuItem[] {
  const canPaste =
    rows.length === 1 &&
    editor.copied.places.length > 0 &&
    isWritable(findPasted(row, editor.copied.places));

  return [
    {
      label: "Cut",
      icon: "i-lucide-scissors",
      kbds: ["meta", "X"],
      disabled: !canTake(rows, true),
      onSelect: () => take(rows, true),
    },
    {
      label: "Copy",
      icon: "i-lucide-files",
      kbds: ["meta", "C"],
      disabled: !canTake(rows, false),
      onSelect: () => take(rows, false),
    },
    {
      label: "Paste",
      icon: "i-lucide-clipboard-paste",
      kbds: ["meta", "V"],
      disabled: !canPaste,
      onSelect: () => paste(row),
    },
  ];
}

/** Builds the context menu of a row, or of all that are picked where it is one of them. */
function buildMenu(row: string): ContextMenuItem[][] {
  const rows = listActed(row);
  const commands = buildCommands(row, rows);
  const clipboard = buildClipboardItems(row, rows);
  const [left, right, ...more] = listPlaces(rows);
  const canCompare = left && right && !more.length && !left.isDir && !right.isDir;
  const compareSelected = canCompare
    ? [
        {
          label: "Compare the two selected",
          icon: findCommand("compare.selected")?.icon,
          onSelect: () => compare(left, right),
        },
      ]
    : [];
  if (rows.length > 1) return hideDisabled([clipboard, commands, compareSelected]);

  const place = places.get(row);
  const file = row.endsWith("/") ? undefined : place;
  const dir = findPath(row);
  const readme: ContextMenuItem[] = place?.readme
    ? [
        {
          label: "Open the game's readme/info",
          icon: "i-lucide-book-open",
          onSelect: () =>
            void loadQuery(placeQuery(place.readme)).then(
              (doc) => doc && editor.show(doc, undefined, "navigate"),
            ),
        },
      ]
    : [];
  const coat: ContextMenuItem[] =
    !file && place?.drawable && isWritable(row)
      ? [
          {
            label: "New coat of arms",
            icon: "i-lucide-shield-plus",
            onSelect: () => commandBus.emit("visual.newCoat"),
          },
        ]
      : [];
  const init: ContextMenuItem[] =
    git.isInstalled &&
    isRoot(row) &&
    git.bare.some((root) => root.origin === roots[rootIndex(row)]?.origin)
      ? [
          {
            label: "Initialize a git repository",
            icon: "i-lucide-git-branch-plus",
            onSelect: () => git.initialize(dir),
          },
        ]
      : [];
  const isAgentFolder = place?.origin === ORIGIN_AGENT_FOLDER;
  const rootItems: ContextMenuItem[] =
    isRoot(row) && place && place.origin !== VANILLA
      ? [
          {
            label: isAgentFolder ? "Agent folder settings" : "Mod settings",
            icon: "i-lucide-settings",
            disabled: isAdded(row),
            onSelect: () =>
              isAgentFolder
                ? commandBus.emit("settings.open", place.origin)
                : openPage("load-order", { mod: place.origin, settings: "1" }),
          },
          {
            label: "Remove from workspace",
            icon: "i-lucide-circle-minus",
            disabled: isAgentFolder,
            onSelect: () => leaveWorkspace(place),
          },
        ]
      : [];
  if (place?.missing) return hideDisabled([rootItems]);

  const moveItems: ContextMenuItem[] =
    file && isUnmounted(file)
      ? [
          {
            label: "Move to a mod",
            icon: "i-lucide-folder-input",
            children: workspace.listMoves(file.path),
          },
        ]
      : [];
  const comparisons = file
    ? [
        {
          label: "Select for compare",
          icon: "i-lucide-square-check",
          onSelect: () => (editor.compareFile = file),
        },
        {
          label: "Compare with selected",
          icon: "i-lucide-diff",
          disabled: !editor.compareFile || editor.compareFile.foldedPath === file.foldedPath,
          onSelect: () => editor.compareFile && compare(editor.compareFile, file),
        },
      ]
    : [];

  return hideDisabled([
    buildOpenItems(file, row, dir),
    readme,
    coat,
    init,
    moveItems,
    clipboard,
    commands,
    rootItems,
    comparisons,
  ]);
}

/** buildOpenItems builds the menu items that open a row elsewhere: beside the editor, in a window or in Visual. */
function buildOpenItems(file: Place | undefined, row: string, dir: string): ContextMenuItem[] {
  const terminal = {
    label: "Open in integrated terminal",
    icon: "i-lucide-square-terminal",
    onSelect: () =>
      windows.sendCommand("terminal.open", windows.findHolder("terminal"), {
        folder: findPath(findFolder(row)),
      } satisfies ShellStart),
  };
  if (file) {
    return [
      {
        label: "Open to the side",
        icon: "i-lucide-columns-2",
        onSelect: () => openToSide(file),
      },
      {
        label: "Open in a new window",
        icon: "i-lucide-app-window",
        onSelect: () => {
          editor.show(file);
          windows.popOut("editor", [tabId({ key: file.foldedPath })]);
        },
      },
      ...(file.drawable
        ? [
            {
              label: "Open as Visual",
              icon: "i-lucide-eye",
              onSelect: () => editor.showVisual(file),
            },
          ]
        : []),
      terminal,
    ];
  }

  const folderWindow = `files:${dir}`;

  return [
    windows.isPoppedOut(folderWindow)
      ? {
          label: "Close the folder's window",
          icon: "i-lucide-panel-top-close",
          onSelect: () => windows.closeOther(folderWindow),
        }
      : {
          label: "Show the folder in its own window",
          icon: "i-lucide-app-window",
          onSelect: () => windows.popOut(folderWindow),
        },
    {
      label: "Find in folder…",
      icon: "i-lucide-text-search",
      onSelect: () => (deferred = () => void findInFolder(row)),
    },
    terminal,
  ];
}

/** Shows the search for text, set to the files of a folder row alone. */
async function findInFolder(row: string): Promise<void> {
  const { origin, relativePath } = places.get(row) ?? {};
  const origins = (await loadQuery(rootsQuery))?.map((root) => root.origin) ?? [];
  // A name may have the characters that patterns are made of.
  const pattern = relativePath?.replace(/[\\*?[\]{},!#]/g, "\\$&");
  search.form.include = pattern ? `${pattern}/**` : "";
  search.form.leftOut = origins.filter((other) => other !== origin);
  windows.sendCommand("editor.findInFiles");
}

/** findRowElement finds the element of the row under a mouse event. It is undefined off a row. */
function findRowElement(event: MouseEvent): HTMLElement | undefined {
  return event
    .composedPath()
    .find(
      (node): node is HTMLElement =>
        node instanceof HTMLElement && node.dataset.itemPath !== undefined,
    );
}

/** pick finds the row under a right click and builds its menu. A click off every row opens no menu. */
function pick(event: MouseEvent): void {
  const element = findRowElement(event);
  menu.value = element?.dataset.itemPath ? buildMenu(element.dataset.itemPath) : [];
  if (element) return;
  event.preventDefault();
  event.stopPropagation();
}

/** resume runs the action the menu deferred, now that the menu has closed and released the keyboard. */
function resume(event: Event): void {
  if (!deferred) {
    keepMovedFocus(event);

    return;
  }

  event.preventDefault();
  deferred();
  deferred = undefined;
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div v-if="filtering" class="shrink-0 px-2 pt-1 pb-1.5" @keydown.esc="filtering = false">
      <UInput
        v-model="filter"
        placeholder="Filter files"
        icon="i-lucide-search"
        :loading="isListing"
        size="xs"
        autofocus
        class="w-full"
      />
    </div>
    <!-- The menu's trigger takes its child's ref, so the tree's element sits inside the wrapper div. -->
    <UContextMenu :items="menu" :content="MENU_CONTENT">
      <div class="flex min-h-0 flex-1 flex-col">
        <div
          ref="host"
          class="relative min-h-0 flex-1 *:absolute *:inset-0"
          :style="{
            '--trees-padding-inline-override': '0px',
            '--trees-item-margin-x-override': '0px',
            '--trees-border-radius-override': '0px',
            '--trees-scrollbar-thumb-override': 'var(--line-2)',
            '--trees-bg-override': 'var(--bg-2)',
            '--trees-fg-override': 'color-mix(in oklab, var(--fg-2), var(--fg-1) 35%)',
            '--trees-fg-muted-override': 'var(--fg-3)',
            '--trees-selected-bg-override': 'var(--bg-4)',
            '--trees-selected-fg-override': 'var(--fg-1)',
            '--trees-accent-override': 'var(--accent)',
            '--trees-border-color-override': 'var(--line-1)',
            '--trees-focus-ring-color-override': 'var(--accent)',
            '--trees-font-family-override': 'var(--font-sans)',
            '--trees-font-size-override': 'var(--code-ui-font)',
            '--trees-status-added-override': 'var(--green-text)',
            '--trees-status-untracked-override': 'var(--green-text)',
            '--trees-status-modified-override': 'var(--orange-text)',
            '--trees-status-deleted-override': 'var(--red-text)',
            '--trees-status-renamed-override': 'var(--blue-text)',
          }"
          data-file-drop-target
          @contextmenu.capture="pick"
          @click.capture="clickWithAlt"
          @keydown.capture="foldByKey"
          @keydown="pressKey"
          @keydown.enter.capture="finishUnchanged"
          @focusin="fillNameBox"
          @focusout="finishUnchanged"
          @input="keepTyped"
          @click="reopen"
          @dblclick="pin"
          @dragstart="startDrag"
          @dragend="endDrag"
          @dragover.capture="hoverDrop"
          @dragleave="leaveDrop"
          @drop.capture="drop"
        />
      </div>
    </UContextMenu>
    <UTooltip
      :open="!!dropTarget"
      :reference="pointer"
      :text="dropWords"
      :content="{ side: 'right', align: 'start', sideOffset: 14 }"
    />
  </div>
</template>
