<script lang="ts">
/** PANES are the splitter's two panes, the list and the detail. */
export const PANES = [
  { slot: "list", defaultSize: 56, minSize: 20, maxSize: 80 },
  { slot: "detail" },
];

/** ROWS draws only the rows in view. Rows are measured after each frame, so a wrapped row causes no resize loop. */
export const ROWS = { estimateSize: 64, useAnimationFrameWithResizeObserver: true };
</script>

<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { groupBy, sortBy, uniq } from "es-toolkit";
import { computed, shallowRef, watch } from "vue";

import DiagnosticRow from "@/components/DiagnosticRow.vue";
import FactText from "@/components/FactText.vue";
import {
  countDiagnostics,
  countDiagnosticsBy,
  describeCount,
  findOwner,
  joinSegments,
  matchQuery,
  splitSubject,
  toSiteKey,
} from "@/lib/format";
import { severitiesQuery, topicsQuery } from "@/queries/health";
import { useWorkspaceStore } from "@/stores/workspace";
import type { SentenceSegment, Severity } from "@internal/facts/models";
import type { Diagnostic } from "@services/health/models";

const {
  diagnostics,
  empty,
  opened = undefined,
} = defineProps<{
  /** The diagnostics of one group, folded and sorted by Go. */
  diagnostics: Diagnostic[];
  /** What the list says when there are no diagnostics. */
  empty: string;
  opened?: Diagnostic;
}>();
const emit = defineEmits<{ open: [diagnostic: Diagnostic] }>();
/** The text a row must contain to be listed. */
const filter = defineModel<string>("filter", { default: "" });
/** The checks whose diagnostics are listed. With none picked, every check's are. */
const checks = defineModel<string[]>("checks", { default: () => [] });

/** The head row of one severity. */
interface SeverityHead {
  severity: Severity;
  label: string;
  color: string;
  count: number;
}
/** The head row of one check within a severity. */
interface CheckHead {
  key: string;
  label: string;
  topic: string;
  count: number;
  open: boolean;
  shared: SentenceSegment[];
}

const SORTS = [
  { label: "Sort: worst first", value: "severity" },
  { label: "Sort: name", value: "name" },
  { label: "Sort: file", value: "file" },
];

const workspace = useWorkspaceStore();
const { data: severities } = useQuery(severitiesQuery);
const { data: topics } = useQuery(topicsQuery);
/** The severities the user chose to show, or undefined until they choose. */
const selection = shallowRef<Severity[]>();
/** The severities whose rows show: the user's choice, else those that count, so info starts folded. */
const shown = computed<Severity[]>({
  get: () =>
    selection.value ?? (severities.value ?? []).filter((row) => row.counts).map((row) => row.key),
  set: (next) => (selection.value = next),
});
/** Whether each check's rows show, set when its head is pressed. */
const pressed = shallowRef<Record<string, boolean>>({});
const sort = shallowRef("severity");
// A check picked among other diagnostics is dropped once none has it.
watch(
  () => diagnostics,
  (next) =>
    (checks.value = checks.value.filter((check) => next.some(({ code }) => code === check))),
);

const severityItems = computed(() =>
  (severities.value ?? []).map(({ key, label, color }) => ({
    label: `${label} ${describeCount(counts.value[key] ?? 0)}`,
    value: key,
    color,
  })),
);
/** The check filter's items, the most frequent check first. */
const checkItems = computed(() =>
  groupByCheck(diagnostics).map(([check, group]) => ({
    label: `${group[0]?.label} ${describeCount(countDiagnostics(group))}`,
    value: check,
  })),
);
const matches = computed(() =>
  diagnostics.filter(
    (diagnostic) =>
      (!checks.value.length || checks.value.includes(diagnostic.code)) &&
      matchQuery(
        filter.value,
        joinSegments(diagnostic.sentence),
        diagnostic.key,
        diagnostic.code,
        diagnostic.detail,
        joinSegments(diagnostic.brief),
        ...(diagnostic.repeats ?? []).map((site) => `${site.place.relativePath}:${site.line}`),
      ),
  ),
);
const counts = computed(() =>
  countDiagnosticsBy(matches.value, (diagnostic) => diagnostic.severity),
);
const rows = computed((): (SeverityHead | CheckHead | Diagnostic)[] =>
  (severities.value ?? []).flatMap(({ key: severity, label, color }) => {
    const members = matches.value.filter((diagnostic) => diagnostic.severity === severity);
    if (!members.length) return [];

    const head = { severity, label, color, count: counts.value[severity] ?? 0 };
    if (!shown.value.includes(severity)) return [head];

    const groups = groupByCheck(members);

    return [
      head,
      ...groups.flatMap(([check, group]) => listCheck(severity, check, group, groups.length)),
    ];
  }),
);

