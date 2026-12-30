<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { useTimeAgo } from "@vueuse/core";
import { keyBy, sortBy, sumBy } from "es-toolkit";
import { computed } from "vue";

import DiagnosticRow from "@/components/DiagnosticRow.vue";
import FactText from "@/components/FactText.vue";
import LeftOutMark from "@/components/LeftOutMark.vue";
import LoadOrder from "@/components/LoadOrder.vue";
import ModAvatar from "@/components/ModAvatar.vue";
import SeverityCounts from "@/components/SeverityCounts.vue";
import SeverityMeter from "@/components/SeverityMeter.vue";
import VerdictHead from "@/components/VerdictHead.vue";
import {
  describeCount,
  describeTime,
  joinSegments,
  list,
  listLeftOut,
  listSiteKeys,
  plural,
  splitSubject,
  toSiteKey,
} from "@/lib/format";
import { severitiesQuery } from "@/queries/health";
import { useWorkspaceStore } from "@/stores/workspace";
import { Severity, type SentenceSegment } from "@internal/facts/models";
import {
  CheckKind,
  type Diagnostic,
  type ErrorLog,
  type Report,
  type Tally,
} from "@services/health/models";
import type { Mod } from "@services/workspace/models";

const {
  mods,
  report,
  log = undefined,
  yours,
  external,
  game,
} = defineProps<{
  mods: Mod[];
  report: Report;
  log?: ErrorLog;
  /** How many lines of the error log are the user's own mods'. */
  yours: number;
  /** How many lines of the error log are the external mods'. */
  external: number;
  /** How many lines of the error log are the game's own. */
  game: number;
}>();
const emit = defineEmits<{
  open: [view: string, mod?: string, diagnostic?: Diagnostic];
  check: [code: string];
}>();

/** How many rows a panel lists. */
const ROWS_SHOWN = 4;
/** How many of a mod's worst diagnostics its row lists. */
const MOD_ROWS_SHOWN = 3;
/** The plain words for the conflicts' info. */
const INFO_WORDS: readonly { kind: CheckKind; one: string; many: string }[] = [
  { kind: CheckKind.KindOverride, one: "override of the game", many: "overrides of the game" },
  { kind: CheckKind.KindConflict, one: "allowed conflict", many: "allowed conflicts" },
  {
    kind: CheckKind.KindSharedLocalization,
    one: "allowed shared localization key",
    many: "allowed shared localization keys",
  },
  { kind: CheckKind.KindIgnoredPair, one: "pair of mods ignored", many: "pairs of mods ignored" },
];

const workspace = useWorkspaceStore();
const { data: severities } = useQuery(severitiesQuery);
/** Each severity's row, by its key. */
const marks = computed(() => keyBy(severities.value ?? [], (row) => row.key));
/** The severities that count, the worst first. */
const counted = computed(() => (severities.value ?? []).filter((row) => row.counts));
/** The severities a mod needs a fix for, where the game loses something. */
const fixes = computed((): string[] =>
  (severities.value ?? []).filter((row) => row.fix).map((row) => row.key),
);

