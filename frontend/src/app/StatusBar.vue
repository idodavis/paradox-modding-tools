<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { useIntervalFn, useTimestamp } from "@vueuse/core";
import { computed } from "vue";

import { useCommands } from "@/app/useCommands";
import { FRAME_SETTINGS, useSettings } from "@/app/useSettings";
import { IS_MAIN_WINDOW } from "@/app/windows";
import { formatAgo, formatCount, formatDuration } from "@/lib/format";
import {
  appWindowsQuery,
  jobsQuery,
  updateQuery,
  useShowAppWindow,
  useStopJob,
  versionQuery,
} from "@/queries/app";

const { facts, commands, runCommand } = useCommands();
const { readSetting } = useSettings();
const now = useTimestamp({ scheduler: (update) => useIntervalFn(update, 1000) });

function findCommand(id: string) {
  return commands.value.find((listed) => listed.command.id === id);
}

// The install's line, with the commands of the install beside it.
const isInstallFound = computed(() => facts.value.install?.isMissing === false);
const installLine = computed(() => {
  const { install } = facts.value;

  return install === undefined || install.isMissing
    ? "Install not found"
    : `${install.name} ${install.version}, scanned ${formatAgo(install.scannedAt, now.value)}`;
});
const installCommands = computed(() =>
  ["workspace.rescan", "workspace.launch", "dumps.guide"]
    .map(findCommand)
    .filter((listed) => listed !== undefined),
);

// Every job that runs is one row of one list, whatever started it.
const SLOW_JOB = 10_000;
const { data: jobs } = useQuery(jobsQuery);
const { mutate: stopJob } = useStopJob();
const jobsLabel = computed(() => {
  const [first, ...others] = jobs.value ?? [];
  if (others.length > 0) {
    return formatCount(others.length + 1, "job");
  }
  // A percent is of the stage the job is at, so it is never said without that stage.
  const stage = first.percent < 0 ? first.description : `${first.description} ${first.percent}%`;

  return [first.title, stage].filter(Boolean).join(": ");
});

/** Returns how long a job has run, once that is long enough to say. */
function describeRunTime(startedAt: string) {
  const runTime = now.value - new Date(startedAt).getTime();

  return runTime < SLOW_JOB ? "" : `for ${formatDuration(runTime)}`;
}

const { data: appWindows } = useQuery(appWindowsQuery);
const { mutate: showAppWindow } = useShowAppWindow();
const appWindowMenu = computed(() =>
  (appWindows.value ?? []).map((appWindow) => ({
    label: appWindow.title,
    onSelect: () => showAppWindow(appWindow.name),
  })),
);

// The bulb switches the tips for new modders, and holds How a mod works and Help.
const hasTips = computed(() => readSetting(FRAME_SETTINGS.tips, true));
const bulbMenu = computed(() => [
  {
    type: "checkbox" as const,
    label: "Tips for new modders",
    checked: hasTips.value,
    onUpdateChecked: () => void runCommand("settings.tips"),
  },
  ...["help.modWorks", "help.open"]
    .map(findCommand)
    .filter((listed) => listed !== undefined)
    .map((listed) => ({
      label: listed.command.label,
      icon: listed.command.icon,
      kbds: listed.shortcuts.at(0)?.split("_"),
      onSelect: () => void runCommand(listed.command.id),
    })),
]);

// The main window alone asks for a newer release, at the start and then every six hours, as GitHub
// allows few requests an hour.
const UPDATE_INTERVAL = 6 * 60 * 60 * 1000;
const { data: version } = useQuery(versionQuery);
const { data: update, refetch: findUpdate } = useQuery({ ...updateQuery, enabled: IS_MAIN_WINDOW });

if (IS_MAIN_WINDOW) {
  useIntervalFn(() => void findUpdate(), UPDATE_INTERVAL);
}
</script>

<template>
  <footer
    class="box-content flex h-6 shrink-0 items-center gap-3 border-t border-default bg-muted px-2 text-12 text-muted"
  >
    <div v-if="facts.openWorkspace" class="flex shrink-0 items-center gap-1.5">
      <span class="size-2 rounded-full" :class="isInstallFound ? 'bg-success' : 'bg-error'" />
      <span>{{ installLine }}</span>
      <UButton
        v-for="listed in installCommands"
        :key="listed.command.id"
        :aria-label="listed.command.label"
        :disabled="listed.failure !== ''"
        :icon="listed.command.icon"
        size="xs"
        :title="listed.failure || listed.command.label"
        variant="ghost"
        @click="runCommand(listed.command.id)"
      />
    </div>

    <!-- A page puts its own facts here by a Teleport while it is shown. -->
    <div id="status-bar-facts" class="flex min-w-0 flex-1 items-center gap-3" />

    <UPopover v-if="jobs?.length">
      <UButton
        icon="i-lucide-loader-circle"
        :label="jobsLabel"
        size="xs"
        :ui="{ leadingIcon: 'animate-spin' }"
        variant="ghost"
      />
      <template #content>
        <ul class="w-80 divide-y divide-default">
          <li v-for="job in jobs" :key="job.id" class="flex flex-col gap-1 p-2">
            <div class="flex items-center gap-2">
              <span class="min-w-0 flex-1 truncate text-highlighted">{{ job.title }}</span>
              <span class="text-11 text-dimmed">{{ describeRunTime(job.startedAt) }}</span>
              <UButton
                v-if="job.canStop"
                :aria-label="`Stop ${job.title}`"
                icon="i-lucide-square"
                size="xs"
                variant="ghost"
                @click="stopJob(job.id)"
              />
            </div>
            <p class="truncate text-12 text-dimmed">{{ job.description }}</p>
            <UProgress :model-value="job.percent < 0 ? null : job.percent" size="xs" />
          </li>
        </ul>
      </template>
    </UPopover>

    <UDropdownMenu v-if="appWindows?.length" :items="appWindowMenu">
      <UButton
        icon="i-lucide-app-window"
        :label="formatCount(appWindows.length, 'window')"
        size="xs"
        variant="ghost"
      />
    </UDropdownMenu>

    <UDropdownMenu :items="bulbMenu">
      <UButton
        aria-label="Tips and Help"
        :icon="hasTips ? 'i-lucide-lightbulb' : 'i-lucide-lightbulb-off'"
        size="xs"
        square
        variant="ghost"
      />
    </UDropdownMenu>

    <UButton
      :color="update ? 'primary' : 'neutral'"
      :icon="update ? 'i-lucide-download' : 'i-lucide-tag'"
      :label="update ? `Update to ${update}` : version"
      size="xs"
      title="Releases"
      variant="ghost"
      @click="runCommand('help.releases')"
    />
  </footer>
</template>
