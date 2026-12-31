<script setup lang="ts">
import type { DropdownMenuItem, ToastProps } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { useEventBus, useIntervalFn } from "@vueuse/core";
import { keyBy } from "es-toolkit";
import { computed, shallowRef, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import * as app from "@services/app/service";
import { JobKind, type Job, type Release } from "@services/app/models";
import * as wikiApi from "@services/wiki/service";
import DocumentView from "@/components/DocumentView.vue";
import HowModWorks from "@/components/HowModWorks.vue";
import ScriptDocsGuide from "@/components/ScriptDocsGuide.vue";
import { STATUS_ITEM } from "@/components/StatusFacts.vue";
import TermInfo from "@/components/TermInfo.vue";
import { confirm, copyText } from "@/lib/feedback";
import { day, installLine, toSentence } from "@/lib/format";
import { saveUnsaved } from "@/pages/code/editor/models";
import {
  configErrorQuery,
  crashedQuery,
  jobsQuery,
  noticesQuery,
  releasesQuery,
  updateQuery,
  versionQuery,
} from "@/queries/app";
import { severitiesQuery } from "@/queries/health";
import { shellVariablesQuery } from "@/queries/terminal";
import { stateQuery, useRescan } from "@/queries/workspace";
import { describeLimit, useAgentStore } from "@/stores/agent";
import { useCompletionStore } from "@/stores/completion";
import { useEditorStore } from "@/stores/editor";
import { useSettingsStore } from "@/stores/settings";
import { useUploadStore } from "@/stores/uploads";
import { COMMAND_BUS, useWindowsStore } from "@/stores/windows";

import LICENSE from "../../../LICENSE?raw";
import NOTICE from "../../../NOTICE?raw";
import { LAUNCHES } from "./commands";
import { isWorkspacePage, PAGES, PANE_HELP, TERMS, type Page } from "./pages";
import { IS_MAIN_WINDOW, THIS_WINDOW } from "./windows";

const route = useRoute();
const router = useRouter();
const toast = useToast();
const windows = useWindowsStore();
const agent = useAgentStore();
const completion = useCompletionStore();
const editor = useEditorStore();
const settings = useSettingsStore();
const uploads = useUploadStore();

const page = computed<Page | undefined>(() => (route.name ? PAGES[route.name] : undefined));
// A workspace page's help is followed by the agent pane's.
const hasPane = computed(() => !!route.name && isWorkspacePage(route.name));
const sections = computed(() => [...(page.value?.help ?? []), ...(hasPane.value ? PANE_HELP : [])]);
// The Help dialog opens on the help.open command, from the top bar's gear menu, F1 or the palette.
const helping = shallowRef(false);
const explaining = shallowRef(false);
// the one guide to the game's documentation: nested in another dialog, Reka's layers update each other without end
const guiding = shallowRef(false);
const licensing = shallowRef(false);
const commandBus = useEventBus(COMMAND_BUS);
commandBus.on((command) => {
  if (command === "help.open") helping.value = true;
  if (command === "help.howModWorks") explaining.value = true;
  if (command === "docs.guide") guiding.value = true;
  if (command === "help.licenses") licensing.value = true;
});
const { data: notices } = useQuery(() => ({ ...noticesQuery, enabled: licensing.value }));
const hasShells = computed(() => route.name === "code");
const { data: shellVariables } = useQuery(() => ({
  ...shellVariablesQuery,
  enabled: helping.value && hasShells.value,
}));
const { mutate: rescan } = useRescan();
const installMenu = computed<DropdownMenuItem[]>(() => [
  {
    label: "Rescan the install",
    icon: "i-lucide-refresh-cw",
    onSelect: () => state.value && rescan(state.value.install.id),
  },
  {
    label: "How to get the game's documentation",
    icon: "i-lucide-book-open",
    onSelect: () => (guiding.value = true),
  },
]);
const hasTips = computed(() => settings.isOn("general.tips"));
const tipsMenu = computed<DropdownMenuItem[][]>(() => [
  [
    {
      label: "Tips",
      type: "checkbox",
      checked: hasTips.value,
      onUpdateChecked: (checked) => settings.write("general.tips", String(checked)),
    },
  ],
  [
    { label: "Help", icon: "i-lucide-circle-help", onSelect: () => (helping.value = true) },
    {
      label: "How a mod works",
      icon: "i-lucide-layers",
      onSelect: () => (explaining.value = true),
    },
  ],
]);
const agentDot = computed(() => {
  if (!agent.active) return "";
  if (agent.isWaiting(agent.active)) return "bg-warning";

  return agent.active.state === "running" ? "animate-pulse bg-primary" : "bg-success";
});
const { data: state } = useQuery(stateQuery);
const { data: version } = useQuery(versionQuery);
// Only the main window checks for updates, at launch and then every six hours, as GitHub allows few requests an hour.
const CHECK_INTERVAL = 6 * 3_600_000;
const {
  data: update,
  error: checkError,
  refetch: checkUpdate,
  isLoading: checking,
} = useQuery({ ...updateQuery, staleTime: CHECK_INTERVAL, enabled: IS_MAIN_WINDOW });
if (IS_MAIN_WINDOW) useIntervalFn(() => void checkUpdate(), CHECK_INTERVAL);
const {
  data: releases,
  error: listError,
  refetch: refetchReleases,
} = useQuery({ ...releasesQuery, enabled: false });
const releasesById = computed(() => keyBy(releases.value ?? [], (release) => release.id));
const { data: crashed } = useQuery(crashedQuery);
const { data: configError } = useQuery(configErrorQuery);
const { data: severities } = useQuery(severitiesQuery);
const terms = computed(() => [
  ...TERMS,
  ...(severities.value ?? []).map(({ key, sentence }) => ({ term: key, meaning: sentence })),
]);
const isListingReleases = shallowRef(false);
const isDownloaded = shallowRef(false);
const { mutate: restart } = useMutation({
  mutation: async () => {
    if (!(await saveUnsaved("Restarting PMT"))) return;
    if (!(await uploads.confirmStop("Restarting PMT", "Stop it and restart"))) return;
    await app.RestartToInstall();
  },
});
/** Downloads the given release, or the update for "", and restarts into it. */
const { mutate: install } = useMutation({
  mutation: (target: string) => (target ? app.InstallRelease(target) : app.ApplyUpdate()),
  onSuccess: () => {
    isDownloaded.value = true;
    isListingReleases.value = false;
    restart();
  },
});

/**
 * Installs a release. It asks first for an older one, which can leave the user's settings unread
 * and keeps the running version from being offered until a newer one is out.
 */
async function installVersion(release: Release): Promise<void> {
  const target = release.version;
  if (!release.older) {
    install(target);

    return;
  }

  const confirmed = await confirm.open({
    title: `Install ${target}?`,
    body:
      `PMT restarts into ${target}. Your settings and workspaces stay. If ${target} cannot read them, it starts empty ` +
      `and leaves them alone until you update again. Update passes ${version.value} by until a newer version is out.`,
    confirm: `Install ${target}`,
  });
  if (confirmed) install(target);
}

const { mutate: copyDiagnostics } = useMutation({
  mutation: async () =>
    copyText(
      await app.BuildDiagnostics(),
      "Diagnostics",
      "Paste them into a bug report on GitHub.",
    ),
});

/** What the status bar says of a kind of job that failed. */
const FAILURES: Partial<Record<JobKind, string>> = {
  [JobKind.JobScan]: "Workspace not opened",
  [JobKind.JobWiki]: "Wiki not fetched",
  [JobKind.JobGit]: "Git failed",
  [JobKind.JobDigest]: "Digest not fetched",
  [JobKind.JobRelease]: "Release not downloaded",
  [JobKind.JobUpload]: "Upload failed",
};
const { data: jobs } = useQuery(jobsQuery);
const failed = computed(() => (jobs.value ?? []).filter((job) => job.error));
const running = computed(() =>
  (jobs.value ?? []).filter((job) => !job.error && job.kind !== JobKind.JobScan),
);
// A running scan stands in the install's own item, once it has a step.
const scan = computed(() =>
  jobs.value?.find((job) => !job.error && job.kind === JobKind.JobScan && job.step),
);

const listed = computed(() => [...running.value, ...failed.value]);
const isGitAlone = computed(() => listed.value.every((job) => job.kind === JobKind.JobGit));
const isListingJobs = shallowRef(false);
// Else the list would open by itself with the next job.
watch(listed, ({ length }) => {
  if (!length) isListingJobs.value = false;
});

/** Shows or hides the list of jobs. Git alone shows its output in place of the list. */
function showJobs(isShown: boolean): void {
  if (isShown && isGitAlone.value) editor.panel = "output";
  else isListingJobs.value = isShown;
}

/** Returns a running job in one line, as "PMT 0.8.1: Downloading 40%". */
function describeJob({ title, step, percent }: Job): string {
  if (!step) return `${title}…`;

  return `${title}: ${step}${percent < 0 ? "" : ` ${percent}%`}`;
}

const { mutate: dismiss } = useMutation({
  mutation: (job: Job) => app.DismissJob(job.kind, job.id),
});

/** Opens Publish at the listing of an upload, whose workspace may not be the open one. */
function showUpload({ id: jobId }: Job): void {
  const [id = "", mod, listing] = jobId.split(":");
  void router.push({ name: "publish", params: { id }, query: { mod, listing } });
}

const others = computed(() =>
  windows
    .listWindows()
    .filter((name) => name !== THIS_WINDOW)
    .map((name) => ({
      label: windows.describeWindow(name),
      onSelect: () => windows.showWindow(name),
    })),
);

const toasted = new Set<string>();
watch(
  [crashed, configError, state],
  ([wasCrashed, error, current]) => {
    if (!IS_MAIN_WINDOW) return;
    if (error) {
      showToast("config-error", {
        title: "Your settings and workspaces could not be read",
        description:
          "PMT started empty and leaves config.json as it is, so nothing you change is saved. Mend or move the " +
          `file, then start PMT again. ${error}`,
        color: "error",
        icon: "i-lucide-triangle-alert",
      });
    }

    if (wasCrashed) {
      showToast("crashed", {
        title: "PMT closed unexpectedly",
        description:
          "The last session ended without closing. Copy diagnostics and paste them into a bug report on GitHub.",
        color: "warning",
        icon: "i-lucide-triangle-alert",
        actions: [
          { label: "Copy diagnostics", color: "warning", onClick: () => copyDiagnostics() },
        ],
      });
    }

    if (!current?.open) return;
    if (current.updatedFrom) {
      showToast(`updated ${current.install.id}`, {
        title: "Game updated",
        description: `Game updated from ${current.updatedFrom} to ${current.install.version} — rescanned.`,
        color: "warning",
        icon: "i-lucide-refresh-cw",
        actions: [
          {
            label: "Open Patch Center",
            color: "warning",
            onClick: () => void router.push({ name: "patch-center", params: { id: current.id } }),
          },
        ],
      });
    }
  },
  { immediate: true },
);

/** showToast shows a toast that stays until it is closed, unless the same one was shown before. */
function showToast(key: string, options: Partial<ToastProps>): void {
  if (toasted.has(key)) return;
  toasted.add(key);
  toast.add({ ...options, duration: 0 });
}

const launches = computed(() => LAUNCHES.filter((command) => command.when()));
const launchHint = computed(() =>
  [
    `Launch ${state.value?.game?.name} in debug mode. It writes fresh documentation for PMT.`,
    launches.value.length > 1 && "Right-click to launch without mods.",
  ]
    .filter(Boolean)
    .join(" "),
);
</script>

<template>
  <footer
    class="flex h-6 shrink-0 items-center gap-3.5 border-t border-default bg-muted px-3 text-11 whitespace-nowrap text-dimmed"
  >
    <template v-if="scan || state?.open">
      <UDropdownMenu
        :items="installMenu"
        :disabled="!!scan"
        :content="{ side: 'top', align: 'start' }"
      >
        <button type="button" :class="[STATUS_ITEM, 'text-toned']">
          <span
            class="size-1.5 shrink-0 rounded-full"
            :class="[
              state?.installFound === false ? 'bg-error' : 'bg-success',
              { 'animate-pulse': scan },
            ]"
          />
          <template v-if="scan">
            <span>{{ scan.step }}</span>
            <span v-if="scan.percent >= 0" class="tabular-nums">{{ scan.percent }}%</span>
          </template>
          <span v-else-if="state?.installFound === false">Install not found</span>
          <span v-else-if="state?.open">
            {{
              installLine(
                state.game?.shortName ?? "",
                state.install.version,
                state.install.scannedAt,
              )
            }}
          </span>
        </button>
      </UDropdownMenu>
      <UTooltip v-if="state?.open && !scan && state.installFound !== false" :text="launchHint">
        <UContextMenu :items="launches">
          <button
            type="button"
            :class="STATUS_ITEM"
            :aria-label="`Launch ${state.game?.name} in debug mode`"
            @click="launches[0]?.onSelect?.()"
          >
            <UIcon name="i-lucide-play" class="size-3" />
          </button>
        </UContextMenu>
      </UTooltip>
      <span class="hidden h-3 w-px shrink-0 bg-accented [&:has(+#status-start>*)]:block" />
    </template>
    <div id="status-start" class="contents" />
    <span class="grow" />
    <div id="status-end" class="contents" />
    <UPopover
      v-if="listed.length"
      :open="isListingJobs"
      :content="{ side: 'top' }"
      @update:open="showJobs"
    >
      <UTooltip text="Show what git prints" :disabled="!isGitAlone">
        <button type="button" :class="[STATUS_ITEM, 'tabular-nums']">
          <template v-if="running.length">
            <UIcon name="i-lucide-loader-circle" class="size-3 shrink-0 animate-spin" />
            {{ running.map(describeJob).join(" · ") }}
          </template>
          <span v-if="failed.length" class="flex items-center gap-1.25 text-warning">
            <UIcon name="i-lucide-triangle-alert" class="size-3" />
            {{ failed.length > 1 ? `${failed.length} failed` : FAILURES[failed[0]!.kind] }}
          </span>
        </button>
      </UTooltip>
      <template #content="{ close }">
        <ul class="flex max-w-80 flex-col gap-3 p-3 text-12 whitespace-normal">
          <li v-for="(job, index) in listed" :key="index" class="flex flex-col items-start gap-2">
            <span class="tabular-nums">{{ job.error ? job.title : describeJob(job) }}</span>
            <p v-if="job.error" class="wrap-anywhere text-toned">{{ job.error }}</p>
            <div class="flex flex-wrap gap-2 empty:hidden">
              <UButton
                v-if="job.kind === JobKind.JobGit"
                label="Show what git prints"
                size="xs"
                @click="
                  editor.panel = 'output';
                  close();
                "
              />
              <UButton
                v-if="job.kind === JobKind.JobWiki && job.error"
                label="Retry"
                size="xs"
                @click="wikiApi.Refresh()"
              />
              <template v-if="job.kind === JobKind.JobUpload">
                <UButton
                  label="Open Publish"
                  size="xs"
                  @click="
                    showUpload(job);
                    close();
                  "
                />
                <UButton
                  v-if="!job.error"
                  label="Stop"
                  size="xs"
                  color="error"
                  variant="soft"
                  :loading="uploads.isStopping"
                  @click="uploads.stop()"
                />
              </template>
              <UButton v-if="job.error" label="Dismiss" size="xs" @click="dismiss(job)" />
            </div>
          </li>
        </ul>
      </template>
    </UPopover>
    <button
      v-if="agent.status && agent.active"
      type="button"
      :class="STATUS_ITEM"
      @click="agent.showPane()"
    >
      <span class="size-1.5 shrink-0 rounded-full" :class="agentDot" />
      {{ agent.status }}
    </button>
    <button
      v-if="hasPane && completion.signInNotice"
      type="button"
      :class="STATUS_ITEM"
      @click="commandBus.emit('settings.open', 'agents')"
    >
      <span class="size-1.5 shrink-0 rounded-full bg-warning" />
      {{ completion.signInNotice }}
    </button>
    <button
      v-if="agent.warnedLimit && agent.active"
      type="button"
      :class="[
        STATUS_ITEM,
        agent.warnedLimit.status === 'rejected' ? 'text-error' : 'text-warning',
      ]"
      @click="agent.showPane()"
    >
      {{ agent.active.agent.name }}: {{ agent.warnedLimit.window }}
      {{ describeLimit(agent.warnedLimit) }}
    </button>
    <UDropdownMenu
      v-if="IS_MAIN_WINDOW && others.length"
      :items="others"
      :content="{ side: 'top' }"
    >
      <button type="button" :class="STATUS_ITEM">
        <UIcon name="i-lucide-app-window" class="size-3" />{{ others.length + 1 }} windows
      </button>
    </UDropdownMenu>
    <UModal
      v-model:open="helping"
      :title="`Help: ${page?.title ?? 'PMT'}`"
      :ui="{ content: 'h-[80vh] sm:max-w-4xl' }"
    >
      <template #body>
        <div class="flex flex-col gap-3 text-13 text-toned">
          <section class="flex flex-col gap-3 rounded-lg bg-elevated p-3.5">
            <template v-if="page?.start">
              <h3 class="text-13 font-semibold text-highlighted">Start Here</h3>
              <ol class="flex flex-col gap-2.5">
                <li
                  v-for="(step, index) in page.start"
                  :key="index"
                  class="flex items-start gap-2.5"
                >
                  <span
                    class="mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full bg-accented text-11 font-medium"
                  >
                    {{ index + 1 }}
                  </span>
                  <span>{{ step }}</span>
                </li>
              </ol>
            </template>
            <div
              class="flex flex-col gap-2"
              :class="page?.start && 'border-t border-default pt-2.5'"
            >
              <span class="text-12 text-dimmed">Words PMT Uses</span>
              <div class="flex flex-wrap gap-1.5">
                <TermInfo
                  v-for="row in terms"
                  :key="row.term"
                  :term="row.term"
                  :meaning="row.meaning"
                >
                  <UBadge :label="row.term" />
                </TermInfo>
              </div>
              <span class="text-11 text-dimmed"
                >The same words show beside an (i) on the pages that use them.</span
              >
            </div>
          </section>
          <section v-for="section in sections" :key="section.heading" class="flex flex-col gap-1">
            <h3 class="text-13 font-semibold text-highlighted">{{ section.heading }}</h3>
            <p>{{ section.text }}</p>
          </section>
          <section v-if="hasShells" class="flex flex-col gap-1">
            <h3 class="text-13 font-semibold text-highlighted">What Every Shell Is Given</h3>
            <dl
              class="grid grid-cols-[minmax(0,max-content)_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-12"
            >
              <template v-for="row in shellVariables ?? []" :key="row.name">
                <dt class="font-mono text-highlighted">
                  {{ row.value ? `${row.name}=${row.value}` : row.name }}
                </dt>
                <dd class="text-dimmed">{{ row.help }}</dd>
              </template>
            </dl>
          </section>
          <UButton
            label="How a mod works"
            icon="i-lucide-layers"
            class="mt-2 self-start"
            @click="explaining = true"
          />
        </div>
      </template>
      <template #footer>
        <span class="grow text-12 text-dimmed"
          >Found a bug? Copy diagnostics and paste them into a GitHub issue.</span
        >
        <UButton
          label="Copy diagnostics"
          icon="i-lucide-clipboard-copy"
          @click="copyDiagnostics()"
        />
      </template>
    </UModal>
    <HowModWorks v-model:open="explaining" :game-id="state?.game?.id ?? ''" mod-title="" />
    <UModal
      v-model:open="licensing"
      title="Licenses"
      description="PMT's own license, then the packages it is made with, each used under the license shown."
      :ui="{ content: 'h-[80vh] sm:max-w-4xl' }"
    >
      <template #body>
        <div class="flex flex-col gap-6">
          <pre class="font-mono text-12 whitespace-pre-wrap text-toned"
            >{{ NOTICE }}{{ "\n" }}{{ LICENSE }}</pre>
          <pre v-if="notices" class="font-mono text-12 whitespace-pre-wrap text-toned">{{
            notices
          }}</pre>
          <p v-else class="text-13 text-dimmed">
            A release build lists the third-party packages here. This build was made without them.
          </p>
        </div>
      </template>
    </UModal>
    <!-- mounted on opening, so it lands after any dialog already open and shows above it -->
    <ScriptDocsGuide v-if="guiding" v-model:open="guiding" :game="state?.game?.id ?? ''" />
    <UButton
      v-if="isDownloaded"
      label="Restart to install"
      icon="i-lucide-refresh-cw"
      size="xs"
      variant="soft"
      @click="restart()"
    />
    <UDropdownMenu :items="tipsMenu" :content="{ side: 'top', align: 'end' }">
      <button type="button" :class="[STATUS_ITEM, hasTips && 'text-primary']">
        <UIcon name="i-lucide-lightbulb" class="size-3" />{{ hasTips ? "Tips on" : "Tips off" }}
      </button>
    </UDropdownMenu>
    <UModal
      v-model:open="isListingReleases"
      title="Releases"
      :ui="{ content: 'h-160 sm:max-w-3xl', body: 'flex min-h-0 flex-col p-0 sm:p-0' }"
      @update:open="(opened) => opened && refetchReleases()"
    >
      <UTooltip
        :text="update ? 'Releases and updates: a newer version is out' : 'Releases and updates'"
      >
        <UButton
          v-if="update"
          :label="version"
          icon="i-lucide-download"
          size="xs"
          color="primary"
          variant="soft"
        />
        <button v-else type="button" :class="STATUS_ITEM">
          <UIcon name="i-lucide-tag" class="size-3" />{{ version }}
        </button>
      </UTooltip>
      <template #body>
        <p v-if="listError" class="px-4 pt-3 text-13 text-error">
          The releases could not be read. {{ toSentence(listError.message) }}
        </p>
        <DocumentView
          :html="(releases ?? []).map((release) => release.notes).join('')"
          save-id="releases"
        >
          <template #entry="{ id }">
            <UBadge
              v-if="releasesById[id]?.running"
              label="Running"
              color="primary"
              variant="subtle"
              size="sm"
            />
          </template>
          <!-- The rail's entry is a button, so the install button sits here. -->
          <template #section="{ id }">
            <div v-if="releasesById[id]" class="flex items-center gap-2 pb-2 text-12 text-dimmed">
              {{ day(releasesById[id].date) }}
              <UButton
                v-if="!releasesById[id].running && releasesById[id].installable"
                label="Install this version"
                size="xs"
                variant="soft"
                @click="installVersion(releasesById[id])"
              />
            </div>
          </template>
        </DocumentView>
      </template>
      <template #footer>
        <span class="grow text-12 text-error">
          {{ checkError && `The check for updates failed. ${toSentence(checkError.message)}` }}
        </span>
        <UButton v-if="update" :label="`Update to ${update}`" @click="install('')" />
        <UButton v-else label="Check for updates" :loading="checking" @click="checkUpdate()" />
      </template>
    </UModal>
  </footer>
</template>
