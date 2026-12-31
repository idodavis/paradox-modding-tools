<script setup lang="ts">
import type { DropdownMenuItem, TabsItem } from "@nuxt/ui";
import { useMutation } from "@pinia/colada";
import { until } from "@vueuse/core";
import { Dialogs } from "@wailsio/runtime";
import { computed, nextTick, shallowRef, useTemplateRef, watch } from "vue";

import RichEditor, { toMarkdown } from "@/components/RichEditor.vue";
import { copyText, toast } from "@/lib/feedback";
import { plural } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { bbcodeQuery, htmlQuery } from "@/queries/publish";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Comparison, Listing } from "@services/publish/models";
import * as publish from "@services/publish/service";

/** An Export is a format the description is copied or saved in, with how its text is made from the BBCode. */
interface Export {
  label: string;
  file: string;
  note: string;
  write: (bbcode: string) => Promise<string>;
}

/** The description's two views. */
const VIEWS: TabsItem[] = [
  { label: "Visual", value: "visual" },
  { label: "BBCode", value: "bbcode" },
];
/** The notice in each view when the visual editor would change the description. */
const LOSSY_NOTES: Record<string, string> = {
  visual:
    "Editing here changes some of this description's line breaks or markup to the visual editor's own.",
  bbcode:
    "The visual editor would change some of this description's line breaks or markup, so it opened as BBCode. " +
    "Choose Visual to edit it there anyway.",
};
/** The formats the description exports to. Paradox Mods takes the BBCode, pasted in the Paradox Launcher. */
const EXPORTS: Export[] = [
  {
    label: "BBCode",
    file: "description.bbcode",
    note: "Paste it in the Paradox Launcher for Paradox Mods.",
    write: (bbcode) => Promise.resolve(bbcode),
  },
  {
    label: "Markdown",
    file: "description.md",
    note: "",
    write: async (bbcode) => toMarkdown((await loadQuery(htmlQuery(bbcode))) ?? ""),
  },
];

const {
  modId,
  listingKey,
  comparison = undefined,
} = defineProps<{ modId: string; listingKey: string; comparison?: Comparison }>();
const listing = defineModel<Listing>("listing", { required: true });

const workspace = useWorkspaceStore();
const view = shallowRef("visual");
// Once the user picks the view, it never switches on its own.
const chosen = shallowRef(false);
const lossy = shallowRef(false);
const html = shallowRef<string>();
// The BBCode that the visual editor was drawn from, or last made.
let visualText = "";
// Counts the drawings, so one that ends late is dropped.
let drawing = 0;
const visual = useTemplateRef("visual");
const editor = computed(() => visual.value?.editor);
const toolbarSpot = useTemplateRef<HTMLElement>("toolbarSpot");

const placeholder = computed(() =>
  listing.value.collection
    ? "Describe the collection for players. While this is empty, an upload changes only the load order in Steam's description."
    : "Describe the mod for players. While this is empty, an upload leaves Steam's description as it is.",
);
const description = computed({
  get: () => listing.value.description,
  set: (text) => (listing.value = { ...listing.value, description: text }),
});
const words = computed(
  () =>
    description.value
      .replace(/\[\/?[^\]]*\]/g, " ")
      .split(/\s+/)
      .filter(Boolean).length,
);
const onWorkshop = computed(() =>
  (listing.value.dependencies ?? []).filter((mod) => mod.workshopId),
);
const steamText = computed(() => (description.value ? "" : (comparison?.steam?.description ?? "")));
const exportItems = computed<DropdownMenuItem[][]>(() => [
  EXPORTS.map((format) => ({
    label: `Copy as ${format.label}`,
    icon: "i-lucide-copy",
    disabled: !description.value,
    onSelect: () => copyAs(format),
  })),
  EXPORTS.map((format) => ({
    label: `Save as ${format.label}…`,
    icon: "i-lucide-download",
    disabled: !description.value,
    onSelect: () => saveAs(format),
  })),
]);

const { mutate: convert } = useMutation({
  mutation: (text: string) => publish.ToBBCode(text),
  onSuccess: (bbcode, text) => {
    if (text !== html.value || bbcode === description.value) return;
    visualText = bbcode;
    description.value = bbcode;
  },
});
const { mutate: copyAs } = useMutation({
  mutation: async (format: Export) =>
    copyText(await format.write(description.value), format.label, format.note),
});
const { mutate: saveAs } = useMutation({
  mutation: async (format: Export) => {
    const target = await Dialogs.SaveFile({
      Title: `Save the description as ${format.label}`,
      Directory: workspace.listMods().find((mod) => mod.id === modId)?.dir ?? "",
      Filename: format.file,
      ButtonText: "Save",
    });
    if (!target) return;
    await publish.ExportDescription(target, await format.write(description.value));
    toast?.add({
      title: `The description saved as ${format.label}`,
      description: target,
      color: "success",
    });
  },
});

