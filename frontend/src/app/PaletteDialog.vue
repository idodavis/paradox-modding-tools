<script setup lang="ts">
import type { CommandPaletteItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { refDebounced } from "@vueuse/core";
import { computed, ref } from "vue";
import { useRouter } from "vue-router";

import type { PickedList } from "@/app/commands";
import { HELP_TERMS } from "@/app/help";
import {
  FILES_GROUP,
  PALETTE_GROUPS,
  PALETTE_MARKS,
  WORKSPACES_GROUP,
  makeCommandItem,
  makeDefinitionItem,
  makeFileItem,
  makeHelpItem,
  makeLocalizationKeyItem,
  makeSettingItem,
  makeTextItem,
  makeWorkspaceItem,
  splitTyped,
} from "@/app/palette";
import type { PaletteAct, PaletteGroup, PaletteItem } from "@/app/palette";
import { findLastAddress } from "@/app/router";
import { useCommands } from "@/app/useCommands";
import { useFrame } from "@/app/useFrame";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import { findOwnWindow, holdsPage } from "@/app/windows";
import MatchedText from "@/components/MatchedText.vue";
import { formatCount } from "@/lib/format";
import { TYPING_REST } from "@/lib/match";
import { makeFileTab } from "@/lib/tabs";
import { appWindowsQuery, matchesQuery } from "@/queries/app";
import { databasesQuery } from "@/queries/editor";
import { foundDefinitionsQuery, foundFilesQuery } from "@/queries/search";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Range } from "@internal/jomini";
import { SettingControl } from "@services/app";

const { asked = undefined } = defineProps<{
  /** A list of a caller's own, shown alone for one of its items to be picked. Its id is groupId. */
  asked?: PickedList;
}>();
const emit = defineEmits<{ close: [] }>();

/** What is typed in the search box. */
const typed = defineModel<string>("typed", { required: true });
/** The id of the one group a command handed over to pick from, and "" for every group. */
const groupId = defineModel<string>("groupId", { required: true });

const router = useRouter();
const frame = useFrame();
const { commands, runCommand } = useCommands();
const { settings, writeSetting } = useSettings();
const { openWorkspace, workspaceId, origins, describeOrigin, describePath } = useOpenedWorkspace();
const { workspacesState, enterWorkspace } = useWorkspaces();
const workbenchStore = useWorkbenchStore();

// The groups that the typed mark, or the group handed over, leaves in view.
const search = computed(() => splitTyped(typed.value));
const isTyped = computed(() => search.value.words !== "");
const groupsInView = computed<PaletteGroup[]>(() => {
  if (asked) {
    return [{ id: asked.id, label: asked.label, noun: asked.noun, marks: [], isFound: false }];
  }
  return PALETTE_GROUPS.filter((paletteGroup) =>
    groupId.value === ""
      ? paletteGroup.marks.includes(search.value.prefix)
      : paletteGroup.id === groupId.value,
  );
});

// What Go finds in the open workspace for what is typed, asked once the typing rests: the
// definitions with their texts, and the files, which their own group lists with nothing typed too.
const MATCH_LIMIT = 50;
const restedWords = refDebounced(
  computed(() => search.value.words),
  TYPING_REST,
);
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

// What a found definition's database is called: what one of its definitions is, as "Trait".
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

function nameDatabase(key: string) {
  const label = databases.value.get(key)?.singularLabel || key;

  return label.charAt(0).toUpperCase() + label.slice(1);
}

function describeFile(path: string) {
  return describePath(path)?.relativePath ?? path;
}

// An app window that holds no page, as the Terminal's, stays on what it shows.
const { data: appWindows } = useQuery(appWindowsQuery);

function openFile(path: string, range?: Range) {
  void workbenchStore.openTab(makeFileTab(path, false), range === undefined ? {} : { range });

  if (holdsPage(findOwnWindow(appWindows.value))) {
    void router.push(findLastAddress("workbench", workspaceId.value));
  }
}

