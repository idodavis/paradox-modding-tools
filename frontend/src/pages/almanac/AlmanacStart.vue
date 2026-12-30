<script lang="ts">
import type { Node } from "@services/almanac/models";

/** A Recent is a subject opened before, with what the start page shows of it. */
export type Recent = Pick<
  Node,
  "id" | "key" | "title" | "what" | "kind" | "display" | "picture" | "silhouette"
>;
</script>

<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import OriginChip from "@/components/OriginChip.vue";
import { describeCount, list, toSentence } from "@/lib/format";
import { browserQuery, browserTabsQuery, ownSubjectsQuery } from "@/queries/almanac";
import { useWorkspaceStore, VANILLA } from "@/stores/workspace";
import type { BrowserSection } from "@services/almanac/models";

import NodePicture, { labelOf } from "./NodePicture.vue";
import PaintingBand from "./PaintingBand.vue";

defineProps<{ recent: Recent[] }>();
const emit = defineEmits<{ select: [id: string] }>();

/** The members a shelf's card shows as picture buttons. */
const CARD_ICONS = 4;
const ROW_CLASS =
  "flex h-7.5 w-full items-center gap-2.5 rounded-md px-2 text-start text-12 hover:bg-elevated";

const workspace = useWorkspaceStore();
const { data: browserTabs } = useQuery(() => ({
  ...browserTabsQuery,
  enabled: workspace.isOpen(),
}));
const { data: own } = useQuery(() => ({ ...ownSubjectsQuery, enabled: workspace.isOpen() }));
const goods = useBrowserTab("good");
const buildings = useBrowserTab("building");
const technologies = useBrowserTab("technology");
/** The browser's tabs in the game's words, as trade goods, buildings, innovations or events. */
const tabs = computed(() =>
  list(
    (browserTabs.value ?? []).map(({ label }) => label.toLowerCase()),
    "disjunction",
  ),
);
/** A shelf for the buildings and one for the technologies, each a card for every widest group. */
const shelves = computed(() =>
  [buildings, technologies].flatMap(({ tab, sections, count }) =>
    tab.value && sections.value?.length
      ? { label: tab.value.label, sections: sections.value, count: count.value }
      : [],
  ),
);

/** useBrowserTab returns the tab of a kind, its sections, every one open, and how many subjects it lists. */
function useBrowserTab(kind: string) {
  const tab = computed(() => browserTabs.value?.find(({ kinds }) => kinds?.includes(kind)));
  const kinds = computed(() => tab.value?.kinds ?? []);
  const { data: groups } = useQuery(() => ({
    ...browserQuery({ kinds: kinds.value, search: "", subject: "", open: [] }),
    enabled: workspace.isOpen() && !!tab.value,
  }));
  const { data: sections } = useQuery(() => ({
    ...browserQuery({
      kinds: kinds.value,
      search: "",
      subject: "",
      open: listKeys(groups.value ?? []),
    }),
    enabled: workspace.isOpen() && !!groups.value,
  }));
  const count = computed(() =>
    (groups.value ?? []).reduce((total, section) => total + section.group.count, 0),
  );

  return { tab, sections, count };
}

/** listKeys returns the keys of a tab's sections and of those inside them. */
function listKeys(sections: BrowserSection[]): string[] {
  return sections.flatMap((section) => [section.key, ...listKeys(section.sections ?? [])]);
}

/** listSubjects returns every subject of a section, those of the sections inside it first. */
function listSubjects(section: BrowserSection): Node[] {
  return [...(section.sections ?? []).flatMap(listSubjects), ...(section.subjects ?? [])];
}
</script>

