import { defineMutation, defineQueryOptions } from "@pinia/colada";

import { APP_WINDOW_NAME, findEditorsWindow } from "@/app/windows";
import { Service } from "@services/app";
import type {
  AppWindow,
  OpenTabOptions,
  SettingKey,
  SplitSide,
  Tab,
  TabMove,
  TabView,
} from "@services/app";

/** What a search asks Go's match: the words typed, and each choice as the texts it is found by. */
interface MatchSearch {
  typed: string;
  choices: string[][];
  limit: number;
}

export const APP_QUERY_KEYS = {
  root: ["app"] as const,
  version: () => [...APP_QUERY_KEYS.root, "version"] as const,
  configError: () => [...APP_QUERY_KEYS.root, "config-error"] as const,
  crash: () => [...APP_QUERY_KEYS.root, "crash"] as const,
  settings: () => [...APP_QUERY_KEYS.root, "settings"] as const,
  settingsOf: (workspaceId: string) => [...APP_QUERY_KEYS.settings(), workspaceId] as const,
  jobs: () => [...APP_QUERY_KEYS.root, "jobs"] as const,
  appWindows: () => [...APP_QUERY_KEYS.root, "app-windows"] as const,
  layouts: () => [...APP_QUERY_KEYS.root, "layouts"] as const,
  layout: (appWindowName: string) => [...APP_QUERY_KEYS.layouts(), appWindowName] as const,
  releases: () => [...APP_QUERY_KEYS.root, "releases"] as const,
  update: () => [...APP_QUERY_KEYS.root, "update"] as const,
  matches: (search: MatchSearch) => [...APP_QUERY_KEYS.root, "matches", search] as const,
};

/** The release of PMT that runs, or "dev" for a dev build. */
export const versionQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.version(),
  query: () => Service.Version(),
});

/** Fails with why config.json could not be read, where it could not. */
export const configErrorQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.configError(),
  query: () => Service.VerifyConfig(),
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

/**
 * The app windows that are open beside the main one. Their tabs change at any act, so an answer is
 * never taken as fresh: what reads it outside a component asks Go.
 */
export const appWindowsQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.appWindows(),
  query: async () => (await Service.ListAppWindows()) ?? [],
  staleTime: 0,
});

/**
 * An app window by its name, the main one too, with its editor groups and their tabs. It is
 * never taken as fresh, as the app windows' list is not.
 */
export const layoutQuery = defineQueryOptions((appWindowName: string) => ({
  key: APP_QUERY_KEYS.layout(appWindowName),
  query: () => Service.LookupAppWindow(appWindowName),
  staleTime: 0,
}));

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

/** The choices a search fits, each by its position among the choices, the best fit first. */
export const matchesQuery = defineQueryOptions((search: MatchSearch) => ({
  key: APP_QUERY_KEYS.matches(search),
  query: async () => (await Service.ListMatches(search.typed, search.choices, search.limit)) ?? [],
}));

/** A setting's new value, for a workspace or for the app where the id is "". */
interface SavedSetting {
  key: SettingKey;
  value: unknown;
  workspaceId: string;
}

export const useSaveSetting = defineMutation({
  mutation: (saved: SavedSetting) => Service.SaveSetting(saved.key, saved.value, saved.workspaceId),
});

/** Puts settings back by their keys: the app's to PMT's own, a workspace's to the app's. */
export const useResetSettings = defineMutation({
  mutation: (reset: { keys: SettingKey[]; workspaceId: string }) =>
    Service.ResetSettings(reset.keys, reset.workspaceId),
});

export const useStopJob = defineMutation({
  mutation: (id: string) => Service.StopJob(id),
});

export const useInstallRelease = defineMutation({
  mutation: (version: string) => Service.InstallRelease(version),
});

/** Opens an app window, with tabs in its first editor group where any are given. */
export const useOpenAppWindow = defineMutation({
  mutation: (opened: { appWindow: AppWindow; tabs?: Tab[] }) =>
    Service.OpenAppWindow(opened.appWindow, opened.tabs ?? null),
});

export const useShowAppWindow = defineMutation({
  mutation: (name: string) => Service.ShowAppWindow(name),
});

export const useCloseAppWindow = defineMutation({
  mutation: (name: string) => Service.CloseAppWindow(name),
});

/** Shows a folder in the system's file manager, and a file as its folder with the file selected. */
export const useShowInFileManager = defineMutation({
  mutation: (path: string) => Service.ShowInFileManager(path),
});

/**
 * Shows a tab in an editor group of the app window that findEditorsWindow names, and brings that
 * one to the front where it is another.
 */
export const useOpenTab = defineMutation({
  mutation: async (opened: { tab: Tab; options: OpenTabOptions }) => {
    const appWindowName = await findEditorsWindow();

    await Service.OpenTab(appWindowName, opened.tab, opened.options);
    if (appWindowName !== APP_WINDOW_NAME) {
      await Service.ShowAppWindow(appWindowName);
    }
  },
});

// The mutations below act on an editor group of the app window that calls them.

export const useShowTab = defineMutation({
  mutation: (shown: { editorGroupId: number; position: number }) =>
    Service.ShowTab(APP_WINDOW_NAME, shown.editorGroupId, shown.position),
});

/** Has a tab show its file in a view: "" for its text, else as a Sheet or as rich text. */
export const useShowTabView = defineMutation({
  mutation: (shown: { editorGroupId: number; position: number; view: TabView }) =>
    Service.ShowTabView(APP_WINDOW_NAME, shown.editorGroupId, shown.position, shown.view),
});

export const useCloseTabs = defineMutation({
  mutation: (closed: { editorGroupId: number; positions: number[] }) =>
    Service.CloseTabs(APP_WINDOW_NAME, closed.editorGroupId, closed.positions),
});

/** Makes an editor group at a side of another, with a copy of that one's active tab. */
export const useSplitEditorGroup = defineMutation({
  mutation: (split: { editorGroupId: number; side: SplitSide }) =>
    Service.SplitEditorGroup(APP_WINDOW_NAME, split.editorGroupId, split.side),
});

export const useMoveTab = defineMutation({
  mutation: (move: TabMove) => Service.MoveTab(move),
});
