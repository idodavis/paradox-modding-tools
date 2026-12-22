<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computedAsync, refDebounced } from "@vueuse/core";
import { computed, type ComputedRef, ref } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import ChoiceGallery from "@/components/ChoiceGallery.vue";
import OriginDot from "@/components/OriginDot.vue";
import { formatError, formatNumber } from "@/lib/format";
import { findDatabaseIcon } from "@/lib/game";
import { ORIGIN_VANILLA } from "@/lib/origin";
import { splitPath } from "@/lib/path";
import { colorizeScript } from "@/lib/syntax";
import { databasesQuery, newDefinitionQuery } from "@/queries/editor";
import { toFileAddress } from "@/queries/workspace";
import type { Fix, NewDefinitionOptions, NewField, NewPicture } from "@internal/loadorder";

const emit = defineEmits<{
  /** The user asked for the definition, with the fix that writes it. Closed any other way, none. */
  close: [fix?: Fix];
}>();

/** How many of the fields that are not ticked show before all are asked for. */
const FEW = 6;
/** How a question stands: its label in a column at the left of its field. */
const QUESTION_UI = { wrapper: "w-26 shrink-0", container: "min-w-0 flex-1" };

const { ownMods, describeOrigin, describePath } = useOpenedWorkspace();
const modItems = computed(() => ownMods.value.map((mod) => ({ label: mod.name, value: mod.id })));

// A new definition is of a database the game has definitions of, which it starts from.
const { data: databases } = useQuery(() => databasesQuery([ORIGIN_VANILLA]));
const databaseItems = computed(() =>
  (databases.value?.[ORIGIN_VANILLA] ?? []).map((database) => ({
    label: database.label,
    value: database.key,
    icon: findDatabaseIcon(database.key),
  })),
);

const database = ref("");
const pickedOrigin = ref("");
const origin = computed(() => pickedOrigin.value || ownMods.value[0]?.id || "");
const name = ref("");
const texts = ref<Record<string, string>>({});
// The fields ticked, by their keys, and undefined while they are those Go marks as the default.
const tickedFields = ref<string[]>();
// What the user gave a field in place of what the game's definitions write most: a picture.
const values = ref<Record<string, string>>({});
// The field whose pictures are open to pick from, and "" for none.
const openPicture = ref("");
const path = ref("");
const isPathChanged = ref(false);
const areAllFieldsShown = ref(false);

// The fields Go marks as the default are ticked until the user ticks others, and Go ticks those
// alone that it is sent, so the first answer's fields give the next question its own.
const fields = computed(() => made.value?.fields ?? []);
const defaultFields = computed(() =>
  fields.value.filter((field) => field.isDefault).map((field) => field.key),
);
const options: ComputedRef<NewDefinitionOptions> = computed(() => ({
  database: database.value,
  origin: origin.value,
  name: name.value,
  texts: texts.value,
  fields: tickedFields.value ?? defaultFields.value,
  values: values.value,
  path: isPathChanged.value ? path.value : "",
}));
const settledOptions = refDebounced(options, 200);
const { data: made, error } = useQuery(() => ({
  ...newDefinitionQuery(settledOptions.value),
  enabled: settledOptions.value.database !== "" && settledOptions.value.origin !== "",
  placeholderData: (previous) => previous,
}));

const pickedDatabase = computed(() =>
  databases.value?.[ORIGIN_VANILLA]?.find((other) => other.key === database.value),
);
const singularLabel = computed(() => pickedDatabase.value?.singularLabel ?? "definition");
const otherTexts = computed(() => (made.value?.texts ?? []).slice(1));
const localizations = computed(() => (made.value?.texts ?? []).filter((text) => text.text !== ""));
const shownFields = computed(() => {
  const ticked = fields.value.filter((field) => field.isTicked);
  const others = fields.value.filter((field) => !field.isTicked);

  return [...ticked, ...(areAllFieldsShown.value ? others : others.slice(0, FEW))];
});

function setDatabase(key: string) {
  database.value = key;
  texts.value = {};
  values.value = {};
  tickedFields.value = undefined;
  isPathChanged.value = false;
}

function tickField(field: NewField, isTicked: boolean) {
  const others = fields.value
    .filter((other) => other.isTicked && other.key !== field.key)
    .map((other) => other.key);

  tickedFields.value = isTicked ? [...others, field.key] : others;
}

