<script setup lang="ts">
/**
 * PostingFeeForm is "Remuneração por postagem" in Configurações › Envio (ADR
 * 0040): a percent of the Melhor Envio frete plus a fixed amount, with its own
 * "Salvar remuneração". The Dono and the Admin set it (`shipping:fee`). The
 * fee is the store's own: a client sees only the final frete, which the
 * server computes. The form holds the draft and hands it to the store.
 */
import type { PostingFee } from '@encomendo/api'
import { BaseButton, BaseInput } from '@encomendo/ui'
import { reactive, useId } from 'vue'

import { type PostingFeeDraft, postingFeeDraft } from './postingFeeForm'

const props = defineProps<{
  fee: PostingFee
  saving: boolean
  notice: string | null
  /** error is the message above the fields; `fieldErrors` the ones next to them, keyed `postingPercent` and `postingFixed`. */
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
  /** conflict offers "Recarregar" beside the message. */
  conflict: boolean
}>()

const emit = defineEmits<{
  save: [draft: PostingFeeDraft]
  reload: []
}>()

const draft = reactive<PostingFeeDraft>(postingFeeDraft(props.fee))
const hintId = useId()

const err = (field: string): string | null => props.fieldErrors[field] ?? null
</script>

<template>
  <form
    class="form"
    novalidate
    @submit.prevent="emit('save', draft)"
  >
    <fieldset :aria-describedby="hintId">
      <legend>Remuneração por postagem</legend>
      <p
        :id="hintId"
        class="muted"
      >
        Somada a cada opção do Melhor Envio que o cliente vê. O cliente vê só o frete final. A Tabela de frete não muda.
      </p>

      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>
      <div
        v-if="error"
        class="alert"
        role="alert"
      >
        <p>{{ error }}</p>
        <BaseButton
          v-if="conflict"
          @click="emit('reload')"
        >
          Recarregar
        </BaseButton>
      </div>

      <div class="grid">
        <BaseInput
          v-model="draft.percent"
          label="Porcentagem sobre o frete"
          hint="Em %, até duas casas decimais. Ex.: 10 ou 12,5."
          inputmode="decimal"
          :error="err('postingPercent')"
        />
        <BaseInput
          v-model="draft.fixed"
          label="Valor fixo por envio"
          hint="Em R$, até R$ 100,00. Ex.: 2,00."
          inputmode="decimal"
          :error="err('postingFixed')"
        />
      </div>

      <div class="buttons">
        <BaseButton
          type="submit"
          :disabled="saving"
        >
          Salvar remuneração
        </BaseButton>
      </div>
    </fieldset>
  </form>
</template>

<style scoped>
fieldset {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
  margin: 0;
  padding: 19px 21px;
  /* A ring and no border, so the legend sits inside the sheet as its title (a border would cut through it). */
  border: 0;
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  box-shadow: 0 0 0 1px var(--enc-hairline);
}
/* The legend reads as the title of the sheet, like "Endereço de envio" and "Tabela de frete" beside it. */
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
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.alert {
  display: flex;
  align-items: center;
  gap: var(--enc-space-3);
  font-weight: 600;
  color: var(--enc-status-alert-text);
}
.grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--enc-space-3);
}
.buttons {
  display: flex;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  fieldset {
    padding: 13px 14px;
  }
  .grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .alert {
    flex-wrap: wrap;
  }
  .buttons > .enc-button {
    flex: 1 1 auto;
  }
}
</style>
