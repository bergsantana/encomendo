<script setup lang="ts">
/**
 * SupplierCard is one supplier of "A comprar": its name, its WhatsApp and
 * "{n} itens", then one line per pending item with a box (all checked at
 * first), "Ver mensagem" with the text the API built for the checked lines,
 * and "Enviar pelo WhatsApp". "Custo (por unidade)" shows only when the API
 * sent it, which is the owner's alone. Nothing here is worked out: the
 * message, the dates and the costs are the API's.
 */
import type { RestockLine, ToBuySupplier } from '@encomendo/api'
import { BaseButton, StatusBadge } from '@encomendo/ui'
import { computed, useId } from 'vue'
import { RouterLink } from 'vue-router'

import { formatCivilDate, formatMoney } from '../../../format'
import { formatWhatsapp } from '../../../phone'
import { choicesText, itemsCount, outOfStockBadge, stockBadge } from '../labels'
import type { Preview } from '../store'

const props = defineProps<{
  supplier: ToBuySupplier
  /** unchecked holds the order items whose box is off. */
  unchecked: ReadonlySet<string>
  /** preview is this supplier's open "Ver mensagem", or null. */
  preview: Preview | null
  /** sending is true while a send is on its way; every card waits. */
  sending: boolean
  /** error is the refusal of the send or preview done on this card. */
  error: string | null
  /** status is what "Copiar mensagem" did on this card. */
  status: string | null
}>()

const emit = defineEmits<{
  pick: [orderItemId: string, picked: boolean]
  togglePreview: []
  send: []
  copy: [text: string]
  remove: [line: RestockLine]
}>()

const headingId = useId()
const restockLines = computed(() => props.supplier.restockLines ?? [])
const total = computed(() => props.supplier.items.length + restockLines.value.length)
const pickedCount = computed(
  () => props.supplier.items.filter((item) => !props.unchecked.has(item.orderItemId)).length + restockLines.value.filter((line) => !props.unchecked.has(line.lineId)).length,
)
</script>

<template>
  <article
    class="card"
    :aria-labelledby="headingId"
  >
    <header class="head">
      <h2 :id="headingId">
        {{ supplier.supplierName }}
      </h2>
      <p
        v-if="supplier.whatsappPhone"
        class="muted"
      >
        {{ formatWhatsapp(supplier.whatsappPhone) }}
      </p>
      <p class="muted">
        {{ itemsCount(supplier.items.length + restockLines.length) }}
      </p>
    </header>

    <ul class="lines">
      <li
        v-for="item in supplier.items"
        :key="item.orderItemId"
        class="line"
        :class="{ 'line--off': unchecked.has(item.orderItemId) }"
      >
        <div class="what">
          <label class="enc-check">
            <input
              type="checkbox"
              :checked="!unchecked.has(item.orderItemId)"
              @change="emit('pick', item.orderItemId, ($event.target as HTMLInputElement).checked)"
            >
            <span class="enc-number">{{ item.quantity }}× {{ item.name }}</span>
          </label>
          <StatusBadge
            v-if="item.replacement"
            label="Reposição"
            phase="sourcing"
          />
          <p
            v-if="item.choices.length > 0"
            class="muted choices"
          >
            {{ choicesText(item.choices) }}
          </p>
        </div>
        <p class="fact">
          <span class="caption">Pedido</span>{{ ' ' }}<span class="value">
            <RouterLink
              class="enc-code"
              :to="{ name: 'order', params: { orderId: item.orderId } }"
            >
              {{ item.orderNumber }}
            </RouterLink>{{ ' ' }}
            <StatusBadge
              v-if="item.outOfStock"
              :label="outOfStockBadge"
              phase="sourcing"
            />
          </span>
        </p>
        <p class="fact">
          <span class="caption">Precisa chegar até</span>{{ ' ' }}<span class="value enc-number">{{ formatCivilDate(item.arrivalLimit) }}</span>
        </p>
        <p
          v-if="item.cost"
          class="fact"
        >
          <span class="caption">Custo (por unidade)</span>{{ ' ' }}<span class="value enc-number">{{ formatMoney(item.cost.cents, item.cost.currency) }}</span>
        </p>
      </li>
      <li
        v-for="line in restockLines"
        :key="line.lineId"
        class="line"
        :class="{ 'line--off': unchecked.has(line.lineId) }"
      >
        <div class="what">
          <label class="enc-check">
            <input
              type="checkbox"
              :checked="!unchecked.has(line.lineId)"
              @change="emit('pick', line.lineId, ($event.target as HTMLInputElement).checked)"
            >
            <span class="enc-number">{{ line.quantity }}× {{ line.name }}</span>
          </label>
          <StatusBadge
            :label="stockBadge"
            phase="sourcing"
          />
          <p
            v-if="line.choices.length > 0"
            class="muted choices"
          >
            {{ choicesText(line.choices) }}
          </p>
        </div>
        <p
          v-if="line.cost"
          class="fact fact--cost"
        >
          <span class="caption">Custo (por unidade)</span>{{ ' ' }}<span class="value enc-number">{{ formatMoney(line.cost.cents, line.cost.currency) }}</span>
        </p>
        <BaseButton
          class="remove"
          :aria-label="`Remover ${line.quantity}× ${line.name}`"
          @click="emit('remove', line)"
        >
          Remover
        </BaseButton>
      </li>
    </ul>

    <div class="foot">
      <p
        class="picked enc-number"
        aria-live="polite"
      >
        {{ pickedCount }} de {{ total }} {{ total === 1 ? 'marcado' : 'marcados' }}
      </p>
      <div class="actions">
        <BaseButton
          variant="quiet"
          :disabled="pickedCount === 0"
          :aria-expanded="preview !== null"
          @click="emit('togglePreview')"
        >
          Ver mensagem
        </BaseButton>
        <BaseButton
          :disabled="pickedCount === 0 || sending"
          @click="emit('send')"
        >
          Enviar pelo WhatsApp
        </BaseButton>
      </div>
    </div>
    <p
      v-if="error"
      role="alert"
    >
      {{ error }}
    </p>
    <p
      v-if="status"
      role="status"
      class="strong"
    >
      {{ status }}
    </p>
    <p
      class="hint"
      :role="pickedCount === 0 ? 'alert' : undefined"
    >
      {{ pickedCount === 0 ? 'Marque ao menos um item.' : 'Os itens marcados ficam como Enviada ao fornecedor.' }}
    </p>

    <section
      v-if="preview"
      class="message"
      :aria-label="`Mensagem para ${supplier.supplierName}`"
    >
      <p
        v-if="preview.error"
        role="alert"
      >
        {{ preview.error }}
      </p>
      <p
        v-else-if="preview.loading && preview.text === null"
        class="muted"
      >
        Carregando a mensagem…
      </p>
      <template v-else-if="preview.text !== null">
        <pre>{{ preview.text }}</pre>
        <BaseButton @click="emit('copy', preview.text)">
          Copiar mensagem
        </BaseButton>
      </template>
    </section>
  </article>
