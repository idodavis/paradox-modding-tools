import { useLocalStorage } from "@vueuse/core";
import { Range } from "monaco-editor/editor/editor.api";
import type { IRange } from "monaco-editor";
import { defineStore } from "pinia";
import { computed, ref, shallowRef, toRaw, watch } from "vue";

import type { Place } from "@services/workspace/models";

import { useEditorStore } from "./editor";
import { useWorkspaceStore } from "./workspace";

/** What the Visual view remembers of one coat file. Layers and instances are held by position. */
export interface VisualFile {
  /** The key of the coat drawn. */
  coat: string | null;
  selected: number | null;
  instance: number | null;
  hovered: number | null;
  hoveredInstance: number | null;
  hidden: number[];
  /** The layers checked for an action on several at once. */
  batch: number[];
}

export const useVisualStore = defineStore("visual", () => {
  const workspace = useWorkspaceStore();
  const editor = useEditorStore();
  const files = ref(new Map<string, VisualFile>());
  /** The label of the preview frame, "" for the bare field. */
  const frame = useLocalStorage("pmt.visual.frame", "");
  /** What a coat or an image sits on: dark, light, checks, or a color as #rrggbb. */
  const backdrop = useLocalStorage("pmt.visual.backdrop", "dark");
  /** The colors copied from a layer, as script writes them, by color key. */
  const colors = shallowRef<Record<string, string>>({});
  const isPanelOpen = useLocalStorage("pmt.visual.panel", false);
  const isCodeOpen = useLocalStorage("pmt.visual.code", false);
  /** The option picked for each list, by list id, by workspace id. */
  const savedPicks = useLocalStorage<Record<string, Partial<Record<string, string>>>>(
    "pmt.visual.picks",
    {},
  );
  const picks = computed(() => savedPicks.value[workspace.activeId()] ?? {});

  watch(
    () => workspace.activeId(),
    () => {
      files.value.clear();
      isPanelOpen.value = false;
      isCodeOpen.value = false;
    },
  );

  /** Returns what is remembered of a file, which it starts on the first call. */
  function file(path: string): VisualFile {
    const known = files.value.get(path);
    if (known) return known;

    const created = ref(makeFile(null)).value;
    // Set on the raw map, so the reader that starts a file does not trigger itself.
    toRaw(files.value).set(path, created);

    return created;
  }

  function select(path: string, layer: number | null, instance: number | null = null): void {
    Object.assign(file(path), { selected: layer, instance });
  }

  function hover(path: string, layer: number | null, instance: number | null = null): void {
    Object.assign(file(path), { hovered: layer, hoveredInstance: instance });
  }

  function hide(path: string, layer: number, isHidden: boolean): void {
    const visualFile = file(path);
    const others = visualFile.hidden.filter((other) => other !== layer);
    visualFile.hidden = isHidden ? [...others, layer] : others;
  }

  /** Saves the option picked for each list in the open workspace. */
  function pick(options: Partial<Record<string, string>>): void {
    savedPicks.value = {
      ...savedPicks.value,
      [workspace.activeId()]: { ...picks.value, ...options },
    };
  }

  /** Draws a coat of a file. Another coat starts with nothing selected or hidden. */
  function showCoat(path: string, key: string): void {
    const visualFile = file(path);
    if (visualFile.coat !== key) Object.assign(visualFile, makeFile(key));
  }

  /** Opens the code beside the picture with the caret at the start of a range. */
  function showCode(place: Place, range: IRange): void {
    isCodeOpen.value = true;
    editor.show(place, Range.getStartPosition(range));
  }

  return {
    files,
    frame,
    backdrop,
    colors,
    isPanelOpen,
    isCodeOpen,
    savedPicks,
    picks,
    file,
    select,
    hover,
    hide,
    pick,
    showCoat,
    showCode,
  };
});

function makeFile(coat: string | null): VisualFile {
  return {
    coat,
    selected: null,
    instance: null,
    hovered: null,
    hoveredInstance: null,
    hidden: [],
    batch: [],
  };
}
