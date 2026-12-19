import { defineMutation, defineQueryOptions } from "@pinia/colada";

import { Service } from "@services/app";
import type { AppWindow } from "@services/app";

export const APP_QUERY_KEYS = {
  root: ["app"] as const,
  version: () => [...APP_QUERY_KEYS.root, "version"] as const,
  configError: () => [...APP_QUERY_KEYS.root, "config-error"] as const,
  crash: () => [...APP_QUERY_KEYS.root, "crash"] as const,
  settings: () => [...APP_QUERY_KEYS.root, "settings"] as const,
  settingsOf: (workspaceId: string) => [...APP_QUERY_KEYS.settings(), workspaceId] as const,
  jobs: () => [...APP_QUERY_KEYS.root, "jobs"] as const,
  appWindows: () => [...APP_QUERY_KEYS.root, "app-windows"] as const,
  releases: () => [...APP_QUERY_KEYS.root, "releases"] as const,
  update: () => [...APP_QUERY_KEYS.root, "update"] as const,
};

/** The release of PMT that runs, or "dev" for a dev build. */
export const versionQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.version(),
  query: () => Service.Version(),
});

/** Why config.json could not be read, and "" where it could. */
export const configErrorQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.configError(),
  query: () =>
    Service.VerifyConfig().then(
      () => "",
      (error: Error) => error.message,
    ),
});

/** Whether the run before this one never closed. */
export const crashQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.crash(),
  query: () => Service.HasCrashed(),
});

/** The catalog with its values for a workspace, or for the app alone where the id is "". */
export const settingsQuery = defineQueryOptions((workspaceId: string) => ({
  key: APP_QUERY_KEYS.settingsOf(workspaceId),
  query: async () => (await Service.ListSettings(workspaceId)) ?? [],
}));

/** The jobs that are running, the oldest first. */
export const jobsQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.jobs(),
  query: async () => (await Service.ListJobs()) ?? [],
});

/** The app windows that are open beside the main one. */
export const appWindowsQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.appWindows(),
  query: async () => (await Service.ListAppWindows()) ?? [],
});

/** The releases of PMT, the newest first. */
export const releasesQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.releases(),
  query: async () => (await Service.ListReleases()) ?? [],
});

/** The version of a release newer than the one that runs, and "" where there is none. */
export const updateQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.update(),
  query: () => Service.FindUpdate(),
});

/** What a search asks Go's match: the words typed, and each choice as the texts it is found by. */
interface MatchSearch {
  typed: string;
  choices: string[][];
  limit: number;
}

/** The choices a search fits, each by its position among the choices, the best fit first. */
export const matchesQuery = defineQueryOptions((search: MatchSearch) => ({
  key: [...APP_QUERY_KEYS.root, "matches", search.typed, search.limit, search.choices] as const,
  query: async () => (await Service.ListMatches(search.typed, search.choices, search.limit)) ?? [],
}));

/** A setting's new value, for a workspace or for the app where the id is "". */
interface SavedSetting {
  key: string;
  value: unknown;
  workspaceId: string;
}

export const useSaveSetting = defineMutation({
  mutation: (saved: SavedSetting) => Service.SaveSetting(saved.key, saved.value, saved.workspaceId),
});

/** Puts settings back by their keys: the app's to PMT's own, a workspace's to the app's. */
export const useResetSettings = defineMutation({
  mutation: (reset: { keys: string[]; workspaceId: string }) =>
    Service.ResetSettings(reset.keys, reset.workspaceId),
});

export const useStopJob = defineMutation({
  mutation: (id: string) => Service.StopJob(id),
});

export const useInstallRelease = defineMutation({
  mutation: (version: string) => Service.InstallRelease(version),
});

export const useOpenAppWindow = defineMutation({
  mutation: (appWindow: AppWindow) => Service.OpenAppWindow(appWindow),
});

export const useShowAppWindow = defineMutation({
  mutation: (name: string) => Service.ShowAppWindow(name),
});

export const useCloseAppWindow = defineMutation({
  mutation: (name: string) => Service.CloseAppWindow(name),
});
