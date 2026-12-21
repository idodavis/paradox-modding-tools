<script setup lang="ts">
import type { ContextMenuItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { refDebounced } from "@vueuse/core";
import { computed, nextTick, ref, useTemplateRef, watch } from "vue";

import { useSettings } from "@/app/useSettings";
import { findExplorerWindow } from "@/app/windows";
import { formatCount } from "@/lib/format";
import { readKept, writeKept } from "@/lib/kept";
import { FIND_REST, shiftRanges } from "@/lib/match";
import { describeOrigin, ORIGIN_AGENT_FOLDER, ORIGIN_VANILLA } from "@/lib/origin";
import { listNamesWithin, splitPath } from "@/lib/path";
import { appWindowsQuery, useCloseAppWindow, useShowAppWindow } from "@/queries/app";
import { foundDefinitionsQuery, foundFilesQuery } from "@/queries/search";
import { placeQuery, rootsQuery, workspacesQuery } from "@/queries/workspace";
import type { Site } from "@internal/document";
import type { File, Root } from "@internal/files";
import type { Range } from "@internal/jomini";
import type { Definition } from "@internal/loadorder";
import type { Hit } from "@internal/match";
import { SettingKey } from "@services/app";

import ExplorerViewDefinitions from "./ExplorerViewDefinitions.vue";
import ExplorerViewFiles from "./ExplorerViewFiles.vue";
import MatchedText from "./MatchedText.vue";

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
  /** The user asked for a section, by its name, or a folder, by its path, in its own app window. */
  openWindow: [explored: string, title: string];
}>();

/** A file or a folder the explorer is to show now, which it takes. */
const revealedPath = defineModel<string>("revealedPath", { required: true });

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

const FOLDED_SECTIONS = "explorer.foldedSections";

const { openWorkspace, workspaceId, readSetting } = useSettings();
const { data: roots } = useQuery(rootsQuery);
const { data: workspaces } = useQuery(workspacesQuery);
const { data: appWindows } = useQuery(appWindowsQuery);
const { mutate: closeAppWindow } = useCloseAppWindow();
const { mutate: showAppWindow } = useShowAppWindow();

function makeRoot(folder: string, origin: string): Root {
  return { folder, origin, stages: null, replacePaths: null };
}

