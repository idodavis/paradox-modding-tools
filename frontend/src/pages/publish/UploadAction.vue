<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { createReusableTemplate, useIntervalFn, useNow } from "@vueuse/core";
import { Browser } from "@wailsio/runtime";
import { isEqual, omit } from "es-toolkit";
import { computed, shallowRef, watch } from "vue";
import { useRouter } from "vue-router";

import { useShown } from "@/app/pages";
import DiagnosticRow from "@/components/DiagnosticRow.vue";
import SeverityCounts from "@/components/SeverityCounts.vue";
import { useSeverities } from "@/components/useSeverities";
import { describeCount, describeError, joinSegments, list, plural, toSentence } from "@/lib/format";
import { reportQuery } from "@/queries/health";
import {
  comparisonQuery,
  openItem,
  steamStatusQuery,
  uploadStepsQuery,
  useComparison,
} from "@/queries/publish";
import { useUploadStore } from "@/stores/uploads";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Diagnostic } from "@services/health/models";
import type { Listing } from "@services/publish/models";

import { AGREEMENT_URL } from "./workshop";

const VISIBILITIES = [
  { label: "Private", value: "private" },
  { label: "Friends only", value: "friends" },
  { label: "Public", value: "public" },
  { label: "Unlisted", value: "unlisted" },
];
/** How many minutes an upload stands still before the page asks whether to wait. */
const STALL_MINUTES = 15;

const { modId, listingKey, listing } = defineProps<{
  modId: string;
  listingKey: string;
  listing: Listing;
}>();
const emit = defineEmits<{ review: [] }>();

const [DefineFiles, ReuseFiles] = createReusableTemplate();
const router = useRouter();
const workspace = useWorkspaceStore();
const uploads = useUploadStore();
const visible = useShown();
const now = useNow({ scheduler: (tick) => useIntervalFn(tick, 15_000) });
// "" keeps the item's own visibility.
const picked = shallowRef("");
const confirming = shallowRef(false);

const enabled = computed(() => workspace.isOpen());
const { data: reason } = useQuery(() => ({ ...steamStatusQuery, enabled: enabled.value }));
const { mutate: check, isLoading: checking } = useComparison();
const { severities, findSeverity } = useSeverities();
const { data: report } = useQuery(() => ({
  ...reportQuery(workspace.listModIds()),
  enabled: enabled.value,
}));
const { data: comparison } = useQuery(() => ({
  ...comparisonQuery({ modId, key: listingKey }),
  enabled: enabled.value && visible.value,
}));

// An older listing has no group in Health's report.
const group = computed(() =>
  listingKey ? undefined : report.value?.mods?.find((modGroup) => modGroup.mod === modId),
);
/** The counts of the mod's diagnostics, or of the whole workspace's for a collection. */
const tally = computed(() => (listing.collection ? report.value : group.value));

const sentCount = computed(() => comparison.value?.upload.files?.length ?? 0);
const exclusionCount = computed(() => Object.keys(comparison.value?.upload.excluded ?? {}).length);

const jobId = computed(() => uploads.toJobId(modId, listingKey));
/** The listing's upload, which runs or has failed. */
const job = computed(() => uploads.jobs.find(({ id }) => id === jobId.value));
const healthRoute = computed(() => ({
  name: "health" as const,
  params: { id: workspace.activeId() },
  query: listing.collection ? {} : { view: "mod", mod: modId },
}));
const visibility = computed({
  get: () =>
    picked.value || comparison.value?.steam?.visibility || (listing.workshopId ? "" : "private"),
  set: (next: string) => (picked.value = next),
});
const verdict = computed(() =>
  list(
    (severities.value ?? [])
      .filter((row) => row.counts)
      .flatMap(({ key }) => tally.value?.phrases?.[key] ?? []),
  ),
);
// A key a patch removed or renamed under the mod needs a fix too, and is in the report's patch group, not the mod's.
const fixes = computed(() => {
  const patched = listingKey
    ? []
    : (report.value?.patch.diagnostics ?? []).filter(({ origin }) => origin === modId);

  return [...(group.value?.diagnostics ?? []), ...patched].filter(
    ({ severity }) => findSeverity(severity)?.fix,
  );
});
const worst = computed(() =>
  severities.value?.find((row) => row.counts && row.key === tally.value?.worst),
);
const label = computed(() => {
  if (reason.value) return "Start Steam to upload";

  return listing.workshopId ? "Upload to Steam" : "Create on Steam";
});
const obstacle = computed(() =>
  uploads.running
    ? "Another listing is uploading. This one can start when it ends."
    : (listing.obstacles?.[0] ?? ""),
);
const { data: steps } = useQuery(() => uploadStepsQuery(modId));
const stepAt = computed(() => steps.value?.findIndex((step) => step === job.value?.step) ?? 0);

