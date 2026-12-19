<script setup lang="ts">
import { defineShortcuts } from "@nuxt/ui/composables";
import { useQueryCache } from "@pinia/colada";
import { computed, onScopeDispose, watchEffect } from "vue";
import { RouterView, useRoute } from "vue-router";

import { listenToAppEvents } from "@/app/events";
import { PAGES } from "@/app/pages";
import { NO_PAGE } from "@/app/router";
import { describeTheme } from "@/app/themes";
import { useCommands } from "@/app/useCommands";
import { FRAME_SETTINGS, useSettings } from "@/app/useSettings";
import { useStartToasts } from "@/app/useStartToasts";
import { IS_MAIN_WINDOW } from "@/app/windows";
import { Service } from "@services/mcp";

import StatusBar from "./StatusBar.vue";
import TitleTooltip from "./TitleTooltip.vue";
import TopBar from "./TopBar.vue";

const route = useRoute();
const { openWorkspace, workspaceId, readSetting } = useSettings();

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
    readSetting(FRAME_SETTINGS.theme, "pmt"),
    readSetting(FRAME_SETTINGS.mode, "dark"),
    openWorkspace.value?.game ?? "",
  );

  root.dataset.theme = theme.block;
  root.dataset.contrast = theme.isHighContrast ? "high" : "normal";
  root.dataset.density = readSetting(FRAME_SETTINGS.density, "default");
  root.classList.toggle("dark", theme.isDark);
  root.style.fontSize = `${readSetting(FRAME_SETTINGS.scale, 100)}%`;
  root.style.setProperty(
    "--panel-text-size",
    `${readSetting(FRAME_SETTINGS.panelTextSize, 13) / 16}rem`,
  );
});

// A shortcut is on only while its command applies.
const { commands, runCommand } = useCommands();
const shortcuts = computed(() =>
  Object.fromEntries(
    commands.value
      .filter((listed) => listed.failure === "")
      .flatMap((listed) =>
        listed.shortcuts.map((keys) => [
          keys,
          { usingInput: true, handler: () => void runCommand(listed.command.id) },
        ]),
      ),
  ),
);
defineShortcuts(shortcuts);
</script>

<template>
  <UApp :tooltip="{ delayDuration: 500 }">
    <div class="flex h-full flex-col">
      <TopBar />
      <main class="min-h-0 flex-1">
        <p v-if="route.name === NO_PAGE" class="p-6 text-dimmed">PMT has no page here.</p>
        <!-- A workspace's pages stay as they were left behind the one shown, and all go with the
             workspace, so that none asks the next one for the last one's names. -->
        <RouterView v-else v-slot="{ Component }">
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
