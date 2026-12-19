<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";
import { useRouter } from "vue-router";

import { keepRecentId, listRecentIds } from "@/app/commands";
import { PAGES } from "@/app/pages";
import { COMMAND_PREFIX, PALETTE_GROUPS, splitTyped } from "@/app/palette";
import type { PaletteItem, PaletteSources } from "@/app/palette";
import { findLastAddress } from "@/app/router";
import { useCommands } from "@/app/useCommands";
import { useFrame } from "@/app/useFrame";
import { FRAME_SETTINGS, useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import MatchedText from "@/components/MatchedText.vue";
import { matchesQuery } from "@/queries/app";
import type { Range } from "@internal/jomini";
import { SettingControl } from "@services/app";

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

// What the groups list: every item of the groups that the typed mark, or the group handed over,
// leaves in view. A page of a workspace is listed while one is open and its settings show the page.
// A command is recently used once it was picked here, and not where a shortcut or a menu ran it.
const search = computed(() => splitTyped(typed.value));
const hiddenPages = computed(() => readSetting<string[]>(FRAME_SETTINGS.hiddenPages, []));
const sources = computed<PaletteSources>(() => ({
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
  pickSetting: (setting) =>
    setting.control === SettingControl.ControlSwitch
      ? writeSetting(setting.key, !setting.value)
      : frame.openSettings(setting.key),
  openHelp: frame.openHelp,
}));
const listed = computed(() =>
  PALETTE_GROUPS.filter((paletteGroup) => {
    if (groupId.value !== "") {
      return paletteGroup.id === groupId.value;
    }
    return search.value.prefix === "" || paletteGroup.prefix === search.value.prefix;
  }).flatMap((paletteGroup) =>
    paletteGroup.list(sources.value).map((item) => ({ paletteGroup, item })),
  ),
);

// Go matches what is typed against every item in view, in one call. Its answer is the items that
// fit, the best first, with where each label fits.
const MATCH_LIMIT = 50;
const { data: hits } = useQuery(() => ({
  ...matchesQuery({
    typed: search.value.words,
    choices: listed.value.map(({ item }) => [item.label, item.words]),
    limit: MATCH_LIMIT,
  }),
  enabled: search.value.words !== "",
  placeholderData: (shownBefore) => shownBefore,
}));
const found = computed(() => {
  if (search.value.words === "") {
    return listed.value.map((entry) => ({ ...entry, ranges: [] as Range[] }));
  }
  return (hits.value ?? [])
    .filter((hit) => hit.choice < listed.value.length)
    .map((hit) => ({ ...listed.value[hit.choice], ranges: hit.ranges?.at(0) ?? [] }));
});

// A group in view with others shows its first items, then one that narrows the palette to it.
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
      label: `${entries.length - GROUP_LIMIT} more…`,
      icon: "i-lucide-ellipsis",
      suffix: "",
      ranges: [] as Range[],
      onSelect: () => (groupId.value = paletteGroup.id),
    };

    return {
      id: paletteGroup.id,
      label: paletteGroup.label,
      ignoreFilter: true,
      items: isTrimmed ? [...items, more] : items,
    };
  }),
);
const placeholder = computed(
  () =>
    PALETTE_GROUPS.find((paletteGroup) => paletteGroup.id === groupId.value)?.label ??
    "Search settings, commands and help",
);

// The palette closes before the item runs, so that an item which opens it anew, as a command that
// hands over a list, leaves it open on that.
function pickItem(item: PaletteItem) {
  if (item.switched === undefined) {
    emit("close");
  }
  void item.run();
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
    description="Find a setting, a command, a page, a workspace or a help page."
    title="Search and commands"
    :ui="{ content: 'top-20 translate-y-0 sm:max-w-2xl' }"
  >
    <template #content>
      <!-- The component takes no listener of the keys, so an element around it hears them. -->
      <div class="contents" @keydown="leaveGroup">
        <UCommandPalette
          v-model:search-term="typed"
          class="h-112"
          :groups="shownGroups"
          :placeholder="placeholder"
        >
          <template #item-label="{ item }">
            <MatchedText :ranges="item.ranges" :text="item.label ?? ''" />
            <span class="ml-2 text-dimmed">{{ item.suffix }}</span>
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
            <p class="flex items-center gap-1.5 text-11 text-dimmed">
              <UKbd :value="COMMAND_PREFIX" /> commands, pages, workspaces and settings alone
              <template v-if="groupId !== ''"><UKbd value="Backspace" /> every group</template>
            </p>
          </template>
        </UCommandPalette>
      </div>
    </template>
  </UModal>
</template>
