<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref, useTemplateRef, watch } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { formatError, formatNumber } from "@/lib/format";
import { lexiconQuery, lexiconTabsQuery, lexiconVersionsQuery } from "@/queries/wiki";
import type { Site } from "@internal/document";
import type { LexiconKey } from "@services/wiki";

import WorkbenchWikiPaneLexiconKey from "./WorkbenchWikiPaneLexiconKey.vue";

const emit = defineEmits<{
  /** The user asked for a site to be shown. */
  open: [site: Site];
}>();

/** The key that is open, which the editor's "Look up in the wiki" sets too. */
const openKey = defineModel<Pick<LexiconKey, "tab" | "database" | "key">>("openKey");

/** The mark of what the game's versions did to a key. */
interface DifferenceMark {
  label: string;
  textColor: string;
}

/** The marks by Go's patch.Difference… constants, the legend's three first in its order. */
const DIFFERENCE_MARKS: Record<string, DifferenceMark> = {
  changed: { label: "Changed", textColor: "text-warning" },
  added: { label: "New", textColor: "text-success" },
  removed: { label: "Removed", textColor: "text-error" },
  renamed: { label: "Renamed", textColor: "text-error" },
};
const LEGEND = ["changed", "added", "removed"];

// The tab is the one picked, and the open key's own once a key is looked up.
const { data: tabs } = useQuery(lexiconTabsQuery);
const pickedDatabase = ref("");
const tab = computed(() => {
  const database = openKey.value?.tab ?? pickedDatabase.value;

  return tabs.value?.find((listed) => listed.database === database) ?? tabs.value?.at(0);
});

function pickTab(database: string) {
  openKey.value = undefined;
  pickedDatabase.value = database;
}

// "Changed since" keeps only what the game's versions after the one picked did something to. The
// install's own version is the newest, after which none did anything.
const { openWorkspace } = useOpenedWorkspace();
const since = ref<string>();
const { data: versions } = useQuery(lexiconVersionsQuery);
const versionChoices = computed(() =>
  (versions.value ?? []).filter((version) => version !== openWorkspace.value?.install.version),
);
const { state: keysState } = useQuery(() => ({
  ...lexiconQuery({ tab: tab.value?.database ?? "", since: since.value ?? "" }),
  enabled: tab.value !== undefined,
}));

const filter = ref("");
const keys = computed(() => {
  const typed = filter.value.trim().toLowerCase();

  return (keysState.value.data ?? []).filter((listed) =>
    `${listed.key} ${listed.sentence ?? ""}`.toLowerCase().includes(typed),
  );
});

// With a version picked and no filter, the foot of the list says how many changed.
const emptyText = computed(() => {
  if (keysState.value.status === "pending") {
    return "Reading the game's dumps…";
  }
  if (keysState.value.status === "error") {
    return formatError(keysState.value.error);
  }

  return since.value !== undefined && filter.value.trim() === "" ? "" : "Nothing fits.";
});

/** What the list's scroll area gives of the rows it draws. Written out, as the template reads it. */
interface DrawnList {
  virtualizer?: {
    getVirtualItems: () => { index: number }[];
    scrollToIndex: (index: number, options: { align: "start" }) => void;
  };
}

// The rail has the first letter of each key listed, marks the one in view and jumps to it.
const list = useTemplateRef<DrawnList>("list");
const letters = computed(() => {
  const firsts = new Map<string, number>();
  keys.value.forEach((listed, position) => {
    const letter = listed.key.charAt(0).toUpperCase();
    if (!firsts.has(letter)) {
      firsts.set(letter, position);
    }
  });

  return [...firsts].map(([letter, position]) => ({ letter, position }));
});
const letterInView = computed(() => {
  const first = list.value?.virtualizer?.getVirtualItems().at(0)?.index ?? 0;

  return letters.value.findLast((listed) => listed.position <= first)?.letter;
});

function showPosition(position: number) {
  list.value?.virtualizer?.scrollToIndex(position, { align: "start" });
}

function isOpen(listed: LexiconKey) {
  return listed.key === openKey.value?.key && listed.database === openKey.value.database;
}

function toggle(listed: LexiconKey) {
  openKey.value = isOpen(listed) ? undefined : listed;
}

