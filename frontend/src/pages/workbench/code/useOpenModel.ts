import { computed, onScopeDispose, shallowRef, toValue, watch } from "vue";
import type { MaybeRefOrGetter } from "vue";

import { useMonaco } from "@/app/useMonaco";
import { useModelsStore } from "@/stores/models";
import type { ModelSync } from "@/stores/models";

/**
 * Returns a file's model while the caller lives, with how its text stands to its file and why it
 * could not be opened, each undefined or "" until Go has answered. The model stays the file's own
 * where the file moves.
 * @param path The file's path, and "" for none.
 */
export function useOpenModel(path: MaybeRefOrGetter<string>) {
  // A model takes its language and its colors from Monaco, which is set up first.
  useMonaco();

  const modelsStore = useModelsStore();
  const sync = shallowRef<ModelSync>();

  watch(
    () => toValue(path),
    (newPath) => {
      const left = sync.value;

      sync.value = newPath === "" ? undefined : modelsStore.openModel(newPath);
      if (left !== undefined) {
        void modelsStore.closeModel(left);
      }
    },
    { immediate: true },
  );
  onScopeDispose(() => {
    if (sync.value !== undefined) {
      void modelsStore.closeModel(sync.value);
    }
  });

  const open = computed(() => sync.value && modelsStore.openModels.get(sync.value.path));
  const model = computed(() => open.value?.model);
  const textState = computed(() => open.value?.textState);
  const failure = computed(
    () => (sync.value && modelsStore.openFailures.get(sync.value.path)) ?? "",
  );

  return { model, textState, failure };
}
