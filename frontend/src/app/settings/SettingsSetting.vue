<script setup lang="ts">
import { computed, ref, watch } from "vue";

import { PAGES } from "@/app/pages";
import { describeTheme, GAME_THEME, THEMES } from "@/app/themes";
import { useSettings } from "@/app/useSettings";
import type { Indent } from "@/app/useSettings";
import ChoiceGallery from "@/components/ChoiceGallery.vue";
import { findGameIcon } from "@/lib/game";
import { useAutosave } from "@/lib/useAutosave";
import { useResetSettings, useSaveSetting } from "@/queries/app";
import type { Range } from "@internal/jomini";
import { SettingControl, SettingKey, SettingOwner } from "@services/app";
import type { Setting, SettingChoice } from "@services/app";

import SettingsRow from "./SettingsRow.vue";
import SettingsShortcuts from "./SettingsShortcuts.vue";

const {
  setting,
  isDifferent = false,
  isCompact = false,
  isLit = false,
  labelRanges = [],
  descriptionRanges = [],
} = defineProps<{
  setting: Setting;
  /**
   * Whether the row sets the open workspace's own value of a setting that every workspace has, as
   * the workspace's page does, and not the value of them all.
   */
  isDifferent?: boolean;
  /** Whether a control that takes lines of its own is drawn small, as among the settings found. */
  isCompact?: boolean;
  /** Whether the row is lit and scrolled to, as the one Settings was opened at. */
  isLit?: boolean;
  /** Where a search fits the label. */
  labelRanges?: Range[];
  /** Where a search fits the description. */
  descriptionRanges?: Range[];
}>();

const emit = defineEmits<{
  /** The user asked for the open workspace's page, where its own value is set. */
  showWorkspace: [];
}>();

const { openWorkspace, workspaceId, readSetting } = useSettings();
const { mutate: saveSetting } = useSaveSetting();
const { mutate: resetSettings } = useResetSettings();

// The lists a setting names that the frontend owns. Go fills the choices of every other one.
const FRONTEND_LISTS: Record<string, SettingChoice[]> = {
  themes: THEMES.map((theme) => ({ value: theme.name, label: theme.label })),
  pages: PAGES.filter((page) => page.isTab).map((page) => ({
    value: page.name,
    label: page.title,
  })),
};
const choices = computed(() => FRONTEND_LISTS[setting.list] ?? setting.choices ?? []);

/** How the control is drawn, which the setting's control and its list of choices decide. */
const shape = computed(() => {
  switch (setting.control) {
    case SettingControl.ControlChoice:
      if (setting.list === "") {
        return "segments";
      }

      return setting.list === "themes" && !isCompact ? "gallery" : "select";
    case SettingControl.ControlTicks:
      return setting.list === "" ? "ticks" : "tally";
    default:
      return setting.control;
  }
});

// The row sets a value for the open workspace alone, or for every workspace. The value shown is
// the row's own while the user changes it, and is saved by itself: once the typing stops, and at
// once for a control that changes in one act. A value set elsewhere, as by a way back or in
// another app window, takes its place and is not saved again.
const TYPED_CONTROLS = [
  SettingControl.ControlNumber,
  SettingControl.ControlPort,
  SettingControl.ControlText,
];
const isShared = computed(() => setting.owner === SettingOwner.$zero);
const isWorkspaces = computed(() => isDifferent || setting.owner === SettingOwner.OwnerWorkspace);
const ownerId = computed(() => (isWorkspaces.value ? workspaceId.value : ""));
const saved = computed(() => (isWorkspaces.value ? setting.value : setting.appValue));
const value = ref(saved.value);

watch(saved, (newSaved) => (value.value = newSaved));
useAutosave(
  value,
  (changed) => {
    if (JSON.stringify(changed) !== JSON.stringify(saved.value)) {
      saveSetting({ key: setting.key, value: changed, workspaceId: ownerId.value });
    }
  },
  TYPED_CONTROLS.includes(setting.control) ? 400 : 0,
);