// When the upload last came further, or the user chose to wait. One tried again may be at the step
// that it failed at.
const heardAt = shallowRef(Date.now());
const quiet = computed(() => Math.floor((now.value.getTime() - heardAt.value) / 60_000));
watch(
  [jobId, () => job.value?.step, () => job.value?.percent, () => job.value?.error],
  () => (heardAt.value = Date.now()),
);

// What was sent is no longer the listing once that is edited. A new item's id from Go is no edit.
watch([() => omit(listing, ["workshopId"]), jobId], ([edited, id], [last, lastId]) => {
  if (id === lastId && !isEqual(edited, last)) uploads.clear(id);
});

/** start uploads the listing, after asking about the mod's diagnostics if it has any. */
function start(): void {
  if (worst.value) confirming.value = true;
  else submit();
}

/** open shows a diagnostic in Health, in the view that lists it. */
function open(diagnostic: Diagnostic): void {
  const patched = report.value?.patch.diagnostics?.indexOf(diagnostic) ?? -1;
  const row = group.value?.diagnostics?.indexOf(diagnostic);
  const query = patched < 0 ? { ...healthRoute.value.query, row } : { view: "patch", row: patched };
  void router.push({ ...healthRoute.value, query });
}

/** submit writes the listing and uploads it. */
function submit(): void {
  confirming.value = false;
  uploads.start({
    modId,
    key: listingKey,
    listing,
    visibility: picked.value || (listing.workshopId ? "" : "private"),
  });
}
</script>

