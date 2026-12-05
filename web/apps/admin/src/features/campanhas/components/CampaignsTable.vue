<script setup lang="ts">
/**
 * CampaignsTable is the list of "Campanhas de WhatsApp": the name (a link to the
 * campaign, whole row clickable), its status, the template, who receives and,
 * once started, "{n} pessoas · {n} entregues · {n} lidas" and the date. On the
 * phone each campaign is a compact card. Counts are the API's; nothing is added
 * up here, and no row ever names a person.
 */
import type { CampaignSummary } from '@encomendo/api'
import { RouterLink } from 'vue-router'

import { formatDate } from '../../../format'
import { audienceWord, formatCount, peopleWord } from '../labels'
import CampaignStatusBadge from './CampaignStatusBadge.vue'

defineProps<{
  items: readonly CampaignSummary[]
  timeZone: string | undefined
}>()

function countsWord(campaign: CampaignSummary): string {
  const results = campaign.results
  if (results === undefined) return ''
  return `${peopleWord(results.recipients)} · ${formatCount(results.delivered)} ${results.delivered === 1 ? 'entregue' : 'entregues'} · ${formatCount(results.read)} ${results.read === 1 ? 'lida' : 'lidas'}`
}
</script>

<template>
  <div class="sheet">
    <table class="enc-cards enc-cards--rows enc-cards--aside enc-rows-linked">
      <caption class="enc-visually-hidden">
        Campanhas de WhatsApp
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Campanha
          </th>
          <th scope="col">
            Modelo
          </th>
          <th scope="col">
            Quem recebe
          </th>
          <th scope="col">
            Status
          </th>
          <th scope="col">
            Envio
          </th>
          <th scope="col">
            Data
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="campaign in items"
          :key="campaign.id"
        >
          <th
            scope="row"
            class="enc-cards__title"
          >
            <RouterLink
              class="enc-row-link name"
              :to="{ name: 'campaign', params: { campaignId: campaign.id } }"
            >
              {{ campaign.name }}
            </RouterLink>
          </th>
          <td
            class="enc-cards__line"
            data-label="Modelo"
          >
            {{ campaign.template.name }}
          </td>
          <td
            class="enc-cards__line"
            data-label="Quem recebe"
          >
            {{ audienceWord(campaign.audience) }}
          </td>
          <td
            class="enc-cards__aside"
            data-label="Status"
          >
            <CampaignStatusBadge :status="campaign.status" />
          </td>
          <td
            class="enc-cards__meta"
            data-label="Envio"
          >
            {{ countsWord(campaign) || '—' }}
          </td>
          <td
            class="enc-cards__meta"
            data-label="Data"
          >
            {{ formatDate(campaign.startedAt ?? campaign.createdAt, timeZone) }}
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
/* The list is a white sheet on the ground (admin v2); on a phone each campaign is its own card instead. */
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
}
</style>
