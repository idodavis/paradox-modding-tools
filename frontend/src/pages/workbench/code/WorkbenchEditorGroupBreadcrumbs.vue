<script setup lang="ts">
import type { PopoverProps, TreeItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import OriginDot from "@/components/OriginDot.vue";
import { splitPath } from "@/lib/path";
import { makeFileTab } from "@/lib/tabs";
import { useRowHeight } from "@/lib/useRowHeight";
import { fileDefinitionsQuery } from "@/queries/editor";
import type { TextPosition } from "@/queries/editor";
import { folderQuery, placeQuery } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import { SettingKey } from "@services/app";

import { useCaret } from "./useCaret";

const { path, editorGroupId, caretPosition } = defineProps<{
  /** The file the editor group shows. */
  path: string;
  editorGroupId: number;
  /** Where the caret is in the editor group's editor, and undefined while that shows no file. */
  caretPosition: Omit<TextPosition, "version"> | undefined;
}>();

defineSlots<{
  /** What stands at the row's end, after the breadcrumbs. */
  default?: () => unknown;
}>();

const modelsStore = useModelsStore();
const workbenchStore = useWorkbenchStore();
const { openWorkspace, describeOrigin } = useOpenedWorkspace();
const { readSetting } = useSettings();
const { rowHeight } = useRowHeight();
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

  return [describeOrigin(found.origin).name, ...names].map((label, position) => ({
    label,
    folder: holders[position] ?? "",
  }));
});

// The origin's name takes its color where the setting of mod names says so.
const originColor = computed(() => {
  const found = place.value;
  return found === undefined || found.rootFolder === ""
    ? undefined
    : describeOrigin(found.origin).color;
});
const nameColor = computed(
  () => (readSetting<boolean>(SettingKey.ModNamesSetting) && originColor.value) || undefined,
);

// A menu leaves the keyboard where it was, so that no crumb is framed once it closes.
const POPOVER_CONTENT: PopoverProps["content"] = {
  align: "start",
  onCloseAutoFocus: (focusEvent) => focusEvent.preventDefault(),
};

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

/** Opens a file in this editor group, at a range of it where one is given. */
function openFile(openedPath: string, range?: Site["range"]) {
  openPosition.value = undefined;
  void workbenchStore.openTab(makeFileTab(openedPath, true), { range, editorGroup: editorGroupId });
}

// A folder's menu steps into a folder of it, and opens a file.
const listedFolderItems = computed(() =>
  (listedPlaces.value ?? []).map((listed): TreeItem => ({
    id: listed.path,
    label: splitPath(listed.path).name,
    icon: listed.isFolder ? "i-lucide-folder" : "i-lucide-file",
    onSelect: () => {
      if (listed.isFolder) {
        listedFolder.value = listed.path;
      } else {
        openFile(listed.path);
      }
    },
  })),
);

const isFileOpen = computed(
  () => openPosition.value !== undefined && breadcrumbs.value[openPosition.value]?.folder === "",
);
const { data: definitions } = useQuery(() => {
  const text = modelsStore.findText(path);

  return {
    ...fileDefinitionsQuery({ path, version: 0, ...text }),
    enabled: isFileOpen.value && text !== undefined,
  };
});
const listedDefinitions = computed(() =>
  (definitions.value ?? []).map(({ key, site }, position): TreeItem => ({
    id: String(position),
    label: key,
    onSelect: () => openFile(path, site.range),
  })),
);

// The keys of the blocks around the caret stand after the file, the outermost first.
const { caret } = useCaret(() => (caretPosition?.path === path ? caretPosition : undefined));
const blockKeys = computed(() => caret.value?.keys ?? []);
// The keys stand out, and the file where no key follows it.
const lastPathPosition = computed(() =>
  blockKeys.value.length === 0 ? breadcrumbs.value.length - 1 : -1,
);
</script>

<template>
  <div
    class="flex h-7.5 shrink-0 items-center gap-1.5 overflow-hidden bg-(--bg-0) ps-3.5 pe-2 text-12 text-dimmed"
  >
    <OriginDot v-if="originColor !== undefined" :color="originColor" />
    <template v-for="(breadcrumb, position) in breadcrumbs" :key="position">
      <UIcon v-if="position > 0" class="size-3 shrink-0" name="i-lucide-chevron-right" />
      <UPopover
        :content="POPOVER_CONTENT"
        :open="openPosition === position"
        @update:open="setOpen(position, $event)"
      >
        <button
          class="min-w-0 shrink truncate rounded-sm hover:text-highlighted"
          :class="{ 'text-highlighted': position === lastPathPosition }"
          :style="{ color: position === 0 ? nameColor : undefined }"
          type="button"
        >
          {{ breadcrumb.label }}
        </button>
        <template #content>
          <p
            v-if="breadcrumb.folder && listedPlaces?.length === 0"
            class="px-3 py-2 text-12 text-dimmed"
          >
            This folder is empty.
          </p>
          <p
            v-else-if="!breadcrumb.folder && definitions?.length === 0"
            class="px-3 py-2 text-12 text-dimmed"
          >
            This file defines nothing.
          </p>
          <UTree
            v-else
            :key="rowHeight"
            class="max-h-80 w-72 p-1"
            :get-key="(listed) => String(listed.id)"
            :items="breadcrumb.folder ? listedFolderItems : listedDefinitions"
            :ui="{ link: 'text-default' }"
            :virtualize="{ estimateSize: rowHeight }"
          />
        </template>
      </UPopover>
    </template>
    <template v-for="(blockKey, position) in blockKeys" :key="position">
      <UIcon class="size-3 shrink-0" name="i-lucide-chevron-right" />
      <span class="shrink-0 font-mono text-11.5 text-highlighted">{{ blockKey }}</span>
    </template>
    <slot />
  </div>
</template>
