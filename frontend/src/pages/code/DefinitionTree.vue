<script setup lang="ts">
import type { ContextMenuItem } from "@nuxt/ui";
import { FILE_TREE_DENSITY_PRESETS, type FileTreeDensityKeyword } from "@pierre/trees";
import { useMutation, useQuery } from "@pinia/colada";
import { useLocalStorage } from "@vueuse/core";
import { computed, shallowRef, watch } from "vue";

import { canCopyToMod, overrideEntry } from "@/app/commands";
import OriginChip from "@/components/OriginChip.vue";
import { toDatabaseColor } from "@/lib/databaseColor";
import { copyText } from "@/lib/feedback";
import { describeCount, describeError } from "@/lib/format";
import { workspaceKey } from "@/lib/storage";
import { databasesQuery, definitionsQuery } from "@/queries/editor";
import { useEditorStore } from "@/stores/editor";
import type { References } from "@/stores/search";
import { useSettingsStore } from "@/stores/settings";
import { useWindowsStore } from "@/stores/windows";
import { useWorkspaceStore, VANILLA } from "@/stores/workspace";
import type { DatabaseGroup, DefinitionsID, WorkspaceSymbol } from "@services/editor/models";
import * as editorApi from "@services/editor/service";

const { name, origins, shown } = defineProps<{
  /** What the lines that are open are kept under, for each workspace. */
  name: string;
  origins: string[];
  /** Whether it is in view. What has changed before is asked for then. */
  shown: boolean;
}>();
/** Whether any line is open. */
const isUnfolded = defineModel<boolean>("unfolded", { default: false });
const emit = defineEmits<{
  /** The user wants the active file shown among the files. */
  reveal: [];
}>();
defineExpose({ turnAll });

/** A line of the tree: an origin, a group, a database, a subgroup, a definition or the words under a list. */
interface Line {
  key: string;
  label: string;
  /** What stands dim at a definition's end: its key, or what the key adds to its subgroup. */
  detail?: string;
  origin?: string;
  icon?: string;
  color?: string;
  count?: number;
  /** Whether it is open until the user folds it. */
  isOpenFirst?: boolean;
  /** What to ask Go for once it is open. */
  asked?: DefinitionsID;
  /** The line whose list a click on this one makes longer. */
  longer?: string;
  symbol?: WorkspaceSymbol;
  /** Missing on a line that does not fold. */
  children?: Line[];
}

const FOLDED_GROUPS = ["Map", "Interface"];
const PAGE = 200;

const editor = useEditorStore();
const settings = useSettingsStore();
const windows = useWindowsStore();
const workspace = useWorkspaceStore();

/** Which lines down to the databases are open until turned: those of isOpenFirst, all or none. */
const base = useLocalStorage<"first" | "open" | "folded">(
  () => workspaceKey(workspace.activeId(), `code.definitionsBase.${name}`),
  "first",
  { writeDefaults: false },
);
/** The keys of the lines that the user opened or folded, so that they are not as base has them. */
const turned = useLocalStorage<string[]>(
  () => workspaceKey(workspace.activeId(), `code.definitions.${name}`),
  [],
  { writeDefaults: false },
);
/** The keys of the databases that were opened with all under them. Their subgroups are open until turned. */
const whole = useLocalStorage<string[]>(
  () => workspaceKey(workspace.activeId(), `code.definitionsWhole.${name}`),
  [],
  { writeDefaults: false },
);
const limits = shallowRef<Record<string, number>>({});

const { data: databases, error: databasesError } = useQuery(() => ({
  ...databasesQuery,
  enabled: shown && workspace.isOpen(),
}));
/** The lines down to the databases, which hold no definitions yet. */
const headings = computed(() =>
  (databases.value ?? [])
    .filter(({ origin }) => origins.includes(origin))
    .flatMap(({ origin, count, groups }): Line[] => {
      const children = (groups ?? []).map((group) => makeGroup(origin, group));

      return origin === VANILLA
        ? children
        : [{ key: origin, label: workspace.originName(origin), origin, count, children }];
    }),
);
/** The lists of the whole databases that are open in view and of all their subgroups, in one answer of Go. */
const everyAsked = computed(() =>
  listShown(headings.value).flatMap((line) =>
    line.asked && isOpen(line) && whole.value.includes(line.key)
      ? [{ ...line.asked, everySubgroup: true }]
      : [],
  ),
);
/**
 * The lists to ask Go for one by one: those of the open databases in view and of their open
 * subgroups, and of a whole database, those that were made longer.
 */
