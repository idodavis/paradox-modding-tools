<script setup lang="ts">
import type { SplitterItem } from "@nuxt/ui";
import { useMutation, useQuery, useQueryCache } from "@pinia/colada";
import { isEqual, keyBy } from "es-toolkit";
import { computed, onActivated, onDeactivated, shallowRef, useTemplateRef, watch } from "vue";
import { useRouter } from "vue-router";

import { useShown } from "@/app/pages";
import ModAvatar from "@/components/ModAvatar.vue";
import ModName from "@/components/ModName.vue";
import SeverityCounts from "@/components/SeverityCounts.vue";
import { countDiagnostics, describeCount, describeError, joinSegments } from "@/lib/format";
import { useSavedPixelSize } from "@/lib/splitter";
import { errorLogQuery, HEALTH_QUERY_KEYS, overviewQuery, reportQuery } from "@/queries/health";
import { stateQuery } from "@/queries/workspace";
import { makeChip, useChip } from "@/stores/toolView";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Diagnostic, Tally } from "@services/health/models";
import type { Mod } from "@services/workspace/models";
import { ReorderMods } from "@services/workspace/service";

import HealthCompatibility from "./HealthCompatibility.vue";
import HealthLog from "./HealthLog.vue";
import HealthMod from "./HealthMod.vue";
import HealthPatches from "./HealthPatches.vue";
import HealthSummary from "./HealthSummary.vue";

const {
  id,
  view = "",
  mod = "",
  row = "",
  name = "",
  code = "",
} = defineProps<{
  id: string;
  /** The view shown, or "" for the first one that matches the name or check. */
  view?: string;
  /** The mod the mod view shows. */
  mod?: string;
  /** The open row's index. */
  row?: string;
  /** A name to filter the rows to. */
  name?: string;
  /** A check to filter the rows to. */
  code?: string;
}>();

/** A RailRow is one row of the rail, a view or one mod's view. */
interface RailRow {
  view: string;
  label: string;
  icon?: string;
  mod?: Mod;
  counts?: Tally["counts"];
  lines?: number;
}

/** The rail's pane, wide enough for a long mod name and its counts. */
const RAIL = {
  id: "rail",
  slot: "rail",
  order: 1,
  sizeUnit: "px" as const,
  minSize: 200,
  maxSize: 520,
};
/** The view's pane. The summary has no other. */
const VIEW = { id: "view", slot: "view", order: 2 };

const router = useRouter();
const workspace = useWorkspaceStore();
const cache = useQueryCache();

const { data: state } = useQuery(stateQuery);
const mods = computed(() => workspace.listMods());
const ids = computed(() => mods.value.map((workspaceMod) => workspaceMod.id));

/** The load order dragged to preview, or [] for the workspace's own. */
const preview = shallowRef<string[]>([]);
const order = computed({
  get: () => (preview.value.length ? preview.value : ids.value),
  set: (next: string[]) => (preview.value = next),
});
const dirty = computed(() => !isEqual(order.value, ids.value));

const { data: report, error } = useQuery(() => ({
  ...reportQuery(order.value),
  enabled: workspace.isOpen() && !!state.value,
}));
const { data: errorLog, error: logError } = useQuery(() => ({
  ...errorLogQuery,
  enabled: workspace.isOpen(),
}));
const visible = useShown();
// The report counts unsaved text, and no event tells of typing.
onActivated(() => {
  if (report.value) void cache.invalidateQueries({ key: HEALTH_QUERY_KEYS.root });
});
// A row another page opens counts in the workspace's own order.
onDeactivated(() => (preview.value = []));

const conflicts = computed(() => report.value?.conflicts.diagnostics ?? []);
const patches = computed(() => report.value?.patch.diagnostics ?? []);
/** The report's group of each mod, by mod id. */
const groups = computed(() => keyBy(report.value?.mods ?? [], (group) => group.mod));
const logRows = computed(() => errorLog.value?.diagnostics ?? []);
const yours = computed(() =>
  countDiagnostics(logRows.value.filter((row) => row.origin && !workspace.isExternal(row.origin))),
);
const external = computed(() =>
  countDiagnostics(logRows.value.filter((row) => row.origin && workspace.isExternal(row.origin))),
);
const game = computed(() => countDiagnostics(logRows.value.filter((row) => !row.origin)));

