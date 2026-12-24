import { defineMutation, defineQueryOptions } from "@pinia/colada";

import { Encoding } from "@internal/files";
import type { Playset } from "@internal/install";
import type { FileEdit } from "@internal/loadorder";
import type { Install, Mod, Workspace } from "@services/app";
import { Service } from "@services/workspace";
import type { AddedMod, DeleteOptions, FolderOptions } from "@services/workspace";

/** Tabs of an editor group of an app window that are to close, by their positions. */
interface ClosingTabs {
  appWindowName: string;
  editorGroupId: number;
  positions: number[];
}

/** A workspace to make: what the user says of it, its mods in load order and the playsets ticked. */
interface NewWorkspaceOptions {
  workspace: Workspace;
  mods: AddedMod[];
  playsets: Playset[];
}

export const WORKSPACE_QUERY_KEYS = {
  root: ["workspace"] as const,
  open: () => [...WORKSPACE_QUERY_KEYS.root, "open"] as const,
  workspaces: () => [...WORKSPACE_QUERY_KEYS.root, "workspaces"] as const,
  installs: () => [...WORKSPACE_QUERY_KEYS.root, "installs"] as const,
  games: () => [...WORKSPACE_QUERY_KEYS.root, "games"] as const,
  knownMods: (installId: string) =>
    [...WORKSPACE_QUERY_KEYS.root, "known-mods", installId] as const,
  playsets: (installId: string) => [...WORKSPACE_QUERY_KEYS.root, "playsets", installId] as const,
  newWorkspace: (asked: NewWorkspaceOptions) =>
    [...WORKSPACE_QUERY_KEYS.root, "new-workspace", JSON.stringify(asked)] as const,
  deletedPaths: (installId: string) =>
    [...WORKSPACE_QUERY_KEYS.root, "deleted-paths", installId] as const,
  roots: () => [...WORKSPACE_QUERY_KEYS.root, "roots"] as const,
  files: () => [...WORKSPACE_QUERY_KEYS.root, "files"] as const,
  folder: (folder: string, options: FolderOptions) =>
    [...WORKSPACE_QUERY_KEYS.files(), "folder", folder, { ...options }] as const,
  place: (path: string) => [...WORKSPACE_QUERY_KEYS.files(), "place", path] as const,
  diskText: (path: string) => [...WORKSPACE_QUERY_KEYS.files(), "disk-text", path] as const,
  unsavedTexts: () => [...WORKSPACE_QUERY_KEYS.files(), "unsaved-texts"] as const,
  lostTexts: (closing: ClosingTabs) =>
    [...WORKSPACE_QUERY_KEYS.unsavedTexts(), "lost", { ...closing }] as const,
};

/** The open workspace, and null where none is open. */
export const openWorkspaceQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.open(),
  query: () => Service.FindOpenWorkspace(),
});

/** Every workspace, with what is true of it on disk. */
export const workspacesQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.workspaces(),
  query: async () => (await Service.ListWorkspaces()) ?? [],
});

/** The installs the user added and those a store of this computer knows. */
export const installsQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.installs(),
  query: async () => (await Service.ListInstalls()) ?? [],
});

/** The games PMT supports, which no app event changes. */
export const gamesQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.games(),
  query: async () => ((await Service.ListGames()) ?? []).filter((game) => game !== null),
});

/** The mods of an install's game that this computer has, for a workspace to be given. */
export const knownModsQuery = defineQueryOptions((installId: string) => ({
  key: WORKSPACE_QUERY_KEYS.knownMods(installId),
  query: async () => (await Service.ListKnownMods(installId)) ?? [],
}));

/** The playsets the launcher keeps for an install's game, each mod by its folder. */
export const playsetsQuery = defineQueryOptions((installId: string) => ({
  key: WORKSPACE_QUERY_KEYS.playsets(installId),
  query: async () => (await Service.ListPlaysets(installId)) ?? [],
}));

/** What a workspace and its mods would be made as, or why they cannot be, with nothing made. */
export const newWorkspaceQuery = defineQueryOptions((asked: NewWorkspaceOptions) => ({
  key: WORKSPACE_QUERY_KEYS.newWorkspace(asked),
  query: async () => {
    const described = await Service.DescribeNewWorkspace(
      asked.workspace,
      asked.mods,
      asked.playsets,
    );

    return {
      ...described,
      mods: described.mods ?? [],
      newMods: described.newMods ?? [],
      leftOut: described.leftOut ?? [],
    };
  },
}));

/** The folders PMT deletes with an install, or with all of its own files where the id is "". */
export const deletedPathsQuery = defineQueryOptions((installId: string) => ({
  key: WORKSPACE_QUERY_KEYS.deletedPaths(installId),
  query: async () => (await Service.ListDeletedPaths(installId)) ?? [],
}));

/** The roots the game reads in the open workspace, in load order: its own, then each mod's. */
export const rootsQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.roots(),
  query: async () => (await Service.ListRoots()) ?? [],
});

/** The folder of the game's own files, which the explorer lists the game's files from. */
export const gameFolderQuery = defineQueryOptions({
  key: [...WORKSPACE_QUERY_KEYS.roots(), "game"] as const,
  query: () => Service.FindGameFolder(),
});

