<script setup lang="ts">
/**
 * AboutStore is "Sobre a loja": the opening hours, the pickup address and the
 * store's own fields (up to five), each with its title and text. Empty fields
 * are not shown, and a store with none shows nothing. Every value is the
 * owner's plain text, shown as text and never as HTML.
 */
import type { StoreInfo } from '@encomendo/api'
import { computed, useId } from 'vue'

const props = defineProps<{
  info: StoreInfo
}>()

const fields = computed(() => {
  const own = props.info.extra.filter((field) => field.title !== '' && field.text !== '')
  return [
    { title: 'Horário', text: props.info.hours ?? '' },
    { title: 'Retirada', text: props.info.pickupAddress ?? '' },
    ...own,
  ].filter((field) => field.text !== '')
})

const titleId = useId()
</script>

<template>
  <section
    v-if="fields.length > 0"
    class="about"
    :aria-labelledby="titleId"
  >
    <h2
      :id="titleId"
      class="about__title"
    >
      Sobre a loja
    </h2>
    <dl class="about__fields">
      <div
        v-for="(field, index) in fields"
        :key="index"
        class="about__field"
      >
        <dt class="about__name">
          {{ field.title }}
        </dt>
        <dd class="about__text">
          {{ field.text }}
        </dd>
      </div>
    </dl>
  </section>
</template>

<style scoped>
.about {
  padding: 16px;
}
.about__title {
  margin: 0 0 12px;
  font-size: 20px;
}
.about__fields {
  display: grid;
  gap: 12px;
  margin: 0;
}
.about__name {
  font-weight: 600;
}
.about__text {
  margin: 0;
  white-space: pre-line;
  overflow-wrap: anywhere;
}
</style>
