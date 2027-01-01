<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { keyBy, sortBy, uniqBy } from "es-toolkit";
import { computed, onActivated } from "vue";
import { useRouter, type RouteLocationRaw } from "vue-router";

import { findCommand, LAUNCHES } from "@/app/commands";
import { homeRoute, listShownTools, PAGES } from "@/app/pages";
import DiagnosticRow from "@/components/DiagnosticRow.vue";
import FactText from "@/components/FactText.vue";
import InstallVersion from "@/components/InstallVersion.vue";
import LaunchButton from "@/components/LaunchButton.vue";
import ModAvatar from "@/components/ModAvatar.vue";
import ModList from "@/components/ModList.vue";
import ModName from "@/components/ModName.vue";
import ProblemCount from "@/components/ProblemCount.vue";
import TipStrip from "@/components/TipStrip.vue";
import { useSeverities } from "@/components/useSeverities";
import { nameOf } from "@/lib/file";
import { describeError, describeTime, joinSegments, list, plural } from "@/lib/format";
import { listModChecks } from "@/lib/report";
import { layoutQuery } from "@/queries/app";
import { errorLogQuery, reportQuery } from "@/queries/health";
import { isItemId, openChangeNotes } from "@/queries/publish";
import { placeQuery } from "@/queries/workspace";
import { useEditorStore, type Layout } from "@/stores/editor";
import { gameIcon, useSettingsStore } from "@/stores/settings";
import { useWindowsStore } from "@/stores/windows";
import { useWorkspaceStore } from "@/stores/workspace";
import { Severity, type SentenceSegment } from "@internal/facts/models";
import type { LayoutPart } from "@services/app/models";
import type { Diagnostic } from "@services/health/models";
import type { Mod, Place } from "@services/workspace/models";

import RecentFile from "./RecentFile.vue";

const { id } = defineProps<{ id: string }>();

interface RecentFileRow {
  key: string;
  path: string;
  line?: number;
}

/** A row of Problems, and where a press on it leads. */
interface LinkedDiagnostic {
  key: string;
  severity: string;
  sentence: SentenceSegment[];
  detail?: string;
  to: RouteLocationRaw;
}

const FILES_SHOWN = 5;
const DIAGNOSTICS_SHOWN = 3;
const NAMES_SHOWN = 3;
const UPDATES_SHOWN = 5;
const NEW_COMMANDS = ["file.new", "mod.create"].flatMap((command) => findCommand(command) ?? []);
const BOX = "flex flex-col divide-y divide-default rounded-lg border border-default bg-muted";
const HEADING = "text-13 font-semibold text-toned";

const router = useRouter();
const workspace = useWorkspaceStore();
const windows = useWindowsStore();
const editor = useEditorStore();
const settings = useSettingsStore();
const { severities, findSeverity } = useSeverities();

const row = computed(() => workspace.active());
const hasFailed = computed(() => workspace.failure?.id === id);
const mods = computed(() => workspace.listMods());
const ownMods = computed(() => workspace.listOwnMods());
/** The user's own mods that the game loads, which alone are checked. */
const checkedMods = computed(() => ownMods.value.filter((mod) => !mod.disabled));

const newItems = computed(() =>
  NEW_COMMANDS.map((command) => ({ ...command, disabled: !command.when() })),
);

