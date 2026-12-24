<script setup lang="ts">
const {
  otherLabel = "",
  isDestructive = false,
  isOtherDestructive = false,
} = defineProps<{
  title: string;
  description: string;
  /** The words of the button that goes ahead, as "Remove". */
  confirmLabel: string;
  /** The words of the button for the other way on, where the question is between two. */
  otherLabel?: string;
  /** Whether going ahead destroys something, which draws its button in red. */
  isDestructive?: boolean;
  /** Whether the other way on destroys something, which draws its button the same. */
  isOtherDestructive?: boolean;
}>();

const emit = defineEmits<{
  /** The user answered: true to go ahead, false for the other way on, undefined to cancel. */
  close: [isConfirmed: boolean | undefined];
}>();
</script>

<template>
  <UModal :description="description" :title="title" :ui="{ content: 'max-w-140' }">
    <template #footer>
      <UButton label="Cancel" @click="emit('close', undefined)" />
      <UButton
        v-if="otherLabel"
        :color="isOtherDestructive ? 'error' : 'neutral'"
        :label="otherLabel"
        :variant="isOtherDestructive ? 'soft' : 'outline'"
        @click="emit('close', false)"
      />
      <UButton
        :color="isDestructive ? 'error' : 'primary'"
        :label="confirmLabel"
        :variant="isDestructive ? 'soft' : 'solid'"
        @click="emit('close', true)"
      />
    </template>
  </UModal>
</template>
