import { defineQueryOptions } from "@pinia/colada";

import { UNWATCHED_STALE_TIME } from "@/lib/query";
import * as terminal from "@services/terminal/service";

export const TERMINAL_QUERY_KEYS = {
  root: ["terminal"] as const,
  shells: () => [...TERMINAL_QUERY_KEYS.root, "shells"] as const,
  installedShells: () => [...TERMINAL_QUERY_KEYS.root, "installed-shells"] as const,
  shellVariables: () => [...TERMINAL_QUERY_KEYS.root, "shell-variables"] as const,
};

export const shellsQuery = defineQueryOptions({
  key: TERMINAL_QUERY_KEYS.shells(),
  query: async () => (await terminal.ListShells()) ?? [],
});

export const installedShellsQuery = defineQueryOptions({
  key: TERMINAL_QUERY_KEYS.installedShells(),
  query: async () => (await terminal.ListInstalledShells()) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
});

export const shellVariablesQuery = defineQueryOptions({
  key: TERMINAL_QUERY_KEYS.shellVariables(),
  query: async () => (await terminal.ListShellVariables()) ?? [],
});
