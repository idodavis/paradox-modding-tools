<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { useDebounceFn, useEventListener } from "@vueuse/core";
import { System, Window } from "@wailsio/runtime";
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { findPage, listTabs, PAGES } from "@/app/pages";
import type { Page } from "@/app/pages";
import { findLastAddress } from "@/app/router";
import { describeTheme } from "@/app/themes";
import { useCommands } from "@/app/useCommands";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import { findOwnWindow, IS_MAIN_WINDOW, makePageWindow } from "@/app/windows";
import logo from "@/assets/PMT-SquareIcon-Mint.png";
import { findGameIcon } from "@/lib/game";
import { appWindowsQuery, useCloseAppWindow, useOpenAppWindow } from "@/queries/app";
import { gamesQuery } from "@/queries/workspace";
import { SettingKey } from "@services/app";

const route = useRoute();
const router = useRouter();
const { findCommand, listMenuItems, runCommand } = useCommands();
const { readSetting } = useSettings();
const { openWorkspace, workspaceId } = useOpenedWorkspace();

const shownPage = computed(() => findPage(route.name));

// The workspace switcher lists the workspaces under their games, and makes a new one.
const { workspacesState, enterWorkspace } = useWorkspaces();
const { data: games } = useQuery(gamesQuery);
const workspaceMenu = computed(() => {
  const byGame = Map.groupBy(workspacesState.value.data ?? [], (workspace) => workspace.game);
  const gameGroups = (games.value ?? [])
    .filter((game) => byGame.has(game.id))
    .map((game) => [
      {
        type: "label" as const,
        label: game.name,
        avatar: { src: findGameIcon(game.id), class: "rounded-sm bg-transparent" },
      },
      ...(byGame.get(game.id) ?? []).map((workspace) => ({
        type: "checkbox" as const,
        label: workspace.name,
        class: "ps-8",
        checked: workspace.id === workspaceId.value,
        onSelect: () => void enterWorkspace(workspace.id),
      })),
    ]);

  return [...gameGroups, listMenuItems(["workspace.create"])];
});

// A tab goes back to where its page was last shown. A page in an app window of its own keeps its
// tab, which brings that app window to the front: the router hands its address to Go.
const { data: appWindows } = useQuery(appWindowsQuery);
const { mutateAsync: openAppWindow } = useOpenAppWindow();
const { mutateAsync: closeAppWindow } = useCloseAppWindow();
const tabs = computed(() =>
  openWorkspace.value ? listTabs(readSetting<string[]>(SettingKey.PagesSetting)) : [],
);

// An app window beside the main one is titled as it was named when it opened.
const ownWindow = computed(() => findOwnWindow(appWindows.value));

function findHolder(page: Page) {
  return appWindows.value?.find((appWindow) => appWindow.page === page.name);
}

function showTab(page: Page) {
  return router.push(findLastAddress(page.name, workspaceId.value));
}

// The page moved out leaves its place to another tab, or to the first page where it has none.
async function movePageOut(page: Page) {
  await openAppWindow({
    appWindow: makePageWindow(page, findLastAddress(page.name, workspaceId.value)),
  });

  if (shownPage.value === page) {
    const other = tabs.value.find((tab) => tab !== page);

    await (other ? showTab(other) : router.push({ name: PAGES[0].name }));
  }
}

async function movePageBack(page: Page, holderName: string) {
  await closeAppWindow(holderName);
  await showTab(page);
}

function listTabMenu(page: Page) {
  const holder = findHolder(page);

  return holder === undefined
    ? [
        {
          label: "Open in a new app window",
          icon: "i-lucide-app-window",
          onSelect: () => void movePageOut(page),
        },
      ]
    : [
        {
          label: "Show its app window",
          icon: "i-lucide-app-window",
          onSelect: () => void showTab(page),
        },
        {
          label: "Back into the main app window",
          icon: "i-lucide-undo-2",
          onSelect: () => void movePageBack(page, holder.name),
        },
      ];
}

const searchShortcut = computed(() => findCommand("palette.open")?.kbds.at(0));

// The gear's menu is commands, and Help apart under a rule. The switch of the mode names the mode
// it goes to.
const gearMenu = computed(() => {
  const { isDark } = describeTheme(
    readSetting<string>(SettingKey.ThemeSetting),
    readSetting<string>(SettingKey.ModeSetting),
    "",
  );
  const [settings, theme, mode, shortcuts] = listMenuItems([
    "settings.open",
    "settings.theme",
    "settings.mode",
    "settings.shortcuts",
  ]);

  return [
    [
      settings,
      theme,
      isDark
        ? { ...mode, label: "Switch to light", icon: "i-lucide-sun" }
        : { ...mode, label: "Switch to dark", icon: "i-lucide-moon" },
      shortcuts,
    ],
    listMenuItems(["help.open"]),
  ];
});

