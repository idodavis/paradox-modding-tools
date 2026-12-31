import { useMutation } from "@pinia/colada";
import { useLocalStorage } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import { groupBy } from "es-toolkit";
import { defineStore } from "pinia";
import { shallowRef, triggerRef, watch } from "vue";

import { IS_MAIN_WINDOW } from "@/app/windows";
import type { Hits, TextSearch } from "@services/search/models";
import * as searchApi from "@services/search/service";
import type { Site } from "@services/workspace/models";

import { useWindowsStore } from "./windows";
import { useWorkspaceStore } from "./workspace";

/** What the Search view's form holds: a search, by the origins it leaves out. */
interface SearchForm extends Omit<TextSearch, "origins"> {
  leftOut: string[];
}

/** The references to a name under a title, which the Search view lists in place of hits. */
export interface References {
  title: string;
  sites: Site[];
}

const EMPTY_FORM: SearchForm = {
  text: "",
  isRegexp: false,
  matchCase: false,
  wholeWord: false,
  include: "",
  exclude: "",
  leftOut: [],
};

/** The text search, which the app window that has Code alone runs and shows. */
export const useSearchStore = defineStore("search", () => {
  const windows = useWindowsStore();
  const workspace = useWorkspaceStore();
  // The app windows share the form, so that its search runs again where Code goes.
  const form = useLocalStorage<SearchForm>("pmt.code.search", { ...EMPTY_FORM });
  const query = shallowRef<TextSearch | null>(null);
  const title = shallowRef("");
  const running = shallowRef(false);
  const capped = shallowRef(false);
  const files = shallowRef<Hits[]>([]);
  let arrived: Hits[] = [];

  const { mutate: run } = useMutation({
    mutation: async (next: TextSearch) => {
      await searchApi.StopSearch();
      files.value = [];
      arrived = [];

      return searchApi.SearchText(next);
    },
    onSettled: (stopped, _error, next) => {
      if (next !== query.value) return;
      running.value = false;
      capped.value = !!stopped;
    },
  });
  const { mutate: searchFile } = useMutation({
    mutation: ({ asked, path }: { asked: TextSearch; path: string }) =>
      searchApi.SearchFile(asked, path),
    onSuccess: (found, { asked }) => {
      if (asked === query.value && !running.value) replaceHits(found);
    },
  });

  watch([() => workspace.activeId(), () => windows.holds("code")], clear);
  // The main one alone is there each time a workspace opens.
  if (IS_MAIN_WINDOW) {
    watch(
      () => workspace.activeId(),
      () => (form.value = { ...EMPTY_FORM }),
      { immediate: true },
    );
  }

  Events.On("search:hits", ({ data }) => {
    // Every app window is sent the hits, and the one that searches has a query.
    if (!query.value) return;
    if (!arrived.length) requestAnimationFrame(takeArrived);
    arrived.push(data);
  });
  Events.On("workspace:file-changed", ({ data }) => data?.forEach(({ path }) => refresh(path)));
  Events.On("workspace:text-changed", ({ data }) => refresh(data));

  function clear(): void {
    query.value = null;
    title.value = "";
    running.value = false;
    capped.value = false;
    files.value = [];
    arrived = [];
  }

  /** Puts a file's new hits in place of its old ones, or last for a file that had none. */
  function replaceHits(found: Hits): void {
    const index = files.value.findIndex((file) => file.place.foldedPath === found.place.foldedPath);
    if (index < 0 && !found.hits?.length) return;
    if (index < 0) files.value.push(found);
    else if (found.hits?.length) files.value[index] = found;
    else files.value.splice(index, 1);
    triggerRef(files);
  }

  /** Adds the hits that arrived since the last frame. */
  function takeArrived(): void {
    files.value.push(...arrived);
    triggerRef(files);
    arrived = [];
  }

  /** Starts a search and stops the last one, whose hits stay until then. */
  function search(next: TextSearch): void {
    query.value = next;
    title.value = "";
    running.value = true;
    capped.value = false;
    run(next);
  }

  /** Searches a file again with the current query. A list of references stays. */
  function refresh(path: string): void {
    if (query.value) searchFile({ asked: query.value, path });
  }

  function showReferences(references: References): void {
    void searchApi.StopSearch();
    clear();
    title.value = references.title;
    const byFile = groupBy(references.sites, (site) => site.place.foldedPath);
    files.value = Object.values(byFile).flatMap(([first, ...rest]) =>
      first ? [{ place: first.place, hits: [first, ...rest] }] : [],
    );
  }

  return { form, query, title, running, capped, files, search, showReferences };
});
