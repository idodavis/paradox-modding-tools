<script setup lang="ts">
import { useQueryCache } from "@pinia/colada";
import { useEventListener } from "@vueuse/core";
import { computed, onScopeDispose, watchEffect } from "vue";
import { RouterView, useRoute } from "vue-router";

import { writeShortcut } from "@/app/commands";
import { listenToAppEvents } from "@/app/events";
import { PAGES } from "@/app/pages";
import { NO_PAGE } from "@/app/router";
import { describeTheme } from "@/app/themes";
import { useCommands } from "@/app/useCommands";
import { useSettings } from "@/app/useSettings";
import { useStartToasts } from "@/app/useStartToasts";
import { IS_MAIN_WINDOW } from "@/app/windows";
import { SettingKey } from "@services/app";
import { Service } from "@services/mcp";

import StatusBar from "./StatusBar.vue";
import TitleTooltip from "./TitleTooltip.vue";
import TopBar from "./TopBar.vue";

const route = useRoute();
const { openWorkspace, workspaceId, readSetting } = useSettings();

// A page that shows the open workspace is drawn while one is open: between two workspaces it
// would ask Go for what no workspace answers, and keep what it keeps under no workspace's id.
const isPageDrawn = computed(() => {
  const page = PAGES.find((other) => other.name === route.name);

  return !page?.needsWorkspace || workspaceId.value !== "";
});

onScopeDispose(listenToAppEvents(useQueryCache()));

// The main window alone says what PMT has to say, and tells the agents' tools the pages there are.
if (IS_MAIN_WINDOW) {
  useStartToasts();
  void Service.SetPages(
    PAGES.map((page) => ({
      name: page.name,
      title: page.title,
      holds: page.holds,
      help: page.help.map((section) => `${section.heading}: ${section.text}`).join("\n"),
    })),
  );
}

// The look is put on the frontend's root: the theme's block, the mode, the scale as the root's
// font size, and the panels' text size and row density for the lists that read them.
watchEffect(() => {
  const root = document.documentElement;
  const theme = describeTheme(
    readSetting(SettingKey.ThemeSetting, "pmt"),
    readSetting(SettingKey.ModeSetting, "dark"),
    openWorkspace.value?.game ?? "",
  );

  root.dataset.theme = theme.block;
  root.dataset.contrast = theme.isHighContrast ? "high" : "normal";
  root.dataset.density = readSetting(SettingKey.DensitySetting, "default");
  root.classList.toggle("dark", theme.isDark);
  root.style.fontSize = `${readSetting(SettingKey.ScaleSetting, 100)}%`;
  root.style.setProperty(
    "--panel-text-size",
    `${readSetting(SettingKey.PanelTextSizeSetting, 13) / 16}rem`,
  );
});

// A shortcut runs its command while that applies, before what holds the keyboard hears the keys:
// an editor has shortcuts of its own on some of them.
const { commands, runCommand } = useCommands();
useEventListener(
  document,
  "keydown",
  (keyEvent) => {
    const keys = writeShortcut(keyEvent);
    const listed = commands.value.find(
      (other) => other.failure === "" && other.shortcuts.includes(keys),
    );
    if (listed !== undefined) {
      keyEvent.preventDefault();
      keyEvent.stopPropagation();
      void runCommand(listed.command.id);
    }
  },
  { capture: true },
);
</script>

<template>
  <UApp :tooltip="{ delayDuration: 500 }">
    <div class="flex h-full flex-col">
      <TopBar />
      <main class="min-h-0 flex-1">
        <p v-if="route.name === NO_PAGE" class="p-6 text-dimmed">PMT has no page here.</p>
        <!-- A workspace's pages stay as they were left behind the one shown, and all go with the
             workspace, so that none asks the next one for the last one's names. -->
        <RouterView v-else-if="isPageDrawn" v-slot="{ Component }">
          <KeepAlive :key="workspaceId">
            <component :is="Component" />
          </KeepAlive>
        </RouterView>
      </main>
      <StatusBar />
    </div>
    <TitleTooltip />
  </UApp>
</template>
