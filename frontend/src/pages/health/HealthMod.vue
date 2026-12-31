<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { groupBy, sortBy } from "es-toolkit";
import { computed, shallowRef } from "vue";

import ModAvatar from "@/components/ModAvatar.vue";
import ModName from "@/components/ModName.vue";
import PaneSection from "@/components/PaneSection.vue";
import {
  countDiagnostics,
  countDiagnosticsBy,
  describeCount,
  joinSegments,
  list,
  listSiteKeys,
  plural,
  splitSubject,
  toSiteKey,
} from "@/lib/format";
import { topicsQuery } from "@/queries/health";
import { languagesQuery, stateQuery } from "@/queries/workspace";
import { useWorkspaceStore } from "@/stores/workspace";
import type { SentenceSegment } from "@internal/facts/models";
import { CheckKind, type Diagnostic, type Overview } from "@services/health/models";
import { WriteScaffold } from "@services/health/service";
import type { Mod } from "@services/workspace/models";

import HealthDetail from "./HealthDetail.vue";
import HealthLink from "./HealthLink.vue";
import HealthList from "./HealthList.vue";

const {
  mod,
  diagnostics,
  languages,
  overview = undefined,
  log,
  conflicts,
  patches,
  opened = undefined,
} = defineProps<{
  mod: Mod;
  /** The mod's diagnostics, without its languages. */
  diagnostics: Diagnostic[];
  /** The mod's coverage diagnostics, one for each language besides the base one. */
  languages: Diagnostic[];
  overview?: Overview;
  /** The rows of the error log. */
  log: Diagnostic[];
  conflicts: Diagnostic[];
  patches: Diagnostic[];
  opened?: Diagnostic;
}>();
const emit = defineEmits<{
  open: [diagnostic: Diagnostic];
  log: [diagnostic: Diagnostic];
  conflict: [diagnostic: Diagnostic];
  patch: [diagnostic: Diagnostic];
}>();
const filter = defineModel<string>("filter", { default: "" });
const checks = defineModel<string[]>("checks", { default: () => [] });

/** How many databases show before the rest fold behind a button. */
const DATABASES_SHOWN = 5;

const workspace = useWorkspaceStore();
const toast = useToast();
const { data: topics } = useQuery(topicsQuery);
const { data: state } = useQuery(stateQuery);
const { data: installLanguages } = useQuery(() => ({
  ...languagesQuery(state.value?.install.id ?? ""),
  enabled: !!state.value?.install.id,
}));
const allDatabases = shallowRef(false);
const topic = shallowRef<string | number>("");

const subtitle = computed(() => {
  if (mod.disabled) return "Disabled, so it is not checked";
  const judged = overview?.judged ?? [];

  return [
    mod.descriptor.version && `Version ${mod.descriptor.version}`,
    overview &&
      `judged ${judged.length ? `with ${list(judged.map(workspace.originName))}` : "on its own"}`,
  ]
    .filter(Boolean)
    .join(" · ");
});
/** The diagnostic that the mod is made for another game version, or undefined if it is made for this one. */
const outdated = computed(() =>
  patches.find(({ kind, origin }) => kind === CheckKind.KindOtherVersion && origin === mod.id),
);
/** The mod's counts by database, the largest first. */
const databases = computed(() =>
  sortBy(
    Object.entries(overview?.counts ?? {}).flatMap(([database, count]) =>
      count ? [{ count, label: overview?.labels?.[database] || database }] : [],
    ),
    [(database) => -database.count],
  ),
);
const facts = computed(() => [
  ...(overview
    ? [
        { count: overview.files, label: "files" },
        { count: overview.localizations, label: "localization keys" },
      ]
    : []),
  ...databases.value.slice(0, allDatabases.value ? undefined : DATABASES_SHOWN),
]);
const coverage = computed(() =>
  languages.map((language) => {
    const have = Number(language.facts?.have);
    const total = Number(language.facts?.of);
    const name = language.facts?.name ?? "";

    return {
      name,
      label: installLanguages.value?.find((installed) => installed.folder === name)?.label ?? name,
      percent: (have / total) * 100,
      text:
        have === total
          ? `all ${describeCount(total)}`
          : `${describeCount(have)} of ${describeCount(total)}`,
      missing: total - have,
    };
  }),
);
/** The topic tabs' items, "All topics" first and then each topic that has a diagnostic. */
const topicItems = computed(() => {
  const counted = countDiagnosticsBy(diagnostics, (diagnostic) => diagnostic.topic);

  return [
    { label: "All topics", value: "" },
    ...(topics.value ?? [])
      .filter(({ key }) => counted[key])
      .map(({ key, label }) => ({
        label: `${label} ${describeCount(counted[key] ?? 0)}`,
        value: key,
      })),
  ];
});
/** The diagnostics of the picked topic, or all of them if no topic is picked. */
const topicDiagnostics = computed(() =>
  topic.value ? diagnostics.filter((diagnostic) => diagnostic.topic === topic.value) : diagnostics,
);
/** The error log's rows by the site they name. */
const logSites = computed(() => groupBy(log, toSiteKey));
const hits = computed(() => (opened ? listHits(opened) : []));
/** How many lines of the error log are at the open diagnostic's site, repeats included. */
const hitLines = computed(() => countDiagnostics(hits.value));
/** The conflict about the file where another mod defines the open diagnostic's key. */
const related = computed(() => {
  const path = opened?.defined?.[0]?.place.path;

  return path
    ? conflicts.find(
        ({ kind, sites }) =>
          kind === CheckKind.KindRemovedKeys && sites?.some((site) => site.place.path === path),
      )
    : undefined;
});
const relatedSentence = computed((): SentenceSegment[] =>
  related.value
    ? [
        ...splitSubject(related.value),
        { text: ": " },
        ...(related.value.sentence ?? []),
        { text: " Open it in workspace compatibility." },
      ]
    : [],
);

