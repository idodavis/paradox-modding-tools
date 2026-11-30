<!--
  The card of a word: its facts, its problems, where the mods write it and
  what the game's patches did to it. The editor shows it at the pointer, and
  the lexicon in an open row.
-->
<script setup lang="ts">
import { computed } from "vue";
import { useQuery } from "@pinia/colada";

import type { Card, Diagnostic } from "@services/lsp/models";

import { SYNTAX } from "../lib/syntax";
import { codesQuery, fileUrl, PICTURE_SIDES, useLevels } from "../queries";
import { useSettingsStore } from "../stores/settings";
import { useWorkspaceStore } from "../stores/workspace";
import OriginChip from "./OriginChip.vue";
import ProblemRow from "./ProblemRow.vue";
import SourceLink from "./SourceLink.vue";

const { card, problems = [] } = defineProps<{ card: Card | null; problems?: Diagnostic[] }>();
defineSlots<{
  /** The host's hints at the card's foot, such as the editor's keys. */
  footer?: () => unknown;
}>();

const SITES_SHOWN = 4;
/** MASK draws a picture the game tints as a shape in the text's color. */
const MASK = { maskSize: "contain", maskRepeat: "no-repeat", maskPosition: "center" };

const settings = useSettingsStore();
const workspace = useWorkspaceStore();
const { data: codes } = useQuery(codesQuery);
const { findLevel } = useLevels();
const short = computed(() => settings.isHidden("hover.details"));

/** describeProblem returns a problem's effect in the game and its advice. */
function describeProblem(problem: Diagnostic): [string, string][] {
  const all = [
    ["In the game", findLevel(problem.level)?.cost],
    ["What to do", codes.value?.find((code) => code.id === problem.code)?.advice],
  ];
  return all.filter((row): row is [string, string] => !!row[1]);
}

const sites = computed(() => (card?.sites ?? []).slice(0, SITES_SHOWN));
// The label takes the color the editor gives the word, on a faint wash of
// it. A word with no color of its own keeps the plain label.
const tint = computed(() => {
  const syntax = SYNTAX[card?.token ?? ""];
  if (!syntax) return undefined;
  const color = `var(--syn-${syntax})`;
  return {
    color,
    fontWeight: `var(--syn-${syntax}-weight, inherit)`,
    backgroundColor: `color-mix(in oklab, ${color} 12%, transparent)`,
    "--tw-ring-color": `color-mix(in oklab, ${color} 30%, transparent)`,
  };
});
</script>

