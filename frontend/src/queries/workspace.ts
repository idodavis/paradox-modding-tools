import { defineMutation, defineQueryOptions } from "@pinia/colada";

import type { Workspace } from "@services/app";
import { Service } from "@services/workspace";

export const WORKSPACE_QUERY_KEYS = {
  root: ["workspace"] as const,
  open: () => [...WORKSPACE_QUERY_KEYS.root, "open"] as const,
  workspaces: () => [...WORKSPACE_QUERY_KEYS.root, "workspaces"] as const,
  installs: () => [...WORKSPACE_QUERY_KEYS.root, "installs"] as const,
  games: () => [...WORKSPACE_QUERY_KEYS.root, "games"] as const,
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

export const useOpenWorkspace = defineMutation({
  mutation: (id: string) => Service.OpenWorkspace(id),
});

/** Saves a workspace's own record: its name, its install and its agent folder with its color. */
export const useSaveWorkspace = defineMutation({
  mutation: (saved: Workspace) => Service.SaveWorkspace(saved),
});

/** Removes a workspace's record. Its mods' folders stay on disk, and so does its agent folder. */
export const useDeleteWorkspace = defineMutation({
  mutation: (id: string) => Service.DeleteWorkspace(id, { withAgentFolder: false }),
});
