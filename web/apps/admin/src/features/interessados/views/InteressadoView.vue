<script setup lang="ts">
/**
 * InteressadoView is the page of one Interessado (ADR 0043, phase 3): the name,
 * status, WhatsApp, e-mail and origin, "Já é cliente: {nome}" when a customer
 * has the same WhatsApp, the actions and "Histórico". Every role reads it
 * (`order:read`); the roles that write orders (`order:write`) get "Chamar no
 * WhatsApp", "Criar pedido", "Mudar status", "Corrigir dados" and "Adicionar
 * observação", and the Dono and Admin (`order:manage`) "Apagar dados", which asks
 * first because it cannot be undone. "Chamar no WhatsApp" opens the server's link
 * and changes nothing; after it a "Novo" Interessado is asked "Já falou com a
 * pessoa?". An erased Interessado is a page with its status, origin, dates and
 * history, and no actions. The API checks every permission again.
 */
import { ActionMenu, BaseButton, IconBrandWhatsapp, PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { formatCivilDate, formatDate } from '../../../format'
import { formatWhatsapp } from '../../../phone'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import ConfirmDialog from '../../anuncios/components/ConfirmDialog.vue'
import NewsConsentSection from '../../campanhas/components/NewsConsentSection.vue'
import { firstWord } from '../../campanhas/labels'
import EditLeadDialog from '../components/EditLeadDialog.vue'
import LeadHistory from '../components/LeadHistory.vue'
import LeadStatusBadge from '../components/LeadStatusBadge.vue'
import NoteDialog from '../components/NoteDialog.vue'
import { sourceWord, statusWord } from '../labels'
import { useLeadStore } from '../leadStore'

const store = useLeadStore()
const { lead, loading, loadError, notFound, notice, actionError, conflict, busy, offerTalking, moves, editError, editFieldErrors, noteError, noteFieldErrors } = storeToRefs(store)
const features = useStoreFeaturesStore()
const { timeZone, campaignsEnabled } = storeToRefs(features)
const canWrite = usePermission('order:write')
const canManage = usePermission('order:manage')
const route = useRoute()
const router = useRouter()

const eraseMessage = computed(
  () =>
    `O nome, o WhatsApp, o e-mail, as respostas e as observações são apagados para sempre. Os pedidos e os clientes não mudam.${campaignsEnabled.value ? ' Se recebia novidades pelo WhatsApp, deixa de receber.' : ''}`,
)
const asking = ref<'edit' | 'note' | 'erase' | 'converted' | null>(null)
const leadId = computed(() => String(route.params.leadId))
/** acting is true for an Interessado whose data are still there and who can still be acted on. */
const acting = computed(() => lead.value !== null && !lead.value.anonymized)

onMounted(() => store.open(leadId.value))
watch(leadId, (id) => {
  if (route.name === 'lead') void store.open(id)
})

function call(): void {
  if (lead.value !== null) store.call(lead.value.whatsappUrl, lead.value.status)
}

function createOrder(): void {
  if (lead.value !== null) void router.push({ name: 'new-order', query: { interessado: lead.value.id } })
}

async function choose(status: 'talking' | 'converted' | 'lost'): Promise<void> {
  if (status === 'converted') {
    asking.value = 'converted'
    return
  }
  await store.move(status)
}

async function confirmConverted(): Promise<void> {
  await store.move('converted')
  asking.value = null
}

async function confirmErase(): Promise<void> {
  await store.erase()
  asking.value = null
}

async function saveEdit(name: string, email: string): Promise<void> {
  if (await store.correct(name, email)) asking.value = null
}

async function saveNote(text: string): Promise<void> {
  if (await store.addNote(text)) asking.value = null
}

async function reload(): Promise<void> {
  asking.value = null
  await store.reload()
}
</script>

<template>
  <section class="lead">
    <template v-if="notFound">
      <PageHeader title="Interessado" />
      <p
        role="alert"
        class="error"
      >
        Interessado não encontrado.
      </p>
      <RouterLink :to="{ name: 'leads' }">
        Voltar para Interessados
      </RouterLink>
    </template>
    <template v-else-if="lead === null">
      <PageHeader title="Interessado" />
      <p
        v-if="loadError"
        role="alert"
        class="error"
      >
        {{ loadError }}
      </p>
      <BaseButton
        v-if="loadError"
        @click="store.open(leadId)"
      >
        Tentar de novo
      </BaseButton>
      <p
        v-else-if="loading"
        role="status"
        class="muted"
      >
        Carregando o interessado…
      </p>
    </template>

    <template v-else>
      <PageHeader :title="lead.anonymized ? 'Interessado apagado' : (lead.name ?? 'Interessado')">
        <template #status>
          <LeadStatusBadge :status="lead.status" />
        </template>
        <span class="context">
          <span v-if="lead.phone">{{ formatWhatsapp(lead.phone) }}</span>
          <span v-if="lead.email">{{ lead.email }}</span>
          <span>{{ sourceWord(lead.source) }}</span>
        </span>
        <template
          v-if="canWrite && acting"
          #actions
        >
          <BaseButton
            variant="primary"
            :disabled="busy"
            @click="call"
          >
            <IconBrandWhatsapp
              :size="16"
              aria-hidden="true"
            />
            Chamar no WhatsApp
          </BaseButton>
          <BaseButton
            v-if="lead.status !== 'converted'"
            :disabled="busy"
            @click="createOrder"
          >
            Criar pedido
          </BaseButton>
          <ActionMenu
            v-if="moves.length > 0"
            label="Mudar status"
          >
            <BaseButton
              v-for="move in moves"
              :key="move"
              variant="quiet"
              :disabled="busy"
              @click="choose(move)"
            >
              {{ statusWord[move] }}
            </BaseButton>
          </ActionMenu>
          <ActionMenu label="Mais ações">
            <BaseButton
              variant="quiet"
              @click="asking = 'edit'"
            >
              Corrigir dados
            </BaseButton>
            <BaseButton
              variant="quiet"
              @click="asking = 'note'"
            >
              Adicionar observação
            </BaseButton>
            <BaseButton
              v-if="canManage"
              variant="quiet"
              @click="asking = 'erase'"
            >
              Apagar dados
            </BaseButton>
          </ActionMenu>
        </template>
      </PageHeader>

      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>
      <div
        v-if="actionError"
        class="alert"
      >
        <p role="alert">
          {{ actionError }}
        </p>
        <BaseButton
          v-if="conflict"
          @click="reload"
        >
          Recarregar
        </BaseButton>
      </div>

      <div class="sheets">
        <div class="side">
          <div
            v-if="lead.anonymized"
            class="facts sheet"
          >
            <p class="strong">
              Os dados deste interessado foram apagados{{ lead.anonymizedAt ? ` em ${formatDate(lead.anonymizedAt, timeZone)}` : '' }}.
            </p>
            <p class="muted">
              Última atividade {{ formatDate(lead.lastActivityAt, timeZone) }}.
            </p>
          </div>
          <div
            v-else-if="lead.customer || lead.order || lead.anonymizesOn"
            class="facts sheet"
          >
            <p v-if="lead.customer">
              Já é cliente:
              <RouterLink :to="{ name: 'customer', params: { customerId: lead.customer.id } }">
                {{ lead.customer.name }}
              </RouterLink>
            </p>
            <p v-if="lead.order">
              <RouterLink :to="{ name: 'order', params: { orderId: lead.order.orderId } }">
                Virou pedido {{ lead.order.orderNumber }}
              </RouterLink>
            </p>
            <p
              v-if="lead.anonymizesOn"
              class="muted"
            >
              Sem pedido, os dados são apagados em {{ formatCivilDate(lead.anonymizesOn) }}.
            </p>
          </div>

          <div
            v-if="offerTalking && lead.status === 'new' && canWrite"
            class="offer sheet"
          >
            <p class="strong">
              Já falou com a pessoa?
            </p>
            <BaseButton
              :disabled="busy"
              @click="store.move('talking')"
            >
              Marcar como Em conversa
            </BaseButton>
          </div>

          <div
            v-if="!lead.anonymized && campaignsEnabled"
            class="sheet"
          >
            <NewsConsentSection
              :subject="{ kind: 'lead', id: lead.id }"
              :first-name="firstWord(lead.name ?? '')"
            />
          </div>
        </div>

        <LeadHistory
          :entries="lead.entries"
          :truncated="lead.entriesTruncated"
          :time-zone="timeZone"
        />
      </div>
    </template>

    <EditLeadDialog
      v-if="asking === 'edit' && lead"
      :name="lead.name ?? ''"
      :email="lead.email ?? ''"
      :saving="busy"
      :form-error="editError"
      :field-errors="editFieldErrors"
      :conflict="conflict"
      @save="saveEdit"
      @cancel="asking = null"
      @reload="reload"
    />
    <NoteDialog
      v-if="asking === 'note'"
      :saving="busy"
      :form-error="noteError"
      :field-errors="noteFieldErrors"
      :conflict="conflict"
      @save="saveNote"
      @cancel="asking = null"
      @reload="reload"
    />
    <ConfirmDialog
      v-if="asking === 'converted'"
      title="Marcar como Virou pedido?"
      message="Isso não pode ser desfeito."
      confirm="Marcar"
      :busy="busy"
      @confirm="confirmConverted"
      @close="asking = null"
    />
    <ConfirmDialog
      v-if="asking === 'erase' && lead"
      :title="`Apagar os dados de ${lead.name ?? ''}?`"
      :message="eraseMessage"
      confirm="Apagar dados"
      :busy="busy"
      @confirm="confirmErase"
      @close="asking = null"
    />
  </section>
</template>

<style scoped>
.lead {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.error,
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.context {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
  overflow-wrap: anywhere;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.facts,
.offer {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
.offer {
  align-items: flex-start;
}
/* Who the person already is, the question about talking, and the news consent: sheets, then the history beside them from 1100 px. */
.sheet {
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.sheets,
.side {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  align-self: stretch;
}
.side {
  align-self: auto;
  min-width: 0;
}
@media (min-width: 1100px) {
  .sheets {
    display: grid;
    grid-template-columns: 400px minmax(0, 1fr);
    align-items: start;
  }
}
/* A lead with nothing to show beside its history (no customer, order or erasure date) leaves no empty column. */
.side:empty {
  display: none;
}
@media (min-width: 1100px) {
  .sheets:has(> .side:empty) {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 640px) {
  .lead,
  .offer {
    align-items: stretch;
  }
  .sheet {
    padding: 13px 14px;
  }
}
</style>
