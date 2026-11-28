<script setup lang="ts">
/**
 * HomeSections is what the store page's home shows under the header: the two
 * big choices "Kits prontos" and "Monte o seu" (only when both sections are
 * on; with one on, the page opens it directly), and the "Acompanhar pedido"
 * box where a client pastes the link of an order (when that section is on).
 * The words in the hints are the store's own. It emits what was chosen and
 * never reads or opens a link itself.
 */
import type { StoreSections, StoreWords } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

const props = defineProps<{
  sections: StoreSections
  words: StoreWords
}>()

const emit = defineEmits<{
  /** choose says which section the client picked: `kits` or `build`. */
  choose: [section: 'kits' | 'build']
  /** track carries what the client pasted into "Acompanhar pedido". */
  track: [link: string]
}>()

const bothOn = computed(() => props.sections.kits && props.sections.build)
const link = ref('')
const trackId = useId()
const titleId = useId()

function track(): void {
  const pasted = link.value.trim()
  if (pasted !== '') emit('track', pasted)
}
</script>

<template>
  <div class="home">
    <div
      v-if="bothOn"
      class="home__choices"
    >
      <button
        type="button"
        class="home__choice"
        @click="emit('choose', 'kits')"
      >
        <strong>Kits prontos</strong>
        <span>Escolha um kit montado pela loja.</span>
      </button>
      <button
        type="button"
        class="home__choice"
        @click="emit('choose', 'build')"
      >
        <strong>Monte o seu</strong>
        <span>Escolha {{ words.item }} por {{ words.item }}.</span>
      </button>
    </div>
    <section
      v-if="sections.tracking"
      class="home__track"
      :aria-labelledby="titleId"
    >
      <h2
        :id="titleId"
        class="home__title"
      >
        Acompanhar pedido
      </h2>
      <form
        class="home__form"
        @submit.prevent="track"
      >
        <label
          :for="trackId"
          class="home__label"
        >Tem o link do pedido? Cole aqui.</label>
        <input
          :id="trackId"
          v-model="link"
          class="home__input"
          type="text"
          inputmode="url"
          autocomplete="off"
        >
        <BaseButton type="submit">
          Abrir
        </BaseButton>
      </form>
    </section>
  </div>
</template>

<style scoped>
.home {
  display: grid;
  gap: 16px;
}
.home__choices {
  display: grid;
  gap: 8px;
}
.home__choice {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
  min-height: var(--enc-control-height, 48px);
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.home__track {
  display: grid;
  gap: 8px;
}
.home__title {
  margin: 0;
  font-size: 18px;
}
.home__form {
  display: grid;
  align-items: start;
  gap: 8px;
}
.home__label {
  color: var(--enc-ink-secondary);
}
.home__input {
  height: var(--enc-control-height, 48px);
  padding: 0 12px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
</style>