<template>
  <div class="flex flex-col divide-y divide-default overflow-hidden">
    <div v-if="problems.length" class="flex flex-col py-1" :class="card && 'border-b border-accented'">
      <div v-for="(problem, index) in problems" :key="index" class="flex flex-col">
        <ProblemRow dense plain :level="problem.level" :message="problem.message" :detail="problem.label">
          <template #trailing>
            <span class="shrink-0 font-mono text-11 text-dimmed"
              >{{ problem.range.startLineNumber }}:{{ problem.range.startColumn }}</span
            >
          </template>
        </ProblemRow>
        <div class="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-2.5 gap-y-1 px-3 pt-1 pb-1.5 text-12">
          <template v-for="[label, text] in describeProblem(problem)" :key="label">
            <span class="text-dimmed">{{ label }}</span>
            <span class="text-toned">{{ text }}</span>
          </template>
        </div>
      </div>
    </div>
    <template v-if="card">
      <div class="flex flex-col gap-1 px-3.5 py-2.5">
        <div class="flex min-w-0 items-center gap-2">
          <span
            v-if="card.picture && card.silhouette"
            class="block size-6 shrink-0 bg-(--fg-1)"
            :style="{ ...MASK, maskImage: `url('${fileUrl(card.picture, PICTURE_SIDES.icon)}')` }"
          />
          <img
            v-else-if="card.picture"
            :src="fileUrl(card.picture, PICTURE_SIDES.icon)"
            alt=""
            class="size-6 shrink-0 object-contain"
          />
          <UBadge
            :label="card.class ? `${card.what} · ${card.class}` : card.what"
            color="neutral"
            variant="subtle"
            size="sm"
            :style="tint"
          />
          <span class="min-w-0 font-mono text-13 font-semibold break-all text-highlighted">{{ card.title }}</span>
          <span class="grow" />
          <UTooltip
            v-if="card.stale"
            text="The game's documentation is older than the game. Type script_docs, then dump_data_types, in the game's console to write it again."
          >
            <UBadge label="Outdated: rerun script_docs" color="warning" size="sm" />
          </UTooltip>
        </div>
      </div>
      <div v-if="!short && (card.rows?.length || card.color)" class="px-3.5 py-2.5">
        <div class="grid grid-cols-[max-content_minmax(0,1fr)] items-baseline gap-x-2.5 gap-y-1 text-12">
          <template v-for="row in card.rows ?? []" :key="row.label">
            <span class="text-dimmed">{{ row.label }}</span>
            <span class="line-clamp-3 font-mono text-11 break-words text-toned" :title="row.text">{{ row.text }}</span>
          </template>
          <template v-if="card.color">
            <span class="text-dimmed">Color</span>
            <span class="flex items-center gap-2 font-mono text-11 text-toned">
              <span class="size-3 rounded-sm border border-default" :style="{ background: card.color }" />
              {{ card.color }}
            </span>
          </template>
        </div>
      </div>
      <div
        v-if="card.quote || card.blurb || card.description || (!short && card.comment)"
        class="flex flex-col gap-1.5 px-3.5 py-2.5"
      >
        <blockquote v-if="card.quote" class="border-l-2 border-accented ps-2.5 text-12 whitespace-pre-line text-toned">
          {{ card.quote }}
        </blockquote>
        <p v-if="card.blurb" class="text-12 whitespace-pre-line text-toned">{{ card.blurb }}</p>
        <p v-if="card.description" class="text-12 whitespace-pre-line text-toned">{{ card.description }}</p>
        <p v-if="!short && card.comment" class="font-mono text-11 whitespace-pre-line text-(--syn-comment) italic">
          {{ card.comment }}
        </p>
      </div>
      <div v-if="sites.length" class="flex flex-col gap-1.5 px-3.5 py-2.5">
        <div v-for="site in sites" :key="`${site.place.key}:${site.line}`" class="flex min-w-0 items-center gap-2">
          <SourceLink :place="site.place" :line="site.line" class="text-11">
            <template #leading>
              <OriginChip :origin="site.place.origin" dot />
              <span class="max-w-32 truncate font-sans text-dimmed">{{ workspace.originName(site.place.origin) }}</span>
            </template>
          </SourceLink>
          <UBadge v-if="site.holder" :label="site.holder" size="sm" class="font-mono" />
          <template v-if="!site.holder || !site.kept">
            <UBadge v-if="site.kept && (card.sites?.length ?? 0) > 1" label="Kept" color="success" size="sm" />
            <UBadge v-if="site.label" :label="site.label" size="sm" />
          </template>
        </div>
        <span v-if="(card.sites?.length ?? 0) > SITES_SHOWN" class="text-11 text-dimmed"
          >+{{ (card.sites?.length ?? 0) - SITES_SHOWN }} more</span
        >
      </div>
      <div v-if="card.history?.length" class="flex flex-col gap-1.5 px-3.5 py-2.5">
        <span class="text-11 font-medium text-dimmed">History</span>
        <div class="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-2.5 gap-y-1 text-12 text-toned">
          <template v-for="change in card.history" :key="change.label">
            <span class="font-mono text-11 text-dimmed">{{ change.label }}</span>
            <span>{{ change.text }}</span>
          </template>
        </div>
      </div>
      <p v-if="!short && card.inferred" class="px-3.5 py-1.5 text-end text-tiny text-dimmed">
        Learned from the game's own files
      </p>
      <div
        v-if="!short && $slots.footer"
        class="flex flex-wrap items-center gap-x-3 gap-y-1 bg-muted px-3.5 py-1.5 text-tiny whitespace-nowrap text-dimmed"
      >
        <slot name="footer" />
      </div>
    </template>
  </div>
</template>
