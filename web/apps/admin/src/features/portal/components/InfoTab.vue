<script setup lang="ts">
/**
 * InfoTab is "Informações": the short description, the opening hours, the
 * pickup address, the store's WhatsApp number (changed in Configurações, not
 * here) and up to five "Mais informações" of the store's own, each a title
 * and a text. Everything is plain text; the page never renders it as HTML.
 */
import { BaseButton, BaseInput } from '@encomendo/ui'
import { useId } from 'vue'
import { RouterLink } from 'vue-router'

import { type InfoDraft, type Issues, maxExtra } from '../form'

defineProps<{
  issues: Issues
  busy: boolean
  /** whatsapp is the number of Configurações as people write it, or null when none is set. */
  whatsapp: string | null
  /** canChangeWhatsapp shows the link to Configurações, which only the owner opens. */
  canChangeWhatsapp: boolean
}>()

const model = defineModel<InfoDraft>({ required: true })

const emit = defineEmits<{
  save: []
}>()

const prefix = useId()

function set(patch: Partial<InfoDraft>): void {
  model.value = { ...model.value, ...patch }
}

function setExtra(index: number, patch: Partial<InfoDraft['extra'][number]>): void {
  set({ extra: model.value.extra.map((field, position) => (position === index ? { ...field, ...patch } : field)) })
}

function addExtra(): void {
  set({ extra: [...model.value.extra, { title: '', text: '' }] })
}

function removeExtra(index: number): void {
  set({ extra: model.value.extra.filter((_, position) => position !== index) })
}
</script>

<template>
  <form
    class="tab"
    aria-label="Informações"
    novalidate
    @submit.prevent="emit('save')"
  >
    <BaseInput
      :model-value="model.description"
      label="Descrição curta"
      hint="Aparece sob o nome e quando o link é compartilhado. Até 160 caracteres."
      :error="issues['info.description'] ?? null"
      @update:model-value="set({ description: $event })"
    />
    <BaseInput
      :model-value="model.hours"
      label="Horário"
      hint="Como Seg a sex, 9h às 18h."
      :error="issues['info.hours'] ?? null"
      @update:model-value="set({ hours: $event })"
    />
    <BaseInput
      :model-value="model.pickupAddress"
      label="Endereço para retirada"
      :error="issues['info.pickupAddress'] ?? null"
      @update:model-value="set({ pickupAddress: $event })"
    />

    <div class="whatsapp">
      <p class="label">
        WhatsApp da loja
      </p>
      <p>{{ whatsapp ?? 'Não informado' }}</p>
      <RouterLink
        v-if="canChangeWhatsapp"
        :to="{ name: 'settings' }"
        class="link-button"
      >
        Alterar em Configurações
      </RouterLink>
    </div>

    <fieldset class="extras">
      <legend>Mais informações</legend>
      <p
        v-if="issues['info.extra']"
        role="alert"
        class="error"
      >
        {{ issues['info.extra'] }}
      </p>
      <fieldset
        v-for="(field, index) in model.extra"
        :key="index"
        class="extra"
      >
        <legend class="enc-visually-hidden">
          {{ `Informação ${index + 1}` }}
        </legend>
        <BaseInput
          :model-value="field.title"
          label="Título"
          :error="issues[`info.extra[${index}].title`] ?? null"
          @update:model-value="setExtra(index, { title: $event })"
        />
        <div class="enc-field">
          <label
            class="enc-field__label"
            :for="`${prefix}-text-${index}`"
          >Texto</label>
          <textarea
            :id="`${prefix}-text-${index}`"
            rows="3"
            :value="field.text"
            :aria-invalid="issues[`info.extra[${index}].text`] ? 'true' : undefined"
            :aria-describedby="issues[`info.extra[${index}].text`] ? `${prefix}-text-${index}-error` : undefined"
            @input="setExtra(index, { text: ($event.target as HTMLTextAreaElement).value })"
          />
          <p
            v-if="issues[`info.extra[${index}].text`]"
            :id="`${prefix}-text-${index}-error`"
            class="error"
          >
            {{ issues[`info.extra[${index}].text`] }}
          </p>
        </div>
        <BaseButton
          :aria-label="`Remover informação ${index + 1}`"
          @click="removeExtra(index)"
        >
          Remover
        </BaseButton>
      </fieldset>
      <BaseButton
        :disabled="model.extra.length >= maxExtra"
        @click="addExtra"
      >
        Adicionar informação
      </BaseButton>
      <p
        v-if="model.extra.length >= maxExtra"
        class="hint"
      >
        Use até 5 informações.
      </p>
    </fieldset>

    <div class="actions enc-sheet-actions">
      <BaseButton
        type="submit"
        :disabled="busy"
      >
        Salvar
      </BaseButton>
    </div>
  </form>
</template>

<style scoped>
.tab {
  display: flex;
  flex-direction: column;
  gap: 16px;
  max-width: 560px;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.label {
  font-weight: 600;
}
.whatsapp {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
}
fieldset {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
  margin: 0;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
.extra,
.extra :deep(.enc-field),
.enc-field {
  width: 100%;
}
.enc-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.enc-field__label {
  font-weight: 600;
}
textarea {
  padding: 6px 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
.link-button {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.actions {
  display: flex;
  gap: 8px;
}

@media (max-width: 640px) {
  .extras > .enc-button,
  .extra > .enc-button {
    align-self: stretch;
  }
  .link-button {
    justify-content: center;
    align-self: stretch;
  }
}
</style>
