<script setup lang="ts">
const { isDestructive = false } = defineProps<{
  title: string;
  description: string;
  /** The words of the button that goes ahead, as "Remove". */
  confirmLabel: string;
  /** Whether going ahead destroys something, which draws its button red. */
  isDestructive?: boolean;
}>();

const emit = defineEmits<{
  /** The user answered: true to go ahead. */
  close: [isConfirmed: boolean];
}>();
</script>

<template>
  <UModal :description="description" :title="title" :ui="{ footer: 'justify-end' }">
    <template #footer>
      <UButton label="Cancel" @click="emit('close', false)" />
      <UButton
        :color="isDestructive ? 'error' : 'primary'"
        :label="confirmLabel"
        variant="solid"
        @click="emit('close', true)"
      />
    </template>
  </UModal>
</template>
