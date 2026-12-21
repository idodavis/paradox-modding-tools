import { defineMutation, defineQueryOptions } from "@pinia/colada";

import type { Finding, Occurrence } from "@internal/document";
import { Service } from "@services/editor";
import { Service as WorkspaceService } from "@services/workspace";
import type { DefinitionOptions, FileColor } from "@services/editor";

/** An open file's text as it is at one version, which an editor asks of once Go has it. */
export interface TextVersion {
  path: string;
  version: number;
}

/** The lines from first to last of such a text, as an editor counts them. */
interface TextLines extends TextVersion {
  first: number;
  last: number;
}

/** A position in such a text, as an editor counts lines and columns. */
interface TextPosition extends TextVersion {
  line: number;
  column: number;
}

/** A definition as Go is asked for its references, from the file whose word names it. */
export interface AskedDefinition {
  database: string;
  definitionKey: string;
  askedFrom: string;
}

export const EDITOR_QUERY_KEYS = {
  root: ["editor"] as const,
  findings: () => [...EDITOR_QUERY_KEYS.root, "findings"] as const,
  findingList: (paths: string[]) => [...EDITOR_QUERY_KEYS.findings(), "list", paths] as const,
  fixes: (findings: Finding[]) =>
    [...EDITOR_QUERY_KEYS.findings(), "fixes", JSON.stringify(findings)] as const,
  definitions: () => [...EDITOR_QUERY_KEYS.root, "definitions"] as const,
  databases: (origins: string[]) =>
    [...EDITOR_QUERY_KEYS.definitions(), "databases", origins] as const,
  definitionLists: (asked: DefinitionOptions[]) =>
    [
      ...EDITOR_QUERY_KEYS.definitions(),
      "lists",
      asked.map((options) => ({ ...options })),
    ] as const,
  references: ({ database, definitionKey, askedFrom }: AskedDefinition) =>
    [...EDITOR_QUERY_KEYS.definitions(), "references", database, definitionKey, askedFrom] as const,
  categories: () => [...EDITOR_QUERY_KEYS.root, "categories"] as const,
  code: () => [...EDITOR_QUERY_KEYS.root, "code"] as const,
  tokens: ({ path, version, first, last }: TextLines) =>
    [...EDITOR_QUERY_KEYS.code(), "tokens", path, version, first, last] as const,
  hints: ({ path, version, first, last }: TextLines) =>
    [...EDITOR_QUERY_KEYS.code(), "hints", path, version, first, last] as const,
  folds: ({ path, version }: TextVersion) =>
    [...EDITOR_QUERY_KEYS.code(), "folds", path, version] as const,
  colors: ({ path, version }: TextVersion) =>
    [...EDITOR_QUERY_KEYS.code(), "colors", path, version] as const,
  recolored: ({ path, version, range, color }: TextVersion & FileColor) =>
    [...EDITOR_QUERY_KEYS.code(), "recolored", path, version, range, color] as const,
  fileDefinitions: ({ path, version }: TextVersion) =>
    [...EDITOR_QUERY_KEYS.code(), "fileDefinitions", path, version] as const,
  caret: ({ path, version, line, column }: TextPosition) =>
    [...EDITOR_QUERY_KEYS.code(), "caret", path, version, line, column] as const,
  completions: ({ path, version, line, column }: TextPosition) =>
    [...EDITOR_QUERY_KEYS.code(), "completions", path, version, line, column] as const,
  signature: ({ path, version, line, column }: TextPosition) =>
    [...EDITOR_QUERY_KEYS.code(), "signature", path, version, line, column] as const,
};

// What an editor asks of one version of a text is asked again with every key typed, so an answer
// is dropped ten seconds after it came.
const CODE_KEPT_FOR = 10_000;

/** The findings of the files at the paths asked as their texts are now, counted by severity. */
export const findingsQuery = defineQueryOptions((paths: string[]) => ({
  key: EDITOR_QUERY_KEYS.findingList(paths),
  query: () => Service.ListFindings(paths),
}));

/** PMT's fix for each of the findings asked, in their order, and null where it has none. */
export const fixesQuery = defineQueryOptions((findings: Finding[]) => ({
  key: EDITOR_QUERY_KEYS.fixes(findings),
  query: async () => (await Service.FindFixes(findings)) ?? [],
}));

/** By each origin asked, the databases its files define a definition of, each with how many. */
export const databasesQuery = defineQueryOptions((origins: string[]) => ({
  key: EDITOR_QUERY_KEYS.databases(origins),
  query: async () => (await Service.ListDatabases(origins)) ?? {},
}));

/** For each of the options asked, what the explorer lists under a database or one of its groups. */
export const definitionListsQuery = defineQueryOptions((asked: DefinitionOptions[]) => ({
  key: EDITOR_QUERY_KEYS.definitionLists(asked),
  query: async () => (await Service.ListDefinitions(asked)) ?? [],
}));

