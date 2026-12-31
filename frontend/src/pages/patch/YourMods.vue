<!--
  Your mods: what the game's patches changed under each mod. Three panels say
  it for all the mods, a list ranks the mods worst first, and the mod chosen
  shows its renamed names, the game files it replaces and the notes
  that name what it holds.
-->
<script setup lang="ts">
import { computed, shallowRef } from "vue";
import { useMutation, useQuery } from "@pinia/colada";
import { createReusableTemplate } from "@vueuse/core";
import { groupBy, sortBy, sumBy, uniq } from "es-toolkit";

import { compareWithGame } from "@/app/commands";
import OriginChip from "@/components/OriginChip.vue";
import SeverityMeter from "@/components/SeverityMeter.vue";
import SourceLink from "@/components/SourceLink.vue";
import { useSeverities } from "@/components/useSeverities";
import VerdictHead from "@/components/VerdictHead.vue";
import { describeCount, list, plural } from "@/lib/format";
import { reportQuery } from "@/queries/health";
import { patchesQuery, tiesQuery } from "@/queries/patchcenter";
import { stateQuery } from "@/queries/workspace";
import { toDiagnosticPrompt, useAgentStore } from "@/stores/agent";
import { useEditorStore } from "@/stores/editor";
import { useWorkspaceStore } from "@/stores/workspace";
import { CheckKind, type Diagnostic } from "@services/health/models";

import ImpactBlock from "./ImpactBlock.vue";

const PANES = [{ slot: "list", defaultSize: 34, minSize: 20, maxSize: 60 }, { slot: "detail" }];

const agent = useAgentStore();
const workspace = useWorkspaceStore();
const editor = useEditorStore();
const [DefineFix, ShowFix] = createReusableTemplate<{ diagnostic: Diagnostic }>();
const { data: state } = useQuery(stateQuery);
const { findSeverity } = useSeverities();
const { data: patches } = useQuery(() => ({ ...patchesQuery, enabled: workspace.isOpen() }));
const { data: ties } = useQuery(() => ({ ...tiesQuery, enabled: workspace.isOpen() }));
const { data: report } = useQuery(() => ({
  ...reportQuery(workspace.listModIds()),
  enabled: workspace.isOpen(),
}));

/** The game's version, or "" while it is not known, when no mod's own can be compared with it. */
const installed = computed(() => {
  const install = state.value?.install;

  return install && !install.updatedSince ? install.version : "";
});
/** Where every mod's patches end. */
const end = computed(() => installed.value || "the installed version");
/** The versions with known changes, newest first. */
const versions = computed(() =>
  (patches.value ?? []).filter((patch) => patch.known && !patch.beta).map((patch) => patch.version),
);
const chosen = shallowRef("");

/** The mods, each with what the patches changed under it. */
const cards = computed(() => {
  const diagnostics = groupBy(
    report.value?.patch.diagnostics ?? [],
    (diagnostic) => diagnostic.origin,
  );
  const tied = groupBy(ties.value ?? [], (tie) => tie.modId);

  const loaded = workspace.listMods().filter((mod) => !mod.disabled);

  return loaded.map((mod) => {
    const byKind = groupBy(diagnostics[mod.id] ?? [], (diagnostic) => diagnostic.kind ?? "");
    const renamed = byKind[CheckKind.KindPatchRenamed] ?? [];
    const removed = byKind[CheckKind.KindPatchRemoved] ?? [];
    const files = byKind[CheckKind.KindChangedFile] ?? [];
    const definitions = byKind[CheckKind.KindChangedDefinition] ?? [];
    const breaking = (tied[mod.id] ?? []).filter((tie) => tie.breaking);
    const added = (tied[mod.id] ?? []).filter((tie) => tie.new);
    const counts = [
      { word: "renamed", count: renamed.length, color: severityColor(renamed[0]) },
      { word: "removed", count: removed.length, color: severityColor(removed[0]) },
      {
        word: files.length === 1 ? "file" : "files",
        count: files.length,
        color: severityColor(files[0]),
      },
      {
        word: definitions.length === 1 ? "definition" : "definitions",
        count: definitions.length,
        color: severityColor(definitions[0]),
      },
      { word: "breaking", count: breaking.length, color: "error" },
      { word: "new", count: added.length, color: "success" },
    ].filter((row) => row.count);
    // Where the mod's descriptor names another game version than the game's.
    const version = byKind[CheckKind.KindOtherVersion]?.[0]?.sites?.[0];
    // Made for the game's version, as Go judged it, and nothing changed in it.
    const quiet = !!mod.start && mod.judged && !counts.length && !version;

    return { mod, renamed, removed, files, definitions, breaking, added, counts, quiet, version };
  });
});
type Card = (typeof cards.value)[number];

