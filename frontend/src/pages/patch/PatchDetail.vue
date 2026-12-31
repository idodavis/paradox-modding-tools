<!--
  One version of the game: the wiki's patch notes, the Modding Co-op's digest
  with the mods each article touches, the script keys and data functions it
  changed, and the game files it changed.
-->
<script setup lang="ts">
import { computed, shallowRef, useTemplateRef, watch } from "vue";
import { useQuery } from "@pinia/colada";
import { Browser } from "@wailsio/runtime";
import { groupBy, keyBy } from "es-toolkit";
import { useRoute, useRouter } from "vue-router";

import DocumentView from "@/components/DocumentView.vue";
import FindBox from "@/components/FindBox.vue";
import LexiconList from "@/components/LexiconList.vue";
import OriginChip from "@/components/OriginChip.vue";
import { day, describeCount, MARKS, plural } from "@/lib/format";
import { lexiconDatabasesQuery } from "@/queries/editor";
import { reportQuery } from "@/queries/health";
import { patchesQuery, patchQuery, tiesQuery } from "@/queries/patchcenter";
import { wikiPageQuery } from "@/queries/wiki";
import { stateQuery } from "@/queries/workspace";
import { useWorkspaceStore } from "@/stores/workspace";
import { SymbolKind } from "@internal/engine/lang/models";
import type { Article } from "@internal/engine/patch/models";
import { CheckKind } from "@services/health/models";

const {
  version,
  find = "",
  tab = "",
  article = "",
} = defineProps<{
  version: string;
  find?: string;
  /** The tab asked for. Without one, the first the version has content for. */
  tab?: string;
  /** The id of the digest's article to open at. */
  article?: string;
}>();

/** The groups the digest's articles are drawn in. Plain notes have none. */
const GROUPS: { title: string; has: (article: Article) => boolean }[] = [
  { title: "Breaking Changes", has: (article) => article.breaking },
  { title: "New Features", has: (article) => article.new },
  { title: "", has: (article) => !article.breaking && !article.new },
];
/** The lexicon database of the data functions. Script changes lists the others. */
const DATA_FUNCTIONS = SymbolKind.SymbolDataFunction;
const MODS_SHOWN = 3;

const router = useRouter();
const route = useRoute();
const workspace = useWorkspaceStore();
const { data: state } = useQuery(stateQuery);
const { data: databases } = useQuery(lexiconDatabasesQuery);
const { data: patches } = useQuery(() => ({ ...patchesQuery, enabled: workspace.isOpen() }));
const { data: patch } = useQuery(() => ({ ...patchQuery(version), enabled: workspace.isOpen() }));
const { data: allTies } = useQuery(() => ({ ...tiesQuery, enabled: workspace.isOpen() }));
const { data: report } = useQuery(() => ({
  ...reportQuery(workspace.listModIds()),
  enabled: workspace.isOpen(),
}));
const listed = computed(() => patches.value?.find((row) => row.version === version));
const { data: page } = useQuery(() => ({
  ...wikiPageQuery(listed.value?.title ?? ""),
  enabled: workspace.isOpen() && !!listed.value?.title,
}));

const articles = computed(() => patch.value?.articles ?? []);
const byId = computed(() => keyBy(articles.value, (article) => article.id));
const gameFiles = computed(() => patch.value?.gameFiles ?? []);
/** The mods this version's articles touch, by the article's id. */
const ties = computed(() =>
  groupBy(
    (allTies.value ?? []).filter((tie) => tie.version === version),
    (tie) => tie.id,
  ),
);
/** The mods whose file replaces a game file this version changed. */
const replacing = computed(() =>
  groupBy(
    (report.value?.patch.diagnostics ?? []).filter(
      ({ kind, facts }) => kind === CheckKind.KindChangedFile && facts?.version === version,
    ),
    (diagnostic) => diagnostic.key,
  ),
);
const gameName = computed(() => state.value?.game?.name ?? "");

/** One text to find, which follows the tabs. */
const term = shallowRef(find);
watch(
  () => find,
  (next) => (term.value = next),
);
/** The article whose line of mods is shown whole. */
const opened = shallowRef("");

