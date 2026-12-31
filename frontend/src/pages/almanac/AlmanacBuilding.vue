<script setup lang="ts">
import { createReusableTemplate } from "@vueuse/core";
import { computed } from "vue";

import OriginChip from "@/components/OriginChip.vue";
import { toRoman } from "@/lib/format";
import {
  Tone,
  type BuildingTable,
  type GoodAmount,
  type MethodTotal,
  type Node,
} from "@services/almanac/models";

import { describeGate } from "./ConditionPhrase.vue";
import ConditionPill from "./ConditionPill.vue";
import NodePicture, { labelOf } from "./NodePicture.vue";
import PaintingBand from "./PaintingBand.vue";

const {
  node,
  table,
  selected = "",
} = defineProps<{
  node: Node;
  table: BuildingTable;
  /** The id of the canvas's selection, which marks its level's column. */
  selected?: string;
}>();
const emit = defineEmits<{
  /** A production method was clicked, to run in its group. */
  pick: [id: string];
  /** A level's column was clicked. */
  select: [id: string];
}>();

const TONES: Record<string, string> = {
  [Tone.ToneGain]: "text-(--green-text)",
  [Tone.ToneLoss]: "text-(--red-text)",
};
const CELL = "h-7 border-t border-(--line-1) px-3";
const BAND =
  "flex items-center gap-2 border-t border-(--line-1) bg-(--bg-1) px-3 pt-1.75 pb-1.25 text-11 text-(--fg-3)";
/** A method's row: its name, what it consumes and produces, and whom it employs where it has a fourth cell. */
const METHOD =
  "grid grid-flow-col grid-cols-[13rem_minmax(0,1.1fr)_minmax(0,0.7fr)] auto-cols-[minmax(0,1.2fr)] items-center gap-3 px-3";

const [DefineAmounts, Amounts] = createReusableTemplate<{
  amounts: (GoodAmount | MethodTotal)[] | null;
  produced?: boolean;
}>();

const levels = computed(() => table.levels ?? []);
const groups = computed(() => table.groups ?? []);
/** A building of one level has no levels row, and one that runs production methods says its costs in its head. */
const hasLevels = computed(() => levels.value.length > 1);

/** describeUnlock returns the line under a method's name: whatever unlocks it, or that it needs nothing. */
function describeUnlock(unlocks: Node[] | null): string {
  return unlocks?.length ? unlocks.map(labelOf).join(", ") : "from the start";
}
</script>

