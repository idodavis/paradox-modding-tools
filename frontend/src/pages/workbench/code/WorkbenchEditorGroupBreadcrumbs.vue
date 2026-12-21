<script setup lang="ts">
import type { TreeItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import { useSettings } from "@/app/useSettings";
import { describeOrigin } from "@/lib/origin";
import { splitPath } from "@/lib/path";
import { fileDefinitionsQuery } from "@/queries/editor";
import { folderQuery, placeQuery } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Place } from "@services/workspace";

import { makeFileTab } from "./tabs";
import { useCaret } from "./useCaret";
import type { FilePosition } from "./useCaret";

const { path, editorGroupId, caretPosition } = defineProps<{
  /** The file the editor group shows. */
  path: string;
  editorGroupId: number;
  /** Where the caret is in the editor group's editor, and undefined while that shows no file. */
  caretPosition: FilePosition | undefined;
}>();

const modelsStore = useModelsStore();
const workbenchStore = useWorkbenchStore();
const { openWorkspace } = useSettings();
const { data: place } = useQuery(() => placeQuery(path));

// The file's origin, each folder down to the file, and the file, which has no folder to list. A
// folder's menu lists what the folder holds, and the file's the definitions the file defines.
const breadcrumbs = computed(() => {
  const found = place.value;
  if (found === undefined || openWorkspace.value == null) {
    return [];
  }
  if (found.rootFolder === "") {
    return [{ label: splitPath(path).name, folder: "" }];
  }

  const names = found.relativePath.split("/");
  let folder = path;
  const holders = names.map(() => (folder = splitPath(folder).parent)).reverse();

  return [describeOrigin(openWorkspace.value, found.origin).name, ...names].map(
    (label, position) => ({ label, folder: holders[position] ?? "" }),
  );
});
const originColor = computed(() =>
  place.value && openWorkspace.value && place.value.rootFolder !== ""
    ? describeOrigin(openWorkspace.value, place.value.origin).color
    : undefined,
);

const openPosition = ref<number>();
const listedFolder = ref("");
const { data: listedPlaces } = useQuery(() => ({
  ...folderQuery({
    folder: listedFolder.value,
    options: { noDotFolders: false, noBinaryFiles: false },
  }),
  enabled: listedFolder.value !== "",
}));

function setOpen(position: number, isOpen: boolean) {
  openPosition.value = isOpen ? position : undefined;
  listedFolder.value = isOpen ? (breadcrumbs.value[position]?.folder ?? "") : "";
}

/** A definition the file defines, as a row of the file's menu. */
interface ListedDefinition extends TreeItem {
  id: string;
}

const isFileOpen = computed(
  () => openPosition.value !== undefined && breadcrumbs.value[openPosition.value]?.folder === "",
);
const { data: definitions } = useQuery(() => {
  const version = modelsStore.openModels.get(path)?.textState.version;

  return {
    ...fileDefinitionsQuery({ path, version: version ?? 0 }),
    enabled: isFileOpen.value && version !== undefined,
  };
});
const listedDefinitions = computed(() =>
  (definitions.value ?? []).map(({ key, site }, position): ListedDefinition => ({
    id: String(position),
    label: key,
    onSelect: () => {
      openPosition.value = undefined;
      void workbenchStore.openTab(makeFileTab(path, true), {
        range: site.range,
        editorGroup: editorGroupId,
      });
    },
  })),
);

function findId(listed: ListedDefinition) {
  return listed.id;
}

// The keys of the blocks around the caret stand after the file, the outermost first.
const { caret } = useCaret(() => (caretPosition?.path === path ? caretPosition : undefined));

/** Steps into a folder of the menu, and opens a file of it. */
function pick(picked: Place) {
  if (picked.isFolder) {
    listedFolder.value = picked.path;

    return;
  }

  openPosition.value = undefined;
  void workbenchStore.openTab(makeFileTab(picked.path, true));
}
</script>

<template>
  <div class="flex h-7.5 shrink-0 items-center overflow-hidden px-2.5 text-12 text-dimmed">
    <span
      v-if="originColor !== undefined"
      class="ms-1 size-2 shrink-0 rounded-full bg-accented"
      :style="{ background: originColor }"
    />
    <template v-for="(breadcrumb, position) in breadcrumbs" :key="position">
      <UIcon
        v-if="position > 0"
        class="size-3 shrink-0 text-dimmed"
        name="i-lucide-chevron-right"
      />
      <UPopover :open="openPosition === position" @update:open="setOpen(position, $event)">
        <UButton
          class="min-w-0 px-1 py-0"
          color="neutral"
          :label="breadcrumb.label"
          size="xs"
          variant="ghost"
        />
        <template #content>
          <div v-if="breadcrumb.folder" class="flex max-h-80 w-64 flex-col overflow-y-auto p-1">
            <UButton
              v-for="listed in listedPlaces"
              :key="listed.path"
              class="justify-start"
              color="neutral"
              :label="splitPath(listed.path).name"
              size="xs"
              variant="ghost"
              @click="pick(listed)"
            />
            <p v-if="listedPlaces?.length === 0" class="px-2 py-1 text-12 text-dimmed">
              This folder is empty.
            </p>
          </div>
          <p v-else-if="definitions?.length === 0" class="px-3 py-2 text-12 text-dimmed">
            This file defines nothing.
          </p>
          <UTree
            v-else
            class="max-h-80 w-72 p-1"
            color="neutral"
            :get-key="findId"
            :items="listedDefinitions"
            size="xs"
            virtualize
          />
        </template>
      </UPopover>
    </template>
    <template v-for="(blockKey, position) in caret?.keys ?? []" :key="position">
      <UIcon class="size-3 shrink-0 text-dimmed" name="i-lucide-chevron-right" />
      <span class="shrink-0 px-1 font-mono">{{ blockKey }}</span>
    </template>
  </div>
</template>