const ranked = computed(() =>
  sortBy(cards.value, [
    (card) => -(card.renamed.length + card.removed.length + card.breaking.length),
    (card) => -(card.files.length + card.definitions.length),
    (card) => -card.added.length,
  ]),
);
/**
 * The list's groups: the user's mods that have something to do, those that
 * have nothing, and the external mods, which are shown and never patched.
 */
const groups = computed(() => {
  const own = ranked.value.filter((card) => !card.mod.external);

  return [
    { title: "", cards: own.filter((card) => !card.quiet) },
    { title: `Made for ${end.value}, nothing to do`, cards: own.filter((card) => card.quiet) },
    {
      title: "External Mods",
      cards: ranked.value.filter((card) => card.mod.external),
    },
  ].filter((group) => group.cards.length);
});
const current = computed(
  () => ranked.value.find((card) => card.mod.id === chosen.value) ?? groups.value[0]?.cards[0],
);
/** The user's own mods, which the panels count. */
const owned = computed(() => cards.value.filter((card) => !card.mod.external));
const keyBlocks = computed(() => [
  { tone: "error", title: "Keys the Game Renamed", diagnostics: current.value?.renamed ?? [] },
  { tone: "error", title: "Keys the Game Removed", diagnostics: current.value?.removed ?? [] },
  {
    tone: "warning",
    title: "Game Definitions Your Mod Overrides",
    diagnostics: current.value?.definitions ?? [],
  },
]);
const tieBlocks = computed(() => [
  {
    tone: "error",
    icon: "i-lucide-triangle-alert",
    title: "Breaking Changes in What It Holds",
    ties: current.value?.breaking ?? [],
  },
  {
    tone: "success",
    icon: "i-lucide-star",
    title: "New Features It Can Use",
    ties: current.value?.added ?? [],
  },
]);
const busiest = computed(() =>
  Math.max(1, ...cards.value.map((card) => sumBy(card.counts, (row) => row.count))),
);
const panels = computed(() => {
  const names = owned.value.flatMap((card) => [...card.renamed, ...card.removed]);
  const withNames = owned.value.filter((card) => card.renamed.length + card.removed.length);
  const withFiles = owned.value.filter((card) => card.files.length + card.definitions.length);
  const fileCount = sumBy(withFiles, (card) => card.files.length);
  const definitionCount = sumBy(withFiles, (card) => card.definitions.length);
  const breaking = sumBy(owned.value, (card) => card.breaking.length);
  const added = sumBy(owned.value, (card) => card.added.length);
  const tieVersions = owned.value.flatMap((card) =>
    [...card.breaking, ...card.added].map((tie) => tie.version),
  );
  const shownNames = uniq(names.map((diagnostic) => diagnostic.key));
  const nameMore = shownNames.length > 2 ? [`${describeCount(shownNames.length - 2)} more`] : [];

  return [
    {
      icon: "i-lucide-tag",
      kicker: "Names the Game Changed",
      color: names.length ? "error" : "success",
      verdict: describeVerdict(
        [
          { count: sumBy(owned.value, (card) => card.renamed.length), word: "renamed" },
          { count: sumBy(owned.value, (card) => card.removed.length), word: "removed" },
        ],
        "Nothing renamed or removed",
      ),
      note: [
        list([...shownNames.slice(0, 2), ...nameMore]),
        list(withNames.map((card) => workspace.originName(card.mod.id))),
        list(uniq(names.map((diagnostic) => diagnostic.facts?.version ?? ""))),
      ]
        .filter(Boolean)
        .join(" · "),
    },
    {
      icon: "i-lucide-file",
      kicker: "Game Files and Definitions Your Mods Replace",
      color: withFiles.length
        ? severityColor(withFiles[0]?.files[0] ?? withFiles[0]?.definitions[0])
        : "success",
      verdict: describeVerdict(
        [
          { count: fileCount, word: fileCount === 1 ? "file changed" : "files changed" },
          {
            count: definitionCount,
            word: definitionCount === 1 ? "definition changed" : "definitions changed",
          },
        ],
        "Nothing changed",
      ),
      note: withFiles
        .map((card) => {
          const count = card.files.length + card.definitions.length;

          return `${workspace.originName(card.mod.id)} ${describeCount(count)}`;
        })
        .join(" · "),
    },
    {
      icon: "i-lucide-newspaper",
      kicker: "Patch Notes About Your Mods",
      color: breaking ? "error" : "success",
      verdict: describeVerdict(
        [
          { count: breaking, word: "breaking", tone: "text-error" },
          { count: added, word: "new", tone: "text-success" },
        ],
        "Nothing names your mods",
      ),
      note: tieVersions.length
        ? `From ${list(uniq(tieVersions))}, naming what your mods write`
        : "",
    },
  ];
});