/** The name or check asked for. It opens the first view with a row for it. */
const wanted = computed(() => name || code);
const landing = computed(() => {
  if (!wanted.value) return { view: "summary", mod: "" };
  if (conflicts.value.some(matchDiagnostic)) return { view: "conflicts", mod: "" };
  if (patches.value.some(matchDiagnostic)) return { view: "patch", mod: "" };
  const owner = mods.value.find((other) =>
    groups.value[other.id]?.diagnostics?.some(matchDiagnostic),
  );
  if (owner) return { view: "mod", mod: owner.id };

  return { view: logRows.value.some(matchLogRow) ? "log" : "summary", mod: "" };
});
const shown = computed(() => view || landing.value.view);
const railWidth = useSavedPixelSize(useTemplateRef("splitter"), 0, "pmt.health.rail", 410);
const panes = computed<SplitterItem[]>(() =>
  shown.value === "summary" ? [VIEW] : [{ ...RAIL, defaultSize: railWidth.size() }, VIEW],
);
const currentId = computed(() => mod || landing.value.mod);
const current = computed(
  () => mods.value.find((other) => other.id === currentId.value) ?? mods.value[0],
);
const filter = shallowRef(name);
watch(
  () => name,
  (next) => (filter.value = next),
);
/** The checks picked in the checks menu. A check asked for is picked there, not typed into the filter. */
const checks = shallowRef<string[]>(code ? [code] : []);
watch(
  () => code,
  (next) => (checks.value = next ? [next] : []),
);
/** The diagnostics of the view shown, where the route's row is the index of the open one. */
const shownDiagnostics = computed(() => listDiagnostics(shown.value, current.value?.id));
const opened = computed((): Diagnostic | undefined =>
  row ? shownDiagnostics.value[Number(row)] : undefined,
);
useChip(() => {
  if (!opened.value) return null;

  const { code: check, key, sites } = opened.value;
  const site = sites?.[0];
  const where = site ? ` at ${site.place.path} line ${site.line}` : "";

  return makeChip(check, `Health's ${check} diagnostic about ${key}${where}`);
});

const { data: overview } = useQuery(() => ({
  ...overviewQuery,
  enabled: workspace.isOpen() && shown.value === "mod",
}));
const currentOverview = computed(() =>
  overview.value?.find((counts) => counts.mod === current.value?.id),
);

const { mutate: reorder, isLoading: saving } = useMutation({
  mutation: (next: string[]) => ReorderMods(id, next),
  onSuccess: () => {
    preview.value = [];
  },
});

watch([() => id, () => ids.value.join()], () => {
  preview.value = [];
});
// A row's index points at another diagnostic in another order's report.
watch(order, (next, previous) => {
  if (visible.value && row && !isEqual(next, previous))
    void router.replace({ query: { ...router.currentRoute.value.query, row: undefined } });
});

const rail = computed((): { title: string; rows: RailRow[] }[] =>
  [
    { title: "", rows: [{ view: "summary", label: "Summary", icon: "i-lucide-gauge" }] },
    {
      title: "Workspace",
      rows: [
        {
          view: "conflicts",
          label: "Compatibility",
          icon: "i-lucide-git-merge",
          counts: report.value?.conflicts.counts,
        },
        {
          view: "patch",
          label: "Patches",
          icon: "i-lucide-history",
          counts: report.value?.patch.counts,
        },
      ],
    },
    {
      title: "Your Mods",
      rows: mods.value.filter((workspaceMod) => !workspaceMod.external).map(toModRow),
    },
    {
      title: "External Mods",
      rows: mods.value.filter((workspaceMod) => workspaceMod.external).map(toModRow),
    },
    {
      title: "Error Log",
      rows: [{ view: "log", label: "error.log", icon: "i-lucide-terminal", lines: yours.value }],
    },
  ].filter((group) => group.rows.length),
);

/** toModRow returns the rail's row of a mod. */
function toModRow(workspaceMod: Mod): RailRow {
  return {
    view: "mod",
    mod: workspaceMod,
    label: workspaceMod.descriptor.name,
    counts: groups.value[workspaceMod.id]?.counts,
  };
}

/** matchDiagnostic reports whether a diagnostic has the name or check asked for. */
function matchDiagnostic(diagnostic: Diagnostic): boolean {
  return name ? diagnostic.key === name : diagnostic.code === code;
}

/** matchLogRow reports whether a log row mentions the name or has the check asked for. */
function matchLogRow(diagnostic: Diagnostic): boolean {
  return name ? joinSegments(diagnostic.sentence).includes(name) : diagnostic.code === code;
}

/** isShown reports whether a row of the rail is the view shown. */
function isShown(railRow: RailRow): boolean {
  return railRow.view === shown.value && (!railRow.mod || railRow.mod.id === current.value?.id);
}

/** listDiagnostics returns the diagnostics the given view lists, in row order. */
function listDiagnostics(view: string, modId?: string): Diagnostic[] {
  if (view === "conflicts") return conflicts.value;
  if (view === "patch") return patches.value;
  if (view === "log") return logRows.value;

  return view === "mod" ? (groups.value[modId ?? ""]?.diagnostics ?? []) : [];
}

/** show shows a view, with a mod and a diagnostic open if given. It clears the filter and the checks picked. */
function show(next: string, modId?: string, diagnostic?: Diagnostic): void {
  filter.value = "";
  checks.value = [];
  void router.replace({
    query: {
      view: next,
      mod: modId,
      row: diagnostic && String(listDiagnostics(next, modId).indexOf(diagnostic)),
    },
  });
}

/** showCheck shows the conflicts with their rows filtered to one check. */
function showCheck(check: string): void {
  void router.replace({ query: { view: "conflicts", code: check } });
}

