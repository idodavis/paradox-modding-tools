import { defineQueryOptions, useMutation } from "@pinia/colada";

import { UNWATCHED_STALE_TIME } from "@/lib/query";
import type { NewMod } from "@services/workspace/models";
import * as workspace from "@services/workspace/service";

/** Names the mods to make for an install. */
interface NewModsId {
  installId: string;
  mods: NewMod[];
}

export const WORKSPACE_QUERY_KEYS = {
  root: ["workspace"] as const,
  games: () => [...WORKSPACE_QUERY_KEYS.root, "games"] as const,
  installs: () => [...WORKSPACE_QUERY_KEYS.root, "installs"] as const,
  installsOf: (gameId: string) => [...WORKSPACE_QUERY_KEYS.installs(), "game", gameId] as const,
  readyInstalls: () => [...WORKSPACE_QUERY_KEYS.installs(), "ready"] as const,
  languages: (installId: string) =>
    [...WORKSPACE_QUERY_KEYS.installs(), "languages", installId] as const,
  knownMods: (installId: string, dirs: string[]) =>
    [...WORKSPACE_QUERY_KEYS.installs(), "known-mods", installId, dirs] as const,
  detectedInstalls: (gameId: string) =>
    [...WORKSPACE_QUERY_KEYS.root, "detected-installs", gameId] as const,
  modFolders: ({ installId, mods }: NewModsId) =>
    [
      ...WORKSPACE_QUERY_KEYS.root,
      "mod-folders",
      installId,
      mods.map((mod) => ({ ...mod })),
    ] as const,
  workspaces: () => [...WORKSPACE_QUERY_KEYS.root, "workspaces"] as const,
  suggestedOrder: () => [...WORKSPACE_QUERY_KEYS.workspaces(), "suggested-order"] as const,
  state: () => [...WORKSPACE_QUERY_KEYS.root, "state"] as const,
  roots: () => [...WORKSPACE_QUERY_KEYS.root, "roots"] as const,
  folders: () => [...WORKSPACE_QUERY_KEYS.root, "folder"] as const,
  folder: (dir: string) => [...WORKSPACE_QUERY_KEYS.folders(), dir] as const,
  allFolders: (dirs: string[]) => [...WORKSPACE_QUERY_KEYS.folders(), "all", dirs] as const,
  files: () => [...WORKSPACE_QUERY_KEYS.root, "file"] as const,
  file: (path: string) => [...WORKSPACE_QUERY_KEYS.files(), path] as const,
  header: (path: string) => [...WORKSPACE_QUERY_KEYS.file(path), "header"] as const,
  places: () => [...WORKSPACE_QUERY_KEYS.root, "place"] as const,
  place: (path: string) => [...WORKSPACE_QUERY_KEYS.places(), path] as const,
  copies: () => [...WORKSPACE_QUERY_KEYS.root, "copies"] as const,
  copiesOf: (path: string) => [...WORKSPACE_QUERY_KEYS.copies(), path] as const,
  reviews: () => [...WORKSPACE_QUERY_KEYS.root, "reviews"] as const,
  reviewList: () => [...WORKSPACE_QUERY_KEYS.reviews(), "list"] as const,
  baseline: (path: string) => [...WORKSPACE_QUERY_KEYS.reviews(), "baseline", path] as const,
};

export const gamesQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.games(),
  query: async () => (await workspace.ListGames()) ?? [],
});

export const installsQuery = defineQueryOptions((gameId: string) => ({
  key: WORKSPACE_QUERY_KEYS.installsOf(gameId),
  query: async () => (await workspace.ListInstalls(gameId)) ?? [],
}));

export const readyInstallsQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.readyInstalls(),
  query: async () => (await workspace.ListReadyInstalls()) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
});

export const languagesQuery = defineQueryOptions((installId: string) => ({
  key: WORKSPACE_QUERY_KEYS.languages(installId),
  query: async () => (await workspace.ListLanguages(installId)) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
}));