const scriptDatabases = computed(() =>
  (databases.value ?? []).filter((own) => own.id !== DATA_FUNCTIONS),
);
const dataDatabases = computed(() =>
  (databases.value ?? []).filter((own) => own.id === DATA_FUNCTIONS),
);
const scriptDatabase = shallowRef<string>(SymbolKind.SymbolEffect);
const dataDatabase = shallowRef<string>(DATA_FUNCTIONS);
/** How many of the version's changed keys are data functions, and how many not. */
const changed = computed(() => {
  const functions = dataDatabases.value[0]?.database;
  const changes = patch.value?.dumpChanges ?? [];
  const data = changes.filter((change) => change.database === functions).length;

  return { data, script: changes.length - data };
});
/** The version's tabs. The digest has one only where it has written notes. */
const tabs = computed(() => [
  { label: "Patch Notes", value: "notes" },
  ...(articles.value.length ? [{ label: "Modding Digest", value: "digest" }] : []),
  { label: "Script Changes", value: "script", badge: describeCount(changed.value.script) },
  { label: "Data Types", value: "data", badge: describeCount(changed.value.data) },
  { label: "Game Files", value: "files", badge: describeCount(gameFiles.value.length) },
]);
/** The tab asked for, else the digest, the notes or the script changes. */
const shown = computed(() => {
  if (tabs.value.some((row) => row.value === tab)) return tab;
  if (articles.value.length) return "digest";

  return listed.value?.title ? "notes" : "script";
});
/** The digest as one document: each group's heading, then its articles. */
const digest = computed(() =>
  GROUPS.map(({ title, has }) => {
    const held = articles.value.filter(has);

    return (
      (title && held.length ? `<h1>${title}</h1>` : "") +
      held.map((article) => article.html).join("")
    );
  }).join(""),
);
const fileList = useTemplateRef("fileList");
/** The game file the find is at, by its path. */
const found = shallowRef("");

function showFile(index: number): void {
  found.value = gameFiles.value[index]?.relativePath ?? "";
  fileList.value?.virtualizer?.scrollToIndex(index, { align: "center" });
}

/**
 * isUntied reports whether a breaking or new article names nothing PMT can
 * tie to a mod.
 */
function isUntied(id: string): boolean {
  const article = byId.value[id];

  return (
    !!article &&
    (article.breaking || article.new) &&
    !article.folders?.length &&
    !article.keys?.length
  );
}
</script>

