<script setup lang="ts">
/**
 * CustomerPicker is "Cliente" on the order form: "Buscar cliente" (a name or
 * a WhatsApp number) with the matches to choose from, or "Novo cliente" with
 * "Nome", "WhatsApp" and "CPF ou CNPJ" (made with the order, so "Criar
 * cliente" only takes the three fields for it). Once chosen it shows the
 * customer, their document (whole or masked as the API gave it) and "Trocar
 * cliente"; a customer who has no document yet gets the field, with its hint
 * (ADR 0042). On a change the customer is fixed and only shown.
 */
import type { CustomerSummary } from '@encomendo/api'
import { BaseButton, BaseInput, type DocumentDraft, DocumentField, emptyDocument } from '@encomendo/ui'
import { onBeforeUnmount, reactive, ref, useId, watch } from 'vue'

import { formatWhatsapp } from '../../../phone'

/** ownDocument is the CPF or CNPJ typed for a found customer who has none. */
const ownDocument = defineModel<DocumentDraft>('document', { required: true })

const props = defineProps<{
  /** prefill opens "Novo cliente" with this Nome and WhatsApp, for the order made from an Interessado; the CPF or CNPJ is still typed here (ADR 0042). */
  prefill?: { name: string; phone: string } | null
  /** chosen is the customer on the order (found, or typed under "Novo cliente"), or null. */
  chosen: { name: string; phone: string } | null
  /** chosenDocument is the chosen customer's document as a line ("CPF 123.456.789-09", or masked), or null when there is none to show. */
  chosenDocument: string | null
  /** asksDocument is true for a found customer who has none: the field shows under them, with its hint. */
  asksDocument: boolean
  /** documentError is the message next to the CPF or CNPJ, from the checks or the API. */
  documentError: string | null
  /** locked is true on "Alterar pedido": the order keeps its customer. */
  locked: boolean
  results: readonly CustomerSummary[]
  searching: boolean
  /** error is the message above the picker; `fieldErrors` the ones next to Nome and WhatsApp. */
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
  /** orderError is "Informe o cliente do pedido." */
  orderError: string | null
}>()

const emit = defineEmits<{
  search: [text: string]
  choose: [customerId: string]
  clear: []
  create: [name: string, phone: string, document: DocumentDraft]
}>()

const searchId = useId()
const typed = ref('')
const adding = ref(false)
const fresh = reactive<{ name: string; phone: string; document: DocumentDraft }>({ name: '', phone: '', document: emptyDocument() })
let timer: ReturnType<typeof setTimeout> | undefined

watch(
  () => props.prefill,
  (known) => {
    if (known === null || known === undefined) return
    fresh.name = known.name
    fresh.phone = known.phone
    adding.value = true
  },
  { immediate: true },
)

function onSearch(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  typed.value = event.target.value
  clearTimeout(timer)
  timer = setTimeout(() => emit('search', typed.value), 300)
}

/** startOver takes the customer off and leaves the form as new: the search box, with no Nome or WhatsApp left over. */
function startOver(): void {
  adding.value = false
  fresh.name = ''
  fresh.phone = ''
  fresh.document = emptyDocument()
  typed.value = ''
  emit('clear')
}

function create(): void {
  emit('create', fresh.name, fresh.phone, fresh.document)
}

function searchNow(): void {
  clearTimeout(timer)
  emit('search', typed.value)
}

onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <section
    class="picker"
    aria-labelledby="customer-heading"
  >
    <h2 id="customer-heading">
      Cliente
    </h2>

    <template v-if="chosen !== null">
      <div class="chosen">
        <p>
          <strong>{{ chosen.name }}</strong>
          <span class="muted">{{ formatWhatsapp(chosen.phone) }}</span>
        </p>
        <BaseButton
          v-if="!locked"
          @click="startOver"
        >
          Trocar cliente
        </BaseButton>
      </div>
      <p
        v-if="chosenDocument !== null"
        class="muted-line"
      >
        {{ chosenDocument }}
      </p>
      <DocumentField
        v-if="asksDocument"
        v-model="ownDocument"
        hint="Este cliente ainda não tem CPF ou CNPJ."
        :error="documentError"
      />
      <p
        v-else-if="documentError"
        role="alert"
        class="error"
      >
        {{ documentError }}
      </p>
    </template>

    <template v-else>
      <p
        v-if="error"
        role="alert"
      >
        {{ error }}
      </p>
      <p
        v-if="orderError"
        :id="`${searchId}-error`"
        role="alert"
        class="error"
      >
        {{ orderError }}
      </p>

      <!-- Plain blocks, not forms: this picker sits inside the order's own form, and a submit here would save the order. -->
      <div
        v-if="!adding"
        class="search"
        role="search"
      >
        <label :for="searchId">Buscar cliente</label>
        <input
          :id="searchId"
          type="search"
          autocomplete="off"
          :value="typed"
          :aria-invalid="orderError ? 'true' : undefined"
          :aria-describedby="orderError ? `${searchId}-error` : undefined"
          @input="onSearch"
          @keydown.enter.prevent="searchNow"
        >
      </div>
      <ul
        v-if="!adding && results.length > 0"
        class="results"
      >
        <li
          v-for="found in results"
          :key="found.id"
        >
          <button
            type="button"
            @click="emit('choose', found.id)"
          >
            <strong>{{ found.name }}</strong>
            <span class="muted">{{ formatWhatsapp(found.phone) }}</span>
          </button>
        </li>
      </ul>
      <p
        v-else-if="!adding && typed.trim() !== '' && !searching"
        class="muted"
      >
        Nenhum cliente encontrado.
      </p>

      <div
        v-if="adding"
        class="fresh"
      >
        <BaseInput
          v-model="fresh.name"
          label="Nome"
          :error="fieldErrors.name ?? null"
          @keydown.enter.prevent="create"
        />
        <BaseInput
          v-model="fresh.phone"
          label="WhatsApp"
          hint="Com DDD, como (92) 99123-4567."
          inputmode="tel"
          :error="fieldErrors.phone ?? null"
          @keydown.enter.prevent="create"
        />
        <DocumentField
          v-model="fresh.document"
          :error="fieldErrors.document ?? null"
        />
        <div class="buttons">
          <BaseButton @click="create">
            Criar cliente
          </BaseButton>
          <BaseButton @click="adding = false">
            Cancelar
          </BaseButton>
        </div>
      </div>
      <div v-else>
        <BaseButton @click="adding = true">
          Novo cliente
        </BaseButton>
      </div>
    </template>
  </section>
</template>

<style scoped>
.picker {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
h2,
p {
  margin: 0;
}
h2 {
  font-size: 15px;
}
.chosen {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 16px;
}
.muted-line {
  color: var(--enc-ink-secondary);
}
.muted {
  margin-left: 8px;
  color: var(--enc-ink-secondary);
}
.error,
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.search {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-width: 360px;
}
.search label {
  font-weight: 600;
}
.search input {
  height: var(--enc-control-height, 32px);
  padding: 0 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
.results {
  display: flex;
  flex-direction: column;
  max-width: 360px;
  margin: 0;
  padding: 0;
  list-style: none;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
.results button {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  width: 100%;
  min-height: var(--enc-control-height);
  padding: 4px 10px;
  border: 0;
  border-bottom: 1px solid var(--enc-hairline);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.fresh {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-width: 360px;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

/* Phone: the search and the results take the whole row. */
@media (max-width: 640px) {
  .search,
  .results,
  .fresh {
    max-width: none;
  }
}
</style>