const checked = useTimeAgo(() => report.checkedAt);
const order = computed(() => mods.map((mod) => mod.id));
const rows = computed(() => log?.diagnostics ?? []);
const loggedSites = computed(() => new Set(rows.value.map(toSiteKey)));
/** The report's group of each mod, by mod id. */
const groups = computed(() => keyBy(report.mods ?? [], (group) => group.mod));
/** Each of the user's own mods with its group and its worst diagnostics. */
const modRows = computed(() =>
  mods
    .filter((mod) => !mod.external)
    .map((mod) => {
      const group = groups.value[mod.id];
      const worst = (group?.diagnostics ?? []).slice(0, MOD_ROWS_SHOWN).map((diagnostic) => ({
        diagnostic,
        logged: listSiteKeys(diagnostic).some((key) => loggedSites.value.has(key)),
      }));

      return { mod, group, worst };
    }),
);
const busiest = computed(() =>
  Math.max(
    1,
    ...modRows.value.map(({ group }) =>
      sumBy(counted.value, ({ key }) => group?.counts?.[key] ?? 0),
    ),
  ),
);
const brokenCount = computed(
  () => modRows.value.filter(({ group }) => fixes.value.includes(group?.worst ?? "")).length,
);
/** The segments of the log's meter: the user's mods', the external mods' and the game's own lines. */
const logShares = computed(() => {
  const all = Math.max(1, yours + external + game);

  return [
    { color: "bg-(--fg-2)", width: `${(yours / all) * 100}%` },
    { color: "bg-(--fg-3)", width: `${(external / all) * 100}%` },
  ];
});
const lastRun = computed(() => (log?.writtenAt ? describeTime(log.writtenAt) : ""));
/** The user's own mods' log rows that repeat most. */
const top = computed(() =>
  sortBy(
    rows.value.filter((row) => row.origin && !workspace.isExternal(row.origin)),
    [(row) => -row.count],
  ).slice(0, ROWS_SHOWN - 1),
);
/** Whether one of those rows repeats. Each then gets a column for its count. */
const topRepeated = computed(() => top.value.some((row) => row.count > 1));
/** Each conflict check with its count, the worst first. */
const checks = computed(() =>
  (report.conflicts.checks ?? []).filter((check) => check.severity !== Severity.SeverityInfo),
);
/** The mods left out of the conflict checks, as a phrase, or "" for none. */
const leftOut = computed(() => list(listLeftOut(mods)));
/** The conflicts' info, in plain words. */
const infoChecks = computed(() =>
  INFO_WORDS.flatMap((row) => {
    const count = sumBy(
      (report.conflicts.checks ?? []).filter(
        ({ severity, kind }) => severity === Severity.SeverityInfo && kind === row.kind,
      ),
      ({ count }) => count,
    );

    return count ? [plural(count, row.one, row.many)] : [];
  }).join(" · "),
);
const panels = computed(() => [
  {
    view: "conflicts",
    kicker: "Workspace compatibility",
    icon: "i-lucide-git-merge",
    color: resolveColor(report.conflicts),
    verdict: describeVerdict(
      report.conflicts,
      report.conflicts.phrases?.[report.conflicts.worst] ?? "",
    ),
    note: [
      ...(severities.value ?? []).flatMap(({ key, fix }) =>
        fix && key === report.conflicts.worst ? [] : (report.conflicts.phrases?.[key] ?? []),
      ),
      leftOut.value && `${leftOut.value} left out`,
    ]
      .filter(Boolean)
      .join(" · "),
    footer: "Open workspace compatibility",
  },
  {
    view: "mod",
    kicker: "Your mods",
    icon: "i-lucide-package",
    color: resolveColor(report.own),
    verdict: describeVerdict(
      report.own,
      `${describeCount(brokenCount.value)} ${brokenCount.value === 1 ? "mod needs" : "mods need"} a fix`,
    ),
    note: counted.value.flatMap(({ key }) => report.own.phrases?.[key] ?? []).join(" · "),
    footer: "Open the mods",
    modId: modRows.value[0]?.mod.id,
  },
  {
    view: "log",
    kicker: "Error log",
    icon: "i-lucide-terminal",
    color: "neutral",
    verdict: yours ? `${plural(yours, "line")} from your mods` : "Nothing from your mods",
    note: [
      `${plural(yours + external + game, "line")} in all`,
      lastRun.value && `last run ${lastRun.value}`,
    ]
      .filter(Boolean)
      .join(" · "),
    footer: "Open the error log",
  },
]);

/** describeVerdict returns a panel's headline: the given words if something needs a fix. */
function describeVerdict(tally: Tally, fix: string): string {
  if (fixes.value.includes(tally.worst)) return fix;

  return tally.counts?.warning ? "Nothing needs a fix" : "No problems";
}