// The window's own buttons are square and as high as the bar on Windows, and round on Linux. Each
// is a thin glyph drawn in a square of ten, lit on hover, Close in its own red.
const IS_SQUARE = System.IsWindows();
const isMaximised = ref(false);
const readMaximised = useDebounceFn(async () => {
  isMaximised.value = await Window.IsMaximised();
}, 100);
const windowButtons = computed(() => [
  {
    label: "Minimize",
    glyph: "M0 5.5h10",
    hover: "hover:bg-accented hover:text-highlighted",
    run: () => Window.Minimise(),
  },
  {
    label: isMaximised.value ? "Restore" : "Maximize",
    glyph: isMaximised.value ? "M2.5 2.5v-2h7v7h-2M.5 2.5h7v7h-7z" : "M.5.5h9v9h-9z",
    hover: "hover:bg-accented hover:text-highlighted",
    run: () => Window.ToggleMaximise(),
  },
  {
    label: "Close",
    glyph: "M.5.5l9 9M9.5.5l-9 9",
    hover: "hover:bg-(--window-close) hover:text-white",
    run: () => Window.Close(),
  },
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
    <div class="flex min-w-0 flex-1 items-center gap-3 overflow-hidden pr-1.5 pl-3.5">
      <UButton
        class="shrink-0 font-semibold text-highlighted"
        :disabled="!IS_MAIN_WINDOW"
        :label="IS_MAIN_WINDOW ? 'PMT' : undefined"
        :to="{ name: PAGES[0].name }"
        variant="ghost"
      >
        <template #leading>
          <img alt="" class="size-5 rounded-chip" :src="logo" />
        </template>
      </UButton>

      <template v-if="IS_MAIN_WINDOW">
        <UDropdownMenu
          :content="{ align: 'start' }"
          :items="workspaceMenu"
          :ui="{ content: 'min-w-(--reka-dropdown-menu-trigger-width)' }"
        >
          <UButton class="w-56 min-w-28 shrink-100" size="sm" trailing-icon="i-lucide-chevron-down">
            <img
              v-if="openWorkspace"
              alt=""
              class="size-4.5 shrink-0"
              :src="findGameIcon(openWorkspace.game)"
            />
            <span class="min-w-0 flex-1 truncate text-start">
              {{ openWorkspace?.name ?? "Select a workspace" }}
            </span>
          </UButton>
        </UDropdownMenu>

        <nav class="flex min-w-0 shrink gap-0.5 self-stretch overflow-hidden">
          <UContextMenu v-for="tab in tabs" :key="tab.name" :items="listTabMenu(tab)">
            <UButton
              class="h-full shrink-0 rounded-none border-b-2 border-transparent hover:bg-transparent"
              :class="{ 'border-primary text-highlighted': tab === shownPage }"
              :icon="tab.icon"
              :title="findHolder(tab) ? `${tab.title}, in an app window of its own` : tab.title"
              :trailing-icon="findHolder(tab) ? 'i-lucide-app-window' : undefined"
              variant="ghost"
              @click="showTab(tab)"
            >
              <span class="@max-[69rem]/bar:hidden">{{ tab.title }}</span>
            </UButton>
          </UContextMenu>
        </nav>
      </template>
      <p v-else class="min-w-0 truncate text-highlighted">
        {{ ownWindow?.title ?? shownPage?.title }}
        <span class="text-dimmed">{{ openWorkspace?.name }}</span>
      </p>

      <span
        class="min-w-12 grow self-stretch [--wails-draggable:drag]"
        @dblclick="Window.ToggleMaximise()"
      />
      <span class="@container flex w-45 min-w-7 shrink-1000">
        <UButton
          aria-label="Search"
          class="w-full justify-start overflow-hidden bg-default text-dimmed hover:bg-accented"
          icon="i-lucide-search"
          size="sm"
          @click="runCommand('palette.open')"
        >
          <span class="grow truncate text-start @max-[5rem]:hidden">Search</span>
          <UKbd class="@max-[11rem]:hidden" :value="searchShortcut" />
        </UButton>
      </span>

      <UDropdownMenu :content="{ align: 'end' }" :items="gearMenu">
        <UButton
          aria-label="Settings and help"
          class="shrink-0"
          icon="i-lucide-sliders-horizontal"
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
        :class="[IS_SQUARE ? 'w-11.5' : 'size-6 rounded-full bg-accented', windowButton.hover]"
        type="button"
        @click="windowButton.run()"
      >
        <svg class="size-2.5 fill-none stroke-current stroke-1" viewBox="0 0 10 10">
          <path :d="windowButton.glyph" />
        </svg>
      </button>
    </div>
  </header>
</template>
