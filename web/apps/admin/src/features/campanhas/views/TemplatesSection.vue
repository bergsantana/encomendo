<script setup lang="ts">
/**
 * TemplatesSection is "Modelos de mensagem" in the tab Campanhas de WhatsApp
 * (ADR 0043, phase 5). Every role that reads Anúncios (`ads:read`) sees the
 * templates with Meta's review; the Dono and the Admin (`ads:manage`) get "Novo
 * modelo" and "Excluir". Each row is the message as "Maria" reads it, so the
 * store knows what people receive. The status, the text and "De outra conta do
 * WhatsApp" are the server's; the screen words them.
 */
import type { MessageTemplate } from '@encomendo/api'
import { BaseButton, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted, ref } from 'vue'

import { usePermission } from '../../../composables/usePermission'
import { formatDate } from '../../../format'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import ConfirmDialog from '../../anuncios/components/ConfirmDialog.vue'
import NewTemplateDialog from '../components/NewTemplateDialog.vue'
import TemplateStatusBadge from '../components/TemplateStatusBadge.vue'
import { templateStatusNote } from '../labels'
import { useTemplatesStore } from '../templatesStore'

const store = useTemplatesStore()
const { items, loading, loaded, error, notice, removeError, removeReferences, draft, creating, createError, createFieldErrors, removing, pickerItems, pickerKits, searching, pickerError } = storeToRefs(store)
const { timeZone } = storeToRefs(useStoreFeaturesStore())
const canManage = usePermission('ads:manage')

const writing = ref(false)
const deleting = ref<MessageTemplate | null>(null)

onMounted(() => store.open())

function startNew(): void {
  store.startNew()
  writing.value = true
}

async function submit(): Promise<void> {
  if (await store.create()) writing.value = false
}

async function confirmDelete(): Promise<void> {
  const template = deleting.value
  if (template !== null) await store.remove(template)
  deleting.value = null
}
</script>

<template>
  <PageSection
    title="Modelos de mensagem"
    aria-label="Modelos de mensagem"
  >
    <template
      v-if="canManage && loaded && items.length > 0"
      #actions
    >
      <BaseButton @click="startNew">
        Novo modelo
      </BaseButton>
    </template>

    <p
      v-if="notice"
      role="status"
      class="strong"
    >
      {{ notice }}
    </p>
    <div
      v-if="removeError"
      class="alert"
    >
      <p role="alert">
        {{ removeError }}
      </p>
      <ul v-if="removeReferences.length > 0">
        <li
          v-for="name in removeReferences"
          :key="name"
        >
          {{ name }}
        </li>
      </ul>
    </div>
    <div
      v-if="error"
      class="alert"
    >
      <p role="alert">
        {{ error }}
      </p>
      <BaseButton @click="store.open()">
        Tentar de novo
      </BaseButton>
    </div>

    <p
      v-if="loading && items.length === 0"
      role="status"
      class="muted"
    >
      Carregando os modelos…
    </p>
    <div
      v-else-if="loaded && items.length === 0"
      class="empty"
    >
      <p>Nenhum modelo ainda. A Meta precisa aprovar cada mensagem antes do primeiro envio.</p>
      <BaseButton
        v-if="canManage"
        @click="startNew"
      >
        Novo modelo
      </BaseButton>
    </div>

    <ul
      v-if="items.length > 0"
      class="templates"
      aria-label="Modelos de mensagem"
    >
      <li
        v-for="template in items"
        :key="template.id"
        class="template"
      >
        <div class="head">
          <strong>{{ template.name }}</strong>
          <TemplateStatusBadge :status="template.status" />
        </div>
        <p class="message">
          {{ template.preview }}
        </p>
        <p
          v-if="template.button"
          class="muted"
        >
          Botão: {{ template.button.label }}
        </p>
        <p
          v-if="template.status === 'rejected' && template.rejectionReason"
          class="strong"
        >
          Recusado pela Meta: {{ template.rejectionReason }}
        </p>
        <p
          v-else-if="(template.status === 'paused' || template.status === 'disabled') && template.rejectionReason"
          class="muted"
        >
          {{ template.rejectionReason }}
        </p>
        <p
          v-if="templateStatusNote[template.status]"
          class="muted"
        >
          {{ templateStatusNote[template.status] }}
        </p>
        <p
          v-if="template.otherAccount"
          class="strong"
        >
          De outra conta do WhatsApp: não pode ser usado.
        </p>
        <div class="foot">
          <span class="muted">Criado em {{ formatDate(template.createdAt, timeZone) }}</span>
          <BaseButton
            v-if="canManage"
            variant="quiet"
            :aria-label="`Excluir ${template.name}`"
            @click="deleting = template"
          >
            Excluir
          </BaseButton>
        </div>
      </li>
    </ul>

    <NewTemplateDialog
      v-if="writing"
      v-model:draft="draft"
      :saving="creating"
      :form-error="createError"
      :field-errors="createFieldErrors"
      :items="pickerItems"
      :kits="pickerKits"
      :searching="searching"
      :picker-error="pickerError"
      @submit="submit"
      @cancel="writing = false"
      @choose-button="store.chooseButton"
      @search="store.searchTargets"
      @choose-target="store.chooseTarget"
    />
    <ConfirmDialog
      v-if="deleting"
      title="Excluir o modelo?"
      :message="`Excluir o modelo ${deleting.name}? Ele também é apagado na Meta. As campanhas já enviadas continuam no histórico.`"
      confirm="Excluir"
      :busy="removing"
      @confirm="confirmDelete"
      @close="deleting = null"
    />
  </PageSection>
</template>

<style scoped>
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.alert,
.empty {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
/* The templates are cards of the section, two to a row when there is room. */
.templates {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 360px), 1fr));
  gap: var(--enc-space-4);
  margin: 0;
  padding: 0;
  list-style: none;
}
.template {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.head,
.foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.message {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

@media (max-width: 640px) {
  .template {
    padding: 13px 14px;
  }
  .alert,
  .empty {
    align-items: stretch;
  }
}
</style>
