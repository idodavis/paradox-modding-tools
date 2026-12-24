<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { useIntervalFn, useTimestamp } from "@vueuse/core";
import { computed } from "vue";

import { useCommands } from "@/app/useCommands";
import { useFrame } from "@/app/useFrame";
import { useSettings } from "@/app/useSettings";
import {
  findOwnWindow,
  holdsPage,
  IS_MAIN_WINDOW,
  MAIN_WINDOW_NAME,
  nameAppWindow,
} from "@/app/windows";
import { formatCount, formatDuration, formatScan } from "@/lib/format";
import {
  appWindowsQuery,
  jobsQuery,
  updateQuery,
  useCloseAppWindow,
  useShowAppWindow,
  useStopJob,
  versionQuery,
} from "@/queries/app";
import { gamesQuery } from "@/queries/workspace";
import { SettingKey } from "@services/app";

const { context, findCommand, listMenuItems, runCommand } = useCommands();
const frame = useFrame();
const { findSetting, readSetting } = useSettings();
const now = useTimestamp({ scheduler: (update) => useIntervalFn(update, 1000) });

// The install's item names its game and version, and its menu holds the install's commands. The
// game is launched beside it. An install that was never scanned is being scanned while a job runs.
const { data: games } = useQuery(gamesQuery);
const { data: jobs } = useQuery(jobsQuery);
const installItem = computed(() => {
  const { install, isInstallFound } = context.value;
  if (!install || !isInstallFound) {
    return { label: "Install not found", dot: "bg-error" };
  }

  const game = games.value?.find((other) => other.id === install.game);
  const name = game?.shortName ?? install.name;

  return install.scannedAt === undefined && jobs.value?.length
    ? { label: `${name} ${install.version}, scanning…`, dot: "bg-warning" }
    : { label: `${name} ${formatScan(install, now.value)}`, dot: "bg-success" };
});
const installMenu = computed(() => listMenuItems(["workspace.rescan", "dumps.guide"]));
const launch = computed(() => findCommand("workspace.launch"));

// Every job that runs is one row of one list, whatever started it.
const SLOW_JOB = 10_000;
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

// The app windows open beside the main one are counted with it. The menu shows each, and brings
// back what one beside the main one holds by closing it.
const { data: appWindows } = useQuery(appWindowsQuery);
const { mutate: showAppWindow } = useShowAppWindow();
const { mutate: closeAppWindow } = useCloseAppWindow();
const appWindowMenu = computed(() => {
  const others = appWindows.value ?? [];

  return [
    [
      { type: "label" as const, label: "Show" },
      {
        label: "Main app window",
        icon: "i-lucide-app-window",
        onSelect: () => showAppWindow(MAIN_WINDOW_NAME),
      },
      ...others.map((appWindow) => ({
        label: nameAppWindow(appWindow),
        icon: "i-lucide-app-window",
        onSelect: () => showAppWindow(appWindow.name),
      })),
    ],
    [
      { type: "label" as const, label: "Bring back into the main app window" },
      ...others.map((appWindow) => ({
        label: nameAppWindow(appWindow),
        icon: "i-lucide-undo-2",
        onSelect: () => closeAppWindow(appWindow.name),
      })),
    ],
  ];
});

// An app window of one part of Code says nothing of the install, which the main window says.
const holdsOwnPage = computed(() => holdsPage(findOwnWindow(appWindows.value)));

// The bulb switches the tips for new modders, with the setting's own words, and holds Help. The
// switch's row stays open when it is picked.
const hasTips = computed(() => readSetting<boolean>(SettingKey.TipsSetting));
const tipsSetting = computed(() => findSetting(SettingKey.TipsSetting));
const bulbMenu = computed(() => {
  const [help, ...others] = listMenuItems(["help.open", "help.modWorks"]);
  const tips = {
    slot: "tips" as const,
    class: "h-auto items-start gap-3 py-2.5",
    onSelect: (picked: Event) => {
      picked.preventDefault();
      void runCommand("settings.tips");
    },
  };
  const terms = {
    label: "Words PMT uses",
    icon: "i-lucide-book-a",
    onSelect: () => frame.openHelp("terms"),
  };

  return [[tips], [{ ...help, label: "Help for this page" }, terms, ...others]];
});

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
  <!-- The bar's buttons are as small as its words, and brighter. -->
  <UTheme :ui="{ button: { base: 'text-11 font-normal' } }">
    <footer
      class="box-content flex h-6 shrink-0 items-center gap-3.5 border-t border-default bg-muted px-2 text-11 whitespace-nowrap text-dimmed"
    >
      <template v-if="context.openWorkspace && holdsOwnPage">
        <UDropdownMenu :items="installMenu">
          <UButton :label="installItem.label" size="xs" variant="ghost">
            <template #leading>
              <span class="size-2 rounded-full" :class="installItem.dot" />
            </template>
          </UButton>
        </UDropdownMenu>
        <UButton
          v-if="launch"
          :aria-label="launch.command.label"
          :disabled="launch.failure !== ''"
          :icon="launch.command.icon"
          size="xs"
          :title="launch.failure || launch.command.label"
          variant="ghost"
          @click="runCommand(launch.command.id)"
        />
      </template>

      <!-- A page puts its own items in these by a Teleport while it is shown. Those at the end give
           way first in a narrow app window. -->
      <div
        id="status-bar-items"
        class="flex min-w-0 flex-auto items-center gap-3.5 overflow-hidden"
      />
      <div
        id="status-bar-end"
        class="flex min-w-0 shrink-100 items-center justify-end gap-3.5 overflow-hidden"
      />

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
          :label="formatCount(appWindows.length + 1, 'app window')"
          size="xs"
          variant="ghost"
        />
      </UDropdownMenu>

      <UDropdownMenu :content="{ align: 'end' }" :items="bulbMenu" :ui="{ content: 'w-93' }">
        <UButton
          aria-label="Tips and Help"
          class="data-[state=open]:bg-accented data-[state=open]:text-highlighted"
          :class="{ 'text-primary': hasTips }"
          icon="i-lucide-lightbulb"
          :label="hasTips ? undefined : 'Tips off'"
          size="xs"
          :square="hasTips"
          :title="hasTips ? 'Tips and Help' : undefined"
          variant="ghost"
        />
        <template #tips>
          <span class="flex min-w-0 flex-1 flex-col gap-1 text-start">
            <span class="font-semibold text-highlighted">{{ tipsSetting?.label }}</span>
            <span class="text-12 text-toned">{{ tipsSetting?.description }}</span>
          </span>
          <USwitch class="pointer-events-none" :model-value="hasTips" />
        </template>
      </UDropdownMenu>

      <UButton
        :class="{ 'text-primary': update }"
        :icon="update ? 'i-lucide-download' : 'i-lucide-tag'"
        :label="update ? `Update to ${update}` : version"
        size="xs"
        title="Releases"
        variant="ghost"
        @click="runCommand('help.releases')"
      />
    </footer>
  </UTheme>
</template>
