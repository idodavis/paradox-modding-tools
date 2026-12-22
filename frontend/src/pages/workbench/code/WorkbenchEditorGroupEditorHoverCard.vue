<script setup lang="ts">
import type { PopoverProps } from "@nuxt/ui";
import { computed } from "vue";

import { describeShortcut } from "@/app/commands";
import FindingSentence from "@/components/FindingSentence.vue";
import SeverityIcon from "@/components/SeverityIcon.vue";
import WorkbenchHoverCard from "@/pages/workbench/WorkbenchHoverCard.vue";
import type { Site } from "@internal/document";
import type { Label } from "@internal/schema";
import type { FileFinding } from "@services/editor";

import { SITE_ACTIONS } from "./useHoveredWord";
import type { HoveredWord } from "./useHoveredWord";

const {
  hoveredWord,
  findings,
  severities = [],
} = defineProps<{
  /** The word the hover card shows for, and undefined while it shows for none. */
  hoveredWord: HoveredWord | undefined;
  /** The findings that stand at the word. */
  findings: FileFinding[];
  /** The severities a finding has, each with what the game does at it as its sentence. */
  severities?: Label[];
}>();

const emit = defineEmits<{
  /** The pointer came over the hover card, or left it. */
  hold: [isOver: boolean];
  /** The hover card was closed, as by a click outside it. */
  dismiss: [];
  /** The user asked for a site to be shown. */
  open: [site: Site];
}>();

// The hover card stands above the word, flush against it, and the editor keeps the keyboard.
const POPOVER_CONTENT: PopoverProps["content"] = {
  side: "top",
  sideOffset: 0,
  align: "start",
  onOpenAutoFocus: (focusEvent) => focusEvent.preventDefault(),
  onCloseAutoFocus: (focusEvent) => focusEvent.preventDefault(),
};
const reference = computed(() => ({
  getBoundingClientRect: () => hoveredWord?.bounds ?? new DOMRect(),
}));

/** What a finding costs in the game and what to do about it, each where it is said. */
function describeFinding(finding: FileFinding) {
  const severity = severities.find((other) => other.key === finding.severity);

  return [
    { label: "In the game", sentence: severity?.sentence ?? "" },
    { label: "What to do", sentence: finding.advice },
  ].filter((said) => said.sentence !== "");
}

const CARD_ACTIONS = SITE_ACTIONS.filter((siteAction) => siteAction.cardWord !== "");
</script>

<template>
  <!-- The hover card shows and goes at once: the pointer's rest is its only wait. -->
  <UPopover
    :content="POPOVER_CONTENT"
    :open="hoveredWord !== undefined"
    :reference="reference"
    :ui="{ content: 'data-[state=closed]:animate-none data-[state=open]:animate-none' }"
    @update:open="$event || emit('dismiss')"
  >
    <template #content>
      <div
        class="flex max-h-(--reka-popover-content-available-height) w-max max-w-198 flex-col divide-y divide-default overflow-y-auto text-12"
        @pointerenter="emit('hold', true)"
        @pointerleave="emit('hold', false)"
      >
        <section v-if="findings.length > 0" class="flex flex-col gap-2 px-3.5 py-2.5">
          <div v-for="(finding, position) in findings" :key="position" class="flex flex-col gap-1">
            <p class="flex items-start gap-2">
              <SeverityIcon class="mt-0.5" :severity="finding.severity" />
              <FindingSentence
                class="min-w-0 text-highlighted"
                :sentence="finding.sentence ?? []"
              />
              <span class="shrink-0 text-dimmed">{{ finding.title }}</span>
              <span
                v-if="finding.sites?.[0]"
                class="ms-auto shrink-0 font-mono text-11 text-dimmed"
              >
                {{ finding.sites[0].range.startLineNumber }}:{{
                  finding.sites[0].range.startColumn
                }}
              </span>
            </p>
            <dl class="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-2.5 gap-y-1 ps-5.5">
              <template v-for="said in describeFinding(finding)" :key="said.label">
                <dt class="text-dimmed">{{ said.label }}</dt>
                <dd class="text-toned">{{ said.sentence }}</dd>
              </template>
            </dl>
          </div>
        </section>
        <WorkbenchHoverCard
          v-if="hoveredWord?.caret.hoverCard"
          :caret="hoveredWord.caret"
          @open="emit('open', $event)"
        />
        <footer
          class="flex flex-wrap items-center gap-x-3 gap-y-1 px-3.5 py-1.5 text-11 whitespace-nowrap text-dimmed"
        >
          <span
            v-for="siteAction in CARD_ACTIONS"
            :key="siteAction.action"
            class="flex items-center gap-1"
          >
            <UKbd :value="describeShortcut(siteAction.shortcut)" />
            {{ siteAction.cardWord }}
          </span>
          <span class="ms-auto">Right-click for more</span>
        </footer>
      </div>
    </template>
  </UPopover>
</template>
