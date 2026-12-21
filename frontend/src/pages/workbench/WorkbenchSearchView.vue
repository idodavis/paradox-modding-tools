<script setup lang="ts">
import type { TreeItem } from "@nuxt/ui";
import { useOverlay } from "@nuxt/ui/composables";
import { useQuery } from "@pinia/colada";
import { refThrottled, useDebounceFn } from "@vueuse/core";
import { computed, nextTick, ref, useTemplateRef, watch } from "vue";

import { useSettings } from "@/app/useSettings";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import MatchedText from "@/components/MatchedText.vue";
import OriginPicture from "@/components/OriginPicture.vue";
import { formatCount, formatNumber } from "@/lib/format";
import { readKept, writeKept } from "@/lib/kept";
import { describeOrigin, ORIGIN_VANILLA } from "@/lib/origin";
import { splitPath } from "@/lib/path";
import { useToasts } from "@/lib/useToasts";
import { referenceHitsQuery, textSearchQuery, useReplaceAll } from "@/queries/search";
import { useApplySavedEdit } from "@/queries/workspace";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import type { Hit, TextSearch } from "@services/search";

const emit = defineEmits<{
  /** The user opened a hit: for a look, or to keep its tab. */
  open: [site: Site, isPreview: boolean];
}>();

/** What the form holds, as it is kept with the workspace. */
interface SearchForm {
  text: string;
  replacement: string;
  isRegexp: boolean;
  matchesCase: boolean;
  isWholeWord: boolean;
  include: string;
  exclude: string;
  /** The origins whose files are not searched. */
  offOrigins: string[];
}

/** A switch of the search box. */
interface SearchSwitch {
  field: "isRegexp" | "matchesCase" | "isWholeWord";
  label: string;
  iconName: string;
}

const SEARCH_SWITCHES: SearchSwitch[] = [
  { field: "isRegexp", label: "Regular expression", iconName: "i-lucide-regex" },
  { field: "matchesCase", label: "Match case", iconName: "i-lucide-case-sensitive" },
  { field: "isWholeWord", label: "Whole word", iconName: "i-lucide-whole-word" },
];

const SEARCH_FORM = "search.form";
const EMPTY_FORM: SearchForm = {
  text: "",
  replacement: "",
  isRegexp: false,
  matchesCase: false,
  isWholeWord: false,
  include: "",
  exclude: "",
  offOrigins: [],
};

const { openWorkspace, workspaceId } = useSettings();
const { showToast } = useToasts();
const workbenchStore = useWorkbenchStore();
const confirmDialog = useOverlay().create(ConfirmDialog);
const { mutateAsync: replaceAll } = useReplaceAll();
const { mutateAsync: applyEdit } = useApplySavedEdit();

// The form is the workspace's, and is kept as it is typed.
const form = ref<SearchForm>(EMPTY_FORM);

watch(workspaceId, (id) => (form.value = readKept({ workspace: id }, SEARCH_FORM, EMPTY_FORM)), {
  immediate: true,
});
watch(form, (kept) => writeKept({ workspace: workspaceId.value }, SEARCH_FORM, kept), {
  deep: true,
});

// Every mod of the workspace in load order, then the game: each is searched unless it is unticked.
const origins = computed(() => {
  const open = openWorkspace.value;
  if (open == null) {
    return [];
  }

  return [...(open.mods ?? []).map((mod) => mod.id), ORIGIN_VANILLA].map((origin) => ({
    origin,
    ...describeOrigin(open, origin),
    isSearched: !form.value.offOrigins.includes(origin),
  }));
});

// The command that shows the view puts the keyboard in the search box, with its text selected.
const searchBox = useTemplateRef("searchBox");

watch(
  () => workbenchStore.isSearchAwaited,
  async (isAwaited) => {
    if (isAwaited) {
      // The view is drawn first where it was hidden.
      await nextTick();
      searchBox.value?.inputRef?.select();
      workbenchStore.isSearchAwaited = false;
    }
  },
  { immediate: true },
);

function setSearched(origin: string, isSearched: boolean) {
  const others = form.value.offOrigins.filter((other) => other !== origin);

  form.value.offOrigins = isSearched ? others : [...others, origin];
}

// Go stops a search at this many hits, and says that it did.
const HIT_LIMIT = 10_000;
const search = computed<TextSearch>(() => ({
  text: form.value.text,
  isRegexp: form.value.isRegexp,
  matchesCase: form.value.matchesCase,
  isWholeWord: form.value.isWholeWord,
  include: form.value.include,
  exclude: form.value.exclude,
  origins: origins.value.filter((listed) => listed.isSearched).map((listed) => listed.origin),
  limit: HIT_LIMIT,
}));

// The search that runs is the form's once it has rested, or at Enter.
const FORM_REST = 300;
const asked = ref(search.value);
const askSoon = useDebounceFn(() => (asked.value = search.value), FORM_REST);

watch(search, () => {
  workbenchStore.shownReferences = undefined;
  void askSoon();
});

function askNow() {
  asked.value = search.value;
}