const { data: layout, refetch: refetchLayout } = useQuery(layoutQuery);
/** What Code had open when the workspace was last left, until it has shown a file again. */
const left = computed(() => (layout.value?.left.file ? layout.value.left : undefined));
/** The files that were open then, or that are open now in any app window. */
const tabbed = computed(() =>
  uniqBy(
    (left.value ? [left.value] : Object.values(layout.value?.parts ?? {})).flatMap(listTabbed),
    ({ key }) => key,
  ),
);
/** The file that Code was left at, then each file by when it was last shown. */
const files = computed(() => {
  const active = tabbed.value.filter(({ path }) => path === left.value?.file);
  const recent = editor
    .listRecent()
    .map(({ foldedPath: key, path }) => findTabbed(key) ?? { key, path });

  return uniqBy([...active, ...recent, ...tabbed.value], ({ key }) => key);
});
const first = computed(() => files.value.at(0));
const rest = computed(() => files.value.slice(1));
const { data: firstPlace } = useQuery(() => ({
  ...placeQuery(first.value?.path ?? ""),
  enabled: !!first.value && workspace.isOpen(),
}));
const isFirstTabbed = computed(() => !!findTabbed(first.value?.key));
/** How many files are open beside the first one, or 0 where it is not open itself. */
const others = computed(() => (isFirstTabbed.value ? tabbed.value.length - 1 : 0));
/** Whether the button opens a file: one that is gone may be open still, with unsaved text. */
const opensFirst = computed(() => {
  if (!firstPlace.value?.missing) return !!firstPlace.value;

  return left.value ? others.value > 0 : isFirstTabbed.value;
});
const firstNote = computed(() => {
  if (!firstPlace.value) return "";
  const place = firstPlace.value.missing
    ? "File not found"
    : workspace.describeFolder(firstPlace.value);
  if (!others.value) return place;
  const more = `${plural(others.value, "more file")} open`;

  return left.value ? `${place}. Code had ${more}` : `${place}. ${more}`;
});

const {
  data: report,
  error,
  refresh: refreshReport,
} = useQuery(() => ({
  ...reportQuery(workspace.listModIds()),
  enabled: workspace.isOpen(),
}));
const modChecks = computed(() => (report.value ? listModChecks(report.value) : {}));
/** What the game's patches changed under the user's own mods. */
const patched = computed(() =>
  (report.value?.patch.diagnostics ?? []).filter(({ origin }) =>
    checkedMods.value.some((mod) => mod.id === origin),
  ),
);

const updatedMods = computed(() => mods.value.filter((mod) => mod.updated && !mod.disabled));
const gameNote = computed(() => {
  if (!checkedMods.value.length) return "";
  if (!report.value) return error.value ? "" : "Checking what your mods use…";
  const [change] = patched.value;

  return change
    ? `${change.label}: ${nameMods(patched.value.map(({ origin }) => origin))}`
    : "Nothing that your mods use has changed";
});

const missing = computed(listMissing);
const diagnostics = computed(listDiagnostics);
/** What stands under Problems until the mods are checked, and where no diagnostic is found. */
const checkNote = computed(() => {
  if (report.value) return diagnostics.value.length ? "" : "No errors in your own mods";
  if (hasFailed.value) return "Not checked, since the workspace did not open";

  return error.value ? describeError(error.value) : "Checking the mods…";
});

const rows = computed(() =>
  mods.value.map((mod) => ({ id: mod.id, name: workspace.nameMod(mod), mod })),
);
const otherVersions = computed(
  () => mods.value.filter((mod) => mod.otherVersion && !mod.disabled).length,
);

const opensOn = computed(() => (row.value ? homeRoute(row.value.record).name : "home"));
/** The page the workspace can open on instead, or undefined where Visible Pages hides it. */
const otherPage = computed(() => {
  const hidden = row.value && settings.valueIn(row.value.record, "appearance.hiddenPages");
  const other = opensOn.value === "home" ? "code" : "home";

  return listShownTools(hidden).find((page) => page === other);
});

const { data: errorLog, refresh: refreshLog } = useQuery(() => ({
  ...errorLogQuery,
  enabled: workspace.isOpen(),
}));
const lastRun = computed(() => {
  const time = describeTime(errorLog.value?.writtenAt ?? "");
  if (!time || !checkedMods.value.length) return "";
  const unloaded = checkedMods.value.filter((mod) => errorLog.value?.unloaded?.includes(mod.id));

  return unloaded.length
    ? `The game last ran ${time}, without ${nameMods(unloaded.map((mod) => mod.id))}.`
    : `The game last ran ${time}, with your mods.`;
});

// The page stays mounted behind the others, so it loads again each time it is shown.
onActivated(() => {
  // No event tells that a caret moved to another line.
  void refetchLayout();
  if (!workspace.isOpen()) return;
  void refreshReport();
  void refreshLog();
});

