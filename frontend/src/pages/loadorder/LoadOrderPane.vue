<script setup lang="ts">
import { useMutation } from "@pinia/colada";
import { Browser } from "@wailsio/runtime";
import { groupBy, partition, sortBy, sumBy } from "es-toolkit";
import { computed } from "vue";

import { removeMod } from "@/app/commands";
import FactText from "@/components/FactText.vue";
import ModAvatar from "@/components/ModAvatar.vue";
import ModTitle from "@/components/ModTitle.vue";
import PaneSection from "@/components/PaneSection.vue";
import { useSeverities } from "@/components/useSeverities";
import { nameOf } from "@/lib/file";
import { countWinners, describeCount, ordinal, plural, shortDay, toPageURL } from "@/lib/format";
import type { Moved } from "@/lib/order";
import { useEditorStore } from "@/stores/editor";
import { useWorkspaceStore } from "@/stores/workspace";
import type { SentenceSegment } from "@internal/facts/models";
import type { CheckCount, Report } from "@services/health/models";
import type { Mod } from "@services/workspace/models";
import * as workspaceApi from "@services/workspace/service";

import ModSettings from "./ModSettings.vue";
import { listModConflicts, listOverwrites } from "./report";

const {
  mod = undefined,
  mods,
  moves,
  early,
  checks,
  report = undefined,
  failure,
  isPreview,
  isSettingsOpen,
} = defineProps<{
  /** The mod to show in full. Without one, the pane sums up the list. */
  mod?: Mod;
  /** The mods in the order shown. */
  mods: Mod[];
  /** What Auto-order moves. */
  moves: Moved[];
  /** The mods that load too late for others, which need them. */
  early: { needed: Mod; by: Mod[] }[];
  /** The checks that count against the mod, or in the whole list. */
  checks: CheckCount[];
  /** The report of the order shown, once it is there. */
  report?: Report;
  /** Why there is no report, or "". */
  failure: string;
  /** Whether the order shown is Auto-order's, which is not saved yet. */
  isPreview: boolean;
  /** Whether the mod's settings show from the start. */
  isSettingsOpen: boolean;
}>();
const emit = defineEmits<{ close: [] }>();

/** How many of the keys and files that change winner between two mods are named. */
const KEYS_SHOWN = 12;
const OPEN_IN_HEALTH = {
  label: "Open in Health",
  variant: "link",
  size: "xs",
  class: "p-0",
} as const;

const workspace = useWorkspaceStore();
const { severities, findSeverity } = useSeverities();

const line = computed(() => {
  if (!mod) return "";
  const { version, supportedVersion } = mod.descriptor;
  const updated = shortDay(mod.updatedAt);

  return [
    version,
    supportedVersion && `made for ${supportedVersion}`,
    updated && `updated ${updated}`,
    describeStanding(mod),
  ]
    .filter(Boolean)
    .join(", ");
});
const workshopId = computed(
  () =>
    mod?.workshopId ||
    mod?.descriptor.workshopId ||
    // Steam names the folder of its copy by the item's id.
    (mod?.workshop && nameOf(mod.dir)),
);
const offHint = computed(() => {
  // PMT cannot set the mods of every game it launches.
  const isLaunched = !!workspace.active()?.game?.loadOrderFile;

  return `A mod that is off is left out of the checks between mods${isLaunched ? " and of Launch" : ""}. Code and Almanac still read it.`;
});

const { mutate: openFile } = useMutation({
  mutation: async (path: string) => useEditorStore().show(await workspaceApi.Locate(path)),
});
const { mutate: turn } = useMutation({
  mutation: ({ id, leftOut }: Mod) =>
    workspace.updateMod(workspace.activeId(), id, { leftOut: !leftOut }),
});
const { mutate: remove } = useMutation({
  mutation: ({ id, descriptor }: Mod) => removeMod(workspace.activeId(), id, descriptor.name),
});