const asked = computed(() =>
  listShown(headings.value).flatMap((database) => {
    const { key, asked: id } = database;
    if (!id || !isOpen(database)) return [];
    const open = whole.value.includes(key) ? Object.keys(limits.value) : [key, ...turned.value];

    return [...new Set(open)]
      .filter((line) => line === key || line.startsWith(`${key}/`))
      .map((line) => ({
        ...id,
        subgroup: line.slice(key.length + 1),
        limit: limits.value[line] ?? PAGE,
      }));
  }),
);
const { data: everyList, error: everyError } = useQuery(() => ({
  ...definitionsQuery(everyAsked.value),
  enabled: shown && workspace.isOpen() && everyAsked.value.length > 0,
}));
const { data: lists, error: listsError } = useQuery(() => ({
  ...definitionsQuery(asked.value),
  enabled: shown && workspace.isOpen() && asked.value.length > 0,
}));
const lines = computed(() => fill(headings.value));
const expanded = computed(() =>
  listShown(lines.value).flatMap((line) => (isOpen(line) ? [line.key] : [])),
);
watch(
  () => headings.value.some(isOpen),
  (isAnyOpen) => (isUnfolded.value = isAnyOpen),
  { immediate: true },
);
const rowHeight = computed(
  () =>
    FILE_TREE_DENSITY_PRESETS[settings.value("code.density") as FileTreeDensityKeyword].itemHeight,
);
const virtualize = computed(() => ({ estimateSize: () => rowHeight.value }));

function makeGroup(origin: string, group: DatabaseGroup): Line {
  const children = (group.databases ?? []).map((database) => ({
    key: `${origin}/${database.name}`,
    label: database.label,
    icon: database.icon,
    color: toDatabaseColor(database.color),
    count: database.count,
    asked: {
      origin,
      database: database.name,
      subgroup: "",
      everySubgroup: false,
      limit: PAGE,
    },
    children: [],
  }));

  return {
    key: `${origin}/${group.name}`,
    label: group.name,
    icon: group.icon,
    color: toDatabaseColor(group.color),
    count: group.count,
    isOpenFirst: !FOLDED_GROUPS.includes(group.name),
    children,
  };
}

/** Puts the definitions under the open databases and subgroups. */
function fill(listed: Line[]): Line[] {
  return listed.map((line) => {
    if (!isOpen(line)) return line;
    const children = line.asked ? listDefinitions(line.key, line.asked) : line.children;

    return { ...line, children: fill(children ?? []) };
  });
}

/** Lists the lines under a database or a subgroup, as far as Go has answered. */
function listDefinitions(key: string, id: NonNullable<Line["asked"]>): Line[] {
  const list = lists.value?.get(key) ?? everyList.value?.get(key);
  if (!list) {
    const error = listsError.value ?? everyError.value;
    const label = error ? describeFailure(error) : "Reading the definitions…";

    return [{ key: `${key}/`, label }];
  }

  const subgroups = (id.subgroup ? [] : (list.subgroups ?? [])).map(({ value, title, count }) => ({
    key: `${key}/${value}`,
    label: title,
    count,
    asked: { ...id, subgroup: value },
    children: [],
  }));
  const definitions = (list.definitions ?? []).map((symbol): Line => {
    const { name: definitionKey, title, site } = symbol;
    const isLonger = !!id.subgroup && definitionKey.startsWith(id.subgroup);

    return {
      key: `${key}/${site.place.foldedPath}:${site.line}:${definitionKey}`,
      label: title || definitionKey,
      detail: title && (isLonger ? definitionKey.slice(id.subgroup.length) : definitionKey),
      symbol,
    };
  });
  const left = list.count - definitions.length;
  const label = `Show ${Math.min(left, PAGE)} more of ${describeCount(left)}`;

  return [
    ...subgroups,
    ...definitions,
    ...(left > 0 ? [{ key: `${key}/+`, label, longer: key }] : []),
  ];
}

