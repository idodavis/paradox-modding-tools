import { createSharedComposable, useElementSize } from "@vueuse/core";
import { computed, onScopeDispose } from "vue";

/**
 * Returns the height of a tree's row in whole pixels, as the theme has it for the text size and the
 * density of the settings. A list that places its rows before they are drawn has to be told it.
 */
export const useRowHeight = createSharedComposable(() => {
  // It stands on the body, where it is never hidden and so always has a height.
  const gauge = document.createElement("span");
  gauge.className = "invisible absolute top-0 h-tree-row";
  document.body.append(gauge);
  onScopeDispose(() => gauge.remove());

  const { height } = useElementSize(gauge);

  return { rowHeight: computed(() => Math.round(height.value)) };
});
