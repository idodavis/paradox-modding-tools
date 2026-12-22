import { useStorage } from "@vueuse/core";
import { toValue } from "vue";
import type { MaybeRefOrGetter } from "vue";

import { nameKept } from "@/lib/kept";
import type { KeptFor } from "@/lib/kept";

/**
 * Returns a value the frontend keeps, as readKept has it, in a ref whose every change is kept. It
 * follows what it is kept for, as the open workspace, and is the fallback where nothing is kept.
 */
export function useKept<Value>(keptFor: MaybeRefOrGetter<KeptFor>, name: string, fallback: Value) {
  return useStorage<Value>(
    () => nameKept(toValue(keptFor), name),
    // Each read starts from a copy, so that a change never reaches the fallback itself.
    () => structuredClone(fallback),
    localStorage,
    {
      writeDefaults: false,
      serializer: { read: (text) => JSON.parse(text) as Value, write: JSON.stringify },
    },
  );
}