const { mutate: setBase } = useMutation({
  mutation: ({ modId, base }: { modId: string; base: string }) =>
    workspace.updateMod(workspace.activeId(), modId, { base }),
});

function severityColor(diagnostic: Diagnostic | undefined): string {
  return findSeverity(diagnostic?.severity)?.color ?? "info";
}

/**
 * describeVerdict returns the parts of a panel's headline, one for each count
 * that is not 0. With none, it returns the given words.
 */
function describeVerdict(
  parts: { count: number; word: string; tone?: string }[],
  none: string,
): { text: string; tone?: string }[] {
  const said = parts.filter((part) => part.count);

  return said.length
    ? said.map((part) => ({ text: `${describeCount(part.count)} ${part.word}`, tone: part.tone }))
    : [{ text: none }];
}

function describeRange({ mod }: Card): string {
  const { supportedVersion } = mod.descriptor;
  const isReadable = mod.judged || !installed.value;

  return `${mod.start || (isReadable && supportedVersion) || "no version"} → ${end.value}`;
}

function describeEmpty({ mod }: Card): string {
  if (mod.start) return "Nothing the patches changed is in this mod.";
  if (mod.judged)
    return `PMT knows no patch between ${mod.descriptor.supportedVersion} and ${end.value} yet.`;
  if (!installed.value)
    return "PMT does not know the installed version yet. Start the game once so that PMT can read it.";
  if (mod.external)
    return "This mod names no game version PMT can read, so PMT cannot count the patches for it.";

  return "Pick the version this mod is made for, and PMT shows what the patches changed under it.";
}
</script>

