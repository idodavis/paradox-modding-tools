<script setup lang="ts">
import { useQuery, useQueryCache } from "@pinia/colada";
import { useEventListener } from "@vueuse/core";
import { computed, onScopeDispose, watchEffect } from "vue";
import { RouterView, useRoute } from "vue-router";

import { toShortcut } from "@/app/commands";
import { listenToAppEvents } from "@/app/events";
import { findPage, PAGES } from "@/app/pages";
import { describeTheme } from "@/app/themes";
import { useCommands } from "@/app/useCommands";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { useStartToasts } from "@/app/useStartToasts";
import { IS_MAIN_WINDOW } from "@/app/windows";
import { gamesQuery } from "@/queries/workspace";
import { SettingKey } from "@services/app";
import { Service } from "@services/mcp";

import StatusBar from "./StatusBar.vue";
import TitleTooltip from "./TitleTooltip.vue";
import TopBar from "./TopBar.vue";

const route = useRoute();
const { readSetting } = useSettings();
const { openWorkspace, workspaceId } = useOpenedWorkspace();

// A page that shows the open workspace is drawn while one is open: between two workspaces it
// would ask Go for what no workspace answers, and keep what it keeps under no workspace's id.
const isPageDrawn = computed(
  () => !findPage(route.name)?.needsWorkspace || workspaceId.value !== "",
);

// A dialog that opens puts the keyboard on itself and not on its first button, which would be
// drawn lit as though the user had gone to it.
const THEMED_PROPS = { modal: { content: { onOpenAutoFocus: focusDialog } } };

function focusDialog(event: Event) {
  event.preventDefault();
  (event.target as HTMLElement).focus();
}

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
// font size, the panels' text size and row density for the lists that read them, and the open
// game's interface color, which "" takes away while no game is open.
const { data: games } = useQuery(gamesQuery);
watchEffect(() => {
  const root = document.documentElement;
  const game = games.value?.find((other) => other.id === openWorkspace.value?.game);
  const theme = describeTheme(
    readSetting<string>(SettingKey.ThemeSetting),
    readSetting<string>(SettingKey.ModeSetting),
    openWorkspace.value?.game ?? "",
  );

  root.dataset.theme = theme.block;
  root.dataset.contrast = theme.isHighContrast ? "high" : "normal";
  root.dataset.density = readSetting<string>(SettingKey.DensitySetting);
  root.classList.toggle("dark", theme.isDark);
  root.style.fontSize = `${readSetting<number>(SettingKey.ScaleSetting)}%`;
  root.style.setProperty(
    "--panel-text-size",
    `${readSetting<number>(SettingKey.PanelTextSizeSetting) / 16}rem`,
  );
  root.style.setProperty("--game-interface", game?.interfaceColor ?? "");
});

// A shortcut runs its command while that applies, before what holds the keyboard hears the keys:
// an editor has shortcuts of its own on some of them. A dialog keeps every key, and a shell all
// but those of the commands that run from one. In a text box the editor's own do nothing, and the
// webview, which goes back a page at Alt and the left arrow, does not hear them either.
const { commands, runCommand } = useCommands();
useEventListener(
  document,
  "keydown",
  (keyEvent) => {
    const holder = keyEvent.target as Element;
    const keys = toShortcut(keyEvent);
    const listed = commands.value.find(
      (other) => other.failure === "" && other.shortcuts.includes(keys),
    );
    const isKept =
      holder.closest("[role=dialog][data-state]") !== null ||
      (holder.closest(".xterm") !== null && !listed?.command.runsFromShell);
    if (listed === undefined || isKept) {
      return;
    }

    keyEvent.preventDefault();
    keyEvent.stopPropagation();
    // Monaco types into a text box of its own, which is the editor.
    const isInTextBox = holder.matches("input, textarea") && !holder.closest(".monaco-editor");
    if (!(isInTextBox && listed.command.isOfEditor)) {
      void runCommand(listed.command.id);
    }
  },
  { capture: true },
);
</script>

<template>
  <UTheme :props="THEMED_PROPS">
    <UApp :tooltip="{ delayDuration: 500 }">
      <div class="flex h-full flex-col">
        <TopBar />
        <main class="min-h-0 flex-1">
          <!-- A workspace's pages stay as they were left behind the one shown, and all go with the
               workspace, so that none asks the next one for the last one's names. -->
          <RouterView v-if="isPageDrawn" v-slot="{ Component }">
            <KeepAlive :key="workspaceId">
              <component :is="Component" />
            </KeepAlive>
          </RouterView>
        </main>
        <StatusBar />
      </div>
      <TitleTooltip />
    </UApp>
  </UTheme>
</template>
