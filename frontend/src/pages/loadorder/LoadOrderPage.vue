<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { mapValues, sumBy } from "es-toolkit";
import { computed, onDeactivated, shallowRef, watch } from "vue";
import { useRouter } from "vue-router";

import { findCommand, LAUNCHES } from "@/app/commands";
import AddModMenu from "@/components/AddModMenu.vue";
import FactText from "@/components/FactText.vue";
import FileSelector from "@/components/FileSelector.vue";
import LeftOutMark from "@/components/LeftOutMark.vue";
import ModList from "@/components/ModList.vue";
import TermInfo from "@/components/TermInfo.vue";
import { useSeverities } from "@/components/useSeverities";
import { describeCount, describeError, ordinal, plural, shortDay } from "@/lib/format";
import { listMoved } from "@/lib/order";
import { reportQuery } from "@/queries/health";
import { stateQuery, suggestedOrderQuery } from "@/queries/workspace";
import { useWorkspaceStore } from "@/stores/workspace";
import type { SentenceSegment } from "@internal/facts/models";
import type { Report } from "@services/health/models";
import type { Mod } from "@services/workspace/models";
import * as workspaceApi from "@services/workspace/service";

import LoadOrderPane from "./LoadOrderPane.vue";
import { listAllChecks, listModChecks } from "./report";

const {
  id,
  mod = "",
  settings = "",
} = defineProps<{
  id: string;
  /** The id of the mod picked. */
  mod?: string;
  /** Whether the mod's settings show from the start, "1" for yes. */
  settings?: string;
}>();

interface Row {
  id: string;
  name: string;
  mod: Mod;
}

const PANES = [
  { slot: "list", minSize: 40 },
  { slot: "pane", defaultSize: 36, minSize: 26 },
];
// A warning's sign, the version, the date and the problems.
const COLUMNS = "1rem 5.5rem 5.5rem 4.5rem";
const MORE = [findCommand("mod.create")].filter((command) => !!command);

const router = useRouter();
const workspace = useWorkspaceStore();
const { data: state } = useQuery(stateQuery);
const { severities } = useSeverities();
const mods = computed(() => workspace.listMods());
const ids = computed(() => mods.value.map((row) => row.id));

const { data: suggested } = useQuery(() => ({
  ...suggestedOrderQuery,
  enabled: workspace.isOpen(),
}));
const isPreview = shallowRef(false);
const order = computed(() => (isPreview.value && suggested.value) || ids.value);
/** The rows as they were dropped, until the workspace has them so. */
const dropped = shallowRef<Row[]>();
const rows = computed({
  get: () =>
    dropped.value ??
    order.value.flatMap((modId) => {
      const found = mods.value.find((row) => row.id === modId);

      return found ? [{ id: modId, name: workspace.originName(modId), mod: found }] : [];
    }),
  set: (next) => {
    dropped.value = next;
    reorder(next.map((row) => row.id));
  },
});
const shownMods = computed(() => rows.value.map((row) => row.mod));
watch(mods, () => (dropped.value = undefined));
// Another app window may move, add or remove a mod meanwhile.
watch([() => id, () => ids.value.join(), () => suggested.value?.join()], discard);
onDeactivated(discard);

const { mutate: reorder, isLoading: isSaving } = useMutation({
  mutation: (next: string[]) => workspaceApi.ReorderMods(id, next),
  onSuccess: discard,
  onError: () => (dropped.value = undefined),
});
const { mutate: locate } = useMutation({
  mutation: ({ modId, dir }: { modId: string; dir: string }) =>
    workspace.updateMod(id, modId, { dir }),
});

// Another order takes seconds to check. Until then the list has the counts of the one before, dimmed.
const {
  data: latest,
  error,
  isPlaceholderData: isChecking,
} = useQuery(() => ({
  ...reportQuery(order.value),
  enabled: workspace.isOpen(),
  placeholderData: (previous: Report | undefined) => previous,
}));
const report = computed(() => (isChecking.value ? undefined : latest.value));
const modChecks = computed(() => (latest.value ? listModChecks(latest.value) : {}));
const allChecks = computed(() => (latest.value ? listAllChecks(latest.value) : []));
/** What the list shows of each mod's checks: the sign of the worst, and how many diagnostics. */
const tallies = computed(() =>
  mapValues(modChecks.value, (checks) => {
    const worst = severities.value?.find(({ key }) => checks.some((row) => row.severity === key));

    return worst && { ...worst, count: describeCount(sumBy(checks, ({ count }) => count)) };
  }),
);

