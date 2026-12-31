<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { groupBy } from "es-toolkit";
import { computed, shallowRef, watch } from "vue";

import { bytes, describeCount } from "@/lib/format";
import { ignoreQuery, ignoreRulesQuery, uploadQuery } from "@/queries/publish";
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
const { data: ignoreRules } = useQuery(ignoreRulesQuery);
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
const excluded = computed(() => Object.keys(upload.value?.excluded ?? {}).sort());
/** Every ignore rule with the files it leaves out, then each other reason a file is left out for, with its files. */
const exclusions = computed(() => {
  const byReason = groupBy(
    excluded.value,
    (relativePath) => upload.value?.excluded?.[relativePath] ?? "",
  );
  const ruleRows = (ignoreRules.value ?? []).map((row) => ({
    ...row,
    files: byReason[row.reason] ?? [],
  }));
  const others = Object.entries(byReason)
    .filter(([reason]) => !ruleRows.some((row) => row.reason === reason))
    .map(([reason, files]) => ({ rule: "", reason, files }));

  return [...ruleRows, ...others];
});
const tabs = computed(() => [
  {
    label: `Sent (${describeCount(included.value.length)})`,
    value: "included",
    icon: "i-lucide-upload",
  },
  {
    label: `Left out (${describeCount(excluded.value.length)})`,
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
    title="What an Upload Sends"
    description="The files of the next upload, the files it leaves out, and the rule that leaves each one out."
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
        <div v-else class="flex min-h-0 grow flex-col gap-2 overflow-y-auto">
          <section
            v-for="row in exclusions"
            :key="`${row.rule}:${row.reason}`"
            class="flex flex-col gap-1.5 rounded-lg border border-default bg-muted px-3 py-2.5 text-12"
          >
            <p class="text-dimmed">
              <code
                v-if="row.rule"
                class="me-1.5 rounded-sm bg-elevated px-1 py-px font-mono text-default"
              >
                {{ row.rule }}
              </code>
              {{ row.reason }}
            </p>
            <p
              v-for="file in row.files"
              :key="file"
              class="truncate font-mono text-toned"
              :title="file"
            >
              {{ file }}
            </p>
            <p v-if="!row.files.length" class="text-11 text-dimmed">Nothing in this mod.</p>
          </section>
        </div>
      </div>

      <div class="flex min-h-0 w-88 shrink-0 flex-col gap-5 overflow-y-auto">
        <section class="flex flex-col gap-2">
          <span class="text-12 font-medium text-toned">The Mod's Own Patterns</span>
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
