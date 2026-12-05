<script setup lang="ts">
/**
 * ListSheet is the white sheet a table of records stands on (admin v2): a
 * hairline edge, 8 px corners and the table's own padding at its sides, so a
 * list reads as one block on the ground beside the page's other sheets. At
 * phone width the table turns into cards that carry their own edge (the
 * `enc-cards` class), so the sheet drops its chrome rather than draw a card
 * inside a card. Never put a sheet inside it.
 */
</script>

<template>
  <div class="list-sheet">
    <slot />
  </div>
</template>

<style scoped>
.list-sheet {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  padding: 0 19px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
/* The first and last cells line up with the sheet's padding, and the last row needs no rule under it. */
.list-sheet :deep(table) {
  width: 100%;
}
.list-sheet :deep(tbody tr:last-child > :is(td, th)) {
  border-bottom: 0;
}
.list-sheet :deep(tr > :first-child) {
  padding-left: 0;
}
.list-sheet :deep(tr > :last-child) {
  padding-right: 0;
}

@media (max-width: 640px) {
  .list-sheet {
    padding: 0;
    border: 0;
    border-radius: 0;
    background: none;
  }
}
</style>
