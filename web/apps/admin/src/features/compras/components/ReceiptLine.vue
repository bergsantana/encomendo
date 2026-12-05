<script setup lang="ts">
/**
 * ReceiptLine is one line of Receber itens: "{qtd}× {item}", its choices and
 * "Pedido P-0231", with two large buttons, "Tudo certo" and "Com defeito".
 * A checked line offers "Foto do item" (up to 2); a defective one also asks
 * "O que houve?", which "Salvar recebimento" requires. A line bought for the
 * stock says "Para o estoque" instead of the order, and a line flagged "Avisar o
 * fornecedor" that the API allows to keep offers "Guardar no estoque" beside
 * "Tudo certo". Pressing the same
 * button again takes the check back. It sends nothing: the screen's store
 * keeps the checks, the notes and the photos.
 */
import { BaseButton, IconAlertTriangle, IconCheck, StatusBadge } from '@encomendo/ui'
import { computed, useId } from 'vue'

import { choicesText, forStockLabel } from '../labels'
import { type EntryMark, isRestock, type ReceivableLine } from '../receipt'
import PhotoPicker from './PhotoPicker.vue'

const props = defineProps<{
  line: ReceivableLine
  /** mark is what was said about this line, or null while it is unchecked. */
  mark: EntryMark | null
  /** noteError asks for the defect's note ("Conte o que houve com {item}."), or is null. */
  noteError: string | null
  photoError: string | null
  /** locked holds the line still, while a receipt is being saved: what is typed or checked now would not be in it. */
  locked: boolean
}>()

const emit = defineEmits<{
  check: [check: 'ok' | 'defective']
  keep: []
  note: [text: string]
  addPhotos: [files: File[]]
  removePhoto: [photoId: number]
}>()

const noteId = useId()
/** canKeep is "Guardar no estoque": only a line of a pedido de compra the API flagged as allowed. */
const canKeep = computed(() => !isRestock(props.line) && props.line.keepInStockAllowed === true)
const kept = computed(() => props.mark?.check === 'ok' && props.mark.keepInStock === true)
const okOnly = computed(() => props.mark?.check === 'ok' && !kept.value)
</script>

<template>
  <li class="line">
    <p class="what enc-number">
      {{ line.quantity }}× {{ line.name }}
    </p>
    <p
      v-if="line.choices.length > 0"
      class="muted"
    >
      {{ choicesText(line.choices) }}
    </p>
    <StatusBadge
      v-if="isRestock(line)"
      :label="forStockLabel"
      phase="sourcing"
    />
    <p
      v-else
      class="muted"
    >
      Pedido <span class="enc-code">{{ line.orderNumber }}</span>
    </p>

    <div class="checks">
      <BaseButton
        class="check enc-check-pair"
        :class="{ chosen: okOnly }"
        :disabled="locked"
        :aria-pressed="okOnly"
        :aria-label="`Tudo certo: ${line.name}`"
        @click="emit('check', 'ok')"
      >
        <IconCheck
          v-if="okOnly"
          :size="24"
          aria-hidden="true"
        />
        Tudo certo
      </BaseButton>
      <BaseButton
        v-if="canKeep"
        class="check enc-check-pair"
        :class="{ chosen: kept }"
        :disabled="locked"
        :aria-pressed="kept"
        :aria-label="`Guardar no estoque: ${line.name}`"
        @click="emit('keep')"
      >
        <IconCheck
          v-if="kept"
          :size="24"
          aria-hidden="true"
        />
        Guardar no estoque
      </BaseButton>
      <BaseButton
        class="check enc-check-pair"
        :class="{ chosen: mark?.check === 'defective' }"
        :disabled="locked"
        :aria-pressed="mark?.check === 'defective'"
        :aria-label="`Com defeito: ${line.name}`"
        @click="emit('check', 'defective')"
      >
        <IconAlertTriangle
          v-if="mark?.check === 'defective'"
          :size="24"
          aria-hidden="true"
        />
        Com defeito
      </BaseButton>
    </div>

    <template v-if="mark">
      <div
        v-if="mark.check === 'defective'"
        class="note"
      >
        <label :for="noteId">O que houve?</label>
        <textarea
          :id="noteId"
          rows="3"
          maxlength="500"
          :value="mark.note"
          :disabled="locked"
          :aria-invalid="noteError ? 'true' : undefined"
          :aria-describedby="noteError ? `${noteId}-error` : undefined"
          @input="emit('note', ($event.target as HTMLTextAreaElement).value)"
        />
        <p
          v-if="noteError"
          :id="`${noteId}-error`"
          role="alert"
          class="error"
        >
          {{ noteError }}
        </p>
      </div>
      <PhotoPicker
        label="Foto do item"
        :photos="mark.photos"
        :subject="line.name"
        :error="photoError"
        named
        :disabled="locked"
        @add="emit('addPhotos', $event)"
        @remove="emit('removePhoto', $event)"
      />
    </template>
  </li>
</template>

<style scoped>
.line {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
p {
  margin: 0;
}
/* What to receive is the first thing on the card; the supplier's group and the order sit right under it, above the two checks. */
.what {
  font-size: 1.1em;
  font-weight: 600;
}
.muted {
  color: var(--enc-ink-secondary);
}
.checks {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-self: stretch;
}
.check {
  display: inline-flex;
  flex: 1 1 140px;
  align-items: center;
  justify-content: center;
  gap: 8px;
}
/* On a desktop the pair keeps a fixed width, side by side, instead of stretching across the page. */
@media (min-width: 1024px) {
  .check {
    flex: 0 1 220px;
  }
}
@media (max-width: 640px) {
  .line {
    padding: 13px 14px;
  }
}
/* Selection is the one use of the accent besides focus: a ring, plus the icon and the heavier border, never color alone. */
.check.chosen {
  border: 2px solid var(--enc-ink);
  box-shadow: 0 0 0 3px var(--enc-accent);
}
.note {
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-self: stretch;
}
.note label {
  font-weight: 600;
}
textarea {
  padding: 8px 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
textarea[aria-invalid='true'] {
  border-color: var(--enc-status-alert-text);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
</style>
