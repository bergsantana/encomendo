<script setup lang="ts">
/**
 * FormGroup is one themed block of an item or kit form (identity, sourcing and
 * lead time, price, storefront content): a hairline above it, an optional
 * `<h3>` and the fields. The drawer is already the sheet, so a group is never
 * a box (admin v2). A part that brings its own `<legend>` (the kit's items,
 * "Peso e medidas") goes in without a title and keeps that legend as its
 * heading, set at the same size by its own styles.
 */
defineProps<{
  /** title is the pt-BR heading; leave it out when the content has its own legend. */
  title?: string
}>()
</script>

<template>
  <section class="form-group">
    <h3
      v-if="title"
      class="form-group__title"
    >
      {{ title }}
    </h3>
    <slot />
  </section>
</template>

<style scoped>
.form-group {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
  padding-top: var(--enc-space-4);
  border-top: 1px solid var(--enc-hairline);
}
.form-group__title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
}
</style>
