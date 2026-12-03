<script setup lang="ts">
/**
 * RuleFields is one rule of the "Tabela de frete": its name (the client sees
 * it), "Região" with the UFs as boxes to mark or the CEP ranges, "Frete",
 * "Prazo (dias úteis)" and "Grátis acima de", with "Subir", "Descer" and
 * "Remover regra". Errors come keyed the way the API names them,
 * `rules[2].price`-style, and this component reads its own index.
 */
import { BaseButton, BaseInput, BaseSelect, IconArrowDown, IconArrowUp, IconPlus } from '@encomendo/ui'
import { computed, useId } from 'vue'

import { isUF, ufs } from './originForm'
import { isRegion, maxCepRanges, regionChoices, type RuleDraft, ruleField } from './rulesForm'

const props = defineProps<{
  /** index is the rule's place in the table, from 0. */
  index: number
  count: number
  errors: Readonly<Record<string, string>>
}>()

const rule = defineModel<RuleDraft>({ required: true })

const emit = defineEmits<{
  up: []
  down: []
  remove: []
}>()

const statesLegend = useId()

const regionOptions = [{ value: '', label: 'Escolha a região' }, ...regionChoices.map((choice) => ({ value: choice.value, label: choice.label }))]
const legend = computed(() => (rule.value.label.trim() === '' ? `Regra ${props.index + 1}` : rule.value.label.trim()))
const err = (field: string): string | null => props.errors[ruleField(props.index, field)] ?? null

function chooseRegion(value: string): void {
  if (value === '') rule.value = { ...rule.value, region: '' }
  else if (isRegion(value)) rule.value = { ...rule.value, region: value }
}

function set(field: 'label' | 'price' | 'days' | 'freeAbove', value: string): void {
  rule.value = { ...rule.value, [field]: value }
}

function toggleState(uf: string, marked: boolean): void {
  if (!isUF(uf)) return
  const without = rule.value.states.filter((state) => state !== uf)
  rule.value = { ...rule.value, states: marked ? ufs.filter((state) => state === uf || without.includes(state)) : without }
}

function setRange(at: number, field: 'from' | 'to', value: string): void {
  rule.value = { ...rule.value, cepRanges: rule.value.cepRanges.map((range, position) => (position === at ? { ...range, [field]: value } : range)) }
}

function addRange(): void {
  rule.value = { ...rule.value, cepRanges: [...rule.value.cepRanges, { from: '', to: '' }] }
}

function removeRange(at: number): void {
  rule.value = { ...rule.value, cepRanges: rule.value.cepRanges.filter((_, position) => position !== at) }
}
</script>

<template>
  <fieldset class="rule">
    <legend>{{ legend }}</legend>

    <BaseInput
      :model-value="rule.label"
      label="Nome da regra"
      hint="Como Entrega local ou Sudeste. O cliente vê este nome."
      :error="err('label')"
      @update:model-value="set('label', $event)"
    />
    <BaseSelect
      :model-value="rule.region"
      label="Região"
      :options="regionOptions"
      :error="err('region')"
      @update:model-value="chooseRegion"
    />

    <div
      v-if="rule.region === 'states'"
      class="states"
      role="group"
      :aria-labelledby="statesLegend"
    >
      <p
        :id="statesLegend"
        class="strong"
      >
        Estados (UF)
      </p>
      <p
        v-if="err('states')"
        class="error"
        role="alert"
      >
        {{ err('states') }}
      </p>
      <div class="chips">
        <label
          v-for="uf in ufs"
          :key="uf"
          class="enc-check chip"
        >
          <input
            type="checkbox"
            :checked="rule.states.includes(uf)"
            @change="toggleState(uf, ($event.target as HTMLInputElement).checked)"
          >
          {{ uf }}
        </label>
      </div>
    </div>

    <div
      v-if="rule.region === 'cep_ranges'"
      class="ranges"
      role="group"
      aria-label="Faixas de CEP"
    >
      <p
        v-if="err('cepRanges')"
        class="error"
        role="alert"
      >
        {{ err('cepRanges') }}
      </p>
      <div
        v-for="(range, at) in rule.cepRanges"
        :key="at"
        class="range"
        role="group"
        :aria-label="`Faixa de CEP ${at + 1}`"
      >
        <BaseInput
          :model-value="range.from"
          label="De"
          inputmode="numeric"
          :error="err(`cepRanges[${at}].from`)"
          @update:model-value="setRange(at, 'from', $event)"
        />
        <BaseInput
          :model-value="range.to"
          label="Até"
          inputmode="numeric"
          :error="err(`cepRanges[${at}].to`)"
          @update:model-value="setRange(at, 'to', $event)"
        />
        <BaseButton
          variant="quiet"
          :aria-label="`Remover faixa ${at + 1}`"
          @click="removeRange(at)"
        >
          Remover faixa
        </BaseButton>
      </div>
      <div>
        <BaseButton
          :disabled="rule.cepRanges.length >= maxCepRanges"
          @click="addRange"
        >
          <IconPlus
            :size="16"
            aria-hidden="true"
          />
          Adicionar faixa
        </BaseButton>
      </div>
    </div>

    <div class="numbers">
      <BaseInput
        :model-value="rule.price"
        label="Frete"
        inputmode="decimal"
        :error="err('priceCents')"
        @update:model-value="set('price', $event)"
      />
      <BaseInput
        :model-value="rule.days"
        label="Prazo (dias úteis)"
        inputmode="numeric"
        :error="err('days')"
        @update:model-value="set('days', $event)"
      />
      <BaseInput
        :model-value="rule.freeAbove"
        label="Grátis acima de"
        hint="Deixe em branco para cobrar sempre."
        inputmode="decimal"
        :error="err('freeAboveCents')"
        @update:model-value="set('freeAbove', $event)"
      />
    </div>

    <div class="buttons">
      <BaseButton
        variant="quiet"
        :disabled="index === 0"
        :aria-label="`Subir ${legend}`"
        @click="emit('up')"
      >
        <IconArrowUp
          :size="16"
          aria-hidden="true"
        />
        Subir
      </BaseButton>
      <BaseButton
        variant="quiet"
        :disabled="index === count - 1"
        :aria-label="`Descer ${legend}`"
        @click="emit('down')"
      >
        <IconArrowDown
          :size="16"
          aria-hidden="true"
        />
        Descer
      </BaseButton>
      <BaseButton
        :aria-label="`Remover regra ${legend}`"
        @click="emit('remove')"
      >
        Remover regra
      </BaseButton>
    </div>
  </fieldset>
</template>

<style scoped>
.rule {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
  margin: 0;
  padding: var(--enc-space-3) var(--enc-space-4) var(--enc-space-4);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
legend {
  padding: 0 var(--enc-space-1);
  font-weight: 600;
}
p {
  margin: 0;
}
.strong {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.states,
.ranges {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
}
.chips {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(64px, 1fr));
  gap: var(--enc-space-1) var(--enc-space-2);
}
.range {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
  align-items: end;
  gap: var(--enc-space-3);
}
.numbers {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--enc-space-3);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .numbers,
  .range {
    grid-template-columns: minmax(0, 1fr);
  }
  .range > :last-child {
    justify-self: start;
  }
  /* Four boxes to a row: 27 states stay a short block at 390 px. */
  .chips {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}
</style>
