import { useQuery } from "@pinia/colada";
import { toValue } from "vue";
import type { MaybeRefOrGetter } from "vue";

import { caretQuery } from "@/queries/editor";
import { useModelsStore } from "@/stores/models";

/** A position in an open file, whose text is asked of as Go has it now. */
export interface FilePosition {
  path: string;
  line: number;
  column: number;
}

/**
 * Returns what stands at a position of an open file: the word, its hover card, the definition it
 * names and the keys around it. It is undefined for no position, and it stays the last answer
 * while Go is asked of the next position.
 */
export function useCaret(position: MaybeRefOrGetter<FilePosition | undefined>) {
  const modelsStore = useModelsStore();
  const { data: caret } = useQuery(() => {
    const asked = toValue(position);
    const version = asked && modelsStore.openModels.get(asked.path)?.textState.version;

    return {
      ...caretQuery({ path: "", line: 0, column: 0, ...asked, version: version ?? 0 }),
      enabled: version !== undefined,
      placeholderData: (previous) => (version === undefined ? undefined : previous),
    };
  });

  return { caret };
}