function describeFailure(error: Error): string {
  return `The definitions could not be read. ${describeError(error)}`;
}

function isOpen(line: Line): boolean {
  return !!line.children && turned.value.includes(line.key) !== isOpenAtBase(line);
}

/** Tells whether a line is open until the user turns it. */
function isOpenAtBase({ asked: id, isOpenFirst = false }: Line): boolean {
  if (id?.subgroup) return whole.value.includes(`${id.origin}/${id.database}`);

  return base.value === "first" ? isOpenFirst : base.value === "open";
}

/** Lists a line and those under it, down to the databases. */
function listUnder(line: Line): Line[] {
  return [line, ...(line.asked ? [] : (line.children ?? []).flatMap(listUnder))];
}

function listDatabases(listed: Line[]): Line[] {
  return listed.flatMap(listUnder).filter(({ asked: id }) => id && !id.subgroup);
}

/** Lists the lines in view, those of an open line right after it. */
function listShown(listed: Line[]): Line[] {
  return listed.flatMap((line) =>
    isOpen(line) ? [line, ...listShown(line.children ?? [])] : [line],
  );
}

/** Opens or folds the line whose key the tree has added to the open ones, or left out. */
function turn(keys: string[]): void {
  const [key = ""] = keys
    .filter((opened) => !expanded.value.includes(opened))
    .concat(expanded.value.filter((opened) => !keys.includes(opened)));
  turned.value = turned.value.includes(key)
    ? turned.value.filter((other) => other !== key)
    : [...turned.value, key];
}

/** Opens every line, or folds them. */
function turnAll(open: boolean): void {
  base.value = open ? "open" : "folded";
  turned.value = [];
  whole.value = open ? listDatabases(headings.value).map(({ key }) => key) : [];
  limits.value = {};
}

/** Opens a line with all under it, or folds them. */
function clickWithAlt(event: MouseEvent, line: Line): void {
  if (!event.altKey || !line.children) return;
  event.preventDefault();
  event.stopPropagation();
  const isOpening = !isOpen(line);
  const under = listUnder(line);
  const isOther = (key: string) =>
    !under.some((each) => key === each.key || key.startsWith(`${each.key}/`));
  whole.value = [
    ...whole.value.filter(isOther),
    ...(isOpening ? listDatabases([line]).map(({ key }) => key) : []),
  ];
  turned.value = [
    ...turned.value.filter(isOther),
    ...under.filter((each) => isOpenAtBase(each) !== isOpening).map(({ key }) => key),
  ];
}

/** The line of the definition that was picked last. */
const picked = shallowRef("");

function select(event: Event, { key, symbol, longer }: Line): void {
  // The tree keeps no selection of its own.
  event.preventDefault();
  if (longer) limits.value = { ...limits.value, [longer]: (limits.value[longer] ?? PAGE) + PAGE };
  if (!symbol) return;
  picked.value = key;
  open(symbol, "explorer");
}

/** Opens a definition's file at it, in a preview tab from the explorer, and in one that stays otherwise. */
function open({ site }: WorkspaceSymbol, source: "explorer" | "navigate"): void {
  const { startLineNumber: lineNumber, startColumn: column } = site.range;
  editor.show(site.place, { lineNumber, column }, source);
}

const { mutate: findReferences } = useMutation({
  mutation: async ({ name: key, title, site: { place, range } }: WorkspaceSymbol) => {
    const sites = await editorApi.References(place.path, range.startLineNumber, range.startColumn);
    const references: References = { title: `References to ${title || key}`, sites: sites ?? [] };
    windows.sendCommand("editor.findInFiles", undefined, references);
  },
});