// The files come one by one, many a second, and the list is drawn a few times a second.
const DRAWN_EVERY = 150;
const { data: answer, asyncStatus } = useQuery(() => ({
  ...textSearchQuery(asked.value),
  enabled: asked.value.text !== "" && workspaceId.value !== "",
}));
const drawnAnswer = refThrottled(answer, DRAWN_EVERY);

// "Find all references" lists a definition's references in place of the search's hits, until the
// form changes or the heading is closed.
const NO_DEFINITION = { database: "", definitionKey: "", askedFrom: "" };
const { data: referenceHits, asyncStatus: referencesStatus } = useQuery(() => ({
  ...referenceHitsQuery(workbenchStore.shownReferences ?? NO_DEFINITION),
  enabled: workbenchStore.shownReferences !== undefined,
}));
const found = computed(() => {
  if (workbenchStore.shownReferences !== undefined) {
    return referenceHits.value ?? [];
  }

  return asked.value.text === "" ? [] : (drawnAnswer.value ?? []);
});
const canReplace = computed(
  () => workbenchStore.shownReferences === undefined && hitCount.value > 0,
);
const refusal = computed(() => found.value.at(0)?.refusal ?? "");
const isLimited = computed(() => found.value.at(-1)?.isLimited ?? false);
const hitCount = computed(() =>
  found.value.reduce((count, fileHits) => count + (fileHits.hits?.length ?? 0), 0),
);

/** A row of the list: a file with its hits below it, or one of those. */
interface ListedItem extends TreeItem {
  id: string;
  children?: ListedItem[];
  /** A file's origin and the folders it is in, and its origin color. */
  place?: string;
  color?: string;
  hit?: Hit;
}

const items = computed(() => {
  const open = openWorkspace.value;

  return found.value
    .filter((fileHits) => fileHits.hits?.length)
    .map((fileHits): ListedItem => {
      const { name, parent } = splitPath(fileHits.relativePath);
      const origin = open == null ? undefined : describeOrigin(open, fileHits.origin);

      return {
        id: fileHits.path,
        label: name,
        place: [origin?.name ?? "", ...(parent === "" ? [] : parent.split("/"))].join(" › "),
        color: origin?.color,
        children: (fileHits.hits ?? []).map((hit, position) => ({
          id: JSON.stringify([fileHits.path, position]),
          hit,
          onSelect: (selectEvent) =>
            // The second click of a double click keeps the tab.
            emit(
              "open",
              { path: fileHits.path, range: hit.range },
              selectEvent.detail.originalEvent.detail < 2,
            ),
        })),
      };
    });
});

// The files of the first hits are open, and those after them folded, until the user says
// otherwise of a file.
const OPEN_HITS = 500;
const openedPaths = ref(new Map<string, boolean>());
const expanded = computed(() => {
  let before = 0;

  return items.value
    .filter((item) => {
      const isOpen = openedPaths.value.get(item.id) ?? before < OPEN_HITS;
      before += item.children?.length ?? 0;

      return isOpen;
    })
    .map((item) => item.id);
});

function setExpanded(paths: string[]) {
  const opened = new Map(openedPaths.value);

  for (const { id } of items.value) {
    if (expanded.value.includes(id) !== paths.includes(id)) {
      opened.set(id, paths.includes(id));
    }
  }
  openedPaths.value = opened;
}

function findId(item: ListedItem) {
  return item.id;
}

// Replace all asks first, and its toast takes it back.
async function replaceEvery() {
  const { text, replacement } = form.value;
  const isConfirmed = await confirmDialog.open({
    title: "Replace all?",
    description:
      `Every match of “${text}” in your own mods' files becomes “${replacement}”. A file open ` +
      "in an editor is saved too, unless it has unsaved text. The game's files and external " +
      "mods' are not changed.",
    confirmLabel: "Replace all",
  });
  if (!isConfirmed) {
    return;
  }

  const undo = await replaceAll({ search: search.value, replacement }).catch(() => undefined);
  if (undo === undefined) {
    return;
  }

  const count = (undo.parts ?? []).reduce(
    (total, editPart) => total + (editPart.edits.edits?.length ?? 0),
    0,
  );

  showToast({
    title: count === 1 ? "Replaced 1 match" : `Replaced ${formatNumber(count)} matches`,
    color: "success",
    // nothing else takes a replace in many files back
    stays: true,
    offers: [{ label: "Undo", run: () => applyEdit(undo) }],
  });
}
</script>

