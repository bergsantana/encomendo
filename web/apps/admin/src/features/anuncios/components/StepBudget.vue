<script setup lang="ts">
/**
 * StepBudget is step 3 of "Novo anúncio", "Orçamento, região e duração": the
 * budget per day with Meta's minimum, the city search with the radius, the
 * dates, and the planned total. The minimum and the total come from the
 * server, asked again as the store types ("Consultando a Meta…" while it
 * waits); the screen never works out a price. "Sem data para terminar" gives
 * "R$ {valor} por dia, até você pausar ou encerrar".
 */
import type { AdBudgetPlan, MetaCity } from '@encomendo/api'
import { BaseButton, BaseInput } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { formatDays, formatMoney } from '../../../format'
import { budgetCents, type Errors, type NewAdDraft } from '../newAdForm'

const draft = defineModel<NewAdDraft>('draft', { required: true })

const props = defineProps<{
  errors: Errors
  /** minimumText is Meta's minimum as money, or null until read. */
  minimumText: string | null
  plan: AdBudgetPlan | null
  quoting: boolean
  quoteError: string | null
  cities: readonly MetaCity[]
  citiesSearching: boolean
  cityError: string | null
}>()

const emit = defineEmits<{
  changed: []
  searchCities: [text: string]
  chooseCity: [city: MetaCity]
  retry: []
}>()

const typedCity = ref('')

/** total is the line under the fields: the server's plan, or the budget per day when the ad has no end. */
const total = computed(() => {
  if (props.plan !== null && !draft.value.noEnd) return `Até ${formatMoney(props.plan.total.cents, props.plan.total.currency)} em ${formatDays(props.plan.days)}`
  const cents = budgetCents(draft.value)
  if (draft.value.noEnd && cents !== null) return `${formatMoney(cents, 'BRL')} por dia, até você pausar ou encerrar`
  return null
})

function typeCity(text: string): void {
  typedCity.value = text
  emit('searchCities', text)
}

function pick(city: MetaCity): void {
  typedCity.value = ''
  emit('chooseCity', city)
}
</script>

<template>
  <div class="step">
    <BaseInput
      v-model="draft.budget"
      label="Orçamento por dia (R$)"
      inputmode="decimal"
      :error="errors.budget ?? null"
      :hint="minimumText !== null ? `Mínimo da Meta: ${minimumText} por dia.` : quoting ? 'Consultando a Meta…' : null"
      @update:model-value="emit('changed')"
    />
    <div
      v-if="quoteError"
      class="alert"
    >
      <p role="alert">
        {{ quoteError }}
      </p>
      <BaseButton @click="emit('retry')">
        Tentar de novo
      </BaseButton>
    </div>

    <fieldset class="group">
      <legend>Região</legend>
      <p
        v-if="draft.city"
        class="chosen"
      >
        <strong>{{ [draft.city.name, draft.city.region].filter(Boolean).join(', ') }}</strong>
        <span class="muted">{{ draft.radiusKm }} km</span>
      </p>
      <BaseInput
        :model-value="typedCity"
        label="Buscar cidade"
        :error="errors.city ?? null"
        hint="O anúncio aparece para quem está nesta área."
        @update:model-value="typeCity"
        @keydown.enter.prevent
      />
      <p
        v-if="citiesSearching"
        role="status"
        class="muted"
      >
        Buscando…
      </p>
      <p
        v-else-if="cityError"
        role="alert"
        class="error"
      >
        {{ cityError }}
      </p>
      <ul
        v-if="cities.length > 0"
        class="cities"
        aria-label="Cidades encontradas"
      >
        <li
          v-for="city in cities"
          :key="city.key"
        >
          <button
            type="button"
            @click="pick(city)"
          >
            {{ city.name }}, {{ city.region }}
          </button>
        </li>
      </ul>
      <BaseInput
        v-model="draft.radiusKm"
        label="Raio (km)"
        inputmode="numeric"
        :error="errors.radius ?? null"
        hint="De 1 a 80 km."
      />
    </fieldset>

    <fieldset class="group">
      <legend>Duração</legend>
      <BaseInput
        v-model="draft.start"
        type="date"
        label="Começa em"
        :error="errors.start ?? null"
        @update:model-value="emit('changed')"
      />
      <BaseInput
        v-model="draft.end"
        type="date"
        label="Termina em"
        :disabled="draft.noEnd"
        :error="errors.end ?? null"
        hint="Até 90 dias."
        @update:model-value="emit('changed')"
      />
      <label class="enc-check">
        <input
          v-model="draft.noEnd"
          type="checkbox"
          @change="emit('changed')"
        >
        Sem data para terminar
      </label>
    </fieldset>

    <div class="plan">
      <p
        role="status"
        class="total enc-number"
      >
        <template v-if="total">
          {{ total }}
        </template>
        <template v-else-if="quoting">
          Consultando a Meta…
        </template>
      </p>
      <p class="muted">
        A Meta cobra na conta de anúncios da loja, com a forma de pagamento cadastrada lá. O Encomendo não cobra nada pelos anúncios. Em alguns dias a Meta pode gastar um pouco mais que o orçamento do dia e menos em outros.
      </p>
    </div>
  </div>
</template>

<style scoped>
.step {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  max-width: 560px;
}
p {
  margin: 0;
}
.group {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
legend {
  padding: 0;
  font-weight: 600;
}
.chosen {
  display: flex;
  flex-direction: column;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.alert [role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.cities {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.cities button {
  width: 100%;
  min-height: var(--enc-control-height);
  padding: 4px 10px;
  border: 0;
  border-bottom: 1px solid var(--enc-hairline);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.plan {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
}
.total {
  min-height: 1.4em;
  font-size: var(--enc-text-section);
  font-weight: 700;
}
</style>
