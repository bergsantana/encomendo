<script setup lang="ts">
/**
 * PlanCards is "Planos": a switch Mensal / Anual and one card per plan, with
 * its price, its rate per online sale and what it includes. The prices and
 * rates are the catalogue's (`PlanOffer`), never worked out here; the only
 * derived figures are the "Economize" lines, which are the difference of two
 * catalogue prices and are only shown. The current plan reads "Seu plano" and
 * is off; during the trial Profissional is marked "Em teste". While a cancel is
 * marked every button is off, with the sentence that says why.
 */
import type { PlanCycle, PlanKey, PlanOffer } from '@encomendo/api'
import { BaseButton, IconCheck } from '@encomendo/ui'
import { computed } from 'vue'

import { money, offerFor, planCopy, planName, planOrder, priceLine, yearlySaving } from './labels'

const props = defineProps<{
  offers: PlanOffer[]
  /** current is the plan the store is on, or the one it chose for after the trial; null when it has none (a cancelled store). */
  current: { plan: PlanKey; cycle: PlanCycle } | null
  /** trial marks Profissional "Em teste". */
  trial: boolean
  /** cancelPending turns the buttons off: a change is refused while a cancel is marked. */
  cancelPending: boolean
  busy: boolean
}>()

const cycle = defineModel<PlanCycle>('cycle', { required: true })

const emit = defineEmits<{ choose: [offer: PlanOffer] }>()

const cards = computed(() =>
  planOrder.flatMap((plan) => {
    const offer = offerFor(props.offers, { plan, cycle: cycle.value })
    return offer === undefined ? [] : [{ plan, offer, saving: yearlySaving(props.offers, plan) }]
  }),
)

/** bestSaving is the most a yearly plan saves, for "Economize até R$ 840,00 por ano." */
const bestSaving = computed(() => Math.max(0, ...planOrder.map((plan) => yearlySaving(props.offers, plan) ?? 0)))

function isCurrent(plan: PlanKey): boolean {
  return props.current !== null && props.current.plan === plan && props.current.cycle === cycle.value
}
</script>

<template>
  <div class="cards">
    <div
      class="cycle"
      role="group"
      aria-label="Ciclo do plano"
    >
      <BaseButton
        class="cycle__choice"
        :aria-pressed="cycle === 'monthly'"
        @click="cycle = 'monthly'"
      >
        <IconCheck
          v-if="cycle === 'monthly'"
          :size="16"
          aria-hidden="true"
        />
        Mensal
      </BaseButton>
      <BaseButton
        class="cycle__choice"
        :aria-pressed="cycle === 'yearly'"
        @click="cycle = 'yearly'"
      >
        <IconCheck
          v-if="cycle === 'yearly'"
          :size="16"
          aria-hidden="true"
        />
        Anual
      </BaseButton>
    </div>
    <p
      v-if="cycle === 'yearly' && bestSaving > 0"
      class="saving"
    >
      Economize até {{ money(bestSaving) }} por ano.
    </p>
    <p
      v-if="cancelPending"
      class="hint"
    >
      Para mudar de plano, toque antes em Manter a assinatura.
    </p>

    <ul class="plans">
      <li
        v-for="card in cards"
        :key="card.plan"
        class="plan"
        :class="{ 'plan--current': isCurrent(card.plan) }"
      >
        <article :aria-label="`Plano ${planName(card.plan)}`">
          <h3>
            {{ planName(card.plan) }}
            <span
              v-if="isCurrent(card.plan)"
              class="tag"
            >Seu plano</span>
            <span
              v-if="trial && card.plan === 'profissional'"
              class="tag"
            >Em teste</span>
          </h3>
          <p class="price">
            {{ priceLine(card.offer, card.saving) }}
          </p>
          <p class="includes">
            {{ planCopy[card.plan] }}
          </p>
          <BaseButton
            :disabled="isCurrent(card.plan) || cancelPending || busy"
            @click="emit('choose', card.offer)"
          >
            {{ isCurrent(card.plan) ? 'Seu plano' : 'Escolher este plano' }}
          </BaseButton>
        </article>
      </li>
    </ul>

    <p class="foot">
      A taxa vale para cada pagamento online pelo Asaas, no sinal e no saldo. Pagamentos registrados à mão não pagam taxa.
    </p>
  </div>
</template>

<style scoped>
.cards {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
}
.cycle {
  display: flex;
  gap: var(--enc-space-2);
}
.cycle__choice[aria-pressed='true'] {
  box-shadow: inset 0 0 0 1px var(--enc-ink);
  background: var(--enc-ground);
}
.saving {
  font-weight: 600;
}
.hint,
.foot {
  color: var(--enc-ink-secondary);
}
.plans {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--enc-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}
@media (min-width: 900px) {
  .plans {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
.plan article {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
  height: 100%;
  box-sizing: border-box;
  padding: 19px 21px;
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  box-shadow: 0 0 0 1px var(--enc-hairline);
}
/* The current plan is marked by the selection yellow, as the menu marks the current entry. */
.plan--current article {
  box-shadow: 0 0 0 1px var(--enc-hairline), inset 3px 0 0 var(--enc-accent);
}
h3 {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2);
  margin: 0;
  font-size: var(--enc-text-section, 19px);
}
.tag {
  padding: 2px 6px;
  border-radius: var(--enc-radius-badge);
  background: var(--enc-status-neutral-fill);
  color: var(--enc-status-neutral-text);
  box-shadow: inset 0 0 0 1px var(--enc-secondary-border);
  font-size: 12px;
  font-weight: 600;
  line-height: 16px;
}
.price {
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.includes {
  flex: 1;
  color: var(--enc-ink-secondary);
}
@media (max-width: 640px) {
  .plan article {
    padding: 13px 14px;
  }
  .cycle > .enc-button {
    flex: 1 1 0;
  }
  .plan article > .enc-button {
    align-self: stretch;
  }
}
</style>