/** resolveColor returns the color of a panel's worst severity, or success when none counts. */
function resolveColor(tally: Tally): string {
  return counted.value.find(({ key }) => key === tally.worst)?.color ?? "success";
}

/** describeMeter returns a mod's meter, one segment for each severity that counts, or one whole segment for none. */
function describeMeter(counts: Tally["counts"] | undefined): { color: string; count: number }[] {
  const segments = counted.value.map(({ key, color }) => ({ color, count: counts?.[key] ?? 0 }));

  return segments.some((segment) => segment.count)
    ? segments
    : [{ color: "success", count: busiest.value }];
}

/** describeLogPlace returns the mod a log row is about and the file it names. */
function describeLogPlace(row: Diagnostic): SentenceSegment[] {
  const site = row.sites?.[0];

  return [
    { text: workspace.originName(row.origin), style: "mod" },
    { text: " · " },
    site
      ? { text: site.place.relativePath, style: "path" }
      : { text: row.facts?.named ?? "", style: "code" },
  ];
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-4 px-6 py-4.5">
    <div class="flex shrink-0 items-start gap-2">
      <span class="me-1.5 shrink-0 text-12 leading-7 font-medium whitespace-nowrap text-muted"
        >Load order</span
      >
      <LoadOrder :order="order" :editable="false" class="min-w-0" />
      <span class="grow" />
      <span v-if="checked" class="shrink-0 text-11 leading-7 whitespace-nowrap text-dimmed"
        >Checked {{ checked }}</span
      >
    </div>
    <div class="grid min-h-0 grow grid-cols-[1.1fr_1fr_1fr] gap-3.5">
      <section
        v-for="panel in panels"
        :key="panel.view"
        class="flex min-h-0 flex-col overflow-hidden rounded-lg border border-default bg-muted"
      >
        <VerdictHead
          :color="panel.color"
          :icon="panel.icon"
          :kicker="panel.kicker"
          :note="panel.note"
          class="shrink-0 border-b border-default px-4 py-3.5"
        >
          {{ panel.verdict }}
          <template v-if="panel.view === 'log'" #trailing>
            <span class="flex shrink-0 items-center gap-1.5 self-start text-11 text-dimmed">
              <span class="size-1.5 rounded-full" style="background: var(--ui-success)" />Live
            </span>
          </template>
        </VerdictHead>
        <div class="flex min-h-0 grow flex-col overflow-y-auto py-1">
          <template v-if="panel.view === 'conflicts'">
            <button
              v-for="check in checks"
              :key="`${check.severity}:${check.code}`"
              type="button"
              class="mx-1 flex h-9 items-center gap-2.5 rounded-md px-2.5 text-start text-12 text-highlighted hover:bg-accented"
              @click="emit('check', check.code)"
            >
              <UIcon
                :name="marks[check.severity]?.icon ?? 'i-lucide-info'"
                class="size-3.5 shrink-0"
                :style="{ color: `var(--ui-${marks[check.severity]?.color})` }"
              />
              <span class="min-w-0 grow truncate">{{ check.label }}</span>
              <span class="shrink-0 font-semibold tabular-nums">{{
                describeCount(check.count)
              }}</span>
            </button>
            <p v-if="infoChecks" class="flex items-start gap-2.5 px-3 py-2 text-12 text-dimmed">
              <UIcon :name="marks.info?.icon ?? 'i-lucide-info'" class="mt-0.5 size-3.5 shrink-0" />
              {{ infoChecks }}
            </p>
          </template>
          <template v-else-if="panel.view === 'mod'">
            <template v-for="modRow in modRows" :key="modRow.mod.id">
              <button
                type="button"
                class="flex items-center gap-2.5 px-3 py-2 text-start hover:bg-accented"
                @click="emit('open', 'mod', modRow.mod.id)"
              >
                <ModAvatar :mod="modRow.mod" size="sm" />
                <span class="flex min-w-0 grow flex-col gap-1.25">
                  <span class="flex items-center gap-2 text-12">
                    <span class="grow truncate font-medium text-highlighted">{{
                      modRow.mod.descriptor.name
                    }}</span>
                    <LeftOutMark v-if="modRow.mod.leftOut" />
                    <SeverityCounts :counts="modRow.group?.counts" />
                  </span>
                  <UTooltip text="Problems by severity, against the mod with the most">
                    <SeverityMeter
                      :segments="describeMeter(modRow.group?.counts)"
                      :scale="busiest"
                    />
                  </UTooltip>
                </span>
              </button>
              <DiagnosticRow
                v-for="({ diagnostic, logged }, position) in modRow.worst"
                :key="position"
                :severity="diagnostic.severity"
                :sentence="joinSegments(diagnostic.sentence)"
                class="ps-4.75"
                @open="emit('open', 'mod', modRow.mod.id, diagnostic)"
              >
                <template v-if="diagnostic.key" #sentence>
                  <span class="block truncate font-mono text-12" :title="diagnostic.key"
                    ><FactText :segments="splitSubject(diagnostic)"
                  /></span>
                </template>
                <template v-if="diagnostic.brief?.length" #detail>
                  <span class="min-w-0 truncate text-11 text-dimmed"
                    ><FactText :segments="diagnostic.brief"
                  /></span>
                </template>
                <template v-if="logged" #trailing>
                  <UBadge
                    label="in the log"
                    color="neutral"
                    variant="subtle"
                    size="sm"
                    class="shrink-0"
                  />
                </template>
              </DiagnosticRow>
            </template>
          </template>
          <template v-else>
            <div class="flex flex-col gap-1.5 px-4 pt-2 pb-2.5">
              <span class="flex h-2 overflow-hidden rounded-full bg-accented">
                <span
                  v-for="share in logShares"
                  :key="share.color"
                  class="h-full"
                  :class="share.color"
                  :style="{ width: share.width }"
                />
              </span>
              <span class="flex items-center gap-3 text-11 text-dimmed">
                <span class="flex items-center gap-1.25">
                  <span class="size-1.5 rounded-full bg-(--fg-2)" />{{ plural(yours, "line") }} from
                  your mods
                </span>
                <span v-if="external" class="flex items-center gap-1.25">
                  <span class="size-1.5 rounded-full bg-(--fg-3)" />{{ plural(external, "line") }}
                  from external mods
                </span>
                <span class="flex items-center gap-1.25">
                  <span class="size-1.5 rounded-full bg-accented" />{{ plural(game, "line") }} the
                  game's own
                </span>
              </span>
            </div>
            <DiagnosticRow
              v-for="(row, position) in top"
              :key="position"
              :sentence="joinSegments(row.sentence)"
              @open="emit('open', 'log', undefined, row)"
            >
              <template #detail>
                <span class="min-w-0 truncate text-11 text-dimmed"
                  ><FactText :segments="describeLogPlace(row)"
                /></span>
              </template>
              <template v-if="topRepeated" #leading>
                <span class="flex w-9 shrink-0 justify-center">
                  <UBadge v-if="row.count > 1" :label="`×${describeCount(row.count)}`" size="sm" />
                </span>
              </template>
            </DiagnosticRow>
            <p v-if="game" class="flex items-center gap-2.5 px-3 py-2 text-12 text-dimmed">
              <UIcon name="i-lucide-eye-off" class="size-3.5" />
              {{ plural(game, "line") }} about the game's own files, hidden
            </p>
          </template>
        </div>
        <button
          type="button"
          class="flex shrink-0 items-center border-t border-default px-4 py-2.5 text-12 text-toned hover:bg-accented"
          @click="emit('open', panel.view, panel.modId)"
        >
          <span class="grow text-start">{{ panel.footer }}</span>
          <UIcon name="i-lucide-chevron-right" class="size-3.5 text-dimmed" />
        </button>
      </section>
    </div>
  </div>
</template>