const moves = computed(() => listMoved(ids.value, suggested.value ?? ids.value));
const raised = computed(() => moves.value.filter(({ from, to }) => to < from));
/** The mods that load after ones that need them, each with those. */
const early = computed(() => {
  // Until Auto-order's answer is there, nothing tells which of them it can help.
  if (!suggested.value) return [];

  return shownMods.value.flatMap((needed, place) => {
    const by = shownMods.value.slice(0, place).filter(({ needs }) => needs?.includes(needed.id));

    return by.length ? [{ needed, by }] : [];
  });
});
const waiting = computed(() => [...new Set(early.value.flatMap(({ by }) => by))]);
const warnings = computed(() => {
  const { length } = waiting.value;
  const lacking = mods.value.filter(({ lacks }) => lacks?.length).length;

  return [
    length &&
      `${plural(length, "mod loads", "mods load")} before a mod ${length > 1 ? "they need" : "it needs"}.`,
    lacking && `${plural(lacking, "mod needs", "mods need")} a mod that is not in the workspace.`,
  ].filter(Boolean);
});
const orderNote = computed(() => {
  if (!mods.value.length) return "This workspace has no mods yet.";

  return warnings.value.join(" ") || "Every mod loads after the mods it needs.";
});
const moveSentence = computed((): SentenceSegment[] => [
  ...raised.value.flatMap(({ id: modId, from, to }) => [
    { text: workspace.originName(modId), style: "mod" },
    { text: ` goes from ${ordinal(from)} to ${ordinal(to)}, before ${describeNeeding(modId)}. ` },
  ]),
  { text: "Nothing is saved until you apply the order." },
]);

const filter = shallowRef("");
const picked = computed({
  get: () => mod,
  set: (modId) => void router.replace({ query: modId ? { mod: modId } : {} }),
});
const pickedMod = computed(() => mods.value.find((row) => row.id === mod));

const gameName = computed(() => state.value?.game?.name ?? "");
const otherVersions = computed(() => mods.value.filter((row) => row.otherVersion).length);
/** Whether PMT can write the list of mods this game starts with. */
const setsMods = computed(() => !!state.value?.game?.loadOrderFile);

function discard(): void {
  isPreview.value = false;
}

function describeNeeding(modId: string): string {
  const { length } = mods.value.filter(({ needs }) => needs?.includes(modId));

  return length === 1 ? "the mod that needs it" : `the ${length} mods that need it`;
}