<template>
  <DefineAmounts v-slot="{ amounts, produced }">
    <span class="flex flex-wrap gap-x-2.5 gap-y-1">
      <span
        v-for="amount in amounts ?? []"
        :key="amount.good.id"
        :title="labelOf(amount.good)"
        class="inline-flex items-center gap-1 tabular-nums"
        :class="
          amount.text.startsWith('-')
            ? 'text-(--red-text)'
            : produced
              ? 'font-semibold text-(--blue-text)'
              : 'text-(--fg-2)'
        "
      >
        <NodePicture :node="amount.good" class="size-4.5" />{{ amount.text }}
        <small
          v-if="'unscaled' in amount && amount.unscaled"
          class="text-tiny font-normal text-(--fg-3)"
        >
          for the building
        </small>
        <s v-if="'before' in amount && amount.before" class="text-11 font-normal text-(--fg-3)">{{
          amount.before
        }}</s>
        <small v-if="'new' in amount && amount.new" class="text-tiny font-normal text-(--fg-3)"
          >new</small
        >
      </span>
    </span>
  </DefineAmounts>

  <PaintingBand
    :painting="node.painting"
    class="flex min-h-18 items-center gap-3.5 border-b border-(--line-1) bg-[color-mix(in_srgb,var(--link)_7%,var(--bg-2))] py-2.5 ps-4 pe-7"
  >
    <NodePicture :node="node" class="size-12" />
    <span class="max-w-100 min-w-0 flex-1">
      <b class="line-clamp-2 text-16 leading-6 font-semibold text-(--fg-1)">{{ labelOf(node) }}</b>
      <small class="line-clamp-2 text-12 text-(--fg-3)">{{ node.summary }}</small>
    </span>
    <span v-if="!hasLevels" class="flex shrink-0 gap-4.5 text-end">
      <span v-for="fact in node.facts ?? []" :key="fact.label" class="text-11 text-(--fg-3)">
        <b class="block text-13 leading-4.5 text-(--fg-1)">{{ fact.text }}</b>{{ fact.label }}
      </span>
    </span>
    <OriginChip :origin="node.origin" dot class="absolute end-2 top-2" />
  </PaintingBand>

  <table v-if="table.bands?.length" class="w-full border-collapse text-12 leading-4 tabular-nums">
    <thead v-if="hasLevels">
      <tr>
        <th class="h-9.5 px-3 text-start font-semibold text-(--fg-2)">Level</th>
        <th
          v-for="{ building, number, unlock } in levels"
          :key="building.id"
          class="h-9.5 cursor-pointer px-3 py-1.5 text-end align-middle font-semibold even:bg-(--fg-1)/3.5 hover:text-(--fg-1)"
          :class="
            building.id === selected
              ? 'text-primary shadow-[inset_0_-2px_0_var(--accent)]'
              : 'text-(--fg-2)'
          "
          :title="`Select ${labelOf(building)}`"
          @click.stop="emit('select', building.id)"
        >
          {{ toRoman(number) }}
          <small
            v-if="!labelOf(building).startsWith(labelOf(node))"
            class="ms-auto block max-w-26 truncate text-tiny leading-3.25 font-normal text-(--fg-3)"
            :title="labelOf(building)"
          >
            {{ labelOf(building) }}
          </small>
          <small
            v-if="unlock"
            class="ms-auto block max-w-26 truncate text-tiny leading-3.25 font-normal text-(--fg-3)"
            :title="`Unlocked by ${labelOf(unlock)}`"
          >
            {{ labelOf(unlock) }}
          </small>
        </th>
      </tr>
    </thead>
    <tbody>
      <template v-for="band in table.bands" :key="band.heading">
        <tr>
          <td
            :colspan="levels.length + 1"
            class="h-6 border-t border-(--line-1) bg-(--bg-1) px-3 text-11 text-(--fg-3)"
          >
            {{ band.heading }}
          </td>
        </tr>
        <tr
          v-for="(row, position) in band.rows"
          :key="`${row.subject?.id}|${row.label}|${position}`"
        >
          <td
            :class="[CELL, row.conditions?.length && 'py-1']"
            class="max-w-60 text-start font-medium text-(--fg-1)"
          >
            <span class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
              <span class="min-w-0" :class="!row.conditions?.length && 'truncate'">
                <template v-if="row.subject">
                  <NodePicture
                    :node="row.subject"
                    class="me-1.75 inline-block size-4.5 align-[-0.25rem]"
                  />{{ labelOf(row.subject) }}
                  <small v-if="row.label" class="ms-1 text-11 font-normal text-(--fg-3)">{{
                    row.label
                  }}</small>
                </template>
                <template v-else>{{ row.label }}</template>
              </span>
              <ConditionPill
                v-if="row.conditions?.length"
                :word="describeGate(row.conditions)"
                :negated="row.conditions[0]?.negated"
                :conditions="row.conditions"
              />
            </span>
          </td>
          <td
            v-if="row.cells?.length === 1"
            :colspan="levels.length"
            :class="[CELL, TONES[row.tone ?? '']]"
            class="text-center whitespace-nowrap"
          >
            {{ row.cells[0] }}
          </td>
          <template v-else>
            <td
              v-for="(cell, cellPosition) in row.cells"
              :key="cellPosition"
              :class="[CELL, TONES[row.tone ?? '']]"
              class="text-end whitespace-nowrap even:bg-(--fg-1)/3.5"
            >
              {{ cell }}
            </td>
          </template>
        </tr>
      </template>
    </tbody>
  </table>

  <template v-if="groups.length">
    <div :class="METHOD" class="min-h-7 bg-(--bg-3) py-1 text-11 font-semibold text-(--fg-2)">
      <span>
        Production method
        <small
          v-if="!groups[0]?.group.id && (groups[0]?.methods?.length ?? 0) > 1"
          class="block text-tiny leading-3.25 font-normal text-(--fg-3)"
        >
          one runs at a time
        </small>
      </span>
      <span>Consumes</span><span>Produces</span><span v-if="table.employing">Employs</span>
    </div>
    <template v-for="group in groups" :key="group.group.id">
      <div v-if="group.group.id" :class="BAND">
        <NodePicture :node="group.group" class="size-4" />
        <b class="font-semibold text-(--fg-2)">{{ labelOf(group.group) }}</b>
        <template v-if="(group.methods?.length ?? 0) > 1">one runs at a time</template>
      </div>
      <button
        v-for="method in group.methods"
        :key="method.method.id"
        type="button"
        :class="[
          METHOD,
          method.method.id === group.picked && 'bg-(--bg-4) shadow-[inset_3px_0_0_var(--fg-2)]',
          method.late && 'opacity-45',
        ]"
        class="min-h-9 w-full cursor-pointer border-t border-(--line-1) py-1 text-start text-12 hover:bg-(--bg-3)"
        :aria-pressed="method.method.id === group.picked"
        :title="method.late ? 'Unlocked after the era you chose' : 'Run this method'"
        @click.stop="emit('pick', method.method.id)"
      >
        <span class="flex min-w-0 items-center gap-2">
          <NodePicture :node="method.method" class="size-6" />
          <span class="min-w-0">
            <b class="block truncate font-medium text-(--fg-1)" :title="labelOf(method.method)">{{
              labelOf(method.method)
            }}</b>
            <small class="block truncate text-tiny leading-3.25 text-(--fg-3)">{{
              describeUnlock(method.unlocks)
            }}</small>
          </span>
        </span>
        <Amounts :amounts="method.consumes" />
        <Amounts :amounts="method.produces" produced />
        <Amounts v-if="table.employing" :amounts="method.employs" />
      </button>
    </template>
    <div
      v-if="table.totals"
      :class="METHOD"
      class="min-h-9 border-t-2 border-(--line-2) py-1.5 text-12"
    >
      <span class="min-w-0">
        <b class="block font-semibold text-(--fg-1)">With these methods</b>
        <small class="block text-tiny leading-3.25 text-(--fg-3)">{{
          table.totals.employed
        }}</small>
      </span>
      <Amounts :amounts="table.totals.consumes" />
      <Amounts :amounts="table.totals.produces" produced />
      <Amounts v-if="table.employing" :amounts="table.totals.employs" />
    </div>
  </template>
</template>
