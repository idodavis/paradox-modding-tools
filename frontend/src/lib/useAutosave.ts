import { watchDebounced } from "@vueuse/core";
import { onScopeDispose, watch } from "vue";
import type { Ref } from "vue";

/**
 * Saves a value of a form each time the user changes it: after a delay, and at once when the form
 * is left with a change not yet saved.
 * @param delay Milliseconds to wait for the next change, 0 for a control that changes in one act.
 */
export function useAutosave<Value>(
  value: Ref<Value>,
  save: (value: Value) => unknown,
  delay: number,
) {
  let isSaved = true;

  function saveNow() {
    if (!isSaved) {
      isSaved = true;
      save(value.value);
    }
  }

  // The first watch marks the change as it is made, and the second saves it once changes stop.
  const stopMarking = watch(value, () => (isSaved = false), { deep: true, flush: "sync" });
  const stopSaving = watchDebounced(value, saveNow, { debounce: delay, deep: true });

  onScopeDispose(() => {
    stopMarking();
    stopSaving();
    saveNow();
  });
}