<template>
  <div class="@container h-full min-h-0 overflow-auto bg-(--bg-0)">
    <div class="flex flex-col gap-6 px-8 py-6">
      <header class="flex items-end gap-4">
        <div class="flex flex-col">
          <h1 class="text-20 font-semibold text-highlighted">
            {{ workspace.active()?.game?.name }}
          </h1>
          <p class="text-13 text-muted">
            Start from the {{ tabs }} on the left, or from one of these.
          </p>
        </div>
        <span class="ms-auto flex items-center gap-1.5 text-12 text-dimmed">
          In the editor <UKbd value="Ctrl" /> <UKbd value="Shift" /> <UKbd value="G" /> opens the
          definition under the cursor here
        </span>
      </header>
      <div class="grid items-start gap-8 @4xl:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]">
        <section v-if="goods.tab.value && goods.sections.value?.length" class="flex flex-col gap-3">
          <h2 class="flex items-baseline gap-2.5 text-16 font-semibold text-highlighted">
            {{ toSentence(goods.tab.value.label) }}
            <small class="text-12 font-normal text-dimmed">{{
              describeCount(goods.count.value)
            }}</small>
          </h2>
          <div
            v-for="section in goods.sections.value"
            :key="section.group.id"
            class="flex flex-col gap-1.5"
          >
            <div class="flex h-6 items-center gap-2 text-12 font-semibold text-toned">
              {{ labelOf(section.group) }}
              <span class="font-normal text-dimmed">{{ describeCount(section.group.count) }}</span>
              <span class="h-px grow bg-(--line-1)" />
            </div>
            <div class="grid grid-cols-[repeat(auto-fill,minmax(5.75rem,1fr))] gap-1">
              <button
                v-for="good in listSubjects(section)"
                :key="good.id"
                type="button"
                :title="labelOf(good)"
                class="relative flex h-23.5 flex-col items-center gap-1.5 overflow-hidden rounded-lg bg-muted px-1 pt-1.5 text-center text-12 leading-3.5 text-highlighted hover:bg-elevated"
                @click="emit('select', good.id)"
              >
                <NodePicture :node="good" class="size-12" />
                <span class="line-clamp-2 wrap-anywhere">{{ labelOf(good) }}</span>
                <OriginChip
                  v-if="good.origin !== VANILLA"
                  :origin="good.origin"
                  dot
                  class="absolute end-1.5 top-1.5"
                />
              </button>
            </div>
          </div>
        </section>
        <div class="flex min-w-0 flex-col gap-6">
          <section v-for="shelf in shelves" :key="shelf.label" class="flex flex-col gap-3">
            <h2 class="flex items-baseline gap-2.5 text-16 font-semibold text-highlighted">
              {{ toSentence(shelf.label) }}
              <small class="text-12 font-normal text-dimmed">{{
                describeCount(shelf.count)
              }}</small>
            </h2>
            <div class="grid grid-cols-[repeat(auto-fill,minmax(14rem,1fr))] gap-2">
              <PaintingBand
                v-for="section in shelf.sections"
                :key="section.group.id"
                :painting="section.group.painting"
                class="flex h-22.5 flex-col justify-between rounded-xl border border-accented bg-muted p-3"
              >
                <span class="flex items-baseline gap-2">
                  <b
                    class="truncate text-14 font-semibold text-highlighted"
                    :title="labelOf(section.group)"
                    >{{ labelOf(section.group) }}</b
                  >
                  <span class="ms-auto text-12 text-muted tabular-nums">{{
                    describeCount(section.group.count)
                  }}</span>
                </span>
                <span class="flex items-center gap-1">
                  <button
                    v-for="subject in listSubjects(section).slice(0, CARD_ICONS)"
                    :key="subject.id"
                    type="button"
                    :title="labelOf(subject)"
                    :aria-label="labelOf(subject)"
                    class="relative flex size-7 items-center justify-center rounded-md border border-default bg-default/70 hover:bg-elevated"
                    @click="emit('select', subject.id)"
                  >
                    <NodePicture :node="subject" class="size-5.5" />
                    <OriginChip
                      v-if="subject.origin !== VANILLA"
                      :origin="subject.origin"
                      dot
                      class="absolute -end-0.5 -top-0.5"
                    />
                  </button>
                  <span
                    v-if="section.group.count > CARD_ICONS"
                    class="ms-1 text-12 text-muted tabular-nums"
                  >
                    +{{ describeCount(section.group.count - CARD_ICONS) }}
                  </span>
                </span>
              </PaintingBand>
            </div>
          </section>
          <div v-if="own?.length || recent.length" class="grid items-start gap-6 @2xl:grid-cols-2">
            <section v-if="own?.length" class="flex min-w-0 flex-col gap-1">
              <h2 class="px-2 pb-1.5 text-16 font-semibold text-highlighted">From your mods</h2>
              <div class="flex max-h-72 flex-col gap-1 overflow-y-auto">
                <button
                  v-for="row in own"
                  :key="row.id"
                  type="button"
                  :class="ROW_CLASS"
                  @click="emit('select', row.id)"
                >
                  <OriginChip :origin="row.origin" dot />
                  <span class="max-w-1/2 shrink-0 truncate font-mono text-12 text-highlighted">{{
                    row.key
                  }}</span>
                  <span class="min-w-0 grow truncate text-12 text-dimmed">{{
                    row.title || row.what
                  }}</span>
                  <UBadge
                    :label="row.copyOrigin ? 'replaces' : 'added'"
                    :color="row.copyOrigin ? 'warning' : 'success'"
                    variant="subtle"
                    size="sm"
                  />
                </button>
              </div>
            </section>
            <section v-if="recent.length" class="flex min-w-0 flex-col gap-1">
              <h2 class="px-2 pb-1.5 text-16 font-semibold text-highlighted">Recently opened</h2>
              <button
                v-for="row in recent"
                :key="row.id"
                type="button"
                :class="ROW_CLASS"
                @click="emit('select', row.id)"
              >
                <NodePicture :node="row" class="size-5.5" />
                <span class="min-w-0 grow truncate text-12 text-highlighted">{{
                  labelOf(row)
                }}</span>
                <span class="shrink-0 text-12 text-dimmed">{{ row.what }}</span>
              </button>
            </section>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
