<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { refDebounced } from "@vueuse/core";
import { computed, shallowRef } from "vue";

import { describeCount, matchQuery, toSentence } from "@/lib/format";
import { outlineQuery } from "@/queries/editor";
import { useSettingsStore } from "@/stores/settings";
import type { DocumentSymbol } from "@services/editor/models";

const { path } = defineProps<{ path: string }>();
const emit = defineEmits<{ pick: [symbol: DocumentSymbol] }>();

/** The heading over the definitions of one database. */
interface Heading {
  heading: string;
  count: number;
}

const settings = useSettingsStore();
const { data: outline } = useQuery(() => outlineQuery(path));
const symbols = computed(() => flatten(outline.value ?? []));
const search = shallowRef("");
const query = refDebounced(search, 150);
const rows = computed(() => {
  const matches = symbols.value.filter(({ name, title }) => matchQuery(query.value, name, title));
  const groups = [...Map.groupBy(matches, ({ database }) => database).values()];

  return groups.flatMap((group): (Heading | DocumentSymbol)[] => [
    { heading: group[0].kind, count: group.length },
    ...group,
  ]);
});

/** Lists symbols together with the symbols nested in them of the same database, in file order. */
function flatten(nested: DocumentSymbol[]): DocumentSymbol[] {
  return nested.flatMap((symbol) => [
    symbol,
    ...flatten((symbol.children ?? []).filter((child) => child.database === symbol.database)),
  ]);
}
</script>

<template>
  <div class="flex max-h-100 w-96 flex-col p-1.5">
    <UInput
      v-model="search"
      icon="i-lucide-search"
      size="sm"
      placeholder="Find a definition"
      autofocus
      class="mb-1 shrink-0"
    />
    <UScrollArea
      v-if="rows.length"
      v-slot="{ item }"
      :items="rows"
      :virtualize="{ estimateSize: settings.toPixels(1.75), overscan: 8 }"
      class="min-h-0"
      :style="{ height: `${rows.length * 1.75}rem` }"
    >
      <div
        v-if="'heading' in item"
        class="flex h-7 items-center gap-2 px-2 text-11 font-semibold text-dimmed"
      >
        <span class="truncate">{{ toSentence(item.heading) }}</span>
        <span class="ms-auto font-normal tabular-nums">{{ describeCount(item.count) }}</span>
      </div>
      <button
        v-else
        type="button"
        class="flex h-7 w-full min-w-0 items-center gap-2 rounded-sm px-2 text-start text-12 hover:bg-accented focus-visible:bg-accented"
        :title="item.name"
        @click="emit('pick', item)"
      >
        <span class="truncate text-highlighted">{{ item.title || item.name }}</span>
        <span v-if="item.title" class="min-w-0 shrink-2 truncate text-dimmed">{{ item.name }}</span>
        <span class="ms-auto shrink-0 text-11 text-dimmed tabular-nums">{{
          item.range.startLineNumber
        }}</span>
      </button>
    </UScrollArea>
    <p v-else class="px-2 py-1.5 text-12 text-dimmed">
      {{ search ? "Nothing matches." : "No definitions in this file." }}
    </p>
  </div>
</template>