watch([() => modId, () => listingKey], () => {
  html.value = undefined;
  lossy.value = false;
  chosen.value = false;
  view.value = "visual";
});
watch([() => modId, () => listingKey, view], () => showDescription(description.value), {
  immediate: true,
});
// What is typed here is not drawn again, which would move the caret. Another text is, as an agent's.
watch(description, (text) => {
  if (text !== visualText) void showDescription(text);
});

/** showDescription draws BBCode in the visual editor and notes whether the editor would change it. */
async function showDescription(bbcode: string): Promise<void> {
  if (view.value !== "visual") return;
  const turn = ++drawing;
  visualText = bbcode;

  // An open editor would take the new text as an edit.
  html.value = undefined;
  const drawn = await loadQuery(htmlQuery(bbcode));
  if (turn !== drawing) return;
  html.value = drawn;
  await nextTick();
  const visualEditor = await until(editor).toBeTruthy({ timeout: 2000 });
  if (!visualEditor) return;
  const roundTrip = await loadQuery(
    htmlQuery((await loadQuery(bbcodeQuery(visualEditor.getHTML()))) ?? ""),
  );
  if (turn !== drawing) return;
  lossy.value = roundTrip !== drawn;
  if (lossy.value && !chosen.value) view.value = "bbcode";
}

/** choose shows the view the user picked and keeps it. */
function choose(choice: string | number): void {
  chosen.value = true;
  view.value = `${choice}`;
}

/** change keeps the visual editor's HTML and writes its BBCode to the listing. */
function change(text: string): void {
  html.value = text;
  lossy.value = false;
  convert(text);
}

/** copySteamText starts the description from Steam's text. */
function copySteamText(): void {
  description.value = steamText.value;
  chosen.value = false;
}
</script>

<template>
  <div class="rounded-lg border border-default bg-(--bg-0)">
    <div
      class="sticky top-0 z-10 flex h-9 items-center gap-0.5 rounded-t-lg border-b border-default bg-elevated px-1.5"
    >
      <span ref="toolbarSpot" class="contents" />
      <span class="grow" />
      <UButton
        v-if="steamText"
        label="Start from Steam's text"
        size="xs"
        variant="ghost"
        class="me-1.5"
        @click="copySteamText"
      />
      <span class="me-2 shrink-0 text-11 whitespace-nowrap text-dimmed">{{
        plural(words, "word")
      }}</span>
      <UDropdownMenu :items="exportItems" :content="{ align: 'end' }">
        <UButton label="Export" icon="i-lucide-share" size="xs" variant="ghost" class="me-1.5" />
      </UDropdownMenu>
      <UTabs
        :model-value="view"
        :items="VIEWS"
        :content="false"
        size="xs"
        @update:model-value="choose"
      />
    </div>
    <p v-if="lossy" class="border-b border-default px-5.5 py-1.5 text-12 text-warning">
      {{ LOSSY_NOTES[view] }}
    </p>
    <RichEditor
      v-if="view === 'visual' && html !== undefined"
      ref="visual"
      :model-value="html"
      content-type="html"
      :placeholder="placeholder"
      :toolbar="toolbarSpot"
      :ui="{ content: [listing.collection ? 'min-h-24' : 'min-h-96', 'px-5.5 py-4'] }"
      @update:model-value="change(String($event))"
    />
    <UTextarea
      v-else-if="view === 'bbcode'"
      v-model="description"
      autoresize
      :rows="listing.collection ? 5 : 20"
      :maxrows="0"
      variant="none"
      :placeholder="placeholder"
      class="w-full [&_textarea]:px-5.5 [&_textarea]:py-4 [&_textarea]:font-mono [&_textarea]:text-12"
    />
    <section v-if="listing.collection" class="px-5.5 pb-5 text-14">
      <!-- The visual editor's own column. -->
      <div :class="view === 'visual' && 'mx-auto w-159.75 max-w-full'">
        <h3 class="flex items-baseline gap-2.5 text-18 font-semibold text-highlighted">
          Load Order
          <span class="text-11 font-normal text-dimmed">PMT writes this list at each upload.</span>
        </h3>
        <ol class="mt-2 list-decimal ps-6 leading-6 text-toned">
          <li v-for="mod in onWorkshop" :key="mod.workshopId">{{ mod.name }}</li>
        </ol>
      </div>
    </section>
  </div>
</template>