const lateIssues = computed(() =>
  early
    .filter(({ needed, by }) => !mod || [needed, ...by].includes(mod))
    .flatMap(({ needed, by }): SentenceSegment[][] => {
      const [stuck, helped] = partition(by, (other) => findPlace(other) < findPlace(needed));
      const move = moves.find(({ id }) => id === needed.id);
      const moved = move ? ` Auto-order moves it up to ${ordinal(move.to)}.` : "";
      const place = ordinal(mods.indexOf(needed) + 1);

      return [
        ...(helped.length
          ? [
              [
                ...sayNeeds(helped),
                ...nameMods([needed]),
                { text: `, which loads ${place}.${moved}` },
              ],
            ]
          : []),
        ...stuck.map((other) => [
          ...nameMods([other, needed]),
          { text: " need each other, so Auto-order cannot put both in order." },
        ]),
      ];
    }),
);
const missingIssues = computed(() =>
  mods
    .filter((other) => other.lacks?.length && (!mod || other === mod))
    .map((other): SentenceSegment[] => [
      ...sayNeeds([other]),
      ...listNames((other.lacks ?? []).map(({ id, title }) => title || id)),
      { text: `, which ${other.lacks?.length === 1 ? "is" : "are"} not in the workspace.` },
    ]),
);
const issues = computed(() => [...lateIssues.value, ...missingIssues.value]);

/** The mods that Auto-order moves up. The others only make room for them. */
const raised = computed(() => moves.filter(({ from, to }) => to < from));
const ownMove = computed(() => moves.find(({ id }) => id === mod?.id));
const needing = computed(() => mods.filter(({ needs }) => mod && needs?.includes(mod.id)));
const reason = computed((): SentenceSegment[] => {
  const move = ownMove.value;
  if (!move || move.to < move.from) return [];
  const passing = mods.filter(({ id }) =>
    raised.value.some((other) => other.id === id && other.from > move.from && other.to < move.to),
  );
  const isNeeded = passing.some(({ id }) => mod?.needs?.includes(id));

  return [
    ...nameMods(passing),
    {
      text: `${isNeeded ? ", which it needs," : ""} now ${passing.length > 1 ? "load" : "loads"} before it.`,
    },
  ];
});

const winners = computed(() => {
  const own = (report?.changes ?? []).filter(
    ({ before, after }) => !mod || [before, after].includes(mod.id),
  );
  const [same, changed] = partition(own, ({ isSame }) => isSame);

  return {
    same: same.length,
    count: changed.length,
    pairs: Object.entries(groupBy(changed, ({ before, after }) => `${before} ${after}`)).map(
      ([key, changes]) => ({ key, changes, before: changes[0].before, after: changes[0].after }),
    ),
  };
});

const sortedChecks = computed(() =>
  sortBy(checks, [
    ({ severity }) => severities.value?.findIndex(({ key }) => key === severity) ?? 0,
    ({ count }) => -count,
  ]),
);
const health = computed(() => ({
  name: "health" as const,
  params: { id: workspace.activeId() },
  query: mod ? { view: "mod", mod: mod.id } : {},
}));
const healthConflicts = computed(() => ({ ...health.value, query: { view: "conflicts" } }));
const conflicts = computed(() => {
  if (!mod || !report) return [];
  const name = workspace.originName(mod.id);

  return listModConflicts(report, mod.id).map(({ id, shared, won, lost }) => ({
    id,
    shared: describeCount(shared),
    title: `${name} wins ${describeCount(won)}, ${workspace.originName(id)} wins ${describeCount(lost)}`,
    shares: [drawShare(mod.id, won / shared), drawShare(id, lost / shared)],
  }));
});
const overwrites = computed(() => (!mod && report ? listOverwrites(report) : []));

/** Returns whose a mod is, or whether one of the user's own is on Steam. */
function describeStanding(own: Mod): string {
  if (own.workshop) return "Steam's copy";
  if (own.external) return "external mod";

  return workshopId.value ? "on Steam" : "not published";
}

/** Returns the place a mod has in Auto-order. */
function findPlace(other: Mod): number {
  return moves.find(({ id }) => id === other.id)?.to ?? mods.indexOf(other) + 1;
}

/** Returns mods' names as a sentence lists them. */
function listNames(names: string[]): SentenceSegment[] {
  return names.flatMap((name, index) => [
    ...(index ? [{ text: index === names.length - 1 ? " and " : ", " }] : []),
    { text: name, style: "mod" },
  ]);
}

function nameMods(listed: Mod[]): SentenceSegment[] {
  return listNames(listed.map(({ id }) => workspace.originName(id)));
}

/** Returns the start of a sentence on what mods need, where "It" is the mod shown. */
function sayNeeds(listed: Mod[]): SentenceSegment[] {
  if (mod && listed.includes(mod)) return [{ text: "It needs " }];

  return [...nameMods(listed), { text: listed.length > 1 ? " need " : " needs " }];
}