/** Lists the files of a part's tabs, each with the line its caret was at. */
function listTabbed(part: LayoutPart | undefined): RecentFileRow[] {
  const columns = (part?.groups as Layout | null)?.rows.flatMap((line) => line.columns) ?? [];

  return columns
    .flatMap((group) => group.tabs)
    .flatMap(({ key, line }) => {
      const path = part?.paths?.[key];

      return path ? [{ key, path, line }] : [];
    });
}

function findTabbed(key: string | undefined): RecentFileRow | undefined {
  return tabbed.value.find((file) => file.key === key);
}

/** Opens the first file, with the others that Code had open when the workspace was last left. */
async function openFirst(place: Place): Promise<void> {
  const part = left.value;
  if (!part) return editor.show(place);
  await windows.showCode();
  windows.ask(windows.findHolder("code"), { type: "tabs-handed", part, skipsMissing: true });
}

function openFile(place: Place, line?: number): void {
  // Code has the caret of a file that is open.
  editor.show(place, left.value && line ? { lineNumber: line, column: 1 } : undefined);
}

function toModRoute(modId: string): RouteLocationRaw {
  return { name: "load-order", params: { id }, query: { mod: modId } };
}

function nameMods(ids: string[]): string {
  const names = [...new Set(ids)].map(workspace.originName);
  const more = names.length - NAMES_SHOWN;

  return list(more > 0 ? [...names.slice(0, NAMES_SHOWN), `${more} more`] : names);
}

function listMissing(): LinkedDiagnostic[] {
  return mods.value
    .filter((mod) => mod.broken)
    .map((mod) => ({
      key: `missing ${mod.id}`,
      severity: Severity.SeverityError,
      sentence: [
        { text: "The folder of " },
        { text: workspace.nameMod(mod), style: "mod" },
        { text: " was not found" },
      ],
      detail: mod.dir,
      to: toModRoute(mod.id),
    }));
}

/** Lists the worst diagnostics to fix in the user's own mods, each with its row in Health. */
function listDiagnostics(): LinkedDiagnostic[] {
  const groups = keyBy(report.value?.mods ?? [], (group) => group.mod);
  const conflicts = (report.value?.conflicts.diagnostics ?? [])
    .map((diagnostic, index) => ({ diagnostic, query: { view: "conflicts", row: `${index}` } }))
    .filter(({ diagnostic }) => checkedMods.value.some((mod) => concerns(diagnostic, mod)));
  const own = checkedMods.value.flatMap((mod) =>
    (groups[mod.id]?.diagnostics ?? []).map((diagnostic, index) => ({
      diagnostic,
      query: { view: "mod", mod: mod.id, row: `${index}` },
    })),
  );
  const ranks = (severities.value ?? []).map(({ key }) => key);
  const worst = sortBy(
    [...conflicts, ...own].filter(({ diagnostic }) => findSeverity(diagnostic.severity)?.fix),
    [({ diagnostic }) => ranks.indexOf(diagnostic.severity)],
  );

  return worst.slice(0, DIAGNOSTICS_SHOWN).map(({ diagnostic, query }) => ({
    key: Object.values(query).join(" "),
    severity: diagnostic.severity,
    sentence: diagnostic.sentence ?? [],
    detail: diagnostic.detail,
    to: { name: "health", params: { id }, query },
  }));
}

