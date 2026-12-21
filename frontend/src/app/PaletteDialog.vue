<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { refDebounced } from "@vueuse/core";
import { computed, ref } from "vue";
import { useRouter } from "vue-router";

import { keepRecentId, listRecentIds } from "@/app/commands";
import { PAGES } from "@/app/pages";
import { FILES_GROUP, PALETTE_GROUPS, PALETTE_MARKS, splitTyped } from "@/app/palette";
import type { PaletteGroup, PaletteItem, PaletteSources } from "@/app/palette";
import { findLastAddress } from "@/app/router";
import { useCommands } from "@/app/useCommands";
import { useFrame } from "@/app/useFrame";
import { useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import MatchedText from "@/components/MatchedText.vue";
import { formatCount } from "@/lib/format";
import { FIND_REST } from "@/lib/match";
import { describePath, ORIGIN_VANILLA } from "@/lib/origin";
import { makeFileTab } from "@/pages/workbench/code/tabs";
import { matchesQuery } from "@/queries/app";
import { databasesQuery } from "@/queries/editor";
import { foundDefinitionsQuery, foundFilesQuery } from "@/queries/search";
import { rootsQuery } from "@/queries/workspace";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Range } from "@internal/jomini";
import { SettingKey } from "@services/app";

const { asked = undefined } = defineProps<{
  /** The group of a caller's own that is handed over, whose id groupId is, where one is. */
  asked?: PaletteGroup;
}>();
const emit = defineEmits<{ close: [] }>();

/** What is typed in the search box. */
const typed = defineModel<string>("typed", { required: true });
/** The id of the one group a command handed over to pick from, and "" for every group. */
const groupId = defineModel<string>("groupId", { required: true });

const router = useRouter();
const frame = useFrame();
const { commands, runCommand } = useCommands();
const { openWorkspace, workspaceId, settings, readSetting, writeSetting } = useSettings();
const { workspacesState, enterWorkspace } = useWorkspaces();
const workbenchStore = useWorkbenchStore();

// The groups that the typed mark, or the group handed over, leaves in view.
const search = computed(() => splitTyped(typed.value));
const isTyped = computed(() => search.value.words !== "");
const groups = computed(() => (asked ? [asked] : PALETTE_GROUPS));
const groupsInView = computed(() =>
  groups.value.filter((paletteGroup) => {
    if (groupId.value !== "") {
      return paletteGroup.id === groupId.value;
    }
    return search.value.prefix === "" || paletteGroup.prefix === search.value.prefix;
  }),
);

// What Go finds in the open workspace for what is typed, asked once the typing rests: the
// definitions and the localization keys, and the files, which their own group lists with nothing
// typed too.
const MATCH_LIMIT = 50;
const restedWords = refDebounced(
  computed(() => search.value.words),
  FIND_REST,
);
const origins = computed(() => [
  ...(openWorkspace.value?.mods ?? []).map((mod) => mod.id),
  ORIGIN_VANILLA,
]);
const isFinding = computed(
  () => openWorkspace.value != null && groupsInView.value.some(({ isFound }) => isFound),
);
const { data: foundDefinitions } = useQuery(() => ({
  ...foundDefinitionsQuery({ typed: restedWords.value, limit: MATCH_LIMIT }),
  enabled: isFinding.value && restedWords.value !== "",
  placeholderData: (shownBefore) => shownBefore,
}));
const { data: foundFiles } = useQuery(() => ({
  ...foundFilesQuery({
    typed: restedWords.value,
    limit: MATCH_LIMIT,
    origins: origins.value,
    folder: "",
  }),
  enabled: isFinding.value && (restedWords.value !== "" || groupId.value === FILES_GROUP),
  placeholderData: (shownBefore) => shownBefore,
}));

// What a found definition and a found file are named by.
const { data: roots } = useQuery(() => ({ ...rootsQuery, enabled: openWorkspace.value != null }));
const { data: listedDatabases } = useQuery(() => ({
  ...databasesQuery(origins.value),
  enabled: openWorkspace.value != null,
}));
const databases = computed(
  () =>
    new Map(
      Object.values(listedDatabases.value ?? {})
        .flatMap((ofOrigin) => ofOrigin ?? [])
        .map((database) => [database.key, database]),
    ),
);

