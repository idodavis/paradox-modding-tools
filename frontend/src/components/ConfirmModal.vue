<script setup lang="ts">
import { keepMovedFocus } from "@/lib/focus";

const {
  title,
  body,
  confirm,
  alternative = "",
  destructive = false,
} = defineProps<{
  title: string;
  body: string;
  confirm: string;
  alternative?: string;
  destructive?: boolean;
}>();
const emit = defineEmits<{
  /** True to confirm, "alternative" for a second action, which discards or deletes, false to cancel. */
  close: [choice: boolean | "alternative"];
}>();
</script>

<template>
  <UModal
    :title="title"
    :description="body"
    :content="{ onCloseAutoFocus: keepMovedFocus }"
    @update:open="(open) => !open && emit('close', false)"
  >
    <template #footer>
      <span class="grow" />
      <UButton label="Cancel" @click="emit('close', false)" />
      <UButton
        v-if="alternative"
        :label="alternative"
        color="error"
        variant="ghost"
        @click="emit('close', 'alternative')"
      />
      <UButton
        :label="confirm"
        :color="destructive ? 'error' : 'primary'"
        :variant="destructive ? 'soft' : 'solid'"
        @click="emit('close', true)"
      />
    </template>
  </UModal>
</template>
