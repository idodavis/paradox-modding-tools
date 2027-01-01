<script setup lang="ts">
import type { DropdownMenuItem } from "@nuxt/ui";
import { useQuery, useQueryCache } from "@pinia/colada";
import { useLocalStorage } from "@vueuse/core";
import { omit } from "es-toolkit";
import { computed, nextTick, shallowRef, useTemplateRef, watch } from "vue";

import { findCommand } from "@/app/commands";
import { findAppWindow, THIS_ROW, THIS_WINDOW } from "@/app/windows";
import { keepMovedFocus } from "@/lib/focus";
import { plural } from "@/lib/format";
import { EDITOR_QUERY_KEYS } from "@/queries/editor";
import { GIT_QUERY_KEYS } from "@/queries/git";
import { placeQuery, rootsQuery, WORKSPACE_QUERY_KEYS } from "@/queries/workspace";
import { useEditorStore } from "@/stores/editor";
import { useSettingsStore } from "@/stores/settings";
import { useWindowsStore } from "@/stores/windows";
import { ORIGIN_AGENT_FOLDER, useWorkspaceStore, VANILLA } from "@/stores/workspace";
import type { Place } from "@services/workspace/models";

import DefinitionTree from "./DefinitionTree.vue";
import ExplorerTree from "./ExplorerTree.vue";

defineExpose({ reveal });

interface Section {
  /** The name of its app window too, for the two that pop out. */
  id: string;
  title: string;
  /** What stands beside the title in quiet words. */
  detail: string;
  roots: Place[];
  isEmpty: boolean;
  /** What it says while it is empty. One with none is folded then. */
  emptyWords?: string;
  button?: { label: string; icon: string; run: () => void };
}

const FOLDER_WINDOW = "files:";
const MODS = "mods";
const GAME = "game";
/** Whether this app window shows one section alone, as Code whole does not in a window of its own. */
const isAlone = !!THIS_ROW?.part;

const editor = useEditorStore();
const settings = useSettingsStore();
const windows = useWindowsStore();
const workspace = useWorkspaceStore();
const queryCache = useQueryCache();

const isFolder = THIS_WINDOW.startsWith(FOLDER_WINDOW);
const { data: roots } = useQuery(() => ({ ...rootsQuery, enabled: workspace.isOpen() }));
const { data: folder } = useQuery(() => ({
  ...placeQuery(THIS_WINDOW.slice(FOLDER_WINDOW.length)),
  enabled: isFolder && workspace.isOpen(),
}));
const sections = computed(listSections);

/** Lists the three sections, or the one that this app window shows. */
function listSections(): Section[] {
  if (isFolder) {
    const title = windows.describeWindow(THIS_WINDOW);
    const held = folder.value ? [folder.value] : [];

    return [{ id: THIS_WINDOW, title, detail: "", roots: held, isEmpty: false }];
  }

  const all = roots.value ?? [];
  const own = all.filter(({ origin }) => origin !== VANILLA && !workspace.isExternal(origin));
  const external = all.filter(({ origin }) => workspace.isExternal(origin));
  const game = all.filter(({ origin }) => origin === VANILLA);
  const modCount = own.filter(({ origin }) => origin !== ORIGIN_AGENT_FOLDER).length;
  const listed: Section[] = [
    {
      id: MODS,
      title: "Your Mods",
      detail: plural(modCount, "mod"),
      roots: own,
      isEmpty: !modCount,
      emptyWords: "No mods yet. Add one with +.",
      button: {
        label: "Add mods",
        icon: "i-lucide-plus",
        run: () => findCommand("mod.add")?.onSelect?.(),
      },
    },
    {
      id: "external",
      title: "External Mods",
      detail: "read-only",
      roots: external,
      isEmpty: !external.length,
    },
    { id: GAME, title: "Game Files", detail: "read-only", roots: game, isEmpty: false },
  ];

  return listed.filter(({ id }) =>
    isAlone ? id === THIS_WINDOW : id !== GAME || settings.isOn("code.gameFiles"),
  );
}

const folded = useLocalStorage<string[]>("pmt.code.foldedSections", []);

function isOpen({ id, isEmpty, emptyWords }: Section): boolean {
  return isAlone || (!folded.value.includes(id) && (!isEmpty || !!emptyWords));
}

function toggle({ id }: Section): void {
  if (isAlone) return;
  folded.value = folded.value.includes(id)
    ? folded.value.filter((other) => other !== id)
    : [...folded.value, id];
}

function unfold(isSought: (root: Place) => boolean): void {
  const section = sections.value.find((each) => each.roots.some(isSought));
  if (section && !isOpen(section)) toggle(section);
}

function unfoldActive(): void {
  unfold((root) => root.origin === editor.activeFile()?.origin);
}

watch(
  () => editor.activeFile()?.foldedPath,
  () => settings.isOn("code.followFile") && unfoldActive(),
);

