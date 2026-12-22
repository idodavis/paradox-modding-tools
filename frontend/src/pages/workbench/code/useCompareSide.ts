import { useQuery } from "@pinia/colada";
import * as monaco from "monaco-editor/editor/editor.api";
import { computed, nextTick, onScopeDispose, shallowRef, watch } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { formatError } from "@/lib/format";
import { joinPlace } from "@/lib/origin";
import { describeCompareSide } from "@/lib/tabs";
import { gitFileQuery } from "@/queries/git";
import { diskTextQuery, placeQuery } from "@/queries/workspace";
import type { CompareSide } from "@services/app";

import { useOpenModel } from "./useOpenModel";

/**
 * Returns one side of a compare as Monaco's model, undefined until it is read, with why it could
 * not be read, the words that name it and whether it takes no typing.
 * @param side The side, which stays the same one.
 */
export function useCompareSide(side: CompareSide) {
  const { describeOrigin } = useOpenedWorkspace();
  const { data: place } = useQuery(() => placeQuery(side.path));
  const isOpenText = !side.isOnDisk && side.revision === "";
  const openText = useOpenModel(isOpenText ? side.path : "");
  const { state: diskTextState } = useQuery(() => ({
    ...diskTextQuery(side.path),
    enabled: side.isOnDisk,
  }));
  const { state: revisionState } = useQuery(() => ({
    ...gitFileQuery({ path: side.path, revision: side.revision }),
    enabled: side.revision !== "",
  }));
  const diskState = side.revision === "" ? diskTextState : revisionState;

  // The disk's text, and git's, has a model of its own, named apart from the file's and from every
  // other compare's, with the file's name so that Monaco reads it as the same editor language.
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
  // The compare lets go of the model first, which it does once it is taken off the page.
  onScopeDispose(() => void nextTick(() => diskModel.value?.dispose()));

  const model = computed(() => (isOpenText ? openText.model.value : diskModel.value));
  const failure = computed(() => {
    if (isOpenText) {
      return openText.failure.value;
    }

    return diskState.value.status === "error" ? formatError(diskState.value.error) : "";
  });
  const label = computed(() => {
    const found = place.value;
    if (found === undefined || found.origin === "") {
      return side.path;
    }

    return [
      joinPlace(describeOrigin(found.origin).name, found.relativePath),
      describeCompareSide(side),
    ]
      .filter(Boolean)
      .join(", ");
  });
  const isReadOnly = computed(() => !isOpenText || place.value?.readOnlyReason !== "");

  return { model, failure, label, isReadOnly };
}