/**
 * Returns the choices that ticks have ticked. Ticks of a list keep what is not ticked, so that what
 * joins the list later is ticked, and any other ticks keep what is.
 */
function listTicked(kept: unknown[]) {
  return setting.list === ""
    ? kept
    : choices.value.map((choice) => choice.value).filter((choice) => !kept.includes(choice));
}

const ticked = computed({
  get: () => listTicked(value.value),
  set: (newTicked) => (value.value = listTicked(newTicked)),
});

// What the user changed for every workspace has a dot and a way back, to PMT's own value, and
// what the open workspace sets differently a way back to the value of every workspace.
const isChanged = computed(() => !isDifferent && setting.isChanged);

function reset() {
  resetSettings({ keys: [setting.key], workspaceId: ownerId.value });
}

// A setting that every workspace has may be set again for the open one alone.
const menu = computed(() => {
  const workspace = openWorkspace.value;
  if (!isShared.value || isDifferent || setting.isOwn || !workspace) {
    return [];
  }

  return [
    {
      label: `Set it only for ${workspace.name}`,
      avatar: { src: findGameIcon(workspace.game), class: "rounded-sm bg-transparent" },
      onSelect: () => {
        saveSetting({ key: setting.key, value: setting.appValue, workspaceId: workspace.id });
        emit("showWorkspace");
      },
    },
    {
      label: "Back to PMT's own",
      icon: "i-lucide-history",
      disabled: !setting.isChanged,
      onSelect: reset,
    },
  ];
});

function nameChoice(picked: unknown) {
  return choices.value.find((choice) => choice.value === picked)?.label ?? String(picked);
}

/** Returns how many of a list's choices ticks have ticked, as "all 38 checks". */
function countTicked(kept: unknown[]) {
  const total = choices.value.length;
  const count = listTicked(kept).length;

  return `${count === total ? "all" : `${count} of`} ${total} ${setting.list}`;
}

/** Returns a value of the setting in the words its control shows. */
function describeValue(described: unknown) {
  if (typeof described === "boolean") {
    return described ? "on" : "off";
  }
  if (shape.value === "tally") {
    return countTicked(described as unknown[]);
  }
  if (shape.value === SettingControl.ControlIndent) {
    const indent = described as Indent;

    return `${nameChoice(indent.with)}, ${indent.size}`;
  }

  return [described].flat().map(nameChoice).join(", ") || "none";
}

// The gallery's pictures say what the theme sets.
const description = computed(() => {
  if (isDifferent) {
    return `Everywhere: ${describeValue(setting.appValue)}`;
  }

  return shape.value === "gallery" ? "" : setting.description;
});
// The shortcuts are named by their page's title.
const label = computed(() =>
  setting.control === SettingControl.ControlShortcuts ? "" : setting.label,
);

const mode = computed(() => readSetting(SettingKey.ModeSetting, "dark"));
const gameIcon = computed(() => findGameIcon(openWorkspace.value?.game ?? ""));
</script>

