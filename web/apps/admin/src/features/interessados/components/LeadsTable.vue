<script setup lang="ts">
/**
 * LeadsTable is the list of Interessados: the name (a link to the Interessado,
 * whole row clickable), the WhatsApp, the status, where it came from, "Última
 * atividade" and "Chamar no WhatsApp" (not for a role that cannot write). On the
 * phone each one is a compact card: name and status, then the WhatsApp and the
 * origin, then the date and the call. The WhatsApp link is the server's; the
 * screen builds none.
 */
import type { LeadSummary } from '@encomendo/api'
import { BaseButton, IconBrandWhatsapp } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

import { formatDate } from '../../../format'
import { formatWhatsapp } from '../../../phone'
import { sourceWord } from '../labels'
import LeadStatusBadge from './LeadStatusBadge.vue'

defineProps<{
  items: readonly LeadSummary[]
  /** canCall is false for the Visualizador, who reads the list without "Chamar no WhatsApp". */
  canCall: boolean
  timeZone: string | undefined
}>()

const emit = defineEmits<{ call: [lead: LeadSummary] }>()
</script>

<template>
  <div class="sheet">
    <table class="enc-cards enc-cards--rows enc-cards--aside enc-rows-linked">
      <caption class="enc-visually-hidden">
        Interessados da loja
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Nome
          </th>
          <th scope="col">
            Status
          </th>
          <th scope="col">
            Origem
          </th>
          <th scope="col">
            WhatsApp
          </th>
          <th scope="col">
            Última atividade
          </th>
          <th scope="col">
            Ações
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="lead in items"
          :key="lead.id"
        >
          <th
            scope="row"
            class="enc-cards__title"
          >
            <RouterLink
              class="enc-row-link name"
              :to="{ name: 'lead', params: { leadId: lead.id } }"
            >
              {{ lead.name }}
            </RouterLink>
          </th>
          <td
            class="enc-cards__aside"
            data-label="Status"
          >
            <LeadStatusBadge :status="lead.status" />
          </td>
          <td
            class="enc-cards__line"
            data-label="Origem"
          >
            {{ sourceWord(lead.source) }}
          </td>
          <td
            class="enc-cards__meta"
            data-label="WhatsApp"
          >
            {{ lead.phone === undefined ? '' : formatWhatsapp(lead.phone) }}
          </td>
          <td
            class="enc-cards__meta"
            data-label="Última atividade"
          >
            {{ formatDate(lead.lastActivityAt, timeZone) }}
          </td>
          <td
            class="enc-cards__actions"
            data-label="Ações"
          >
            <BaseButton
              v-if="canCall && lead.whatsappUrl"
              class="call"
              @click="emit('call', lead)"
            >
              <IconBrandWhatsapp
                :size="16"
                aria-hidden="true"
              />
              Chamar no WhatsApp
            </BaseButton>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
/* The list is a white sheet on the ground (admin v2); on a phone each Interessado is its own card instead. */
.sheet {
  padding: 4px 8px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
table {
  width: 100%;
  border-collapse: collapse;
  font-family: var(--enc-font-condensed);
  font-size: var(--enc-table-size, 13px);
}
th,
td {
  padding: 8px 12px;
  border-bottom: 1px solid var(--enc-hairline);
  text-align: left;
  vertical-align: top;
}
thead th {
  color: var(--enc-ink-secondary);
}
tbody th {
  font-weight: 400;
}
@media (min-width: 641px) {
  tbody tr:last-child > th,
  tbody tr:last-child > td {
    border-bottom: 0;
  }
}
.name {
  color: var(--enc-ink);
  font-weight: 600;
}
.call {
  white-space: nowrap;
}

/* Phone: the cards of enc-cards (tokens.css); the name is the card's title and a 48 px target. */
@media (max-width: 640px) {
  .sheet {
    padding: 0;
    border: 0;
    background: none;
  }
  tbody th {
    display: flex;
    align-items: center;
  }
  .name {
    display: flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
  .call {
    width: 100%;
  }
}
</style>
