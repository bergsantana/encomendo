<script setup lang="ts">
/**
 * HeroFields is "Capa": "Título da capa", "Texto da capa" and "Botão da
 * capa", which a style shows over the cover photo. The hero is kept even on
 * Padrão and shown only when the page has a style (ADR 0036), so the fields
 * are always there. The button offers only destinations whose section or
 * "Filtro da página" is on in the draft; one the owner saved stays selected
 * and listed even when its target was turned off since (the page and the
 * server drop it, the form does not lose the choice). The slot holds the
 * cover framing, which belongs to the same section.
 */
import type { HeroCta } from '@encomendo/api'
import { BaseInput, BaseSelect, PageSection, type SelectOption } from '@encomendo/ui'
import { computed } from 'vue'

import type { HeroDraft, Issues } from '../form'

const props = withDefaults(
  defineProps<{
    issues: Issues
    /** kits and build say whether "Kits prontos" and "Monte o seu" are on in the draft. */
    kits: boolean
    build: boolean
    /** fitQuestion is the question of the drafted "Filtro da página" ("Qual a sua moto?"), or null when there is no filter. */
    fitQuestion: string | null
    /** fitFallback names the fit button when it was saved and the filter was turned off since. */
    fitFallback: string
    /** storeName and description are what an empty title and text fall back to; they only fill the placeholders. */
    storeName?: string
    description?: string
  }>(),
  { storeName: '', description: '' },
)

const hero = defineModel<HeroDraft>('hero', { required: true })

const options = computed<SelectOption[]>(() => {
  const chosen = hero.value.cta
  const list: SelectOption[] = [{ value: '', label: 'Sem botão' }]
  if (props.kits || chosen === 'kits') list.push({ value: 'kits', label: 'Ver kits prontos' })
  if (props.build || chosen === 'build') list.push({ value: 'build', label: 'Monte o seu' })
  if (props.fitQuestion !== null) list.push({ value: 'fit', label: props.fitQuestion })
  else if (chosen === 'fit') list.push({ value: 'fit', label: props.fitFallback })
  return list
})

function change(field: 'title' | 'text', value: string): void {
  hero.value = { ...hero.value, [field]: value }
}

const isCta = (value: string): value is HeroCta => value === 'kits' || value === 'build' || value === 'fit'

function pick(value: string): void {
  hero.value = { ...hero.value, cta: isCta(value) ? value : '' }
}
</script>

<template>
  <PageSection title="Capa">
    <div class="fields">
      <BaseInput
        :model-value="hero.title"
        label="Título da capa"
        hint="Até 60 caracteres. Vazio: o nome da loja."
        :error="issues['hero.title'] ?? null"
        :placeholder="storeName"
        @update:model-value="change('title', $event)"
      />
      <BaseInput
        :model-value="hero.text"
        label="Texto da capa"
        hint="Até 160 caracteres. Vazio: a descrição da loja."
        :error="issues['hero.text'] ?? null"
        :placeholder="description"
        @update:model-value="change('text', $event)"
      />
      <BaseSelect
        :model-value="hero.cta"
        label="Botão da capa"
        :options="options"
        :error="issues['hero.cta'] ?? null"
        @update:model-value="pick"
      />
      <slot />
    </div>
  </PageSection>
</template>

<style scoped>
.fields {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-width: 480px;
}
</style>