function nameByOrigin(path: string) {
  const described =
    openWorkspace.value == null
      ? undefined
      : describePath(openWorkspace.value, roots.value ?? [], path);

  return described === undefined
    ? path
    : [described.name, described.relativePath].filter(Boolean).join(" › ");
}

function openFile(path: string, range?: Range) {
  void workbenchStore.openTab(makeFileTab(path, false), range === undefined ? {} : { range });

  return router.push(findLastAddress("workbench", workspaceId.value));
}

// What the groups in view list. A page of a workspace is listed while one is open and its settings
// show the page. A command is recently used once it was picked here, and not where a shortcut or a
// menu ran it.
const hiddenPages = computed(() => readSetting<string[]>(SettingKey.PagesSetting, []));
const sources = computed<PaletteSources>(() => ({
  found: isTyped.value ? foundDefinitions.value : undefined,
  foundFiles: isTyped.value || groupId.value === FILES_GROUP ? (foundFiles.value ?? []) : [],
  databases: databases.value,
  describePath: nameByOrigin,
  openFile,
  overrideAt: workbenchStore.overrideAt,
  commands: commands.value,
  recentIds: listRecentIds(),
  pages: PAGES.filter(
    (page) =>
      !page.needsWorkspace || (openWorkspace.value && !hiddenPages.value.includes(page.name)),
  ),
  workspaces: workspacesState.value.data ?? [],
  workspaceId: workspaceId.value,
  settings: settings.value,
  runCommand: (id) => {
    keepRecentId(id);

    return runCommand(id);
  },
  showPage: (page) => router.push(findLastAddress(page.name, workspaceId.value)),
  enterWorkspace,
  switchSetting: (setting) => writeSetting(setting.key, !setting.value),
  showSetting: (setting) => frame.openSettings(setting.key),
  openHelp: frame.openHelp,
}));
const entries = computed(() =>
  groupsInView.value.flatMap((paletteGroup) =>
    paletteGroup.list(sources.value).map((item) => ({ paletteGroup, item })),
  ),
);
const listed = computed(() => entries.value.filter(({ paletteGroup }) => !paletteGroup.isFound));

// Go matches what is typed against every item in view that it does not find itself, in one call.
// Its answer is the items that fit, the best first, with where each label fits.
const { data: hits } = useQuery(() => ({
  ...matchesQuery({
    typed: search.value.words,
    choices: listed.value.map(({ item }) => [item.label, item.words]),
    limit: MATCH_LIMIT,
  }),
  enabled: isTyped.value,
  placeholderData: (shownBefore) => shownBefore,
}));
const found = computed(() => {
  const foundByGo = entries.value
    .filter(({ paletteGroup }) => paletteGroup.isFound)
    .map((entry) => ({ ...entry, ranges: entry.item.ranges ?? [] }));
  if (!isTyped.value) {
    return [...foundByGo, ...listed.value.map((entry) => ({ ...entry, ranges: [] as Range[] }))];
  }
  return [
    ...foundByGo,
    ...(hits.value ?? [])
      .filter((hit) => hit.choice < listed.value.length)
      .map((hit) => ({ ...listed.value[hit.choice], ranges: hit.ranges?.at(0) ?? [] })),
  ];
});

// A group in view with others shows its first items, then a row that says how many more it has and
// narrows the palette to it.
const GROUP_LIMIT = 6;
const shownGroups = computed(() =>
  [...Map.groupBy(found.value, (entry) => entry.paletteGroup)].map(([paletteGroup, entries]) => {
    const isTrimmed = groupId.value === "" && entries.length > GROUP_LIMIT;
    const items = entries.slice(0, isTrimmed ? GROUP_LIMIT : undefined).map((entry) => ({
      ...entry.item,
      ranges: entry.ranges,
      disabled: entry.item.isOff,
      keys: entry.item.shortcuts.at(0)?.split("_"),
      onSelect: () => pickItem(entry.item),
    }));
    const more = {
      id: `more:${paletteGroup.id}`,
      label: formatCount(entries.length - GROUP_LIMIT, `more ${paletteGroup.noun}`),
      class: "min-h-6.5 ps-14.5",
      ui: { itemLabel: "text-12 font-normal text-secondary" },
      ranges: [] as Range[],
      onSelect: () => (groupId.value = paletteGroup.id),
    };

    return {
      id: paletteGroup.id,
      // A group handed over by a caller has its label in the search box.
      label: asked ? undefined : paletteGroup.label,
      count: entries.length,
      ignoreFilter: true,
      items: isTrimmed ? [...items, more] : items,
    };
  }),
);
const placeholder = computed(
  () =>
    groups.value.find((paletteGroup) => paletteGroup.id === groupId.value)?.label ??
    "Search settings, commands and help",
);