<template>
  <div class="flex min-h-0 flex-col gap-3.5 px-6 py-4">
    <!-- A change under the user's own mod can be handed to the agent. -->
    <DefineFix v-slot="{ diagnostic }">
      <UTooltip
        v-if="agent.current && !current?.mod.external"
        :text="`Fix with ${agent.current.name}`"
      >
        <UButton
          icon="i-lucide-sparkles"
          variant="ghost"
          size="xs"
          square
          class="shrink-0"
          :aria-label="`Fix with ${agent.current.name}`"
          @click="agent.ask(toDiagnosticPrompt(diagnostic))"
        />
      </UTooltip>
    </DefineFix>
    <UEmpty
      v-if="!cards.length"
      icon="i-lucide-layers"
      title="This workspace has no mods"
      size="sm"
      class="m-auto"
    />
    <template v-else>
      <div class="grid shrink-0 grid-cols-[repeat(auto-fit,minmax(17rem,1fr))] gap-3">
        <section
          v-for="panel in panels"
          :key="panel.kicker"
          class="min-w-0 rounded-lg border border-default bg-muted px-4 py-3.5"
        >
          <VerdictHead
            :color="panel.color"
            :icon="panel.icon"
            :kicker="panel.kicker"
            :note="panel.note"
          >
            <template v-for="(part, position) in panel.verdict" :key="position">
              <template v-if="position"> · </template>
              <span :class="part.tone">{{ part.text }}</span>
            </template>
          </VerdictHead>
        </section>
      </div>

      <USplitter
        :items="PANES"
        auto-save-id="pmt.patchCenter.mods"
        class="min-h-0 flex-1 overflow-hidden rounded-lg border border-default"
      >
        <template #list>
          <section
            class="flex h-full w-full flex-col overflow-y-auto border-e border-default bg-muted"
          >
            <div
              class="flex h-9 shrink-0 items-center gap-2 border-b border-default px-3 text-12 font-semibold"
            >
              Mods<span class="text-11 font-normal text-dimmed">{{ cards.length }}</span>
              <span class="grow" />
              <span class="text-11 font-normal text-dimmed">worst first</span>
            </div>
            <template v-for="group in groups" :key="group.title">
              <div
                v-if="group.title"
                class="flex h-7.5 shrink-0 items-center border-b border-default bg-elevated px-3 text-11 text-dimmed"
              >
                {{ group.title }}
              </div>
              <button
                v-for="card in group.cards"
                :key="card.mod.id"
                type="button"
                class="flex shrink-0 flex-col gap-1.5 border-s-2 border-b border-default px-3 py-2.5 text-start hover:bg-accented"
                :class="[
                  card === current ? 'border-s-primary bg-(--accent-soft)' : 'border-s-transparent',
                  card.quiet && 'opacity-70',
                ]"
                @click="chosen = card.mod.id"
              >
                <span class="flex min-w-0 items-center gap-2">
                  <OriginChip :origin="card.mod.id" dot />
                  <span class="min-w-0 truncate text-13 font-semibold text-highlighted">
                    {{ workspace.originName(card.mod.id) }}
                  </span>
                  <span class="grow" />
                  <span class="font-mono text-11.5 whitespace-nowrap text-dimmed">{{
                    describeRange(card)
                  }}</span>
                </span>
                <template v-if="!card.quiet">
                  <SeverityMeter :segments="card.counts" :scale="busiest" />
                  <span class="flex items-center gap-2.5 text-11.5 whitespace-nowrap text-dimmed">
                    <span v-for="row in card.counts" :key="row.word">
                      <b class="font-semibold" :class="`text-${row.color}`">
                        {{ describeCount(row.count) }}
                      </b>
                      {{ row.word }}
                    </span>
                    <span v-if="!card.counts.length" class="truncate" :title="describeEmpty(card)">
                      {{ describeEmpty(card) }}
                    </span>
                  </span>
                </template>
              </button>
            </template>
          </section>
        </template>

        <template #detail>
          <section v-if="current" class="flex h-full min-w-0 grow flex-col bg-(--bg-0)">
            <div
              class="flex h-13 shrink-0 items-center gap-2.5 border-b border-default bg-muted px-4"
            >
              <OriginChip :origin="current.mod.id" dot />
              <span class="min-w-0 truncate text-16">{{
                workspace.originName(current.mod.id)
              }}</span>
              <span class="font-mono text-12 whitespace-nowrap text-dimmed">{{
                describeRange(current)
              }}</span>
              <span class="grow" />
              <UButton
                label="Open in Code"
                icon="i-lucide-code"
                variant="ghost"
                :to="{ name: 'code', params: { id: workspace.activeId() } }"
              />
            </div>
            <!-- An external mod is never patched, and one made for the -->
            <!-- game's version has nothing to pick or mark. -->
            <div
              v-if="!current.mod.external && !(current.mod.judged && current.mod.start === end)"
              class="flex h-10 shrink-0 items-center gap-2 border-b border-default bg-elevated px-4 text-12 text-dimmed"
            >
              <template v-if="!current.mod.judged">
                <span
                  >{{ installed ? "No version given" : "The installed version is not known" }}, so
                  PMT compares from</span
                >
                <USelectMenu
                  :model-value="current.mod.base || undefined"
                  :items="versions"
                  :search-input="false"
                  placeholder="Pick a version"
                  size="xs"
                  class="w-32"
                  @update:model-value="setBase({ modId: current.mod.id, base: `${$event}` })"
                />
              </template>
              <span class="grow" />
              <!-- A quick fix on that line writes the game's version. -->
              <UButton
                v-if="current.version"
                :label="`Set the game version in ${current.version.place.name}`"
                icon="i-lucide-file-pen-line"
                variant="subtle"
                size="sm"
                @click="
                  editor.show(current.version.place, {
                    lineNumber: current.version.line,
                    column: 1,
                  })
                "
              />
            </div>

            <UEmpty
              v-if="!current.counts.length"
              icon="i-lucide-circle-check"
              :title="describeEmpty(current)"
              size="sm"
              class="m-auto"
            />
            <div v-else :key="current.mod.id" class="@container min-h-0 flex-1 overflow-y-auto p-4">
              <!-- The notes' column is there only for a mod that has notes. -->
              <div
                class="grid grid-cols-1 items-start gap-3.5"
                :class="
                  current.breaking.length + current.added.length > 0 &&
                  '@3xl:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)]'
                "
              >
                <div class="flex min-w-0 flex-col gap-3.5">
                  <ImpactBlock
                    v-for="block in keyBlocks"
                    :key="block.title"
                    v-slot="{ row: diagnostic }"
                    :tone="block.tone"
                    icon="i-lucide-tag"
                    :title="block.title"
                    :rows="block.diagnostics"
                  >
                    <div
                      class="flex h-7.5 items-center gap-2.5 border-t border-default px-3 text-12"
                    >
                      <code
                        class="font-mono"
                        :class="
                          diagnostic.facts?.replacement
                            ? 'text-toned line-through decoration-error'
                            : 'text-highlighted'
                        "
                        >{{ diagnostic.key }}</code
                      >
                      <template v-if="diagnostic.facts?.replacement">
                        <UIcon name="i-lucide-arrow-right" class="size-3.5 shrink-0 text-dimmed" />
                        <code class="font-mono text-(--syn-reference)">{{
                          diagnostic.facts.replacement
                        }}</code>
                      </template>
                      <span class="grow" />
                      <span
                        v-if="diagnostic.count > 1"
                        class="text-11 whitespace-nowrap text-dimmed"
                      >
                        +{{ describeCount(diagnostic.count - 1) }} more
                      </span>
                      <SourceLink
                        v-if="diagnostic.sites?.[0]"
                        :place="diagnostic.sites[0].place"
                        :line="diagnostic.sites[0].line"
                        short
                        plain
                        class="max-w-75"
                      />
                      <span class="font-mono text-11 text-dimmed">{{
                        diagnostic.facts?.version
                      }}</span>
                      <ShowFix :diagnostic="diagnostic" />
                    </div>
                  </ImpactBlock>

                  <ImpactBlock
                    v-slot="{ row: file }"
                    tone="warning"
                    icon="i-lucide-file"
                    title="Game Files Your Mod Replaces"
                    :rows="current.files"
                  >
                    <!-- The diagnostic's site is the mod's own file: its path -->
                    <!-- opens it, and the button compares it with the game's. -->
                    <div
                      class="flex h-7.5 items-center gap-2.5 border-t border-default px-3 text-12"
                    >
                      <button
                        type="button"
                        class="min-w-0 truncate font-mono text-highlighted hover:underline"
                        :title="`Open your mod's ${file.key}`"
                        :disabled="!file.sites?.[0]"
                        @click="file.sites?.[0] && editor.show(file.sites[0].place)"
                      >
                        {{ file.key }}
                      </button>
                      <span class="grow" />
                      <UButton
                        v-if="file.sites?.[0]"
                        label="Compare with the game's"
                        icon="i-lucide-git-compare"
                        variant="ghost"
                        size="xs"
                        @click="compareWithGame(file.sites[0].place)"
                      />
                      <span class="font-mono text-11 whitespace-nowrap text-warning">
                        {{ file.facts?.status }} {{ file.facts?.version }}
                      </span>
                      <ShowFix :diagnostic="file" />
                    </div>
                  </ImpactBlock>
                </div>

                <div class="flex min-w-0 flex-col gap-3.5">
                  <ImpactBlock
                    v-for="block in tieBlocks"
                    :key="block.title"
                    v-slot="{ row: tie }"
                    :tone="block.tone"
                    :icon="block.icon"
                    :title="block.title"
                    :rows="block.ties"
                  >
                    <RouterLink
                      :to="{
                        name: 'patch-center',
                        params: { id: workspace.activeId() },
                        query: { patch: tie.version, tab: 'digest', article: tie.id },
                      }"
                      class="flex h-7.5 items-center gap-2.5 border-t border-default px-3 text-12 hover:bg-accented"
                    >
                      <span class="min-w-0 truncate" :class="`text-${block.tone}`">{{
                        tie.title
                      }}</span>
                      <span class="grow" />
                      <span class="text-11 whitespace-nowrap text-dimmed">
                        {{ plural(tie.count, "file or use", "files and uses") }}
                      </span>
                      <span class="font-mono text-11 text-dimmed">{{ tie.version }}</span>
                    </RouterLink>
                  </ImpactBlock>
                </div>
              </div>
            </div>
          </section>
        </template>
      </USplitter>
    </template>
  </div>
</template>
