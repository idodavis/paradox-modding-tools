import { defineQueryOptions } from "@pinia/colada";

import { UNWATCHED_STALE_TIME } from "@/lib/query";
import type { Format } from "@internal/engine/game/models";
import * as editor from "@services/editor/service";

/** A text to color, as a file of the given path and format, or a part of it from the given line. */
interface ColoredText {
  path: string;
  format: Format;
  text: string;
  line: number;
}

export const EDITOR_QUERY_KEYS = {
  root: ["editor"] as const,
  legend: () => [...EDITOR_QUERY_KEYS.root, "legend"] as const,
  indentations: () => [...EDITOR_QUERY_KEYS.root, "indentation"] as const,
  indentation: (path: string) => [...EDITOR_QUERY_KEYS.indentations(), path] as const,
  outlines: () => [...EDITOR_QUERY_KEYS.root, "outline"] as const,
  outline: (path: string) => [...EDITOR_QUERY_KEYS.outlines(), path] as const,
  symbols: () => [...EDITOR_QUERY_KEYS.root, "symbols"] as const,
  symbolsOf: (query: string, localization: boolean, limit: number) =>
    [...EDITOR_QUERY_KEYS.symbols(), query, localization, limit] as const,
  textColors: () => [...EDITOR_QUERY_KEYS.root, "text-colors"] as const,
  textColorsOf: ({ path, format, text, line }: ColoredText) =>
    [...EDITOR_QUERY_KEYS.textColors(), path, format, text, line] as const,
  lexicons: () => [...EDITOR_QUERY_KEYS.root, "lexicon"] as const,
  lexiconDatabases: () => [...EDITOR_QUERY_KEYS.lexicons(), "databases"] as const,
  lexicon: (database: string, start: string, end: string) =>
    [...EDITOR_QUERY_KEYS.lexicons(), "rows", database, start, end] as const,
  lexiconKey: (database: string, key: string) =>
    [...EDITOR_QUERY_KEYS.lexicons(), "key", database, key] as const,
};

export const legendQuery = defineQueryOptions({
  key: EDITOR_QUERY_KEYS.legend(),
  query: () => editor.ListLegend(),
});

export const indentationQuery = defineQueryOptions((path: string) => ({
  key: EDITOR_QUERY_KEYS.indentation(path),
  query: () => editor.DescribeIndentation(path),
}));

export const outlineQuery = defineQueryOptions((path: string) => ({
  key: EDITOR_QUERY_KEYS.outline(path),
  query: async () => (await editor.ListDocumentSymbols(path)) ?? [],
}));

export const symbolsQuery = defineQueryOptions(
  ({ query, localization, limit }: { query: string; localization: boolean; limit: number }) => ({
    key: EDITOR_QUERY_KEYS.symbolsOf(query, localization, limit),
    query: async () => (await editor.FindSymbols(query, localization, limit)) ?? [],
  }),
);

/** Colors a text. What stands around it in its file can change its colors, which no event tells of. */
export const textColorsQuery = defineQueryOptions((colored: ColoredText) => ({
  key: EDITOR_QUERY_KEYS.textColorsOf(colored),
  query: async () =>
    (await editor.ColorText(colored.path, colored.format, colored.text, colored.line)) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
}));

export const lexiconDatabasesQuery = defineQueryOptions({
  key: EDITOR_QUERY_KEYS.lexiconDatabases(),
  query: async () => (await editor.ListLexiconDatabases()) ?? [],
});

export const lexiconQuery = defineQueryOptions(
  ({ database, start = "", end = "" }: { database: string; start?: string; end?: string }) => ({
    key: EDITOR_QUERY_KEYS.lexicon(database, start, end),
    query: async () => (await editor.BuildLexicon(database, start, end)) ?? [],
  }),
);

export const lexiconKeyQuery = defineQueryOptions(
  ({ database, key }: { database: string; key: string }) => ({
    key: EDITOR_QUERY_KEYS.lexiconKey(database, key),
    query: () => editor.DescribeLexiconKey(database, key),
  }),
);
