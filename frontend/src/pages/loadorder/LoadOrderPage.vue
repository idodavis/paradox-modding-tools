<script setup lang="ts">
import type { DropdownMenuItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { mapValues, sumBy } from "es-toolkit";
import { computed, onDeactivated, shallowRef, watch } from "vue";
import { useRouter } from "vue-router";

import { findCommand, LAUNCHES, openPage } from "@/app/commands";
import FactText from "@/components/FactText.vue";
import FileSelector from "@/components/FileSelector.vue";
import InstallVersion from "@/components/InstallVersion.vue";
import LaunchButton from "@/components/LaunchButton.vue";
import ModList from "@/components/ModList.vue";
import ModSwitch from "@/components/ModSwitch.vue";
import TermInfo from "@/components/TermInfo.vue";
import { useSeverities } from "@/components/useSeverities";
import { describeCount, describeError, ordinal, plural, shortDay } from "@/lib/format";
import { listMoved } from "@/lib/order";
import { reportQuery } from "@/queries/health";
import { suggestedOrderQuery } from "@/queries/workspace";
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
// A warning's sign, the version, the date, the problems and the switch, with the row's padding. The
// switch keeps its room in a narrow list, and the words before it give way.
const COLUMNS = "1rem minmax(0, 5.5rem) minmax(0, 5.5rem) minmax(0, 4.5rem) 2.75rem";
const IN_ORDER = "Every mod loads after the mods it needs.";

const router = useRouter();
const workspace = useWorkspaceStore();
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
/** The mods that load after ones that need them, each with those. A disabled mod's place does not count. */
const early = computed(() => {
  // Until Auto-order's answer is there, nothing tells which of them it can help.
  if (!suggested.value) return [];
  const loaded = shownMods.value.filter((row) => !row.disabled);

  return loaded.flatMap((needed, place) => {
    const by = loaded.slice(0, place).filter(({ needs }) => needs?.includes(needed.id));

    return by.length ? [{ needed, by }] : [];
  });
});
const waiting = computed(() => [...new Set(early.value.flatMap(({ by }) => by))]);
const warnings = computed(() => {
  const { length } = waiting.value;
  const lacking = mods.value.filter(
    ({ disabled, lacks, needs }) =>
      !disabled && (lacks?.length || needs?.some(workspace.isDisabled)),
  ).length;

  return [
    length &&
      `${plural(length, "mod loads", "mods load")} before a mod ${length > 1 ? "they need" : "it needs"}.`,
    lacking && `${plural(lacking, "mod needs", "mods need")} a mod that is missing or disabled.`,
  ].filter(Boolean);
});
const orderNote = computed(() => {
  if (!mods.value.length) return "This workspace has no mods yet.";

  return warnings.value.join(" ") || IN_ORDER;
});
/** Why Auto-order is off, or "". */
const offReason = computed(() => {
  if (moves.value.length || !suggested.value) return "";

  return waiting.value.length ? "The mods out of order need each other." : IN_ORDER;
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

const active = computed(() => workspace.active());
const otherVersions = computed(
  () => mods.value.filter((row) => row.otherVersion && !row.disabled).length,
);
const more = computed<DropdownMenuItem[]>(() => [
  ...["mod.create", "publish.collection"].flatMap((command) => findCommand(command) ?? []),
  {
    label: "Copy to a new workspace",
    icon: "i-lucide-copy",
    onSelect: () => openPage("new-workspace", { from: id }),
  },
]);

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
        <p v-if="active" class="text-13 text-dimmed">
          {{ plural(mods.length, "mod") }} for {{ active.game?.name }}
          <InstallVersion :install="active.install" />
          <span v-if="otherVersions" class="ms-1 text-warning"
            >· {{ otherVersions }} made for another version</span
          >
        </p>
      </div>
      <UDropdownMenu :items="more" :content="{ align: 'end' }">
        <UButton
          icon="i-lucide-ellipsis"
          variant="ghost"
          size="md"
          square
          aria-label="More"
          :disabled="isPreview"
        />
      </UDropdownMenu>
      <UButton
        label="Add mods"
        icon="i-lucide-plus"
        size="md"
        :disabled="isPreview"
        @click="findCommand('mod.add')?.onSelect?.()"
      />
      <LaunchButton :launches="LAUNCHES" label="Launch" size="md" :disabled="isPreview" />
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
            <UTooltip :text="offReason" :disabled="!offReason">
              <span class="inline-flex">
                <!-- A disabled button hears no pointer, so the span has the tooltip. -->
                <UButton
                  label="Auto-order"
                  icon="i-lucide-list-ordered"
                  variant="subtle"
                  color="primary"
                  size="md"
                  :disabled="!moves.length"
                  class="disabled:pointer-events-none"
                  @click="isPreview = true"
                />
              </span>
            </UTooltip>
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
              <span class="truncate">Game Version</span>
              <span class="truncate">Updated</span>
              <span class="truncate">Problems</span>
              <span />
            </template>
            <template #cells="{ row }">
              <span class="flex" :title="describeSign(row.id)">
                <UIcon
                  v-if="describeSign(row.id)"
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
              <span class="truncate text-12 text-dimmed tabular-nums">{{
                shortDay(row.mod.updatedAt)
              }}</span>
              <span v-if="row.mod.disabled" class="truncate text-12 text-dimmed">Disabled</span>
              <span
                v-else
                class="flex items-center gap-1 overflow-hidden text-12 tabular-nums"
                :class="[`text-${tallies[row.id]?.color}`, isChecking && 'opacity-45']"
              >
                <UIcon v-if="tallies[row.id]" :name="tallies[row.id]?.icon" class="size-3.5" />
                {{ tallies[row.id]?.count }}
              </span>
              <ModSwitch :origin="row.id" />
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
