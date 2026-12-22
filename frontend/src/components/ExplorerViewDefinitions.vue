<script setup lang="ts">
import type { TreeItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { computed, ref, watch } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { formatNumber } from "@/lib/format";
import { findDatabaseIcon } from "@/lib/game";
import { ORIGIN_AGENT_FOLDER, ORIGIN_VANILLA } from "@/lib/origin";
import { useKept } from "@/lib/useKept";
import { databasesQuery, definitionListsQuery } from "@/queries/editor";
import type { Site } from "@internal/document";
import type { Root } from "@internal/files";
import type { Range } from "@internal/jomini";
import type { Definition } from "@internal/loadorder";
import type { Hit } from "@internal/match";
import { SettingKey } from "@services/app";
import type { DefinitionOptions, ListedDatabase } from "@services/editor";

import MatchedText from "./MatchedText.vue";

const {
  name,
  roots,
  found = undefined,
} = defineProps<{
  /** Names the tree for what it keeps of itself: its open rows. */
  name: string;
  /** The roots whose definitions it lists, in load order. */
  roots: Root[];
  /**
   * The definitions the find box found, which the tree lists alone, each under its origin and its
   * database. Undefined while nothing is sought.
   */
  found?: Hit<Definition>[];
}>();

const emit = defineEmits<{
  /** The user opened a definition where a root's file writes it: for a look, or to keep its tab. */
  open: [definition: Definition, site: Site, isPreview: boolean];
  /** The user asked for the definitions a root's files define of a database, as a Sheet. */
  openSheet: [database: string, origin: string];
  /** The user selected a row, for which the explorer's other trees let go of theirs. */
  pick: [];
}>();

/** A row as Nuxt UI's tree takes one, with what PMT draws on it. */
interface ListedItem extends TreeItem {
  /** What names it among the tree's: its origin, then its database, its group and its key. */
  id: string;
  children?: ListedItem[];
  /** What stands dimmed at its end: how many it holds, or the end of a definition's key. */
  trailing?: string;
  /** Where what is typed in the find box fits the label. */
  ranges?: Range[];
  /** A mod's origin color, for its row's bar and its name, each where a setting says so. */
  barColor?: string;
  nameColor?: string;
  /** The database and the origin of a database's row, which opens as a Sheet. */
  sheet?: [database: string, origin: string];
}

/** How many definitions a list shows at first, and how many more each time it is asked. */
const FEW = 8;
const MORE = 200;

const { readSetting } = useSettings();
const { workspaceId, describeOrigin } = useOpenedWorkspace();

function makeId(...parts: string[]) {
  return JSON.stringify(parts);
}

function makeListId(options: DefinitionOptions) {
  const { origin, database, subgroup } = options;

  return subgroup === "" ? makeId(origin, database) : makeId(origin, database, subgroup);
}

// The agent folder is no root of the game's, so nothing it holds is a definition.
const origins = computed(() => [
  ...new Set(roots.map((root) => root.origin).filter((origin) => origin !== ORIGIN_AGENT_FOLDER)),
]);

// The open rows are kept with the workspace. A root's is its origin, a database's has its origin
// before it, and a subgroup's both.
const expanded = useKept<string[]>(
  () => ({ workspace: workspaceId.value }),
  `explorer.${name}.openDefinitions`,
  [],
);
const limits = ref<Record<string, number>>({});

watch(workspaceId, () => (limits.value = {}));

// Go is asked once for every open root, and once for every open database and subgroup below one.
// The game has no row to open: its databases stand straight under its section's header. What the
// find box found is listed under the databases of every root.
const openOrigins = computed(() =>
  origins.value.filter(
    (origin) => origin === ORIGIN_VANILLA || expanded.value.includes(makeId(origin)),
  ),
);
// What was listed stays while Go is asked again, so that opening one row does not empty the others.
const { data: databases } = useQuery(() => ({
  ...databasesQuery(found ? origins.value : openOrigins.value),
  placeholderData: (previous) => previous,
}));
const asked = computed(() => {
  const open = new Set(expanded.value);

  return openOrigins.value.flatMap((origin) =>
    (databases.value?.[origin] ?? []).flatMap((database) =>
      listAsked({ origin, database: database.key, subgroup: "", limit: 0 }, open),
    ),
  );
});
const { data: definitionLists } = useQuery(() => ({
  ...definitionListsQuery(asked.value),
  placeholderData: (previous) => previous,
}));
const listsById = computed(
  () => new Map((definitionLists.value ?? []).map((listed) => [makeListId(listed), listed])),
);

/** Returns the lists to ask Go for of an open database or subgroup, and of its open subgroups. */
function listAsked(options: DefinitionOptions, open: Set<string>): DefinitionOptions[] {
  const listId = makeListId(options);
  if (!open.has(listId)) {
    return [];
  }

  return [
    { ...options, limit: limits.value[listId] ?? FEW },
    ...(listsById.value.get(listId)?.subgroups ?? []).flatMap((subgroup) =>
      listAsked({ ...options, subgroup: subgroup.key }, open),
    ),
  ];
}

function showMore(listId: string) {
  limits.value = { ...limits.value, [listId]: (limits.value[listId] ?? FEW) + MORE };
}

// A row that opens has one row below it until Go has said what it holds.
function listPending(id: string): ListedItem[] {
  return [{ id: makeId(id, "pending"), label: "Listing…", disabled: true }];
}

function makeDefinitionItem(
  definition: Definition,
  options: DefinitionOptions,
  ranges: Range[] = [],
): ListedItem {
  // The row opens the copy the root's own file writes, which is not the first where it loses.
  const copy = definition.copies?.find((other) => other.origin === options.origin);
  // Under a subgroup a key is said by what it adds to the subgroup's key, as ".02" of a namespace.
  const keyEnd = definition.key.startsWith(options.subgroup)
    ? definition.key.slice(options.subgroup.length)
    : definition.key;

  return {
    id: makeId(options.origin, options.database, options.subgroup, definition.key),
    label: definition.title || definition.key,
    trailing: definition.title ? keyEnd : "",
    ranges,
    // A key is in the code's font, at the end of a row or as its label where it has no title.
    ui: definition.title ? { linkTrailing: "font-mono" } : { linkLabel: "font-mono text-11" },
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
    ...(listed.subgroups ?? []).map((subgroup) => {
      const within = { ...options, subgroup: subgroup.key };

      return {
        id: makeListId(within),
        label: subgroup.title || subgroup.key,
        ui: subgroup.title ? undefined : { linkLabel: "font-mono text-11" },
        trailing: formatNumber(subgroup.count),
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

function makeDatabaseItem(
  origin: string,
  database: ListedDatabase,
  children: ListedItem[],
): ListedItem {
  return {
    id: makeId(origin, database.key),
    label: database.label,
    icon: findDatabaseIcon(database.key),
    trailing: formatNumber(database.count),
    sheet: [database.key, origin],
    ui: { linkLabel: "block first-letter:uppercase" },
    children,
  };
}

// A mod's row is bold, with a bar in its origin color and its name in that color where the
// settings say so, as in the files' tree. The game has no row: its databases stand for it.
function listOriginItems(origin: string, children: ListedItem[]): ListedItem[] {
  const { name: label, color } = describeOrigin(origin);

  return origin === ORIGIN_VANILLA
    ? children
    : [
        {
          id: makeId(origin),
          label,
          class: "font-semibold",
          barColor: readSetting(SettingKey.ModColorsSetting) ? color : "",
          nameColor: readSetting(SettingKey.ModNamesSetting) ? color : "",
          children,
        },
      ];
}

const listedItems = computed(() =>
  origins.value.flatMap((origin) => {
    const databaseItems =
      databases.value === undefined || !openOrigins.value.includes(origin)
        ? listPending(origin)
        : (databases.value[origin] ?? []).map((database) =>
            makeDatabaseItem(
              origin,
              database,
              listRows({ origin, database: database.key, subgroup: "", limit: 0 }),
            ),
          );

    return listOriginItems(origin, databaseItems);
  }),
);

// What the find box found stands under the copy a root of the tree's writes, in the order of the
// databases Go lists.
const foundItems = computed(() => {
  const byOrigin = new Map<string, Map<string, ListedItem[]>>();
  for (const { choice, ranges } of found ?? []) {
    const copy = choice.copies?.find((other) => origins.value.includes(other.origin));
    if (copy === undefined) {
      continue;
    }

    const byDatabase = byOrigin.get(copy.origin) ?? new Map<string, ListedItem[]>();
    const options = { origin: copy.origin, database: choice.database, subgroup: "", limit: 0 };
    // Go gives where the search fits the title, then where it fits the key.
    const labelRanges = ranges?.at(choice.title ? 0 : 1) ?? [];

    byOrigin.set(copy.origin, byDatabase);
    byDatabase.set(choice.database, [
      ...(byDatabase.get(choice.database) ?? []),
      makeDefinitionItem(choice, options, labelRanges),
    ]);
  }

  return origins.value.flatMap((origin) => {
    const byDatabase = byOrigin.get(origin);

    return byDatabase === undefined
      ? []
      : listOriginItems(
          origin,
          (databases.value?.[origin] ?? []).flatMap((database) => {
            const definitionItems = byDatabase.get(database.key);

            return definitionItems === undefined
              ? []
              : makeDatabaseItem(origin, database, definitionItems);
          }),
        );
  });
});

const items = computed(() => (found ? foundItems.value : listedItems.value));

// What was found stands open, but for the rows the user folds, which are not kept.
const foldedFound = ref<string[]>([]);
const foundOpenIds = computed(() => foundItems.value.flatMap(listOpenIds));
const shownExpanded = computed({
  get: () =>
    found ? foundOpenIds.value.filter((id) => !foldedFound.value.includes(id)) : expanded.value,
  set: (ids: string[]) => {
    if (found) {
      foldedFound.value = foundOpenIds.value.filter((id) => !ids.includes(id));
    } else {
      expanded.value = ids;
    }
  },
});

function listOpenIds(item: ListedItem): string[] {
  return item.children ? [item.id, ...item.children.flatMap(listOpenIds)] : [];
}

const selected = ref<ListedItem>();

function pick(item: ListedItem | undefined) {
  if (item !== undefined) {
    emit("pick");
  }
}

function clearSelection() {
  selected.value = undefined;
}

/** Folds every row of the tree. */
function collapseAll() {
  expanded.value = [];
}

defineExpose({
  collapseAll,
  /** Lets go of the tree's selected row, as another tree of the explorer has the user's. */
  clearSelection,
});
</script>

<template>
  <!-- A row is no button, so that a database's row can hold its own. -->
  <UTree
    v-model="selected"
    v-model:expanded="shownExpanded"
    :as="{ link: 'div' }"
    class="min-h-0"
    :get-key="(item) => item.id"
    :items="items"
    :ui="{
      link: 'focus-visible:before:bg-accented focus-visible:before:outline-none',
      linkTrailing: 'text-11',
    }"
    virtualize
    @update:model-value="pick"
  >
    <template #item-leading="{ item, expanded: isExpanded }">
      <span
        v-if="item.barColor"
        class="absolute inset-y-0 start-0 w-0.75"
        :style="{ background: item.barColor }"
      />
      <UIcon
        v-if="item.children"
        class="size-3.5 shrink-0 text-dimmed"
        :name="isExpanded ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
      />
      <span v-else class="w-3.5 shrink-0" />
      <UIcon v-if="item.icon" class="size-3.5 shrink-0" :name="item.icon" />
    </template>
    <template #item-label="{ item }">
      <MatchedText
        :ranges="item.ranges"
        :style="{ color: item.nameColor || undefined }"
        :text="item.label ?? ''"
      />
    </template>
    <template #item-trailing="{ item }">
      <UButton
        v-if="item.sheet"
        :aria-label="`Open ${item.label} as a Sheet`"
        class="-my-1 opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100"
        color="neutral"
        icon="i-lucide-table"
        size="xs"
        title="Open as a Sheet"
        variant="ghost"
        @click.stop="emit('openSheet', ...item.sheet)"
      />
      {{ item.trailing }}
    </template>
  </UTree>
</template>
