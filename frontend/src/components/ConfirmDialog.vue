<script setup lang="ts">
const { cancelLabel = "Cancel", isDestructive = false } = defineProps<{
  title: string;
  description: string;
  /** The words of the button that goes ahead, as "Remove". */
  confirmLabel: string;
  /** The words of the button that does not, where the question is between two ways on. */
  cancelLabel?: string;
  /** Whether going ahead destroys something, which draws its button in red words on dim red. */
  isDestructive?: boolean;
}>();

const emit = defineEmits<{
  /** The user answered: true to go ahead. */
  close: [isConfirmed: boolean];
}>();
</script>

<template>
  <UModal
    :description="description"
    :title="title"
    :ui="{ description: 'pe-6', footer: 'justify-end' }"
  >
    <template #footer>
      <UButton :label="cancelLabel" @click="emit('close', false)" />
      <UButton
        :color="isDestructive ? 'error' : 'primary'"
        :label="confirmLabel"
        :variant="isDestructive ? 'soft' : 'solid'"
        @click="emit('close', true)"
      />
    </template>
  </UModal>
</template>