function concerns({ origin, mods: concerned }: Diagnostic, mod: Mod): boolean {
  return origin === mod.id || !!concerned?.includes(mod.id);
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <!-- The scrollbar keeps its room, so the page does not move as its rows come. -->
    <div
      class="@container flex min-h-0 grow [scrollbar-gutter:stable] justify-center overflow-y-auto px-6 pt-8 pb-5"
    >
      <div v-if="row" class="flex min-h-full w-280 max-w-full flex-col gap-7 self-start">
        <header class="flex items-center gap-4">
          <img
            v-if="row.game"
            :src="gameIcon(row.game.id)"
            :alt="row.game.name"
            class="size-10 object-contain"
          />
          <div class="flex min-w-0 grow flex-col gap-0.5">
            <h1 class="truncate text-20">{{ row.record.name }}</h1>
            <p class="text-13 text-dimmed">
              {{ row.game?.name }} <InstallVersion :install="row.install" />
            </p>
          </div>
          <UDropdownMenu :items="newItems" :content="{ align: 'end' }">
            <UButton label="New" icon="i-lucide-plus" size="md" />
          </UDropdownMenu>
          <UButton
            label="Open a file"
            icon="i-lucide-file-search"
            size="md"
            :disabled="!workspace.isOpen()"
            @click="findCommand('editor.goToFile')?.onSelect?.()"
          />
          <LaunchButton :launches="LAUNCHES" label="Launch" size="md" color="neutral" />
        </header>

        <div
          v-if="hasFailed"
          class="flex items-start gap-2 rounded-lg border border-error/40 px-4 py-3 text-13 text-error"
        >
          <UIcon name="i-lucide-circle-alert" class="mt-0.5 size-4 shrink-0" />
          <span class="min-w-0 grow whitespace-pre-wrap">{{ workspace.failure?.reason }}</span>
          <UButton label="Try again" @click="workspace.open(id)" />
        </div>

        <div class="grid items-start gap-x-11 gap-y-7 @3xl:grid-cols-[minmax(0,1fr)_21.5rem]">
          <div class="flex min-w-0 flex-col gap-7">
            <section class="flex flex-col gap-2">
              <h2 :class="HEADING">Recent Files</h2>
              <div :class="BOX">
                <div v-if="first" class="flex items-center gap-4 px-4 py-3.5">
                  <UIcon name="i-lucide-file-code" class="size-4 shrink-0 text-dimmed" />
                  <div class="flex min-w-0 grow flex-col gap-0.5">
                    <span class="truncate text-14 font-semibold"
                      >{{ nameOf(first.path)
                      }}<template v-if="first.line">, line {{ first.line }}</template></span
                    >
                    <span
                      class="h-4.5 truncate text-12"
                      :class="firstPlace?.missing ? 'text-error' : 'text-dimmed'"
                      >{{ firstNote }}</span
                    >
                  </div>
                  <UButton
                    label="Open in Code"
                    color="primary"
                    variant="solid"
                    size="md"
                    :disabled="!opensFirst"
                    @click="firstPlace && openFirst(firstPlace)"
                  />
                </div>
                <div v-if="rest.length" class="flex flex-col p-1.5">
                  <RecentFile
                    v-for="file in rest.slice(0, FILES_SHOWN)"
                    :key="file.key"
                    :path="file.path"
                    @open="openFile($event, file.line)"
                  />
                </div>
                <p v-if="!first" class="px-4 py-3.5 text-13 text-dimmed">
                  Files you open show here.
                </p>
              </div>
            </section>

            <section v-if="row.record.closed" class="flex flex-col gap-2">
              <h2 :class="HEADING">
                Updates
                <span class="ms-1 font-normal text-dimmed"
                  >since {{ describeTime(row.record.closed.at, ", ") }}</span
                >
              </h2>
              <div :class="BOX">
                <div v-if="row.updatedFrom" class="flex items-center gap-3.5 px-4 py-2.5">
                  <img
                    v-if="row.game"
                    :src="gameIcon(row.game.id)"
                    :alt="row.game.name"
                    class="size-5 object-contain"
                  />
                  <div class="flex min-w-0 grow flex-col gap-px">
                    <span class="text-13 font-medium"
                      >{{ row.game?.name }} was updated from {{ row.updatedFrom
                      }}<template v-if="!row.install.updatedSince">
                        to {{ row.install.version }}</template
                      ></span
                    >
                    <span v-if="gameNote" class="truncate text-12 text-dimmed">{{ gameNote }}</span>
                  </div>
                  <UButton
                    label="Open Patch Center"
                    :to="{ name: 'patch-center', params: { id } }"
                  />
                </div>
                <div
                  v-for="mod in updatedMods.slice(0, UPDATES_SHOWN)"
                  :key="mod.id"
                  class="flex h-10 items-center gap-3 px-4 text-13"
                >
                  <ModAvatar :mod="mod" size="xs" />
                  <ModName :mod="mod" class="truncate font-medium" />
                  <span class="shrink-0 text-12 text-dimmed">{{
                    describeTime(mod.updatedAt, ", ")
                  }}</span>
                  <UButton
                    v-if="isItemId(mod.itemId)"
                    label="Change notes"
                    variant="link"
                    color="secondary"
                    class="ms-auto shrink-0 pe-0"
                    @click="openChangeNotes(mod.itemId)"
                  />
                </div>
                <p v-if="updatedMods.length > UPDATES_SHOWN" class="px-4 py-2 text-12 text-dimmed">
                  {{ plural(updatedMods.length - UPDATES_SHOWN, "more mod") }} marked Updated in the
                  list
                </p>
                <p
                  v-if="!row.updatedFrom && !updatedMods.length"
                  class="px-4 py-2.5 text-13 text-dimmed"
                >
                  No updates
                </p>
              </div>
            </section>

            <section class="flex flex-col gap-2">
              <div class="flex items-center justify-between">
                <h2 :class="HEADING">Problems</h2>
                <UButton
                  label="Open Health"
                  variant="link"
                  color="secondary"
                  class="p-0"
                  :to="{ name: 'health', params: { id } }"
                />
              </div>
              <div :class="BOX" class="overflow-hidden">
                <DiagnosticRow
                  v-for="diagnostic in [...missing, ...diagnostics]"
                  :key="diagnostic.key"
                  :severity="diagnostic.severity"
                  :sentence="joinSegments(diagnostic.sentence)"
                  :detail="diagnostic.detail"
                  @open="router.push(diagnostic.to)"
                >
                  <template #sentence><FactText :segments="diagnostic.sentence" /></template>
                </DiagnosticRow>
                <p v-if="checkNote" class="px-4 py-2.5 text-13 text-dimmed">{{ checkNote }}</p>
              </div>
            </section>
          </div>

          <section class="flex flex-col gap-2">
            <h2 :class="HEADING">
              Mods
              <span class="ms-1 font-normal text-dimmed"
                >{{ mods.length }}<template v-if="mods.length > 1">, in load order</template></span
              >
            </h2>
            <div class="overflow-hidden rounded-lg border border-default">
              <ModList
                v-if="mods.length"
                :model-value="rows"
                picked=""
                columns="minmax(0, 6rem)"
                disabled
                @update:picked="router.push(toModRoute($event))"
              >
                <template #header><span /></template>
                <template #cells="{ row: { mod } }">
                  <span class="flex justify-end truncate text-12">
                    <span v-if="mod.broken" class="text-error">Not found</span>
                    <span v-else-if="mod.disabled" class="text-dimmed">Disabled</span>
                    <ProblemCount
                      v-else-if="!mod.external && modChecks[mod.id]?.length"
                      :checks="modChecks[mod.id]"
                    />
                    <UBadge v-else-if="mod.updated" label="Updated" color="success" />
                    <span v-else-if="mod.otherVersion" class="truncate text-warning">{{
                      mod.descriptor.supportedVersion
                    }}</span>
                  </span>
                </template>
              </ModList>
              <div v-else class="flex items-center gap-3 px-4 py-3 text-13 text-dimmed">
                <span class="grow">No mods yet</span>
                <UButton
                  label="Add mods"
                  icon="i-lucide-plus"
                  :disabled="!workspace.isOpen()"
                  @click="findCommand('mod.add')?.onSelect?.()"
                />
              </div>
            </div>
            <p v-if="otherVersions" class="text-12 text-dimmed">
              {{ otherVersions }} made for another version of the game
            </p>
          </section>
        </div>

        <footer
          class="mt-auto flex items-center justify-between border-t border-default pt-3 text-12 text-dimmed"
        >
          This workspace opens on {{ PAGES[opensOn].title }}
          <UButton
            v-if="otherPage"
            :label="otherPage === 'code' ? 'Open it in Code instead' : 'Open it on Home instead'"
            variant="ghost"
            @click="settings.write('general.opensOn', otherPage, id)"
          />
        </footer>
      </div>
    </div>
    <TipStrip>
      <b>Launch</b> starts the game with the mods of this workspace, in this order. {{ lastRun }}
    </TipStrip>
  </div>
</template>
