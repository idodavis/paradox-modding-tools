<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import { fileUrl, PICTURE_SIDES } from "@/lib/file";
import { SYNTAX } from "@/lib/syntax";
import { checksQuery } from "@/queries/health";
import { useSettingsStore } from "@/stores/settings";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Diagnostic } from "@internal/engine/jomini/models";
import type { HoverCard } from "@services/editor/models";

import DiagnosticRow from "./DiagnosticRow.vue";
import OriginChip from "./OriginChip.vue";
import SourceLink from "./SourceLink.vue";
import { useSeverities } from "./useSeverities";

const { hoverCard, diagnostics = [] } = defineProps<{
  hoverCard: HoverCard | null;
  diagnostics?: Diagnostic[];
}>();
defineSlots<{
  /** The host's hints at the foot, such as the editor's keys. */
  footer?: () => unknown;
}>();

const SITES_SHOWN = 4;
/** Draws a picture the game tints as a shape in the text's color. */
const MASK = { maskSize: "contain", maskRepeat: "no-repeat", maskPosition: "center" };

const settings = useSettingsStore();
const workspace = useWorkspaceStore();
const { data: checks } = useQuery(checksQuery);
const { findSeverity } = useSeverities();
const isShort = computed(() => settings.isHidden("hover.details"));
const sites = computed(() => (hoverCard?.sites ?? []).slice(0, SITES_SHOWN));
// The kind takes the color the editor gives the word, on a faint wash of it.
const tint = computed(() => {
  const syntax = SYNTAX[hoverCard?.category ?? ""];
  if (!syntax) return undefined;
  const color = `var(--syn-${syntax})`;

  return {
    color,
    fontWeight: `var(--syn-${syntax}-weight, inherit)`,
    backgroundColor: `color-mix(in oklab, ${color} 12%, transparent)`,
    "--tw-ring-color": `color-mix(in oklab, ${color} 30%, transparent)`,
  };
});

/** Returns what a diagnostic does in the game and what to do about it. */
function describeDiagnostic({ code, severity }: Diagnostic): { label: string; text?: string }[] {
  return [
    { label: "In the game", text: findSeverity(severity)?.sentence },
    { label: "What to do", text: checks.value?.find((check) => check.code === code)?.advice },
  ].filter(({ text }) => text);
}
</script>