</template>

<style scoped>
/* Admin v2: a supplier is one sheet; its lines are rows with their facts in columns, so a desk reads across. */
.card {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  width: 100%;
  box-sizing: border-box;
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--enc-space-1) var(--enc-space-4);
}
h2,
p {
  margin: 0;
}
h2 {
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.012em;
}
.muted {
  color: var(--enc-ink-secondary);
}
.lines {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.line {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1.2fr) minmax(0, 1.2fr);
  align-items: start;
  gap: var(--enc-space-1) var(--enc-space-4);
  padding: var(--enc-space-3) 0;
  border-top: 1px solid var(--enc-hairline);
}
/* A line left out of the send reads as set aside, while its box still says so. */
.line--off .what .enc-number {
  color: var(--enc-ink-secondary);
  font-weight: 400;
}
.what {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
}
.choices {
  flex-basis: 100%;
  padding-left: 24px;
}
.fact {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.fact--cost {
  grid-column: 4;
}
.caption {
  color: var(--enc-ink-secondary);
  font-size: 12px;
}
.value {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-2);
}
.remove {
  grid-column: 3 / -1;
  justify-self: end;
}
.foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--enc-space-2) var(--enc-space-4);
  padding-top: var(--enc-space-3);
  border-top: 1px solid var(--enc-hairline);
}
.actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
.picked {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.hint {
  color: var(--enc-ink-secondary);
}
.hint[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.message {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
  padding: var(--enc-space-3);
  border-radius: var(--enc-radius-card);
  background: var(--enc-ground);
}
pre {
  margin: 0;
  max-width: 100%;
  font: inherit;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

/* Where the four columns stop fitting, the facts wrap under the item and keep their captions inline. */
@media (max-width: 900px) {
  .line {
    grid-template-columns: minmax(0, 1fr);
    padding-left: 0;
  }
  .fact {
    flex-direction: row;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--enc-space-1) var(--enc-space-2);
    padding-left: 24px;
  }
  .fact--cost,
  .remove {
    grid-column: auto;
  }
  .remove {
    justify-self: start;
    margin-left: 24px;
  }
}

/* Phone: a sheet keeps 14 px inside; the actions fill the width, one under the other, 48 px tall (the buttons follow --enc-control-height). */
@media (max-width: 640px) {
  .card {
    padding: 13px 14px;
  }
  .foot {
    flex-direction: column;
    align-items: stretch;
  }
  .actions > .enc-button {
    flex: 1 1 100%;
  }
  .fact {
    padding-left: 32px;
  }
  .remove {
    margin-left: 32px;
  }
  .line a {
    display: inline-flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
}
</style>