// The foot has the buttons of the row the keys or the pointer stand on.
const pickedId = ref("");
const picked = computed(() => found.value.find((entry) => entry.item.id === pickedId.value)?.item);

function keepPicked(highlighted?: { value: unknown }) {
  pickedId.value = (highlighted?.value as { id?: string } | undefined)?.id ?? "";
}

// The palette closes before the item runs, so that an item which opens it anew, as a command that
// hands over a list, leaves it open on that.
function pickItem(item: PaletteItem) {
  if (item.switched === undefined) {
    emit("close");
  }
  void item.act.run();
}

function pickOtherAct(item: PaletteItem) {
  emit("close");
  void item.otherAct?.run();
}

// Backspace in an empty box leaves the group handed over, for every group.
function leaveGroup(event: KeyboardEvent) {
  if (event.key === "Backspace" && typed.value === "") {
    groupId.value = "";
  }
}
</script>

<template>
  <UModal
    description="Find a definition, a text, a file, a setting, a command, a page, a workspace or a help page."
    title="Search and commands"
    :ui="{ content: 'top-14 translate-y-0 sm:max-w-195' }"
  >
    <template #content>
      <!--
        The component takes no listener of the keys, so an element around it hears them. Escape is
        heard before the component, which would empty the box at the first one and close at the
        second.
      -->
      <div class="contents" @keydown="leaveGroup" @keydown.esc.capture.stop="emit('close')">
        <UCommandPalette
          v-model:search-term="typed"
          class="h-140"
          :groups="shownGroups"
          :placeholder="placeholder"
          @highlight="keepPicked"
        >
          <template #close>
            <UKbd value="escape" />
          </template>
          <template #group-label="{ group, label }">
            {{ label }}
            <span class="font-normal">{{ group.count }}</span>
          </template>
          <template #item-leading="{ item }">
            <span
              v-if="item.icon"
              class="flex size-7.5 shrink-0 items-center justify-center text-dimmed"
            >
              <img v-if="item.picture" alt="" class="size-7.5 object-contain" :src="item.picture" />
              <UIcon v-else class="size-4" :name="item.icon" />
            </span>
          </template>
          <template #item-label="{ item }">
            <MatchedText :ranges="item.ranges" :text="item.label ?? ''" />
          </template>
          <template #item-description="{ item }">
            <MatchedText :ranges="item.descriptionRanges" :text="item.description ?? ''" />
          </template>
          <template #item-trailing="{ item, ui }">
            <USwitch
              v-if="item.switched"
              class="pointer-events-none"
              :model-value="Boolean(item.switched.value)"
            />
            <span v-else :class="ui.itemTrailingKbds()">
              <UKbd v-for="key in item.keys" :key="key" :value="key" />
            </span>
          </template>
          <template #empty>Nothing found.</template>
          <template #footer>
            <div class="flex h-7 items-center gap-3.5 text-12 text-dimmed">
              <span
                v-for="mark in PALETTE_MARKS"
                :key="mark.prefix"
                class="flex items-center gap-1.5"
              >
                <UKbd :value="mark.prefix" />{{ mark.label }}
              </span>
              <span v-if="groupId !== ''" class="flex items-center gap-1.5">
                <UKbd value="Backspace" />every group
              </span>
              <span class="ml-auto flex gap-1.5">
                <UButton
                  v-if="picked?.otherAct"
                  :label="picked.otherAct.label"
                  size="sm"
                  variant="ghost"
                  @click="pickOtherAct(picked)"
                />
                <UButton
                  v-if="picked"
                  color="primary"
                  size="sm"
                  variant="solid"
                  @click="pickItem(picked)"
                >
                  {{ picked.act.label }}
                  <span class="opacity-70">↵</span>
                </UButton>
              </span>
            </div>
          </template>
        </UCommandPalette>
      </div>
    </template>
  </UModal>
</template>