<template>
  <SettingsRow
    :description="description"
    :description-ranges="descriptionRanges"
    :is-changed="isChanged"
    :is-lit="isLit"
    :label="label"
    :label-ranges="labelRanges"
  >
    <UButton
      v-if="isShared && !isDifferent && setting.isOwn"
      color="secondary"
      :label="`${openWorkspace?.name} has its own`"
      size="xs"
      variant="link"
      @click="emit('showWorkspace')"
    />
    <UButton
      v-if="isChanged"
      aria-label="Back to PMT's own value"
      class="text-dimmed"
      icon="i-lucide-history"
      size="xs"
      title="Back to PMT's own value"
      variant="ghost"
      @click="reset"
    />

    <USwitch v-if="shape === SettingControl.ControlSwitch" v-model="value" />
    <USelect v-else-if="shape === 'select'" v-model="value" class="w-56" :items="choices" />
    <UTabs
      v-else-if="shape === 'segments'"
      v-model="value"
      :content="false"
      :items="choices"
      variant="pill"
    />
    <UInputNumber
      v-else-if="shape === SettingControl.ControlNumber"
      v-model="value"
      class="w-24"
      :max="setting.max"
      :min="setting.min"
    />
    <UInput
      v-else-if="shape === SettingControl.ControlPort"
      v-model.number="value"
      class="w-28"
      inputmode="numeric"
    />
    <UInput v-else-if="shape === SettingControl.ControlText" v-model="value" class="w-38" />
    <UCheckboxGroup
      v-else-if="shape === 'ticks'"
      v-model="ticked"
      :items="choices"
      orientation="horizontal"
    />
    <template v-else-if="shape === 'tally'">
      <span class="inline-block text-12 text-muted first-letter:uppercase">
        {{ countTicked(value) }}
      </span>
      <UPopover :content="{ align: 'end' }">
        <UButton label="Choose…" size="sm" />
        <template #content>
          <UCheckboxGroup v-model="ticked" class="max-h-96 overflow-y-auto p-3" :items="choices" />
        </template>
      </UPopover>
    </template>
    <template v-else-if="shape === SettingControl.ControlIndent">
      <UTabs
        :content="false"
        :items="choices"
        :model-value="value.with"
        variant="pill"
        @update:model-value="value = { ...value, with: $event }"
      />
      <UInputNumber
        class="w-24"
        :max="setting.max"
        :min="setting.min"
        :model-value="value.size"
        @update:model-value="value = { ...value, size: $event }"
      />
    </template>

    <UButton
      v-if="isShared && isDifferent"
      aria-label="As everywhere"
      icon="i-lucide-x"
      size="xs"
      title="As everywhere"
      variant="ghost"
      @click="reset"
    />
    <UDropdownMenu v-if="menu.length > 0" :content="{ align: 'end' }" :items="menu">
      <UButton
        :aria-label="`More for ${setting.label}`"
        class="absolute top-3.25 -right-7.5 opacity-0 group-hover:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100"
        icon="i-lucide-ellipsis"
        size="xs"
        variant="ghost"
      />
    </UDropdownMenu>

    <template #under>
      <ChoiceGallery
        v-if="shape === 'gallery'"
        v-model="value"
        class="pt-0.5 pb-2"
        :choices="choices"
      >
        <template #default="{ choice }">
          <span
            v-if="choice.value === GAME_THEME && gameIcon"
            class="flex h-13.5 items-center justify-center bg-elevated"
          >
            <img alt="" class="size-6 rounded-chip" :src="gameIcon" />
          </span>
          <span
            v-else
            class="flex h-13.5 bg-(--bg-0)"
            :data-theme="describeTheme(choice.value, mode, openWorkspace?.game ?? '').block"
          >
            <span class="flex w-1/4 flex-col gap-1.25 bg-(--bg-1) px-1.5 py-2.25">
              <span class="h-1 w-9/10 rounded-xs bg-primary" />
              <span class="h-1 w-7/10 rounded-xs bg-(--syn-field)" />
              <span class="h-1 w-4/5 rounded-xs bg-(--syn-field)" />
            </span>
            <span class="flex flex-1 flex-col gap-1.25 p-2.25">
              <span class="h-1 w-1/2 rounded-xs bg-(--syn-name)" />
              <span class="ml-2.25 h-1 w-1/3 rounded-xs bg-(--syn-field)" />
              <span class="ml-2.25 h-1 w-9/20 rounded-xs bg-(--syn-string)" />
              <span class="ml-2.25 h-1 w-1/4 rounded-xs bg-primary" />
            </span>
          </span>
        </template>
      </ChoiceGallery>
      <UInputTags
        v-else-if="shape === SettingControl.ControlList"
        v-model="value"
        class="mt-1 mb-1.5 w-full"
        placeholder="Add one, then Enter"
      />
      <SettingsShortcuts v-else-if="shape === SettingControl.ControlShortcuts" v-model="value" />
    </template>
  </SettingsRow>
</template>