function findSectionName(root: Root) {
  if (root.origin === ORIGIN_VANILLA) {
    return "game";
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

const foldedNames = ref(readKept<string[]>("app", FOLDED_SECTIONS, []));

function setFolded(name: string, isFolded: boolean) {
  const others = foldedNames.value.filter((other) => other !== name);

  foldedNames.value = isFolded ? [...others, name] : others;
  writeKept("app", FOLDED_SECTIONS, foldedNames.value);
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

  const hasGame = readSetting<string[]>(SettingKey.ExplorerShownSetting, ["gameFiles"]).includes(
    "gameFiles",
  );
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

const sections = computed(() =>
  listedSections.value
    .filter((section) => section.name !== "external" || section.roots.length > 0)
    .map((section) => {
      const modCount = section.roots.filter((root) => root.origin !== ORIGIN_AGENT_FOLDER).length;

      return {
        ...section,
        isFolded: foldedNames.value.includes(section.name),
        // A section shown in an app window of its own is not drawn here.
        ownWindow:
          explored === "" ? findExplorerWindow(appWindows.value ?? [], section.name) : undefined,
        words: section.name === "workspace" ? formatCount(modCount, "mod") : "",
        hasNoMods: section.name === "workspace" && modCount === 0,
      };
    }),
);

// Every section lists its roots' files, or the definitions those write. A folder explored by
// itself has files alone.
const SIDES = [
  { label: "Files", value: "files" },
  { label: "Definitions", value: "definitions" },
];
const SIDE = "explorer.side";
const side = ref(readKept<string | number>("app", SIDE, "files"));
const isOnDefinitions = computed(() => side.value === "definitions" && !isFolderExplored.value);

function setSide(shown: string | number) {
  side.value = shown;
  writeKept("app", SIDE, shown);
}

/** A definition the user opened from the explorer, as it is kept to be opened again. */
interface OpenedDefinition {
  database: string;
  key: string;
  title: string;
  site: Site;
}

// The definitions opened last are kept with the workspace, the latest first.
const OPENED_DEFINITIONS = "explorer.openedDefinitions";
const OPENED_LIMIT = 8;
const openedDefinitions = ref<OpenedDefinition[]>([]);

watch(
  workspaceId,
  (id) => (openedDefinitions.value = readKept({ workspace: id }, OPENED_DEFINITIONS, [])),
  { immediate: true },
);

function openDefinition(definition: Definition, site: Site, isPreview: boolean) {
  const { database, key, title = "" } = definition;
  const others = openedDefinitions.value.filter(
    (other) => other.database !== database || other.key !== key,
  );

  openedDefinitions.value = [{ database, key, title, site }, ...others].slice(0, OPENED_LIMIT);
  writeKept({ workspace: workspaceId.value }, OPENED_DEFINITIONS, openedDefinitions.value);
  emit("openSite", site, isPreview);
}

// What is typed in the find box is asked of Go once the typing rests, and what Go finds stands in
// the sections' place: the definitions and the files of the roots listed, the best first. A folder
// explored by itself has the files below it alone.
const FOUND_LIMIT = 50;
const typed = ref("");
const restedTyped = refDebounced(typed, FIND_REST);
const isFinding = computed(() => typed.value.trim() !== "" && restedTyped.value.trim() !== "");
const origins = computed(() => [
  ...new Set(listedSections.value.flatMap((section) => section.roots.map((root) => root.origin))),
]);
const { state: definitionsState } = useQuery(() => ({
  ...foundDefinitionsQuery({ typed: restedTyped.value.trim(), limit: FOUND_LIMIT }),
  enabled: isFinding.value && !isFolderExplored.value,
  placeholderData: (shownBefore) => shownBefore,
}));
const { state: filesState } = useQuery(() => ({
  ...foundFilesQuery({
    typed: restedTyped.value.trim(),
    limit: FOUND_LIMIT,
    origins: origins.value,
    folder: isFolderExplored.value ? explored : "",
  }),
  enabled: isFinding.value,
  placeholderData: (shownBefore) => shownBefore,
}));

/** A row of a list above the sections or in their place: a definition or a file. */
interface ListedRow {
  id: string;
  icon: string;
  label: string;
  /** Where what is typed fits the label. */
  ranges: Range[];
  /** What stands dimmed at its end: a definition's key, or a file's origin and folder. */
  words: string;
  /** Where what is typed fits those words, which is told of a key alone. */
  wordsRanges: Range[];
  /** Whether those words are a key, which stands in the code font. */
  isKey: boolean;
  open: (isPreview: boolean) => void;
}

function listDefinition({ choice, ranges }: Hit<Definition>): ListedRow[] {
  const copy = choice.copies?.at(0);
  if (copy === undefined || !origins.value.includes(copy.origin)) {
    return [];
  }

  return [
    {
      id: `${choice.database} ${choice.key}`,
      icon: "i-lucide-braces",
      label: choice.title || choice.key,
      // Go gives where the search fits the title, then where it fits the key.
      ranges: ranges?.at(choice.title ? 0 : 1) ?? [],
      words: choice.title ? choice.key : "",
      wordsRanges: ranges?.at(1) ?? [],
      isKey: true,
      open: (isPreview) => openDefinition(choice, copy.site, isPreview),
    },
  ];
}

function listFile({ choice, ranges }: Hit<File>): ListedRow {
  const { parent, name } = splitPath(choice.relativePath);
  const origin = openWorkspace.value && describeOrigin(openWorkspace.value, choice.origin).name;

  return {
    id: choice.path,
    icon: "i-lucide-file",
    label: name,
    ranges: shiftRanges(ranges?.at(0) ?? [], choice.relativePath.length - name.length),
    words: [origin, parent].filter(Boolean).join(" › "),
    wordsRanges: [],
    isKey: false,
    open: (isPreview) => emit("open", choice.path, isPreview),
  };
}

/**
 * Returns what a list says in its rows' place: that Go is asked, why it failed, or that it found
 * nothing.
 */
function describeEmpty(status: string, error: Error | null) {
  if (status === "pending") {
    return "Finding…";
  }

  return status === "error" ? (error?.message ?? "") : "Nothing fits.";
}

const listedGroups = computed(() => {
  if (isFinding.value) {
    const { data: found, status, error } = definitionsState.value;
    const files = filesState.value;
    const definitions = {
      label: "Definitions",
      rows: (found?.definitions ?? []).flatMap(listDefinition),
      emptyWords: describeEmpty(status, error),
    };
    const fileGroup = {
      label: "Files",
      rows: (files.data ?? []).map(listFile),
      emptyWords: describeEmpty(files.status, files.error),
    };

    return isFolderExplored.value ? [fileGroup] : [definitions, fileGroup];
  }

  const lately = openedDefinitions.value.map((opened): ListedRow => ({
    id: `${opened.database} ${opened.key}`,
    icon: "i-lucide-clock",
    label: opened.title || opened.key,
    ranges: [],
    words: opened.title ? opened.key : "",
    wordsRanges: [],
    isKey: true,
    open: (isPreview) => emit("openSite", opened.site, isPreview),
  }));

  return isOnDefinitions.value && lately.length > 0
    ? [{ label: "Lately", rows: lately, emptyWords: "" }]
    : [];
});

const trees = useTemplateRef("trees");
const definitionTrees = useTemplateRef("definitionTrees");

function collapseAll() {
  [...(trees.value ?? []), ...(definitionTrees.value ?? [])].forEach((tree) => tree?.collapseAll());
}

defineExpose({
  /** Folds every folder and every database of every section. */
  collapseAll,
});

function openFolderWindow(folder: string) {
  emit("openWindow", folder, splitPath(folder).name);
}

function findSectionOf(path: string) {
  return sections.value.find((section) =>
    section.roots.some((root) => listNamesWithin(root.folder, path)),
  );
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

// The section of what is to be shown unfolds, and its tree takes the path before it is cleared.
watch(revealedPath, async (path) => {
  const section = findSectionOf(path);
  if (path === "") {
    return;
  }

  if (section !== undefined) {
    setFolded(section.name, false);
  }
  await nextTick();
  revealedPath.value = "";
});
</script>

<template>
  <div class="flex min-h-0 w-full flex-col">
    <div v-if="!isFolderExplored" class="flex h-10 shrink-0 items-center px-2.5">
      <UTabs
        :content="false"
        :items="SIDES"
        :model-value="side"
        variant="pill"
        @update:model-value="setSide"
      />
    </div>
    <div
      class="shrink-0 px-2.5 pb-1"
      :class="{ 'pt-1.5': isFolderExplored }"
      @keydown.esc.stop="typed = ''"
    >
      <UInput
        v-model="typed"
        class="w-full"
        icon="i-lucide-search"
        :placeholder="isFolderExplored ? 'Find a file' : 'Find a file or a definition'"
        size="xs"
      />
    </div>
    <div :class="isFinding ? 'min-h-0 flex-1 overflow-y-auto' : 'shrink-0'">
      <section v-for="group in listedGroups" :key="group.label" class="pb-1">
        <header
          class="flex h-7 items-center px-2 text-11 font-semibold tracking-wide text-muted uppercase"
        >
          {{ group.label }}
        </header>
        <!-- The second click of a double click keeps the tab the first one opened for a look. -->
        <UButton
          v-for="row in group.rows"
          :key="row.id"
          block
          class="justify-start"
          color="neutral"
          :icon="row.icon"
          size="xs"
          variant="ghost"
          @click="row.open($event.detail < 2)"
        >
          <MatchedText
            class="min-w-0 flex-1 truncate text-start"
            :ranges="row.ranges"
            :text="row.label"
          />
          <!-- Words too long for the row are cut at their start, since their end tells them apart. -->
          <template v-if="row.words" #trailing>
            <span
              class="max-w-1/2 truncate text-11 text-dimmed [direction:rtl]"
              :class="{ 'font-mono': row.isKey }"
            >
              <bdi><MatchedText :ranges="row.wordsRanges" :text="row.words" /></bdi>
            </span>
          </template>
        </UButton>
        <p v-if="group.rows.length === 0" class="px-3 py-1 text-12 text-dimmed">
          {{ group.emptyWords }}
        </p>
      </section>
    </div>
    <section
      v-for="section in sections"
      v-show="!isFinding"
      :key="section.name"
      class="flex min-h-0 flex-col"
      :class="section.isFolded ? 'shrink-0' : 'flex-1'"
    >
      <header
        class="flex h-7 shrink-0 items-center gap-1 border-t border-default pr-1.5 text-11 text-dimmed"
      >
        <UButton
          :aria-expanded="!section.isFolded"
          class="min-w-0 justify-start font-semibold tracking-wide text-toned uppercase"
          color="neutral"
          :icon="section.isFolded ? 'i-lucide-chevron-right' : 'i-lucide-chevron-down'"
          :label="section.label"
          size="xs"
          variant="ghost"
          @click="setFolded(section.name, !section.isFolded)"
        />
        <span v-if="section.words" class="shrink-0">{{ section.words }}</span>
        <span v-if="section.isReadOnly" class="shrink-0">read only</span>
        <span class="flex-1" />
        <UButton
          v-if="explored === '' && section.isReadOnly && !section.ownWindow"
          :aria-label="`Open ${section.label} in a new window`"
          color="neutral"
          icon="i-lucide-app-window"
          size="xs"
          title="Open in a new window"
          variant="ghost"
          @click="emit('openWindow', section.name, section.label)"
        />
      </header>
      <div
        v-if="section.ownWindow"
        v-show="!section.isFolded"
        class="flex items-center gap-1.5 px-3 py-2 text-12 text-dimmed"
      >
        <span class="min-w-0 flex-1">In its own window.</span>
        <UButton label="Bring back" size="xs" @click="closeAppWindow(section.ownWindow.name)" />
        <UButton label="Show window" size="xs" @click="showAppWindow(section.ownWindow.name)" />
      </div>
      <!-- Neither tree has an element of its own for v-show to hide, so each stands in one. -->
      <template v-else>
        <div v-show="!section.isFolded && !isOnDefinitions" class="min-h-0 flex-1">
          <ExplorerViewFiles
            ref="trees"
            :active-path="activePath"
            :file-menu="fileMenu"
            :is-read-only="section.isReadOnly"
            :name="section.name"
            :names-folders="isFolderExplored"
            :revealed-path="revealedPath"
            :roots="section.roots"
            @open="(path, isPreview) => emit('open', path, isPreview)"
            @open-window="openFolderWindow"
          />
        </div>
        <div v-if="isOnDefinitions" v-show="!section.isFolded" class="min-h-0 flex-1">
          <ExplorerViewDefinitions
            ref="definitionTrees"
            :name="section.name"
            :roots="section.roots"
            @open="openDefinition"
          />
        </div>
      </template>
      <p
        v-if="section.hasNoMods && !section.isFolded"
        class="shrink-0 px-3 py-2 text-12 text-dimmed"
      >
        No mods yet.
      </p>
    </section>
  </div>
</template>
