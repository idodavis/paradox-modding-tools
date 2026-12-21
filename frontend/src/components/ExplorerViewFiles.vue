<script setup lang="ts">
import type { ContextMenuItem } from "@nuxt/ui";
import { useOverlay } from "@nuxt/ui/composables";
import { FileTree, preparePresortedFileTreeInput } from "@pierre/trees";
import type { FileTreeDensityKeyword, FileTreeRowDecoration } from "@pierre/trees";
import { useDebounceFn } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import { computed, onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from "vue";

import { useSettings } from "@/app/useSettings";
import { makeEditPart, makeSendEdit } from "@/lib/file";
import { formatCount } from "@/lib/format";
import { readKept, writeKept } from "@/lib/kept";
import { describeOrigin, ORIGIN_AGENT_FOLDER, ORIGIN_VANILLA } from "@/lib/origin";
import { joinPath, listNamesWithin, splitPath } from "@/lib/path";
import { readQuery } from "@/lib/query";
import { useToasts } from "@/lib/useToasts";
import { useShowInFileManager } from "@/queries/app";
import { folderQuery, newFileQuery, useApplyEdit, useSaveMods } from "@/queries/workspace";
import { WorkspaceFilesChanged } from "@events";
import type { Root } from "@internal/files";
import { EditWork } from "@internal/loadorder";
import type { FileEdit } from "@internal/loadorder";
import { SettingKey } from "@services/app";
import type { Mod, Place } from "@services/workspace";

import ConfirmDialog from "./ConfirmDialog.vue";

const {
  name,
  roots,
  isReadOnly,
  namesFolders = false,
  activePath,
  revealedPath,
  fileMenu,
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
  /** A file or a folder the tree is to show now, and "" for none. */
  revealedPath: string;
  /** Gives the page's own acts on the files of a menu, by their paths. */
  fileMenu: (paths: string[]) => ContextMenuItem[][];
}>();

const emit = defineEmits<{
  /** The user opened a file: for a look, or to keep its tab. */
  open: [path: string, isPreview: boolean];
  /** The user asked for a folder in an app window of its own. */
  openWindow: [folder: string];
}>();

const { openWorkspace, workspaceId, readSetting } = useSettings();
const { showToast, copyText } = useToasts();
const confirmDialog = useOverlay().create(ConfirmDialog);
const { mutateAsync: applyFileEdit } = useApplyEdit();
const { mutateAsync: saveMods } = useSaveMods();
const { mutate: showInFileManager } = useShowInFileManager();

// A row of the tree is a path with its root's label first and a slash after each folder. The tree
// reads a "/" as a folder, so a name writes it as a slash that only looks like one, and the
// second root of one name is numbered.
const rootRows = computed(() => {
  const counts = new Map<string, number>();

  return roots.map((root) => {
    const origin = openWorkspace.value ? describeOrigin(openWorkspace.value, root.origin) : null;
    const isNamedForFolder =
      namesFolders || [ORIGIN_VANILLA, ORIGIN_AGENT_FOLDER].includes(root.origin) || !origin?.name;
    const label = (isNamedForFolder ? splitPath(root.folder).name : origin.name).replaceAll(
      "/",
      "∕",
    );
    const count = (counts.get(label) ?? 0) + 1;

    counts.set(label, count);

    return `${count > 1 ? `${label} (${count})` : label}/`;
  });
});

// A root's row is bold with a bar in its origin color, and a dot folder with all it holds dimmed.
const rowStyles = computed(() =>
  [
    ...roots.map((root, position) => {
      const color = openWorkspace.value && describeOrigin(openWorkspace.value, root.origin).color;

      return `[data-item-path="${CSS.escape(rootRows.value[position] ?? "")}"] {
        font-weight: 600; border-radius: 0; box-shadow: inset 3px 0 0 ${color || "transparent"};
      }`;
    }),
    '[data-item-path*="/."] { color: var(--ui-text-dimmed); }',
  ].join("\n"),
);

const folderOptions = computed(() => {
  const shown = readSetting<string[]>(SettingKey.ExplorerShownSetting, ["binaries", "dotFolders"]);

  return {
    noDotFolders: !shown.includes("dotFolders"),
    noBinaryFiles: !shown.includes("binaries"),
  };
});

const host = useTemplateRef("host");
const tree = shallowRef<FileTree>();
/** What Go said of each row a folder listed, by the row. */
const places = new Map<string, Place>();
/** The folders that were open when the workspace was left, each opened again once it is listed. */
let reopenedRows = new Set<string>();
/** The row of a new file or folder while it is named, which the disk does not have yet. */
let namedRow: string | undefined;

function nameKept() {
  return `explorer.${name}.openFolders`;
}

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

/** Returns the path on disk of a row: the names below its root's row, in its root's folder. */
function findPath(treeRow: string) {
  const position = rootRows.value.findIndex((rootRow) => treeRow.startsWith(rootRow));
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
    rowStyles.value,
    folderOptions.value,
    readSetting<FileTreeDensityKeyword>(SettingKey.DensitySetting, "default"),
    readSetting(SettingKey.StickyFoldersSetting, true),
  ]),
);

