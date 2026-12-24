<script setup lang="ts">
import type { ContextMenuItem } from "@nuxt/ui";
import { FileTree } from "@pierre/trees";
import type { FileTreeRowDecoration } from "@pierre/trees";
import { useQuery } from "@pinia/colada";
import { useDebounceFn } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import { computed, onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from "vue";

import { useFrame } from "@/app/useFrame";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { askConfirm } from "@/lib/dialog";
import { makeEditPart, makeSendEdit } from "@/lib/file";
import { TREE_FILE_ICONS } from "@/lib/fileIcons";
import { formatList } from "@/lib/format";
import { ORIGIN_AGENT_FOLDER, ORIGIN_VANILLA } from "@/lib/origin";
import { findRootOf, joinPath, listNamesWithin, splitPath } from "@/lib/path";
import { readQuery } from "@/lib/query";
import { PATHS_DRAG_TYPE } from "@/lib/tabs";
import { useKept } from "@/lib/useKept";
import { useRowHeight } from "@/lib/useRowHeight";
import { useToasts } from "@/lib/useToasts";
import { useShowInFileManager } from "@/queries/app";
import { GIT_LETTERS, gitStatusQuery, useRunGitAct } from "@/queries/git";
import { docFileQuery } from "@/queries/wiki";
import {
  folderQuery,
  newFileQuery,
  placeQuery,
  useApplyEdit,
  useSaveMods,
} from "@/queries/workspace";
import { WorkspaceFilesChanged } from "@events";
import type { Root } from "@internal/files";
import { EditWork } from "@internal/loadorder";
import type { FileEdit } from "@internal/loadorder";
import { SettingKey } from "@services/app";
import { Act } from "@services/git";
import type { Mod, Place } from "@services/workspace";

const {
  name,
  roots,
  isReadOnly,
  namesFolders = false,
  activePath,
  fileMenu,
  found = undefined,
} = defineProps<{
  /** Names the tree for what it keeps of itself: its open folders. */
  name: string;
  /** The roots it lists, in load order, each a row that opens. */
  roots: Root[];
  isReadOnly: boolean;
  /** Whether a root's row is named for its folder, where it is else named for its origin. */
  namesFolders?: boolean;
  /** The file the user works in, which the tree selects by a setting. */
  activePath: string;
  /** Gives the page's own acts on the files of a menu, by their paths. */
  fileMenu: (paths: string[]) => ContextMenuItem[][];
  /**
   * The paths of the files the find box found, which the tree lists alone, their folders open.
   * Undefined while nothing is sought.
   */
  found?: string[];
}>();

const emit = defineEmits<{
  /** The user opened a file: for a look, or to keep its tab. */
  open: [path: string, isPreview: boolean];
  /** The user asked for a folder in an app window of its own. */
  openWindow: [folder: string];
  /** The user selected a row, for which the explorer's other trees let go of theirs. */
  pick: [];
}>();

const { readSetting } = useSettings();
const { openWorkspace, workspaceId, ownMods, describeOrigin } = useOpenedWorkspace();
const { pickFrom } = useFrame();
const { showToast, copyText } = useToasts();
const { mutateAsync: applyFileEdit } = useApplyEdit();
const { mutateAsync: saveMods } = useSaveMods();
const { mutate: showInFileManager } = useShowInFileManager();
const { mutate: runGitAct } = useRunGitAct();

// A row of the tree is a path with its root's label first and a slash after each folder. The tree
// reads a "/" as a folder, so a name writes it as a slash that only looks like one, and the
// second root of one name is numbered.
const rootRows = computed(() => {
  const counts = new Map<string, number>();

  return roots.map((root) => {
    const origin = describeOrigin(root.origin);
    const isNamedForFolder = namesFolders || root.origin === ORIGIN_AGENT_FOLDER || !origin.name;
    const label = (isNamedForFolder ? splitPath(root.folder).name : origin.name).replaceAll(
      "/",
      "∕",
    );
    const count = (counts.get(label) ?? 0) + 1;

    counts.set(label, count);

    return `${count > 1 ? `${label} (${count})` : label}/`;
  });
});

/** Returns the row of a path on disk, a folder's with a slash at its end, where a root holds it. */
function findTreeRow(path: string, isFolder: boolean) {
  const within = findRootOf(roots, path);
  if (within === undefined) {
    return undefined;
  }

  const end = isFolder && within.names.length > 0 ? "/" : "";

  return `${rootRows.value[within.position]}${within.names.join("/")}${end}`;
}

const foundRows = computed(() => found?.flatMap((path) => findTreeRow(path, false) ?? []));

// The app's styles cannot reach into the tree, so these stand in its own. It takes the height of
// its rows, which its section caps; a folder held over the rows has an edge; the input that names
// a row has the app's border, its text where the row's was; a folder that holds a change of git's
// is in git's color, which its dot alone does not tell; a dot folder is dimmed; the picked row has
// the outline trees.css gives it in high contrast.
const TREE_CSS = `
:host([data-file-tree-virtualized="true"]),
[data-file-tree-virtualized-wrapper="true"],
[data-file-tree-virtualized-root="true"] { height: auto; }
[data-file-tree-virtualized-scroll="true"] { flex: 1 1 auto; }
[data-file-tree-sticky-overlay-content="true"] { box-shadow: 0 1px 0 var(--ui-border-accented); }
[data-item-rename-input] {
  margin-inline-start: -7px;
  border: 1px solid var(--ui-border-accented);
  background: var(--trees-input-bg);
}
[data-item-rename-input]::selection { background: var(--line-2); color: var(--fg-1); }
[data-item-contains-git-change="true"] > [data-item-section="content"] {
  color: var(--trees-git-modified-color);
}
[data-item-path*="/."] { color: var(--ui-text-dimmed); }
[data-item-selected="true"] { outline: var(--picked-outline, none); outline-offset: -1px; }
`;

// A root's row is bold, with a bar in its origin color and its name in that color where the
// settings say so. The game's own files take their color always: no setting is of the game.
const treeCSS = computed(() =>
  [
    TREE_CSS,
    ...roots.map((root, position) => {
      const isGame = root.origin === ORIGIN_VANILLA;
      const { color } = describeOrigin(root.origin);
      const barColor = isGame || readSetting(SettingKey.ModColorsSetting) ? color : "transparent";
      const nameColor = isGame || readSetting(SettingKey.ModNamesSetting) ? color : "";

      return `[data-item-path="${CSS.escape(rootRows.value[position] ?? "")}"] {
        font-weight: 600; border-radius: 0; box-shadow: inset 3px 0 0 ${barColor};
        ${nameColor ? `color: ${nameColor};` : ""}
      }`;
    }),
  ].join("\n"),
);

const folderOptions = computed(() => {
  const shown = readSetting<string[]>(SettingKey.ExplorerShownSetting);

  return {
    noDotFolders: !shown.includes("dotFolders"),
    noBinaryFiles: !shown.includes("binaries"),
  };
});

const { rowHeight } = useRowHeight();
const host = useTemplateRef("host");
const tree = shallowRef<FileTree>();
/** What Go said of each row a folder listed, by the row. */
const places = new Map<string, Place>();
/** The folders that were open when the workspace was left, each opened again once it is listed. */
let reopenedRows = new Set<string>();
/** The row of a new file or folder while it is named, which the disk does not have yet. */
let namedRow: string | undefined;

const openFolders = useKept<string[]>(
  () => ({ workspace: workspaceId.value }),
  `explorer.${name}.openFolders`,
  [],
);

function isRootRow(treeRow: string) {
  return rootRows.value.includes(treeRow);
}

function splitRow(treeRow: string) {
  const end = treeRow.lastIndexOf("/", treeRow.length - 2);

  return {
    parent: treeRow.slice(0, end + 1),
    name: treeRow.slice(end + 1).replace(/\/$/, ""),
  };
}

function findRootPosition(treeRow: string) {
  return rootRows.value.findIndex((rootRow) => treeRow.startsWith(rootRow));
}

/** Returns the path on disk of a row: the names below its root's row, in its root's folder. */
function findPath(treeRow: string) {
  const position = findRootPosition(treeRow);
  const folder = roots[position]?.folder ?? "";
  const names = treeRow.slice(rootRows.value[position]?.length).replace(/\/$/, "");

  return names === "" ? folder : joinPath(folder, names);
}

async function listRows(treeRow: string) {
  const listed =
    (await readQuery(folderQuery({ folder: findPath(treeRow), options: folderOptions.value }))) ??
    [];
  const rows = listed.map((place) => {
    const listedRow = `${treeRow}${splitPath(place.path).name}${place.isFolder ? "/" : ""}`;

    places.set(listedRow, place);

    return listedRow;
  });

  return { paths: rows, unloadedDirectories: rows.filter((listedRow) => listedRow.endsWith("/")) };
}

function expandRow(treeRow: string) {
  const folder = tree.value?.getItem(treeRow);
  if (folder && "expand" in folder) {
    folder.expand();
  }
}

/**
 * Lists a folder's rows for the tree, and opens again those that were open when the workspace
 * was left, once the tree has them. A folder that holds one folder alone opens it too, as the
 * tree draws the two as one row.
 */
async function loadRows(treeRow: string) {
  const listing = await listRows(treeRow);
  const reopened = listing.paths.filter((listedRow) => reopenedRows.delete(listedRow));

  // A kept folder that its folder holds no longer is forgotten.
  for (const keptRow of reopenedRows) {
    const isListed = listing.paths.some((listedRow) => keptRow.startsWith(listedRow));
    if (keptRow.startsWith(treeRow) && !isListed) {
      reopenedRows.delete(keptRow);
    }
  }

  setTimeout(() => (listing.paths.length === 1 ? listing.paths : reopened).forEach(expandRow));

  return listing;
}

// The tree is built again when what it is built from changes, with nothing listed yet. That is
// told as text: a setting that changes makes each of these anew, most with what they held.
const builtFrom = computed(() =>
  JSON.stringify([
    rootRows.value,
    roots.map((root) => root.folder),
    isReadOnly,
    treeCSS.value,
    folderOptions.value,
    readSetting(SettingKey.StickyFoldersSetting),
    rowHeight.value,
    foundRows.value,
  ]),
);

function build() {
  // The open folders are read before the tree that keeps them goes.
  const kept = openFolders.value;

  tree.value?.getFileTreeContainer()?.remove();
  tree.value?.cleanUp();
  tree.value = undefined;
  places.clear();
  namedRow = undefined;
  if (host.value === null || roots.length === 0 || rowHeight.value === 0) {
    return;
  }

  const isFinding = foundRows.value !== undefined;
  reopenedRows = new Set(
    isFinding ? [] : kept.filter((keptRow) => findRootPosition(keptRow) !== -1),
  );

  const built = new FileTree({
    // The roots stay in load order, and the tree sorts what each one holds.
    paths: foundRows.value ?? rootRows.value,
    rootOrder: rootRows.value.map((rootRow) => rootRow.slice(0, -1)),
    unloadedDirectories: isFinding ? [] : rootRows.value,
    initialExpansion: isFinding ? "open" : "closed",
    flattenEmptyDirectories: true,
    itemHeight: rowHeight.value,
    stickyFolders: readSetting<boolean>(SettingKey.StickyFoldersSetting),
    unsafeCSS: treeCSS.value,
    icons: TREE_FILE_ICONS,
    renderRowDecoration: ({ item }) => describeRowMark(item.path),
    onSelectionChange: (selected) => selected.length > 0 && emit("pick"),
    // The folders still to be opened again stay kept, so that a tree built again opens them too.
    // A tree that is gone keeps nothing, nor does one of what was found.
    onExpandedChange: () => {
      if (tree.value === built && !isFinding) {
        openFolders.value = [...new Set([...built.getExpandedPaths(), ...reopenedRows])];
      }
    },
    renaming: !isReadOnly && {
      canRename: (renamed) => !isRootRow(`${renamed.path}/`),
      onRename: (renamed) => {
        const end = renamed.isFolder ? "/" : "";
        const treeRow = `${renamed.sourcePath}${end}`;
        const newRow = `${renamed.destinationPath}${end}`;

        if (treeRow === namedRow) {
          namedRow = undefined;
          void createRow(newRow);
        } else {
          void moveRow(treeRow, newRow);
        }
      },
    },
    dragAndDrop: !isReadOnly && {
      canDrag: (rows) => !rows.some(isRootRow),
      canDrop: (dragged) => dragged.target.kind === "directory",
      onDropComplete: (dragged) => {
        for (const treeRow of dragged.draggedPaths) {
          const end = treeRow.endsWith("/") ? "/" : "";

          void moveRow(treeRow, `${dragged.target.directoryPath}${splitRow(treeRow).name}${end}`);
        }
      },
    },
  });

  built.loadOnExpand(loadRows);
  built.render({ containerWrapper: host.value });
  tree.value = built;
  // A root that was open opens as a folder below it does.
  rootRows.value.filter((treeRow) => reopenedRows.delete(treeRow)).forEach(expandRow);
  void followActive(activePath);
}

onMounted(build);
onBeforeUnmount(() => {
  tree.value?.cleanUp();
  // What still waits for a listing then finds its tree gone.
  tree.value = undefined;
});
watch(builtFrom, build);

// What git says of the workspace's own files stands on their rows: a letter on a changed one,
// and an ignored one dimmed. The tree draws both from its own names for git's letters.
const { data: gitStatus } = useQuery(() => ({
  ...gitStatusQuery,
  enabled: !isReadOnly && workspaceId.value !== "",
}));

const gitEntries = computed(() =>
  (gitStatus.value?.repositories ?? []).flatMap((repository) =>
    [
      ...(repository.changedFiles ?? []).map((file) => ({
        path: file.path,
        status: GIT_LETTERS[file.worktreeStatus || file.indexStatus]?.treeStatus ?? "modified",
      })),
      ...(repository.ignoredPaths ?? []).map((path) => ({ path, status: "ignored" as const })),
    ].flatMap(({ path, status }) => {
      // Git gives a folder's path with a slash at its end.
      const treeRow = findTreeRow(path.replace(/\/$/, ""), path.endsWith("/"));

      return treeRow === undefined ? [] : [{ path: treeRow, status }];
    }),
  ),
);

watch([tree, gitEntries], ([shown, entries]) => shown?.setGitStatus(entries), { immediate: true });

/**
 * Returns the mark at the end of a row: quiet words on the agent folder, a lock on a root that is
 * read only, and "not in a mod" on a file the game would read if a mod held it.
 */
function describeRowMark(treeRow: string): FileTreeRowDecoration | null {
  const root = roots[rootRows.value.indexOf(treeRow)];
  if (root?.origin === ORIGIN_AGENT_FOLDER) {
    return { text: "agent folder", title: "Where this workspace's agents start" };
  }
  if (root !== undefined) {
    return isReadOnly ? { icon: "file-tree-icon-lock", title: "Read only" } : null;
  }

  const place = places.get(treeRow);

  return place?.origin === ORIGIN_AGENT_FOLDER && place.hiding != null
    ? {
        text: "not in a mod",
        parts: [{ text: "not in a mod", color: "var(--ui-warning)" }],
        title: "The game won't load this file here. Move it to the same path in a mod.",
      }
    : null;
}

// A change of the files on disk lists again every open folder, and leaves a closed one to be
// listed when it next opens. It waits while a new row is named, which no listing has. Go's own
// event is heard here, not a query it renews: the tree asks for each folder as it opens, and holds
// no query's answer.
const refresh = useDebounceFn(async () => {
  const shown = tree.value;
  const expanded = new Set(shown?.getExpandedPaths());
  const folderRows = [...rootRows.value, ...places.keys()]
    .filter((treeRow) => treeRow.endsWith("/"))
    .sort((one, other) => one.length - other.length);

  for (const treeRow of folderRows) {
    if (shown === undefined || tree.value !== shown || namedRow !== undefined || found) {
      return;
    }

    if (shown.getItem(treeRow) === null) {
      places.delete(treeRow);
    } else if (shown.getDirectoryLoadState(treeRow) !== "loaded") {
      continue;
    } else if (expanded.has(treeRow)) {
      const listing = await listRows(treeRow);
      if (tree.value !== shown) {
        return;
      }
      shown.replaceChildren(treeRow, listing);
    } else {
      // The tree takes a folder as not listed only once it holds nothing.
      shown.replaceChildren(treeRow, { paths: [] });
      shown.markDirectoryUnloaded(treeRow);
    }
  }
}, 300);

onBeforeUnmount(
  Events.On(WorkspaceFilesChanged, (appEvent) => appEvent.data.isOnDisk && void refresh()),
);

/** Opens a folder's row, listed first where it is not, and returns whether it is one. */
async function openRow(shown: FileTree, treeRow: string) {
  const folder = shown.getItem(treeRow);
  if (!folder || !("expand" in folder)) {
    return false;
  }

  if (shown.getDirectoryLoadState(treeRow) !== "loaded") {
    const listing = await loadRows(treeRow);
    if (tree.value !== shown) {
      return false;
    }

    // The whole listing takes the place of what the tree has of the folder, as it ends the
    // tree's own listing of it where that is on its way.
    shown.replaceChildren(treeRow, listing);
  }
  folder.expand();

  return true;
}

function clearSelection() {
  const shown = tree.value;

  shown?.getSelectedPaths().forEach((selected) => shown.getItem(selected)?.deselect());
}

/** Opens the folders down to a file or a folder of one of the roots, and selects its row. */
async function showPath(path: string) {
  const shown = tree.value;
  const within = findRootOf(roots, path);
  if (shown === undefined || within === undefined) {
    return;
  }

  let treeRow = rootRows.value[within.position] ?? "";
  for (const rowName of within.names) {
    if (!(await openRow(shown, treeRow))) {
      return;
    }

    treeRow = `${treeRow}${rowName}${shown.getItem(`${treeRow}${rowName}/`) === null ? "" : "/"}`;
  }

  clearSelection();
  shown.getItem(treeRow)?.select();
  shown.scrollToPath(treeRow, { offset: "nearest" });
}

// The active file is selected where a setting says so, and never among what the find box found.
function followActive(path: string) {
  const follows = readSetting<string[]>(SettingKey.FollowSetting).includes("explorer");

  return path !== "" && follows && !found ? showPath(path) : undefined;
}

watch(() => activePath, followActive);

// A file act is one file edit, and what undoes it is kept to step back and forward through.
const undos: FileEdit[] = [];
const redos: FileEdit[] = [];

/** Does a file edit and returns what undoes it, or undefined where the mutation said no. */
async function applyEdit(edit: FileEdit) {
  const undo = await applyFileEdit(edit).catch(() => undefined);
  if (undo !== undefined) {
    undos.push(undo);
    redos.length = 0;
  }

  return undo;
}

/** Takes back the last file act, or does again the one taken back last. */
async function stepEdits(isUndo: boolean) {
  const [from, to] = isUndo ? [undos, redos] : [redos, undos];
  const edit = from.pop();
  if (edit !== undefined) {
    await applyFileEdit(edit).then(
      (opposite) => to.push(opposite),
      () => from.push(edit),
    );
  }
}

/** Takes back one file act, as its toast's Undo asks, where no step back has taken it already. */
async function undoEdit(undo: FileEdit) {
  const at = undos.indexOf(undo);
  if (at !== -1) {
    undos.splice(at, 1);
    await applyFileEdit(undo).catch(() => undefined);
  }
}

function showUndoToast(title: string, undo: FileEdit) {
  showToast({ title, actions: [{ label: "Undo", onClick: () => void undoEdit(undo) }] });
}

/** Moves a file or a folder to where the tree shows its row already; a refused row goes back. */
async function moveRow(treeRow: string, newRow: string) {
  const shown = tree.value;
  const isFolder = newRow.endsWith("/");
  const parent = splitRow(treeRow).parent;
  const isListed = shown?.getDirectoryLoadState(splitRow(newRow).parent) === "loaded";

  places.delete(treeRow);
  if (!isListed) {
    // A folder that is not listed yet lists the row when it opens, and takes none it has already.
    shown?.remove(newRow, { recursive: isFolder });
  }

  const undo = await applyEdit({
    label: `Rename ${splitRow(treeRow).name}`,
    parts: [makeEditPart(EditWork.WorkMove, findPath(treeRow), findPath(newRow))],
  });
  if (undo === undefined && isListed) {
    shown?.move(newRow, treeRow);
  } else if (undo === undefined) {
    shown?.replaceChildren(parent, await listRows(parent));
  }
}

/**
 * Moves or copies rows to the same relative path in the mod of the user's own that they pick, and
 * says so. A row the find box found was listed by no folder, so Go is asked what it is.
 */
function sendToMod(rows: string[], work: EditWork) {
  const isCopy = work === EditWork.WorkCopy;

  async function send(mod: Mod) {
    const sent = await Promise.all(
      rows.map(
        async (treeRow) => places.get(treeRow) ?? (await readQuery(placeQuery(findPath(treeRow)))),
      ),
    );
    const undo = await applyEdit(
      makeSendEdit(
        work,
        sent.filter((place) => place !== undefined),
        mod,
      ),
    );
    if (undo !== undefined) {
      showUndoToast(`${isCopy ? "Copied" : "Moved"} to ${mod.name}`, undo);
    }
  }

  pickFrom({
    id: "mods",
    label: `Select the mod to ${isCopy ? "copy" : "move"} into`,
    noun: "mod",
    items: () =>
      ownMods.value.map((mod) => ({ id: mod.id, label: mod.name, run: () => send(mod) })),
  });
}

/** Opens the game's own notes on the folder of a file, which Go finds by the file's path. */
async function openDocFile(path: string) {
  const docFile = await readQuery(docFileQuery(path));
  if (docFile) {
    emit("open", docFile, false);
  } else {
    showToast({ title: "The game has no readme or info for this folder" });
  }
}

/**
 * Adds the row of a new file or folder under a name that no row beside it has, and has the user
 * name it. It is made on disk under the name it is given; a name left empty, or Escape, takes the
 * row out again.
 */
async function nameNewRow(folderRow: string, isFolder: boolean) {
  const shown = tree.value;
  if (shown === undefined || !(await openRow(shown, folderRow))) {
    return;
  }

  let offered = isFolder
    ? "New folder"
    : splitPath((await readQuery(newFileQuery(findPath(folderRow)))) ?? "").name;
  for (let count = 2; isFolder && shown.getItem(`${folderRow}${offered}/`) !== null; count++) {
    offered = `New folder ${count}`;
  }
  if (offered === "") {
    return;
  }

  namedRow = `${folderRow}${offered}${isFolder ? "/" : ""}`;
  shown.add(namedRow);
  shown.startRenaming(namedRow, { removeIfCanceled: true });
}

/** Makes on disk what a named row is, opens a file, and takes a refused row out of the tree. */
async function createRow(treeRow: string) {
  const isFolder = treeRow.endsWith("/");
  const path = findPath(treeRow);
  const undo = await applyEdit({
    label: isFolder ? "New folder" : "New file",
    parts: [makeEditPart(isFolder ? EditWork.WorkCreateFolder : EditWork.WorkCreate, path)],
  });

  if (undo === undefined) {
    tree.value?.remove(treeRow, { recursive: isFolder });
  } else if (!isFolder) {
    emit("open", path, false);
  }
}

/**
 * Ends the naming of a new row once the name's input is left: by the focus going, or by Enter or
 * Escape, which the tree keeps to itself, so that they are heard on their way down. The tree says
 * only of a changed name that it was given, so a row still under its offered name is made here.
 */
function endNaming(domEvent: Event) {
  const isLeft = !(domEvent instanceof KeyboardEvent) || ["Enter", "Escape"].includes(domEvent.key);
  if (!isLeft || !(domEvent.composedPath().at(0) instanceof HTMLInputElement)) {
    return;
  }

  // The tree ends the rename itself first.
  setTimeout(() => {
    const treeRow = namedRow;
    if (treeRow === undefined) {
      return;
    }

    namedRow = undefined;
    if (tree.value?.getItem(treeRow)) {
      void createRow(treeRow);
    }
    void refresh();
  });
}

// A row is named in the confirm and the toast by its path within its root, which tells apart two
// files of one name.
async function deleteRows(rows: string[]) {
  const named = formatList(
    rows.map((treeRow) => findRootOf(roots, findPath(treeRow))?.names.join("/") ?? ""),
  );
  const isOne = rows.length === 1;
  const isConfirmed = await askConfirm({
    title: "Delete?",
    description: `${named} ${isOne ? "goes" : "go"} to PMT's trash.`,
    confirmLabel: "Delete",
    isDestructive: true,
  });
  if (!isConfirmed) {
    return;
  }

  const label = isOne ? `Delete ${named}` : `Delete ${rows.length} selected`;
  const parts = rows.map((treeRow) => makeEditPart(EditWork.WorkDelete, findPath(treeRow)));
  const undo = await applyEdit({ label, parts });
  if (undo !== undefined) {
    showUndoToast(`${named} ${isOne ? "is" : "are"} in PMT's trash`, undo);
  }
}

/**
 * Takes a mod out of the workspace once the user said so, with its folder into PMT's trash where
 * that is asked. Undo puts the mod back first, since a folder of no mod may not be written.
 */
async function removeMod(mod: Mod, deletesFolder: boolean) {
  const mods = openWorkspace.value?.mods ?? [];
  const deletedPaths = [mod.folder, mod.launcherDescriptorPath].filter(Boolean);
  const isConfirmed = await askConfirm({
    title: deletesFolder
      ? `Delete ${mod.name}'s folder?`
      : `Remove ${mod.name} from the workspace?`,
    description: deletesFolder
      ? `${mod.folder} ${mod.launcherDescriptorPath ? "and its .mod file go" : "goes"} to PMT's ` +
        "trash, and the mod leaves the workspace."
      : "Its folder stays on disk.",
    confirmLabel: deletesFolder ? "Delete" : "Remove",
    isDestructive: true,
  });
  if (!isConfirmed) {
    return;
  }

  const undo = deletesFolder
    ? await applyEdit({
        label: `Delete ${mod.name}'s folder`,
        parts: deletedPaths.map((path) => makeEditPart(EditWork.WorkDelete, path)),
      })
    : undefined;
  if (deletesFolder && undo === undefined) {
    return;
  }

  await saveMods({
    workspaceId: workspaceId.value,
    mods: mods.filter((other) => other.id !== mod.id),
  });
  showToast({
    title: deletesFolder ? `${mod.name}'s folder is in PMT's trash` : `${mod.name} is removed`,
    // nothing else in the open workspace puts a mod back
    duration: 0,
    actions: [
      {
        label: "Undo",
        onClick: () =>
          void saveMods({ workspaceId: workspaceId.value, mods }).then(
            () => undo && undoEdit(undo),
          ),
      },
    ],
  });
}

// What a click, a key and a drag do with the row under them.
function findEventRow(domEvent: Event) {
  return domEvent
    .composedPath()
    .find(
      (node): node is HTMLElement =>
        node instanceof HTMLElement && node.dataset.itemPath !== undefined,
    )?.dataset.itemPath;
}

function listSelectedRows(treeRow: string | undefined) {
  const selected = tree.value?.getSelectedPaths() ?? [];

  return treeRow === undefined || selected.includes(treeRow) ? [...selected] : [treeRow];
}

function openClicked(mouseEvent: MouseEvent, isPreview: boolean) {
  const treeRow = findEventRow(mouseEvent);
  const isSelecting = mouseEvent.ctrlKey || mouseEvent.shiftKey || mouseEvent.metaKey;
  if (treeRow !== undefined && !treeRow.endsWith("/") && !isSelecting) {
    emit("open", findPath(treeRow), isPreview);
  }
}

function pressKey(keyboardEvent: KeyboardEvent) {
  const key = keyboardEvent.key.toLowerCase();
  const focused = tree.value?.getFocusedPath() ?? undefined;
  const rows = listSelectedRows(focused).filter((treeRow) => !isRootRow(treeRow));
  if (keyboardEvent.composedPath().some((node) => node instanceof HTMLInputElement)) {
    return;
  }

  if (key === "enter" && focused && !focused.endsWith("/")) {
    emit("open", findPath(focused), false);
  } else if (isReadOnly) {
    return;
  } else if (keyboardEvent.ctrlKey && (key === "z" || key === "y")) {
    keyboardEvent.preventDefault();
    void stepEdits(key === "z" && !keyboardEvent.shiftKey);
  } else if (key === "f2" && focused && !isRootRow(focused)) {
    tree.value?.startRenaming(focused);
  } else if (key === "delete" && rows.length > 0) {
    void deleteRows(rows);
  }
}

/**
 * Gives what is dragged out of the tree its paths as text, as for an agent's prompt box, and those
 * of its files for an editor group to open.
 */
function tagDrag(dragEvent: DragEvent) {
  const rows = listSelectedRows(findEventRow(dragEvent));
  const filePaths = rows.filter((treeRow) => !treeRow.endsWith("/")).map(findPath);

  dragEvent.dataTransfer?.setData("text/plain", rows.map(findPath).join("\n"));
  if (filePaths.length > 0) {
    dragEvent.dataTransfer?.setData(PATHS_DRAG_TYPE, JSON.stringify(filePaths));
  }
}

// The menu is of the row under the pointer, or of every selected row where that is one of them.
// An act that types in the tree, or opens the palette, waits until the menu has closed and let go
// of the keyboard.
const menu = shallowRef<ContextMenuItem[][]>([]);
let afterMenu: (() => unknown) | undefined;

function pickMenu(mouseEvent: MouseEvent) {
  const treeRow = findEventRow(mouseEvent);
  if (treeRow === undefined) {
    mouseEvent.preventDefault();
    mouseEvent.stopPropagation();

    return;
  }

  menu.value = listMenu(listSelectedRows(treeRow));
}

function resumeAfterMenu(closeEvent: Event) {
  if (afterMenu !== undefined) {
    closeEvent.preventDefault();
    void afterMenu();
    afterMenu = undefined;
  }
}

function listMenu(rows: string[]): ContextMenuItem[][] {
  const first = rows.at(0) ?? "";
  const isOne = rows.length === 1;
  const isFolder = first.endsWith("/");
  const folderRow = isFolder ? first : splitRow(first).parent;
  const below = rows.filter((treeRow) => !isRootRow(treeRow));
  // The rows of the user's own mods are not copied or moved into a mod: they are in theirs.
  const isOutsideMods = rows.every((treeRow) => {
    const origin = roots[findRootPosition(treeRow)]?.origin;

    return !ownMods.value.some((mod) => mod.id === origin);
  });
  const canSend = ownMods.value.length > 0 && below.length > 0 && isOutsideMods;
  // The mod whose folder a lone root's row is, which a folder in its own window is not.
  const root = isOne ? roots[rootRows.value.indexOf(first)] : undefined;
  const rootMod = openWorkspace.value?.mods?.find(
    (mod) => mod.id === root?.origin && listNamesWithin(mod.folder, root.folder)?.length === 0,
  );
  const [opening = [], ...comparing] = fileMenu(
    rows.filter((treeRow) => !treeRow.endsWith("/")).map(findPath),
  );

  // Each of the tree's own items stands after what these rows must be to have it.
  const showing: (ContextMenuItem | false)[] = [
    isOne &&
      isFolder && {
        label: "Show the folder in its own window",
        icon: "i-lucide-app-window",
        onSelect: () => emit("openWindow", findPath(first)),
      },
    isOne &&
      !isFolder && {
        label: "Open the game's readme/info",
        icon: "i-lucide-book-open",
        onSelect: () => void openDocFile(findPath(first)),
      },
  ];
  const own: (ContextMenuItem | false)[] = [
    !isReadOnly && {
      label: "New file",
      icon: "i-lucide-file-plus",
      onSelect: () => void (afterMenu = () => nameNewRow(folderRow, false)),
    },
    !isReadOnly && {
      label: "New folder",
      icon: "i-lucide-folder-plus",
      onSelect: () => void (afterMenu = () => nameNewRow(folderRow, true)),
    },
    !isReadOnly &&
      rootMod !== undefined && {
        label: "Delete the mod's folder",
        icon: "i-lucide-trash-2",
        color: "error",
        onSelect: () => void removeMod(rootMod, true),
      },
    !isReadOnly &&
      isOne &&
      below.length === 1 && {
        label: "Rename",
        icon: "i-lucide-pencil",
        onSelect: () => void (afterMenu = () => tree.value?.startRenaming(first)),
      },
    !isReadOnly &&
      below.length > 0 && {
        label: "Delete",
        icon: "i-lucide-trash-2",
        color: "error",
        onSelect: () => void deleteRows(below),
      },
    {
      label: "Copy the path",
      icon: "i-lucide-copy",
      onSelect: () => void copyText("Path", rows.map(findPath).join("\n")),
    },
    isOne && {
      label: "Show in the file manager",
      icon: "i-lucide-folder-open",
      onSelect: () => showInFileManager(findPath(first)),
    },
    root !== undefined &&
      (gitStatus.value?.otherFolders ?? []).some(
        (folder) => listNamesWithin(folder, root.folder)?.length === 0,
      ) && {
        label: "Initialize a git repository",
        icon: "i-lucide-git-branch",
        onSelect: () =>
          runGitAct({
            act: Act.ActInit,
            folder: root.folder,
            paths: null,
            name: "",
            target: "",
            commitMessage: "",
            isConfirmed: false,
          }),
      },
    canSend && {
      label: "Copy into a mod…",
      icon: "i-lucide-copy-plus",
      onSelect: () => void (afterMenu = () => sendToMod(below, EditWork.WorkCopy)),
    },
    canSend &&
      !isReadOnly && {
        label: "Move into a mod…",
        icon: "i-lucide-folder-input",
        onSelect: () => void (afterMenu = () => sendToMod(below, EditWork.WorkMove)),
      },
  ];
  const leaving: (ContextMenuItem | false)[] = [
    rootMod !== undefined && {
      label: "Remove from workspace",
      icon: "i-lucide-circle-minus",
      onSelect: () => void removeMod(rootMod, false),
    },
  ];

  return [opening, showing, own, leaving, ...comparing]
    .map((items) => items.filter((item) => item !== false))
    .filter((items) => items.length > 0);
}

/** Folds every folder of the tree. */
function collapseAll() {
  reopenedRows.clear();
  tree.value?.setExpandedPaths([]);
  openFolders.value = [];
}

defineExpose({
  collapseAll,
  /** Selects a file or a folder of the tree's roots, its folders opened, and scrolls to it. */
  showPath,
  /** Lets go of the tree's selected rows, as another tree of the explorer has the user's. */
  clearSelection,
});
</script>

<template>
  <UContextMenu :content="{ onCloseAutoFocus: resumeAfterMenu }" :items="menu">
    <div
      ref="host"
      class="flex min-h-0 flex-col"
      @click="openClicked($event, true)"
      @contextmenu.capture="pickMenu"
      @dblclick="openClicked($event, false)"
      @dragstart="tagDrag"
      @focusout="endNaming"
      @keydown="pressKey"
      @keydown.capture="endNaming"
    />
  </UContextMenu>
</template>
