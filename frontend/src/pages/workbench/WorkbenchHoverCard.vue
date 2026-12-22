<script setup lang="ts">
import { computed } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import FindingSentence from "@/components/FindingSentence.vue";
import SiteLink from "@/components/SiteLink.vue";
import { formatNumber } from "@/lib/format";
import { findCategoryColor } from "@/lib/syntax";
import { toFileAddress } from "@/queries/workspace";
import type { Record as WrittenRecord, Site } from "@internal/document";
import type { Caret } from "@internal/loadorder";
import { DumpsState } from "@internal/schema";

const { caret } = defineProps<{
  /** The word with its hover card, which this draws nothing without, and its definition. */
  caret: Caret;
}>();

const emit = defineEmits<{
  /** The user asked for a site to be shown. */
  open: [site: Site];
}>();

const { openWorkspace } = useOpenedWorkspace();
const hoverCard = computed(() => caret.hoverCard ?? undefined);
const definition = computed(() => caret.definition ?? undefined);

// The badge has the color the editor gives the word, on a faint wash of it.
const badgeStyle = computed(() => {
  const color = hoverCard.value && findCategoryColor(hoverCard.value.category);

  return color && { color, background: `color-mix(in oklab, ${color} 12%, transparent)` };
});

/** The source of what the game's dumps say, which is Go's schema.SourceDumps. */
const SOURCE_DUMPS = "dumps";

/** The source of what the game's own files alone show, which is Go's schema.SourceVanilla. */
const SOURCE_VANILLA = "vanilla";

// The dumps the hover card's words come from, where the game was updated after it wrote them.
const outdatedDumps = computed(() =>
  hoverCard.value?.source === SOURCE_DUMPS &&
  openWorkspace.value?.dumps.dumpsState === DumpsState.DumpsOlder
    ? openWorkspace.value.dumpsLabel
    : undefined,
);

const color = computed(() => {
  const written = hoverCard.value?.color;
  if (written == null) {
    return undefined;
  }

  const numbers = [written.r, written.g, written.b].map((share) => Math.round(share * 255));

  return { css: `rgb(${numbers.join(" ")} / ${written.a})`, words: numbers.join(" ") };
});

/** The database of the localization keys, which is Go's schema.ValueLocalization. */
const DATABASE_LOCALIZATION = "localization";

// A localization key's text is what it is, so it alone is quoted. Any other definition is said
// by its description.
const quote = computed(() =>
  definition.value?.database === DATABASE_LOCALIZATION ? definition.value.title : undefined,
);
const picture = computed(() => definition.value?.icon || hoverCard.value?.image);
// The head draws a picture 20 high and up to 160 wide, so Go fits it in a square of twice that
// width, which a wide picture fills across.
const PICTURE_SIDE = 320;
const hasTexts = computed(
  () =>
    Boolean(quote.value) ||
    Boolean(definition.value?.description) ||
    Boolean(hoverCard.value?.sentence) ||
    Boolean(hoverCard.value?.comment) ||
    Boolean(hoverCard.value?.unknownCause),
);

/** How many of a definition's copies a hover card links to. */
const COPIES_SHOWN = 4;
const copies = computed(() => definition.value?.copies ?? []);
const moreCopies = computed(() => Math.max(copies.value.length - COPIES_SHOWN, 0));

/** Returns a record as its line of a GUI file, without what its block holds. */
function writeRecord({ keyword, key, tag, value }: WrittenRecord) {
  const written = value ? [tag, value] : [tag, "{ }"];

  return [keyword, key, "=", ...written].filter(Boolean).join(" ");
}

// What a widget takes from its type and its templates, and what a line of it stands over.
const recordLists = computed(() =>
  [
    { label: "From its type and its templates", records: hoverCard.value?.taken ?? [] },
    { label: "Replaces", records: hoverCard.value?.replaced ?? [] },
  ].filter((list) => list.records.length > 0),
);
</script>