const { mutate: writeScaffold, isLoading: scaffolding } = useMutation({
  mutation: (language: string) => WriteScaffold(mod.id, language),
  onSuccess: (paths) => {
    toast.add({ title: `Wrote ${plural(paths?.length ?? 0, "file")}` });
  },
});

/** listHits returns the error log's rows at the sites of a diagnostic and of its repeats. */
function listHits(diagnostic: Diagnostic): Diagnostic[] {
  return listSiteKeys(diagnostic).flatMap((key) => logSites.value[key] ?? []);
}
</script>

<template>
  <div class="flex h-full min-h-0 min-w-0 flex-col">
    <div class="flex shrink-0 flex-col gap-2.5 px-4 pt-3.5 pb-3">
      <div class="flex items-center gap-3">
        <ModAvatar :mod="mod" size="lg" />
        <span class="flex min-w-0 flex-col">
          <ModName :mod="mod" class="truncate text-16 text-highlighted" />
          <span v-if="subtitle" class="truncate text-11 text-dimmed">{{ subtitle }}</span>
        </span>
      </div>
      <div class="flex flex-wrap items-center gap-1.5 text-12 text-muted">
        <span
          v-for="fact in facts"
          :key="fact.label"
          class="rounded-chip border border-default bg-muted px-2 py-0.5"
        >
          <b class="font-semibold text-highlighted tabular-nums">{{ describeCount(fact.count) }}</b>
          {{ fact.label }}
        </span>
        <UButton
          v-if="!allDatabases && databases.length > DATABASES_SHOWN"
          :label="plural(databases.length - DATABASES_SHOWN, 'more database')"
          variant="ghost"
          color="neutral"
          size="xs"
          @click="allDatabases = true"
        />
      </div>
      <UAlert
        v-if="outdated"
        color="warning"
        variant="subtle"
        icon="i-lucide-calendar-clock"
        :title="`Made for game ${outdated.facts?.supported}; the game is ${outdated.facts?.version}.`"
        description="Health judges the mod against the game install you have, so you may see more problems."
        :actions="[
          {
            label: 'Show the version',
            variant: 'ghost',
            color: 'warning',
            onClick: () => outdated && emit('patch', outdated),
          },
        ]"
        orientation="horizontal"
      />
    </div>
    <UCollapsible
      v-if="coverage.length"
      class="flex shrink-0 flex-col gap-1.5 px-4 pb-3"
      :ui="{ content: 'flex flex-col gap-1.5' }"
    >
      <button
        type="button"
        class="group flex items-center gap-2 self-start text-13 text-highlighted"
      >
        <UIcon
          name="i-lucide-chevron-right"
          class="size-3.5 shrink-0 text-dimmed transition-transform group-data-[state=open]:rotate-90"
        />
        <UIcon name="i-lucide-info" class="size-3.5 shrink-0 text-info" />
        Languages
        <span class="text-dimmed tabular-nums">{{ describeCount(coverage.length) }}</span>
      </button>
      <template #content>
        <div
          v-for="language in coverage"
          :key="language.name"
          class="flex flex-wrap items-center gap-x-2 gap-y-1 ps-11 text-11"
        >
          <span class="w-36 shrink-0 truncate text-toned">{{ language.label }}</span>
          <UProgress :model-value="language.percent" size="xs" color="info" class="w-24 shrink-0" />
          <span class="shrink-0 text-dimmed tabular-nums">{{ language.text }}</span>
          <span class="grow" />
          <UButton
            v-if="language.missing"
            :label="`Write the ${plural(language.missing, `missing ${language.label} key`)}`"
            size="xs"
            :loading="scaffolding"
            @click="writeScaffold(language.name)"
          />
        </div>
      </template>
    </UCollapsible>
    <HealthList
      v-model:filter="filter"
      v-model:checks="checks"
      :diagnostics="topicDiagnostics"
      empty="No problems."
      :opened="opened"
      class="grow"
      @open="emit('open', $event)"
    >
      <template #tabs>
        <UTabs
          v-model="topic"
          :items="topicItems"
          :content="false"
          size="xs"
          variant="pill"
          color="neutral"
          :ui="{ root: 'max-w-full overflow-x-auto', list: 'w-max' }"
        />
      </template>
      <template #trailing="{ diagnostic }">
        <UBadge
          v-if="listHits(diagnostic).length"
          label="in the log"
          color="neutral"
          variant="subtle"
          size="sm"
          class="shrink-0"
        />
      </template>
      <template #detail>
        <HealthDetail v-if="opened" :diagnostic="opened">
          <PaneSection v-if="related" title="Related">
            <HealthLink
              :severity="related.severity"
              :sentence="relatedSentence"
              @open="emit('conflict', related)"
            />
          </PaneSection>
          <PaneSection v-if="hits[0]" title="In the Error Log" :count="hitLines">
            <template #actions>
              <UButton
                label="Show in the log"
                icon="i-lucide-terminal"
                variant="ghost"
                size="xs"
                @click="hits[0] && emit('log', hits[0])"
              />
            </template>
            <p class="font-mono text-11.5 leading-4.5 wrap-anywhere text-toned">
              {{ joinSegments(hits[0].sentence) }}
            </p>
          </PaneSection>
        </HealthDetail>
        <p v-else class="p-4 text-12 text-dimmed">Select a row.</p>
      </template>
    </HealthList>
  </div>
</template>
