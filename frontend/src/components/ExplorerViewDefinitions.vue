<script setup lang="ts">
import type { TreeItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { computed, ref, watch } from "vue";

import { useSettings } from "@/app/useSettings";
import { formatNumber } from "@/lib/format";
import { readKept, writeKept } from "@/lib/kept";
import { describeOrigin, ORIGIN_AGENT_FOLDER, ORIGIN_VANILLA } from "@/lib/origin";
import { databasesQuery, definitionListsQuery } from "@/queries/editor";
import type { Site } from "@internal/document";
import type { Root } from "@internal/files";
import type { Definition } from "@internal/loadorder";
import type { DefinitionOptions } from "@services/editor";

const { name, roots } = defineProps<{
  /** Names the tree for what it keeps of itself: its open rows. */
  name: string;
  /** The roots whose definitions it lists, in load order. */
  roots: Root[];
}>();

const emit = defineEmits<{
  /** The user opened a definition at the site a root's file writes it: for a look, or to keep its tab. */
  open: [definition: Definition, site: Site, isPreview: boolean];
}>();

/** A row as Nuxt UI's tree takes one, with what PMT draws on it. */
interface ListedItem extends TreeItem {
  /** What names it among the tree's: its origin, then its database, its group and its key. */
  id: string;
  children?: ListedItem[];
  /** What stands dimmed at its end: how many it holds, or the end of a definition's key. */
  words?: string;
  /** The origin color of a root's. */
  color?: string;
}

/** How many definitions a list shows at first, and how many more each time it is asked. */
const FEW = 8;
const MORE = 200;

const { openWorkspace, workspaceId } = useSettings();

function makeId(...parts: string[]) {
  return JSON.stringify(parts);
}

function makeListId(options: DefinitionOptions) {
  const { origin, database, groupName } = options;

  return groupName === "" ? makeId(origin, database) : makeId(origin, database, groupName);
}

// The agent folder is no root of the game's, so nothing it holds is a definition.
const origins = computed(() => [
  ...new Set(roots.map((root) => root.origin).filter((origin) => origin !== ORIGIN_AGENT_FOLDER)),
]);

// The open rows are kept with the workspace. A root's is its origin, a database's has its origin
// before it, and a group's both.
const expanded = ref<string[]>([]);
const limits = ref<Record<string, number>>({});

function nameKept() {
  return `explorer.${name}.openDefinitions`;
}

watch(
  workspaceId,
  (id) => {
    expanded.value = readKept({ workspace: id }, nameKept(), []);
    limits.value = {};
  },
  { immediate: true },
);

function setExpanded(ids: string[]) {
  expanded.value = ids;
  writeKept({ workspace: workspaceId.value }, nameKept(), ids);
}

// Go is asked once for every open root, and once for every open database and group below one.
// The game has no row to open: its databases stand straight under its section's header.
const openOrigins = computed(() =>
  origins.value.filter(
    (origin) => origin === ORIGIN_VANILLA || expanded.value.includes(makeId(origin)),
  ),
);
const asked = computed(() =>
  expanded.value.flatMap((id): DefinitionOptions[] => {
    const [origin = "", database, groupName = ""] = JSON.parse(id) as string[];
    const isShown =
      openOrigins.value.includes(origin) &&
      (groupName === "" || expanded.value.includes(makeId(origin, database ?? "")));

    return database === undefined || !isShown
      ? []
      : [{ origin, database, groupName, limit: limits.value[id] ?? FEW }];
  }),
);
// What was listed stays while Go is asked again, so that opening one row does not empty the others.
const { data: databases } = useQuery(() => ({
  ...databasesQuery(openOrigins.value),
  placeholderData: (previous) => previous,
}));
const { data: definitionLists } = useQuery(() => ({
  ...definitionListsQuery(asked.value),
  placeholderData: (previous) => previous,
}));
const listsById = computed(
  () => new Map((definitionLists.value ?? []).map((listed) => [makeListId(listed), listed])),
);

function showMore(listId: string) {
  limits.value = { ...limits.value, [listId]: (limits.value[listId] ?? FEW) + MORE };
}

// A row that opens has one row below it until Go has said what it holds.
function listPending(id: string): ListedItem[] {
  return [{ id: makeId(id, "pending"), label: "Listing…", disabled: true }];
}

/** A row's words in the code's font, as a key is written, and a row's label in it. */
const CODE_WORDS = { linkTrailing: "font-mono text-11" };
const CODE_LABEL = { linkLabel: "font-mono text-11" };

function makeDefinitionItem(definition: Definition, options: DefinitionOptions): ListedItem {
  // The row opens the copy the root's own file writes, which is not the first where it loses.
  const copy = definition.copies?.find((other) => other.origin === options.origin);
  // Under a group the key is said by what it adds to the group's name, as ".02" of a namespace.
  const keyEnd = definition.key.startsWith(options.groupName)
    ? definition.key.slice(options.groupName.length)
    : definition.key;

  return {
    id: makeId(options.origin, options.database, options.groupName, definition.key),
    label: definition.title || definition.key,
    words: definition.title ? keyEnd : "",
    ui: CODE_WORDS,
    onSelect: (selectEvent) => {
      if (copy !== undefined) {
        // The second click of a double click keeps the tab.
        emit("open", definition, copy.site, selectEvent.detail.originalEvent.detail < 2);
      }
    },
  };
}

function listRows(options: DefinitionOptions): ListedItem[] {
  const listId = makeListId(options);
  const listed = listsById.value.get(listId);
  if (listed === undefined) {
    return listPending(listId);
  }

  const definitions = listed.definitions ?? [];
  const rest = listed.count - definitions.length;

  return [
    ...(listed.groups ?? []).map((definitionGroup) => {
      const within = { ...options, groupName: definitionGroup.name };

      return {
        id: makeListId(within),
        label: definitionGroup.title || definitionGroup.name,
        ui: definitionGroup.title ? undefined : CODE_LABEL,
        words: formatNumber(definitionGroup.count),
        children: listRows(within),
      };
    }),
    ...definitions.map((definition) => makeDefinitionItem(definition, options)),
    ...(rest > 0
      ? [
          {
            id: makeId(listId, "more"),
            label: `${formatNumber(rest)} more`,
            class: "text-dimmed",
            onSelect: (selectEvent: Event) => {
              selectEvent.preventDefault();
              showMore(listId);
            },
          },
        ]
      : []),
  ];
}

function listDatabaseItems(origin: string): ListedItem[] {
  if (databases.value === undefined || !openOrigins.value.includes(origin)) {
    return listPending(origin);
  }

  return (databases.value[origin] ?? []).map((database) => ({
    id: makeId(origin, database.key),
    label: database.label,
    icon: database.iconName,
    words: formatNumber(database.count),
    ui: { linkLabel: "block first-letter:uppercase" },
    children: listRows({ origin, database: database.key, groupName: "", limit: 0 }),
  }));
}

const items = computed<ListedItem[]>(() =>
  origins.value.flatMap((origin) => {
    const described = openWorkspace.value ? describeOrigin(openWorkspace.value, origin) : null;

    return origin === ORIGIN_VANILLA
      ? listDatabaseItems(origin)
      : {
          id: makeId(origin),
          label: described?.name ?? "",
          color: described?.color,
          class: "font-semibold",
          children: listDatabaseItems(origin),
        };
  }),
);

function findId(item: ListedItem) {
  return item.id;
}

/** Folds every row of the tree. */
function collapseAll() {
  setExpanded([]);
}

defineExpose({ collapseAll });
</script>

<template>
  <UTree
    class="h-full min-h-0"
    color="neutral"
    :expanded="expanded"
    :get-key="findId"
    :items="items"
    size="xs"
    :ui="{ link: 'text-(length:--panel-text-size) text-toned', linkTrailing: 'ps-2 text-dimmed' }"
    virtualize
    @update:expanded="setExpanded"
  >
    <template #item-leading="{ item, expanded: isExpanded }">
      <UIcon
        v-if="item.children"
        class="size-3.5 shrink-0 text-dimmed"
        :name="isExpanded ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
      />
      <span v-else class="w-3.5 shrink-0" />
      <span
        v-if="item.color"
        class="h-3.5 w-0.75 shrink-0 rounded-full"
        :style="{ background: item.color }"
      />
      <UIcon v-if="item.icon" class="size-3.5 shrink-0" :name="item.icon" />
    </template>
    <template #item-trailing="{ item }">{{ item.words }}</template>
  </UTree>
</template>