<template>
  <div class="flex shrink-0 flex-col gap-2 border-t border-default px-4.5 py-3.5">
    <DefineFiles>
      <div
        v-if="comparison && !listing.collection"
        class="flex items-center gap-2 text-12 text-dimmed"
      >
        <UIcon name="i-lucide-files" class="size-3.5 shrink-0" />
        <span class="grow truncate">
          Uploads
          <span class="font-medium text-toned tabular-nums">{{ plural(sentCount, "file") }}</span>
          · {{ describeCount(exclusionCount) }} ignored
        </span>
        <UButton
          label="Review"
          variant="link"
          size="xs"
          class="shrink-0 p-0 text-12"
          @click="emit('review')"
        />
      </div>
    </DefineFiles>

    <template v-if="job && !job.error">
      <template v-if="quiet >= STALL_MINUTES">
        <div class="flex items-center gap-2 text-12">
          <span class="size-2 shrink-0 rounded-full bg-warning" />
          No progress from Steam for {{ plural(quiet, "minute") }}
        </div>
        <div class="flex gap-2">
          <UButton
            label="Keep waiting"
            color="neutral"
            variant="subtle"
            class="grow justify-center"
            @click="heardAt = Date.now()"
          />
          <UButton
            label="Stop"
            color="error"
            variant="soft"
            class="grow justify-center"
            :loading="uploads.isStopping"
            @click="uploads.stop()"
          />
        </div>
      </template>
      <template v-else>
        <div class="flex items-center gap-2 text-12">
          <span class="grow">{{ job.step }}</span>
          <span v-if="job.percent >= 0" class="font-mono text-toned">{{ job.percent }}%</span>
          <UButton
            label="Stop"
            color="error"
            variant="link"
            class="p-0 text-12"
            :loading="uploads.isStopping"
            @click="uploads.stop()"
          />
        </div>
        <UProgress :model-value="job.percent < 0 ? null : job.percent" size="xs" />
        <div class="flex gap-1" aria-hidden="true">
          <i
            v-for="(step, index) in steps"
            :key="step"
            class="h-1 grow rounded-full"
            :class="
              index < stepAt ? 'bg-primary' : index === stepAt ? 'bg-primary/50' : 'bg-accented'
            "
          />
        </div>
        <span class="flex flex-wrap gap-x-1.5 text-11 text-dimmed">
          <template v-for="(step, index) in steps" :key="step">
            <span v-if="index">·</span>
            <span :class="{ 'font-medium text-highlighted': index === stepAt }">{{ step }}</span>
          </template>
        </span>
      </template>
    </template>

    <template v-else-if="uploads.sentVersions[jobId] !== undefined">
      <div class="flex items-center gap-2 text-12">
        <UIcon name="i-lucide-check" class="size-3.5 shrink-0 text-success" />
        <span class="grow">{{ uploads.sentVersions[jobId] || listing.title }} is on Steam</span>
        <UButton
          label="View"
          icon="i-lucide-external-link"
          variant="ghost"
          color="neutral"
          size="xs"
          :disabled="!listing.workshopId"
          @click="openItem(listing.workshopId)"
        />
        <UTooltip text="Dismiss">
          <UButton
            icon="i-lucide-x"
            variant="ghost"
            color="neutral"
            size="xs"
            square
            aria-label="Dismiss"
            @click="uploads.clear(jobId)"
          />
        </UTooltip>
      </div>
      <span class="text-11 text-dimmed"
        >Steam confirmed the {{ listing.collection ? "mods" : "files" }}, the page and the change
        note.</span
      >
    </template>

    <template v-else-if="confirming && worst">
      <div class="flex items-start gap-2 text-12">
        <UIcon :name="worst.icon" class="mt-0.5 size-3.5 shrink-0" :class="`text-${worst.color}`" />
        <span class="grow">
          {{ listing.collection ? "These mods have" : "This mod has" }} {{ verdict }}. Steam will
          still take the upload.
        </span>
      </div>
      <ReuseFiles />
      <div
        v-if="fixes.length"
        class="max-h-36 divide-y divide-default overflow-y-auto rounded-lg border border-default bg-default"
      >
        <DiagnosticRow
          v-for="(diagnostic, position) in fixes"
          :key="position"
          :severity="diagnostic.severity"
          :sentence="joinSegments(diagnostic.sentence)"
          :detail="diagnostic.detail"
          mono
          @open="open(diagnostic)"
        >
          <template v-if="diagnostic.count > 1" #trailing>
            <UBadge :label="`×${describeCount(diagnostic.count)}`" size="sm" class="shrink-0" />
          </template>
        </DiagnosticRow>
      </div>
      <div class="flex gap-2">
        <UButton label="Cancel" color="neutral" variant="ghost" @click="confirming = false" />
        <UButton
          label="Show in Health"
          :to="healthRoute"
          color="neutral"
          variant="subtle"
          class="grow justify-center"
        />
        <UButton
          label="Upload anyway"
          color="primary"
          variant="solid"
          class="grow justify-center"
          @click="submit"
        />
      </div>
    </template>

    <template v-else>
      <UButton
        v-if="!listingKey"
        :to="healthRoute"
        color="neutral"
        variant="subtle"
        block
        class="h-9.5 justify-start gap-2.5 text-12"
      >
        <UIcon name="i-lucide-activity" class="size-4 shrink-0 text-dimmed" />
        <span class="grow text-start">Health</span>
        <span v-if="workspace.isDisabled(modId)" class="text-dimmed"
          >Not checked while disabled</span
        >
        <SeverityCounts v-else :counts="tally?.counts" />
        <UIcon name="i-lucide-chevron-right" class="size-3.5 shrink-0 text-dimmed" />
      </UButton>
      <div v-if="job" class="flex items-start gap-2 text-12">
        <UIcon name="i-lucide-circle-x" class="mt-0.5 size-3.5 shrink-0 text-error" />
        <span class="grow wrap-anywhere">{{ describeError(job.error) }}</span>
      </div>
      <span v-if="reason" class="flex items-center gap-2 text-11 text-dimmed">
        <span class="min-w-0 truncate" :title="toSentence(reason)">{{ toSentence(reason) }}</span>
        <UButton
          label="Check again"
          variant="link"
          size="xs"
          class="shrink-0 p-0 text-11"
          :loading="checking"
          @click="check({ modId, key: listingKey })"
        />
      </span>
      <span v-if="obstacle" class="text-12 text-warning">{{ obstacle }}</span>
      <div class="flex gap-2">
        <USelect
          v-model="visibility"
          :items="VISIBILITIES"
          placeholder="Unchanged"
          aria-label="Visibility"
          size="lg"
          class="w-34 shrink-0"
        />
        <UButton
          :label="label"
          icon="i-lucide-upload"
          color="primary"
          variant="solid"
          size="lg"
          class="grow justify-center"
          :disabled="!!reason || !!obstacle"
          :loading="uploads.isStarting && !uploads.running"
          @click="start"
        />
      </div>
      <ReuseFiles />
      <span v-if="listing.workshopId" class="text-center text-11 text-dimmed">
        Updates Workshop item {{ listing.workshopId }}
      </span>
    </template>

    <span class="text-center text-11 text-dimmed">
      Uploading accepts the
      <UButton
        label="Steam Workshop agreement"
        variant="link"
        class="p-0 text-11"
        @click="Browser.OpenURL(AGREEMENT_URL)"
      />
    </span>
  </div>
</template>
