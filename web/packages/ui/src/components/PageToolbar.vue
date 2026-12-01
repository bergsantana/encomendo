<script setup lang="ts">
/**
 * PageToolbar is the row of filters and actions above a list: the search and
 * the switches that narrow the list on the left (the default slot), and the
 * button that adds to it on the right (the `end` slot). Controls line up on
 * their bottom edge, so a field with a label sits level with a bare button.
 * On a phone it is one column, in the order the slots are written.
 */
defineProps<{
  /** Accessible name of the group, such as "Filtros dos pedidos". */
  label?: string
}>()
</script>

<template>
  <div
    class="enc-toolbar"
    role="group"
    :aria-label="label"
  >
    <div class="enc-toolbar__filters">
      <slot />
    </div>
    <div
      v-if="$slots.end"
      class="enc-toolbar__end"
    >
      <slot name="end" />
    </div>
  </div>
</template>

<style scoped>
.enc-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  justify-content: space-between;
  gap: var(--enc-space-3) var(--enc-space-4);
  width: 100%;
}
.enc-toolbar__filters {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: var(--enc-space-3) var(--enc-space-4);
  min-width: 0;
}
.enc-toolbar__end {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .enc-toolbar,
  .enc-toolbar__filters {
    flex-direction: column;
    align-items: stretch;
  }
  .enc-toolbar__end {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