// Every group's items, by the group's id. A group that Go finds lists none until words are typed,
// but for the files where a command handed their group over.
const itemsOf = computed<Record<string, PaletteItem[]>>(() => {
  const definitionHits = isTyped.value ? foundDefinitions.value : undefined;
  const fileHits = isTyped.value || groupId.value === FILES_GROUP ? (foundFiles.value ?? []) : [];

  return {
    settings: settings.value.map((setting) =>
      makeSettingItem(setting, writeSetting, frame.openSettings),
    ),
    // The command that opens the palette is not listed inside it.
    commands: commands.value
      .filter(({ command }) => command.id !== "palette.open")
      .map((listed) => makeCommandItem(listed, runCommand)),
    [WORKSPACES_GROUP]: (workspacesState.value.data ?? []).map((workspace) =>
      makeWorkspaceItem(workspace, workspace.id === workspaceId.value, enterWorkspace),
    ),
    help: HELP_TERMS.map((helpTerm) => makeHelpItem(helpTerm, frame.openHelp)),
    definitions: (definitionHits?.definitions ?? []).flatMap((hit) =>
      makeDefinitionItem(hit, nameDatabase, describeFile, openFile, workbenchStore.overrideAt),
    ),
    texts: (definitionHits?.texts ?? []).flatMap((hit) =>
      makeTextItem(hit, nameDatabase, openFile),
    ),
    keys: (definitionHits?.texts ?? []).flatMap((hit) =>
      makeLocalizationKeyItem(hit, describeFile, openFile),
    ),
    [FILES_GROUP]: fileHits.map((hit) =>
      makeFileItem(hit, describeOrigin(hit.choice.origin), openFile),
    ),
    ...(asked && {
      [asked.id]: asked.items().map((item) => ({
        id: `${asked.id}:${item.id}`,
        label: item.label,
        icon: "",
        act: { label: "Pick", run: item.run },
      })),
    }),
  };
});
const entries = computed(() =>
  groupsInView.value.flatMap((paletteGroup) =>
    (itemsOf.value[paletteGroup.id] ?? []).map((item) => ({ paletteGroup, item })),
  ),
);
const matched = computed(() => entries.value.filter(({ paletteGroup }) => !paletteGroup.isFound));

// Go matches what is typed against every item in view that it does not find itself, in one call.
// Its answer is the items that fit, the best first, with where each label fits.
const { data: matches } = useQuery(() => ({
  ...matchesQuery({
    typed: search.value.words,
    choices: matched.value.map(({ item }) => [item.label, item.searchText ?? ""]),
    limit: MATCH_LIMIT,
  }),
  enabled: isTyped.value,
  placeholderData: (shownBefore) => shownBefore,
}));
const shownEntries = computed(() => {
  if (!isTyped.value) {
    return entries.value;
  }
  const fitting = (matches.value ?? [])
    .filter((match) => match.choice < matched.value.length)
    .map((match) => {
      const { paletteGroup, item } = matched.value[match.choice];

      return { paletteGroup, item: { ...item, ranges: match.ranges?.at(0) ?? [] } };
    });

  return [...entries.value.filter(({ paletteGroup }) => paletteGroup.isFound), ...fitting];
});

// A group in view with others shows its first items, then a row that says how many more it has and
// narrows the palette to it. The groups stand in their own order, whatever Go found first.
const GROUP_LIMIT = 6;
const shownGroups = computed(() =>
  groupsInView.value.flatMap((paletteGroup) => {
    const items = shownEntries.value
      .filter((entry) => entry.paletteGroup === paletteGroup)
      .map((entry) => entry.item);
    if (items.length === 0) {
      return [];
    }

    const isTrimmed = groupId.value === "" && items.length > GROUP_LIMIT;
    const more: PaletteItem & CommandPaletteItem = {
      id: `more:${paletteGroup.id}`,
      label: formatCount(items.length - GROUP_LIMIT, `more ${paletteGroup.noun}`),
      icon: "",
      class: "min-h-6.5 ps-14.5",
      ui: { itemLabel: "text-12 font-normal text-secondary" },
      act: { label: "Show all", run: () => (groupId.value = paletteGroup.id), keepsOpen: true },
    };

    return [
      {
        id: paletteGroup.id,
        // A list handed over by a caller has its label in the search box.
        label: asked ? undefined : paletteGroup.label,
        count: items.length,
        ignoreFilter: true,
        items: (isTrimmed ? [...items.slice(0, GROUP_LIMIT), more] : items).map((item) => ({
          ...item,
          onSelect: () => pickAct(item.act),
        })),
      },
    ];
  }),
);
const placeholder = computed(() =>
  groupId.value === ""
    ? "Search settings, commands, Help, definitions, texts and files"
    : groupsInView.value[0]?.label,
);
// A mark typed alone awaits the words after it.
const emptyText = computed(
  () =>
    (!isTyped.value && PALETTE_MARKS.find((mark) => mark.prefix === search.value.prefix)?.hint) ||
    "Nothing found.",
);

