import { defineQueryOptions } from "@pinia/colada";

import * as search from "@services/search/service";

export const SEARCH_QUERY_KEYS = {
  root: ["search"] as const,
  files: (query: string, limit: number) =>
    [...SEARCH_QUERY_KEYS.root, "files", query, limit] as const,
};

export const fileSearchQuery = defineQueryOptions(
  ({ query, limit }: { query: string; limit: number }) => ({
    key: SEARCH_QUERY_KEYS.files(query, limit),
    query: async () => (await search.SearchFiles(query, limit)) ?? [],
  }),
);
