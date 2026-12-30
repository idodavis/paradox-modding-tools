import { defineQueryOptions } from "@pinia/colada";

import * as wiki from "@services/wiki/service";

export const WIKI_QUERY_KEYS = {
  root: ["wiki"] as const,
  pages: (path: string) => [...WIKI_QUERY_KEYS.root, "pages", path] as const,
  page: (title: string) => [...WIKI_QUERY_KEYS.root, "page", title] as const,
  search: (term: string) => [...WIKI_QUERY_KEYS.root, "search", term] as const,
};

export const wikiPagesQuery = defineQueryOptions((path: string) => ({
  key: WIKI_QUERY_KEYS.pages(path),
  query: async () => (await wiki.FindPages(path)) ?? [],
}));

export const wikiPageQuery = defineQueryOptions((title: string) => ({
  key: WIKI_QUERY_KEYS.page(title),
  query: () => wiki.ReadPage(title),
}));

export const wikiSearchQuery = defineQueryOptions((term: string) => ({
  key: WIKI_QUERY_KEYS.search(term),
  query: async () => (await wiki.SearchPages(term)) ?? [],
}));
