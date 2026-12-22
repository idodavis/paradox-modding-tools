<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { refDebounced, useResizeObserver } from "@vueuse/core";
import { Browser } from "@wailsio/runtime";
import { computed, nextTick, ref, useTemplateRef, watch } from "vue";

import { useSettings } from "@/app/useSettings";
import ArticleView from "@/components/ArticleView.vue";
import { formatError } from "@/lib/format";
import { useSavedPixelSize } from "@/lib/splitter";
import { colorizeScript } from "@/lib/syntax";
import {
  docFileQuery,
  filePagesQuery,
  pageQuery,
  pageSearchQuery,
  wikiQuery,
} from "@/queries/wiki";
import { SettingKey } from "@services/app";

const { activePath } = defineProps<{
  /** The path of the file the user works in, and "" for none. */
  activePath: string;
}>();

const emit = defineEmits<{
  /** The user asked for the game's own notes on the file's folder, at the path given. */
  openFile: [path: string];
}>();

/** The title of the page picked, and "" for the best page of the file. */
const pickedTitle = defineModel<string>("pickedTitle", { required: true });

const { readSetting } = useSettings();
const { data: wiki } = useQuery(wikiQuery);

// The pages are those of the file the user works in. With the setting off they stay those of the
// first file.
const filePath = ref(activePath);

watch(
  () => activePath,
  (path) => {
    if (readSetting<string[]>(SettingKey.FollowSetting).includes("wiki") || !filePath.value) {
      filePath.value = path;
      pickedTitle.value = "";
    }
  },
);

const { state: filePagesState } = useQuery(() => ({
  ...filePagesQuery(filePath.value),
  enabled: filePath.value !== "",
}));
const { data: docFile } = useQuery(() => ({
  ...docFileQuery(filePath.value),
  enabled: filePath.value !== "",
}));
// A page picked from the search or from a link stands after the file's own. One picked that did
// not fit in the strip stands first from then on.
const frontTitle = ref("");
const titles = computed(() => [
  ...new Set([
    ...(frontTitle.value === pickedTitle.value && frontTitle.value ? [frontTitle.value] : []),
    ...(filePagesState.value.data ?? []),
    ...(pickedTitle.value ? [pickedTitle.value] : []),
  ]),
]);
const shownTitle = computed(() => pickedTitle.value || titles.value.at(0) || "");

// The strip is one line of the pages that fit. The others wrap out of sight, and a menu has them.
const strip = useTemplateRef("strip");
const wrappedTitles = ref<string[]>([]);
const titleMenu = computed(() =>
  wrappedTitles.value.map((listed) => ({
    label: listed,
    onSelect: () => (pickedTitle.value = listed),
  })),
);

function listWrapped() {
  const drawn = [...(strip.value?.children ?? [])] as HTMLElement[];

  wrappedTitles.value = titles.value.filter((_, position) => (drawn[position]?.offsetTop ?? 0) > 0);
  if (wrappedTitles.value.includes(pickedTitle.value)) {
    frontTitle.value = pickedTitle.value;
  }
}

useResizeObserver(strip, listWrapped);
watch([titles, pickedTitle], listWrapped, { flush: "post" });

// The search asks Go once the typing has rested.
const sought = ref("");
const asked = refDebounced(sought, 200);
const { data: found } = useQuery(() => ({
  ...pageSearchQuery(asked.value.trim()),
  enabled: asked.value.trim() !== "",
}));

// The box holds what it picked, so it is given the title and then emptied for the next search.
const pickedOption = ref<string>();

function pick(picked: string | undefined) {
  if (picked) {
    pickedTitle.value = picked;
    pickedOption.value = picked;
    void nextTick(() => {
      pickedOption.value = undefined;
      sought.value = "";
    });
  }
}

const { state: pageState } = useQuery(() => ({
  ...pageQuery(shownTitle.value),
  enabled: shownTitle.value !== "",
}));
const emptyWords = computed(() => {
  if (shownTitle.value !== "") {
    return pageState.value.status === "error"
      ? formatError(pageState.value.error)
      : "Reading the wiki…";
  }
  if (filePath.value === "") {
    return "Open a file to see its wiki pages.";
  }

  return filePagesState.value.status === "pending"
    ? "Reading the wiki…"
    : "The wiki has no page for this file.";
});

// The rail has the page's headings and marks the one the article is at. It is as wide as it was
// left, in pixels, and the strip's button folds it away.
const RAIL_SIZE = "pmt.app.workbench.wikiRailSize";
const reader = useTemplateRef("reader");
const splitter = useTemplateRef("splitter");
const railSize = useSavedPixelSize(splitter, 0, RAIL_SIZE, 130);
const panes = [
  {
    id: "rail",
    slot: "rail" as const,
    order: 0,
    sizeUnit: "px" as const,
    defaultSize: railSize.size(),
    minSize: 110,
    maxSize: 400,
    collapsible: true,
    collapsedSize: 0,
  },
  { id: "article", slot: "article" as const, order: 1 },
];
const isRailFolded = ref(false);

function toggleRail() {
  const rail = splitter.value?.panelsRef.at(0);

  if (isRailFolded.value) {
    rail?.expand();
  } else {
    rail?.collapse();
  }
}