<template>
  <div v-if="hoverCard" class="flex flex-col divide-y divide-default text-12">
    <header class="flex flex-col gap-1 px-3.5 py-2">
      <div class="flex min-w-0 items-center gap-2">
        <img
          v-if="picture"
          alt=""
          class="h-5 w-auto max-w-40 shrink-0 object-contain"
          :src="toFileAddress(picture, PICTURE_SIDE)"
        />
        <UBadge
          v-if="hoverCard.label"
          color="neutral"
          :label="hoverCard.label"
          size="sm"
          :style="badgeStyle"
          variant="subtle"
        />
        <code class="min-w-0 font-mono text-13 font-semibold break-all text-highlighted">
          {{ caret.word }}
        </code>
      </div>
      <p v-if="outdatedDumps" class="text-warning" :title="outdatedDumps.sentence">
        {{ outdatedDumps.label }}
      </p>
    </header>
    <dl
      v-if="hoverCard.facts?.length || color"
      class="grid grid-cols-[max-content_minmax(0,1fr)] items-baseline gap-x-2.5 gap-y-1 px-3.5 py-2.5"
    >
      <template v-for="fact in hoverCard.facts ?? []" :key="fact.label">
        <dt class="text-dimmed">{{ fact.label }}</dt>
        <dd
          class="line-clamp-3 font-mono text-11 wrap-break-word text-toned"
          :title="fact.sentence"
        >
          {{ fact.sentence }}
        </dd>
      </template>
      <template v-if="color">
        <dt class="text-dimmed">Color</dt>
        <dd class="flex items-center gap-2 font-mono text-11 text-toned">
          <span
            class="size-3 rounded-xs border border-default"
            :style="{ background: color.css }"
          />
          {{ color.words }}
        </dd>
      </template>
    </dl>
    <section
      v-if="hasTexts"
      class="flex flex-col gap-1.5 px-3.5 py-2.5 whitespace-pre-line text-toned"
    >
      <blockquote v-if="quote" class="border-s-2 border-accented ps-2.5">
        {{ quote }}
      </blockquote>
      <p v-if="hoverCard.sentence">{{ hoverCard.sentence }}</p>
      <p v-if="definition?.description">{{ definition.description }}</p>
      <p v-if="hoverCard.unknownCause" class="text-dimmed">{{ hoverCard.unknownCause }}</p>
      <p v-if="hoverCard.comment" class="font-mono text-11 text-(--syn-comment) italic">
        {{ hoverCard.comment }}
      </p>
    </section>
    <section v-if="copies.length > 0" class="flex flex-col gap-1.5 px-3.5 py-2.5">
      <template v-for="(copy, position) in copies.slice(0, COPIES_SHOWN)" :key="position">
        <div class="flex min-w-0 items-center gap-2">
          <SiteLink :site="copy.site" @open="emit('open', copy.site)" />
          <UBadge
            v-if="position === 0 && definition?.winnerReason?.length"
            color="success"
            label="Kept"
            size="sm"
            variant="subtle"
          />
        </div>
        <!-- The reason is whole sentences, so it has a line of its own under the copy. -->
        <FindingSentence
          v-if="position === 0 && definition?.winnerReason?.length"
          class="ps-5 text-dimmed"
          :sentence="definition.winnerReason"
        />
      </template>
      <span v-if="moreCopies > 0" class="text-11 text-dimmed">
        +{{ formatNumber(moreCopies) }} more
      </span>
    </section>
    <section
      v-for="list in recordLists"
      :key="list.label"
      class="flex flex-col gap-1 px-3.5 py-2.5"
    >
      <h3 class="text-11 font-medium text-dimmed">{{ list.label }}</h3>
      <code
        v-for="(written, position) in list.records"
        :key="position"
        class="font-mono text-11 text-toned"
      >
        {{ writeRecord(written) }}
      </code>
    </section>
    <p
      v-if="hoverCard.source === SOURCE_VANILLA"
      class="px-3.5 py-1.5 text-end text-11 text-dimmed"
    >
      Learned from the game's own files
    </p>
  </div>
</template>