// The foot has the buttons of the row the keys or the pointer stand on.
const pickedId = ref("");
const picked = computed(() =>
  shownGroups.value.flatMap(({ items }) => items).find((item) => item.id === pickedId.value),
);

// The palette closes before the act runs, so that an act which opens it anew, as a command that
// hands over a list, leaves it open on that.
function pickAct(act: PaletteAct) {
  if (!act.keepsOpen) {
    emit("close");
  }
  void act.run();
}

// Backspace in an empty box leaves the group handed over and shows every group again.
function leaveGroup(event: KeyboardEvent) {
  if (event.key === "Backspace" && typed.value === "") {
    groupId.value = "";
  }
}
</script>

<template>
  <UModal
    description="Find a setting, a command, a workspace, a term of Help, a definition, a text or a file."
    title="Search and commands"
    :ui="{ overlay: 'top-11 bottom-6', content: 'top-14 translate-y-0 sm:max-w-195' }"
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
          class="max-h-140"
          :groups="shownGroups"
          :input="{ ui: { leading: 'ps-4', base: 'ps-11' } }"
          :placeholder="placeholder"
          :ui="{ viewport: 'divide-y-0' }"
          @highlight="(highlighted) => (pickedId = highlighted?.value.id ?? '')"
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
              <img v-else-if="item.iconPicture" alt="" class="size-4" :src="item.iconPicture" />
              <UIcon v-else class="size-4" :name="item.icon" />
            </span>
          </template>
          <!-- The second line is drawn here, since a description slot draws one on every row. -->
          <template #item-label="{ item }">
            <span class="flex flex-col">
              <span class="truncate">
                <MatchedText :ranges="item.ranges" :text="item.label ?? ''" />
                <span
                  v-if="item.origin"
                  class="ms-2 font-normal"
                  :style="{ color: item.origin.color }"
                >
                  {{ item.origin.name }}
                </span>
                <span v-if="item.suffix" class="ms-2 font-normal text-dimmed">
                  {{ item.suffix }}
                </span>
              </span>
              <span
                v-if="item.details"
                class="truncate text-12 font-normal text-dimmed [&>*+*]:before:mx-1.5 [&>*+*]:before:text-dimmed [&>*+*]:before:content-['·']"
              >
                <MatchedText
                  v-for="detail in item.details"
                  :key="detail.text"
                  :class="{ 'font-mono text-11.5': detail.isCode, 'text-toned': detail.isToned }"
                  :ranges="detail.ranges"
                  :text="detail.text"
                />
              </span>
            </span>
          </template>
          <template #item-trailing="{ item, ui }">
            <USwitch
              v-if="item.setting?.control === SettingControl.ControlSwitch"
              class="pointer-events-none"
              :model-value="Boolean(item.setting.value)"
            />
            <!-- The list takes its own clicks and keys, which would pick the row. -->
            <span v-else-if="item.setting" @click.stop @keydown.stop>
              <USelect
                class="w-44"
                :items="item.setting.choices ?? []"
                label-key="label"
                :model-value="item.setting.value"
                size="sm"
                value-key="value"
                @update:model-value="(value) => writeSetting(item.setting.key, value)"
              />
            </span>
            <span v-else-if="item.shortcut" :class="ui.itemTrailingKbds()">
              <UKbd v-for="key in item.shortcut" :key="key" :value="key" />
            </span>
          </template>
          <template #empty>{{ emptyText }}</template>
          <template #footer>
            <div class="flex h-7.5 items-center gap-3.5 text-12 text-dimmed">
              <span
                v-for="mark in PALETTE_MARKS"
                :key="mark.prefix"
                class="flex items-center gap-1.5"
              >
                <UKbd :value="mark.prefix" />{{ mark.label }}
              </span>
              <span v-if="groupId !== ''" class="flex items-center gap-1.5">
                <UKbd value="Backspace" />goes back to every group
              </span>
              <span class="ml-auto flex gap-1.5">
                <UButton
                  v-if="picked?.otherAct"
                  :label="picked.otherAct.label"
                  size="sm"
                  variant="ghost"
                  @click="pickAct(picked.otherAct)"
                />
                <UButton
                  v-if="picked"
                  color="primary"
                  size="sm"
                  variant="solid"
                  @click="pickAct(picked.act)"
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