/** groupByCheck returns each check with its diagnostics, the most frequent check first. */
function groupByCheck(members: Diagnostic[]): [check: string, group: Diagnostic[]][] {
  return sortBy(Object.entries(groupBy(members, ({ code }) => code)), [
    ([, group]) => -countDiagnostics(group),
  ]);
}

/** listCheck lists the head of one check's rows in a severity, then the rows if they show. */
function listCheck(
  severity: string,
  check: string,
  members: Diagnostic[],
  siblings: number,
): (CheckHead | Diagnostic)[] {
  const key = `${severity}:${check}`;
  const shownByDefault =
    siblings === 1 ||
    !!filter.value.trim() ||
    checks.value.length > 0 ||
    members.some((member) => member === opened);
  const open = pressed.value[key] ?? shownByDefault;
  const topic = topics.value?.find((row) => row.key === members[0]?.topic)?.label ?? "";
  const label = members[0]?.label ?? "";
  const head = {
    key,
    label,
    topic,
    count: countDiagnostics(members),
    open,
    shared: describeShared(members),
  };
  if (!open) return [head];
  if (sort.value === "severity") return [head, ...members];

  const order = sort.value === "name" ? (diagnostic: Diagnostic) => diagnostic.key : toSiteKey;

  return [head, ...sortBy(members, [order])];
}

/** describeShared returns the one mod all the diagnostics of a check share, or none if there is no such mod. */
function describeShared(members: Diagnostic[]): SentenceSegment[] {
  const others = uniq(members.map((diagnostic) => diagnostic.facts?.other ?? ""));
  if (others.length === 1 && others[0])
    return [{ text: "all only in " }, { text: others[0], style: "mod" }];

  const owners = uniq(
    members.map((diagnostic) => (diagnostic.question === "health" ? "" : findOwner(diagnostic))),
  );

  return owners.length === 1 && owners[0]
    ? [{ text: workspace.originName(owners[0]), style: "mod" }]
    : [];
}

/**
 * describePlace returns where a mod's own diagnostic is, as its file's name and line, in the mod's copy where the game
 * has one too. It is "" for a conflict, and for a diagnostic about a whole file, which names it already.
 */
function describePlace(diagnostic: Diagnostic): string {
  if (diagnostic.question === "conflicts" || diagnostic.isFile) return "";

  const owner = findOwner(diagnostic);
  const site =
    diagnostic.sites?.find((other) => other.place.origin === owner) ?? diagnostic.sites?.[0];

  return site ? `${site.place.name}:${site.line}` : "";
}

/** toggle folds a severity's rows, or shows them if they are folded. */
function toggle(severity: Severity): void {
  shown.value = shown.value.includes(severity)
    ? shown.value.filter((other) => other !== severity)
    : [...shown.value, severity];
}

/** toggleCheck folds a check's rows, or shows them if they are folded. */
function toggleCheck(head: CheckHead): void {
  pressed.value = { ...pressed.value, [head.key]: !head.open };
}
</script>