<template>
  <div class="flex min-h-0 w-full flex-col">
    <!-- An input takes no listener of the keys, so the form around it hears Enter. -->
    <div class="flex shrink-0 flex-col gap-2 px-2.5 pb-3" @keydown.enter="askNow">
      <UInput
        ref="searchBox"
        v-model="form.text"
        aria-label="Search"
        class="w-full"
        placeholder="Search"
        :ui="{ trailing: 'gap-0.5 pe-1' }"
      >
        <template #trailing>
          <UButton
            v-if="form.text !== ''"
            aria-label="Clear"
            color="neutral"
            icon="i-lucide-x"
            size="xs"
            variant="link"
            @click="form.text = ''"
          />
          <UButton
            v-for="searchSwitch in SEARCH_SWITCHES"
            :key="searchSwitch.field"
            :aria-label="searchSwitch.label"
            :aria-pressed="form[searchSwitch.field]"
            class="aria-pressed:bg-(--accent-soft) aria-pressed:text-primary"
            color="neutral"
            :icon="searchSwitch.iconName"
            size="xs"
            :title="searchSwitch.label"
            variant="ghost"
            @click="form[searchSwitch.field] = !form[searchSwitch.field]"
          />
        </template>
      </UInput>
      <UInput
        v-model="form.replacement"
        aria-label="Replace"
        class="w-full"
        placeholder="Replace"
        :ui="{ trailing: 'gap-0.5 pe-1' }"
      >
        <template #trailing>
          <UButton
            v-if="form.replacement !== ''"
            aria-label="Clear"
            color="neutral"
            icon="i-lucide-x"
            size="xs"
            variant="link"
            @click="form.replacement = ''"
          />
          <UButton
            aria-label="Replace all"
            color="neutral"
            :disabled="!canReplace"
            icon="i-lucide-replace-all"
            size="xs"
            title="Replace all"
            variant="ghost"
            @click="replaceEvery"
          />
        </template>
      </UInput>
      <label class="flex flex-col gap-1.5 text-12 font-medium text-muted">
        Files to include
        <UInput
          v-model="form.include"
          class="w-full"
          placeholder="common/**, *.txt"
          :ui="{ base: 'font-mono' }"
        />
      </label>
      <label class="flex flex-col gap-1.5 text-12 font-medium text-muted">
        Files to exclude
        <UInput
          v-model="form.exclude"
          class="w-full"
          placeholder="gfx/**"
          :ui="{ base: 'font-mono' }"
        />
      </label>
      <fieldset class="flex flex-col gap-1.5">
        <legend class="pb-1.5 text-12 font-medium text-muted">Folders</legend>
        <UCheckbox
          v-for="listed in origins"
          :key="listed.origin"
          :model-value="listed.isSearched"
          @update:model-value="setSearched(listed.origin, $event === true)"
        >
          <template #label>
            <OriginPicture :color="listed.color" :name="listed.name" size="sm" />
          </template>
        </UCheckbox>
      </fieldset>
    </div>
    <p
      v-if="workbenchStore.shownReferences"
      class="flex shrink-0 items-center gap-1 border-t border-default py-1 ps-2.5 pe-1 text-12 text-dimmed"
    >
      <span v-if="referencesStatus === 'loading'" class="min-w-0 flex-1 truncate">
        Finding the references to
        <span class="font-mono text-toned">{{ workbenchStore.shownReferences.definitionKey }}</span>
      </span>
      <span v-else class="min-w-0 flex-1 truncate">
        {{ formatCount(hitCount, "reference") }} to
        <span class="font-mono text-toned">{{ workbenchStore.shownReferences.definitionKey }}</span>
        in {{ formatCount(items.length, "file") }}
      </span>
      <UButton
        aria-label="Back to the search"
        color="neutral"
        icon="i-lucide-x"
        size="xs"
        title="Back to the search"
        variant="ghost"
        @click="workbenchStore.shownReferences = undefined"
      />
    </p>
    <p v-else-if="refusal" class="shrink-0 border-t border-default px-2.5 py-2 text-12 text-error">
      {{ refusal }}
    </p>
    <p
      v-else-if="asked.text !== ''"
      class="shrink-0 border-t border-default px-2.5 py-2 text-12 text-dimmed"
    >
      {{ formatCount(hitCount, "result") }} in {{ formatCount(items.length, "file") }}
      <template v-if="asyncStatus === 'loading'">, searching…</template>
      <template v-else-if="isLimited">. Stopped here: narrow the search to see the rest.</template>
    </p>
    <UTree
      class="min-h-0 flex-1"
      color="neutral"
      :expanded="expanded"
      :get-key="findId"
      :items="items"
      size="xs"
      :ui="{ linkLabel: 'flex min-w-0 flex-1 items-center gap-2', linkTrailing: 'ps-2' }"
      virtualize
      @update:expanded="setExpanded"
    >
      <template #item-leading="{ item, expanded: isExpanded }">
        <template v-if="!item.hit">
          <UIcon
            class="size-3.5 shrink-0 text-dimmed"
            :name="isExpanded ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
          />
          <span class="size-2 shrink-0 rounded-full" :style="{ background: item.color }" />
        </template>
      </template>
      <template #item-label="{ item }">
        <MatchedText
          v-if="item.hit"
          class="min-w-0 flex-1 truncate ps-5 text-start font-mono text-toned"
          :ranges="[item.hit.lineRange]"
          :text="item.hit.line"
        />
        <template v-else>
          <span class="shrink-0 font-medium text-highlighted">{{ item.label }}</span>
          <span class="min-w-0 flex-1 truncate text-dimmed">{{ item.place }}</span>
        </template>
      </template>
      <template #item-trailing="{ item }">
        <UBadge
          v-if="item.children"
          color="neutral"
          :label="formatNumber(item.children.length)"
          size="sm"
          variant="soft"
        />
      </template>
    </UTree>
  </div>
</template>
