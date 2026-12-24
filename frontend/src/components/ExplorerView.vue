<script setup lang="ts">
import type { ContextMenuItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { refDebounced } from "@vueuse/core";
import { computed, nextTick, ref, useTemplateRef, watch } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { findExplorerWindow } from "@/app/windows";
import { formatCount, formatError } from "@/lib/format";
import { TYPING_REST } from "@/lib/match";
import { ORIGIN_AGENT_FOLDER, ORIGIN_VANILLA } from "@/lib/origin";
import { findRootOf, splitPath } from "@/lib/path";
import { useKept } from "@/lib/useKept";
import { appWindowsQuery } from "@/queries/app";
import { foundDefinitionsQuery, foundFilesQuery } from "@/queries/search";
import { gameFolderQuery, placeQuery, rootsQuery, workspacesQuery } from "@/queries/workspace";
import type { Site } from "@internal/document";
import type { Root } from "@internal/files";
import type { Definition } from "@internal/loadorder";
import { SettingKey } from "@services/app";

import AppWindowPlaceholder from "./AppWindowPlaceholder.vue";
import ExplorerViewDefinitions from "./ExplorerViewDefinitions.vue";
import ExplorerViewFiles from "./ExplorerViewFiles.vue";

const { explored, activePath, fileMenu } = defineProps<{
  /** What it lists: every section for "", one section by its name, or one folder by its path. */
  explored: string;
  /** The file the user works in, which the explorer selects by a setting. */
  activePath: string;
  /**
   * Gives the page's own acts on the files of a menu, by their paths: those that open them, which
   * the menu begins with, then those it ends with.
   */
  fileMenu: (paths: string[]) => ContextMenuItem[][];
}>();

const emit = defineEmits<{
  /** The user opened a file: for a look, or to keep its tab. */
  open: [path: string, isPreview: boolean];
  /** The user opened a definition, at the site of one copy of it. */
  openSite: [site: Site, isPreview: boolean];
  /** The user asked for the definitions a root's files define of a database, as a Sheet. */
  openSheet: [database: string, origin: string];
  /** The user asked to make a new definition. */
  define: [];
  /** The user asked for a section, by its name, or a folder, by its path, in its own app window. */
  openWindow: [explored: string, title: string];
}>();

/** A section of the explorer: the roots of one owner, under a header. */
interface Section {
  name: string;
  label: string;
  isReadOnly: boolean;
}

const SECTIONS: Section[] = [
  { name: "workspace", label: "Workspace", isReadOnly: false },
  { name: "external", label: "External mods", isReadOnly: true },
  { name: "game", label: "Game files", isReadOnly: true },
];

const { readSetting } = useSettings();
const { openWorkspace, workspaceId, ownMods } = useOpenedWorkspace();
const { data: roots } = useQuery(rootsQuery);
const { data: gameFolder } = useQuery(gameFolderQuery);
const { data: workspaces } = useQuery(workspacesQuery);
const { data: appWindows } = useQuery(appWindowsQuery);

function makeRoot(folder: string, origin: string): Root {
  return { folder, origin, stages: null, replacePaths: null };
}

// Of the game's roots, its section lists the folder of the game's own files alone: the engine's
// folders are not a mod's to stand over, and each DLC's folder is within it.
function findSectionName(root: Root) {
  if (root.origin === ORIGIN_VANILLA) {
    return root.folder === gameFolder.value ? "game" : "";
  }

  const mod = openWorkspace.value?.mods?.find((other) => other.id === root.origin);

  return mod?.isExternal ? "external" : "workspace";
}

// A folder explored by itself is one section of one root, which is the folder.
const isFolderExplored = computed(
  () => explored !== "" && !SECTIONS.some((section) => section.name === explored),
);
const { data: exploredPlace } = useQuery(() => ({
  ...placeQuery(explored),
  enabled: isFolderExplored.value,
}));

const foldedNames = useKept<string[]>("app", "explorer.foldedSections", []);

function setFolded(name: string, isFolded: boolean) {
  const others = foldedNames.value.filter((other) => other !== name);

  foldedNames.value = isFolded ? [...others, name] : others;
}

const listedSections = computed(() => {
  if (isFolderExplored.value) {
    const place = exploredPlace.value;
    const folderRoots = place === undefined ? [] : [makeRoot(explored, place.origin)];

    return [
      {
        name: "folder",
        label: splitPath(explored).name,
        isReadOnly: place?.readOnlyReason !== "",
        roots: folderRoots,
      },
    ];
  }

  const hasGame = readSetting<string[]>(SettingKey.ExplorerShownSetting).includes("gameFiles");
  // The agent folder is listed once it is on disk, which the workspaces' list alone tells.
  const listed = workspaces.value?.find((other) => other.id === openWorkspace.value?.id);
  const ownRoots = listed?.hasAgentFolder
    ? [makeRoot(listed.agentFolder, ORIGIN_AGENT_FOLDER)]
    : [];

  return SECTIONS.filter(
    (section) =>
      explored === section.name || (explored === "" && (section.name !== "game" || hasGame)),
  ).map((section) => ({
    ...section,
    roots: [
      ...(section.name === "workspace" ? ownRoots : []),
      ...(roots.value ?? []).filter((root) => findSectionName(root) === section.name),
    ],
  }));
});

// Every section lists its roots' files, or the definitions those write. A folder explored by
// itself has files alone.
const SIDES = [
  { label: "Files", value: "files" },
  { label: "Definitions", value: "definitions" },
];
const side = useKept<string | number>("app", "explorer.side", "files");
const isOnDefinitions = computed(() => side.value === "definitions" && !isFolderExplored.value);

// A section of mods counts them on the Files side, and External mods says where it has none.
const sections = computed(() =>
  listedSections.value.map((section) => {
    const modCount = section.roots.filter((root) => root.origin !== ORIGIN_AGENT_FOLDER).length;
    const isOfMods = section.name === "workspace" || section.name === "external";
    const isCounted = isOfMods && modCount > 0 && !isOnDefinitions.value;
    const isEmptyExternal = section.name === "external" && modCount === 0;

    return {
      ...section,
      isFolded: foldedNames.value.includes(section.name),
      // A section shown in an app window of its own is not drawn here.
      ownWindow:
        explored === "" ? findExplorerWindow(appWindows.value ?? [], section.name) : undefined,
      modsLabel: isCounted ? formatCount(modCount, "mod") : isEmptyExternal ? "none here" : "",
      hasNoMods: section.name === "workspace" && modCount === 0,
    };
  }),
);

/** A definition the user opened from the explorer, as it is kept to be opened again. */
interface OpenedDefinition {
  database: string;
  key: string;
  title: string;
  site: Site;
}

// The definitions opened last are kept with the workspace, the latest first.
const OPENED_LIMIT = 8;
const openedDefinitions = useKept<OpenedDefinition[]>(
  () => ({ workspace: workspaceId.value }),
  "explorer.openedDefinitions",
  [],
);

function openDefinition(definition: Definition, site: Site, isPreview: boolean) {
  const { database, key, title = "" } = definition;
  const others = openedDefinitions.value.filter(
    (other) => other.database !== database || other.key !== key,
  );

  openedDefinitions.value = [{ database, key, title, site }, ...others].slice(0, OPENED_LIMIT);
  emit("openSite", site, isPreview);
}

// What is typed in the find box is asked of Go once the typing rests, and what Go finds stands in
// each section's tree in place of all it holds: the files of the roots listed on the Files side,
// their definitions on the other. A folder explored by itself has the files below it alone.
const FOUND_LIMIT = 50;
const typed = ref("");
const restedTyped = refDebounced(typed, TYPING_REST);
const isFinding = computed(() => typed.value.trim() !== "" && restedTyped.value.trim() !== "");
const origins = computed(() => [
  ...new Set(listedSections.value.flatMap((section) => section.roots.map((root) => root.origin))),
]);
const { state: definitionsState } = useQuery(() => ({
  ...foundDefinitionsQuery({ typed: restedTyped.value.trim(), limit: FOUND_LIMIT }),
  enabled: isFinding.value && isOnDefinitions.value,
  placeholderData: (shownBefore) => shownBefore,
}));
const { state: filesState } = useQuery(() => ({
  ...foundFilesQuery({
    typed: restedTyped.value.trim(),
    limit: FOUND_LIMIT,
    origins: origins.value,
    folder: isFolderExplored.value ? explored : "",
  }),
  enabled: isFinding.value && !isOnDefinitions.value,
  placeholderData: (shownBefore) => shownBefore,
}));
const foundDefinitions = computed(() =>
  isFinding.value ? (definitionsState.value.data?.definitions ?? []) : undefined,
);
const foundPaths = computed(() =>
  isFinding.value ? (filesState.value.data ?? []).map((hit) => hit.choice.path) : undefined,
);

// What the sections say in their rows' place while the find box is used: that Go is asked, why it
// failed, or that it found nothing.
const findStatus = computed(() => {
  const { status, error } = isOnDefinitions.value ? definitionsState.value : filesState.value;
  const foundCount = (isOnDefinitions.value ? foundDefinitions.value : foundPaths.value)?.length;
  if (!isFinding.value) {
    return "";
  }
  if (status === "error") {
    return formatError(error);
  }
  if (status === "pending") {
    return "Finding…";
  }

  return foundCount === 0 ? "Nothing found." : "";
});

const trees = useTemplateRef("trees");
const definitionTrees = useTemplateRef("definitionTrees");

function listTrees() {
  return [...(trees.value ?? []), ...(definitionTrees.value ?? [])];
}

// One row is selected in the whole explorer: a tree the user picks in has the others let go.
function keepPick(name: string) {
  listTrees().forEach((tree) => tree?.$props.name !== name && tree?.clearSelection());
}

/** Shows a file or a folder: Files shows and its section unfolds first, so that its tree can. */
async function reveal(path: string) {
  const section = findSectionOf(path);
  if (section === undefined) {
    return;
  }

  side.value = "files";
  setFolded(section.name, false);
  await nextTick();
  trees.value?.forEach((tree) => void tree?.showPath(path));
}

function collapseAll() {
  listTrees().forEach((tree) => tree?.collapseAll());
}

defineExpose({
  /** Folds every folder and every database of every section. */
  collapseAll,
  reveal,
});

function findSectionOf(path: string) {
  return sections.value.find((section) => findRootOf(section.roots, path) !== undefined);
}

// Game files unfolds when the active file is the game's.
watch(
  () => activePath,
  (path) => {
    if (findSectionOf(path)?.name === "game") {
      setFolded("game", false);
    }
  },
);
</script>

<template>
  <div class="flex min-h-0 w-full flex-col">
    <div
      v-if="!isFolderExplored"
      class="flex h-9 shrink-0 items-center gap-1.5 border-b border-default px-1.5"
    >
      <UTabs v-model="side" :content="false" :items="SIDES" variant="link" />
      <span class="flex-1" />
      <UButton
        v-if="ownMods.length > 0"
        color="primary"
        icon="i-lucide-plus"
        label="New"
        size="sm"
        title="New definition"
        variant="solid"
        @click="emit('define')"
      />
    </div>
    <div class="shrink-0 px-2.5 pt-1.5 pb-1" @keydown.esc.stop="typed = ''">
      <UInput
        v-model="typed"
        class="w-full"
        icon="i-lucide-search"
        :placeholder="isOnDefinitions ? 'Find a definition' : 'Find a file'"
        size="xs"
      />
    </div>
    <section
      v-if="isOnDefinitions && !isFinding && openedDefinitions.length > 0"
      class="shrink-0 pb-1"
    >
      <header
        class="flex min-h-7 items-center px-2.5 text-panel-heading tracking-wide text-dimmed uppercase"
      >
        Lately
      </header>
      <!-- The second click of a double click keeps the tab the first one opened for a look. -->
      <UButton
        v-for="opened in openedDefinitions"
        :key="`${opened.database} ${opened.key}`"
        block
        class="justify-start"
        color="neutral"
        icon="i-lucide-clock"
        size="xs"
        variant="ghost"
        @click="emit('openSite', opened.site, $event.detail < 2)"
      >
        <span
          class="min-w-0 flex-1 truncate text-start"
          :class="{ 'font-mono text-11': !opened.title }"
        >
          {{ opened.title || opened.key }}
        </span>
        <!-- A key too long for the row is cut at its start, since its end tells it apart. -->
        <template v-if="opened.title" #trailing>
          <span class="max-w-1/2 truncate font-mono text-11 text-dimmed [direction:rtl]">
            <bdi>{{ opened.key }}</bdi>
          </span>
        </template>
      </UButton>
    </section>
    <p v-if="findStatus" class="shrink-0 px-3 py-1 text-12 text-dimmed">{{ findStatus }}</p>
    <!-- Each open section takes what its rows need, and shares what is short with the others;
      Workspace stands at the top and the others at the foot. -->
    <section
      v-for="section in sections"
      :key="section.name"
      class="flex min-h-0 flex-col"
      :class="[
        section.isFolded ? 'shrink-0' : 'max-h-max flex-1',
        { 'mb-auto': section.name === 'workspace' },
      ]"
    >
      <header
        class="flex min-h-7 shrink-0 items-center gap-1 border-t border-default pr-1.5 text-panel-heading text-dimmed"
      >
        <UButton
          :aria-expanded="!section.isFolded"
          class="h-auto min-h-6 min-w-0 justify-start text-panel-heading font-semibold tracking-wide text-toned uppercase"
          color="neutral"
          :icon="section.isFolded ? 'i-lucide-chevron-right' : 'i-lucide-chevron-down'"
          :label="section.label"
          size="xs"
          variant="ghost"
          @click="setFolded(section.name, !section.isFolded)"
        />
        <span v-if="section.modsLabel" class="shrink-0">{{ section.modsLabel }}</span>
        <span v-if="section.isReadOnly" class="shrink-0">read only</span>
        <span class="flex-1" />
        <UTooltip
          v-if="explored === '' && section.isReadOnly && !section.ownWindow"
          text="Open in its own window"
        >
          <UButton
            :aria-label="`Open ${section.label} in its own window`"
            color="neutral"
            icon="i-lucide-app-window"
            size="xs"
            square
            variant="ghost"
            @click="emit('openWindow', section.name, section.label)"
          />
        </UTooltip>
      </header>
      <AppWindowPlaceholder
        v-if="section.ownWindow"
        v-show="!section.isFolded"
        :name="section.ownWindow.name"
      />
      <!-- Neither tree has an element of its own for v-show to hide, so each stands in one. -->
      <template v-else>
        <div v-show="!section.isFolded && !isOnDefinitions" class="flex min-h-0 flex-col">
          <ExplorerViewFiles
            ref="trees"
            :active-path="activePath"
            :file-menu="fileMenu"
            :found="foundPaths"
            :is-read-only="section.isReadOnly"
            :name="section.name"
            :names-folders="isFolderExplored"
            :roots="section.roots"
            @open="(path, isPreview) => emit('open', path, isPreview)"
            @open-window="(folder) => emit('openWindow', folder, splitPath(folder).name)"
            @pick="keepPick(section.name)"
          />
        </div>
        <div v-if="isOnDefinitions" v-show="!section.isFolded" class="flex min-h-0 flex-col">
          <ExplorerViewDefinitions
            ref="definitionTrees"
            :found="foundDefinitions"
            :name="section.name"
            :roots="section.roots"
            @open="openDefinition"
            @open-sheet="(database, origin) => emit('openSheet', database, origin)"
            @pick="keepPick(section.name)"
          />
        </div>
      </template>
      <p
        v-if="section.hasNoMods && !section.isFolded && !isFinding"
        class="shrink-0 px-3 py-2 text-12 text-dimmed"
      >
        No mods yet.
      </p>
    </section>
  </div>
</template>
