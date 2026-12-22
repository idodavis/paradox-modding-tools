import { defineMutation, defineQueryOptions, streamedQuery } from "@pinia/colada";
import type { QueryCache } from "@pinia/colada";

import { readStream } from "@/lib/stream";
import type { AskedDefinition } from "@/queries/editor";
import type { Site } from "@internal/document";
import { Service } from "@services/search";
import type { FileHits, TextSearch } from "@services/search";

/** The name of the stream Go searches the files' text on, which is its search.StreamSearch. */
const STREAM_SEARCH = "search";

/** What is typed to find something by its name, and the most Go is to find of it. */
interface TypedSearch {
  typed: string;
  limit: number;
}

/** A search of the files by name: in the origins given, and below a folder where one is given. */
interface FileSearch extends TypedSearch {
  origins: string[];
  /** The folder the files are below, and "" for any. */
  folder: string;
}

export const SEARCH_QUERY_KEYS = {
  root: ["search"] as const,
  texts: () => [...SEARCH_QUERY_KEYS.root, "texts"] as const,
  text: (search: TextSearch) => [...SEARCH_QUERY_KEYS.texts(), search] as const,
  definitions: (asked: TypedSearch) => [...SEARCH_QUERY_KEYS.root, "definitions", asked] as const,
  files: (asked: FileSearch) => [...SEARCH_QUERY_KEYS.root, "files", asked] as const,
  references: (asked: AskedDefinition) => [...SEARCH_QUERY_KEYS.root, "references", asked] as const,
};

/** The definitions and the localization keys that fit what is typed, the best first. */
export const foundDefinitionsQuery = defineQueryOptions((asked: TypedSearch) => ({
  key: SEARCH_QUERY_KEYS.definitions(asked),
  query: () => Service.SearchDefinitions(asked.typed, asked.limit),
}));

/** The files asked for whose relative path fits what is typed, the best first. */
export const foundFilesQuery = defineQueryOptions((asked: FileSearch) => ({
  key: SEARCH_QUERY_KEYS.files(asked),
  query: async () =>
    (await Service.SearchFiles(asked.typed, asked.origins, asked.folder, asked.limit)) ?? [],
}));

/**
 * The files that have a hit of a search, each with its hits, in the order Go searches them. They
 * come file by file, and a search asked again keeps its answer until the new one is whole.
 */
export const textSearchQuery = defineQueryOptions((search: TextSearch) => ({
  key: SEARCH_QUERY_KEYS.text(search),
  query: streamedQuery({
    stream: ({ signal }) => readStream<FileHits>(STREAM_SEARCH, search, signal),
    refetchMode: "replace",
  }),
}));

/** The files that refer to a definition, each with a hit at each reference, in load order. */
export const referenceHitsQuery = defineQueryOptions((asked: AskedDefinition) => ({
  key: SEARCH_QUERY_KEYS.references(asked),
  query: async () =>
    (await Service.ListReferenceHits(asked.database, asked.definitionKey, asked.askedFrom)) ?? [],
}));

/**
 * Asks again for the hits of one file whose text changed, in every text search that has an
 * answer, and puts them in that answer in the file's place: at its end for a file that had none.
 * A search still streaming runs again whole, since its stream would write over the file's place.
 */
export function refreshFileHits(queryCache: QueryCache, path: string) {
  for (const entry of queryCache.getEntries({ key: SEARCH_QUERY_KEYS.texts() })) {
    const { key } = entry;
    if (entry.asyncStatus.value === "loading") {
      void queryCache.invalidateQueries({ key, exact: true });
      continue;
    }

    const found = queryCache.getQueryData<FileHits[]>(key);
    if (found === undefined) {
      continue;
    }

    // A search that cannot run has said so in its answer.
    void Service.SearchFile(key.at(-1) as TextSearch, path).then(
      (fileHits) => {
        const position = found.findIndex((other) => other.path === path);
        const others = found.filter((other) => other.path !== path);

        queryCache.setQueryData(
          key,
          fileHits.hits?.length
            ? others.toSpliced(position < 0 ? others.length : position, 0, fileHits)
            : others,
        );
      },
      () => undefined,
    );
  }
}

/**
 * Writes a text in place of the hits of a search at the sites given, those the Search view still
 * shows, in the user's own mods, as one file edit, and gives the file edit that undoes it. An open
 * file that had nothing unsaved is saved.
 */
export const useReplaceAll = defineMutation({
  mutation: (replaced: { search: TextSearch; replacement: string; shown: Site[] }) =>
    Service.Replace(replaced.search, replaced.replacement, replaced.shown),
});
