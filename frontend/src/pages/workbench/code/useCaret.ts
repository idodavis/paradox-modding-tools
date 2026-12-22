import { useQuery } from "@pinia/colada";
import { toValue } from "vue";
import type { MaybeRefOrGetter } from "vue";

import { caretQuery } from "@/queries/editor";
import type { TextPosition } from "@/queries/editor";
import { useModelsStore } from "@/stores/models";

/**
 * Returns what stands at a position of an open file, its text as Go has it now: the word, its
 * hover card, the definition it names and the keys around it. It is undefined for no position,
 * and it stays the last answer while Go is asked of the next position.
 */
export function useCaret(position: MaybeRefOrGetter<Omit<TextPosition, "version"> | undefined>) {
  const modelsStore = useModelsStore();
  const { data: caret } = useQuery(() => {
    const asked = toValue(position);
    const text = asked && modelsStore.findText(asked.path);

    return {
      // A disabled query is never asked, though Pinia Colada keys it all the same.
      ...caretQuery({ path: "", version: 0, line: 0, column: 0, ...asked, ...text }),
      enabled: text !== undefined,
      placeholderData: (previous) => (text === undefined ? undefined : previous),
    };
  });

  return { caret };
}