<template>
  <div class="flex flex-col divide-y divide-default overflow-hidden">
    <div
      v-if="diagnostics.length"
      class="flex flex-col py-1"
      :class="hoverCard && 'border-b border-accented'"
    >
      <div v-for="(diagnostic, position) in diagnostics" :key="position" class="flex flex-col">
        <DiagnosticRow
          dense
          plain
          :severity="diagnostic.severity"
          :sentence="diagnostic.sentence"
          :detail="diagnostic.label"
        >
          <template #trailing>
            <span class="shrink-0 font-mono text-11 text-dimmed">
              {{ diagnostic.range.startLineNumber }}:{{ diagnostic.range.startColumn }}
            </span>
          </template>
        </DiagnosticRow>
        <div
          class="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-2.5 gap-y-1 px-3 pt-1 pb-1.5 text-12"
        >
          <template v-for="{ label, text } in describeDiagnostic(diagnostic)" :key="label">
            <span class="text-dimmed">{{ label }}</span>
            <span class="text-toned">{{ text }}</span>
          </template>
        </div>
      </div>
    </div>
    <template v-if="hoverCard">
      <div class="flex flex-col gap-1 px-3.5 py-2.5">
        <div class="flex min-w-0 items-center gap-2">
          <span
            v-if="hoverCard.picture && hoverCard.silhouette"
            class="block size-6 shrink-0 bg-(--fg-1)"
            :style="{
              ...MASK,
              maskImage: `url('${fileUrl(hoverCard.picture, PICTURE_SIDES.icon)}')`,
            }"
          />
          <img
            v-else-if="hoverCard.picture"
            :src="fileUrl(hoverCard.picture, PICTURE_SIDES.icon)"
            alt=""
            class="size-6 shrink-0 object-contain"
          />
          <UBadge
            :label="hoverCard.kind"
            color="neutral"
            variant="subtle"
            size="sm"
            :style="tint"
          />
          <span class="min-w-0 font-mono text-13 font-semibold break-all text-highlighted">{{
            hoverCard.title
          }}</span>
          <span class="grow" />
          <UTooltip
            v-if="hoverCard.stale"
            text="The game's documentation is older than the game. Type script_docs, then dump_data_types, in the game's console to write it again."
          >
            <UBadge label="Outdated: rerun script_docs" color="warning" size="sm" />
          </UTooltip>
        </div>
      </div>
      <div v-if="!isShort && (hoverCard.rows?.length || hoverCard.color)" class="px-3.5 py-2.5">
        <div
          class="grid grid-cols-[max-content_minmax(0,1fr)] items-baseline gap-x-2.5 gap-y-1 text-12"
        >
          <template v-for="row in hoverCard.rows ?? []" :key="row.label">
            <span class="text-dimmed">{{ row.label }}</span>
            <span class="line-clamp-3 font-mono text-11 break-words text-toned" :title="row.text">{{
              row.text
            }}</span>
          </template>
          <template v-if="hoverCard.color">
            <span class="text-dimmed">Color</span>
            <span class="flex items-center gap-2 font-mono text-11 text-toned">
              <span
                class="size-3 rounded-sm border border-default"
                :style="{ background: hoverCard.color }"
              />
              {{ hoverCard.color }}
            </span>
          </template>
        </div>
      </div>
      <div
        v-if="hoverCard.quote || hoverCard.description || (!isShort && hoverCard.comment)"
        class="flex flex-col gap-1.5 px-3.5 py-2.5"
      >
        <blockquote
          v-if="hoverCard.quote"
          class="border-l-2 border-accented ps-2.5 text-12 whitespace-pre-line text-toned"
        >
          {{ hoverCard.quote }}
        </blockquote>
        <p v-if="hoverCard.description" class="text-12 whitespace-pre-line text-toned">
          {{ hoverCard.description }}
        </p>
        <p
          v-if="!isShort && hoverCard.comment"
          class="font-mono text-11 whitespace-pre-line text-(--syn-comment) italic"
        >
          {{ hoverCard.comment }}
        </p>
      </div>
      <div v-if="sites.length" class="flex flex-col gap-1.5 px-3.5 py-2.5">
        <div
          v-for="site in sites"
          :key="`${site.place.foldedPath}:${site.line}`"
          class="flex min-w-0 items-center gap-2"
        >
          <SourceLink :place="site.place" :line="site.line" class="text-11">
            <template #leading>
              <OriginChip :origin="site.place.origin" dot />
              <span class="max-w-32 truncate font-sans text-dimmed">{{
                workspace.originName(site.place.origin)
              }}</span>
            </template>
          </SourceLink>
          <UBadge v-if="site.holder" :label="site.holder" size="sm" class="font-mono" />
          <template v-if="!site.holder || !site.kept">
            <UBadge
              v-if="site.kept && (hoverCard.sites?.length ?? 0) > 1"
              label="Kept"
              color="success"
              size="sm"
            />
            <UBadge v-if="site.label" :label="site.label" size="sm" />
          </template>
        </div>
        <span v-if="(hoverCard.sites?.length ?? 0) > SITES_SHOWN" class="text-11 text-dimmed">
          +{{ (hoverCard.sites?.length ?? 0) - SITES_SHOWN }} more
        </span>
      </div>
      <div v-if="hoverCard.history?.length" class="flex flex-col gap-1.5 px-3.5 py-2.5">
        <span class="text-11 font-medium text-dimmed">History</span>
        <div
          class="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-2.5 gap-y-1 text-12 text-toned"
        >
          <template v-for="change in hoverCard.history" :key="change.label">
            <span class="font-mono text-11 text-dimmed">{{ change.label }}</span>
            <span>{{ change.text }}</span>
          </template>
        </div>
      </div>
      <p v-if="!isShort && hoverCard.inferred" class="px-3.5 py-1.5 text-end text-tiny text-dimmed">
        Learned from the game's own files
      </p>
      <div
        v-if="!isShort && $slots.footer"
        class="flex flex-wrap items-center gap-x-3 gap-y-1 bg-muted px-3.5 py-1.5 text-tiny whitespace-nowrap text-dimmed"
      >
        <slot name="footer" />
      </div>
    </template>
  </div>
</template>