const MIN_HEIGHT = 120;
const KEY_STEP = 16;
/** The heights in pixels that the user gave sections by hand. */
const heights = useLocalStorage<Record<string, number>>("pmt.code.sectionHeights", {});
const panes = useTemplateRef("panes");
/** How much taller the sized section is than the pointer's place, while the user holds its line. */
let grip = 0;

/** Finds the section that the line above one sizes: the nearest open one over it. */
function findSized(position: number): Section | undefined {
  return sections.value.slice(0, position).findLast(isOpen);
}

function measure(position: number): number {
  const id = findSized(position)?.id;

  return panes.value?.find((pane) => pane.dataset.section === id)?.offsetHeight ?? 0;
}

function resize(position: number, height: number): void {
  const id = findSized(position)?.id;
  if (id) heights.value = { ...heights.value, [id]: Math.max(MIN_HEIGHT, Math.round(height)) };
}

function hold(event: PointerEvent, position: number): void {
  (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
  grip = measure(position) - event.clientY;
}

function drag(event: PointerEvent, position: number): void {
  if ((event.currentTarget as HTMLElement).hasPointerCapture(event.pointerId))
    resize(position, event.clientY + grip);
}

/** Gives the section over a line the height of its rows again. */
function release(position: number): void {
  heights.value = omit(heights.value, [findSized(position)?.id ?? ""]);
}

/** Finds the height the user gave an open section. Without one, it is as high as its rows. */
function findHeight(section: Section): string | undefined {
  const height = heights.value[section.id];

  return height && isOpen(section) ? `${height}px` : undefined;
}

/** Tells how a section shares the explorer's height. */
function describeShare(section: Section): string {
  if (!isOpen(section)) return "shrink-0";
  if (isAlone || section.id === GAME) return "min-h-30 flex-1";
  if (heights.value[section.id]) return "min-h-30";

  // The mods alone give way where the rows of both are too many.
  return section.id === MODS ? "min-h-8" : "max-h-1/3 shrink-0";
}

const FILES = "files";
const VIEWS = [
  { value: FILES, label: "Files" },
  { value: "definitions", label: "Definitions" },
];
const pickedView = useLocalStorage("pmt.code.explorerView", FILES);
/** The view shown. The window of a folder has its files alone. */
const view = computed({
  get: () => (isFolder ? FILES : pickedView.value),
  set: (value: string | number) => (pickedView.value = String(value)),
});
const trees = useTemplateRef("trees");
const definitionTrees = useTemplateRef("definitionTrees");
const isFiltering = shallowRef(false);
const canAdd = computed(() => sections.value.some((section) => section.roots.some(isWritable)));
const newItems = ["file.new", "file.newFolder"].flatMap((id): DropdownMenuItem[] => {
  const command = findCommand(id);

  return command
    ? [{ label: command.label, icon: command.icon, onSelect: () => add(id === "file.newFolder") }]
    : [];
});

function hasFilter({ id }: Section): boolean {
  return view.value === FILES && (id === MODS || isFolder);
}

function isWritable(root: Place): boolean {
  return !root.readOnly;
}

function add(isDir: boolean): void {
  unfold(isWritable);
  trees.value?.forEach((tree) => tree?.add(isDir));
}

function collapseAll(): void {
  const shown = view.value === FILES ? trees.value : definitionTrees.value;
  shown?.forEach((tree) => tree?.collapseAll());
}

/** Reads what the explorer shows again, for what changed where PMT does not watch. */
async function refresh(): Promise<void> {
  const keys =
    view.value === FILES
      ? [WORKSPACE_QUERY_KEYS.folders(), GIT_QUERY_KEYS.statuses()]
      : [EDITOR_QUERY_KEYS.databases()];
  await Promise.all(keys.map((key) => queryCache.invalidateQueries({ key })));
  if (view.value === FILES) trees.value?.forEach((tree) => tree?.reload());
}

/** Shows the active file in its section, among the files. */
async function reveal(): Promise<void> {
  view.value = FILES;
  unfoldActive();
  await nextTick();
  trees.value?.forEach((tree) => tree?.reveal());
}
</script>

<template>
  <div class="flex min-h-0 min-w-0 flex-1 flex-col">
    <div class="@container/explorer flex h-10 shrink-0 items-center gap-1 px-2">
      <UTabs v-if="!isFolder" v-model="view" :items="VIEWS" :content="false" variant="pill" />
      <span class="grow" />
      <Teleport defer to="#explorer-actions" :disabled="isAlone">
        <UTooltip text="Refresh">
          <UButton
            icon="i-lucide-refresh-cw"
            variant="ghost"
            square
            :ui="{ leadingIcon: 'size-4.5' }"
            aria-label="Refresh"
            @click="refresh"
          />
        </UTooltip>
        <UTooltip text="Collapse all">
          <UButton
            icon="i-lucide-chevrons-down-up"
            variant="ghost"
            square
            :ui="{ leadingIcon: 'size-4.5' }"
            aria-label="Collapse all"
            @click="collapseAll"
          />
        </UTooltip>
      </Teleport>
      <UDropdownMenu
        v-if="canAdd && view === FILES"
        :items="newItems"
        :content="{ align: 'end', onCloseAutoFocus: keepMovedFocus }"
      >
        <UButton
          label="New"
          icon="i-lucide-plus"
          size="sm"
          :ui="{ label: '@max-[14rem]/explorer:hidden' }"
          aria-label="New"
        />
      </UDropdownMenu>
    </div>
    <div v-if="roots?.length" class="flex min-h-0 flex-1 flex-col pb-1">
      <template v-for="(section, position) in sections" :key="section.id">
        <div v-if="position" class="relative h-px shrink-0 bg-(--line-1)">
          <div
            v-if="findSized(position)"
            class="absolute inset-x-0 -top-1 z-10 h-2 cursor-row-resize touch-none hover:bg-primary/40 focus-visible:bg-primary/40"
            role="separator"
            aria-orientation="horizontal"
            :aria-label="`Height of ${findSized(position)?.title}`"
            tabindex="0"
            @pointerdown="hold($event, position)"
            @pointermove="drag($event, position)"
            @dblclick="release(position)"
            @keydown.up.prevent="resize(position, measure(position) - KEY_STEP)"
            @keydown.down.prevent="resize(position, measure(position) + KEY_STEP)"
          />
        </div>
        <section
          ref="panes"
          :data-section="section.id"
          class="flex min-w-0 flex-col overflow-hidden"
          :class="describeShare(section)"
          :style="{ height: findHeight(section) }"
        >
          <div
            class="flex h-8 shrink-0 items-center gap-1 ps-2.5 pe-1 text-13 whitespace-nowrap"
            :class="!isAlone && 'cursor-pointer'"
            @click="toggle(section)"
          >
            <span class="shrink-0 font-bold text-highlighted">{{ section.title }}</span>
            <span class="min-w-0 truncate ps-1 text-11 text-dimmed">{{ section.detail }}</span>
            <span class="grow" />
            <span class="flex shrink-0 items-center gap-0.5" @click.stop>
              <UTooltip v-if="hasFilter(section)" text="Filter files">
                <UButton
                  icon="i-lucide-list-filter"
                  variant="ghost"
                  size="xs"
                  square
                  :color="isFiltering ? 'primary' : 'neutral'"
                  aria-label="Filter files"
                  :aria-pressed="isFiltering"
                  @click="isFiltering = !isFiltering"
                />
              </UTooltip>
              <UTooltip v-if="section.button" :text="section.button.label">
                <UButton
                  :icon="section.button.icon"
                  variant="ghost"
                  size="xs"
                  square
                  :aria-label="section.button.label"
                  @click="section.button.run"
                />
              </UTooltip>
              <UTooltip
                v-if="!isAlone && findAppWindow(section.id) && !section.isEmpty"
                text="Open in its own window"
              >
                <UButton
                  icon="i-lucide-app-window"
                  variant="ghost"
                  size="xs"
                  square
                  aria-label="Open in its own window"
                  @click="windows.popOut(section.id)"
                />
              </UTooltip>
            </span>
            <button
              v-if="!isAlone"
              type="button"
              class="grid size-6 shrink-0 cursor-pointer place-items-center text-dimmed"
              :aria-label="section.title"
              :aria-expanded="isOpen(section)"
            >
              <UIcon
                :name="isOpen(section) ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
                class="size-4"
              />
            </button>
          </div>
          <div
            v-if="!isAlone && windows.isPoppedOut(section.id)"
            v-show="isOpen(section)"
            class="flex flex-col gap-2 px-3 py-1.5 text-12 text-dimmed"
          >
            In its own window.
            <div class="flex gap-1.5">
              <UButton
                label="Bring back"
                size="xs"
                variant="soft"
                @click="windows.closeOther(section.id)"
              />
              <UButton
                label="Show window"
                size="xs"
                variant="ghost"
                @click="windows.showWindow(section.id)"
              />
            </div>
          </div>
          <template v-else>
            <p
              v-if="section.isEmpty && section.emptyWords"
              v-show="isOpen(section)"
              class="px-2.5 py-1 text-12 text-dimmed"
            >
              {{ section.emptyWords }}
            </p>
            <ExplorerTree
              v-show="isOpen(section) && view === FILES"
              ref="trees"
              :filtering="isFiltering && hasFilter(section)"
              :roots="section.roots"
              @update:filtering="isFiltering = $event"
            />
            <DefinitionTree
              v-if="view !== FILES"
              v-show="isOpen(section)"
              ref="definitionTrees"
              :name="section.id"
              :origins="section.roots.map((root) => root.origin)"
              @reveal="reveal"
            />
          </template>
        </section>
      </template>
    </div>
  </div>
</template>