function override({ name: key, title, site: { place, range } }: WorkspaceSymbol): void {
  void overrideEntry(place, range.startLineNumber, range.startColumn, title || key);
}

const menu = shallowRef<ContextMenuItem[]>([]);

/** Builds the menu of the line under a right click. A line that is no definition has none. */
function openMenu(event: Event, { symbol }: Line): void {
  if (!symbol) {
    event.preventDefault();
    event.stopPropagation();

    return;
  }

  const { place } = symbol.site;
  menu.value = [
    {
      label: "Open to the side",
      icon: "i-lucide-columns-2",
      onSelect: () => {
        open(symbol, "navigate");
        editor.split("row");
      },
    },
    {
      label: "Find references",
      icon: "i-lucide-text-search",
      onSelect: () => findReferences(symbol),
    },
    ...(place.readOnly && canCopyToMod([place])
      ? [
          {
            label: "Override in a mod…",
            icon: "i-lucide-copy-plus",
            onSelect: () => override(symbol),
          },
        ]
      : []),
    {
      label: "Copy key",
      icon: "i-lucide-copy",
      onSelect: () => void copyText(symbol.name, "Key", symbol.name),
    },
    {
      label: "Show in Files",
      icon: "i-lucide-files",
      onSelect: () => {
        open(symbol, "explorer");
        emit("reveal");
      },
    },
  ];
}
</script>

<template>
  <!-- A parent hides the tree by its element, and the menu draws none of its own. -->
  <div class="flex min-h-0 flex-1 flex-col">
    <UContextMenu :items="menu">
      <UTree
        v-if="lines.length"
        :items="lines"
        :expanded="expanded"
        :get-key="(line) => line.key"
        :virtualize="virtualize"
        class="min-h-0 flex-1 p-0"
        @update:expanded="turn"
        @select="select"
      >
        <template #item-wrapper="{ item: line, level, expanded: isExpanded }">
          <div
            class="flex cursor-pointer items-center gap-1.5 pe-2.5 hover:bg-elevated"
            :class="[
              line.key === picked ? 'bg-accented text-highlighted hover:bg-accented' : 'text-toned',
              line.origin && 'font-semibold',
            ]"
            :style="{ height: `${rowHeight}px`, paddingInlineStart: `${level - 0.375}rem` }"
            :aria-current="line.key === picked"
            :title="line.symbol?.name ?? (line.children || line.longer ? undefined : line.label)"
            :draggable="!!line.symbol"
            @click.capture="clickWithAlt($event, line)"
            @dragstart="line.symbol && workspace.carry($event, [line.symbol.site.place])"
            @dragend="workspace.dragged = []"
            @dblclick="line.symbol && open(line.symbol, 'navigate')"
            @contextmenu.capture="openMenu($event, line)"
          >
            <UIcon
              v-if="line.children"
              :name="isExpanded ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
              class="size-3.5 shrink-0 text-dimmed"
            />
            <span v-else class="size-3.5 shrink-0" />
            <OriginChip v-if="line.origin" :origin="line.origin" dot />
            <UIcon
              v-if="line.icon"
              :name="line.icon"
              class="size-4 shrink-0"
              :style="{ color: line.color }"
            />
            <span
              class="truncate"
              :class="
                line.longer ? 'text-secondary' : !line.children && !line.symbol && 'text-dimmed'
              "
              >{{ line.label }}</span
            >
            <span v-if="line.detail" class="ms-auto max-w-1/2 shrink-0 truncate ps-2 text-dimmed">{{
              line.detail
            }}</span>
            <span v-if="line.count" class="ms-auto shrink-0 font-normal text-dimmed tabular-nums">{{
              describeCount(line.count)
            }}</span>
          </div>
        </template>
      </UTree>
      <p
        v-else-if="origins.length && (databases || databasesError)"
        class="px-2.5 py-1 text-12 text-dimmed"
      >
        {{ databasesError ? describeFailure(databasesError) : "No definitions yet." }}
      </p>
    </UContextMenu>
  </div>
</template>
