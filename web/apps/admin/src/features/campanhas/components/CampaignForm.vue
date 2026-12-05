<script setup lang="ts">
/**
 * CampaignForm is "Nova campanha" and a draft's page (`ads:manage`, ADR 0043,
 * phase 5): the name only the store sees, "Modelo" (approved ones can be
 * picked, the others are listed off with their status), "Quem recebe" with the
 * server's live count and estimated cost, "Salvar rascunho" and "Enviar
 * campanha". The draft is the parent's; this form only edits it. The count under
 * the audience is the server's, never worked out here.
 */
import type { AudiencePreview, MessageTemplate } from '@encomendo/api'
import { BaseButton, BaseInput, BaseSelect, PageSection } from '@encomendo/ui'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'

import { type AudienceKind, type CampaignDraft } from '../campaignForm'
import { isLeadStatus, leadChoices, templateStatusWord } from '../labels'
import AudienceSummary from './AudienceSummary.vue'

const draft = defineModel<CampaignDraft>('draft', { required: true })

const props = defineProps<{
  templates: readonly MessageTemplate[]
  /** formError is the message above the form; `fieldErrors` the ones next to the fields. */
  formError: string | null
  fieldErrors: Readonly<Record<string, string>>
  /** actionError is why the last send was refused. */
  actionError: string | null
  saving: boolean
  sending: boolean
  preview: AudiencePreview | null
  previewing: boolean
  previewError: string | null
}>()

const emit = defineEmits<{
  save: []
  send: []
}>()

const kinds: readonly { value: Exclude<AudienceKind, ''>; label: string }[] = [
  { value: 'all_consented', label: 'Todos que aceitaram receber novidades' },
  { value: 'recent_customers', label: '' },
  { value: 'leads', label: 'Interessados' },
]

/** usable says whether a template can be picked: approved, and made in the WhatsApp account now connected. */
function usable(template: MessageTemplate): boolean {
  return template.status === 'approved' && !template.otherAccount
}

const hasApproved = computed(() => props.templates.some(usable))
const leadOptions = [{ value: '', label: 'Escolha' }, ...leadChoices.map((choice) => ({ value: choice.value, label: choice.label }))]
const leadStatus = computed({
  get: () => draft.value.leadStatus,
  set: (value: string) => {
    draft.value.leadStatus = isLeadStatus(value) ? value : ''
  },
})
const picked = computed(() => props.templates.find((template) => template.id === draft.value.templateId))
</script>

