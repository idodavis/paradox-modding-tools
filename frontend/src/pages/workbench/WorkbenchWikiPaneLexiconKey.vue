<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import FindingSentence from "@/components/FindingSentence.vue";
import SiteLink from "@/components/SiteLink.vue";
import { formatError, formatNumber } from "@/lib/format";
import { ORIGIN_VANILLA } from "@/lib/origin";
import { referencesQuery } from "@/queries/editor";
import { lexiconCardQuery, lexiconChangesQuery } from "@/queries/wiki";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import type { LexiconKey } from "@services/wiki";

import WorkbenchHoverCard from "./WorkbenchHoverCard.vue";

const { lexiconKey } = defineProps<{
  lexiconKey: LexiconKey;
}>();

const emit = defineEmits<{
  /** The user asked for a site to be shown. */
  open: [site: Site];
}>();

const workbenchStore = useWorkbenchStore();
const asked = computed(() => ({
  database: lexiconKey.database,
  definitionKey: lexiconKey.key,
  askedFrom: "",
}));
const { state: caretState } = useQuery(() => lexiconCardQuery(lexiconKey));
const { data: changes } = useQuery(() => lexiconChangesQuery(lexiconKey));
const { data: references } = useQuery(() => referencesQuery(asked.value));
const modReferences = computed(() =>
  (references.value ?? []).filter((reference) => reference.origin !== ORIGIN_VANILLA),
);

/** How many of the mods' references are linked to. */
const REFERENCES_SHOWN = 5;
</script>

<template>
  <div class="flex flex-col divide-y divide-default rounded-md bg-elevated text-12">
    <p v-if="caretState.status === 'pending'" class="px-3.5 py-2.5 text-dimmed">
      Reading the game's dumps…
    </p>
    <p v-else-if="caretState.status === 'error'" class="px-3.5 py-2.5 text-error">
      {{ formatError(caretState.error) }}
    </p>
    <WorkbenchHoverCard v-else :caret="caretState.data" @open="emit('open', $event)" />
    <section v-if="changes?.length" class="flex flex-col gap-1 px-3.5 py-2.5">
      <h3 class="text-11 font-medium text-dimmed">History</h3>
      <p v-for="change in changes" :key="change.version" class="flex items-baseline gap-2.5">
        <span class="shrink-0 font-mono text-11 text-dimmed">{{ change.version }}</span>
        <FindingSentence class="text-toned" :sentence="change.sentence ?? []" />
      </p>
    </section>
    <section v-if="modReferences.length > 0" class="flex flex-col gap-1.5 px-3.5 py-2.5">
      <h3 class="text-11 font-medium text-dimmed">References in the mods</h3>
      <SiteLink
        v-for="reference in modReferences.slice(0, REFERENCES_SHOWN)"
        :key="`${reference.site.path}:${reference.position}`"
        :site="reference.site"
        @open="emit('open', reference.site)"
      />
      <UButton
        v-if="modReferences.length > REFERENCES_SHOWN"
        class="self-start"
        :label="`+${formatNumber(modReferences.length - REFERENCES_SHOWN)} more: find all references`"
        size="xs"
        variant="link"
        @click="workbenchStore.findReferences(asked)"
      />
    </section>
  </div>
</template>