// A key looked up from the editor is scrolled to once its tab's keys are drawn, which is a moment
// after the list has them. One opened in the list is in view already, and stays where it is.
watch(
  [openKey, keys, () => list.value?.virtualizer?.getVirtualItems().length ?? 0],
  ([opened, , drawnCount]) => {
    const position = keys.value.findIndex((listed) => opened !== undefined && isOpen(listed));
    const drawn = list.value?.virtualizer?.getVirtualItems() ?? [];
    if (position >= 0 && drawnCount > 0 && !drawn.some((item) => item.index === position)) {
      showPosition(position);
    }
  },
  { flush: "post", immediate: true },
);
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <nav class="flex shrink-0 [scrollbar-width:none] gap-1 overflow-x-auto px-3 pt-2">
      <UButton
        v-for="listed in tabs"
        :key="listed.database"
        :aria-pressed="listed === tab"
        :label="listed.label"
        size="xs"
        :variant="listed === tab ? 'soft' : 'ghost'"
        @click="pickTab(listed.database)"
      />
    </nav>
    <div class="flex shrink-0 items-center gap-2 px-3 py-2 text-12 text-dimmed">
      <UInput
        v-model="filter"
        class="min-w-0 flex-1"
        icon="i-lucide-list-filter"
        placeholder="Filter the lexicon"
        size="sm"
      />
      Changed since
      <UFieldGroup>
        <USelect
          v-model="since"
          class="w-28"
          :items="versionChoices"
          placeholder="No version"
          size="sm"
        />
        <UButton
          v-if="since !== undefined"
          aria-label="Show every key"
          icon="i-lucide-x"
          size="sm"
          title="Show every key"
          @click="since = undefined"
        />
      </UFieldGroup>
    </div>
    <div class="flex min-h-0 flex-1">
      <p v-if="keys.length === 0" class="flex-1 px-3 py-2 text-12 text-dimmed">{{ emptyText }}</p>
      <template v-else>
        <UScrollArea
          ref="list"
          v-slot="{ item: listed }"
          class="min-h-0 min-w-0 flex-1"
          :items="keys"
          :virtualize="{ estimateSize: 40 }"
        >
          <div class="border-b border-default">
            <button
              class="flex w-full flex-col gap-0.5 px-3 py-1.5 text-start hover:bg-elevated"
              type="button"
              @click="toggle(listed)"
            >
              <span class="flex min-w-0 items-center gap-2">
                <code
                  class="min-w-0 truncate font-mono text-13 font-semibold text-highlighted"
                  :class="{ 'line-through': listed.difference === 'removed' }"
                >
                  {{ listed.key }}
                </code>
                <span
                  v-if="listed.difference"
                  class="flex shrink-0 items-center gap-1.5 text-12"
                  :class="DIFFERENCE_MARKS[listed.difference]?.textColor"
                >
                  <span class="size-1.5 rounded-full bg-current" />
                  {{ DIFFERENCE_MARKS[listed.difference]?.label }}
                  <span class="font-mono text-dimmed">{{ listed.version }}</span>
                </span>
              </span>
              <span v-if="listed.sentence && !isOpen(listed)" class="truncate text-12 text-dimmed">
                {{ listed.sentence.split("\n")[0] }}
              </span>
            </button>
            <WorkbenchWikiPaneLexiconKey
              v-if="isOpen(listed)"
              class="mx-3 mb-2"
              :lexicon-key="listed"
              @open="emit('open', $event)"
            />
          </div>
        </UScrollArea>
        <nav
          class="flex w-6 shrink-0 [scrollbar-width:none] flex-col items-center gap-1 overflow-y-auto py-1"
        >
          <button
            v-for="letter in letters"
            :key="letter.letter"
            :aria-pressed="letter.letter === letterInView"
            class="w-full text-center text-12 text-dimmed hover:text-highlighted aria-pressed:font-semibold aria-pressed:text-primary"
            type="button"
            @click="showPosition(letter.position)"
          >
            {{ letter.letter }}
          </button>
        </nav>
      </template>
    </div>
    <footer
      v-if="since !== undefined && keysState.status === 'success'"
      class="flex shrink-0 items-center gap-3 border-t border-default px-3 py-1.5 text-12 text-dimmed"
    >
      <span class="min-w-0 flex-1 truncate">
        Since {{ since }}, {{ formatNumber(keysState.data.length) }} of the {{ tab?.noun }} changed
      </span>
      <span
        v-for="difference in LEGEND"
        :key="difference"
        class="flex items-center gap-1.5"
        :class="DIFFERENCE_MARKS[difference].textColor"
      >
        <span class="size-1.5 rounded-full bg-current" />
        {{ DIFFERENCE_MARKS[difference].label }}
      </span>
    </footer>
  </div>
</template>
