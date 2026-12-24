<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";
import { useRouter } from "vue-router";

import { APP_WINDOW_NAME, findPartWindow, makePartWindow } from "@/app/windows";
import AppWindowPlaceholder from "@/components/AppWindowPlaceholder.vue";
import { findActivePath } from "@/lib/tabs";
import { appWindowsQuery, layoutQuery, useOpenAppWindow } from "@/queries/app";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";

import WorkbenchWikiPaneLexicon from "./WorkbenchWikiPaneLexicon.vue";
import WorkbenchWikiPanePages from "./WorkbenchWikiPanePages.vue";

const { isAlone = false } = defineProps<{
  /** Whether the pane has this app window to itself, with no editors beside it. */
  isAlone?: boolean;
}>();

const emit = defineEmits<{
  /** The user asked for a site to be shown. */
  open: [site: Site];
  /** The user asked for a file to be shown, by its path. */
  openFile: [path: string];
  /** The user closes the pane, or brings the one alone back into the main window. */
  close: [];
}>();

const router = useRouter();
const workbenchStore = useWorkbenchStore();

// The file the user works in is that of the app window they last worked in where the pane has its
// own.
const { data: layout } = useQuery(() =>
  layoutQuery(isAlone ? workbenchStore.workedWindow : APP_WINDOW_NAME),
);
const activePath = computed(() => findActivePath(layout.value));

const WIKI_TABS = [
  { label: "Pages", value: "pages" },
  { label: "Lexicon", value: "lexicon" },
];

function showWikiTab(value: string | number) {
  workbenchStore.wikiTab = value === "lexicon" ? "lexicon" : "pages";
}

// The pane shows in its own app window while that is open, which brings it back by closing.
const { data: appWindows } = useQuery(appWindowsQuery);
const { mutate: openAppWindow } = useOpenAppWindow();
const isElsewhere = computed(
  () => !isAlone && findPartWindow(appWindows.value ?? [], "wiki") !== undefined,
);

function openOwnWindow() {
  const { fullPath } = router.resolve({
    name: "workbench",
    query: { explorer: "none", alone: "wiki" },
  });

  openAppWindow({ appWindow: makePartWindow("wiki", fullPath) });
}
</script>

<template>
  <section class="flex h-full min-h-0 w-full min-w-0 flex-col border-l border-default bg-default">
    <header class="flex h-9 shrink-0 items-center gap-1 border-b border-default ps-1.5 pe-1.5">
      <UTabs
        :content="false"
        :items="WIKI_TABS"
        :model-value="workbenchStore.wikiTab"
        variant="link"
        @update:model-value="showWikiTab"
      />
      <span class="flex-1" />
      <UButton
        v-if="isAlone"
        icon="i-lucide-app-window"
        label="Back into the main window"
        size="xs"
        variant="ghost"
        @click="emit('close')"
      />
      <template v-else>
        <UButton
          v-if="!isElsewhere"
          aria-label="Open the wiki in its own window"
          icon="i-lucide-app-window"
          size="xs"
          square
          title="Open the wiki in its own window"
          variant="ghost"
          @click="openOwnWindow"
        />
        <UButton
          aria-label="Close the Wiki pane"
          icon="i-lucide-x"
          size="xs"
          square
          title="Close the Wiki pane"
          variant="ghost"
          @click="emit('close')"
        />
      </template>
    </header>
    <AppWindowPlaceholder v-if="isElsewhere" name="wiki" />
    <template v-else>
      <WorkbenchWikiPanePages
        v-show="workbenchStore.wikiTab === 'pages'"
        v-model:picked-title="workbenchStore.wikiTitle"
        :active-path="activePath"
        @open-file="emit('openFile', $event)"
      />
      <WorkbenchWikiPaneLexicon
        v-if="workbenchStore.wikiTab === 'lexicon'"
        v-model:open-key="workbenchStore.lexiconKey"
        @open="emit('open', $event)"
      />
    </template>
  </section>
</template>
