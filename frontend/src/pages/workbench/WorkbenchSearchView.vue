<script setup lang="ts">
import type { TreeItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { refThrottled, useDebounceFn } from "@vueuse/core";
import { computed, nextTick, ref, useTemplateRef, watch } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import MatchedText from "@/components/MatchedText.vue";
import OriginDot from "@/components/OriginDot.vue";
import { askConfirm } from "@/lib/dialog";
import { formatCount, formatList, formatNumber } from "@/lib/format";
import { splitMatched } from "@/lib/match";
import { joinPlace, ORIGIN_AGENT_FOLDER } from "@/lib/origin";
import { splitPath } from "@/lib/path";
import { useKept } from "@/lib/useKept";
import { useRowHeight } from "@/lib/useRowHeight";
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

const { workspaceId, ownMods, origins: workspaceOrigins, describeOrigin } = useOpenedWorkspace();
const { showToast } = useToasts();
const workbenchStore = useWorkbenchStore();
const { mutateAsync: replaceAll } = useReplaceAll();
const { mutateAsync: applyEdit } = useApplySavedEdit();
const { rowHeight } = useRowHeight();

// The form is the workspace's, and is kept as it is typed.
const form = useKept<SearchForm>(() => ({ workspace: workspaceId.value }), SEARCH_FORM, EMPTY_FORM);

// Every mod of the workspace in load order, then the game: each is searched unless it is unticked.
const origins = computed(() =>
  workspaceOrigins.value
    .filter((origin) => origin !== ORIGIN_AGENT_FOLDER)
    .map((origin) => {
      const { name, color } = describeOrigin(origin);

      return { value: origin, label: name, color };
    }),
);
const searchedOrigins = computed({
  get: () =>
    origins.value
      .map((listed) => listed.value)
      .filter((origin) => !form.value.offOrigins.includes(origin)),
  set: (searched: string[]) => {
    form.value.offOrigins = origins.value
      .map((listed) => listed.value)
      .filter((origin) => !searched.includes(origin));
  },
});

// The command that shows the view puts the keyboard in the search box, with its text selected, once
// the view is on screen.
const searchBox = useTemplateRef("searchBox");

workbenchStore.takeRequests(
  "searchFocus",
  async () => {
    await nextTick();
    searchBox.value?.inputRef?.focus();
    searchBox.value?.inputRef?.select();
  },
  () => searchBox.value != null,
);

// Go stops a search at this many hits, and says that it did.
const HIT_LIMIT = 10_000;
const search = computed<TextSearch>(() => ({
  text: form.value.text,
  isRegexp: form.value.isRegexp,
  matchesCase: form.value.matchesCase,
  isWholeWord: form.value.isWholeWord,
  include: form.value.include,
  exclude: form.value.exclude,
  origins: searchedOrigins.value,
  limit: HIT_LIMIT,
}));

// The search that runs is the form's once it has rested, or at Enter. The search is compared by
// its text, since its object is made again each time the open workspace is read again.
const FORM_REST = 300;
const asked = ref(search.value);
const askSoon = useDebounceFn(ask, FORM_REST);

watch(
  () => JSON.stringify(search.value),
  () => {
    workbenchStore.shownReferences = undefined;
    void askSoon();
  },
);

function ask() {
  asked.value = search.value;
  dismissedIds.value = [];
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
const refusal = computed(() => found.value.at(0)?.refusal ?? "");
const isLimited = computed(() => found.value.at(-1)?.isLimited ?? false);

/** A row of the list: a file with its hits below it, or one of those. */
interface ListedItem extends TreeItem {
  id: string;
  children?: ListedItem[];
  /** A file's origin and the folders it is in, and its origin color. */
  place?: string;
  color?: string;
  hit?: Hit;
}

// A file or a hit the user dismissed leaves the list until the next search.
const dismissedIds = ref<string[]>([]);
const items = computed(() =>
  found.value
    .map((fileHits): ListedItem => {
      const { name, parent } = splitPath(fileHits.relativePath);
      const origin = describeOrigin(fileHits.origin);

      return {
        id: fileHits.path,
        label: name,
        place: joinPlace(origin.name, parent),
        color: origin.color,
        children: (fileHits.hits ?? [])
          .map((hit, position): ListedItem => ({
            id: JSON.stringify([fileHits.path, position]),
            hit,
            onSelect: (selectEvent) =>
              // The second click of a double click keeps the tab.
              emit(
                "open",
                { path: fileHits.path, range: hit.range },
                selectEvent.detail.originalEvent.detail < 2,
              ),
          }))
          .filter((child) => !dismissedIds.value.includes(child.id)),
      };
    })
    .filter((item) => item.children?.length && !dismissedIds.value.includes(item.id)),
);
const hitCount = computed(() =>
  items.value.reduce((count, item) => count + (item.children?.length ?? 0), 0),
);
const canReplace = computed(
  () => workbenchStore.shownReferences === undefined && hitCount.value > 0,
);

const tally = computed(() => {
  const isSearching = asyncStatus.value === "loading";
  if (hitCount.value === 0) {
    return isSearching ? "Searching…" : "Nothing fits.";
  }

  const fileCount = formatCount(items.value.length, "file");
  const counted = `${formatCount(hitCount.value, "hit")} in ${fileCount}`;
  if (isSearching) {
    return `${counted}, searching…`;
  }

  return isLimited.value ? `${counted}. Stopped here: narrow the search to see the rest.` : counted;
});
const referencesTally = computed(() =>
  referencesStatus.value === "loading"
    ? "finding…"
    : `${formatCount(hitCount.value, "reference")} in ${formatCount(items.value.length, "file")}`,
);

// A plain text replacement is shown in place of each hit; a regular expression's may name its
// groups, which only Go fills.
const shownReplacement = computed(() => (form.value.isRegexp ? "" : form.value.replacement));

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

// Replace all asks first, and its toast takes it back.
async function replaceEvery() {
  const { text, replacement } = form.value;
  const isConfirmed = await askConfirm({
    title: "Replace all?",
    description:
      `Every match of “${text}” still listed in your own mods' files becomes “${replacement}”. ` +
      "A match you dismissed stays. A file open in an editor is saved too, unless it has " +
      "unsaved text. The game's files and external mods' are not changed.",
    confirmLabel: "Replace all",
  });
  if (!isConfirmed) {
    return;
  }

  // The hits the list still shows are replaced, so that a dismissed one is not.
  const shown = items.value.flatMap((item) =>
    (item.children ?? []).flatMap(({ hit }): Site[] =>
      hit ? [{ path: item.id, range: hit.range }] : [],
    ),
  );
  // The search may run again once the files change, so the user's own files are told before.
  const shownPaths = new Set(shown.map((site) => site.path));
  const ownPaths = found.value
    .filter(
      ({ path, origin }) => shownPaths.has(path) && ownMods.value.some(({ id }) => id === origin),
    )
    .map((fileHits) => fileHits.path);
  const undo = await replaceAll({ search: search.value, replacement, shown }).catch(
    () => undefined,
  );
  if (undo === undefined) {
    return;
  }

  const count = (undo.parts ?? []).reduce(
    (total, editPart) => total + (editPart.edits.edits?.length ?? 0),
    0,
  );
  const changedPaths = new Set(undo.parts?.map((editPart) => editPart.path));
  const leftOut = ownPaths
    .filter((path) => !changedPaths.has(path))
    .map((path) => splitPath(path).name);

  showToast({
    title: count === 1 ? "Replaced 1 match" : `Replaced ${formatNumber(count)} matches`,
    description:
      leftOut.length > 0
        ? `${formatList(leftOut)} changed and ${leftOut.length === 1 ? "was" : "were"} left out.`
        : undefined,
    color: "success",
    // nothing else takes a replace in many files back
    duration: 0,
    actions: [{ label: "Undo", onClick: () => void applyEdit(undo) }],
  });
}
</script>

<template>
  <div class="flex min-h-0 w-full flex-col">
    <!-- An input takes no listener of the keys, so the form around it hears Enter. -->
    <div class="flex shrink-0 flex-col gap-3 px-2.5 pb-3" @keydown.enter="ask">
      <div class="flex flex-col gap-2">
        <UInput
          ref="searchBox"
          v-model="form.text"
          aria-label="Search"
          class="w-full"
          :color="refusal ? 'error' : undefined"
          :highlight="refusal !== ''"
          placeholder="Search"
          :ui="{ trailing: 'gap-0.5 pe-1' }"
        >
          <template #trailing>
            <UButton
              v-if="form.text !== ''"
              aria-label="Clear"
              icon="i-lucide-x"
              size="xs"
              variant="link"
              @click="form.text = ''"
            />
            <UToggle
              v-for="searchSwitch in SEARCH_SWITCHES"
              :key="searchSwitch.field"
              v-model="form[searchSwitch.field]"
              :aria-label="searchSwitch.label"
              :icon="searchSwitch.iconName"
              size="xs"
              :title="searchSwitch.label"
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
              icon="i-lucide-x"
              size="xs"
              variant="link"
              @click="form.replacement = ''"
            />
            <UButton
              aria-label="Replace all"
              :disabled="!canReplace"
              icon="i-lucide-replace-all"
              size="xs"
              title="Replace all"
              variant="ghost"
              @click="replaceEvery"
            />
          </template>
        </UInput>
      </div>
      <UFormField label="Files to include">
        <UInput
          v-model="form.include"
          class="w-full"
          placeholder="common/**, *.txt"
          :ui="{ base: 'font-mono' }"
        />
      </UFormField>
      <UFormField label="Files to exclude">
        <UInput
          v-model="form.exclude"
          class="w-full"
          placeholder="gfx/**"
          :ui="{ base: 'font-mono' }"
        />
      </UFormField>
      <UCheckboxGroup v-model="searchedOrigins" :items="origins" legend="Folders">
        <template #label="{ item }">
          <span class="flex items-center gap-2">
            <OriginDot :color="item.color" />
            {{ item.label }}
          </span>
        </template>
      </UCheckboxGroup>
    </div>
    <p
      v-if="workbenchStore.shownReferences"
      class="flex shrink-0 items-center gap-1 border-t border-default py-1 ps-2.5 pe-1 text-12"
    >
      <span class="min-w-0 flex-1 truncate">
        <span class="font-semibold text-highlighted">
          References to
          <span class="font-mono">{{ workbenchStore.shownReferences.definitionKey }}</span>
        </span>
        <span class="ps-1.5 text-dimmed">{{ referencesTally }}</span>
      </span>
      <UButton
        aria-label="Back to the search"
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
      {{ tally }}
    </p>
    <UTree
      :key="rowHeight"
      class="min-h-0 flex-1"
      collapsed-icon="i-lucide-chevron-right"
      :expanded="expanded"
      expanded-icon="i-lucide-chevron-down"
      :items="items"
      label-key="id"
      :ui="{ linkLabel: 'flex min-w-0 flex-1 items-center gap-2', linkTrailing: 'gap-0.5' }"
      :virtualize="{ estimateSize: rowHeight }"
      @update:expanded="setExpanded"
    >
      <template #item-label="{ item }">
        <span
          v-if="item.hit && shownReplacement"
          class="min-w-0 flex-1 truncate text-start font-mono text-toned"
        >
          <template
            v-for="(piece, position) in splitMatched(item.hit.line, [item.hit.lineRange])"
            :key="position"
          >
            <template v-if="piece.isMatched">
              <del class="bg-error/15 text-error">{{ piece.text }}</del>
              <ins class="bg-success/15 text-success no-underline">{{ shownReplacement }}</ins>
            </template>
            <template v-else>{{ piece.text }}</template>
          </template>
        </span>
        <MatchedText
          v-else-if="item.hit"
          class="min-w-0 flex-1 truncate text-start font-mono text-toned"
          :ranges="[item.hit.lineRange]"
          :text="item.hit.line"
        />
        <template v-else>
          <OriginDot :color="item.color ?? ''" />
          <span class="shrink-0 font-medium text-highlighted">{{ item.label }}</span>
          <span class="min-w-0 flex-1 truncate text-dimmed">{{ item.place }}</span>
        </template>
      </template>
      <template #item-trailing="{ item }">
        <UButton
          aria-label="Dismiss"
          class="hidden p-0.5 group-hover:flex group-focus-visible:flex"
          icon="i-lucide-x"
          size="xs"
          title="Dismiss"
          variant="ghost"
          @click.stop="dismissedIds.push(item.id)"
        />
        <UBadge v-if="item.children" :label="formatNumber(item.children.length)" size="sm" />
      </template>
    </UTree>
  </div>
</template>
