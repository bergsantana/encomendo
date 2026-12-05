<script setup lang="ts">
/**
 * OriginForm is "Endereço de envio" in Configurações › Envio: the label's
 * sender, whose CEP is where the frete starts, and "Declarar o valor dos
 * produtos", saved by one "Salvar". Leaving the sender blank clears it; the
 * switch still saves. The CPF or CNPJ is the store's own: a client never sees
 * it. The form holds the draft and hands it to the store on "Salvar".
 */
import type { ShippingSettings } from '@encomendo/api'
import { BaseButton, BaseInput, BaseSelect, PageSection } from '@encomendo/ui'
import { reactive, useId } from 'vue'

import { draftFromSettings, isUF, type ShippingDraft, ufs } from './originForm'

const props = defineProps<{
  settings: ShippingSettings
  saving: boolean
  notice: string | null
  /** error is the message above the form; `fieldErrors` the ones next to the fields, keyed by the draft's field names. */
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
  /** conflict offers "Recarregar" beside the message. */
  conflict: boolean
}>()

const emit = defineEmits<{
  save: [draft: ShippingDraft]
  reload: []
}>()

const draft = reactive<ShippingDraft>(draftFromSettings(props.settings.origin, props.settings.declareValue))
const declareHintId = useId()
const stateOptions = [{ value: '', label: 'Escolha a UF' }, ...ufs.map((uf) => ({ value: uf, label: uf }))]

function chooseState(value: string): void {
  draft.origin.state = value === '' || isUF(value) ? value : draft.origin.state
}

const err = (field: string): string | null => props.fieldErrors[field] ?? null
</script>

<template>
  <form
    class="form"
    novalidate
    @submit.prevent="emit('save', draft)"
  >
    <PageSection
      surface
      :level="3"
      title="Endereço de envio"
    >
      <p class="muted">
        Sai na etiqueta como remetente. O CEP é o ponto de partida do frete.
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
        <div class="wide">
          <BaseInput
            v-model="draft.origin.name"
            label="Nome de quem envia"
            autocomplete="name"
            :error="err('name')"
          />
        </div>
        <BaseInput
          v-model="draft.origin.document"
          label="CPF ou CNPJ"
          hint="Só o Dono vê. O cliente nunca vê."
          inputmode="numeric"
          :error="err('document')"
        />
        <BaseInput
          v-model="draft.origin.phone"
          label="Telefone"
          inputmode="tel"
          autocomplete="tel"
          :error="err('phone')"
        />
        <div class="wide">
          <BaseInput
            v-model="draft.origin.email"
            label="E-mail"
            type="email"
            autocomplete="email"
            :error="err('email')"
          />
        </div>
        <BaseInput
          v-model="draft.origin.postalCode"
          label="CEP"
          inputmode="numeric"
          autocomplete="postal-code"
          :error="err('postalCode')"
        />
        <div class="wide">
          <BaseInput
            v-model="draft.origin.street"
            label="Rua"
            autocomplete="address-line1"
            :error="err('street')"
          />
        </div>
        <BaseInput
          v-model="draft.origin.number"
          label="Número"
          :error="err('number')"
        />
        <BaseInput
          v-model="draft.origin.complement"
          label="Complemento"
          :error="err('complement')"
        />
        <BaseInput
          v-model="draft.origin.district"
          label="Bairro"
          :error="err('district')"
        />
        <BaseInput
          v-model="draft.origin.city"
          label="Cidade"
          autocomplete="address-level2"
          :error="err('city')"
        />
        <BaseSelect
          :model-value="draft.origin.state"
          label="UF"
          :options="stateOptions"
          :error="err('state')"
          @update:model-value="chooseState"
        />
      </div>

      <div class="declare">
        <label class="enc-check">
          <input
            v-model="draft.declareValue"
            type="checkbox"
            :aria-describedby="declareHintId"
          >
          Declarar o valor dos produtos
        </label>
        <p
          :id="declareHintId"
          class="muted"
        >
          Ligado: cada produto vai com o valor que o cliente pagou, e a transportadora cobre esse valor se o pacote se perder. O frete fica um pouco mais caro.
        </p>
      </div>

      <div class="buttons">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="saving"
        >
          Salvar
        </BaseButton>
      </div>
    </PageSection>
  </form>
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
.wide {
  grid-column: 1 / -1;
}
.declare {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
.buttons {
  display: flex;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .alert {
    flex-wrap: wrap;
  }
  /* The phone's "Salvar" stays in reach above the bottom bar while the form scrolls. */
  .buttons {
    position: sticky;
    bottom: var(--bottom-nav-height, 0px);
    z-index: 1;
    margin: 0 -14px;
    padding: var(--enc-space-3) 14px;
    border-top: 1px solid var(--enc-hairline);
    background: var(--enc-surface);
  }
  .buttons > .enc-button {
    flex: 1 1 auto;
  }
}
</style>