/** Returns how many of the game's definitions write a field, and of how many on the first line. */
function describeFieldCount(field: NewField, position: number) {
  const count = formatNumber(made.value?.gameCount ?? 0);
  if (field.field?.required) {
    return "has to be set";
  }

  return `${formatNumber(field.count)} of ${position === 0 ? "the game's " : ""}${count}`;
}

// The fields that start with a picture, each with the pictures it may have in its place.
const pictures = computed(() => (made.value?.pictures ?? []).filter((picture) => picture.texture));

function describePicture(picture: NewPicture) {
  return values.value[picture.field]
    ? "The picture you picked."
    : `The picture the game's ${pickedDatabase.value?.label} use most often.`;
}

function listTextureChoices(picture: NewPicture) {
  return (picture.textures ?? []).map((texture) => ({
    value: texture.value,
    label: splitPath(texture.value).name,
  }));
}

function findTexturePath(picture: NewPicture, value: string) {
  return picture.textures?.find((texture) => texture.value === value)?.path ?? "";
}

function pickPicture(picture: NewPicture, value: string) {
  values.value = { ...values.value, [picture.field]: value };
  openPicture.value = "";
}

function describeFile(filePath: string) {
  return describePath(filePath)?.relativePath || filePath;
}

function changePath() {
  path.value = made.value?.path ?? "";
  isPathChanged.value = true;
}

// The script as its file will hold it, each line indented by the blocks it is in.
const script = computed(() => {
  let depth = 0;

  return (made.value?.lines ?? [])
    .map((line) => {
      depth -= line.startsWith("}") ? 1 : 0;

      const indented = "\t".repeat(Math.max(depth, 0)) + line;

      depth += line.endsWith("{") ? 1 : 0;

      return indented;
    })
    .join("\n");
});
const scriptHtml = computedAsync(() => colorizeScript(script.value), "");
</script>

