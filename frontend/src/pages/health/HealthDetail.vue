<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { groupBy, isEqual, maxBy, sumBy } from "es-toolkit";
import { computed, shallowRef } from "vue";

import { compareWithGame } from "@/app/commands";
import CompareView from "@/components/CompareView.vue";
import FactText from "@/components/FactText.vue";
import ModTitle from "@/components/ModTitle.vue";
import PaneSection from "@/components/PaneSection.vue";
import SourceLink from "@/components/SourceLink.vue";
import { useSeverities } from "@/components/useSeverities";
import { describeCount, describeError, matchQuery, plural } from "@/lib/format";
import { findLanguage } from "@/lib/language";
import { checksQuery, comparedQuery, readersQuery, snippetsQuery } from "@/queries/health";
import { toDiagnosticPrompt, useAgentStore } from "@/stores/agent";
import { useWorkspaceStore } from "@/stores/workspace";
import type { SentenceSegment } from "@internal/facts/models";
import type { Site } from "@services/workspace/models";
import { CheckKind, type Diagnostic } from "@services/health/models";

import HealthFrame from "./HealthFrame.vue";
import HealthSite, { openSite } from "./HealthSite.vue";

const { diagnostic, order = [] } = defineProps<{
  diagnostic: Diagnostic;
  /** The load order the diagnostic was checked in. */
  order?: string[];
}>();
const emit = defineEmits<{ preview: [order: string[]] }>();
/** Whether the comparison of the two copies is open. */
const comparing = defineModel<boolean>("comparing", { default: false });

/** The kinds of check about a localization key. */
const LOCALIZATION_KINDS: (CheckKind | undefined)[] = [
  CheckKind.KindLocalization,
  CheckKind.KindSharedLocalization,
];
/** How many of the keys still used show before the rest fold behind a button. */
const REFERENCES_SHOWN = 6;

const agent = useAgentStore();
const workspace = useWorkspaceStore();
const { data: checks } = useQuery(checksQuery);
const { findSeverity } = useSeverities();
const mark = computed(() => findSeverity(diagnostic.severity));
const check = computed(() => checks.value?.find((row) => row.code === diagnostic.code));
/** Whether the diagnostic is the use of a key that nothing defines. */
const isMissing = computed(() => diagnostic.kind === CheckKind.KindMissingKey);
/** The line under the title: the key's database, and how often it is used or found. */
const subtitle = computed(() => {
  const { count, database, databaseLabel } = diagnostic;
  const frequency = isMissing.value ? `used ${describeCount(count)} times` : plural(count, "place");

  return [databaseLabel || database, count > 1 ? frequency : ""].filter(Boolean).join(" · ");
});
/** The places drawn as code. The places of the diagnostics folded into it are listed as lines. */
const sites = computed(() => diagnostic.sites ?? []);
/** The file the diagnostic is about, or undefined for a diagnostic of a key. */
const file = computed(() => (diagnostic.isFile ? sites.value[0]?.place : undefined));
const copies = computed(() => sites.value.filter((site) => site.defines?.length));
const places = computed(() => sites.value.filter((site) => !site.defines?.length));
const kept = computed(() => places.value.filter((site) => site.kept));
const ignored = computed(() => places.value.filter((site) => !site.kept));
/** Whether the game uses one of a file's copies. */
const hasKeptCopy = computed(() => copies.value.some((copy) => copy.kept));
/** The folded places grouped by file. */
const others = computed(() =>
  Object.values(groupBy(diagnostic.repeats ?? [], (site) => site.place.path)).map((group) => ({
    file:
      group[0]?.place.path === places.value[0]?.place.path
        ? "this file"
        : (group[0]?.place.relativePath ?? ""),
    sites: group,
  })),
);
/** For a removed-keys diagnostic, the mod's kept file that replaces the game's. */
const replacing = computed(() =>
  diagnostic.kind === CheckKind.KindRemovedKeys ? sites.value.find((site) => site.kept) : undefined,
);
/** Whether the diagnostic suggests a load order other than the current one. */
const reorders = computed(() => !!diagnostic.order?.length && !isEqual(order, diagnostic.order));
/** The sentence that says which mod to move after which, the mods in their colors. */
const reorderSentence = computed((): SentenceSegment[] => [
  { text: "Put " },
  { text: diagnostic.facts?.beaten ?? "", style: "mod" },
  { text: " after " },
  { text: diagnostic.facts?.winner ?? "", style: "mod" },
  { text: "." },
]);

