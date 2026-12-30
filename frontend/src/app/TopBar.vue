<!--
  The top bar of every window: the PMT logo that opens the Library, the workspace switcher and page tabs, search, the
  agent pane's button on a workspace page, the gear menu of Settings and Help, and the window's buttons.
  The main window also reports what the game's error log says about the mods when the launched game closes.
-->
<script setup lang="ts">
import type { ContextMenuItem, DropdownMenuItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { until, useDebounceFn, useElementSize, useEventBus, useEventListener } from "@vueuse/core";
import { Events, System, Window } from "@wailsio/runtime";
import { computed, onScopeDispose, reactive, shallowRef, useTemplateRef, watch } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";

import logoIcon from "@assets/PMT-Logo-Icon.svg?url";
import * as health from "@services/health/service";
import { useSeverities } from "@/components/useSeverities";
import { countDiagnostics, list, plural } from "@/lib/format";
import { reportQuery } from "@/queries/health";
import { gamesQuery, useRescan, workspacesQuery } from "@/queries/workspace";
import { useAgentStore } from "@/stores/agent";
import { useSeenPatch } from "@/stores/patchSeen";
import { gameIcon, useSettingsStore } from "@/stores/settings";
import {
  COMMAND_BUS,
  describeWindow,
  pageWindow,
  POP_OUT_PAGES,
  THIS_WINDOW,
  useWindowsStore,
} from "@/stores/windows";
import { useWorkspaceStore } from "@/stores/workspace";

import { findKbds } from "./commands";
import { homeRoute, isWorkspacePage, listShownTools, PAGES, type WorkspacePage } from "./pages";

const IS_MAIN = THIS_WINDOW === "main";
const ROUND = System.IsLinux();
const SQUARE_BUTTON = "flex w-11.5 items-center justify-center text-toned";
const ROUND_BUTTON =
  "flex size-6 items-center justify-center rounded-full bg-accented text-toned hover:text-highlighted";
// A tab's line on top matches its highlight below, so its icon and label center on the bar's middle.
const TAB =
  "flex items-center gap-1.5 px-2.5 border-y-2 border-transparent text-13 font-medium whitespace-nowrap hover:bg-accented";
const CAPTION = "self-stretch [--wails-draggable:drag]";

const route = useRoute();
const router = useRouter();
const toast = useToast();
const workspace = useWorkspaceStore();
const settings = useSettingsStore();
const windows = useWindowsStore();
const agent = useAgentStore();
const commandBus = useEventBus(COMMAND_BUS);

const { data: workspaces } = useQuery(workspacesQuery);
const { data: games } = useQuery(gamesQuery);
const { findSeverity } = useSeverities();
const { data: report } = useQuery(() => ({
  ...reportQuery(workspace.listModIds()),
  enabled: workspace.isOpen(),
}));

const { isNew: patchIsNew } = useSeenPatch();

/**
 * The dot on the tab of a page that has something new for the user: its color
 * and the words it carries.
 */
const tabDots = computed((): Partial<Record<WorkspacePage, { color: string; title: string }>> => {
  const worst = findSeverity(report.value?.worst);

  return {
    health: worst?.counts
      ? { color: `var(--ui-${worst.color})`, title: `Health found ${worst.label}` }
      : undefined,
    "patch-center": patchIsNew.value
      ? { color: "var(--purple)", title: "A version that touches your mods is new" }
      : undefined,
  };
});

const active = computed(() =>
  workspaces.value?.find((row) => row.record.id === workspace.activeId()),
);
const activeGame = computed(() => active.value?.game?.id ?? "");
const tools = computed(listShownTools);
const activeIcon = computed(() => gameIcon(activeGame.value));
const { mutate: rescan } = useRescan();

if (IS_MAIN)
  onScopeDispose(Events.On("workspace:game-exited", ({ data }) => void announceExit(data)));

const maximized = shallowRef(false);
const checkMaximized = useDebounceFn(
  async () => (maximized.value = await Window.IsMaximised()),
  100,
);
useEventListener(window, "resize", () => void checkMaximized());
void checkMaximized();

// Each glyph is drawn on a 10 by 10 grid.
const windowButtons = computed(() => [
  { region: "minimize", label: "Minimize", glyph: "M0 5.5h10", press: () => Window.Minimise() },
  {
    region: "maximize",
    label: maximized.value ? "Restore" : "Maximize",
    glyph: maximized.value ? "M2.5 2.5V.5h7v7h-2M.5 2.5h7v7h-7z" : "M.5.5h9v9h-9z",
    press: () => Window.ToggleMaximise(),
  },
  { region: "close", label: "Close", glyph: "M.5.5l9 9M9.5.5l-9 9", press: () => Window.Close() },
]);

// Below 1110px at a scale of 100% the bar is compact: that width fits every label, the pop-out button and some space
// to drag the window by.
const bar = useTemplateRef("bar");
const { width } = useElementSize(bar);
const compact = computed(
  () =>
    width.value > 0 &&
    width.value < (1110 * (Number(settings.value("appearance.scale")) || 100)) / 100,
);

/** isPopped reports whether a page is shown in a window of its own. */
const isPopped = (name: WorkspacePage) => !!windows.holderOfPage(name);
/** canPopOut reports whether a page can open in a window of its own. Code stays in the main window. */
const canPopOut = (name: WorkspacePage) => POP_OUT_PAGES.includes(name);

// The full path each page was last shown at, by its path without the query.
const paths = reactive(new Map<string, string>());
watch(
  () => route.fullPath,
  () => paths.set(route.path, route.fullPath),
  { immediate: true },
);

const mode = computed(() =>
  settings.theme().dark
    ? { label: "Switch to light", icon: "i-lucide-sun" }
    : { label: "Switch to dark", icon: "i-lucide-moon" },
);

const gearMenu = computed(
  () =>
    [
      [
        {
          label: "Settings",
          icon: "i-lucide-settings",
          kbds: findKbds("settings.open"),
          onSelect: () => commandBus.emit("settings.open"),
        },
        {
          label: "Theme…",
          icon: "i-lucide-palette",
          onSelect: () => commandBus.emit("settings.open", "appearance.theme"),
        },
        { ...mode.value, onSelect: toggleDark },
        {
          label: "Keyboard shortcuts",
          icon: "i-lucide-keyboard",
          onSelect: () => commandBus.emit("settings.open", "shortcuts"),
        },
      ],
      [
        {
          label: "Help",
          icon: "i-lucide-circle-help",
          kbds: findKbds("help.open"),
          onSelect: () => commandBus.emit("help.open"),
        },
      ],
    ] satisfies DropdownMenuItem[][],
);

// A game's workspaces sit under its name; the open one has a check.
const switcher = computed(
  () =>
    [
      ...(games.value ?? []).flatMap((game) => {
        const rows = (workspaces.value ?? []).filter((row) => row.game?.id === game.id);
        if (!rows.length) return [];

        return [
          [
            { type: "label" as const, label: game.name, slot: "game" as const, game: game.id },
            ...rows.map(({ record }) => {
              const active = record.id === workspace.activeId();

              return {
                label: record.name,
                slot: "workspace" as const,
                active,
                to: resolveLink(record.id),
                class: active ? "ps-8.5 font-medium" : "ps-8.5",
              };
            }),
          ],
        ];
      }),
      [{ label: "New workspace", icon: "i-lucide-plus", to: { name: "wizard" as const } }],
    ] satisfies DropdownMenuItem[][],
);

/** toggleDark switches between light and dark. */
function toggleDark(): void {
  settings.write("appearance.dark", String(!settings.theme().dark));
}

/** resolveLink returns the switcher's link to a workspace, on the page shown now or else home. */
function resolveLink(id: string) {
  const name = route.name;
  if (name && isWorkspacePage(name)) return { name, params: { id } };

  return homeRoute(
    id,
    workspaces.value?.find((row) => row.record.id === id)?.record.homePage ?? "",
  );
}

/** resolveTabLink returns the link of a page's tab: where the page was last shown, or its start if it is shown now. */
function resolveTabLink(name: WorkspacePage) {
  const first = { name, params: { id: workspace.activeId() } };

  return route.name === name ? first : (paths.get(router.resolve(first).path) ?? first);
}

/** tabClass returns the classes of a page's tab. */
function tabClass(isShown: boolean): string[] {
  return [TAB, isShown ? "border-b-primary text-highlighted" : "text-toned hover:text-highlighted"];
}

/** tabMenu returns a tab's context menu. Code stays in the main window. */
function tabMenu(name: WorkspacePage): ContextMenuItem[] {
  if (!canPopOut(name)) return [];
  if (!isPopped(name))
    return [
      { label: "Open in a new window", icon: "i-lucide-app-window", onSelect: () => popOut(name) },
    ];

  return [
    {
      label: "Show window",
      icon: "i-lucide-app-window",
      onSelect: () => windows.showWindow(pageWindow(name)),
    },
    {
      label: "Back into the main window",
      icon: "i-lucide-panel-top-close",
      onSelect: () => void dockPage(name),
    },
  ];
}

/** popOut opens a page in a window of its own and shows another page here, Code if no other tab is free. */
function popOut(name: WorkspacePage): void {
  windows.popOut(pageWindow(name));
  const next = tools.value.find((tool) => tool !== name && !isPopped(tool)) ?? "code";
  if (route.name === name) void router.push({ name: next, params: { id: workspace.activeId() } });
}

/** dockPage closes a page's window and shows the page here as it was last shown. */
async function dockPage(name: WorkspacePage): Promise<void> {
  windows.closeOther(pageWindow(name));
  await until(() => !isPopped(name)).toBe(true, { timeout: 5_000 });
  await router.push(resolveTabLink(name));
}

/** announceExit toasts that the launched game closed. If the game wrote fresher documentation, the toast stays. */
async function announceExit(dumpsFresher: boolean): Promise<void> {
  const install = active.value?.record.install;
  toast.add({
    title: `${active.value?.game?.name ?? "The game"} closed`,
    description: await describeLog(),
    actions: [
      {
        label: "Open the error log",
        icon: "i-lucide-activity",
        onClick: () =>
          void router.push({
            name: "health",
            params: { id: workspace.activeId() },
            query: { view: "log" },
          }),
      },
      ...(dumpsFresher && install
        ? [
            {
              label: "Rescan the install",
              icon: "i-lucide-refresh-cw",
              onClick: () => rescan(install),
            },
          ]
        : []),
    ],
    duration: dumpsFresher ? 0 : undefined,
  });
}

/** describeLog returns what the game's error log says about the mods, or undefined if it cannot be read. */
async function describeLog(): Promise<string | undefined> {
  try {
    const { diagnostics } = await health.ListErrorLog();
    const logged = (diagnostics ?? []).filter((diagnostic) => diagnostic.origin);
    const lines = countDiagnostics(logged);
    if (!lines) return "Your mods logged nothing in the game's error log.";
    const names = list([
      ...new Set(logged.map((diagnostic) => workspace.originName(diagnostic.origin))),
    ]);

    return `${names} logged ${plural(lines, "line")} in the game's error log this run.`;
  } catch {
    return undefined;
  }
}

/** styleButton returns a window button's classes, round on Linux and square on Windows. */
function styleButton(region: string): string[] {
  if (ROUND) return [ROUND_BUTTON];
  const hover =
    region === "close"
      ? "hover:bg-(--window-close) hover:text-white"
      : "hover:bg-accented hover:text-highlighted";

  return [SQUARE_BUTTON, hover];
}
</script>

<template>
  <!-- The bar's line on top matches its line below, and what fills its height reaches over both. -->
  <header
    ref="bar"
    class="flex h-9 shrink-0 items-center gap-3 border-y border-default border-t-transparent bg-muted ps-3.5"
  >
    <!-- The logo opens the Library; another window has no Library, so there it is the logo alone. -->
    <component
      :is="IS_MAIN ? RouterLink : 'span'"
      :to="IS_MAIN ? { name: 'library' } : undefined"
      :aria-label="IS_MAIN ? 'Library' : 'PMT'"
      class="-my-px flex shrink-0 items-center gap-1.5 self-stretch border-y-2 border-transparent px-1 text-13 font-semibold text-highlighted"
      :class="[
        IS_MAIN && 'hover:bg-accented',
        (route.name === 'library' || route.name === 'new-mod' || route.name === 'wizard') &&
          'border-b-primary',
      ]"
      data-art
    >
      <span
        class="size-4.5 bg-secondary"
        :style="{
          maskImage: `url(${logoIcon})`,
          maskRepeat: 'no-repeat',
          maskPosition: 'center',
          maskSize: 'contain',
        }"
      />
      PMT
    </component>
    <span class="mx-1 h-4.5 w-px shrink-0 bg-accented" />

    <template v-if="IS_MAIN">
      <UDropdownMenu
        :items="switcher"
        :content="{ align: 'start' }"
        :ui="{
          content: 'min-w-(--reka-dropdown-menu-trigger-width)',
          label: 'gap-2 pt-2.5 pb-1 text-12 font-semibold text-toned',
        }"
      >
        <template #game-leading="{ item }">
          <img
            :src="gameIcon(item.game)"
            :alt="item.game"
            class="size-4 shrink-0 rounded-sm object-contain"
            data-art
          />
        </template>
        <template #workspace-trailing="{ active: isOpen }">
          <UIcon v-if="isOpen" name="i-lucide-check" class="size-3.5 text-primary" />
        </template>
        <UButton
          size="sm"
          class="w-56 min-w-28 shrink-100 gap-2 ps-1.5 pe-2 text-13"
          trailing-icon="i-lucide-chevron-down"
          :ui="{ trailingIcon: 'text-dimmed' }"
        >
          <img
            v-if="activeIcon"
            :src="activeIcon"
            :alt="activeGame"
            class="size-4.5 shrink-0 rounded-sm object-contain"
            data-art
          />
          <span class="min-w-0 flex-1 truncate text-start">{{
            active?.record.name ?? "Choose a workspace"
          }}</span>
        </UButton>
      </UDropdownMenu>

      <!-- The tabs give way last, after the search bar and the switcher; the window buttons never do. -->
      <nav
        v-if="active"
        class="-my-px ms-1 flex min-w-0 shrink gap-0.5 self-stretch overflow-hidden"
      >
        <UContextMenu
          v-for="name in tools"
          :key="name"
          :items="tabMenu(name)"
          :disabled="!canPopOut(name)"
        >
          <button
            v-if="isPopped(name)"
            type="button"
            :class="tabClass(false)"
            :aria-label="`${PAGES[name].title}, in its own window`"
            @click="windows.showWindow(pageWindow(name))"
          >
            <UIcon :name="PAGES[name].icon" class="size-4" />
            <span v-if="!compact">{{ PAGES[name].title }}</span>
            <UIcon name="i-lucide-app-window" class="size-3.5 text-dimmed" />
          </button>
          <div v-else :class="tabClass(route.name === name)">
            <RouterLink
              :to="resolveTabLink(name)"
              :aria-label="PAGES[name].title"
              class="flex h-full items-center gap-1.5"
            >
              <UIcon :name="PAGES[name].icon" class="size-4" />
              <span v-if="!compact || route.name === name">{{ PAGES[name].title }}</span>
              <span
                v-if="tabDots[name]"
                class="size-1.75 shrink-0 rounded-full"
                :style="{ background: tabDots[name]?.color }"
                :title="tabDots[name]?.title"
              />
            </RouterLink>
            <UTooltip v-if="route.name === name && canPopOut(name)" text="Open in a new window">
              <UButton
                icon="i-lucide-app-window"
                variant="ghost"
                size="xs"
                square
                aria-label="Open in a new window"
                :ui="{ leadingIcon: 'size-3.5' }"
                @click="popOut(name)"
              />
            </UTooltip>
          </div>
        </UContextMenu>
      </nav>
      <span :class="CAPTION" class="min-w-12 grow" @dblclick="Window.ToggleMaximise()" />
    </template>
    <span
      v-else
      :class="CAPTION"
      class="flex min-w-12 grow items-center gap-2 truncate text-13"
      @dblclick="Window.ToggleMaximise()"
    >
      <span class="font-medium text-highlighted">{{ describeWindow(THIS_WINDOW) }}</span>
      <span class="truncate text-dimmed">{{ active?.record.name }}</span>
    </span>
    <!-- Narrowed, the search bar drops its keys, its label and then itself, before any tab gives way. -->
    <span class="@container flex w-64 min-w-0 shrink-1000">
      <button
        type="button"
        aria-label="Search and commands"
        class="flex h-6.5 w-full items-center gap-2 overflow-hidden rounded-md border border-default bg-default px-2 text-12 text-dimmed hover:border-accented hover:text-toned @max-[2rem]:hidden"
        @click="commandBus.emit('palette.open')"
      >
        <UIcon name="i-lucide-search" class="size-3.5 shrink-0" />
        <span class="grow truncate text-start @max-[5rem]:hidden">Search and commands</span>
        <UKbd
          v-for="kbd in findKbds('palette.open')"
          :key="kbd"
          :value="kbd"
          size="sm"
          class="@max-[11rem]:hidden"
        />
      </button>
    </span>
    <span :class="CAPTION" class="min-w-6 grow" @dblclick="Window.ToggleMaximise()" />

    <UTooltip
      v-if="IS_MAIN && route.name && isWorkspacePage(route.name)"
      text="Agent pane"
      :kbds="findKbds('agent.togglePane')"
    >
      <UChip :show="agent.sessions.some(agent.isWaiting)" color="warning" inset size="sm">
        <UButton
          icon="i-lucide-sparkles"
          :variant="agent.isPaneOpen ? 'soft' : 'ghost'"
          size="sm"
          square
          :ui="{ leadingIcon: 'text-secondary' }"
          aria-label="Agent pane"
          @click="agent.togglePane()"
        />
      </UChip>
    </UTooltip>
    <UDropdownMenu :items="gearMenu" :content="{ align: 'end' }">
      <UButton
        icon="i-lucide-settings"
        variant="ghost"
        size="sm"
        square
        aria-label="Settings and help"
      />
    </UDropdownMenu>
    <div class="-my-px flex shrink-0 self-stretch" :class="ROUND && 'items-center gap-2.5 pe-2.5'">
      <button
        v-for="button in windowButtons"
        :key="button.region"
        type="button"
        :aria-label="button.label"
        :class="styleButton(button.region)"
        @click="button.press()"
      >
        <svg
          viewBox="0 0 10 10"
          class="fill-none stroke-current"
          :class="ROUND ? 'size-2 stroke-[1.5]' : 'size-2.5 stroke-1'"
          aria-hidden="true"
        >
          <path :d="button.glyph" />
        </svg>
      </button>
    </div>
  </header>
</template>
