<script setup lang="ts">
import type { SelectItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { computed } from "vue";

import type { Choice } from "@services/app/models";
import { matchQuery, plural } from "@/lib/format";
import { checksQuery, topicsQuery } from "@/queries/health";
import { installedShellsQuery } from "@/queries/terminal";
import { useSettingsStore } from "@/stores/settings";
import { useWorkspaceStore } from "@/stores/workspace";

import ChoiceGallery from "./ChoiceGallery.vue";
import { pickPath } from "./FileSelector.vue";
import ValueField from "./ValueField.vue";

const {
  settingKey,
  choices = undefined,
  isForApp = false,
  isCompared = false,
  isHighlighted = false,
  search = "",
} = defineProps<{
  settingKey: string;
  /** The choices that Go leaves to the frontend, as the themes. */
  choices?: readonly Choice[];
  /** Whether the row leaves the open workspace's own value alone. */
  isForApp?: boolean;
  /** Whether the row says the value used everywhere, in place of its description. */
  isCompared?: boolean;
  isHighlighted?: boolean;
  /** What the health checks are narrowed to, where it finds any. */
  search?: string;
}>();
const emit = defineEmits<{
  /** The setting's own place on a page is asked for. */
  open: [];
}>();

const FIELD_KINDS: Record<string, "switch" | "number" | "port" | "text"> = {
  switch: "switch",
  number: "number",
  port: "port",
  font: "text",
};

const settings = useSettingsStore();
const workspace = useWorkspaceStore();

const setting = computed(() => settings.find(settingKey));
// The control stands under the words.
const isWide = computed(() => ["theme", "checks"].includes(setting.value?.type ?? ""));
const value = computed(() =>
  isForApp ? settings.appValue(settingKey) : settings.value(settingKey),
);
const isOwn = computed(() => !isForApp && settings.isOwn(settingKey));
const isChanged = computed(() =>
  isForApp
    ? value.value !== setting.value?.default
    : !!setting.value && settings.isChanged(setting.value),
);
const isHidden = computed(() => settings.isHidden(settingKey));
const workspaceName = computed(() => workspace.active()?.record.name ?? "");
const description = computed(() =>
  [
    isHidden.value && "Off in the simple interface.",
    isOwn.value && !isCompared && `Set for ${workspaceName.value} alone.`,
    isCompared ? `Everywhere: ${describeEverywhere()}` : setting.value?.description,
  ]
    .filter(Boolean)
    .join(" "),
);
const menu = computed(() => [
  {
    label: `Set it only for ${workspaceName.value}`,
    icon: "i-lucide-folder",
    disabled: isOwn.value,
    onSelect: () => settings.write(settingKey, value.value, workspace.activeId()),
  },
]);

const PREVIEW_LINES = [
  { color: "bg-(--syn-name)", width: "w-3/5" },
  { color: "bg-(--syn-field)", width: "ms-2 w-2/5" },
  { color: "bg-(--syn-string)", width: "ms-2 w-1/2" },
  { color: "bg-(--syn-comment)", width: "ms-2 w-1/3" },
];
const theme = computed(() => settings.theme());

const offered = computed(() => [...(choices ?? setting.value?.choices ?? [])]);
// The last page shown cannot be hidden, or a workspace would have none.
const pages = computed(() =>
  offered.value.map((choice) => ({ ...choice, disabled: choice.value === value.value })),
);

const { data: checks } = useQuery(checksQuery);
const { data: topics } = useQuery(topicsQuery);
const off = computed(() => settings.list(settingKey));
const checkGroups = computed(() => {
  const found = checks.value?.filter((row) => matchQuery(search, row.label, row.code));
  const shown = found?.length ? found : checks.value;

  return (topics.value ?? [])
    .map(({ key, label }) => ({ label, checks: shown?.filter((row) => row.topic === key) ?? [] }))
    .filter((group) => group.checks.length);
});

// The two choices of a shell that are no path. The setting holds the first as "".
const DEFAULT_SHELL = "default";
const OTHER_SHELL = "other";
const { data: installedShells } = useQuery(() => ({
  ...installedShellsQuery,
  enabled: setting.value?.type === "shell",
}));
const shells = computed<SelectItem[]>(() => {
  const installed = installedShells.value ?? [];
  const isListed = installed.some(({ path }) => path === value.value);

  return [
    {
      label: "Found by PMT",
      description: installed[0]?.name ?? "No shell was found",
      value: DEFAULT_SHELL,
    },
    ...installed.map(({ name, path }) => ({ label: name, description: path, value: path })),
    ...(value.value && !isListed
      ? [{ label: "Your program", description: value.value, value: value.value }]
      : []),
    { type: "separator" },
    { label: "Another program…", value: OTHER_SHELL },
  ];
});
const { mutate: writeShell } = useMutation({
  mutation: async (choice: string) => {
    const path =
      choice === OTHER_SHELL
        ? await pickPath(value.value, { CanChooseFiles: true, Title: "The shell to run" })
        : choice;
    if (path) write(path === DEFAULT_SHELL ? "" : path);
  },
});

function write(text: string): void {
  settings.write(settingKey, text, isForApp ? "" : undefined);
}

function describeEverywhere(): string {
  const text = settings.appValue(settingKey);
  if (setting.value?.type === "switch") return text === "true" ? "On" : "Off";
  const items = text.split(",").filter(Boolean);
  if (setting.value?.type === "checks") return `${plural(items.length, "check")} off`;
  const names = offered.value.filter((choice) => items.includes(choice.value));

  return names.map((choice) => choice.label).join(", ") || text || "Found by PMT";
}
</script>

<template>
  <div
    v-if="setting"
    :id="`setting-${settingKey}`"
    class="relative grid grid-cols-[minmax(0,1fr)_auto_auto] gap-1 py-1"
    :class="[
      isWide ? 'items-start' : 'items-center',
      isHighlighted && 'rounded-md bg-(--accent-soft) ring-8 ring-(--accent-soft)',
    ]"
  >
    <span
      v-if="isChanged"
      class="absolute -start-3.5 size-1.5 rounded-full bg-primary"
      :class="isWide && 'mt-3.5'"
      title="Changed by you"
    />
    <ValueField
      v-if="FIELD_KINDS[setting.type]"
      class="px-0 *:last:shrink-0"
      :kind="FIELD_KINDS[setting.type]!"
      :value="isHidden ? 'false' : value"
      :label="setting.label"
      :help="description"
      :disabled="isHidden"
      :min="setting.min"
      :max="setting.max"
      @update:value="write"
    />
    <UFormField
      v-else
      class="px-0 *:last:shrink-0"
      :label="setting.label"
      :description="description"
      :orientation="isWide ? 'vertical' : 'horizontal'"
      :ui="{ root: 'py-1.75', label: 'text-13 text-highlighted' }"
    >
      <UTabs
        v-if="setting.type === 'choice'"
        :model-value="value"
        :items="offered"
        :content="false"
        @update:model-value="write(String($event))"
      />
      <USelect
        v-else-if="setting.type === 'page'"
        :model-value="value"
        :items="offered"
        class="w-52"
        @update:model-value="write"
      />
      <UCheckboxGroup
        v-else-if="setting.type === 'pages'"
        :model-value="settings.list(settingKey)"
        :items="pages"
        size="sm"
        orientation="horizontal"
        @update:model-value="settings.writeList(settingKey, $event)"
      />
      <USelect
        v-else-if="setting.type === 'shell'"
        :model-value="value || DEFAULT_SHELL"
        :items="shells"
        icon="i-lucide-terminal"
        class="w-75"
        :ui="{
          content: 'min-w-75',
          item: 'has-data-[slot=itemDescription]:h-11',
          itemWrapper: 'gap-px',
          itemLabel: 'leading-4.5',
          itemDescription: 'font-mono text-11 leading-4 text-dimmed',
        }"
        @update:model-value="writeShell(String($event))"
      />
      <ChoiceGallery
        v-else-if="setting.type === 'theme'"
        :choices="offered"
        :value="value"
        :title="setting.label"
        shape="wide"
        @pick="write"
      >
        <template #tile="{ choice }">
          <div
            :data-theme="`${settings.resolveFamily(choice.value)}-${theme.dark ? 'dark' : 'light'}`"
            :data-contrast="theme.contrast ? 'high' : undefined"
            class="flex size-full flex-col bg-(--bg-1)"
          >
            <div class="flex h-1/5 items-center gap-1 border-b border-(--line-1) bg-(--bg-2) px-1">
              <span class="size-1.5 rounded-[2px] bg-(--accent)" />
              <span class="h-0.5 w-3 rounded-full bg-(--fg-2)" />
              <span class="h-0.5 w-3 rounded-full bg-(--fg-3)" />
            </div>
            <div class="flex min-h-0 grow">
              <div
                class="flex w-1/4 flex-col gap-1 border-e border-(--line-1) bg-(--bg-2) py-1 ps-1"
              >
                <span
                  v-for="n in 3"
                  :key="n"
                  class="h-0.5 w-3/4 rounded-full"
                  :style="{ background: `var(--o${n})` }"
                />
              </div>
              <div class="flex grow flex-col justify-center gap-1 bg-(--bg-0) px-1.5">
                <span
                  v-for="line in PREVIEW_LINES"
                  :key="line.color"
                  class="h-0.5 rounded-full"
                  :class="[line.color, line.width]"
                />
              </div>
            </div>
            <div class="flex h-1/5 items-center gap-1 border-t border-(--line-1) bg-(--bg-1) px-1">
              <span class="h-1.5 w-3 rounded-[2px] bg-(--accent)" />
              <span class="h-1.5 w-1.5 rounded-[2px] bg-(--red)" />
              <span class="h-1.5 w-1.5 rounded-[2px] bg-(--orange)" />
            </div>
          </div>
        </template>
      </ChoiceGallery>
      <UCollapsible v-else-if="setting.type === 'checks'" :key="search" :default-open="!!search">
        <UButton
          :label="`${(checks?.length ?? 0) - off.length} of ${plural(checks?.length ?? 0, 'check')} shown`"
          trailing-icon="i-lucide-chevron-down"
        />
        <template #content>
          <div v-for="group in checkGroups" :key="group.label" class="mt-3">
            <h3 class="text-13 font-medium text-highlighted">{{ group.label }}</h3>
            <div class="mt-1 flex flex-col divide-y divide-accented *:px-0">
              <ValueField
                v-for="check in group.checks"
                :key="check.code"
                kind="switch"
                :value="String(!off.includes(check.code))"
                :label="check.label"
                :help="check.description"
                @update:value="settings.writeItem(settingKey, check.code, $event !== 'true')"
              />
            </div>
          </div>
        </template>
      </UCollapsible>
      <UButton
        v-else
        label="Open"
        trailing-icon="i-lucide-arrow-right"
        :aria-label="`Open ${setting.label}`"
        @click="emit('open')"
      />
    </UFormField>
    <UTooltip :text="isOwn ? 'As everywhere' : 'Back to PMT\'s own value'">
      <UButton
        icon="i-lucide-rotate-ccw"
        variant="ghost"
        size="sm"
        square
        :class="!isOwn && !isChanged && 'invisible'"
        :aria-label="`Put back ${setting.label}`"
        @click="settings.reset([settingKey], isOwn ? workspace.activeId() : '')"
      />
    </UTooltip>
    <UDropdownMenu :items="menu" :content="{ align: 'end' }">
      <UButton
        icon="i-lucide-ellipsis"
        variant="ghost"
        size="sm"
        square
        :class="(isForApp || setting.appOnly || !workspace.isOpen()) && 'invisible'"
        :aria-label="`More about ${setting.label}`"
      />
    </UDropdownMenu>
  </div>
</template>
