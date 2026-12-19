import { defineMutation, defineQueryOptions } from "@pinia/colada";

import type { NewModOptions } from "@internal/install";
import type { Install, Workspace } from "@services/app";
import { Service } from "@services/workspace";
import type { AddedMod } from "@services/workspace";

export const WORKSPACE_QUERY_KEYS = {
  root: ["workspace"] as const,
  open: () => [...WORKSPACE_QUERY_KEYS.root, "open"] as const,
  workspaces: () => [...WORKSPACE_QUERY_KEYS.root, "workspaces"] as const,
  installs: () => [...WORKSPACE_QUERY_KEYS.root, "installs"] as const,
  games: () => [...WORKSPACE_QUERY_KEYS.root, "games"] as const,
  knownMods: (installId: string, otherFolders: string[]) =>
    [...WORKSPACE_QUERY_KEYS.root, "known-mods", installId, otherFolders] as const,
  playsets: (installId: string) => [...WORKSPACE_QUERY_KEYS.root, "playsets", installId] as const,
  newMods: (installId: string, options: NewModOptions[]) =>
    [
      ...WORKSPACE_QUERY_KEYS.root,
      "new-mods",
      installId,
      options.map((asked) => ({ ...asked })),
    ] as const,
  deletedPaths: (installId: string) =>
    [...WORKSPACE_QUERY_KEYS.root, "deleted-paths", installId] as const,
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

/**
 * The mods of an install's game that this computer has, for a workspace to be given, with those of
 * the other folders the user picked.
 */
export const knownModsQuery = defineQueryOptions(
  (asked: { installId: string; otherFolders: string[] }) => ({
    key: WORKSPACE_QUERY_KEYS.knownMods(asked.installId, asked.otherFolders),
    query: async () => (await Service.ListKnownMods(asked.installId, asked.otherFolders)) ?? [],
  }),
);

/** The playsets the launcher keeps for an install's game, each mod by its folder. */
export const playsetsQuery = defineQueryOptions((installId: string) => ({
  key: WORKSPACE_QUERY_KEYS.playsets(installId),
  query: async () => (await Service.ListPlaysets(installId)) ?? [],
}));

/** What each new mod would be made of, in their order, or why it cannot be made. */
export const newModsQuery = defineQueryOptions(
  (asked: { installId: string; options: NewModOptions[] }) => ({
    key: WORKSPACE_QUERY_KEYS.newMods(asked.installId, asked.options),
    query: async () => (await Service.DescribeNewMods(asked.installId, asked.options)) ?? [],
  }),
);

/** The folders PMT deletes with an install, or with all of its own files where the id is "". */
export const deletedPathsQuery = defineQueryOptions((installId: string) => ({
  key: WORKSPACE_QUERY_KEYS.deletedPaths(installId),
  query: async () => (await Service.ListDeletedPaths(installId)) ?? [],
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
  mutation: (created: { workspace: Workspace; mods: AddedMod[] }) =>
    Service.CreateWorkspace(created.workspace, created.mods),
});

/** Saves a workspace's own record: its name, its install and its agent folder with its color. */
export const useSaveWorkspace = defineMutation({
  mutation: (saved: Workspace) => Service.SaveWorkspace(saved),
});

/** Removes a workspace's record. Its mods' folders stay on disk. */
export const useDeleteWorkspace = defineMutation({
  mutation: (removed: { id: string; withAgentFolder: boolean }) =>
    Service.DeleteWorkspace(removed.id, { withAgentFolder: removed.withAgentFolder }),
});

/**
 * Adds an install, where it has no id, or changes the one that has it. Gives its id. When it was
 * scanned is Go's own to keep, so the zero time is sent.
 */
export const useSaveInstall = defineMutation({
  mutation: ({ id, game, name, folder, version }: Omit<Install, "scannedAt">) =>
    Service.SaveInstall({ id, game, name, folder, version, scannedAt: "0001-01-01T00:00:00Z" }),
});

export const useDeleteInstall = defineMutation({
  mutation: (id: string) => Service.DeleteInstall(id),
});

/** Starts an install's game in debug mode. It settles once the game has closed. */
export const useLaunchGame = defineMutation({
  mutation: (installId: string) => Service.LaunchGame(installId),
});

/** Takes every install and workspace out of PMT, and deletes all it read and kept of them. */
export const useReset = defineMutation({
  mutation: () => Service.Reset(),
});
