<script setup lang="ts">
/**
 * HeroFields are the words and the button of "Banner principal": "Título",
 * "Texto", "Mostrar botão" with its "Texto do botão" and "Leva para", and the
 * legibility of the text over the photo ("Escurecer a foto", "Fundo sólido
 * atrás do texto"). The hero is kept even on Padrão and shown only when the
 * page has a style (ADR 0036), so the fields are always there. "Leva para"
 * offers only the destinations that are available in the draft (a section
 * that is on, "Sobre a loja" with something to show, the footer when it
 * shows, the fit question with a filter); one the owner saved stays selected
 * and listed even when its destination was turned off since, marked "Destino
 * oculto": the page and the server drop it, the form does not lose the choice.
 */
import type { HeroCta } from '@encomendo/api'
import { defaultHeroLabel, sectionTargets, targetAvailable } from '@encomendo/storefront'
import type { SectionState } from '@encomendo/storefront'
import { BaseButton, BaseInput, BaseSelect, PageSection, type SelectOption } from '@encomendo/ui'
import { computed, useId } from 'vue'

import type { HeroDraft, Issues } from '../form'

const props = withDefaults(
  defineProps<{
    issues: Issues
    /** state says which destinations lead somewhere in the draft. */
    state: SectionState
    /** fitQuestion is the question of the drafted "Filtro da página" ("Qual a sua moto?"), or null when there is no filter. */
    fitQuestion: string | null
    /** fitFallback names the fit destination when it was saved and the filter was turned off since. */
    fitFallback: string
    /** storeName and description are what an empty title and text fall back to; they only fill the placeholders. */
    storeName?: string
    description?: string
    /** onPhoto says the text sits on a cover photo, which is when legibility matters. */
    onPhoto?: boolean
  }>(),
  { storeName: '', description: '', onPhoto: false },
)

const hero = defineModel<HeroDraft>('hero', { required: true })

const prefix = useId()
const suggestedShade = 40

const options = computed<SelectOption[]>(() => {
  const chosen = hero.value.cta
  const list: SelectOption[] = sectionTargets
    .filter((entry) => targetAvailable(entry.target, props.state) || chosen === entry.target)
    .map((entry) => ({ value: entry.target, label: entry.label }))
  if (props.fitQuestion !== null) list.push({ value: 'fit', label: props.fitQuestion })
  else if (chosen === 'fit') list.push({ value: 'fit', label: props.fitFallback })
  return list
})

/** noDestination is when the button cannot be turned on: nothing it could lead to is available. A button already on stays switchable off. */
const noDestination = computed(() => hero.value.cta === '' && options.value.length === 0)
const hidden = computed(() => hero.value.cta !== '' && !targetAvailable(hero.value.cta, props.state))
const labelPlaceholder = computed(() => (hero.value.cta === '' ? '' : defaultHeroLabel(hero.value.cta, props.fitQuestion ?? undefined)))
const suggest = computed(() => props.onPhoto && hero.value.shade === null && !hero.value.panel)

function change(patch: Partial<HeroDraft>): void {
  hero.value = { ...hero.value, ...patch }
}

const isCta = (value: string): value is HeroCta => sectionTargets.some((entry) => entry.target === value) || value === 'fit'

function pick(value: string): void {
  change({ cta: isCta(value) ? value : '' })
}

function toggleButton(on: boolean): void {
  const first = options.value[0]
  change({ cta: on && first !== undefined && isCta(first.value) ? first.value : '' })
}

function slide(event: Event): void {
  if (event.target instanceof HTMLInputElement) change({ shade: Number(event.target.value) })
}
</script>

<template>
  <PageSection title="Texto e botão">
    <div class="fields">
      <BaseInput
        :model-value="hero.title"
        label="Título"
        hint="Até 60 caracteres. Vazio: o nome da loja."
        :error="issues['hero.title'] ?? null"
        :placeholder="storeName"
        @update:model-value="change({ title: $event })"
      />
      <BaseInput
        :model-value="hero.text"
        label="Texto"
        hint="Até 160 caracteres. Vazio: a descrição da loja."
        :error="issues['hero.text'] ?? null"
        :placeholder="description"
        @update:model-value="change({ text: $event })"
      />
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="hero.cta !== ''"
          :disabled="noDestination"
          :aria-describedby="noDestination ? `${prefix}-no-destination` : undefined"
          @change="toggleButton(($event.target as HTMLInputElement).checked)"
        >
        Mostrar botão
      </label>
      <p
        v-if="noDestination"
        :id="`${prefix}-no-destination`"
        class="hint"
      >
        Ligue Kits prontos, Monte o seu ou Acompanhar pedido para ter um destino.
      </p>
      <template v-if="hero.cta !== ''">
        <BaseSelect
          :model-value="hero.cta"
          label="Leva para"
          :options="options"
          :error="issues['hero.cta'] ?? null"
          @update:model-value="pick"
        />
        <p
          v-if="hidden"
          class="hint"
        >
          Destino oculto: este botão não aparece na loja.
        </p>
        <BaseInput
          :model-value="hero.label"
          label="Texto do botão"
          hint="Até 30 caracteres. Vazio: as palavras do destino."
          :error="issues['hero.label'] ?? null"
          :placeholder="labelPlaceholder"
          @update:model-value="change({ label: $event })"
        />
      </template>
    </div>
  </PageSection>

  <PageSection title="Leitura do texto">
    <div class="fields">
      <div class="shade">
        <label
          :for="`${prefix}-shade`"
          class="shade__label"
        >Escurecer a foto</label>
        <div class="shade__row">
          <input
            :id="`${prefix}-shade`"
            type="range"
            min="0"
            max="80"
            step="5"
            :value="hero.shade ?? 0"
            :aria-valuetext="hero.shade === null ? 'Como no estilo' : `${hero.shade}%`"
            :aria-describedby="`${prefix}-shade-value`"
            @input="slide"
          >
          <output
            :id="`${prefix}-shade-value`"
            class="shade__value"
          >{{ hero.shade === null ? 'Como no estilo' : `${hero.shade}%` }}</output>
        </div>
        <BaseButton
          v-if="hero.shade !== null"
          variant="quiet"
          @click="change({ shade: null })"
        >
          Voltar ao do estilo
        </BaseButton>
      </div>
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="hero.panel"
          @change="change({ panel: ($event.target as HTMLInputElement).checked })"
        >
        Fundo sólido atrás do texto
      </label>
      <div
        v-if="suggest"
        class="suggestion"
      >
        <p class="hint">
          O texto fica sobre a foto. Escurecer a foto ajuda a ler.
        </p>
        <BaseButton
          variant="quiet"
          @click="change({ shade: suggestedShade })"
        >
          Escurecer {{ suggestedShade }}%
        </BaseButton>
      </div>
    </div>
  </PageSection>
</template>

<style scoped>
.fields {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  max-width: 480px;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.shade {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
.shade__label {
  font-weight: 600;
}
.shade__row {
  display: flex;
  align-items: center;
  gap: var(--enc-space-3);
}
.shade__row input {
  flex: 1;
  min-width: 0;
  min-height: var(--enc-control-height, 32px);
}
.shade__value {
  min-width: 9ch;
  font-variant-numeric: tabular-nums;
}
.suggestion {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
}
</style>