/** The places of what a folder holds, its folders first. */
export const folderQuery = defineQueryOptions(
  (asked: { folder: string; options: FolderOptions }) => ({
    key: WORKSPACE_QUERY_KEYS.folder(asked.folder, asked.options),
    query: async () => (await Service.ListFolder(asked.folder, asked.options)) ?? [],
  }),
);

/** The place of a file or a folder, with the other files at its relative path. */
export const placeQuery = defineQueryOptions((path: string) => ({
  key: WORKSPACE_QUERY_KEYS.place(path),
  query: () => Service.FindPlace(path),
}));

/** The path to offer for a new file in a folder of a mod, which nothing has. */
export const newFileQuery = defineQueryOptions((folder: string) => ({
  key: [...WORKSPACE_QUERY_KEYS.files(), "new-file", folder] as const,
  query: () => Service.DescribeNewFile(folder),
}));

/** The text of a file as the disk holds it. */
export const diskTextQuery = defineQueryOptions((path: string) => ({
  key: WORKSPACE_QUERY_KEYS.diskText(path),
  query: () => Service.ReadDiskText(path),
}));

/** The paths of the texts that closing the workspace would lose. */
export const unsavedTextsQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.unsavedTexts(),
  query: async () => (await Service.ListUnsavedTexts()) ?? [],
});

/**
 * The paths of the unsaved texts that closing tabs would leave in no tab. It is never taken as
 * fresh, since the tabs change with no event of this service.
 */
export const lostTextsQuery = defineQueryOptions((closing: ClosingTabs) => ({
  key: WORKSPACE_QUERY_KEYS.lostTexts(closing),
  query: async () =>
    (await Service.ListLostTexts(
      closing.appWindowName,
      closing.editorGroupId,
      closing.positions,
    )) ?? [],
  staleTime: 0,
}));

/**
 * Returns the address the service gives a file of an install or of a mod at: an image no larger
 * than a square of so many pixels a side needs.
 */
export function toFileAddress(path: string, fit: number) {
  return `/files?path=${encodeURIComponent(path)}&fit=${fit}`;
}

export const useOpenWorkspace = defineMutation({
  mutation: (id: string) => Service.OpenWorkspace(id),
});

/** Makes a workspace with its mods, those that are new too, or nothing. Gives the new id. */
export const useCreateWorkspace = defineMutation({
  mutation: (created: Omit<NewWorkspaceOptions, "playsets">) =>
    Service.CreateWorkspace(created.workspace, created.mods),
});

/** Saves a workspace's own record: its name, its install and its agent folder with its color. */
export const useSaveWorkspace = defineMutation({
  mutation: (saved: Workspace) => Service.SaveWorkspace(saved),
});

/** Puts a workspace's mods in the order given, and takes out those left out. Their folders stay. */
export const useSaveMods = defineMutation({
  mutation: (saved: { workspaceId: string; mods: Mod[] }) =>
    Service.SaveMods(saved.workspaceId, saved.mods),
});

/** Removes a workspace's record. Its mods' folders stay on disk. */
export const useDeleteWorkspace = defineMutation({
  mutation: (removed: { id: string; options: DeleteOptions }) =>
    Service.DeleteWorkspace(removed.id, removed.options),
});

/** Adds an install, where it has no id, or changes the one that has it. Gives its id. */
export const useSaveInstall = defineMutation({
  mutation: (saved: Install) => Service.SaveInstall(saved),
});

export const useDeleteInstall = defineMutation({
  mutation: (id: string) => Service.DeleteInstall(id),
});

/** Starts an install's game in debug mode. It settles once the game has closed. */
export const useLaunchGame = defineMutation({
  mutation: (installId: string) => Service.LaunchGame(installId),
});

/** Does what a file edit says, whole or not at all, and gives the file edit that undoes it. */
export const useApplyEdit = defineMutation({
  mutation: (edit: FileEdit) => Service.ApplyEdit(edit),
});

/**
 * Does a file edit of many files at once, as useApplyEdit does, and saves each open text it changed
 * that had nothing unsaved.
 */
export const useApplySavedEdit = defineMutation({
  mutation: (edit: FileEdit) => Service.ApplySavedEdit(edit),
});

/**
 * Writes texts to their files by their paths, whether or not a tab shows them, in the encoding
 * given or each in its own. One that cannot be saved stays unsaved, and so does one whose file
 * another program changed, whose path it gives, but for those to be written over. Every part
 * saves by the saveTexts of useUnsavedTexts, which asks the user about those.
 */
export const useSaveTexts = defineMutation({
  mutation: async (saved: { paths: string[]; encoding?: Encoding; overwritten?: string[] }) =>
    (await Service.SaveTexts(
      saved.paths,
      saved.encoding ?? Encoding.$zero,
      saved.overwritten ?? null,
    )) ?? [],
});

/** Gives an open text the content its file has on disk. */
export const useResetText = defineMutation({
  mutation: (path: string) => Service.ResetText(path),
});

/** Takes every install and workspace out of PMT, and deletes all it read and kept of them. */
export const useReset = defineMutation({
  mutation: () => Service.Reset(),
});