const referencesFilter = shallowRef("");
const allReferences = shallowRef(false);
const references = computed(() =>
  (diagnostic.references ?? []).filter((reference) =>
    matchQuery(referencesFilter.value, reference.key),
  ),
);
const shownReferences = computed(() =>
  allReferences.value || referencesFilter.value
    ? references.value
    : references.value.slice(0, REFERENCES_SHOWN),
);
const mostReferences = computed(
  () => maxBy(diagnostic.references ?? [], ({ count }) => count)?.count ?? 1,
);
const hiddenReferences = computed(() => references.value.slice(shownReferences.value.length));
const hiddenReferenceCount = computed(() => sumBy(hiddenReferences.value, ({ count }) => count));
/** The keys the kept file leaves out that no loaded file refers to. */
const unused = computed(() =>
  (diagnostic.removed ?? []).filter(
    (removed) => !diagnostic.references?.some(({ key }) => key === removed),
  ),
);

const { data: snippets } = useQuery(() => ({
  ...snippetsQuery(places.value),
  enabled: workspace.isOpen() && places.value.length > 0,
}));
const { data: definitions } = useQuery(() => ({
  ...snippetsQuery(diagnostic.defined ?? []),
  enabled: workspace.isOpen() && !!diagnostic.defined?.length,
}));
const { data: readers } = useQuery(() => ({
  ...readersQuery(diagnostic.facts?.key ?? diagnostic.key),
  enabled: workspace.isOpen() && LOCALIZATION_KINDS.includes(diagnostic.kind),
}));

const pair = computed(() => ({ left: sites.value[0], right: sites.value[1] }));
const {
  data: compared,
  error,
  isLoading,
} = useQuery(() => ({
  ...comparedQuery(pair.value),
  enabled: workspace.isOpen() && comparing.value && diagnostic.comparable,
}));

/** describeSite returns the label of one side of the comparison. */
function describeSite(site: Site): string {
  return `${workspace.originName(site.place.origin)} · ${site.place.relativePath}`;
}
</script>