<template>
  <UModal :title="`New ${singularLabel}`" :ui="{ content: 'sm:max-w-265', body: 'p-0 sm:p-0' }">
    <template #body>
      <div class="flex text-13">
        <div class="flex min-w-0 flex-1 flex-col gap-3.25 px-5 pt-4 pb-4.5">
          <UFormField label="Database" orientation="horizontal" :ui="QUESTION_UI">
            <USelectMenu
              class="w-full"
              :icon="database ? findDatabaseIcon(database) : 'i-lucide-mouse-pointer-click'"
              :items="databaseItems"
              :model-value="database"
              placeholder="Pick what to make"
              :search-input="{ icon: 'i-lucide-search', placeholder: 'Find a database' }"
              :ui="{
                value: 'block first-letter:uppercase',
                itemLabel: 'block first-letter:uppercase',
              }"
              value-key="value"
              @update:model-value="setDatabase(String($event ?? ''))"
            />
          </UFormField>
          <UFormField label="Mod" orientation="horizontal" :ui="QUESTION_UI">
            <USelect
              class="w-full"
              :items="modItems"
              :model-value="origin"
              @update:model-value="pickedOrigin = $event"
            >
              <template #leading>
                <OriginDot :color="describeOrigin(origin).color" />
              </template>
            </USelect>
          </UFormField>
          <UFormField label="Name" orientation="horizontal" :ui="QUESTION_UI">
            <UInput v-model="name" autofocus class="w-full" />
            <template #help>
              What the game shows. The key is made from it{{ made?.key ? ":" : "." }}
              <span v-if="made?.key" class="font-mono text-11.5">{{ made.key }}</span>
            </template>
          </UFormField>
          <UFormField
            v-for="text in otherTexts"
            :key="text.field"
            :label="text.label"
            orientation="horizontal"
            :ui="QUESTION_UI"
          >
            <UInput v-model="texts[text.field]" class="w-full" />
          </UFormField>

          <template v-if="fields.length > 0">
            <p class="mt-1.25 font-semibold text-highlighted">
              Start with
              <span class="ms-1 text-12 font-normal text-dimmed">the game's own words on each</span>
            </p>
            <div
              v-for="(field, position) in shownFields"
              :key="field.key"
              class="flex items-start gap-2"
            >
              <UCheckbox
                class="min-w-0 flex-1"
                :description="field.field?.description"
                :disabled="field.field?.required"
                :label="field.key"
                :model-value="field.isTicked"
                :ui="{
                  wrapper: 'flex min-w-0 gap-2.75',
                  label: 'w-31 shrink-0 font-mono text-12 text-highlighted',
                  description: 'text-12 text-toned',
                }"
                @update:model-value="tickField(field, $event === true)"
              />
              <span class="shrink-0 text-11.5 text-dimmed">
                {{ describeFieldCount(field, position) }}
              </span>
            </div>
            <UButton
              v-if="shownFields.length < fields.length || areAllFieldsShown"
              class="ms-6.75 self-start p-0 text-12"
              color="secondary"
              :label="areAllFieldsShown ? 'Fewer fields' : 'All its fields'"
              variant="link"
              @click="areAllFieldsShown = !areAllFieldsShown"
            />
          </template>
        </div>

        <div class="flex w-121.5 shrink-0 flex-col border-l border-default bg-(--bg-0)">
          <p v-if="error" class="p-4 text-error">{{ formatError(error) }}</p>
          <p v-else-if="!made" class="p-4 text-dimmed">Pick a database to see what is written.</p>
          <template v-else>
            <div class="flex h-8 items-center gap-2 bg-default px-2.5 text-12">
              <UIcon class="size-3.5 shrink-0 text-dimmed" name="i-lucide-file-code" />
              <UInput v-if="isPathChanged" v-model="path" autofocus class="flex-1" size="xs" />
              <template v-else>
                <span class="min-w-0 flex-1 truncate">{{ describeFile(made.path) }}</span>
                <UButton label="Change" size="xs" variant="ghost" @click="changePath" />
              </template>
            </div>
            <!-- eslint-disable-next-line vue/no-v-html -->
            <pre class="overflow-x-auto px-4.5 pt-2 pb-2.5 font-mono text-12" v-html="scriptHtml" />
            <div
              v-for="picture in pictures"
              :key="picture.field"
              class="flex items-center gap-3 px-4.5 pb-3.5 text-12 text-dimmed"
            >
              <img
                alt=""
                class="h-11 w-27.5 shrink-0 rounded-md object-contain"
                :src="toFileAddress(picture.texture, 96)"
              />
              <span class="min-w-0 flex-1">
                <span class="font-mono text-highlighted">{{ picture.field }}</span>
                {{ describePicture(picture) }}
              </span>
              <UPopover
                v-if="picture.textures?.length"
                :open="openPicture === picture.field"
                @update:open="openPicture = $event ? picture.field : ''"
              >
                <UButton label="Pick another" size="xs" />
                <template #content>
                  <ChoiceGallery
                    class="max-h-80 w-120 overflow-y-auto p-3"
                    :choices="listTextureChoices(picture)"
                    :model-value="values[picture.field] ?? ''"
                    @update:model-value="pickPicture(picture, $event)"
                  >
                    <template #default="{ choice }">
                      <img
                        alt=""
                        class="aspect-square w-full object-contain"
                        loading="lazy"
                        :src="toFileAddress(findTexturePath(picture, choice.value), 80)"
                      />
                    </template>
                  </ChoiceGallery>
                </template>
              </UPopover>
            </div>
            <template v-if="localizations.length">
              <div
                class="flex h-8 items-center gap-2 border-t border-default bg-default px-2.5 text-12"
              >
                <UIcon class="size-3.5 shrink-0 text-dimmed" name="i-lucide-file" />
                <span class="min-w-0 flex-1 truncate">{{
                  describeFile(made.localizationPath)
                }}</span>
              </div>
              <pre class="overflow-x-auto px-4.5 pt-2 pb-2.5 font-mono text-12"><template
                v-for="localization in localizations"
                :key="localization.key"
              ><span class="text-(--syn-field)">{{ localization.key }}</span>: <span
                class="text-(--syn-string)"
              >"{{ localization.text }}"</span>
</template></pre>
            </template>
          </template>
        </div>
      </div>
    </template>
    <template #footer>
      <span v-if="made?.refusal" class="me-auto text-12 text-dimmed">{{ made.refusal }}</span>
      <UButton label="Cancel" variant="ghost" @click="emit('close')" />
      <UButton
        color="primary"
        :disabled="!made || made.refusal !== ''"
        label="Create and open"
        variant="solid"
        @click="emit('close', made?.fix)"
      />
    </template>
  </UModal>
</template>
