<script setup lang="ts">
/**
 * StyleCards is "Estilo da página": a radio group with "Padrão" first and
 * then the styles of the Modelo in use that the web registry has code for (a
 * key the server sends and the registry lacks is not offered, and a page
 * saved with one reads as Padrão, ADR 0036). The style in use is marked "Em
 * uso". Choosing a card only changes the draft; "Salvar" on the tab saves it.
 * Esportiva suggests the swatch "Vinho", offered as a button, never applied
 * by itself: a style never changes "Cor da loja".
 */
import type { PaletteColour, TemplatePresentation } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { paletteNames, presentationFor } from '@encomendo/storefront'
import { computed, useId } from 'vue'

import { padraoName } from '../store'

const props = defineProps<{
  /** presentations are the styles of the Modelo in use, Padrão not included, in display order. */
  presentations: readonly TemplatePresentation[]
  /** inUse is the key of the style the page is saved with; empty is Padrão. */
  inUse: string
  /** error is the server's refusal of the chosen style. */
  error?: string | null
}>()

/** presentationKey is the style drafted; empty is Padrão. */
const presentationKey = defineModel<string>('presentationKey', { required: true })
/** colour is the draft "Cor da loja", only ever changed by "Usar {cor}". */
const colour = defineModel<PaletteColour>('colour', { required: true })

const prefix = useId()

/**
 * suggestions are the swatches a style asks for when the registry entry does
 * not say so (Esportiva suggests Vinho, docs/product/design-document.md,
 * "Estilo da página"); the registry's own `suggestedColour` wins when set.
 */
const suggestions: ReadonlyMap<string, PaletteColour> = new Map([['motos_sport', 'vinho']])

const cards = computed<{ key: string; name: string }[]>(() => [
  { key: '', name: padraoName },
  ...props.presentations.filter((style) => presentationFor(style.key) !== undefined).map((style) => ({ key: style.key, name: style.name })),
])

/** shown is the card that looks chosen: a key with no card (a retired style) reads as Padrão, as the page does. */
const shown = computed(() => (cards.value.some((card) => card.key === presentationKey.value) ? presentationKey.value : ''))
const marked = computed(() => (cards.value.some((card) => card.key === props.inUse) ? props.inUse : ''))

/**
 * clearUnknown makes a click on Padrão write the empty key when the card
 * already looks chosen because the draft holds a style the web has no card for:
 * a click on a checked radio fires no `change`, so without this the key could
 * never be cleared. Saving that choice is still the owner's act ("Salvar").
 */
function clearUnknown(key: string): void {
  if (key === '' && presentationKey.value !== '') presentationKey.value = ''
}

const emit = defineEmits<{
  /** colourApplied is "Usar {cor}" done: the host moves focus to the colour now in use, as the button leaves the page. */
  colourApplied: []
}>()

function useSuggested(wanted: PaletteColour): void {
  colour.value = wanted
  emit('colourApplied')
}

const suggested = computed<PaletteColour | undefined>(() => {
  if (shown.value === '') return undefined
  const wanted = presentationFor(shown.value)?.suggestedColour ?? suggestions.get(shown.value)
  return wanted === undefined || wanted === colour.value ? undefined : wanted
})
</script>

<template>
  <fieldset
    class="styles"
    :aria-describedby="`${prefix}-hint`"
  >
    <legend>Estilo da página</legend>
    <div class="cards">
      <label
        v-for="card in cards"
        :key="card.key"
        class="card enc-check"
        :class="{ 'card--chosen': shown === card.key }"
      >
        <input
          type="radio"
          :name="`${prefix}-style`"
          :value="card.key"
          :checked="shown === card.key"
          @change="presentationKey = card.key"
          @click="clearUnknown(card.key)"
        >
        <span class="card__name">{{ card.name }}</span>
        <span
          v-if="marked === card.key"
          class="in-use"
        >Em uso</span>
      </label>
    </div>
    <p
      :id="`${prefix}-hint`"
      class="hint"
    >
      Prévia com os seus itens. Salve para usar na loja.
    </p>
    <p
      v-if="error"
      role="alert"
      class="error"
    >
      {{ error }}
    </p>
    <div
      v-if="suggested"
      class="suggestion"
    >
      <p>Sugestão de cor para este estilo: {{ paletteNames[suggested] }}.</p>
      <BaseButton
        variant="quiet"
        @click="useSuggested(suggested)"
      >
        Usar {{ paletteNames[suggested] }}
      </BaseButton>
    </div>
  </fieldset>
</template>

<style scoped>
.styles {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.cards {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: 8px;
}
.card {
  min-height: var(--enc-control-height, 32px);
  padding: 8px 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  cursor: pointer;
}
/* Selection is a 2 px Safety Yellow inset ring (DESIGN.md); the filled radio and the bold name say it without colour. */
.card--chosen {
  box-shadow: inset 0 0 0 2px var(--enc-accent);
  font-weight: 600;
}
.card:focus-within {
  outline: 2px solid var(--enc-accent);
  outline-offset: 2px;
}
.card input {
  flex: none;
}
.card__name {
  flex: 1;
}
.in-use {
  padding: 2px 6px;
  border-radius: var(--enc-radius-badge);
  background: var(--enc-status-ready-fill);
  color: var(--enc-status-ready-text);
  font-weight: 600;
}
.suggestion {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
}

@media (max-width: 640px) {
  .cards {
    grid-template-columns: 1fr;
  }
  .card {
    min-height: 48px;
  }
}
</style>
