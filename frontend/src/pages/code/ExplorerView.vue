<script setup lang="ts">
import type { DropdownMenuItem, SplitterItem } from "@nuxt/ui";
import { useQuery, useQueryCache } from "@pinia/colada";
import { useElementSize, useLocalStorage } from "@vueuse/core";
import { clamp, sum } from "es-toolkit";
import { computed, nextTick, ref, shallowRef, useTemplateRef, watch } from "vue";

import { findCommand } from "@/app/commands";
import { findAppWindow, THIS_ROW, THIS_WINDOW } from "@/app/windows";
import { keepMovedFocus } from "@/lib/focus";
import { plural } from "@/lib/format";
import type { Splitter } from "@/lib/splitter";
import { EDITOR_QUERY_KEYS } from "@/queries/editor";
import { GIT_QUERY_KEYS } from "@/queries/git";
import { placeQuery, rootsQuery, WORKSPACE_QUERY_KEYS } from "@/queries/workspace";
import { useEditorStore } from "@/stores/editor";
import { useSettingsStore } from "@/stores/settings";
import { useWindowsStore } from "@/stores/windows";
import { useWorkspaceStore, VANILLA } from "@/stores/workspace";
import type { Place } from "@services/workspace/models";

import DefinitionTree from "./DefinitionTree.vue";
import ExplorerTree from "./ExplorerTree.vue";

const { shown } = defineProps<{
  /** Whether it is in view, as it is not behind another view or page. */
  shown: boolean;
}>();
defineExpose({ reveal, turnAll });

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
const FOLDERS = "folders";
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

/** Lists the four sections, or the one that this app window shows. */
function listSections(): Section[] {
  if (isFolder) {
    const title = windows.describeWindow(THIS_WINDOW);
    // The folder may have left the workspace.
    const held = folder.value?.root ? [folder.value] : [];

    return [{ id: THIS_WINDOW, title, detail: "", roots: held, isEmpty: false }];
  }

  const all = roots.value ?? [];
  const game = all.filter(({ origin }) => origin === VANILLA);
  const external = all.filter(({ origin }) => workspace.isExternal(origin));
  const plain = all.filter(({ origin }) => workspace.isPlainFolder(origin));
  const own = all.filter(
    ({ origin }) => workspace.listModIds().includes(origin) && !workspace.isExternal(origin),
  );
  const listed: Section[] = [
    {
      id: MODS,
      title: "Your Mods",
      detail: plural(own.length, "mod"),
      roots: own,
      isEmpty: !own.length,
      emptyWords: "No mods yet. Add one with +.",
      button: makeButton("mod.add"),
    },
    {
      id: "external",
      title: "External Mods",
      detail: "read-only",
      roots: external,
      isEmpty: !external.length,
    },
    {
      id: FOLDERS,
      title: "Folders",
      detail: plural(plain.length, "folder"),
      roots: plain,
      isEmpty: !plain.length,
      emptyWords: "No folders yet. Add one with +.",
      button: makeButton("folder.add"),
    },
    { id: GAME, title: "Game Files", detail: "read-only", roots: game, isEmpty: false },
  ];

  return listed.filter(({ id }) =>
    isAlone ? id === THIS_WINDOW : id !== GAME || settings.isOn("code.gameFiles"),
  );
}