function drawShare(id: string, share: number) {
  return { id, style: { width: `${share * 100}%`, background: workspace.originColor(id) } };
}

function pathIn(modId: string, relativePath: string): string {
  return `${mods.find(({ id }) => id === modId)?.dir}/${relativePath}`;
}
</script>

<template>
  <aside class="flex min-w-0 flex-1 flex-col overflow-y-auto border-s border-default bg-muted">
    <div v-if="mod" class="flex flex-col gap-3.5 border-b border-default px-5 pt-4 pb-3.5">
      <div class="flex items-center gap-3.5">
        <ModAvatar :mod="mod" size="3xl" />
        <div class="flex min-w-0 grow flex-col gap-0.5">
          <h2
            class="text-16 font-semibold wrap-anywhere"
            :style="{ color: workspace.originTextColor(mod.id) }"
          >
            {{ workspace.originName(mod.id) }}
          </h2>
          <span v-if="mod.broken" class="text-12 text-error">Folder not found</span>
          <span v-else class="text-12 text-dimmed">{{ line }}</span>
        </div>
        <UTooltip text="Show the whole list">
          <UButton
            icon="i-lucide-x"
            variant="ghost"
            square
            aria-label="Show the whole list"
            class="self-start"
            @click="emit('close')"
          />
        </UTooltip>
      </div>
      <div class="flex flex-wrap items-center gap-1.5">
        <UButton
          label="Open in Code"
          icon="i-lucide-code"
          :disabled="mod.broken || !mod.descriptor.path"
          @click="openFile(mod.descriptor.path)"
        />
        <UButton
          v-if="workshopId"
          label="Workshop page"
          icon="i-lucide-external-link"
          @click="Browser.OpenURL(toPageURL(workshopId))"
        />
        <UTooltip :text="offHint">
          <UButton :label="mod.leftOut ? 'Turn on' : 'Turn off'" @click="turn(mod)" />
        </UTooltip>
        <UTooltip text="Remove from the workspace">
          <UButton
            icon="i-lucide-trash-2"
            color="error"
            variant="ghost"
            square
            aria-label="Remove from the workspace"
            @click="remove(mod)"
          />
        </UTooltip>
      </div>
    </div>
    <p v-else class="border-b border-default px-5 py-3.5 text-12 text-dimmed">
      Pick a mod to see its problems, its conflicts and its settings.
    </p>

    <PaneSection v-if="isPreview && (ownMove || !mod)" title="Moved Mods">
      <template v-if="!mod">
        <div v-for="move in raised" :key="move.id" class="flex items-center gap-2 text-12">
          <ModTitle :origin="move.id" />
          <span class="ms-auto shrink-0 text-dimmed"
            >{{ ordinal(move.from) }} to {{ ordinal(move.to) }}</span
          >
        </div>
      </template>
      <template v-else-if="ownMove">
        <p class="text-12 text-toned">
          From {{ ordinal(ownMove.from) }} to {{ ordinal(ownMove.to) }}.
          <FactText v-if="reason.length" :segments="reason" />
          <template v-else>Auto-order puts a mod before the mods that need it:</template>
        </p>
        <template v-if="!reason.length">
          <ModTitle v-for="other in needing" :key="other.id" :origin="other.id" class="text-12" />
        </template>
      </template>
    </PaneSection>
    <PaneSection
      v-if="isPreview"
      title="Changed Winners"
      :count="report ? winners.count : undefined"
    >
      <p v-if="!report" class="flex items-center gap-2 text-12 text-dimmed">
        <UIcon v-if="!failure" name="i-lucide-loader-circle" class="size-3.5 animate-spin" />
        {{ failure || "Checking the new order…" }}
      </p>
      <template v-else>
        <div v-for="pair in winners.pairs" :key="pair.key" class="flex flex-col gap-1.5 text-12">
          <div class="flex items-center gap-1.5">
            <ModTitle v-if="pair.before" :origin="pair.before" />
            <UIcon name="i-lucide-arrow-right" class="size-3.5 shrink-0 text-dimmed" />
            <ModTitle :origin="pair.after" />
            <span class="ms-auto shrink-0 text-dimmed">{{ countWinners(pair.changes) }}</span>
          </div>
          <div class="flex flex-col items-start rounded-md border border-default bg-default p-2">
            <template
              v-for="change in pair.changes.slice(0, KEYS_SHOWN)"
              :key="`${change.database} ${change.key}`"
            >
              <UButton
                v-if="change.isFile"
                :label="change.key"
                variant="link"
                size="xs"
                class="h-5 max-w-full p-0 font-mono"
                :ui="{ label: 'truncate' }"
                @click="openFile(pathIn(change.after, change.key))"
              />
              <span v-else class="h-5 max-w-full truncate font-mono text-toned"
                >{{ change.key }}
                <span class="font-sans text-dimmed">{{ change.databaseLabel }}</span></span
              >
            </template>
            <span v-if="pair.changes.length > KEYS_SHOWN" class="text-dimmed"
              >and {{ describeCount(pair.changes.length - KEYS_SHOWN) }} more</span
            >
          </div>
        </div>
        <p v-if="!winners.count" class="text-12 text-dimmed">
          No file or definition gets another winner.
        </p>
        <p v-if="winners.same" class="text-12 text-dimmed">
          {{ plural(winners.same, "more file has", "more files have") }} the same content in both
          copies.
        </p>
      </template>
    </PaneSection>
    <PaneSection v-else-if="issues.length" title="Load Order Issues" class="bg-warning/8">
      <p v-for="(issue, index) in issues" :key="index" class="text-12 text-toned">
        <FactText :segments="issue" />
      </p>
    </PaneSection>

    <PaneSection title="Problems" :count="report ? sumBy(checks, ({ count }) => count) : undefined">
      <template #actions>
        <UButton v-bind="OPEN_IN_HEALTH" :to="health" />
      </template>
      <p v-if="!report" class="text-12 text-dimmed">{{ failure || "Checking the mods…" }}</p>
      <p v-else-if="!checks.length" class="text-12 text-dimmed">No problems.</p>
      <ul
        v-else
        class="grid grid-cols-[auto_auto_minmax(0,1fr)] gap-x-2 gap-y-1.5 text-12 text-toned"
      >
        <li
          v-for="check in sortedChecks"
          :key="`${check.severity} ${check.code}`"
          class="col-span-full grid grid-cols-subgrid items-center"
        >
          <UIcon
            :name="findSeverity(check.severity)?.icon"
            class="size-3.5"
            :class="`text-${findSeverity(check.severity)?.color}`"
          />
          <b class="text-end font-semibold text-highlighted tabular-nums">{{
            describeCount(check.count)
          }}</b>
          {{ check.label }}
        </li>
      </ul>
    </PaneSection>

    <PaneSection v-if="conflicts.length" title="Conflicts" :count="conflicts.length">
      <template #actions>
        <UButton v-bind="OPEN_IN_HEALTH" :to="healthConflicts" />
      </template>
      <div
        class="grid grid-cols-[minmax(0,1fr)_3.5rem_7rem] items-center gap-x-3 gap-y-1.5 text-12"
      >
        <span class="text-dimmed">Mod</span>
        <span class="text-end text-dimmed">Shared</span>
        <span class="text-dimmed">Winner</span>
        <template v-for="other in conflicts" :key="other.id">
          <ModTitle :origin="other.id" />
          <span class="text-end tabular-nums">{{ other.shared }}</span>
          <span
            class="flex h-1.75 gap-0.5 overflow-hidden rounded-full bg-accented"
            :title="other.title"
          >
            <span
              v-for="share in other.shares"
              :key="share.id"
              class="h-full"
              :style="share.style"
            />
          </span>
        </template>
      </div>
    </PaneSection>
    <PaneSection v-if="overwrites.length" title="Overwrites">
      <template #actions>
        <UButton v-bind="OPEN_IN_HEALTH" :to="healthConflicts" />
      </template>
      <div
        class="grid grid-cols-[minmax(0,1fr)_4.5rem_minmax(0,1fr)] items-center gap-x-3 gap-y-1.5 text-12"
      >
        <span class="text-dimmed">Mod</span>
        <span class="text-end text-dimmed">Overwritten</span>
        <span class="text-dimmed">By</span>
        <template v-for="row in overwrites" :key="`${row.id} ${row.by}`">
          <ModTitle :origin="row.id" />
          <b class="text-end font-semibold tabular-nums">{{ describeCount(row.overwritten) }}</b>
          <ModTitle :origin="row.by" />
        </template>
      </div>
    </PaneSection>

    <PaneSection
      v-if="mod"
      :key="`${mod.id} ${isSettingsOpen}`"
      title="Mod Settings"
      :fold="!isSettingsOpen"
    >
      <ModSettings :mod="mod" />
    </PaneSection>
  </aside>
</template>
