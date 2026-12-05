<script setup lang="ts">
/**
 * CampaignResultsPanel is "Resultados" of a campaign that started (ADR 0043,
 * phase 5): counts only, never who. Every number is the server's, from Meta's
 * status webhook; the screen words them. "Lidas" only counts people who leave
 * read receipts on, and the estimated cost is delivered × the price fixed when
 * the campaign started, because the real cost is on Meta's bill. "Por que
 * falharam" lists only the reasons that happened.
 */
import type { CampaignResults } from '@encomendo/api'

import { formatMoney } from '../../../format'
import { formatCount, updatedAtLine } from '../labels'

defineProps<{
  results: CampaignResults
  timeZone: string | undefined
}>()
</script>

<template>
  <section
    class="results"
    aria-labelledby="results-heading"
  >
    <h2 id="results-heading">
      Resultados
    </h2>
    <dl class="counts">
      <div>
        <dt>Pessoas</dt>
        <dd class="enc-number">
          {{ formatCount(results.recipients) }}
        </dd>
      </div>
      <div>
        <dt>Enviadas</dt>
        <dd class="enc-number">
          {{ formatCount(results.sent) }}
        </dd>
      </div>
      <div>
        <dt>Entregues</dt>
        <dd class="enc-number">
          {{ formatCount(results.delivered) }}
        </dd>
      </div>
      <div>
        <dt>Lidas</dt>
        <dd class="enc-number">
          {{ formatCount(results.read) }}
        </dd>
        <dd class="hint">
          Só conta quem deixa a confirmação de leitura ligada.
        </dd>
      </div>
      <div>
        <dt>Falharam</dt>
        <dd class="enc-number">
          {{ formatCount(results.failed) }}
        </dd>
      </div>
      <div>
        <dt>Não enviadas</dt>
        <dd class="enc-number">
          {{ formatCount(results.notSent) }}
        </dd>
        <dd class="hint">
          Canceladas antes da vez, ou a pessoa pediu para parar antes.
        </dd>
      </div>
      <div>
        <dt>Pediram para parar</dt>
        <dd class="enc-number">
          {{ formatCount(results.stops) }}
        </dd>
        <dd class="hint">
          Responderam Parar até 7 dias depois de receber esta campanha.
        </dd>
      </div>
    </dl>

    <p
      v-if="results.skippedRecent > 0 || results.skippedNoName > 0"
      class="muted"
    >
      Ficaram de fora: {{ formatCount(results.skippedRecent) }} receberam outra campanha nos últimos 7 dias · {{ formatCount(results.skippedNoName) }} sem primeiro nome
    </p>

    <div class="cost">
      <p class="strong enc-number">
        Custo estimado: {{ formatMoney(results.estimatedCost.cents, results.estimatedCost.currency) }}
      </p>
      <p class="muted">
        Mensagens entregues × {{ formatMoney(results.costPerMessage.cents, results.costPerMessage.currency) }}. O valor certo está na cobrança da Meta.
      </p>
    </div>

    <div
      v-if="results.failed > 0"
      class="failures"
    >
      <h3>Por que falharam</h3>
      <ul>
        <li v-if="results.failures.notOnWhatsapp > 0">
          Não têm WhatsApp: {{ formatCount(results.failures.notOnWhatsapp) }}
        </li>
        <li v-if="results.failures.stoppedOffers > 0">
          Desligaram as ofertas da loja no WhatsApp: {{ formatCount(results.failures.stoppedOffers) }}
        </li>
        <li v-if="results.failures.metaLimit > 0">
          A Meta limitou as mensagens de marketing para esta pessoa: {{ formatCount(results.failures.metaLimit) }}
        </li>
        <li v-if="results.failures.other > 0">
          Outro motivo: {{ formatCount(results.failures.other) }}
        </li>
      </ul>
    </div>

    <p
      v-if="results.updatedAt"
      class="muted"
    >
      {{ updatedAtLine(results.updatedAt, timeZone) }}
    </p>
  </section>
</template>

<style scoped>
.results {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
h2,
h3,
p,
dl,
dd,
ul {
  margin: 0;
}
h2 {
  font-size: var(--enc-text-section);
}
h3 {
  font-size: inherit;
}
.counts {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: var(--enc-space-3);
}
.counts dt {
  color: var(--enc-ink-secondary);
}
.counts dd:not(.hint) {
  font-size: var(--enc-text-stat);
  font-weight: 600;
}
.hint,
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.cost,
.failures {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
ul {
  padding-left: var(--enc-space-4);
}

@media (max-width: 640px) {
  .counts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