/** Makes the button at a section's head that runs a command. */
function makeButton(id: string): Section["button"] {
  const command = findCommand(id);

  return {
    label: command?.label ?? "",
    icon: "i-lucide-plus",
    run: () => command?.onSelect?.(new Event("select")),
  };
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

/** Tells whether the view has a section. The game defines nothing in the folders that are no mods. */
function isShown({ id }: Section): boolean {
  return id !== FOLDERS || view.value === FILES;
}

const folded = useLocalStorage<string[]>("pmt.code.foldedSections", []);

function isOpen(section: Section): boolean {
  if (isAlone) return true;
  if (!isShown(section) || folded.value.includes(section.id)) return false;

  return !section.isEmpty || !!section.emptyWords;
}

/** Opens a section, or folds it to its header. */
function turn(id: string, open: boolean): void {
  if (isAlone || folded.value.includes(id) !== open) return;
  folded.value = open ? folded.value.filter((other) => other !== id) : [...folded.value, id];
}

/** Does what a key does on a section's header, as the arrows, Enter and Space. */
function pressHeaderKey(event: KeyboardEvent, section: Section): void {
  const header = event.currentTarget as HTMLElement;
  const headers = [...(splitter.value?.$el?.querySelectorAll<HTMLElement>("[data-header]") ?? [])];
  const moveTo = (step: number) =>
    headers[clamp(headers.indexOf(header) + step, 0, headers.length - 1)]?.focus();
  const acts: Partial<Record<string, () => void>> = {
    Enter: () => turn(section.id, !isOpen(section)),
    " ": () => turn(section.id, !isOpen(section)),
    ArrowLeft: () => turn(section.id, false),
    ArrowRight: () => turn(section.id, true),
    ArrowUp: () => moveTo(-1),
    ArrowDown: () => moveTo(1),
  };
  const act = acts[event.key];
  if (event.target !== header || !act) return;
  event.preventDefault();
  act();
}

/** Finds the section that has the active file. */
function findActive(): Section | undefined {
  const origin = editor.activeFile()?.origin;

  return sections.value.find((section) => section.roots.some((root) => root.origin === origin));
}

/** The id of the section that has the active file or the keyboard's focus, whichever was later. */
const current = shallowRef("");
watch(
  () => editor.activeFile()?.foldedPath,
  () => {
    current.value = findActive()?.id ?? "";
    if (settings.isOn("code.followFile")) turn(current.value, true);
  },
);

const HEADER = 2; // in rem
const EMPTY = 4; // in rem, a header and a line of words
const ELSEWHERE = 5.75; // in rem, a header, a line of words and a row of buttons
const MIN_BODY = 120;
/** Puts the line under a hidden section off the page. With no box it would be grabbed at the page's corner. */
const HIDDEN_LINE = "[.hidden+&]:fixed [.hidden+&]:-top-10";
const splitter = useTemplateRef<Splitter>("splitter");
/** The share of the explorer's height that the user last gave each section, by its id. */
const shares = useLocalStorage<Record<string, number>>("pmt.code.sectionShares", {});
/** The sections that share the height that the others leave. */
const sized = computed(() =>
  sections.value.filter((section) => findFixedHeight(section) === undefined).map(({ id }) => id),
);
const panes = computed(() =>
  sections.value.map((section, order) => {
    const fixed = findFixedHeight(section);
    const pixels = settings.toPixels(fixed ?? HEADER);

    return {
      id: section.id,
      slot: "section" as const,
      section,
      order,
      sizeUnit: "px" as const,
      minSize: fixed === undefined ? pixels + MIN_BODY : pixels,
      maxSize: fixed === undefined ? undefined : pixels,
      // The splitter would share what is left when all are folded.
      class: fixed === undefined ? undefined : fixed ? "flex-none!" : "hidden",
    } satisfies SplitterItem & { section: Section };
  }),
);

/** Finds the height in rem of a section that has no rows to share the height for, as a folded one. */
function findFixedHeight(section: Section): number | undefined {
  if (isAlone) return undefined;
  if (!isShown(section)) return 0;
  if (!isOpen(section)) return HEADER;
  if (windows.isPoppedOut(section.id)) return ELSEWHERE;

  return section.isEmpty ? EMPTY : undefined;
}

/** The heights in pixels that the splitter reported last, in the order of the sections. */
let reported: number[] = [];
/** Whether the splitter has yet to be given the heights, as after a section was opened or folded. */
let isGiving = true;

/** Keeps the shares of the sections whose height the user changed. */
function report(sizes: number[]): void {
  const before = reported;
  reported = sizes;
  const total = sum(sizes);
  // A window that gets lower or higher changes no share.
  if (isGiving || Math.abs(total - sum(before)) > 0.1) return;
  const changed = sections.value.flatMap(({ id }, position) => {
    const size = sizes[position] ?? 0;

    return sized.value.includes(id) && size !== before[position] ? [[id, size / total]] : [];
  });
  if (changed.length) shares.value = { ...shares.value, ...Object.fromEntries(changed) };
}

/** Gives the open sections the heights of their shares. The lowest takes what they leave. */
async function giveHeights(): Promise<void> {
  isGiving = true;
  // The splitter shares the height itself first.
  await nextTick();
  const total = splitter.value?.$el?.clientHeight;
  if (!total) return;
  for (const id of sized.value.slice(0, -1))
    resize(id, (shares.value[id] ?? 1 / sections.value.length) * total);
  isGiving = false;
}

function resize(id: string, height: number): void {
  const position = sections.value.findIndex((section) => section.id === id);
  splitter.value?.panelsRef[position]?.resize(height);
}

const { height: drawnHeight } = useElementSize(() => splitter.value?.$el);
watch([() => sized.value.join(), drawnHeight], () => void giveHeights());

/** Halves the height of the two nearest open sections over and under a line. */
function halve(position: number): void {
  const isSized = ({ id }: Section) => sized.value.includes(id);
  const over = sections.value.findLastIndex((section, at) => at <= position && isSized(section));
  const under = sections.value.findIndex((section, at) => at > position && isSized(section));
  const id = sections.value[over]?.id;
  if (id && under > 0) resize(id, ((reported[over] ?? 0) + (reported[under] ?? 0)) / 2);
}

/** What the explorer has the tree of a section do. */
interface Tree {
  turnAll: (isOpen: boolean) => Promise<void> | void;
}

interface FileTree extends Tree {
  add: (isDir: boolean) => void;
  reload: () => Promise<void>;
  reveal: () => Promise<void>;
}

/** The trees of the files and of the definitions, by their sections' ids. */
const fileTrees = new Map<string, FileTree>();
const definitionTrees = new Map<string, Tree>();
/** The sections in which something is open, by their ids, in each of the two views. */
const unfoldedFiles = ref<Record<string, boolean>>({});
const unfoldedDefinitions = ref<Record<string, boolean>>({});
/** The id of the section whose filter box is shown, or "". */
const filtered = shallowRef("");

function keepTree<T extends Tree>(trees: Map<string, T>, id: string, tree: unknown): void {
  if (tree) trees.set(id, tree as T);
  else trees.delete(id);
}

const canAdd = computed(() => sections.value.some((section) => section.roots.some(isWritable)));
const newItems = ["file.new", "file.newFolder"].flatMap((id): DropdownMenuItem[] => {
  const command = findCommand(id);

  return command
    ? [{ label: command.label, icon: command.icon, onSelect: () => add(id === "file.newFolder") }]
    : [];
});

function hasFilter({ id }: Section): boolean {
  return view.value === FILES && (id === MODS || id === FOLDERS || isFolder);
}

/** Shows a section's filter box, or hides it. F3 asks for one in every tree. */
function setFilter(section: Section, on: boolean): void {
  if (hasFilter(section)) filtered.value = on ? section.id : "";
}

function isWritable(root: Place): boolean {
  return !root.readOnly && !root.missing;
}

/** Makes a file or folder in the current section, or in the first that can have one. */
function add(isDir: boolean): void {
  const writable = sections.value.filter((section) => section.roots.some(isWritable));
  const section = writable.find(({ id }) => id === current.value) ?? writable[0];
  if (!section) return;
  turn(section.id, true);
  fileTrees.get(section.id)?.add(isDir);
}

function isUnfolded({ id }: Section): boolean {
  return !!(view.value === FILES ? unfoldedFiles : unfoldedDefinitions).value[id];
}

/** Opens everything in a section of the view, or folds it. Without one it does so in all of them. */
async function turnAll(open: boolean, section?: Section): Promise<void> {
  const trees = view.value === FILES ? fileTrees : definitionTrees;
  const ids = section ? [section.id] : [...trees.keys()];
  await Promise.all(ids.map(async (id) => trees.get(id)?.turnAll(open)));
}

/** Reads what the explorer shows again, for what changed where PMT does not watch. */
async function refresh(): Promise<void> {
  const keys =
    view.value === FILES
      ? [WORKSPACE_QUERY_KEYS.folders(), GIT_QUERY_KEYS.statuses()]
      : [EDITOR_QUERY_KEYS.databases()];
  await Promise.all(keys.map((key) => queryCache.invalidateQueries({ key })));
  if (view.value === FILES) await Promise.all([...fileTrees.values()].map((tree) => tree.reload()));
}

/** Shows the active file in its section, among the files. */
async function reveal(): Promise<void> {
  view.value = FILES;
  turn(findActive()?.id ?? "", true);
  await nextTick();
  fileTrees.forEach((tree) => void tree.reveal());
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
            loading-auto
            @click="refresh"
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
    <div v-if="roots?.length" class="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <USplitter
        ref="splitter"
        :items="panes"
        orientation="vertical"
        :disabled="sized.length < 2"
        :keyboard-resize-by="2"
        class="min-h-0 flex-1"
        :style="{ minHeight: `${sum(panes.map((pane) => pane.minSize))}px` }"
        :ui="{ handle: HIDDEN_LINE }"
        @layout="report"
      >
        <template #resize-handle="{ index }">
          <div class="absolute inset-x-0 -inset-y-1 z-10" @dblclick="halve(index)" />
        </template>
        <template #section="{ item: { section } }">
          <section
            :data-section="section.id"
            class="group/section flex min-h-0 min-w-0 flex-1 flex-col"
            @focusin="current = section.id"
          >
            <div
              class="flex h-8 shrink-0 items-center gap-1 ps-2.5 pe-1 text-13 whitespace-nowrap outline-primary focus-visible:outline-2 focus-visible:-outline-offset-2"
              :class="!isAlone && 'cursor-pointer'"
              data-header
              :role="isAlone ? undefined : 'button'"
              :tabindex="isAlone ? undefined : 0"
              :aria-label="section.title"
              :aria-expanded="isAlone ? undefined : isOpen(section)"
              @click="turn(section.id, !isOpen(section))"
              @keydown="pressHeaderKey($event, section)"
            >
              <span class="shrink-0 font-bold text-highlighted">{{ section.title }}</span>
              <span class="min-w-0 truncate ps-1 text-11 text-dimmed">{{ section.detail }}</span>
              <span class="grow" />
              <span
                v-if="isOpen(section)"
                class="shrink-0 items-center gap-0.5"
                :class="
                  isAlone || section.isEmpty
                    ? 'flex'
                    : 'hidden group-focus-within/section:flex group-hover/section:flex'
                "
                @click.stop
              >
                <UTooltip v-if="hasFilter(section)" text="Filter files">
                  <UButton
                    icon="i-lucide-list-filter"
                    variant="ghost"
                    size="xs"
                    square
                    :color="filtered === section.id ? 'primary' : 'neutral'"
                    aria-label="Filter files"
                    :aria-pressed="filtered === section.id"
                    @click="setFilter(section, filtered !== section.id)"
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
                  v-if="!section.isEmpty && (isAlone || !windows.isPoppedOut(section.id))"
                  :text="isUnfolded(section) ? 'Collapse all' : 'Expand all'"
                >
                  <UButton
                    :icon="
                      isUnfolded(section)
                        ? 'i-lucide-chevrons-down-up'
                        : 'i-lucide-chevrons-up-down'
                    "
                    variant="ghost"
                    size="xs"
                    square
                    :aria-label="isUnfolded(section) ? 'Collapse all' : 'Expand all'"
                    loading-auto
                    @click="turnAll(!isUnfolded(section), section)"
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
              <UIcon
                v-if="!isAlone"
                :name="isOpen(section) ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
                class="mx-1 size-4 shrink-0 text-dimmed"
              />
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
                v-show="isOpen(section) && view === FILES && !section.isEmpty"
                :ref="(tree) => keepTree(fileTrees, section.id, tree)"
                v-model:unfolded="unfoldedFiles[section.id]"
                :filtering="filtered === section.id && hasFilter(section)"
                :roots="section.roots"
                @update:filtering="setFilter(section, $event)"
              />
              <DefinitionTree
                v-if="view !== FILES && isShown(section)"
                v-show="isOpen(section) && !section.isEmpty"
                :ref="(tree) => keepTree(definitionTrees, section.id, tree)"
                v-model:unfolded="unfoldedDefinitions[section.id]"
                :name="section.id"
                :shown="shown && isOpen(section)"
                :origins="section.roots.map((root) => root.origin)"
                @reveal="reveal"
              />
            </template>
          </section>
        </template>
      </USplitter>
    </div>
  </div>
</template>
