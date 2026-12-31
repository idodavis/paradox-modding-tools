<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { onKeyStroke } from "@vueuse/core";
import { computed } from "vue";

import { useShown } from "@/app/pages";
import CompareView from "@/components/CompareView.vue";
import StatusFacts from "@/components/StatusFacts.vue";
import { fileUrl } from "@/lib/file";
import {
  day,
  describeAge,
  describeDifferenceLabel,
  MARKS,
  toDifferenceId,
  toSentence,
} from "@/lib/format";
import { findLanguage } from "@/lib/language";
import { comparedFileQuery, useComparison } from "@/queries/publish";
import { placeQuery } from "@/queries/workspace";
import { useWorkspaceStore } from "@/stores/workspace";
import { Format } from "@internal/engine/game/models";
import type { Comparison, Listing } from "@services/publish/models";

import DifferenceList from "./DifferenceList.vue";
import { groupListing } from "./workshop";

/** FACTS is the status bar's hint on how to leave the compare. */
const FACTS = [{ label: "Esc", value: "returns to the page" }];

const { modId, listingKey, listing, comparison } = defineProps<{
  modId: string;
  listingKey: string;
  listing: Listing;
  comparison: Comparison;
}>();
const emit = defineEmits<{ back: [] }>();
/** The id of the difference the compare shows. */
const picked = defineModel<string>("picked", { required: true });

const workspace = useWorkspaceStore();
const enabled = computed(() => workspace.isOpen());
const { mutate: check, isLoading: checking } = useComparison();
const visible = useShown();

const groups = computed(() =>
  [
    ...groupListing(comparison.listing),
    { label: "Files", differences: comparison.files ?? [] },
  ].filter(({ differences }) => differences.length),
);
const current = computed(() =>
  groups.value
    .flatMap((group) => group.differences)
    .find((difference) => toDifferenceId(difference) === picked.value),
);
const relativePath = computed(() => current.value?.relativePath ?? "");
const file = computed(() =>
  comparison.upload.files?.find((one) => one.relativePath === relativePath.value),
);
// Where the mod has the file, or had it. It tells the language of both sides.
const path = computed(() => {
  const folder = workspace.listMods().find((mod) => mod.id === modId)?.dir;

  return folder && relativePath.value ? `${folder}/${relativePath.value}` : "";
});
const { data: place } = useQuery(() => ({
  ...placeQuery(path.value),
  enabled: enabled.value && !!path.value,
}));
const textual = computed(
  () => place.value?.format !== Format.FormatImage && place.value?.format !== Format.FormatBinary,
);
/** Steam's side of the compare, then the mod's, each with its picture's address. */
const pictures = computed(() => [
  {
    label: comparison.steam ? `On Steam · ${day(comparison.steam.updatedAt)}` : "On Steam",
    color: "error" as const,
    url: current.value?.status !== "added" && fileUrl(`${comparison.folder}/${relativePath.value}`),
    missing: "Not on Steam",
  },
  {
    label: ["Local", listing.version].filter(Boolean).join(" · "),
    color: "success" as const,
    url: file.value && fileUrl(file.value.path),
    missing: "Not in the upload",
  },
]);
// The texts wait for the language, or they would be drawn without colors.
const { data: sides } = useQuery(() => ({
  ...comparedFileQuery({ modId, key: listingKey, relativePath: relativePath.value }),
  enabled: enabled.value && !!place.value && textual.value,
}));
const texts = computed(() => {
  const field = current.value?.field;
  if (field === "file") return [sides.value?.[0] ?? "", sides.value?.[1] ?? ""];
  // Each mod of a collection shows in the whole load order.
  const difference = comparison.listing?.find((row) => row.field === field) ?? current.value;

  return [difference?.before ?? "", difference?.after ?? ""];
});

// Escape goes back, unless a dialog is open over the page or something has used the key.
onKeyStroke("Escape", (event) => {
  if (visible.value && !event.defaultPrevented && !document.querySelector("[role=dialog]"))
    emit("back");
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div class="flex h-14 shrink-0 items-center gap-2.5 border-b border-default ps-3.5 pe-4">
      <UTooltip text="Back to the page (Esc)">
        <UButton
          icon="i-lucide-chevron-left"
          variant="ghost"
          color="neutral"
          square
          aria-label="Back to the page"
          @click="emit('back')"
        />
      </UTooltip>
      <span class="shrink-0 text-13 font-semibold text-highlighted">Changes on Steam</span>
      <span class="truncate text-12 text-dimmed"
        >Checked {{ describeAge(comparison.checkedAt, "short") }}.</span
      >
      <span class="grow" />
      <UButton
        label="Check again"
        icon="i-lucide-refresh-cw"
        color="neutral"
        variant="subtle"
        :loading="checking"
        @click="check({ modId, key: listingKey })"
      />
    </div>

    <p v-if="comparison.status === 'unknown'" class="p-5 text-13 text-dimmed">
      {{ toSentence(comparison.reason) }}
    </p>
    <p v-else-if="comparison.status === 'new'" class="p-5 text-13 text-dimmed">
      Nothing to compare yet: this mod is not on the Workshop. The first upload creates its item and
      sends its files.
    </p>
    <p v-else-if="!current" class="p-5 text-13 text-dimmed">
      Nothing differs: the next upload sends what Steam has.
    </p>
    <div v-else class="flex min-h-0 grow">
      <nav
        class="flex w-65 shrink-0 flex-col overflow-y-auto border-e border-default bg-muted py-2"
      >
        <DifferenceList :groups="groups" :lit="picked" @pick="picked = $event" />
        <p v-if="!listing.collection" class="px-3 pt-3 text-11 text-dimmed">
          Ignored files are not in this list.
        </p>
      </nav>

      <CompareView
        v-if="textual"
        :left="texts[0] ?? ''"
        :right="texts[1] ?? ''"
        :left-path="path"
        :right-path="path"
        :language="findLanguage(place)"
        :left-label="pictures[0]!.label"
        :right-label="pictures[1]!.label"
      >
        <template #header>
          <b class="font-mono font-semibold" :class="MARKS[current.status]?.color">
            {{ MARKS[current.status]?.letter }}
          </b>
          <span
            class="truncate font-medium text-toned"
            :class="{ 'font-mono': current.field === 'file' }"
          >
            {{ describeDifferenceLabel(current) }}
          </span>
        </template>
      </CompareView>
      <div
        v-else-if="place?.format === Format.FormatImage"
        class="grid min-w-0 grow grid-cols-2 divide-x divide-default"
      >
        <div
          v-for="{ label, color, url, missing } in pictures"
          :key="missing"
          class="flex min-h-0 min-w-0 flex-col"
        >
          <div class="flex h-8 shrink-0 items-center border-b border-default bg-muted px-3">
            <UBadge :label="label" :color="color" variant="subtle" size="md" />
          </div>
          <div class="flex min-h-0 grow items-center justify-center p-4 text-12 text-dimmed">
            <img
              v-if="url"
              :src="url"
              :alt="describeDifferenceLabel(current)"
              class="max-h-full max-w-full object-contain"
            />
            <template v-else>{{ missing }}</template>
          </div>
        </div>
      </div>
      <p v-else class="grow p-5 text-13 text-dimmed">
        {{ describeDifferenceLabel(current) }} is not text, and
        {{ MARKS[current.status]?.sentence }}.
      </p>
    </div>

    <StatusFacts :facts="FACTS" />
  </div>
</template>
