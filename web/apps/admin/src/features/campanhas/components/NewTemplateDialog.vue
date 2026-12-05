<script setup lang="ts">
/**
 * NewTemplateDialog is "Novo modelo" (`ads:manage`, ADR 0043, phase 5): a drawer,
 * a full-screen sheet on a phone. The store types a plain name and the message,
 * with "Inserir primeiro nome" for {{1}}; the last line "Para não receber mais,
 * responda Parar." is Encomendo's and is only shown. An optional button leads
 * to the store page, a kit, an item or "Monte o seu". "Como a pessoa vê" is the
 * message with "Maria" in place of {{1}}. The draft and the call are the
 * store's; the checks here only save a round trip, and the API's field
 * messages replace them.
 */
import type { ItemSummary, KitSummary } from '@encomendo/api'
import { BaseButton, BaseDialog, BaseInput, BaseSelect } from '@encomendo/ui'
import { computed, ref, useTemplateRef } from 'vue'

import CatalogPicker from '../../pedidos/components/CatalogPicker.vue'
import AdTextArea from '../../anuncios/components/AdTextArea.vue'
import { type ButtonKind, buttonChoices, firstName, footer, limits, preview, type TemplateDraft } from '../newTemplateForm'

const draft = defineModel<TemplateDraft>('draft', { required: true })

defineProps<{
  saving: boolean
  /** formError is the message above the form; `fieldErrors` the ones next to the fields. */
  formError: string | null
  fieldErrors: Readonly<Record<string, string>>
  items: readonly ItemSummary[]
  kits: readonly KitSummary[]
  searching: boolean
  pickerError: string | null
}>()

const emit = defineEmits<{
  submit: []
  cancel: []
  chooseButton: [kind: ButtonKind]
  search: [what: 'items' | 'kits', text: string]
  chooseTarget: [id: string]
}>()

const message = useTemplateRef<InstanceType<typeof AdTextArea>>('message')
const picking = ref<'items' | 'kits' | null>(null)
const hasFirstName = computed(() => draft.value.body.includes(firstName))
const needsTarget = computed(() => draft.value.buttonKind === 'kit' || draft.value.buttonKind === 'item')
const choices = buttonChoices.map((choice) => ({ value: choice.value, label: choice.label }))

function choose(id: string): void {
  picking.value = null
  emit('chooseTarget', id)
}

function selectKind(value: string): void {
  const choice = buttonChoices.find((one) => one.value === value)
  if (choice !== undefined) emit('chooseButton', choice.value)
}

</script>

<template>
  <BaseDialog
    title="Novo modelo"
    variant="drawer"
    @close="emit('cancel')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('submit')"
    >
      <p
        v-if="formError"
        role="alert"
        class="error"
      >
        {{ formError }}
      </p>

      <BaseInput
        v-model="draft.name"
        label="Nome do modelo"
        hint="Só para você achar o modelo. Os clientes não veem."
        autocomplete="off"
        :error="fieldErrors.name ?? null"
      />

      <div class="message">
        <AdTextArea
          ref="message"
          v-model="draft.body"
          label="Mensagem"
          :limit="limits.body"
          :rows="5"
          hint="Escreva {{1}} onde entra o primeiro nome da pessoa. Ex.: Oi, {{1}}! Chegaram os kits de verão."
          :error="fieldErrors.body ?? null"
        />
        <BaseButton
          :disabled="hasFirstName"
          @click="message?.insertAtCaret(firstName)"
        >
          Inserir primeiro nome
        </BaseButton>
        <p class="footer">
          {{ footer }}
        </p>
        <p class="muted">
          A Meta exige um jeito de parar. O Encomendo põe esta linha em toda mensagem.
        </p>
      </div>

      <BaseSelect
        :model-value="draft.buttonKind"
        label="Botão (opcional)"
        :options="choices"
        @update:model-value="selectKind"
      />
      <template v-if="draft.buttonKind !== ''">
        <div
          v-if="needsTarget"
          class="target"
        >
          <p
            v-if="draft.target"
            class="chosen"
          >
            <span class="muted">{{ draft.buttonKind === 'kit' ? 'Kit escolhido' : 'Item escolhido' }}</span>
            <strong>{{ draft.target.name }}</strong>
          </p>
          <BaseButton @click="picking = draft.buttonKind === 'kit' ? 'kits' : 'items'">
            {{ draft.buttonKind === 'kit' ? 'Buscar kit' : 'Buscar item' }}
          </BaseButton>
          <p
            v-if="fieldErrors['button.target']"
            role="alert"
            class="error"
          >
            {{ fieldErrors['button.target'] }}
          </p>
        </div>
        <BaseInput
          v-model="draft.buttonLabel"
          label="Texto do botão"
          autocomplete="off"
          :error="fieldErrors['button.label'] ?? null"
        />
      </template>

      <section
        class="seen"
        aria-label="Como a pessoa vê"
      >
        <h3>Como a pessoa vê</h3>
        <div class="bubble">
          <p class="text">
            {{ preview(draft.body) }}
          </p>
          <p class="footer">
            {{ footer }}
          </p>
          <p
            v-if="draft.buttonKind !== ''"
            class="fake-button"
          >
            {{ draft.buttonLabel }}
          </p>
        </div>
      </section>
      <p class="muted">
        Só novidades e ofertas. Avisos de pedido continuam pelo botão do WhatsApp de cada pedido.
      </p>

      <p
        v-if="saving"
        role="status"
        class="muted"
      >
        Enviando o modelo para a Meta…
      </p>

      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="saving"
        >
          Enviar para análise
        </BaseButton>
        <BaseButton @click="emit('cancel')">
          Cancelar
        </BaseButton>
      </div>
    </form>
  </BaseDialog>
  <CatalogPicker
    v-if="picking"
    :what="picking"
    :title="picking === 'items' ? 'Buscar item' : 'Buscar kit'"
    :items="items"
    :kits="kits"
    :searching="searching"
    :error="pickerError"
    offer-on-request
    @search="(text) => emit('search', picking ?? 'items', text)"
    @choose="choose"
    @close="picking = null"
  />
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
h3 {
  margin: 0 0 var(--enc-space-2);
  font-size: var(--enc-text-body, inherit);
}
.message {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.footer {
  color: var(--enc-ink-secondary);
  font-style: italic;
}
.target {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.chosen {
  display: flex;
  flex-direction: column;
}
.bubble {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  max-width: 320px;
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.text {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.fake-button {
  padding: var(--enc-space-2);
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  text-align: center;
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .message,
  .message > :deep(.enc-button) {
    align-items: stretch;
  }
}
</style>