<template>
  <HealthFrame
    :icon="mark?.icon ?? 'i-lucide-info'"
    :label="mark?.label ?? ''"
    :color="mark?.color"
  >
    <template #title>
      <span :title="diagnostic.key" :class="{ 'font-mono': diagnostic.key }">
        <template v-if="file">
          <span class="font-normal text-dimmed"
            ><template
              v-for="(folder, index) in file.folder ? file.folder.split('/') : []"
              :key="index"
              >{{ folder }}/<wbr /></template></span
          >{{ file.name }}
        </template>
        <template v-else-if="diagnostic.key"
          ><template v-for="(piece, at) in diagnostic.key.split(/(?<=_)/)" :key="at"
            >{{ piece }}<wbr /></template
        ></template>
        <template v-else>{{ diagnostic.label || diagnostic.code }}</template>
      </span>
    </template>
    <template #line>
      <span v-if="diagnostic.key" class="whitespace-nowrap text-toned">{{ diagnostic.label }}</span>
      <span v-if="subtitle" class="whitespace-nowrap">· {{ subtitle }}</span>
    </template>
    <template #buttons>
      <UButton
        v-if="diagnostic.comparable"
        label="Compare the two"
        icon="i-lucide-diff"
        @click="comparing = true"
      />
      <UButton
        v-if="replacing"
        label="Compare with the game's copy"
        icon="i-lucide-diff"
        @click="replacing && compareWithGame(replacing.place)"
      />
      <UButton
        v-if="places.length === 1 && !copies.length"
        label="Open in Code"
        icon="i-lucide-code"
        @click="places[0] && openSite(places[0])"
      />
      <UButton
        v-if="agent.current && sites.length"
        :label="`Fix with ${agent.current.name}`"
        icon="i-lucide-sparkles"
        variant="subtle"
        @click="agent.ask(toDiagnosticPrompt(diagnostic))"
      />
    </template>
    <PaneSection title="What's Wrong">
      <p class="max-w-[74ch] text-13 leading-5.5 text-toned">
        <FactText :segments="diagnostic.sentence" />
      </p>
      <p v-if="check?.advice" class="max-w-[74ch] text-12 leading-5 text-dimmed">
        <span class="font-medium text-toned">What to do:</span> {{ check.advice }}
      </p>
      <p v-if="!sites.length" class="text-12 text-dimmed">This diagnostic points at no place.</p>
    </PaneSection>
    <PaneSection
      v-if="diagnostic.why?.length"
      :title="`Why ${diagnostic.facts?.winner}'s Copy Wins`"
    >
      <p class="max-w-[74ch] text-13 leading-5.5 text-toned">
        <FactText :segments="diagnostic.why" />
      </p>
    </PaneSection>
    <PaneSection v-if="reorders" title="A Load Order That Fixes It">
      <template #actions>
        <UButton label="Try this order" @click="emit('preview', diagnostic.order ?? [])" />
      </template>
      <p class="max-w-[74ch] text-13 leading-5.5 text-toned">
        <FactText :segments="reorderSentence" /> The preview shows what else would change hands
        before you keep the order.
      </p>
    </PaneSection>
    <PaneSection
      v-if="diagnostic.defined?.length"
      title="Where It's Defined"
      @open="diagnostic.defined[0] && openSite(diagnostic.defined[0])"
    >
      <HealthSite
        v-for="(site, index) in diagnostic.defined"
        :key="`${site.place.path}:${site.line}`"
        :site="site"
        :snippet="definitions?.[index]"
      />
    </PaneSection>
    <PaneSection
      v-if="places.length === 1"
      :title="isMissing ? `Where It's Used` : 'Where It Is'"
      :count="diagnostic.count > 1 ? diagnostic.count : undefined"
      @open="places[0] && openSite(places[0])"
    >
      <HealthSite
        v-for="site in places"
        :key="site.place.path"
        :site="site"
        :snippet="snippets?.[0]"
      />
      <div
        v-for="group in others"
        :key="group.file"
        class="flex flex-wrap items-center gap-1 text-12 text-dimmed"
      >
        <span class="me-1"
          >Also in {{ group.file }} at {{ group.sites.length === 1 ? "line" : "lines" }}</span
        >
        <button
          v-for="site in group.sites"
          :key="`${site.line}:${site.range.startColumn}`"
          type="button"
          class="rounded-sm bg-elevated px-1.5 font-mono text-11.5 text-toned hover:text-highlighted"
          @click="openSite(site)"
        >
          {{ site.line }}
        </button>
      </div>
    </PaneSection>
    <template v-else-if="kept.length">
      <PaneSection
        :title="kept.length === 1 ? 'The Copy the Game Uses' : 'The Copies the Game Uses'"
        :count="kept.length > 1 ? kept.length : undefined"
        @open="kept[0] && openSite(kept[0])"
      >
        <HealthSite
          v-for="site in kept"
          :key="`${site.place.path}:${site.line}`"
          :site="site"
          :snippet="snippets?.[places.indexOf(site)]"
        />
      </PaneSection>
      <PaneSection
        v-if="ignored.length"
        :title="ignored.length === 1 ? 'The Copy It Ignores' : 'The Copies It Ignores'"
        :count="ignored.length > 1 ? ignored.length : undefined"
        @open="ignored[0] && openSite(ignored[0])"
      >
        <HealthSite
          v-for="site in ignored"
          :key="`${site.place.path}:${site.line}`"
          :site="site"
          :snippet="snippets?.[places.indexOf(site)]"
          ignored
        />
      </PaneSection>
    </template>
    <PaneSection
      v-else-if="places.length"
      title="The Copies"
      :count="places.length"
      @open="places[0] && openSite(places[0])"
    >
      <HealthSite
        v-for="(site, index) in places"
        :key="`${site.place.path}:${site.line}`"
        :site="site"
        :snippet="snippets?.[index]"
      />
    </PaneSection>
    <PaneSection
      v-if="diagnostic.references?.length"
      title="Still Used"
      :count="diagnostic.references.length"
    >
      <template #actions>
        <UInput
          v-model="referencesFilter"
          icon="i-lucide-filter"
          size="xs"
          placeholder="Filter keys"
          class="w-44 font-normal"
        />
      </template>
      <div class="flex flex-col">
        <div
          v-for="reference in shownReferences"
          :key="reference.key"
          class="flex min-h-9.5 items-center gap-3 border-t border-default py-1.5 first:border-t-0"
        >
          <span class="flex min-w-0 grow flex-col items-start">
            <span class="max-w-full truncate font-mono text-12 text-highlighted">{{
              reference.key
            }}</span>
            <span class="flex max-w-full items-center gap-1 text-11 text-dimmed">
              first used in
              <SourceLink :place="reference.first.place" :line="reference.first.line" />
            </span>
          </span>
          <span
            class="flex shrink-0 items-center gap-2 text-12 font-medium text-highlighted tabular-nums"
          >
            <span
              class="h-1 rounded-full bg-error opacity-60"
              :style="{ width: `${Math.max(2, (reference.count / mostReferences) * 40)}px` }"
            />
            {{ plural(reference.count, "use") }}
          </span>
        </div>
        <button
          v-if="hiddenReferences.length"
          type="button"
          class="flex min-h-8 items-center gap-2 border-t border-default text-12 text-dimmed hover:text-highlighted"
          @click="allReferences = true"
        >
          <UIcon name="i-lucide-chevron-down" class="size-3.5" />
          Show {{ describeCount(hiddenReferences.length) }} more, used
          {{ plural(hiddenReferenceCount, "time") }}
        </button>
        <p v-if="!references.length" class="text-12 text-dimmed">No definition matches.</p>
      </div>
    </PaneSection>
    <PaneSection
      v-if="diagnostic.references?.length && unused.length"
      title="The Other Keys It Leaves Out"
      :count="unused.length"
      fold
    >
      <div class="flex flex-wrap gap-x-3 gap-y-0.5 font-mono text-12 text-toned">
        <span v-for="removed in unused" :key="removed">{{ removed }}</span>
      </div>
    </PaneSection>
    <PaneSection
      v-if="copies.length"
      :title="copies.length === 2 ? 'The Two Copies' : 'The Copies'"
      :count="copies.length === 2 ? undefined : copies.length"
    >
      <div class="flex flex-col">
        <button
          v-for="copy in copies"
          :key="copy.place.path"
          type="button"
          class="-mx-2 flex min-h-9.5 items-center gap-2.5 rounded-md border-t border-default px-2 py-1.5 text-start text-12 first:border-t-0 hover:bg-accented"
          :title="`Open ${copy.place.relativePath} in Code`"
          @click="openSite(copy)"
        >
          <ModTitle :origin="copy.place.origin" />
          <span class="shrink-0 text-dimmed"
            >defines {{ describeCount(copy.defines?.length ?? 0) }}</span
          >
          <span class="grow" />
          <span v-if="copy.label" class="truncate text-dimmed">{{ copy.label }}</span>
          <UBadge
            v-if="hasKeptCopy"
            :label="copy.kept ? 'Used' : 'Not used'"
            :color="copy.kept ? 'success' : 'neutral'"
            size="sm"
            class="shrink-0"
          />
        </button>
      </div>
    </PaneSection>
    <PaneSection v-if="readers?.length" title="Where It's Read" :count="readers.length">
      <div class="flex flex-col items-start gap-1">
        <SourceLink
          v-for="(reader, index) in readers"
          :key="`${reader.place.path}:${reader.line}:${index}`"
          :place="reader.place"
          :line="reader.line"
        />
      </div>
    </PaneSection>
    <slot />
    <UModal v-model:open="comparing" title="Compare the Two" :ui="{ content: 'max-w-5xl' }">
      <template #body>
        <UAlert
          v-if="error"
          color="error"
          variant="subtle"
          title="The two definitions could not be read. Open each in Code from the row's menu."
          :description="describeError(error)"
        />
        <CompareView
          v-else-if="compared && pair.left && pair.right"
          :key="`${pair.left.place.foldedPath} ${pair.right.place.foldedPath}`"
          :left="compared.left"
          :right="compared.right"
          :left-path="pair.left.place.path"
          :right-path="pair.right.place.path"
          :language="findLanguage(pair.left.place)"
          :left-label="describeSite(pair.left)"
          :right-label="describeSite(pair.right)"
          class="h-[70vh]"
        />
        <p v-else-if="isLoading" class="text-12 text-dimmed">Reading the two definitions.</p>
      </template>
    </UModal>
  </HealthFrame>
</template>