/** Returns from where the preview moves a mod up, or that a mod loads too early, or "". */
function describeSign(modId: string): string {
  if (isPreview.value) {
    const move = raised.value.find((row) => row.id === modId);

    return move ? `Moved up from ${ordinal(move.from)}` : "";
  }

  return waiting.value.some((row) => row.id === modId) ? "Loads before a mod it needs" : "";
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <header class="flex shrink-0 items-center gap-3 border-b border-default px-5 py-3.5">
      <div class="flex min-w-0 grow flex-col gap-0.5">
        <h1 class="flex items-center gap-2 text-20">Load Order <TermInfo term="load order" /></h1>
        <p class="text-13 text-dimmed">
          {{ plural(mods.length, "mod") }} for {{ gameName }} {{ state?.install.version }}
          <span v-if="otherVersions" class="text-warning"
            >· {{ otherVersions }} made for another version</span
          >
          <template v-if="state?.game && !setsMods">
            · Launch starts the mods that the Paradox Launcher last ran</template
          >
        </p>
      </div>
      <UDropdownMenu :items="MORE" :content="{ align: 'end' }">
        <UButton
          icon="i-lucide-ellipsis"
          variant="ghost"
          size="md"
          square
          aria-label="More"
          :disabled="isPreview"
        />
      </UDropdownMenu>
      <AddModMenu>
        <UButton label="Add mods" icon="i-lucide-plus" size="md" :disabled="isPreview" />
      </AddModMenu>
      <UFieldGroup size="md">
        <UButton
          label="Launch"
          icon="i-lucide-play"
          color="primary"
          variant="solid"
          :disabled="isPreview"
          @click="LAUNCHES[0]?.onSelect?.()"
        />
        <UDropdownMenu
          :items="LAUNCHES.filter((command) => command.when())"
          :content="{ align: 'end' }"
        >
          <UButton
            icon="i-lucide-chevron-down"
            color="primary"
            variant="solid"
            square
            aria-label="More ways to launch"
            :disabled="isPreview"
          />
        </UDropdownMenu>
      </UFieldGroup>
    </header>
    <USplitter :items="PANES" auto-save-id="pmt.loadOrder" class="min-h-0 flex-1">
      <template #list>
        <div class="flex min-w-0 flex-1 flex-col">
          <div
            v-if="isPreview"
            class="m-3 flex shrink-0 items-center gap-3.5 rounded-lg border border-primary/40 bg-(--accent-soft) px-4 py-2.5"
          >
            <UIcon name="i-lucide-list-ordered" class="size-4 shrink-0 text-primary" />
            <div class="min-w-0 grow text-12 text-toned">
              <p class="text-13 font-semibold text-highlighted">
                Auto-order moves {{ plural(raised.length, "mod") }}
              </p>
              <FactText :segments="moveSentence" />
            </div>
            <UButton label="Discard" @click="discard()" />
            <UButton
              label="Apply order"
              color="primary"
              variant="solid"
              :loading="isSaving"
              @click="reorder(suggested ?? [])"
            />
          </div>
          <div v-else class="flex shrink-0 items-center gap-3 px-3 py-2.5 text-12">
            <UButton
              label="Auto-order"
              icon="i-lucide-list-ordered"
              variant="subtle"
              color="primary"
              size="md"
              :disabled="!moves.length"
              @click="isPreview = true"
            />
            <span :class="warnings.length ? 'text-warning' : 'text-dimmed'">{{ orderNote }}</span>
            <UInput
              v-model="filter"
              icon="i-lucide-filter"
              placeholder="Filter mods"
              class="ms-auto w-48"
            />
          </div>
          <ModList
            v-model="rows"
            v-model:picked="picked"
            :columns="COLUMNS"
            :filter="isPreview ? '' : filter"
            :disabled="isPreview"
            class="min-h-0 grow overflow-y-auto border-t border-default"
          >
            <template #header>
              <span />
              <span>Game Version</span>
              <span>Updated</span>
              <span>Problems</span>
            </template>
            <template #cells="{ row }">
              <span class="flex" :title="row.mod.leftOut ? 'Turned off' : describeSign(row.id)">
                <LeftOutMark v-if="row.mod.leftOut" />
                <UIcon
                  v-else-if="describeSign(row.id)"
                  :name="isPreview ? 'i-lucide-arrow-up' : 'i-lucide-triangle-alert'"
                  class="size-3.5"
                  :class="isPreview ? 'text-primary' : 'text-warning'"
                />
              </span>
              <span
                class="truncate text-12"
                :class="row.mod.otherVersion ? 'text-warning' : 'text-dimmed'"
                >{{ row.mod.descriptor.supportedVersion || "not said" }}</span
              >
              <span class="text-12 text-dimmed tabular-nums">{{
                shortDay(row.mod.updatedAt)
              }}</span>
              <span
                class="flex items-center gap-1 text-12 tabular-nums"
                :class="[`text-${tallies[row.id]?.color}`, isChecking && 'opacity-45']"
              >
                <UIcon v-if="tallies[row.id]" :name="tallies[row.id]?.icon" class="size-3.5" />
                {{ tallies[row.id]?.count }}
              </span>
            </template>
            <template #under="{ row }">
              <FileSelector
                v-if="row.mod.broken"
                :path="row.mod.dir"
                folder
                :filter="[]"
                @update:path="locate({ modId: row.id, dir: $event })"
              >
                <template #default="{ browse }">
                  <span class="truncate text-12 text-error" :title="row.mod.dir"
                    >Folder not found</span
                  >
                  <UButton label="Locate" size="xs" @click.stop="browse" />
                </template>
              </FileSelector>
            </template>
          </ModList>
        </div>
      </template>
      <template #pane>
        <LoadOrderPane
          :mod="pickedMod"
          :mods="shownMods"
          :moves="moves"
          :early="early"
          :checks="pickedMod ? (modChecks[pickedMod.id] ?? []) : allChecks"
          :report="report"
          :failure="error ? describeError(error) : ''"
          :is-preview="isPreview"
          :is-settings-open="!!settings"
          @close="picked = ''"
        />
      </template>
    </USplitter>
  </div>
</template>