<template>
  <div class="flex h-full min-h-0 min-w-0 flex-col">
    <div class="flex shrink-0 flex-wrap items-center gap-1.5 border-y border-default px-4 py-2">
      <slot name="tabs">
        <UCheckboxGroup
          v-model="shown"
          :items="severityItems"
          orientation="horizontal"
          variant="card"
          indicator="hidden"
          size="xs"
          :ui="{ fieldset: 'gap-1.5', item: 'px-2 py-0.5' }"
        >
          <template #label="{ item }">
            <span class="flex items-center gap-1.5">
              <span
                class="size-1.5 rounded-full"
                :style="{ background: `var(--ui-${item.color})` }"
              />
              {{ item.label }}
            </span>
          </template>
        </UCheckboxGroup>
      </slot>
      <USelectMenu
        v-model="checks"
        :items="checkItems"
        value-key="value"
        multiple
        placeholder="All checks"
        :search-input="false"
        size="xs"
        class="w-36"
        :ui="{ content: 'min-w-fit' }"
      />
      <span class="ms-auto flex items-center gap-1.5">
        <USelect v-model="sort" :items="SORTS" size="xs" class="w-36" />
        <UInput
          v-model="filter"
          icon="i-lucide-filter"
          size="xs"
          placeholder="Filter"
          class="w-36"
        />
      </span>
    </div>
    <USplitter :items="PANES" auto-save-id="pmt.health.list" class="min-h-0 grow overflow-hidden">
      <template #list>
        <UScrollArea
          v-if="rows.length"
          v-slot="{ item }"
          :items="rows"
          :virtualize="ROWS"
          class="h-full w-full border-e border-default bg-muted"
        >
          <DiagnosticRow
            v-if="'code' in item"
            :severity="item.severity"
            :sentence="joinSegments(item.sentence)"
            :selected="item === opened"
            class="ps-8"
            @open="emit('open', item)"
          >
            <template v-if="item.key" #sentence>
              <span class="font-mono text-12"><FactText :segments="splitSubject(item)" /></span>
            </template>
            <template #detail>
              <span class="flex min-w-0 grow items-center gap-3 text-12 text-dimmed">
                <span class="min-w-0 truncate"><FactText :segments="item.brief" /></span>
                <span class="grow" />
                <span class="shrink-0 font-mono text-11">{{ describePlace(item) }}</span>
              </span>
            </template>
            <template #trailing>
              <UBadge
                v-if="item.count > 1"
                :label="`×${describeCount(item.count)}`"
                size="sm"
                class="shrink-0"
              />
              <slot name="trailing" :diagnostic="item" />
            </template>
          </DiagnosticRow>
          <button
            v-else-if="'severity' in item"
            type="button"
            class="flex h-8 w-full items-center gap-2 border-b border-default px-3 text-12 font-medium text-toned hover:bg-accented"
            @click="toggle(item.severity)"
          >
            <span
              class="size-1.5 rounded-full"
              :style="{ background: `var(--ui-${item.color})` }"
            />
            {{ item.label }}
            <span class="text-11 font-normal text-dimmed tabular-nums">{{
              describeCount(item.count)
            }}</span>
            <span class="grow" />
            <UIcon
              :name="
                shown.includes(item.severity) ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'
              "
              class="size-3.5 text-dimmed"
            />
          </button>
          <button
            v-else
            type="button"
            class="flex h-7 w-full items-center gap-2 border-b border-default ps-5 pe-3 text-12 text-toned hover:bg-accented"
            @click="toggleCheck(item)"
          >
            <UIcon
              :name="item.open ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
              class="size-3.5 shrink-0 text-dimmed"
            />
            <span class="truncate font-medium text-highlighted">{{ item.label }}</span>
            <span class="shrink-0 text-11 text-dimmed">{{ item.topic }}</span>
            <span class="grow" />
            <span v-if="item.shared.length" class="shrink-0 text-11 whitespace-nowrap text-dimmed">
              <FactText :segments="item.shared" />
            </span>
            <span class="shrink-0 text-11 text-dimmed tabular-nums">{{
              describeCount(item.count)
            }}</span>
          </button>
        </UScrollArea>
        <p v-else class="w-full border-e border-default bg-muted px-3 py-3 text-12 text-dimmed">
          {{ diagnostics.length ? "No row matches the filters." : empty }}
        </p>
      </template>
      <template #detail><slot name="detail" /></template>
    </USplitter>
  </div>
</template>
