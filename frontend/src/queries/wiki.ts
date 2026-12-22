import { defineMutation, defineQueryOptions } from "@pinia/colada";

import { Service } from "@services/wiki";

/** A tab of the Lexicon, with the game version after which a key must have changed, or "". */
interface AskedLexicon {
  tab: string;
  since: string;
}

/** A key of the Lexicon, by the database it is a definition of. */
interface AskedKey {
  database: string;
  key: string;
}

export const WIKI_QUERY_KEYS = {
  root: ["wiki"] as const,
  wiki: () => [...WIKI_QUERY_KEYS.root, "wiki"] as const,
  filePages: (path: string) => [...WIKI_QUERY_KEYS.root, "filePages", path] as const,
  docFile: (path: string) => [...WIKI_QUERY_KEYS.root, "docFile", path] as const,
  search: (text: string) => [...WIKI_QUERY_KEYS.root, "search", text] as const,
  page: (title: string) => [...WIKI_QUERY_KEYS.root, "page", title] as const,
  lexiconTabs: () => [...WIKI_QUERY_KEYS.root, "lexiconTabs"] as const,
  lexicon: (asked: AskedLexicon) => [...WIKI_QUERY_KEYS.root, "lexicon", asked] as const,
  lexiconKey: (key: string) => [...WIKI_QUERY_KEYS.root, "lexiconKey", key] as const,
  lexiconCards: () => [...WIKI_QUERY_KEYS.root, "lexiconCards"] as const,
  lexiconCard: (asked: AskedKey) => [...WIKI_QUERY_KEYS.lexiconCards(), asked] as const,
  lexiconVersions: () => [...WIKI_QUERY_KEYS.root, "lexiconVersions"] as const,
  lexiconChanges: (asked: AskedKey) => [...WIKI_QUERY_KEYS.root, "lexiconChanges", asked] as const,
};

/** The wiki of the open workspace's game: its host, its title, and why its last refresh failed. */
export const wikiQuery = defineQueryOptions({
  key: WIKI_QUERY_KEYS.wiki(),
  query: () => Service.LookupWiki(),
});

/** The titles of the wiki's pages that belong to a file, the best first. */
export const filePagesQuery = defineQueryOptions((path: string) => ({
  key: WIKI_QUERY_KEYS.filePages(path),
  query: async () => (await Service.ListFilePages(path)) ?? [],
}));

/** The path of the game's own notes on a file's folder, and "" where the game has none. */
export const docFileQuery = defineQueryOptions((path: string) => ({
  key: WIKI_QUERY_KEYS.docFile(path),
  query: () => Service.FindDocFile(path),
}));

/** The titles of the wiki's pages that hold a text: in their title, then in their words. */
export const pageSearchQuery = defineQueryOptions((text: string) => ({
  key: WIKI_QUERY_KEYS.search(text),
  query: async () => (await Service.SearchPages(text)) ?? [],
}));

/** A page of the wiki as an article, which Go fetches where PMT keeps none. */
export const pageQuery = defineQueryOptions((title: string) => ({
  key: WIKI_QUERY_KEYS.page(title),
  query: () => Service.ReadPage(title),
}));

/** The tabs of the Lexicon, each a database of the dumps, in the order it shows them. */
export const lexiconTabsQuery = defineQueryOptions({
  key: WIKI_QUERY_KEYS.lexiconTabs(),
  query: async () => (await Service.ListLexiconTabs()) ?? [],
});

/** The keys of a tab of the Lexicon, in the order of the explorer's lists. */
export const lexiconQuery = defineQueryOptions((asked: AskedLexicon) => ({
  key: WIKI_QUERY_KEYS.lexicon(asked),
  query: async () => (await Service.ListLexicon(asked.tab, asked.since)) ?? [],
}));

/** The key of the Lexicon that a key written in a file is, and null where no tab lists it. */
export const lexiconKeyQuery = defineQueryOptions((key: string) => ({
  key: WIKI_QUERY_KEYS.lexiconKey(key),
  query: () => Service.FindLexiconKey(key),
}));

/**
 * The hover card of a key of the Lexicon, which is in no file, and the definition it names. A data
 * function's key has its data type before it.
 */
export const lexiconCardQuery = defineQueryOptions((asked: AskedKey) => ({
  key: WIKI_QUERY_KEYS.lexiconCard(asked),
  query: () => Service.DescribeLexiconKey(asked.database, asked.key),
}));

/** The game's versions whose patches PMT has, the newest first. */
export const lexiconVersionsQuery = defineQueryOptions({
  key: WIKI_QUERY_KEYS.lexiconVersions(),
  query: async () => (await Service.ListLexiconVersions()) ?? [],
});

/** What each version of the game did to a key, the newest first. */
export const lexiconChangesQuery = defineQueryOptions((asked: AskedKey) => ({
  key: WIKI_QUERY_KEYS.lexiconChanges(asked),
  query: async () => (await Service.ListLexiconChanges(asked.database, asked.key)) ?? [],
}));

/** Fetches the wiki's pages again, as a job. */
export const useRefreshWiki = defineMutation({
  mutation: () => Service.Refresh(),
});
