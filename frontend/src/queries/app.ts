import { defineQueryOptions } from "@pinia/colada";

import * as app from "@services/app/service";

export const APP_QUERY_KEYS = {
  root: ["app"] as const,
  version: () => [...APP_QUERY_KEYS.root, "version"] as const,
  settingsList: () => [...APP_QUERY_KEYS.root, "settings-list"] as const,
  settings: () => [...APP_QUERY_KEYS.root, "settings"] as const,
  settingsOf: (workspaceId: string) => [...APP_QUERY_KEYS.settings(), workspaceId] as const,
  update: () => [...APP_QUERY_KEYS.root, "update"] as const,
  crashed: () => [...APP_QUERY_KEYS.root, "crashed"] as const,
  configError: () => [...APP_QUERY_KEYS.root, "config-error"] as const,
  releases: () => [...APP_QUERY_KEYS.root, "releases"] as const,
  notices: () => [...APP_QUERY_KEYS.root, "notices"] as const,
  layout: () => [...APP_QUERY_KEYS.root, "layout"] as const,
  jobs: () => [...APP_QUERY_KEYS.root, "jobs"] as const,
};

export const versionQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.version(),
  query: () => app.Version(),
});

export const settingsListQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.settingsList(),
  query: async () => (await app.ListSettings()) ?? [],
});

/** Reads every setting's value in a workspace, or for the app for "". */
export const settingsQuery = defineQueryOptions((workspaceId: string) => ({
  key: APP_QUERY_KEYS.settingsOf(workspaceId),
  query: () => app.ReadSettings(workspaceId),
}));

export const updateQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.update(),
  query: () => app.CheckUpdate(),
});

export const crashedQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.crashed(),
  query: () => app.CrashedLastRun(),
});

export const configErrorQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.configError(),
  query: () => app.ConfigError(),
});

export const releasesQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.releases(),
  query: async () => (await app.ListReleases()) ?? [],
});

export const layoutQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.layout(),
  query: () => app.Layout(),
});

export const jobsQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.jobs(),
  query: async () => (await app.ListJobs()) ?? [],
});

// A release build writes the notices before it builds the frontend. Other builds have none.
const NOTICES = import.meta.glob<string>("../../THIRD_PARTY_NOTICES.txt", {
  query: "?raw",
  import: "default",
});

/** Reads the third-party notices, which are "" in a build that has none. */
export const noticesQuery = defineQueryOptions({
  key: APP_QUERY_KEYS.notices(),
  query: async () => (await Object.values(NOTICES)[0]?.()) ?? "",
});
