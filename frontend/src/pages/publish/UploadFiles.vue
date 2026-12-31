<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { groupBy, sortBy } from "es-toolkit";
import { computed, shallowRef, watch } from "vue";

import { bytes, describeCount } from "@/lib/format";
import { ignoreQuery, uploadQuery } from "@/queries/publish";
import { useSettingsStore } from "@/stores/settings";
import { useWorkspaceStore } from "@/stores/workspace";
import * as publish from "@services/publish/service";
import type { Mod } from "@services/workspace/models";

const { mod, listingKey } = defineProps<{ mod: Mod; listingKey: string }>();
const open = defineModel<boolean>("open", { required: true });

const workspace = useWorkspaceStore();
const settings = useSettingsStore();
const tab = shallowRef("included");

const enabled = computed(() => open.value && workspace.isOpen());
const { data: upload, refetch: refetchUpload } = useQuery(() => ({
  ...uploadQuery({ modId: mod.id, key: listingKey }),
  enabled: enabled.value,
}));
// The mod's own patterns: the text of its .workshop-ignore file, "" when the
// folder has none.
const { data: ignore, refetch: refetchIgnore } = useQuery(() => ({
  ...ignoreQuery(mod.id),
  enabled: enabled.value,
}));

const included = computed(() => upload.value?.files?.map((file) => file.relativePath) ?? []);
const excluded = computed(() => sortBy(Object.entries(upload.value?.excluded ?? {}), [0]));
/** The ignore rules by where they stand, each time with the files that they leave out. */
const ignoreRules = computed(() => {
  const byName = groupBy(excluded.value, ([, rule]) => rule?.file ?? "");

  return (upload.value?.ignoreRules ?? []).map((row) => ({
    ...row,
    // PMT's own rules are in no file, so their lines say nothing.
    isFile: row.name.startsWith("."),
    files: byName[row.name] ?? [],
  }));
});
const tabs = computed(() => [
  {
    label: `Included Files (${describeCount(included.value.length)})`,
    value: "included",
    icon: "i-lucide-upload",
  },
  {
    label: `Ignored Files (${describeCount(excluded.value.length)})`,
    value: "excluded",
    icon: "i-lucide-eye-off",
  },
]);

// The mod's own patterns as typed, while the file has others.
const typed = shallowRef<string>();
// Writes the patterns to the file, then lists again what an upload sends.
const { mutate: writeIgnore } = useMutation({
  mutation: (text: string) => publish.WriteIgnore(mod.id, text),
  onSuccess: async (_, text) => {
    await Promise.all([refetchIgnore(), refetchUpload()]);
    if (typed.value === text) typed.value = undefined;
  },
});
// Escape takes the box away without a blur.
watch(open, (isOpen) => !isOpen && save());

function type(text: string): void {
  typed.value = text === (ignore.value ?? "") ? undefined : text;
}

function save(): void {
  if (typed.value !== undefined) writeIgnore(typed.value);
}
</script>

<template>
  <UModal
    v-model:open="open"
    title="Upload Contents"
    description="The files of the next upload, the files it ignores, and the rule that ignores each one."
    :ui="{
      content: 'h-[min(48rem,90vh)] sm:max-w-[min(70rem,92vw)]',
      body: 'flex min-h-0 grow gap-6 overflow-hidden',
    }"
  >
    <template #body>
      <div class="flex min-h-0 min-w-0 grow basis-0 flex-col gap-2">
        <UTabs
          :model-value="tab"
          :items="tabs"
          :content="false"
          size="sm"
          class="shrink-0"
          @update:model-value="tab = `${$event}`"
        />
        <p v-if="tab === 'included' && upload?.bytes" class="shrink-0 text-12 text-dimmed">
          {{ bytes(upload.bytes) }} in all
        </p>
        <UScrollArea
          v-if="tab === 'included'"
          v-slot="{ item }"
          :items="included"
          :virtualize="{ estimateSize: settings.toPixels(1.75), skipMeasurement: true }"
          class="min-h-0 grow rounded-lg border border-default bg-muted"
        >
          <div class="flex h-7 items-center px-3 font-mono text-12 text-toned">
            <span class="min-w-0 truncate" :title="item">{{ item }}</span>
          </div>
        </UScrollArea>
        <template v-else>
          <p class="shrink-0 text-12 text-dimmed">
            Checked from top to bottom. The first list that matches a file ignores it.
          </p>
          <ol class="flex min-h-0 grow flex-col divide-y divide-default overflow-y-auto text-12">
            <li v-for="(row, index) in ignoreRules" :key="row.name" class="flex gap-3 py-2.5">
              <span class="text-dimmed tabular-nums">{{ index + 1 }}</span>
              <div class="flex min-w-0 grow flex-col gap-1.5">
                <p class="text-dimmed">
                  <b class="font-medium text-highlighted">{{ row.name }}</b> {{ row.reason }}
                </p>
                <p v-if="row.rules?.length" class="flex flex-wrap gap-x-3 gap-y-1 text-dimmed">
                  <span v-for="rule in row.rules" :key="rule.line">
                    <span v-if="row.isFile" class="me-1">line {{ rule.line }}</span>
                    <code class="rounded-sm bg-accented px-1 py-px font-mono text-default">{{
                      rule.text
                    }}</code>
                  </span>
                </p>
                <p v-for="[file, rule] in row.files" :key="file" class="flex items-center gap-2">
                  <span class="min-w-0 grow truncate font-mono text-toned" :title="file">{{
                    file
                  }}</span>
                  <span class="shrink-0 text-dimmed">
                    <span v-if="row.isFile" class="me-1">line {{ rule?.line }}</span>
                    <code class="rounded-sm bg-accented px-1 py-px font-mono text-default">{{
                      rule?.text
                    }}</code>
                  </span>
                </p>
                <p v-if="!row.files.length" class="text-dimmed">
                  {{ row.missing ? "No such file in this mod" : "Nothing in this mod" }}
                </p>
              </div>
            </li>
          </ol>
        </template>
      </div>

      <div class="flex min-h-0 w-88 shrink-0 flex-col gap-5 overflow-y-auto">
        <section class="flex flex-col gap-2">
          <span class="text-12 font-medium text-toned">Ignore Rules</span>
          <UTextarea
            :model-value="typed ?? ignore ?? ''"
            :rows="6"
            placeholder="Gitignore patterns, one per line, such as gfx/source/**"
            class="w-full font-mono"
            @update:model-value="type(`${$event}`)"
            @blur="save()"
          />
          <span class="text-11 text-dimmed">
            Kept in <span class="font-mono text-toned">.workshop-ignore</span> in the mod's folder.
          </span>
        </section>

        <p class="flex items-start gap-2 rounded-lg bg-muted p-3 text-12 text-dimmed">
          <UIcon name="i-lucide-info" class="mt-0.5 size-3.5 shrink-0" />
          <span>
            PMT keeps the mod's Workshop page in
            <span class="font-mono text-toned">.workshop/</span> inside the mod. An upload never
            sends it.
          </span>
        </p>
      </div>
    </template>
  </UModal>
</template>
