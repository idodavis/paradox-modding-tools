import { useQuery } from "@pinia/colada";
import * as monaco from "monaco-editor/editor/editor.api";
import { computed, nextTick, onScopeDispose, shallowRef, watch } from "vue";

import { useSettings } from "@/app/useSettings";
import { formatError } from "@/lib/format";
import { describeOrigin } from "@/lib/origin";
import { diskTextQuery, placeQuery } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import type { CompareSide } from "@services/app";

/**
 * Returns one side of a compare as Monaco's model, undefined until it is read, with why it could
 * not be read, the words that name it and whether it takes no typing.
 * @param side The side, which stays the same one.
 */
export function useCompareSide(side: CompareSide) {
  const modelsStore = useModelsStore();
  const { openWorkspace } = useSettings();
  const { data: place } = useQuery(() => placeQuery(side.path));
  const { state: diskState } = useQuery(() => ({
    ...diskTextQuery(side.path),
    enabled: side.isOnDisk,
  }));

  // The disk's text has a model of its own, named apart from the file's and from every other
  // compare's, with the file's name so that Monaco reads it as the same editor language.
  const diskModel = shallowRef<monaco.editor.ITextModel>();
  watch(
    () => diskState.value.data,
    (disk) => {
      if (disk === undefined) {
        return;
      }
      if (diskModel.value === undefined) {
        const uri = monaco.Uri.file(side.path).with({
          scheme: "disk",
          fragment: crypto.randomUUID(),
        });

        diskModel.value = monaco.editor.createModel(disk.text, undefined, uri);
      } else if (diskModel.value.getValue() !== disk.text) {
        diskModel.value.setValue(disk.text);
      }
    },
    { immediate: true },
  );

  const sync = side.isOnDisk ? undefined : modelsStore.openModel(side.path);
  onScopeDispose(() => {
    // The compare lets go of the model first, which it does once it is taken off the page.
    void nextTick(() => diskModel.value?.dispose());
    if (sync !== undefined) {
      void modelsStore.closeModel(sync);
    }
  });

  const model = computed(() =>
    sync === undefined ? diskModel.value : modelsStore.openModels.get(sync.path)?.model,
  );
  const failure = computed(() => {
    if (sync !== undefined) {
      return modelsStore.openFailures.get(sync.path) ?? "";
    }

    return diskState.value.status === "error" ? formatError(diskState.value.error) : "";
  });
  const label = computed(() => {
    const found = place.value;
    if (found === undefined || openWorkspace.value == null || found.origin === "") {
      return side.path;
    }

    const origin = describeOrigin(openWorkspace.value, found.origin).name;

    return `${origin} · ${found.relativePath}${side.isOnDisk ? ", on disk" : ""}`;
  });
  const isReadOnly = computed(() => side.isOnDisk || place.value?.readOnlyReason !== "");

  return { model, failure, label, isReadOnly };
}