/** Reads the mods and playsets on this computer, with the mods of the folders browsed to. */
export const knownModsQuery = defineQueryOptions(
  ({ installId, dirs }: { installId: string; dirs: string[] }) => ({
    key: WORKSPACE_QUERY_KEYS.knownMods(installId, dirs),
    query: () => workspace.ListKnownMods(installId, dirs),
    // The launcher may have saved its playsets by the next time, and Steam downloaded a mod.
    refetchOnMount: "always" as const,
  }),
);

export const detectedInstallsQuery = defineQueryOptions((gameId: string) => ({
  key: WORKSPACE_QUERY_KEYS.detectedInstalls(gameId),
  query: async () => (await workspace.DetectInstalls(gameId)) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
}));

/** Reads the folder that each new mod would get, or why it cannot be made. */
export const modFoldersQuery = defineQueryOptions((id: NewModsId) => ({
  key: WORKSPACE_QUERY_KEYS.modFolders(id),
  query: () => Promise.all(id.mods.map((mod) => workspace.ResolveModFolder(id.installId, mod))),
  staleTime: UNWATCHED_STALE_TIME,
}));

/** Returns a mutation that scans an install again. */
export function useRescan() {
  return useMutation({ mutation: (installId: string) => workspace.RescanInstall(installId) });
}

/** Lists every workspace. PMT watches the mod folders of the open one alone. */
export const workspacesQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.workspaces(),
  query: async () => (await workspace.ListWorkspaces()) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
});

/** Reads the order Auto-order gives the open workspace's mods, as their ids. */
export const suggestedOrderQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.suggestedOrder(),
  query: async () => (await workspace.SuggestOrder()) ?? [],
});

/** Reads the open workspace's state, which says whether its install and dumps are on disk. */
export const stateQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.state(),
  query: () => workspace.State(),
  staleTime: UNWATCHED_STALE_TIME,
});

export const rootsQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.roots(),
  query: async () => (await workspace.ListRoots()) ?? [],
});

/** Lists a folder, which may be the game's. */
export const folderQuery = defineQueryOptions((dir: string) => ({
  key: WORKSPACE_QUERY_KEYS.folder(dir),
  query: async () => (await workspace.ListFolder(dir)) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
}));

/** Lists folders, each with every folder under it, in one call. */
export const allFoldersQuery = defineQueryOptions((dirs: string[]) => ({
  key: WORKSPACE_QUERY_KEYS.allFolders(dirs),
  query: async () => (await workspace.ListAllFolders(dirs)) ?? [],
  // A list may hold the whole game, so none is kept once the tree has it.
  staleTime: 0,
  gcTime: 0,
}));

/** Reads a file, which may stand outside the workspace. */
export const fileQuery = defineQueryOptions((path: string) => ({
  key: WORKSPACE_QUERY_KEYS.file(path),
  query: () => workspace.Read(path),
  staleTime: UNWATCHED_STALE_TIME,
}));

export const headerQuery = defineQueryOptions((path: string) => ({
  key: WORKSPACE_QUERY_KEYS.header(path),
  query: () => workspace.ReadHeader(path),
  staleTime: UNWATCHED_STALE_TIME,
}));

/** Locates a file, which may stand outside the workspace. */
export const placeQuery = defineQueryOptions((path: string) => ({
  key: WORKSPACE_QUERY_KEYS.place(path),
  query: () => workspace.Locate(path),
  staleTime: UNWATCHED_STALE_TIME,
}));

export const copiesQuery = defineQueryOptions((path: string) => ({
  key: WORKSPACE_QUERY_KEYS.copiesOf(path),
  query: async () => (await workspace.ListCopies(path)) ?? [],
}));

export const reviewsQuery = defineQueryOptions({
  key: WORKSPACE_QUERY_KEYS.reviewList(),
  query: async () => (await workspace.ListReviews()) ?? [],
});

/** Reads a file's baseline: its text before the agents' edits that are not kept yet. */
export const baselineQuery = defineQueryOptions((path: string) => ({
  key: WORKSPACE_QUERY_KEYS.baseline(path),
  query: () => workspace.Baseline(path),
}));
