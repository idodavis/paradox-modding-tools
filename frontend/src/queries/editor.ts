import { defineInfiniteQueryOptions, defineMutation, defineQueryOptions } from "@pinia/colada";

import type { Finding, Occurrence, Site } from "@internal/document";
import type { FieldValue, NewDefinitionOptions } from "@internal/loadorder";
import { Service } from "@services/editor";
import type {
  DefinitionOptions,
  FileColor,
  SheetOptions,
  SheetQuery,
  SheetRows,
} from "@services/editor";

/** An open file's text as it is at one version, which an editor asks of once Go has it. */
export interface TextVersion {
  path: string;
  version: number;
}

/** The lines from first to last of such a text, as an editor counts them. */
export interface TextLines extends TextVersion {
  first: number;
  last: number;
}

/** A position in such a text, as an editor counts lines and columns. */
export interface TextPosition extends TextVersion {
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
  fixes: (findings: Finding[]) => [...EDITOR_QUERY_KEYS.findings(), "fixes", findings] as const,
  definitions: () => [...EDITOR_QUERY_KEYS.root, "definitions"] as const,
  databases: (origins: string[]) =>
    [...EDITOR_QUERY_KEYS.definitions(), "databases", origins] as const,
  definitionLists: (asked: DefinitionOptions[]) =>
    [...EDITOR_QUERY_KEYS.definitions(), "lists", asked] as const,
  references: (asked: AskedDefinition) =>
    [...EDITOR_QUERY_KEYS.definitions(), "references", asked] as const,
  newDefinition: (options: NewDefinitionOptions) =>
    [...EDITOR_QUERY_KEYS.definitions(), "new", options] as const,
  code: () => [...EDITOR_QUERY_KEYS.root, "code"] as const,
  tokens: (asked: TextLines) => [...EDITOR_QUERY_KEYS.code(), "tokens", asked] as const,
  hints: (asked: TextLines) => [...EDITOR_QUERY_KEYS.code(), "hints", asked] as const,
  folds: (asked: TextVersion) => [...EDITOR_QUERY_KEYS.code(), "folds", asked] as const,
  colors: (asked: TextVersion) => [...EDITOR_QUERY_KEYS.code(), "colors", asked] as const,
  recolored: (asked: TextVersion & FileColor) =>
    [...EDITOR_QUERY_KEYS.code(), "recolored", asked] as const,
  fileDefinitions: (asked: TextVersion) =>
    [...EDITOR_QUERY_KEYS.code(), "file-definitions", asked] as const,
  sheet: (options: SheetOptions) => [...EDITOR_QUERY_KEYS.code(), "sheet", options] as const,
  sheetRows: (query: SheetQuery) => [...EDITOR_QUERY_KEYS.code(), "sheet-rows", query] as const,
  sheetDefinitions: (query: SheetQuery) =>
    [...EDITOR_QUERY_KEYS.code(), "sheet-definitions", query] as const,
  sheetBlock: (site: Site) => [...EDITOR_QUERY_KEYS.code(), "sheet-block", site] as const,
  definitionScript: (sites: Site[]) =>
    [...EDITOR_QUERY_KEYS.code(), "definition-script", sites] as const,
  caret: (asked: TextPosition) => [...EDITOR_QUERY_KEYS.code(), "caret", asked] as const,
  completions: (asked: TextPosition) =>
    [...EDITOR_QUERY_KEYS.code(), "completions", asked] as const,
  signature: (asked: TextPosition) => [...EDITOR_QUERY_KEYS.code(), "signature", asked] as const,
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
  query: async () => (await Service.ListFixes(findings)) ?? [],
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

/**
 * The words that begin on the lines asked, each with what it is, as the five numbers of a Monaco
 * semantic token.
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
  mutation: (path: string) => Service.Format(path),
});

/**
 * Gives a definition another key wherever the user's own mods write it, as one file edit, and
 * gives the file edit that undoes it.
 */
export const useRenameDefinition = defineMutation({
  mutation: ({ newKey, ...asked }: AskedDefinition & { newKey: string }) =>
    Service.Rename(asked.database, asked.definitionKey, asked.askedFrom, newKey),
});

/**
 * Copies the definition a caret names as its override into a mod of the user's own, so that the
 * game uses the copy, and gives where the copy is.
 */
export const useOverrideDefinition = defineMutation({
  mutation: ({ copied, modId }: { copied: Occurrence; modId: string }) =>
    Service.Override(copied, modId),
});

/**
 * A new definition as the New dialog's fields have it: what it may start with, what it writes
 * and where, and the fix that writes it or why it cannot be written.
 */
export const newDefinitionQuery = defineQueryOptions((options: NewDefinitionOptions) => ({
  key: EDITOR_QUERY_KEYS.newDefinition(options),
  query: () => Service.Define(options),
}));

/**
 * The definitions of a file or of a database as a table, from the texts as they are now: its
 * columns, headings and counts. Its rows are sheetRowsQuery's.
 */
export const sheetQuery = defineQueryOptions((options: SheetOptions) => ({
  key: EDITOR_QUERY_KEYS.sheet(options),
  query: async () => {
    const sheet = await Service.OpenSheet(options);

    return { ...sheet, columns: sheet.columns ?? [], headings: sheet.headings ?? [] };
  },
}));

/** How many rows of a Sheet are asked of Go at once, as the table is scrolled to them. */
const SHEET_PAGE_SIZE = 100;

/**
 * The rows of a Sheet that fit a query, in its order, a page at a time, each page with how many
 * fit in all. The pages give the query its first and its count.
 */
export const sheetRowsQuery = defineInfiniteQueryOptions((query: SheetQuery) => ({
  key: EDITOR_QUERY_KEYS.sheetRows(query),
  initialPageParam: 0,
  query: async ({ pageParam }: { pageParam: number }) => {
    const page = await Service.ListSheetRows({
      ...query,
      first: pageParam,
      count: SHEET_PAGE_SIZE,
    });

    return { ...page, rows: page.rows ?? [] };
  },
  getNextPageParam: (lastPage: SheetRows, _: SheetRows[], lastFirst: number) =>
    lastFirst + SHEET_PAGE_SIZE < lastPage.count ? lastFirst + SHEET_PAGE_SIZE : null,
}));

/** Every definition of a Sheet that fits a query, whatever page shows it, as "select all" takes. */
export const sheetDefinitionsQuery = defineQueryOptions((query: SheetQuery) => ({
  key: EDITOR_QUERY_KEYS.sheetDefinitions(query),
  query: async () => (await Service.ListSheetDefinitions(query)) ?? [],
}));

/** The statements of the block a cell of a Sheet stands for, by where the cell is written. */
export const sheetBlockQuery = defineQueryOptions((site: Site) => ({
  key: EDITOR_QUERY_KEYS.sheetBlock(site),
  query: async () => (await Service.OpenSheetBlock(site)) ?? [],
  gcTime: CODE_KEPT_FOR,
}));

/** The script of a Sheet's definitions as their files write it, each by its site. */
export const definitionScriptQuery = defineQueryOptions((sites: Site[]) => ({
  key: EDITOR_QUERY_KEYS.definitionScript(sites),
  query: () => Service.ReadDefinitions(sites),
  gcTime: CODE_KEPT_FOR,
}));

/** Writes values in cells of a Sheet as one file edit, and gives the file edit that undoes it. */
export const useWriteValues = defineMutation({
  mutation: ({ label, values }: { label: string; values: FieldValue[] }) =>
    Service.WriteValues(label, values),
});

/** Adds copied script at the end of a file of a mod, and gives the file edit that undoes it. */
export const usePasteDefinitions = defineMutation({
  mutation: ({ path, script }: { path: string; script: string }) =>
    Service.PasteDefinitions(path, script),
});

/** Takes definitions out of their files as one file edit, and gives the one that undoes it. */
export const useDeleteDefinitions = defineMutation({
  mutation: (defining: Occurrence[]) => Service.DeleteDefinitions(defining),
});

/** Moves definitions to the end of another file of a mod, and gives the file edit that undoes it. */
export const useMoveDefinitions = defineMutation({
  mutation: ({ defining, newPath }: { defining: Occurrence[]; newPath: string }) =>
    Service.MoveDefinitions(defining, newPath),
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