/** openRow opens a diagnostic of the view shown. */
function openRow(diagnostic: Diagnostic): void {
  void router.replace({
    query: {
      view: shown.value,
      mod: shown.value === "mod" ? current.value?.id : undefined,
      row: String(shownDiagnostics.value.indexOf(diagnostic)),
      name: name || undefined,
      code: code || undefined,
    },
  });
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col overflow-hidden">
    <UAlert
      v-if="error"
      color="error"
      variant="subtle"
      title="Health could not check the mods. Reopen the workspace from the Library to try again."
      :description="describeError(error)"
      class="m-4 shrink-0"
    />
    <UAlert
      v-if="logError && shown !== 'log'"
      color="error"
      variant="subtle"
      title="The error log could not be read. Run the game once to write it."
      :description="logError.message"
      class="mx-4 mb-4 shrink-0"
    />
    <!-- A splitter that gains the rail while the page is hidden sizes it -->
    <!-- against no width, so each set of panes gets a new splitter. -->
    <USplitter
      ref="splitter"
      :key="panes.length"
      :items="panes"
      class="min-h-0 grow"
      @layout="panes.length === 2 && railWidth.keep($event)"
      @dragging="railWidth.save"
    >
      <template #rail>
        <nav
          class="flex min-w-0 grow flex-col gap-0.5 overflow-y-auto border-e border-default bg-muted p-2"
        >
          <template v-for="group in rail" :key="group.title">
            <span v-if="group.title" class="px-2 pt-3 pb-1 text-11 font-semibold text-dimmed">
              {{ group.title }}
            </span>
            <button
              v-for="railRow in group.rows"
              :key="railRow.mod?.id ?? railRow.view"
              type="button"
              class="flex items-center gap-2.5 rounded-md px-2 py-1.5 text-start text-12 hover:bg-accented"
              :class="isShown(railRow) ? 'bg-elevated text-highlighted' : 'text-toned'"
              @click="show(railRow.view, railRow.mod?.id)"
            >
              <ModAvatar v-if="railRow.mod" :mod="railRow.mod" size="2xs" />
              <span
                v-else-if="railRow.icon"
                class="flex size-6.5 shrink-0 items-center justify-center rounded-md border border-default bg-elevated"
              >
                <UIcon :name="railRow.icon" class="size-3.5 text-toned" />
              </span>
              <ModName
                v-if="railRow.mod"
                :mod="railRow.mod"
                class="min-w-0 grow truncate font-medium"
              />
              <span v-else class="min-w-0 grow truncate font-medium">{{ railRow.label }}</span>
              <UTooltip v-if="railRow.mod?.external" text="External mod">
                <UIcon
                  name="i-lucide-package"
                  class="size-3.5 shrink-0 text-dimmed"
                  aria-label="External mod"
                />
              </UTooltip>
              <SeverityCounts
                v-if="railRow.counts && !railRow.mod?.disabled"
                :counts="railRow.counts"
              />
              <span
                v-else-if="railRow.lines !== undefined"
                class="shrink-0 text-11 text-toned tabular-nums"
              >
                {{ describeCount(railRow.lines) }}
              </span>
            </button>
          </template>
        </nav>
      </template>
      <template #view>
        <section class="min-w-0 grow">
          <HealthLog
            v-if="shown === 'log'"
            v-model:filter="filter"
            :log="errorLog"
            :error="logError"
            :mods="mods"
            :groups="report?.mods ?? []"
            :yours="yours"
            :external="external"
            :game="game"
            :opened="opened"
            @open="openRow"
            @fix="(modId, diagnostic) => show('mod', modId, diagnostic)"
          />
          <p v-else-if="!report" class="p-6 text-12 text-dimmed">Checking the mods.</p>
          <HealthSummary
            v-else-if="shown === 'summary'"
            :mods="mods"
            :report="report"
            :log="errorLog"
            :yours="yours"
            :external="external"
            :game="game"
            @open="show"
            @check="showCheck"
          />
          <HealthCompatibility
            v-else-if="shown === 'conflicts'"
            v-model:order="order"
            v-model:filter="filter"
            v-model:checks="checks"
            :diagnostics="conflicts"
            :changes="report.changes ?? []"
            :mods="mods"
            :opened="opened"
            :dirty="dirty"
            :saving="saving"
            @open="openRow"
            @save="reorder(order)"
          />
          <HealthPatches
            v-else-if="shown === 'patch'"
            v-model:filter="filter"
            v-model:checks="checks"
            :diagnostics="patches"
            :opened="opened"
            @open="openRow"
          />
          <HealthMod
            v-else-if="current"
            :key="current.id"
            v-model:filter="filter"
            v-model:checks="checks"
            :mod="current"
            :diagnostics="groups[current.id]?.diagnostics ?? []"
            :languages="groups[current.id]?.languages ?? []"
            :overview="currentOverview"
            :log="logRows"
            :conflicts="conflicts"
            :patches="patches"
            :opened="opened"
            @open="openRow"
            @log="(diagnostic) => show('log', undefined, diagnostic)"
            @patch="(diagnostic) => show('patch', undefined, diagnostic)"
            @conflict="(diagnostic) => show('conflicts', undefined, diagnostic)"
          />
        </section>
      </template>
    </USplitter>
  </div>
</template>