function build() {
  // The open folders are read before the tree that keeps them goes.
  const kept = readKept<string[]>({ workspace: workspaceId.value }, nameKept(), []);

  tree.value?.getFileTreeContainer()?.remove();
  tree.value?.cleanUp();
  tree.value = undefined;
  places.clear();
  namedRow = undefined;
  if (host.value === null || roots.length === 0) {
    return;
  }

  reopenedRows = new Set(
    kept.filter((keptRow) => rootRows.value.some((rootRow) => keptRow.startsWith(rootRow))),
  );

  const built = new FileTree({
    // The roots stay in load order, and the tree sorts what each one holds.
    preparedInput: preparePresortedFileTreeInput(rootRows.value),
    unloadedDirectories: rootRows.value,
    initialExpansion: "closed",
    flattenEmptyDirectories: true,
    density: readSetting<FileTreeDensityKeyword>(SettingKey.DensitySetting, "default"),
    stickyFolders: readSetting(SettingKey.StickyFoldersSetting, true),
    unsafeCSS: rowStyles.value,
    renderRowDecoration: ({ item }) => describeRowMark(item.path),
    // The folders still to be opened again stay kept, so that a tree built again opens them too.
    // A tree that is gone keeps nothing.
    onExpandedChange: () => {
      if (tree.value === built) {
        writeKept({ workspace: workspaceId.value }, nameKept(), [
          ...new Set([...built.getExpandedPaths(), ...reopenedRows]),
        ]);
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
onBeforeUnmount(() => tree.value?.cleanUp());
watch(builtFrom, build);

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
// listed when it next opens. It waits while a new row is named, which no listing has.
const refresh = useDebounceFn(async () => {
  const shown = tree.value;
  const expanded = new Set(shown?.getExpandedPaths());
  const folderRows = [...rootRows.value, ...places.keys()]
    .filter((treeRow) => treeRow.endsWith("/"))
    .sort((one, other) => one.length - other.length);

  for (const treeRow of folderRows) {
    if (shown === undefined || tree.value !== shown || namedRow !== undefined) {
      return;
    }

    if (shown.getItem(treeRow) === null) {
      places.delete(treeRow);
    } else if (shown.getDirectoryLoadState(treeRow) !== "loaded") {
      continue;
    } else if (expanded.has(treeRow)) {
      shown.replaceChildren(treeRow, await listRows(treeRow));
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

/** Opens the folders down to a file or a folder of one of the roots, and selects its row. */
async function showPath(path: string) {
  const shown = tree.value;
  const position = roots.findIndex((root) => listNamesWithin(root.folder, path));
  const names = listNamesWithin(roots[position]?.folder ?? "", path);
  if (shown === undefined || names === undefined) {
    return;
  }

  let treeRow = rootRows.value[position] ?? "";
  for (const rowName of names) {
    if (!(await openRow(shown, treeRow))) {
      return;
    }

    treeRow = `${treeRow}${rowName}${shown.getItem(`${treeRow}${rowName}/`) === null ? "" : "/"}`;
  }

  shown.getSelectedPaths().forEach((selected) => shown.getItem(selected)?.deselect());
  shown.getItem(treeRow)?.select();
  shown.scrollToPath(treeRow, { offset: "nearest" });
}

function followActive(path: string) {
  const follows = readSetting<string[]>(SettingKey.FollowSetting, ["explorer"]).includes(
    "explorer",
  );

  return path !== "" && follows ? showPath(path) : undefined;
}

watch(() => activePath, followActive);
watch(
  () => revealedPath,
  (path) => path !== "" && void showPath(path),
);

// A file act is one file edit, and what undoes it is kept to step back and forward through.
const undos: FileEdit[] = [];
const redos: FileEdit[] = [];

/** Does a file edit and returns whether it was done: a refusal is said by the mutation. */
function applyEdit(edit: FileEdit) {
  return applyFileEdit(edit).then(
    (undo) => {
      undos.push(undo);
      redos.length = 0;

      return true;
    },
    () => false,
  );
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

/** Moves a file or a folder to where the tree shows its row already, and puts a refused row back. */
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

  const isMoved = await applyEdit({
    label: `Rename ${splitRow(treeRow).name}`,
    parts: [makeEditPart(EditWork.WorkMove, findPath(treeRow), findPath(newRow))],
  });
  if (!isMoved && isListed) {
    shown?.move(newRow, treeRow);
  } else if (!isMoved) {
    shown?.replaceChildren(parent, await listRows(parent));
  }
}

/** Moves or copies rows to the same relative path in a mod of the user's own, and says so. */
async function sendToMod(rows: string[], mod: Mod, work: EditWork) {
  const sent = rows.map((treeRow) => places.get(treeRow)).filter((place) => place !== undefined);

  if (await applyEdit(makeSendEdit(work, sent, mod))) {
    showToast({
      title: `${work === EditWork.WorkCopy ? "Copied" : "Moved"} to ${mod.name}`,
      offers: [{ label: "Undo", run: () => stepEdits(true) }],
    });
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
  const isCreated = await applyEdit({
    label: isFolder ? "New folder" : "New file",
    parts: [makeEditPart(isFolder ? EditWork.WorkCreateFolder : EditWork.WorkCreate, path)],
  });

  if (!isCreated) {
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

async function deleteRows(rows: string[]) {
  const names = rows.map((treeRow) => splitRow(treeRow).name);
  const isConfirmed = await confirmDialog.open({
    title: rows.length === 1 ? `Delete ${names.at(0)}?` : `Delete the ${rows.length} selected?`,
    description:
      rows.length === 1 ? "It goes to PMT's trash." : `${names.join(", ")} go to PMT's trash.`,
    confirmLabel: "Delete",
    isDestructive: true,
  });
  if (!isConfirmed) {
    return;
  }

  const label = rows.length === 1 ? `Delete ${names.at(0)}` : `Delete ${rows.length} selected`;
  const parts = rows.map((treeRow) => makeEditPart(EditWork.WorkDelete, findPath(treeRow)));
  if (await applyEdit({ label, parts })) {
    showToast({
      title:
        rows.length === 1
          ? `${names.at(0)} is in PMT's trash`
          : `${formatCount(rows.length, "file")} and folders are in PMT's trash`,
      offers: [{ label: "Undo", run: () => stepEdits(true) }],
    });
  }
}

/**
 * Takes a mod out of the workspace once the user said so, with its folder into PMT's trash where
 * that is asked. Undo puts the mod back first, since a folder of no mod may not be written.
 */
async function removeMod(mod: Mod, deletesFolder: boolean) {
  const mods = openWorkspace.value?.mods ?? [];
  const isConfirmed = await confirmDialog.open({
    title: deletesFolder
      ? `Delete ${mod.name}'s folder?`
      : `Remove ${mod.name} from the workspace?`,
    description: deletesFolder
      ? `${mod.folder} goes to PMT's trash, and the mod leaves the workspace.`
      : "Its folder stays on disk.",
    confirmLabel: deletesFolder ? "Delete" : "Remove",
    isDestructive: true,
  });
  const label = `Delete ${mod.name}'s folder`;
  const parts = [makeEditPart(EditWork.WorkDelete, mod.folder)];
  if (!isConfirmed || (deletesFolder && !(await applyEdit({ label, parts })))) {
    return;
  }

  await saveMods({ workspaceId: workspaceId.value, mods: mods.filter((other) => other !== mod) });
  showToast({
    title: deletesFolder ? `${mod.name}'s folder is in PMT's trash` : `${mod.name} is removed`,
    // nothing else in the open workspace puts a mod back
    stays: true,
    offers: [
      {
        label: "Undo",
        run: async () => {
          await saveMods({ workspaceId: workspaceId.value, mods });
          await (deletesFolder && stepEdits(true));
        },
      },
    ],
  });
}

// What a click, a key and a drag do with the row under them.
function findRow(domEvent: Event) {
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
  const treeRow = findRow(mouseEvent);
  const isSelecting = mouseEvent.ctrlKey || mouseEvent.shiftKey || mouseEvent.metaKey;
  if (treeRow !== undefined && !treeRow.endsWith("/") && !isSelecting) {
    emit("open", findPath(treeRow), isPreview);
  }
}

function pressKey(keyboardEvent: KeyboardEvent) {
  const key = keyboardEvent.key.toLowerCase();
  const focused = tree.value?.getFocusedPath();
  const rows = listSelectedRows(undefined).filter((treeRow) => !isRootRow(treeRow));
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
  } else if (key === "f2") {
    tree.value?.startRenaming();
  } else if (key === "delete" && rows.length > 0) {
    void deleteRows(rows);
  }
}

/** Gives what is dragged out of the tree its paths as text, as for an agent's prompt box. */
function tagDrag(dragEvent: DragEvent) {
  const paths = listSelectedRows(findRow(dragEvent)).map(findPath);

  dragEvent.dataTransfer?.setData("text/plain", paths.join("\n"));
}

// The menu is of the row under the pointer, or of every selected row where that is one of them.
// An act that types in the tree waits until the menu has closed and let go of the keyboard.
const menu = shallowRef<ContextMenuItem[][]>([]);
let afterMenu: (() => unknown) | undefined;

function pickMenu(mouseEvent: MouseEvent) {
  const treeRow = findRow(mouseEvent);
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
  // The user's own mods that do not hold every row already.
  const otherMods = (openWorkspace.value?.mods ?? []).filter(
    (mod) => !mod.isExternal && below.some((treeRow) => places.get(treeRow)?.origin !== mod.id),
  );
  // The mod whose folder a lone root's row is, which a folder in its own window is not.
  const root = isOne ? roots[rootRows.value.indexOf(first)] : undefined;
  const rootMod = openWorkspace.value?.mods?.find(
    (mod) => mod.id === root?.origin && listNamesWithin(mod.folder, root.folder)?.length === 0,
  );
  const [opening = [], ...comparing] = fileMenu(
    rows.filter((treeRow) => !treeRow.endsWith("/")).map(findPath),
  );

  function listMods(work: EditWork) {
    return otherMods.map((mod) => ({
      label: mod.name,
      onSelect: () => void sendToMod(below, mod, work),
    }));
  }

  // Each of the tree's own items stands after what these rows must be to have it.
  const ownWindow: (ContextMenuItem | false)[] = [
    isOne &&
      isFolder && {
        label: "Show the folder in its own window",
        icon: "i-lucide-app-window",
        onSelect: () => emit("openWindow", findPath(first)),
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
    otherMods.length > 0 && {
      label: "Copy into a mod",
      icon: "i-lucide-copy-plus",
      children: listMods(EditWork.WorkCopy),
    },
    !isReadOnly &&
      otherMods.length > 0 && {
        label: "Move into a mod",
        icon: "i-lucide-folder-input",
        children: listMods(EditWork.WorkMove),
      },
    !isReadOnly &&
      rootMod !== undefined && {
        label: "Delete the mod's folder",
        icon: "i-lucide-trash-2",
        color: "error",
        onSelect: () => void removeMod(rootMod, true),
      },
  ];
  const leaving: (ContextMenuItem | false)[] = [
    rootMod !== undefined && {
      label: "Remove from workspace",
      icon: "i-lucide-circle-minus",
      onSelect: () => void removeMod(rootMod, false),
    },
  ];

  return [opening, ownWindow, own, leaving, ...comparing]
    .map((items) => items.filter((item) => item !== false))
    .filter((items) => items.length > 0);
}

/** Folds every folder of the tree. */
function collapseAll() {
  reopenedRows.clear();
  tree.value?.setExpandedPaths([]);
  writeKept({ workspace: workspaceId.value }, nameKept(), []);
}

defineExpose({ collapseAll });
</script>

<template>
  <UContextMenu :content="{ onCloseAutoFocus: resumeAfterMenu }" :items="menu">
    <div
      ref="host"
      class="explorer-view-files h-full min-h-0"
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

<style scoped>
/* The tree is drawn in the app's own colors and in the panels' text size. */
.explorer-view-files {
  --trees-bg-override: var(--ui-bg-muted);
  --trees-fg-override: var(--ui-text-toned);
  --trees-fg-muted-override: var(--ui-text-dimmed);
  --trees-selected-bg-override: var(--ui-bg-accented);
  --trees-selected-fg-override: var(--ui-text-highlighted);
  --trees-accent-override: var(--ui-primary);
  --trees-border-color-override: var(--ui-border);
  --trees-focus-ring-color-override: var(--ui-primary);
  --trees-font-family-override: var(--font-sans);
  --trees-font-size-override: var(--panel-text-size);
}
</style>