/** Every site that refers to a definition, as the load order of the file asked from has it. */
export const referencesQuery = defineQueryOptions((asked: AskedDefinition) => ({
  key: EDITOR_QUERY_KEYS.references(asked),
  query: async () =>
    (await Service.ListReferences(asked.database, asked.definitionKey, asked.askedFrom)) ?? [],
}));

/** What a word of tokensQuery may be, in the order its numbers count them from 0. */
export const categoriesQuery = defineQueryOptions({
  key: EDITOR_QUERY_KEYS.categories(),
  query: async () => (await Service.ListCategories()) ?? [],
});

/**
 * The words that begin on the lines asked, each with what it is, as the five numbers a word that
 * Monaco takes semantic tokens in.
 */
export const tokensQuery = defineQueryOptions((asked: TextLines) => ({
  key: EDITOR_QUERY_KEYS.tokens(asked),
  query: async () => (await Service.ListTokens(asked.path, asked.first, asked.last)) ?? [],
  gcTime: CODE_KEPT_FOR,
}));

/** What an editor shows beside the code of the lines asked. */
export const hintsQuery = defineQueryOptions((asked: TextLines) => ({
  key: EDITOR_QUERY_KEYS.hints(asked),
  query: async () => (await Service.ListHints(asked.path, asked.first, asked.last)) ?? [],
  gcTime: CODE_KEPT_FOR,
}));

/** The range of each block of the text asked that spans lines. */
export const foldsQuery = defineQueryOptions((asked: TextVersion) => ({
  key: EDITOR_QUERY_KEYS.folds(asked),
  query: async () => (await Service.ListFolds(asked.path)) ?? [],
  gcTime: CODE_KEPT_FOR,
}));

/** Each color that the text asked writes as a block. */
export const colorsQuery = defineQueryOptions((asked: TextVersion) => ({
  key: EDITOR_QUERY_KEYS.colors(asked),
  query: async () => (await Service.ListColors(asked.path)) ?? [],
  gcTime: CODE_KEPT_FOR,
}));

/** What writes another color in place of one of those, in the form its block has. */
export const recoloredQuery = defineQueryOptions((asked: TextVersion & FileColor) => ({
  key: EDITOR_QUERY_KEYS.recolored(asked),
  query: () => Service.Recolor(asked.path, asked.range, asked.color),
  gcTime: CODE_KEPT_FOR,
}));

/** Lays a file's text out evenly, as one file edit, and gives the file edit that undoes it. */
export const useFormatText = defineMutation({
  mutation: async (path: string) => WorkspaceService.ApplyEdit(await Service.Format(path)),
});

/**
 * Gives a definition another key wherever the user's own mods write it, as one file edit, and
 * gives the file edit that undoes it.
 */
export const useRenameDefinition = defineMutation({
  mutation: async ({ newKey, ...asked }: AskedDefinition & { newKey: string }) =>
    WorkspaceService.ApplyEdit(
      await Service.Rename(asked.database, asked.definitionKey, asked.askedFrom, newKey),
    ),
});

/**
 * Copies the definition a caret names as its override into a mod of the user's own, so that the
 * game uses the copy, and gives the fix that was made, with where the copy is.
 */
export const useOverrideDefinition = defineMutation({
  mutation: async ({ copied, modId }: { copied: Occurrence; modId: string }) => {
    const fix = await Service.Override(copied, modId);
    await WorkspaceService.ApplyEdit(fix);

    return fix;
  },
});

/** Each site the text asked defines a definition at, in the order written. */
export const fileDefinitionsQuery = defineQueryOptions((asked: TextVersion) => ({
  key: EDITOR_QUERY_KEYS.fileDefinitions(asked),
  query: async () => (await Service.ListFileDefinitions(asked.path)) ?? [],
  gcTime: CODE_KEPT_FOR,
}));

/** What stands at a position of the text asked: the word, its hover card and its definition. */
export const caretQuery = defineQueryOptions((asked: TextPosition) => ({
  key: EDITOR_QUERY_KEYS.caret(asked),
  query: () => Service.DescribeCaret(asked.path, asked.line, asked.column),
  gcTime: CODE_KEPT_FOR,
}));

/** What may be written at a position of the text asked, in the order the list shows it. */
export const completionsQuery = defineQueryOptions((asked: TextPosition) => ({
  key: EDITOR_QUERY_KEYS.completions(asked),
  query: async () => {
    const list = await Service.ListCompletions(asked.path, asked.line, asked.column);

    return { ...list, completions: list.completions ?? [] };
  },
  gcTime: CODE_KEPT_FOR,
}));

/** What the scripted definition takes whose call a position of the text asked is in. */
export const signatureQuery = defineQueryOptions((asked: TextPosition) => ({
  key: EDITOR_QUERY_KEYS.signature(asked),
  query: () => Service.DescribeSignature(asked.path, asked.line, asked.column),
  gcTime: CODE_KEPT_FOR,
}));
