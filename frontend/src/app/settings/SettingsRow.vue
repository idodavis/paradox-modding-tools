<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef, watch } from "vue";

import { PAGES } from "@/app/pages";
import { describeTheme, THEMES } from "@/app/themes";
import { FRAME_SETTINGS, useSettings } from "@/app/useSettings";
import ChoiceGallery from "@/components/ChoiceGallery.vue";
import MatchedText from "@/components/MatchedText.vue";
import { useAutosave } from "@/lib/useAutosave";
import { useResetSettings, useSaveSetting } from "@/queries/app";
import type { Range } from "@internal/jomini";
import { SettingControl, SettingOwner } from "@services/app";
import type { Setting, SettingChoice } from "@services/app";

import SettingsShortcuts from "./SettingsShortcuts.vue";

const {
  setting,
  isLit = false,
  labelRanges = [],
  descriptionRanges = [],
} = defineProps<{
  setting: Setting;
  /** Whether the row is lit and scrolled to, as the one Settings was opened at. */
  isLit?: boolean;
  /** Where a search fits the label. */
  labelRanges?: Range[];
  /** Where a search fits the description. */
  descriptionRanges?: Range[];
}>();

const { openWorkspace, workspaceId, readSetting, writeSetting } = useSettings();
const { mutate: saveSetting } = useSaveSetting();
const { mutate: resetSettings } = useResetSettings();

// The lists a row names that the frontend owns. Go fills the choices of every other row.
const FRONTEND_LISTS: Record<string, SettingChoice[]> = {
  themes: THEMES.map((theme) => ({ value: theme.name, label: theme.label })),
  pages: PAGES.filter((page) => page.isTab).map((page) => ({
    value: page.name,
    label: page.title,
  })),
};
const choices = computed(() => FRONTEND_LISTS[setting.list] ?? setting.choices ?? []);

// The value shown is the row's own while the user changes it, and is saved by itself: once the
// typing stops, and at once for a control that changes in one act. A value set elsewhere, as by a
// way back or in another app window, takes its place and is not saved again.
const TYPED_CONTROLS = [
  SettingControl.ControlNumber,
  SettingControl.ControlPort,
  SettingControl.ControlText,
];
const value = ref(setting.value);

watch(
  () => setting.value,
  (saved) => (value.value = saved),
);
useAutosave(
  value,
  (changed) => {
    if (JSON.stringify(changed) !== JSON.stringify(setting.value)) {
      writeSetting(setting.key, changed);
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

// A setting of the app's may be set again for the open workspace alone, and whatever was changed
// has a way back.
const isShared = computed(() => setting.owner === SettingOwner.$zero);
const isChanged = computed(() => setting.isChanged || setting.isOwn);
const menu = computed(() =>
  [
    {
      label: `Set for ${openWorkspace.value?.name} alone`,
      isListed: isShared.value && openWorkspace.value && !setting.isOwn,
      onSelect: () =>
        saveSetting({ key: setting.key, value: setting.value, workspaceId: workspaceId.value }),
    },
    {
      label: isShared.value ? "Use the value of every workspace" : "Back to PMT's own",
      isListed: setting.isOwn,
      onSelect: () => resetSettings({ keys: [setting.key], workspaceId: workspaceId.value }),
    },
    {
      label: "Back to PMT's own",
      isListed: setting.isChanged && !setting.isOwn,
      onSelect: () => resetSettings({ keys: [setting.key], workspaceId: "" }),
    },
  ].filter((item) => item.isListed),
);

/** Returns a value of the setting in the words its control shows. */
function describeValue(described: unknown) {
  if (typeof described === "boolean") {
    return described ? "on" : "off";
  }

  const labels = (Array.isArray(described) ? listTicked(described) : [described]).map(
    (one) => choices.value.find((choice) => choice.value === one)?.label ?? String(one),
  );

  return labels.join(", ") || "none";
}

const ownLine = computed(() =>
  isShared.value && setting.isOwn
    ? `Set for ${openWorkspace.value?.name} alone. Everywhere else: ${describeValue(setting.appValue)}.`
    : "",
);

// A control too wide to stand beside the row's words stands under them.
const isWide = computed(
  () =>
    setting.list === "themes" ||
    [
      SettingControl.ControlTicks,
      SettingControl.ControlList,
      SettingControl.ControlShortcuts,
    ].includes(setting.control),
);
const mode = computed(() => readSetting(FRAME_SETTINGS.mode, "dark"));

const settingRow = useTemplateRef("settingRow");

onMounted(() => {
  if (isLit) {
    settingRow.value?.scrollIntoView({ block: "center" });
  }
});
</script>

<template>
  <div
    ref="settingRow"
    class="flex gap-x-4 gap-y-2 rounded-md px-2 py-2.5"
    :class="[isWide ? 'flex-col' : 'items-center', isLit ? 'bg-elevated ring ring-primary' : '']"
  >
    <div class="min-w-0 flex-1">
      <p class="flex items-center gap-1.5 text-highlighted">
        <MatchedText :ranges="labelRanges" :text="setting.label" />
        <span v-if="isChanged" class="size-1.5 rounded-full bg-primary" title="Changed by you" />
        <UDropdownMenu v-if="menu.length > 0" :items="menu">
          <UButton
            :aria-label="`More for ${setting.label}`"
            icon="i-lucide-ellipsis"
            size="xs"
            variant="ghost"
          />
        </UDropdownMenu>
      </p>
      <p class="text-12 text-muted">
        <MatchedText :ranges="descriptionRanges" :text="setting.description" />
      </p>
      <p v-if="ownLine" class="text-12 text-dimmed">{{ ownLine }}</p>
    </div>

    <USwitch v-if="setting.control === SettingControl.ControlSwitch" v-model="value" />
    <ChoiceGallery v-else-if="setting.list === 'themes'" v-model="value" :choices="choices">
      <template #default="{ choice }">
        <span
          class="flex h-16 flex-col gap-1.5 rounded-md border border-default bg-default p-2"
          :data-theme="describeTheme(choice.value, mode, openWorkspace?.game ?? '').block"
        >
          <span class="h-1.5 w-8 rounded-full bg-primary" />
          <span class="h-1.5 w-16 rounded-full bg-accented" />
          <span class="h-1.5 w-12 rounded-full bg-elevated" />
        </span>
      </template>
    </ChoiceGallery>
    <USelect
      v-else-if="setting.control === SettingControl.ControlChoice"
      v-model="value"
      class="w-56"
      :items="choices"
    />
    <UInputNumber
      v-else-if="setting.control === SettingControl.ControlNumber"
      v-model="value"
      class="w-28"
      :max="setting.max"
      :min="setting.min"
    />
    <UInput
      v-else-if="setting.control === SettingControl.ControlPort"
      v-model.number="value"
      class="w-28"
      inputmode="numeric"
    />
    <UInput
      v-else-if="setting.control === SettingControl.ControlText"
      v-model="value"
      class="w-56"
    />
    <UCheckboxGroup
      v-else-if="setting.control === SettingControl.ControlTicks"
      v-model="ticked"
      :items="choices"
      orientation="horizontal"
    />
    <UInputTags
      v-else-if="setting.control === SettingControl.ControlList"
      v-model="value"
      placeholder="Add one, then Enter"
    />
    <SettingsShortcuts v-else v-model="value" />
  </div>
</template>
