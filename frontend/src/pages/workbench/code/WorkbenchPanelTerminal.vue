<script setup lang="ts">
import type { DropdownMenuItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { computed, ref, useTemplateRef, watch } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { APP_WINDOW_NAME } from "@/app/windows";
import { ORIGIN_VANILLA } from "@/lib/origin";
import { useSavedPixelSize } from "@/lib/splitter";
import { findActivePath } from "@/lib/tabs";
import { layoutQuery } from "@/queries/app";
import { shellsQuery, useCloseShell, useSendFile, useStartShell } from "@/queries/terminal";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import { SettingKey } from "@services/app";

import WorkbenchPanelTerminalShell from "./WorkbenchPanelTerminalShell.vue";

const { isAlone = false } = defineProps<{
  /** Whether the terminal has this app window to itself, with no editors beside it. */
  isAlone?: boolean;
}>();

const emit = defineEmits<{
  /** The user picks a file that a shell's output names. */
  open: [site: Site];
}>();

const workbenchStore = useWorkbenchStore();
const { findSetting } = useSettings();
const { origins: workspaceOrigins, describeOrigin } = useOpenedWorkspace();

// The file the user works in is that of the app window they last worked in where the terminal has
// its own.
const { data: layout } = useQuery(() =>
  layoutQuery(isAlone ? workbenchStore.workedWindow : APP_WINDOW_NAME),
);
const activePath = computed(() => findActivePath(layout.value));

// The shell shown is the one picked, and the newest where that has ended.
const { state: shellsState } = useQuery(shellsQuery);
const { mutateAsync: startShell } = useStartShell();
const { mutate: closeShell } = useCloseShell();
const { mutate: sendFile } = useSendFile();
const pickedId = ref("");
const shells = computed(() => shellsState.value.data ?? []);
const shown = computed(
  () => shells.value.find((shell) => shell.id === pickedId.value) ?? shells.value.at(-1),
);
const listedShells = computed(() =>
  shells.value.map((shell) => ({
    shell,
    folderName: describeOrigin(shell.origin).name || shell.folder,
    menu: [{ label: "Close the shell", onSelect: () => closeShell(shell.id) }],
  })),
);
const canSendFile = computed(() => shown.value !== undefined && activePath.value !== "");

// The terminal that shows a shell tells Go its true size as it opens.
async function start(path: string, origin: string) {
  const shell = await startShell({
    path,
    origin,
    activePath: activePath.value,
    columns: 80,
    rows: 24,
  }).catch(() => undefined);

  if (shell !== undefined) {
    pickedId.value = shell.id;
  }
}

function sendActiveFile() {
  if (shown.value !== undefined) {
    sendFile({ shellId: shown.value.id, path: activePath.value });
  }
}

defineExpose({ canSendFile, sendActiveFile });

// The first time the Terminal shows with no shell running, the default shell starts.
watch(
  () => shellsState.value.status === "success",
  (isReady) => {
    if (!isReady || workbenchStore.hasTerminalShown) {
      return;
    }

    workbenchStore.hasTerminalShown = true;
    if (shells.value.length === 0) {
      void start("", "");
    }
  },
  { immediate: true },
);

// A new shell starts where the file the user works in is. With several folders it asks which.
const origins = computed(() =>
  workspaceOrigins.value
    .filter((origin) => origin !== ORIGIN_VANILLA)
    .map((origin) => ({ origin, name: describeOrigin(origin).name })),
);
const isOpenInShown = ref(false);
// The shell a menu starts takes the keyboard, which the menu would give back to its button.
const MENU_CONTENT = { onCloseAutoFocus: (event: Event) => event.preventDefault() };

function listOpenIn(path: string): DropdownMenuItem[] {
  return [
    { type: "label", label: "Open in" },
    ...origins.value.map(({ origin, name }) => ({
      label: name,
      onSelect: () => void start(path, origin),
    })),
  ];
}

function startNewShell() {
  if (origins.value.length < 2) {
    void start("", "");
  }
}

// The shells this computer has are the choices of the default shell's setting, but its own default,
// which names none.
const installedMenu = computed<DropdownMenuItem[]>(() => {
  const setting = findSetting(SettingKey.ShellSetting);

  return (setting?.choices ?? [])
    .filter((choice) => choice.value !== setting?.default)
    .map((choice) => {
      const path = String(choice.value);

      return origins.value.length > 1
        ? { label: choice.label, children: listOpenIn(path) }
        : { label: choice.label, onSelect: () => void start(path, "") };
    });
});

// The list of shells is as wide as it was left, in pixels, and folds to a rail of icons.
const SHELLS_SIZE = "pmt.app.workbench.shellsSize";
const splitter = useTemplateRef("splitter");
const shellsSize = useSavedPixelSize(splitter, 1, SHELLS_SIZE, 220);
const panes = [
  { id: "shell", slot: "shell" as const, order: 0 },
  {
    id: "shells",
    slot: "shells" as const,
    order: 1,
    sizeUnit: "px" as const,
    defaultSize: shellsSize.size(),
    minSize: 160,
    maxSize: 480,
    collapsible: true,
    collapsedSize: 40,
  },
];
const isListFolded = ref(false);
</script>

<template>
  <USplitter
    ref="splitter"
    class="min-h-0 flex-1"
    :items="panes"
    @collapse="isListFolded = true"
    @dragging="shellsSize.save"
    @expand="isListFolded = false"
    @layout="shellsSize.keep"
  >
    <template #shell>
      <WorkbenchPanelTerminalShell
        v-if="shown"
        :key="shown.id"
        :shell="shown"
        @open="emit('open', $event)"
      />
      <p v-else class="size-full p-3 text-12 text-dimmed">No shell is running.</p>
    </template>
    <template #shells>
      <div
        class="flex size-full min-w-0 flex-col gap-1 overflow-y-auto border-l border-default"
        :class="isListFolded ? 'p-1' : 'p-2'"
      >
        <UContextMenu v-for="listed in listedShells" :key="listed.shell.id" :items="listed.menu">
          <div
            class="flex items-center rounded-md border hover:bg-elevated"
            :class="
              listed.shell.id === shown?.id ? 'border-accented bg-elevated' : 'border-transparent'
            "
          >
            <button
              :aria-pressed="listed.shell.id === shown?.id"
              class="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-start"
              :title="listed.shell.name"
              type="button"
              @click="pickedId = listed.shell.id"
            >
              <UIcon class="size-4 shrink-0 text-dimmed" name="i-lucide-terminal" />
              <span v-if="!isListFolded" class="flex min-w-0 flex-col">
                <span class="truncate text-13 text-highlighted">{{ listed.shell.name }}</span>
                <span class="truncate text-12 text-dimmed">{{ listed.folderName }}</span>
              </span>
            </button>
            <UButton
              v-if="!isListFolded"
              aria-label="Close the shell"
              icon="i-lucide-x"
              size="xs"
              title="Close the shell"
              variant="ghost"
              @click="closeShell(listed.shell.id)"
            />
          </div>
        </UContextMenu>
        <div class="flex items-center">
          <UDropdownMenu
            :content="MENU_CONTENT"
            :items="listOpenIn('')"
            :open="isOpenInShown"
            @update:open="isOpenInShown = $event && origins.length > 1"
          >
            <UButton
              class="min-w-0 flex-1"
              icon="i-lucide-plus"
              :label="isListFolded ? undefined : 'New shell'"
              size="sm"
              title="New shell"
              variant="ghost"
              @click="startNewShell"
            />
          </UDropdownMenu>
          <UDropdownMenu v-if="!isListFolded" :content="MENU_CONTENT" :items="installedMenu">
            <UButton
              aria-label="Start another shell"
              icon="i-lucide-chevron-down"
              size="xs"
              title="Start another shell"
              variant="ghost"
            />
          </UDropdownMenu>
        </div>
      </div>
    </template>
  </USplitter>
</template>