<template>
  <form
    class="form"
    novalidate
    @submit.prevent="emit('send')"
  >
    <p
      v-if="formError"
      role="alert"
      class="error"
    >
      {{ formError }}
    </p>
    <p
      v-if="actionError"
      role="alert"
      class="error"
    >
      {{ actionError }}
    </p>

    <div class="layout">
      <div class="fields">
        <div class="sheet">
          <BaseInput
            v-model="draft.name"
            label="Nome da campanha"
            hint="Só para você. Os clientes não veem."
            autocomplete="off"
            :error="fieldErrors.name ?? null"
          />
        </div>

        <fieldset class="group">
          <legend>Modelo</legend>
          <label
            v-for="template in templates"
            :key="template.id"
            class="enc-check"
          >
            <input
              v-model="draft.templateId"
              type="radio"
              name="campaign-template"
              :value="template.id"
              :disabled="!usable(template)"
            >
            <span>
              {{ template.name }}
              <span
                v-if="!usable(template)"
                class="muted"
              >({{ template.otherAccount ? 'De outra conta do WhatsApp' : templateStatusWord[template.status] }})</span>
            </span>
          </label>
          <div
            v-if="!hasApproved"
            class="none"
          >
            <p>Nenhum modelo aprovado ainda.</p>
            <RouterLink
              class="link"
              :to="{ name: 'campaigns' }"
            >
              Novo modelo
            </RouterLink>
          </div>
          <p
            v-if="fieldErrors.templateId"
            role="alert"
            class="error"
          >
            {{ fieldErrors.templateId }}
          </p>
          <section
            v-if="picked"
            class="seen"
            aria-label="Como a pessoa vê"
          >
            <h3>Como a pessoa vê</h3>
            <p class="bubble">
              {{ picked.preview }}
            </p>
          </section>
        </fieldset>

        <fieldset class="group">
          <legend>Quem recebe</legend>
          <label
            v-for="kind in kinds"
            :key="kind.value"
            class="enc-check"
          >
            <input
              v-model="draft.kind"
              type="radio"
              name="campaign-audience"
              :value="kind.value"
            >
            <span v-if="kind.value === 'recent_customers'">Clientes com pedido nos últimos
              <input
                v-model="draft.days"
                class="days"
                type="text"
                inputmode="numeric"
                aria-label="Dias"
                :disabled="draft.kind !== 'recent_customers'"
                :aria-invalid="fieldErrors['audience.days'] ? 'true' : undefined"
                aria-describedby="audience-error"
              > dias</span>
            <span v-else>{{ kind.label }}</span>
          </label>
          <BaseSelect
            v-if="draft.kind === 'leads'"
            v-model="leadStatus"
            label="Status dos interessados"
            :options="leadOptions"
            class="status"
          />
          <p
            v-if="fieldErrors.audience || fieldErrors['audience.days'] || fieldErrors['audience.leadStatus']"
            id="audience-error"
            role="alert"
            class="error"
          >
            {{ fieldErrors.audience ?? fieldErrors['audience.days'] ?? fieldErrors['audience.leadStatus'] }}
          </p>
          <p class="muted">
            Só recebe quem marcou que quer novidades da loja pelo WhatsApp e não pediu para parar.
          </p>
        </fieldset>
      </div>

      <!-- The count and the cost are the last thing read, right above the button that sends. -->
      <PageSection
        class="review"
        aria-label="Revise antes de enviar"
        title="Revise antes de enviar"
        surface
      >
        <AudienceSummary
          :preview="preview"
          :loading="previewing"
          :error="previewError"
        />

        <div class="buttons">
          <BaseButton
            variant="primary"
            type="submit"
            :disabled="saving || sending"
          >
            Enviar campanha
          </BaseButton>
          <BaseButton
            :disabled="saving || sending"
            @click="emit('save')"
          >
            Salvar rascunho
          </BaseButton>
        </div>
      </PageSection>
    </div>
  </form>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  width: 100%;
}
.layout,
.fields {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  min-width: 0;
}
/* Desktop: the choices on the left, the review and the buttons in a sticky column on the right; the DOM order is the reading order. */
@media (min-width: 1100px) {
  .layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 380px;
    align-items: start;
  }
  .review {
    position: sticky;
    top: var(--enc-space-4);
  }
}
.sheet,
.group {
  padding: 19px 21px;
  border: 0;
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  box-shadow: 0 0 0 1px var(--enc-hairline);
}
p {
  margin: 0;
}
h3 {
  margin: 0;
  font-size: inherit;
}
.group {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  min-width: 0;
  margin: 0;
}
/* Floated, the legend is an ordinary line of the sheet, so the sheet's top edge is not drawn through it. */
legend {
  float: left;
  width: 100%;
  margin-bottom: var(--enc-space-3);
  padding: 0;
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.012em;
}
legend + * {
  clear: both;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.none {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.link {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
}
.seen {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  margin-top: var(--enc-space-2);
}
.bubble {
  max-width: 320px;
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface-tint);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.days {
  width: 5ch;
  margin: 0 var(--enc-space-1);
  padding: 2px var(--enc-space-1);
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  font: inherit;
  text-align: center;
}
.status {
  max-width: 280px;
  margin-left: var(--enc-space-6);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .sheet,
  .group {
    padding: 13px 14px;
  }
  .days {
    min-height: var(--enc-control-height);
  }
  .buttons > * {
    flex: 1 1 100%;
  }
  .status {
    max-width: none;
    margin-left: 0;
  }
}
</style>
