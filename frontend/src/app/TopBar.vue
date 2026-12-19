<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { useDebounceFn, useEventListener } from "@vueuse/core";
import { System, Window } from "@wailsio/runtime";
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { findPage, listTabs, PAGES } from "@/app/pages";
import type { Page } from "@/app/pages";
import { findLastAddress, NO_PAGE } from "@/app/router";
import { useCommands } from "@/app/useCommands";
import { FRAME_SETTINGS, useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import { describePageWindow, IS_MAIN_WINDOW } from "@/app/windows";
import logo from "@/assets/PMT-Logo-Icon.svg";
import { findGameIcon } from "@/lib/game";
import { appWindowsQuery, useCloseAppWindow, useOpenAppWindow } from "@/queries/app";
import { gamesQuery } from "@/queries/workspace";

const route = useRoute();
const router = useRouter();
const { commands, runCommand } = useCommands();
const { openWorkspace, workspaceId, readSetting } = useSettings();

const shownPage = computed(() => findPage(route.name));

// The logo opens the first page that needs no workspace, which is the Library.
const startPage = computed(() => PAGES.find((page) => !page.needsWorkspace));

// The workspace switcher lists every workspace under its game's name, and makes a new one.
const { workspacesState, enterWorkspace } = useWorkspaces();
const { data: games } = useQuery(gamesQuery);
const workspaceMenu = computed(() => {
  const ofGames = (games.value ?? [])
    .map((game) => [
      { type: "label" as const, label: game.name, avatar: { src: findGameIcon(game.id) } },
      ...(workspacesState.value.data ?? [])
        .filter((workspace) => workspace.game === game.id)
        .map((workspace) => ({
          type: "checkbox" as const,
          label: workspace.name,
          checked: workspace.id === workspaceId.value,
          onSelect: () => void enterWorkspace(workspace.id),
        })),
    ])
    .filter((items) => items.length > 1);
  const create = {
    label: "New workspace…",
    icon: "i-lucide-plus",
    onSelect: () => void runCommand("workspace.create"),
  };

  return [...ofGames, [create]];
});

// A tab goes back to where its page was last shown. A page in an app window of its own keeps its
// tab, which brings that app window to the front: the router hands its address to Go.
const { data: appWindows } = useQuery(appWindowsQuery);
const { mutateAsync: openAppWindow } = useOpenAppWindow();
const { mutateAsync: closeAppWindow } = useCloseAppWindow();
const tabs = computed(() =>
  openWorkspace.value ? listTabs(readSetting<string[]>(FRAME_SETTINGS.hiddenPages, [])) : [],
);

function findHolder(page: Page) {
  return appWindows.value?.find((appWindow) => appWindow.page === page.name);
}

function showTab(page: Page) {
  return router.push(findLastAddress(page.name, workspaceId.value));
}

async function movePageOut(page: Page) {
  await openAppWindow(describePageWindow(page, findLastAddress(page.name, workspaceId.value)));

  if (shownPage.value === page) {
    const other = tabs.value.find((tab) => tab !== page);

    await (other ? showTab(other) : router.push({ name: NO_PAGE, params: { address: [] } }));
  }
}

async function movePageBack(page: Page, holderName: string) {
  await closeAppWindow(holderName);
  await showTab(page);
}

function listTabMenu(page: Page) {
  const holder = findHolder(page);

  return holder === undefined
    ? [{ label: "Open in a new window", onSelect: () => void movePageOut(page) }]
    : [
        { label: "Show window", onSelect: () => void showTab(page) },
        {
          label: "Back into the main window",
          onSelect: () => void movePageBack(page, holder.name),
        },
      ];
}

const searchKeys = computed(() =>
  commands.value
    .find((listed) => listed.command.id === "palette.open")
    ?.shortcuts.at(0)
    ?.split("_"),
);

// The gear's menu is commands, each with its own label and icon.
const GEAR_COMMANDS = [
  "settings.open",
  "settings.theme",
  "settings.mode",
  "settings.shortcuts",
  "help.open",
];
const gearMenu = computed(() =>
  commands.value
    .filter((listed) => GEAR_COMMANDS.includes(listed.command.id))
    .map((listed) => ({
      label: listed.command.label,
      icon: listed.command.icon,
      kbds: listed.shortcuts.at(0)?.split("_"),
      onSelect: () => void runCommand(listed.command.id),
    })),
);

// The window's own buttons are square and as high as the bar on Windows, and round on Linux.
const IS_SQUARE = System.IsWindows();
const isMaximised = ref(false);
const readMaximised = useDebounceFn(async () => {
  isMaximised.value = await Window.IsMaximised();
}, 100);
const windowButtons = computed(() => [
  { label: "Minimize", icon: "i-lucide-minus", run: () => Window.Minimise() },
  {
    label: isMaximised.value ? "Restore" : "Maximize",
    icon: isMaximised.value ? "i-lucide-copy" : "i-lucide-square",
    run: () => Window.ToggleMaximise(),
  },
  { label: "Close", icon: "i-lucide-x", run: () => Window.Close() },
]);

void readMaximised();
useEventListener(window, "resize", () => void readMaximised());
</script>

<template>
  <!-- Narrowed, the bar gives way by how much each part may shrink: the search first, its keys
       before its words, then the workspace switcher down to half its width, then the tabs, which
       drop their words. A stretch to drag the window by always stays. Narrower than all of that,
       the bar is cut off before the window's buttons, which never give way. -->
  <header class="@container/bar flex h-11 shrink-0 border-b border-default bg-muted">
    <div class="flex min-w-0 flex-1 items-center gap-1.5 overflow-hidden pr-1.5 pl-2">
      <UButton
        class="shrink-0"
        :disabled="!IS_MAIN_WINDOW || startPage === undefined"
        :label="IS_MAIN_WINDOW ? 'PMT' : undefined"
        :to="startPage && { name: startPage.name }"
        variant="ghost"
      >
        <template #leading>
          <img alt="" class="size-5" :src="logo" />
        </template>
      </UButton>

      <template v-if="IS_MAIN_WINDOW">
        <UDropdownMenu
          :content="{ align: 'start' }"
          :items="workspaceMenu"
          :ui="{ content: 'min-w-(--reka-dropdown-menu-trigger-width)' }"
        >
          <UButton class="w-56 min-w-28 shrink-100" trailing-icon="i-lucide-chevron-down">
            <img
              v-if="openWorkspace"
              alt=""
              class="size-4 shrink-0"
              :src="findGameIcon(openWorkspace.game)"
            />
            <span class="min-w-0 flex-1 truncate text-start">
              {{ openWorkspace?.name ?? "Choose a workspace" }}
            </span>
          </UButton>
        </UDropdownMenu>

        <nav class="flex min-w-0 shrink items-center gap-0.5 overflow-hidden">
          <UContextMenu v-for="tab in tabs" :key="tab.name" :items="listTabMenu(tab)">
            <UButton
              :class="tab === shownPage ? 'bg-accented text-highlighted' : ''"
              :icon="tab.icon"
              :title="findHolder(tab) ? `${tab.title}, in a window of its own` : tab.title"
              :trailing-icon="findHolder(tab) ? 'i-lucide-app-window' : undefined"
              variant="ghost"
              @click="showTab(tab)"
            >
              <span :class="tab === shownPage ? '' : '@max-[69rem]/bar:hidden'">{{
                tab.title
              }}</span>
            </UButton>
          </UContextMenu>
        </nav>
      </template>
      <p v-else class="min-w-0 truncate text-highlighted">
        {{ shownPage?.title }}
        <span class="text-dimmed">{{ openWorkspace?.name }}</span>
      </p>

      <span
        class="min-w-12 grow self-stretch [--wails-draggable:drag]"
        @dblclick="Window.ToggleMaximise()"
      />
      <span class="@container flex w-64 min-w-7 shrink-1000">
        <UButton
          aria-label="Search and commands"
          class="w-full justify-start overflow-hidden text-dimmed"
          icon="i-lucide-search"
          size="sm"
          @click="runCommand('palette.open')"
        >
          <span class="grow truncate text-start @max-[5rem]:hidden">Search and commands</span>
          <span class="flex gap-0.5 @max-[11rem]:hidden">
            <UKbd v-for="key in searchKeys" :key="key" :value="key" />
          </span>
        </UButton>
      </span>
      <span
        class="min-w-6 grow self-stretch [--wails-draggable:drag]"
        @dblclick="Window.ToggleMaximise()"
      />

      <UDropdownMenu :content="{ align: 'end' }" :items="gearMenu">
        <UButton
          aria-label="Settings and help"
          class="shrink-0"
          icon="i-lucide-settings"
          square
          variant="ghost"
        />
      </UDropdownMenu>
    </div>

    <div class="flex shrink-0" :class="IS_SQUARE ? '' : 'items-center gap-2 pr-2'">
      <button
        v-for="windowButton in windowButtons"
        :key="windowButton.label"
        :aria-label="windowButton.label"
        class="flex items-center justify-center text-toned"
        :class="[
          IS_SQUARE ? 'w-11.5' : 'size-6 rounded-full bg-accented',
          windowButton.label === 'Close'
            ? 'hover:bg-(--window-close) hover:text-white'
            : 'hover:bg-accented hover:text-highlighted',
        ]"
        type="button"
        @click="windowButton.run()"
      >
        <UIcon class="size-3.5" :name="windowButton.icon" />
      </button>
    </div>
  </header>
</template>
