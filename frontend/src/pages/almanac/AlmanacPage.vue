<script setup lang="ts">
import type { SplitterItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { createReusableTemplate, useFullscreen, useLocalStorage } from "@vueuse/core";
import { isEqual } from "es-toolkit";
import { computed, nextTick, provide, useTemplateRef, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import OriginChip from "@/components/OriginChip.vue";
import StatusFacts from "@/components/StatusFacts.vue";
import { describeCount, describeError, plural, toSentence } from "@/lib/format";
import { useSavedPixelSize } from "@/lib/splitter";
import { workspaceKey } from "@/lib/storage";
import { browserTabsQuery, canvasQuery, defaultsQuery } from "@/queries/almanac";
import { makeChip, useChip } from "@/stores/toolView";
import { useWorkspaceStore } from "@/stores/workspace";
import { NodeRole, type Fact, type Filter, type Node } from "@services/almanac/models";

import AlmanacBrowser from "./AlmanacBrowser.vue";
import AlmanacCanvas from "./AlmanacCanvas.vue";
import AlmanacDetail from "./AlmanacDetail.vue";
import { GOODS, RELATIONS, type CanvasKind } from "./AlmanacNode.vue";
import AlmanacStart, { type Recent } from "./AlmanacStart.vue";
import { OPENING } from "./DefinitionPill.vue";
import InnovationGrid from "./InnovationGrid.vue";
import { labelOf } from "./NodePicture.vue";
import PaintingBand from "./PaintingBand.vue";

const {
  id,
  subject = "",
  node = "",
  conditions = "",
  picked = "",
  level = "",
  direction = "",
} = defineProps<{
  id: string;
  /** The id of the node the canvas is about. */
  subject?: string;
  /** The id of the selected node. */
  node?: string;
  /** The filter's changes from the defaults, as JSON. */
  conditions?: string;
  /** The ids of the production methods picked, joined by commas. */
  picked?: string;
  /** The id of the selected level of the subject building, whose goods the canvas draws. */
  level?: string;
  /** "right" reads a tree left to right. Without it a tree reads top to bottom, as the games draw theirs. */
  direction?: string;
}>();

const PIXELS = "px" as const;
const RECENT_KEPT = 8;
const REACH_DEPTH = { min: 1, max: 10 };
const REACH_LIMIT = { min: 10, max: 400, step: 10 };
/** The value of the era menu's first choice, every era. A choice of a select cannot have "" as its value. */
const ANY_ERA = "any";
const RIGHT = "right";
const CHECKBOX_UI = {
  item: "items-center py-1",
  label: "flex items-center gap-2 text-12 font-normal",
};
const BAR =
  "flex h-10 shrink-0 items-center gap-2 overflow-x-auto border-b border-default bg-muted px-3 whitespace-nowrap";

const [DefineOrigins, OriginsMenu] = createReusableTemplate();
const [DefineEnd, BarEnd] = createReusableTemplate();

const route = useRoute();
const router = useRouter();
const workspace = useWorkspaceStore();
const splitter = useTemplateRef("splitter");
const browserWidth = useSavedPixelSize(splitter, 0, "pmt.almanac.browserWidth", 400);
/** The browser keeps its width in pixels as the window changes, as Code's sidebar does. */
const panes: SplitterItem[] = [
  {
    id: "browser",
    slot: "browser",
    sizeUnit: PIXELS,
    defaultSize: browserWidth.size(),
    minSize: 240,
    collapsible: true,
    collapsedSize: 36,
  },
  { id: "view", slot: "view", minSize: 30 },
  {
    id: "detail",
    slot: "detail",
    defaultSize: 24,
    minSize: 16,
    maxSize: 45,
    collapsible: true,
    collapsedSize: 0,
  },
];
const BROWSER = panes.findIndex((pane) => pane.id === "browser");
const DETAIL = panes.findIndex((pane) => pane.id === "detail");
const stage = useTemplateRef("stage");
const canvasView = useTemplateRef("canvasView");
const { isFullscreen, toggle: toggleFullscreen } = useFullscreen(stage);
const isDetailOpen = useLocalStorage("pmt.almanac.detail", false);
/** The detail pane shows where the user keeps it open and a subject is open: the start page has no detail. */
const isDetailShown = computed(() => isDetailOpen.value && !!subject);
const recent = useLocalStorage<Recent[]>(() => workspaceKey(id, "almanac.recentSubjects"), [], {
  writeDefaults: false,
});

const { data: defaults } = useQuery(() => ({ ...defaultsQuery, enabled: workspace.isOpen() }));
const { data: browserTabs } = useQuery(() => ({
  ...browserTabsQuery,
  enabled: workspace.isOpen(),
}));
const changes = computed<Partial<Filter>>(() => {
  try {
    return conditions ? JSON.parse(conditions) : {};
  } catch {
    return {};
  }
});
const filter = computed<Filter | undefined>(
  () =>
    defaults.value && {
      ...defaults.value,
      ...changes.value,
      picked: picked ? picked.split(",") : [],
      buildingLevel: level,
    },
);
const { data: canvas, error } = useQuery(() => ({
  ...canvasQuery({ subject, filter: filter.value ?? ({} as Filter) }),
  enabled: workspace.isOpen() && !!subject && !!filter.value,
}));
const drawn = computed(() => (subject ? canvas.value : undefined));
const nodes = computed(() => drawn.value?.nodes ?? []);
const root = computed(() => nodes.value.find((drawnNode) => drawnNode.id === drawn.value?.root));
const kind = computed<CanvasKind>(() => {
  const subjectKind = root.value?.kind;
  if (GOODS.includes(subjectKind)) return "good";
  if (subjectKind === "building" || subjectKind === "production_method") return "building";

  return subjectKind === "technology" ? "tree" : "event";
});
/** A tree none of whose technologies requires another is drawn as the grid of era by group. */
const isGrid = computed(() => kind.value === "tree" && !drawn.value?.wires?.length);
/**
 * The selected node's id. A higher level of a building opened as the subject is selected in its table, and a building
 * with levels has its first selected until another node is.
 */
const selection = computed(() => {
  const levels = root.value?.building?.levels ?? [];
  if (node) return node;
  if (subject !== root.value?.id && isLevel(subject)) return subject;

  return levels.length > 1 ? (levels[0]?.building.id ?? "") : "";
});
/** The group selected on the canvas, and the id whose detail the pane shows: the selection's, else the subject's. */
const group = computed(() => findGroup(selection.value));
const detailId = computed(() => {
  if (!group.value) return selection.value || root.value?.id || "";
  // A group written as a plain value, and what is in no group, have no definition and so no detail of their own.
  const { database, key, site } = group.value;

  return site.place.path ? `${database}:${key}` : "";
});
/** What the canvas says the selection does to the subject: its card's facts, else the words of its wires. */
const tied = computed<Fact[]>(() => {
  const shown = nodes.value.find((drawnNode) => drawnNode.id === selection.value);
  const subjectId = root.value?.id ?? "";
  if (!shown || shown.id === subjectId) return [];
  if (shown.facts?.length) return shown.facts;

  return (drawn.value?.wires ?? [])
    .filter(
      (wire) => [wire.from, wire.to].includes(shown.id) && [wire.from, wire.to].includes(subjectId),
    )
    .flatMap((wire) => {
      const words = RELATIONS[wire.relation as keyof typeof RELATIONS]?.words;

      return words ? { label: words, text: wire.amount ?? "" } : [];
    });
});
const opened = computed(() => filter.value?.expand ?? []);
/** Whether a filter differs from the defaults. An opened fold does not count. */
const isChanged = computed(() => Object.keys(changes.value).some((key) => key !== "expand"));

const databases = computed(() =>
  (defaults.value?.databases ?? []).map((database) => ({
    database,
    what: toSentence(defaults.value?.labels?.[database] ?? database),
    count: describeCount(nodes.value.filter((drawnNode) => drawnNode.database === database).length),
  })),
);
const shownDatabases = computed(() => {
  const shown = filter.value?.databases ?? [];
  if (shown.length === databases.value.length) return "everything";
  if (shown.length === 1)
    return databases.value.find((row) => row.database === shown[0])?.what ?? shown[0];

  return `${shown.length} of ${databases.value.length}`;
});
const origins = computed(() =>
  (defaults.value?.origins ?? []).map((origin) => ({ value: origin })),
);
const originsLabel = computed(() => {
  const shown = filter.value?.origins ?? [];
  if (shown.length === origins.value.length) return "From: every origin";
  if (shown.length === 1) return `From: ${workspace.originName(shown[0] ?? "")}`;

  return `From: ${shown.length} of ${origins.value.length} origins`;
});
const eras = computed(() => [
  { label: `Any ${drawn.value?.eras?.[0]?.what ?? "era"}`, value: ANY_ERA },
  ...(drawn.value?.eras ?? []).map((era) => ({ label: labelOf(era), value: era.id })),
]);
/** The audiences of an age as the choices of a menu: a group's own row is a heading. */
const audiences = computed(() =>
  (drawn.value?.audiences ?? []).map((audience) =>
    audience.id === audience.group
      ? { type: "label" as const, label: `${audience.title} · ${describeCount(audience.count)}` }
      : { label: audience.title, value: audience.id, count: describeCount(audience.count) },
  ),
);
const tree = computed(() =>
  drawn.value?.subjectTrees?.find((listed) => listed.id === root.value?.group),
);
/** Whom the subject is for, where it is an EU5 advance of one country, culture or religion. */
const audience = computed(
  () => drawn.value?.audiences?.find((listed) => listed.id === root.value?.audience)?.title ?? "",
);
const technologies = computed(
  () => nodes.value.filter((drawnNode) => drawnNode.kind === "technology").length,
);
const leads = computed(
  () =>
    `requires ${describeCount(drawn.value?.requires ?? 0)}, leads to ${describeCount(drawn.value?.leads ?? 0)}`,
);
const facts = computed(() => {
  if (!drawn.value || isGrid.value) return [];
  const total = drawn.value.total;
  const shown = kind.value === "tree" ? technologies.value : nodes.value.length;
  const count =
    shown < total ? `${describeCount(shown)} of ${plural(total, "node")}` : plural(total, "node");
  const stops = [
    drawn.value.truncated && "stopped at the node limit",
    nodes.value.some((drawnNode) => drawnNode.deep) && "stopped at the depth limit",
  ].filter(Boolean);

  return [{ label: "Drawn", value: [count, ...stops].join(", ") }];
});

useChip(() =>
  root.value
    ? makeChip(
        labelOf(root.value),
        `The ${root.value.what} ${root.value.key}, selected in PMT's Almanac (${root.value.id})`,
      )
    : null,
);
// The eight subjects opened last are kept for each workspace.
watch(root, (opened) => {
  if (!opened) return;
  const { id: openedId, key, title, what, kind, display, picture, silhouette } = opened;
  const entry = { id: openedId, key, title, what, kind, display, picture, silhouette };
  recent.value = [entry, ...recent.value.filter((other) => other.id !== openedId)].slice(
    0,
    RECENT_KEPT,
  );
});
// The splitter must have laid its panes out before the detail can open or close.
watch([isDetailShown, splitter], () =>
  nextTick(() => {
    const pane = splitter.value?.panelsRef[DETAIL];
    if (isDetailShown.value) pane?.expand();
    else pane?.collapse();
  }),
);

/**
 * followPane keeps the toggle in step with the detail pane where the user drags it shut or open. The start page has
 * no detail, so the pane dragged open there shuts again.
 */
function followPane(index: number, size: number, previous: number | undefined): void {
  if (index !== DETAIL || previous === undefined) return;
  if (subject) isDetailOpen.value = size > 0;
  else if (size > 0) splitter.value?.panelsRef[DETAIL]?.collapse();
}

/** openDetail opens the detail, as its button does; full screen has no detail to open. */
function openDetail(): void {
  if (!isFullscreen.value) isDetailOpen.value = true;
}

/** select makes a node the subject, a step of history that clears the rest of the route. */
function select(next: string): void {
  void router.push({ query: { subject: next } });
}

/** focus makes a technology the subject inside its tree, which keeps the direction and the audience. */
function focus(next: string): void {
  void router.push({
    query: {
      subject: next,
      direction: direction || undefined,
      conditions: conditions || undefined,
    },
  });
}

/** ask opens a node's canvas: inside the tree it stands in, else as the subject. */
function ask(next: string): void {
  if (kind.value === "tree") focus(next);
  else select(next);
}

provide(OPENING, { select: highlight, ask });

/** isLevel reports whether an id is one of the levels of the subject building. */
function isLevel(levelId: string): boolean {
  return !!root.value?.building?.levels?.some(({ building }) => building.id === levelId);
}

/**
 * highlight selects a node, or none for "". A selected level is the level the canvas draws, and stays so while
 * another node is selected. A higher level opened as the subject gives way to its building's first, and stays the
 * level drawn.
 */
function highlight(next: string): void {
  const opened = isLevel(subject) ? root.value?.id : subject;
  const drawnLevel = isLevel(next) ? next : next && (level || (isLevel(subject) ? subject : ""));
  const query = {
    ...route.query,
    subject: opened,
    node: next || undefined,
    level: drawnLevel || undefined,
  };
  void router.replace({ query });
}

/**
 * update changes the filter, and with it whatever else of the route is given. The route keeps only what differs from
 * the defaults.
 */
function update(change: Partial<Filter>, query: Record<string, string> = {}): void {
  const next: Record<string, unknown> = { ...changes.value, ...change };
  for (const [key, value] of Object.entries(next)) {
    if (value === "" || isEqual(value, defaults.value?.[key as keyof Filter])) delete next[key];
  }

  void router.replace({
    query: {
      ...route.query,
      ...query,
      conditions: Object.keys(next).length ? JSON.stringify(next) : undefined,
    },
  });
}

/** findGroup returns the canvas's group of an id, or undefined for another node's. */
function findGroup(id: string): Node | undefined {
  return nodes.value.find(
    (drawnNode) => drawnNode.id === id && drawnNode.role === NodeRole.RoleGroup,
  );
}

/** toggle opens a fold, a group or a node the depth stopped at, or closes it. A group is selected too. */
function toggle(opening: string): void {
  const expand = opened.value.includes(opening)
    ? opened.value.filter((other) => other !== opening)
    : [...opened.value, opening];
  update({ expand }, findGroup(opening) ? { node: opening } : {});
}

/** pick runs a production method in its group, a step of history. */
function pick(method: string): void {
  const rivals = root.value?.building?.groups?.find((methods) =>
    methods.methods?.some((other) => other.method.id === method),
  );
  const others = (filter.value?.picked ?? []).filter(
    (other) => !rivals?.methods?.some((rival) => rival.method.id === other),
  );
  void router.push({ query: { ...route.query, picked: [...others, method].join(",") } });
}

/** setOrigins draws the checked origins. The last checked origin cannot be unchecked. */
function setOrigins(checked: string[]): void {
  if (checked.length) update({ origins: checked });
}

/** reset puts the filter back to the defaults, and leaves open what was opened. */
function reset(): void {
  const expand = changes.value.expand?.length
    ? JSON.stringify({ expand: changes.value.expand })
    : undefined;
  void router.replace({ query: { ...route.query, conditions: expand } });
}

function turn(next: Record<string, string | undefined>): void {
  void router.replace({ query: { ...route.query, ...next } });
}
</script>

<template>
  <div class="flex h-full min-h-0 bg-default">
    <DefineOrigins>
      <UPopover :content="{ align: 'start' }">
        <UButton
          :label="originsLabel"
          variant="outline"
          size="xs"
          color="neutral"
          :ui="{ label: 'max-w-64 truncate' }"
        />
        <template #content>
          <div class="flex w-80 flex-col gap-2 p-3.5">
            <p class="text-12 text-dimmed">Unchecked origins hide what only they define.</p>
            <UCheckboxGroup
              color="secondary"
              :items="origins"
              :model-value="filter?.origins ?? []"
              :ui="{ ...CHECKBOX_UI, fieldset: 'gap-y-0' }"
              @update:model-value="setOrigins($event as string[])"
            >
              <template #label="{ item }"><OriginChip :origin="item.value" /></template>
            </UCheckboxGroup>
          </div>
        </template>
      </UPopover>
    </DefineOrigins>
    <DefineEnd>
      <template v-if="drawn && !isGrid">
        <UButton
          icon="i-lucide-scan"
          square
          variant="ghost"
          size="xs"
          aria-label="Fit to view"
          @click="canvasView?.fit()"
        />
        <UButton
          :icon="isFullscreen ? 'i-lucide-minimize-2' : 'i-lucide-maximize-2'"
          square
          variant="ghost"
          size="xs"
          :aria-label="isFullscreen ? 'Exit full screen' : 'Full screen'"
          @click="toggleFullscreen()"
        />
      </template>
      <UTooltip
        v-if="subject && !isFullscreen"
        :text="isDetailOpen ? 'Close the detail' : 'Open the detail of what is selected'"
      >
        <UButton
          icon="i-lucide-panel-right"
          :variant="isDetailOpen ? 'soft' : 'ghost'"
          color="neutral"
          size="xs"
          square
          aria-label="Detail"
          :aria-pressed="isDetailOpen"
          @click="isDetailOpen = !isDetailOpen"
        />
      </UTooltip>
    </DefineEnd>

    <USplitter
      ref="splitter"
      :items="panes"
      class="min-h-0 min-w-0 flex-1"
      @resize="followPane"
      @layout="browserWidth.keep"
      @dragging="browserWidth.save"
    >
      <template #browser="{ collapsed, collapse }">
        <AlmanacBrowser
          :subject="root"
          :collapsed="collapsed"
          @select="select"
          @fold="collapse()"
          @unfold="splitter?.panelsRef[BROWSER]?.expand()"
        />
      </template>
      <template #detail="{ collapsed }">
        <AlmanacDetail
          v-if="subject && !collapsed"
          :id="detailId"
          :key="root?.id"
          :group="group"
          :is-selection="kind === 'tree' || !!selection"
          :is-root="!selection"
          :drawn="selection ? undefined : root?.building"
          :subject="root"
          :facts="tied"
          :audience="detailId === root?.id ? audience : ''"
          @select="highlight"
          @ask="ask"
          @close="isDetailOpen = false"
        />
      </template>
      <template #view>
        <div
          ref="stage"
          class="relative flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-default"
        >
          <InnovationGrid
            v-if="drawn && isGrid"
            class="min-h-0 flex-1"
            :canvas="drawn"
            :title="browserTabs?.find((tab) => tab.kinds?.includes('technology'))?.label ?? ''"
            @ask="focus"
          >
            <BarEnd />
          </InnovationGrid>
          <template v-else>
            <div :class="BAR">
              <template v-if="drawn && filter && kind === 'event'">
                <UPopover :content="{ align: 'start' }">
                  <UButton
                    :label="`Show: ${shownDatabases}`"
                    variant="outline"
                    size="xs"
                    color="neutral"
                    :ui="{ label: 'max-w-64 truncate' }"
                  />
                  <template #content>
                    <div class="w-96 p-3.5">
                      <UCheckboxGroup
                        color="secondary"
                        :items="databases"
                        value-key="database"
                        label-key="what"
                        :model-value="filter.databases ?? []"
                        :ui="{ ...CHECKBOX_UI, fieldset: 'grid grid-cols-2 gap-x-5 gap-y-0' }"
                        @update:model-value="update({ databases: $event as string[] })"
                      >
                        <template #label="{ item }">
                          {{ item.what
                          }}<span class="ms-auto text-11 text-dimmed tabular-nums">{{
                            item.count
                          }}</span>
                        </template>
                      </UCheckboxGroup>
                    </div>
                  </template>
                </UPopover>
                <OriginsMenu />
                <USwitch
                  label="Through scripted effects"
                  color="secondary"
                  size="sm"
                  class="shrink-0"
                  :model-value="filter.follow"
                  @update:model-value="update({ follow: $event })"
                />
                <UPopover :content="{ align: 'start' }">
                  <UButton
                    :label="`Reach: ${filter.depth} deep, ${filter.limit} nodes`"
                    icon="i-lucide-ruler"
                    variant="outline"
                    size="xs"
                    color="neutral"
                  />
                  <template #content>
                    <div class="flex w-80 items-start gap-5 p-3.5">
                      <UFormField label="Depth">
                        <UInputNumber
                          :model-value="filter.depth"
                          v-bind="REACH_DEPTH"
                          orientation="horizontal"
                          size="sm"
                          class="w-24"
                          @update:model-value="$event && update({ depth: $event })"
                        />
                      </UFormField>
                      <UFormField label="Node limit">
                        <UInputNumber
                          :model-value="filter.limit"
                          v-bind="REACH_LIMIT"
                          orientation="horizontal"
                          size="sm"
                          class="w-24"
                          @update:model-value="$event && update({ limit: $event })"
                        />
                      </UFormField>
                    </div>
                    <p class="border-t border-default px-3.5 py-2.5 text-12 text-dimmed">
                      Past {{ filter.fanout }} fires from one node, the rest fold into "N more",
                      which opens.
                    </p>
                  </template>
                </UPopover>
                <UButton
                  v-if="isChanged"
                  label="Reset"
                  variant="ghost"
                  color="error"
                  size="xs"
                  @click="reset"
                />
              </template>
              <template v-else-if="drawn && filter && kind === 'tree'">
                <h2 class="text-14 font-semibold text-highlighted">{{ tree?.title }}</h2>
                <span v-if="root" class="max-w-96 truncate text-12 text-dimmed">
                  <b class="font-medium text-toned">{{ labelOf(root) }}</b> {{ leads }}
                </span>
                <template v-if="audiences.length">
                  <USelectMenu
                    :model-value="filter.potential"
                    :items="audiences"
                    value-key="value"
                    placeholder="Also show advances of"
                    size="xs"
                    class="w-56"
                    @update:model-value="update({ potential: $event })"
                  >
                    <template #item-trailing="{ item }">
                      <span v-if="'count' in item" class="text-11 text-dimmed tabular-nums">{{
                        item.count
                      }}</span>
                    </template>
                  </USelectMenu>
                  <UButton
                    v-if="filter.potential"
                    icon="i-lucide-x"
                    color="neutral"
                    variant="ghost"
                    size="xs"
                    square
                    aria-label="Show only the advances of every country"
                    @click="update({ potential: '' })"
                  />
                </template>
              </template>
              <span class="grow" />
              <template v-if="drawn && filter && (kind === 'good' || kind === 'building')">
                <template v-if="drawn.eras?.length">
                  <span class="text-12 text-dimmed">Available by</span>
                  <USelect
                    :model-value="filter.era || ANY_ERA"
                    :items="eras"
                    size="xs"
                    class="w-44"
                    @update:model-value="update({ era: $event === ANY_ERA ? '' : $event })"
                  />
                </template>
                <OriginsMenu />
              </template>
              <UFieldGroup v-if="drawn && kind === 'tree'" size="xs">
                <UButton
                  label="Vertical"
                  icon="i-lucide-arrow-down-from-line"
                  color="neutral"
                  :variant="direction === RIGHT ? 'outline' : 'soft'"
                  :aria-pressed="direction !== RIGHT"
                  @click="turn({ direction: undefined })"
                />
                <UButton
                  label="Horizontal"
                  icon="i-lucide-arrow-right-from-line"
                  color="neutral"
                  :variant="direction === RIGHT ? 'soft' : 'outline'"
                  :aria-pressed="direction === RIGHT"
                  @click="turn({ direction: RIGHT })"
                />
              </UFieldGroup>
              <UTooltip
                v-if="drawn && kind !== 'tree'"
                text="Fold back every group and every dashed node you opened"
              >
                <UButton
                  label="Collapse all"
                  icon="i-lucide-fold-vertical"
                  variant="ghost"
                  size="xs"
                  :disabled="!opened.length"
                  @click="update({ expand: [] })"
                />
              </UTooltip>
              <BarEnd />
            </div>
            <PaintingBand
              v-if="drawn && kind === 'tree'"
              :painting="tree?.painting"
              class="flex h-10 shrink-0 items-center gap-1 overflow-x-auto border-b border-default bg-muted px-3 whitespace-nowrap"
            >
              <UButton
                v-for="listed in drawn.subjectTrees"
                :key="listed.id"
                :variant="listed.id === tree?.id ? 'soft' : 'ghost'"
                color="neutral"
                size="xs"
                :aria-pressed="listed.id === tree?.id"
                @click="focus(listed.first)"
              >
                {{ listed.title }}
                <small class="text-11 font-normal text-dimmed tabular-nums">{{
                  describeCount(listed.count)
                }}</small>
              </UButton>
            </PaintingBand>
            <UAlert
              v-if="error"
              color="error"
              variant="subtle"
              :description="describeError(error)"
              class="m-2"
            />
            <AlmanacStart
              v-if="!subject"
              class="min-h-0 flex-1"
              :recent="recent"
              @select="select"
            />
            <AlmanacCanvas
              v-else-if="drawn"
              ref="canvasView"
              class="min-h-0 min-w-0 flex-1"
              :canvas="drawn"
              :kind="kind"
              :selected="selection"
              :level="level"
              :opened="opened"
              :direction="direction"
              :full="isFullscreen"
              @select="highlight"
              @ask="ask"
              @detail="openDetail"
              @open="toggle"
              @pick="pick"
            />
            <p
              v-else-if="!error"
              class="grid min-h-0 flex-1 place-items-center text-13 text-dimmed"
            >
              Drawing the canvas
            </p>
          </template>
          <StatusFacts :facts="facts" />
        </div>
      </template>
    </USplitter>
  </div>
</template>
