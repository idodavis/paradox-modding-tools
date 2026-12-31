<script setup lang="ts">
import type { SelectItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { computed } from "vue";

import { plural } from "@/lib/format";
import { installedShellsQuery } from "@/queries/terminal";
import { useSettingsStore } from "@/stores/settings";
import { useWorkspaceStore } from "@/stores/workspace";

import { pickPath } from "./FileSelector.vue";
import ValueField from "./ValueField.vue";

const {
  settingKey,
  isForApp = false,
  isCompared = false,
  isHighlighted = false,
  isAway = false,
} = defineProps<{
  settingKey: string;
  /** Whether the row leaves the open workspace's own value alone. */
  isForApp?: boolean;
  /** Whether the row says the value used everywhere, in place of its description. */
  isCompared?: boolean;
  isHighlighted?: boolean;
  /** Whether the row stands off its own page, where its name alone would not say what it sets. */
  isAway?: boolean;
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

/** The control beside the words, or under them where both do not fit. */
const BESIDE =
  "flex-wrap gap-y-1.5 px-0 *:first:grow *:first:basis-56 *:last:max-w-full *:last:shrink-0";

const settings = useSettingsStore();
const workspace = useWorkspaceStore();

const setting = computed(() => settings.find(settingKey));
const name = computed(() => {
  const { heading, label } = setting.value ?? {};

  return (isAway && heading ? `${heading}: ${label}` : label) ?? "";
});
// The cards of the themes stand under the words.
const isWide = computed(() => setting.value?.type === "theme");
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
    isCompared ? `All workspaces:${describeEverywhere()}` : setting.value?.description,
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
  "w-1/3 bg-(--accent)",
  "w-3/4 bg-(--syn-name)",
  "w-1/2 bg-(--syn-string)",
  "w-3/5 bg-(--syn-field)",
];
const theme = computed(() => settings.theme());

const offered = computed(() => setting.value?.choices ?? []);
// The setting lists the pages that are hidden.
const shownPages = computed(() => {
  const hidden = value.value.split(",");

  return offered.value.map((choice) => choice.value).filter((page) => !hidden.includes(page));
});
// The last page shown cannot be hidden, or a workspace would have none.
const pages = computed(() =>
  offered.value.map((choice) => ({
    ...choice,
    disabled: shownPages.value.join() === choice.value,
  })),
);

// The two choices of a shell that are no path. The setting holds the first as "".
const DEFAULT_SHELL = "default";
const AUTO_SHELL = "Auto-detect";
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
      label: AUTO_SHELL,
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

/** Gives the keyboard to the card that was clicked, which the browser does not. */
function focusCard({ target }: MouseEvent): void {
  (target as Element).closest("label")?.querySelector<HTMLElement>("[role=radio]")?.focus();
}

/** Picks the card before or after the one that has the keyboard, round the ends. */
function stepCard(event: KeyboardEvent, steps: number): void {
  const group = event.currentTarget as Element;
  const cards = [...group.querySelectorAll<HTMLElement>("[role=radio]")];
  const next = cards.at((cards.indexOf(event.target as HTMLElement) + steps) % cards.length);
  next?.focus();
  next?.click();
}

function write(text: string): void {
  settings.write(settingKey, text, isForApp ? "" : undefined);
}

function hideOthers(shown: string[]): void {
  const hidden = offered.value.filter((choice) => !shown.includes(choice.value));
  write(hidden.map((choice) => choice.value).join(","));
}

function describeEverywhere(): string {
  const text = settings.appValue(settingKey);
  if (setting.value?.type === "switch") return text === "true" ? "On" : "Off";
  const items = text.split(",").filter(Boolean);
  if (setting.value?.type === "checks") return `${plural(items.length, "check")} off`;
  const isHiding = setting.value?.type === "pages";
  const names = offered.value.filter((choice) => items.includes(choice.value) !== isHiding);

  return names.map((choice) => choice.label).join(", ") || text || AUTO_SHELL;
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
      title="Modified"
    />
    <ValueField
      v-if="FIELD_KINDS[setting.type]"
      :class="BESIDE"
      :kind="FIELD_KINDS[setting.type]!"
      :value="isHidden ? 'false' : value"
      :label="name"
      :help="description"
      :disabled="isHidden"
      :min="setting.min"
      :max="setting.max"
      @update:value="write"
    />
    <UFormField
      v-else
      :class="isWide ? 'px-0' : BESIDE"
      :label="name"
      :description="description"
      :orientation="isWide ? 'vertical' : 'horizontal'"
      :ui="{ root: 'py-1.75', label: 'text-13 text-highlighted' }"
    >
      <UTabs
        v-if="setting.type === 'choice'"
        :model-value="value"
        :items="offered"
        :content="false"
        :ui="{
          list: '@max-3xl:h-auto @max-3xl:flex-wrap',
          indicator: '@max-3xl:hidden',
          trigger: '@max-3xl:data-[state=active]:bg-accented',
        }"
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
        :model-value="shownPages"
        :items="pages"
        size="sm"
        orientation="horizontal"
        @update:model-value="hideOthers"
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
      <div
        v-else-if="setting.type === 'theme'"
        @click="focusCard"
        @keydown.capture.up.left.prevent.stop="stepCard($event, -1)"
        @keydown.capture.down.right.prevent.stop="stepCard($event, 1)"
      >
        <URadioGroup
          :aria-label="setting.label"
          :model-value="value"
          :items="offered"
          variant="card"
          indicator="hidden"
          orientation="horizontal"
          :ui="{
            fieldset: 'grid max-w-160 grid-cols-3 gap-2.5 @3xl:grid-cols-5',
            item: 'cursor-pointer gap-0 rounded-lg border-2 border-transparent bg-transparent p-1 text-toned has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-primary has-data-[state=checked]:bg-transparent has-data-[state=checked]:text-highlighted',
            label: 'w-full text-11 text-inherit',
          }"
          @update:model-value="write(String($event))"
        >
          <template #label="{ item }">
            <span
              :data-theme="`${settings.resolveFamily(item.value)}-${theme.dark ? 'dark' : 'light'}`"
              :data-contrast="theme.contrast ? 'high' : undefined"
              class="mb-1 flex h-13 flex-col justify-center gap-1.25 rounded-md border border-(--line-2) bg-(--bg-0) px-2"
            >
              <span
                v-for="line in PREVIEW_LINES"
                :key="line"
                class="h-0.75 rounded-full"
                :class="line"
              />
            </span>
            {{ item.label }}
          </template>
        </URadioGroup>
      </div>
      <UButton
        v-else-if="isAway"
        label="Open"
        trailing-icon="i-lucide-arrow-right"
        :aria-label="`Open ${setting.label}`"
        @click="emit('open')"
      />
      <span v-else class="text-12 text-toned"
        >{{ offered.length - settings.list(settingKey).length }} of {{ offered.length }} on</span
      >
    </UFormField>
    <UTooltip :text="isOwn ? 'Use the value for all workspaces' : 'Reset to default'">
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