const headings = computed(() => pageState.value.data?.article.headings ?? []);
const topLevel = computed(() => Math.min(...headings.value.map((heading) => heading.headingLevel)));
const headingInView = ref("");

function findTop(id: string) {
  return document.getElementById(id)?.getBoundingClientRect().top ?? Infinity;
}

function markHeading() {
  const top = (reader.value?.getBoundingClientRect().top ?? 0) + 32;

  headingInView.value = headings.value.findLast((heading) => findTop(heading.id) <= top)?.id ?? "";
}

function showHeading(id: string) {
  document.getElementById(id)?.scrollIntoView();
}

// The wiki's code blocks are script, which is drawn in the editor's colors once the page stands:
// when it is read, and when the pane opens on a page PMT has already.
watch(
  [() => pageState.value.data, reader],
  async () => {
    for (const block of reader.value?.querySelectorAll(".article pre") ?? []) {
      block.innerHTML = await colorizeScript((block.textContent ?? "").trimEnd());
    }
  },
  { flush: "post" },
);
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div class="flex h-9 shrink-0 items-stretch border-b border-default text-13">
      <nav ref="strip" class="relative flex min-w-0 flex-1 flex-wrap content-start overflow-hidden">
        <button
          v-for="listed in titles"
          :key="listed"
          :aria-pressed="listed === shownTitle"
          class="h-9 max-w-full truncate border-b-2 border-transparent px-3 text-muted aria-pressed:border-primary aria-pressed:bg-elevated aria-pressed:text-highlighted"
          type="button"
          @click="pickedTitle = listed"
        >
          {{ listed }}
        </button>
      </nav>
      <UDropdownMenu v-if="wrappedTitles.length > 0" :items="titleMenu">
        <UButton
          aria-label="The other pages"
          class="self-center"
          icon="i-lucide-chevron-down"
          size="xs"
          title="The other pages"
          variant="ghost"
        />
      </UDropdownMenu>
      <UButton
        v-if="docFile"
        class="ms-1.5 shrink-0 self-center"
        icon="i-lucide-book-open"
        label="From the game"
        size="xs"
        title="The game's own notes on this folder"
        variant="ghost"
        @click="emit('openFile', docFile)"
      />
      <UButton
        v-if="pageState.status === 'success' && shownTitle !== ''"
        :aria-label="isRailFolded ? 'Show the headings' : 'Hide the headings'"
        class="mx-1.5 shrink-0 self-center"
        :icon="isRailFolded ? 'i-lucide-panel-left-open' : 'i-lucide-panel-left-close'"
        size="xs"
        square
        :title="isRailFolded ? 'Show the headings' : 'Hide the headings'"
        variant="ghost"
        @click="toggleRail"
      />
    </div>
    <UInputMenu
      v-model:search-term="sought"
      class="mx-3 my-2 shrink-0"
      icon="i-lucide-search"
      ignore-filter
      :items="found ?? []"
      :model-value="pickedOption"
      :placeholder="`Search the ${wiki?.title ?? 'wiki'}`"
      size="sm"
      @update:model-value="pick"
    />
    <p
      v-if="pageState.status !== 'success' || shownTitle === ''"
      class="px-3 py-2 text-12 text-dimmed"
    >
      {{ emptyWords }}
    </p>
    <template v-else>
      <div ref="reader" class="flex min-h-0 flex-1" @scroll.capture.passive="markHeading">
        <USplitter
          ref="splitter"
          class="min-h-0 flex-1"
          :items="panes"
          @collapse="isRailFolded = true"
          @dragging="railSize.save"
          @expand="isRailFolded = false"
          @layout="railSize.keep"
        >
          <template #rail>
            <nav class="flex size-full flex-col gap-0.5 overflow-y-auto p-2">
              <span class="truncate pl-2.5 text-12 text-toned">On this page</span>
              <button
                v-for="heading in headings"
                :key="heading.id"
                :aria-current="heading.id === headingInView"
                class="rounded-md py-1 pr-2 text-start text-13 hover:bg-accented hover:text-highlighted aria-[current=true]:text-primary"
                :class="
                  heading.headingLevel === topLevel
                    ? 'mt-1.5 pl-2.5 font-semibold text-highlighted'
                    : 'pl-5 text-toned'
                "
                type="button"
                @click="showHeading(heading.id)"
              >
                {{ heading.title }}
              </button>
            </nav>
          </template>
          <template #article>
            <ArticleView
              :key="pageState.data.title"
              class="size-full min-w-0"
              has-find-button
              @open="pickedTitle = $event"
            >
              <!-- Go wrote the article's HTML from the wiki's, and left out what could run. -->
              <!-- eslint-disable-next-line vue/no-v-html -->
              <div v-html="pageState.data.article.html" />
            </ArticleView>
          </template>
        </USplitter>
      </div>
      <footer
        class="flex shrink-0 items-center justify-between gap-2 border-t border-default px-1.5 py-1 text-11 text-dimmed"
      >
        <UButton
          :label="`Open on ${wiki?.host}`"
          size="xs"
          trailing-icon="i-lucide-external-link"
          variant="ghost"
          @click="Browser.OpenURL(pageState.data.address)"
        />
        <span class="pe-1.5">Text from the wiki, CC-BY-SA 3.0</span>
      </footer>
    </template>
  </div>
</template>
