/** The tool view store: tells Go the open page and its chip for the agents' tools, and shows what the tools ask for. */
import { useQuery } from "@pinia/colada";
import { useEventListener } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import { defineStore } from "pinia";
import { computed, onScopeDispose, reactive, shallowRef, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import { isPage, isWorkspacePage, PAGES } from "@/app/pages";
import { IS_MAIN_WINDOW } from "@/app/windows";
import { loadQuery } from "@/lib/query";
import { toolPromptsQuery } from "@/queries/mcp";
import { coatsQuery } from "@/queries/visual";
import { placeQuery } from "@/queries/workspace";
import type { Chip, Show } from "@services/mcp/models";
import * as mcp from "@services/mcp/service";

import { useEditorStore } from "./editor";
import { useVisualStore } from "./visual";
import { useWindowsStore } from "./windows";
import { useWorkspaceStore } from "./workspace";

export const useToolViewStore = defineStore("toolView", () => {
  const route = useRoute();
  const router = useRouter();
  const editor = useEditorStore();
  const windows = useWindowsStore();
  const workspace = useWorkspaceStore();
  const chips = reactive(new Map<string, Chip | null>());
  const chip = computed(() => chips.get(String(route.name)) ?? null);
  const chipLeftOut = shallowRef(false);
  const promptChip = computed(() => (chipLeftOut.value ? null : chip.value));
  const { data: allPrompts } = useQuery(toolPromptsQuery);
  /**
   * The tool prompts the page shown offers. One that names pages is offered only on those. A file's needs a file open,
   * and one that edits the file needs one the user can change. A mod's needs a mod of the user's own, and an event's
   * an event open in Almanac.
   */
  const toolPrompts = computed(() =>
    (allPrompts.value ?? []).filter((prompt) => {
      if (prompt.pages?.length && !prompt.pages.includes(String(route.name))) return false;
      if (prompt.chip === "file")
        return !!chip.value?.path && !(prompt.edits && editor.activeFile()?.readOnly);
      if (prompt.chip === "mod") return workspace.listOwnMods().length > 0;
      if (prompt.chip === "event") return route.name === "almanac" && !!chip.value;

      return true;
    }),
  );

  watch(chip, () => (chipLeftOut.value = false));
  const sendView = (): void =>
    void mcp.SetView({
      page: String(route.name ?? ""),
      query: Object.fromEntries(
        Object.entries(route.query).map(([key, value]) => [key, String(value ?? "")]),
      ),
      chip: chip.value ?? makeChip("", ""),
    });
  watch([() => route.fullPath, chip], sendView, { immediate: true });
  useEventListener(window, "focus", sendView);
  if (IS_MAIN_WINDOW) {
    void mcp.SetPages(
      Object.entries(PAGES).map(([id, page]) => ({
        id,
        title: page.title,
        help: page.help.map((section) => `${section.heading}: ${section.text}`),
      })),
    );
  }

  // A coat to show is picked where its file is, in the app window that has Code.
  onScopeDispose(
    Events.On("mcp:show", ({ data }: { data: Show }) => {
      if (windows.holds("code")) void show(data);
    }),
  );

  /** setChip sets the chip a page offers a prompt, or none for null. */
  const setChip = (page: string, next: Chip | null): void => {
    chips.set(page, next);
  };

  /** followFile shows a file an agent's tool call names, at the given line, without changing the chip or the focus. */
  async function followFile(path: string, line: number): Promise<void> {
    const place = await loadQuery(placeQuery(path)).catch(() => undefined);
    // A file the agent has yet to write has nothing to show: its tab would
    // stay empty.
    if (!place?.root || place.missing) return;
    editor.show(place, { lineNumber: line, column: 1 }, "agent");
  }

  /** show brings to the front what an agent asked to show. */
  async function show(request: Show): Promise<void> {
    if (request.page && isPage(request.page)) {
      const name = request.page;
      const params = isWorkspacePage(name) ? { id: workspace.activeId() } : {};
      await router.push({ name, params, query: request.query ?? {} } as Parameters<
        typeof router.push
      >[0]);
    }

    if (request.path) {
      const place = await loadQuery(placeQuery(request.path));
      if (!place) return;
      // The editor ends a selection at its line's end.
      const start = request.startLine ?? 1;
      const end = { endLineNumber: request.endLine ?? start, endColumn: Number.MAX_SAFE_INTEGER };
      const range = { startLineNumber: start, startColumn: 1, ...end };
      if (request.coat) {
        // The coat's own lines are selected, so the caret is in the coat the Visual view draws.
        const coat = (await loadQuery(coatsQuery(place.path)))?.find(
          ({ key }) => key === request.coat,
        );
        editor.showVisual(place, coat?.range ?? range, "tool");
        useVisualStore().showCoat(place.path, request.coat);
        if (request.picks) useVisualStore().pick(request.picks);
      } else {
        editor.show(place, range, "tool");
      }
    }

    if (request.lookup) {
      const { title = "", database = "", key = "" } = request.lookup;
      windows.lookUp(title ? { title } : { database, key });
    }
  }

  return { chip, chipLeftOut, promptChip, toolPrompts, setChip, followFile };
});

/** useChip sets the chip the calling page offers a prompt, and updates it when the source changes. */
export function useChip(source: () => Chip | null): void {
  const toolView = useToolViewStore();
  // A kept-alive page is made on its own route, whose name is the page's.
  const page = String(useRoute().name);
  watch(source, (next) => toolView.setChip(page, next), { immediate: true });
}

/** makeChip returns a chip that carries a text, such as an event's id, under a label. */
export function makeChip(label: string, text: string): Chip {
  return { label, path: "", startLine: 0, endLine: 0, text };
}