<template>
  <section class="flex min-h-0 min-w-0 grow flex-col bg-(--bg-0)">
    <div class="flex h-13 shrink-0 items-center gap-3 border-b border-default px-6">
      <h1 class="truncate text-16">Update {{ version }}</h1>
      <span v-if="listed?.released" class="text-12 whitespace-nowrap text-dimmed">{{
        listed.released
      }}</span>
      <span v-if="patch?.version" class="min-w-0 truncate text-12 text-dimmed">
        {{ patch.local ? "Compared by PMT" : `Digest by the ${gameName} Modding Co-op, compared` }}
        with {{ patch.base || "nothing before it" }}
      </span>
      <span class="grow" />
      <span v-if="shown === 'notes' && page" class="text-12 whitespace-nowrap text-dimmed">
        Cached {{ day(page.fetchedAt) }}
      </span>
      <UButton
        v-if="page?.url"
        label="Open on the wiki"
        icon="i-lucide-external-link"
        variant="ghost"
        @click="Browser.OpenURL(page.url)"
      />
    </div>
    <div class="flex h-10 shrink-0 items-center gap-3 border-b border-default ps-2.5 pe-6">
      <UTabs
        :model-value="shown"
        :items="tabs"
        :content="false"
        size="sm"
        variant="link"
        @update:model-value="router.replace({ query: { ...route.query, tab: `${$event}` } })"
      />
      <span class="grow" />
      <FindBox
        v-if="shown === 'files' && gameFiles.length"
        v-model:term="term"
        :texts="gameFiles.map((file) => file.relativePath)"
        class="w-72"
        @hit="showFile"
        @close="((term = ''), (found = ''))"
      />
    </div>

    <template v-if="shown === 'notes'">
      <DocumentView
        v-if="page"
        v-model:find="term"
        :html="page.html"
        save-id="patch-notes"
        jump="Modding"
      />
      <UEmpty
        v-else
        icon="i-lucide-newspaper"
        :title="
          listed?.title ? 'Reading the wiki\'s notes' : `The wiki has no notes for ${version}`
        "
        size="sm"
        class="m-auto"
      />
    </template>

    <UEmpty
      v-else-if="!patch?.version"
      icon="i-lucide-circle-help"
      :title="`${version}'s changes aren't known yet`"
      size="sm"
      class="m-auto"
    />

    <DocumentView
      v-else-if="shown === 'digest'"
      v-model:find="term"
      :html="digest"
      :anchor="article"
      save-id="digest"
    >
      <template #entry="{ id }">
        <OriginChip
          v-for="tie in ties[id]?.slice(0, MODS_SHOWN)"
          :key="tie.modId"
          :origin="tie.modId"
          dot
        />
        <span v-if="(ties[id]?.length ?? 0) > MODS_SHOWN" class="text-11 text-toned">
          +{{ (ties[id]?.length ?? 0) - MODS_SHOWN }}
        </span>
        <UTooltip
          v-if="isUntied(id)"
          text="Names no folder or definition, so PMT cannot say which mods it touches"
        >
          <UIcon name="i-lucide-triangle-alert" class="size-3.5 shrink-0 text-warning" />
        </UTooltip>
      </template>
      <template #section="{ id }">
        <div v-if="ties[id]" class="flex flex-wrap items-center gap-1.5 pb-2 text-12 text-dimmed">
          In your mods
          <span
            v-for="tie in opened === id ? ties[id] : ties[id]?.slice(0, MODS_SHOWN)"
            :key="tie.modId"
            class="flex items-center gap-1.5"
          >
            <OriginChip :origin="tie.modId" />
            {{ plural(tie.count, "file or use", "files and uses") }}
          </span>
          <UButton
            v-if="opened !== id && (ties[id]?.length ?? 0) > MODS_SHOWN"
            :label="`+${(ties[id]?.length ?? 0) - MODS_SHOWN}`"
            variant="link"
            size="xs"
            class="p-0"
            @click="opened = id"
          />
        </div>
      </template>
    </DocumentView>

    <LexiconList
      v-else-if="shown === 'script'"
      v-model:database="scriptDatabase"
      v-model:filter="term"
      :databases="scriptDatabases"
      :start="patch.base"
      :end="version"
    />

    <LexiconList
      v-else-if="shown === 'data'"
      v-model:database="dataDatabase"
      v-model:filter="term"
      :databases="dataDatabases"
      :start="patch.base"
      :end="version"
    />

    <UEmpty
      v-else-if="!gameFiles.length"
      icon="i-lucide-file"
      :title="
        patch.local
          ? 'PMT found no game file this version changed'
          : 'This version\'s digest doesn\'t list the game files it changed'
      "
      size="sm"
      class="m-auto"
    />
    <UScrollArea
      v-else
      ref="fileList"
      v-slot="{ item }"
      :items="gameFiles"
      :virtualize="{ estimateSize: 28, skipMeasurement: true }"
      class="min-h-0 flex-1 px-6"
    >
      <div
        class="flex h-7 items-center gap-3 rounded-sm px-2 font-mono text-12 text-toned"
        :class="item.relativePath === found && 'bg-(--accent-soft) ring-1 ring-primary'"
      >
        <span class="w-16 shrink-0 text-11" :class="MARKS[item.status]?.color">{{
          item.status
        }}</span>
        <span class="min-w-0 truncate" :title="item.relativePath">{{ item.relativePath }}</span>
        <OriginChip
          v-for="{ origin } in replacing[item.relativePath]"
          :key="origin"
          :origin="origin"
          dot
        />
      </div>
    </UScrollArea>
  </section>
</template>
