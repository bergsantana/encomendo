<script setup lang="ts">
/**
 * PaymentPanel is the online payment block of "Pedido feito", "Acompanhar
 * pedido" and, once the client area can reach it (step 10.10), "Minhas
 * encomendas": what is due, "Pagar com Pix" and "Pagar com cartão". It draws
 * only what the store's payment state holds (`usePaymentStore`): the amounts,
 * the installment lines, the Pix code and the dates are the server's. It is
 * drawn only while the state is online; otherwise the page shows the amounts
 * and "Falar com a loja". Asaas is the only way to pay (ADR 0048): there is
 * no PIX key and no "Pagar depois, direto com a loja". The token is the
 * order's tracking token, passed for each call and never kept here.
 *
 * With `checkout` (every store page order, ADR 0046 and ADR 0048) the panel is
 * the step that confirms the order: it opens on "Pagar com Pix" / "Pagar com
 * cartão", the Pix code never lasts past the order's deadline, and the
 * amount and the deadline are said by the page around it.
 */
import type { StoreCheckout, StoreInstallmentLine, StorePix } from '@encomendo/api'
import { formatInstantDate, formatMoney, safeUrl } from '@encomendo/storefront'
import { BaseButton } from '@encomendo/ui'
import { computed, nextTick, onBeforeUnmount, ref, useId, useTemplateRef, watch } from 'vue'

import { copyText } from '../../clipboard'
import { leave, openInNewTab } from '../../navigation'
import PayerForm from './PayerForm.vue'
import { digitsOf, type PayerErrors, payerErrors } from './payer'
import PixCode from './PixCode.vue'
import { usePaymentStore } from './store'
import { usePaymentPolling } from './usePaymentPolling'

const props = defineProps<{
  /** token is the order's tracking token; without one the panel draws nothing. */
  token: string | null
  /** payerName prefills "Nome de quem paga" with the order's contact name, when the page knows it. */
  payerName?: string
  /** orderDocument says the order keeps the CPF or CNPJ typed on Finalizar (`StoreTracking.orderDocument`): the payer may use it (ADR 0042). */
  orderDocument?: boolean
  /** checkout is the payment the order waits for; the panel then opens on the choice of Pix or card and keeps every code inside its deadline. */
  checkout?: Pick<StoreCheckout, 'expiresAt'>
  /** wholeOrder says what is paid is the whole order, so the receipt reads "Pagamento recebido!" and never "Sinal recebido!" (ADR 0048 choice D). */
  wholeOrder?: boolean
}>()

const emit = defineEmits<{
  /** paid says the page saw a payment recorded: the order view should read the order again. */
  paid: []
}>()

type Stage = 'choose' | 'offer' | 'pix-form' | 'card-form' | 'pix' | 'card-wait'

/** cardWaitMs is how long the page keeps asking about a card payment: Asaas has no expiry to read, and a client who left reads the tracking page later. */
const cardWaitMs = 10 * 60 * 1000

const store = usePaymentStore()

const stage = ref<Stage | null>(null)
const name = ref(props.payerName ?? '')
// Memory only, while the client pays: never in the store, a storage or a URL.
const cpf = ref('')
// "Usar o CPF/CNPJ informado no pedido" starts checked whenever the order has a document.
const useOrderDocument = ref(props.orderDocument === true)
const installments = ref(1)
const localErrors = ref<PayerErrors>({})
const copied = ref(false)
const copyFailed = ref(false)
const lapsed = ref(false)
const cardDeadline = ref<number | null>(null)
const form = useTemplateRef<{ focusFirst: (errors?: PayerErrors) => void }>('form')
const heading = useTemplateRef<HTMLElement>('heading')
const problem = useTemplateRef<HTMLElement>('problem')
const headingId = useId()
const fallbackLink = ref<string | null>(null)

watch(
  () => props.payerName,
  (next) => {
    if (name.value === '' && next !== undefined) name.value = next
  },
)

watch(
  () => props.orderDocument,
  (has) => {
    useOrderDocument.value = has === true
  },
)

// The server found no document on the order after all: the CPF field comes back to be typed.
watch(
  () => store.fieldErrors.cpf,
  (refused) => {
    if (refused !== undefined) useOrderDocument.value = false
  },
)

/** usingOrderDocument is true while the order's own document pays: the CPF field is hidden and none is sent. */
const usingOrderDocument = computed(() => props.orderDocument === true && useOrderDocument.value)

const due = computed(() => store.payment?.due ?? null)
const lines = computed<StoreInstallmentLine[]>(() => store.payment?.installments ?? [])
const seenStage = computed<Stage>(() => {
  if (stage.value !== null) return stage.value
  if (store.pix !== null) return 'pix'
  if (store.card !== null) return 'card-wait'
  return due.value?.kind === 'balance' && due.value.chargeId === undefined && props.checkout === undefined ? 'offer' : 'choose'
})
const wordForKind = computed(() => (due.value?.kind === 'deposit' ? 'sinal' : 'saldo'))
const errors = computed<PayerErrors>(() => ({ ...localErrors.value, ...store.fieldErrors }))
/**
 * pix is the code on screen. For an order awaiting its checkout payment it
 * never says it lasts past the order's deadline, whatever Asaas's own expiry
 * (ADR 0046); the server already clamps it, so this is the page's guard.
 */
const pix = computed<StorePix | null>(() => {
  const code = store.pix
  const limit = props.checkout?.expiresAt
  if (code === null || limit === undefined) return code
  const own = code.expiresAt === undefined ? Number.NaN : Date.parse(code.expiresAt)
  return Number.isNaN(own) || own > Date.parse(limit) ? { ...code, expiresAt: limit } : code
})
const pixExpired = computed(() => pix.value !== null && (pix.value.expired || lapsed.value))
const waitingOnPix = computed(() => seenStage.value === 'pix' && pix.value !== null && !pixExpired.value)
const waitingOnCard = computed(() => seenStage.value === 'card-wait' && store.card !== null)
const waiting = computed(() => props.token !== null && store.online && store.received === null && (waitingOnPix.value || waitingOnCard.value))

const deadline = computed(() => {
  if (waitingOnCard.value) return cardDeadline.value
  const expires = pix.value?.expiresAt
  const at = expires === undefined ? Number.NaN : Date.parse(expires)
  return Number.isNaN(at) ? null : at
})

usePaymentPolling({
  active: waiting,
  ask: () => (props.token === null ? Promise.resolve({ recorded: false }) : store.check(props.token)),
  deadline,
  onDeadline: () => {
    if (waitingOnPix.value) lapsed.value = true
  },
  onRecorded: () => {
    cpf.value = ''
    emit('paid')
    void focusHeading()
  },
})

watch(
  waitingOnCard,
  (now) => {
    if (now && cardDeadline.value === null) cardDeadline.value = Date.now() + cardWaitMs
  },
  { immediate: true },
)

watch(
  () => store.pix,
  () => {
    lapsed.value = false
  },
)

onBeforeUnmount(() => {
  cpf.value = ''
})

async function focusHeading(): Promise<void> {
  await nextTick()
  heading.value?.focus()
}

async function open(next: Stage): Promise<void> {
  stage.value = next
  localErrors.value = {}
  store.chooseAnotherWay()
  await nextTick()
  form.value?.focusFirst()
}

async function payWithPix(): Promise<void> {
  if (props.token === null) return
  localErrors.value = payerErrors(name.value, cpf.value, usingOrderDocument.value)
  if (Object.keys(localErrors.value).length > 0) {
    form.value?.focusFirst(localErrors.value)
    return
  }
  const shown = await store.payWithPix(props.token, { name: name.value, cpf: digitsOf(cpf.value), useOrderDocument: usingOrderDocument.value })
  if (shown) {
    stage.value = 'pix'
    await focusHeading()
    return
  }
  await focusRefusal()
}

/**
 * focusRefusal puts the focus where a refused payment is explained: on the
 * first field to fix, or on the sentence when no field is at fault, so the
 * tap never seems to do nothing.
 */
async function focusRefusal(): Promise<void> {
  if (Object.keys(store.fieldErrors).length === 0 && store.error !== null) {
    await nextTick()
    problem.value?.focus()
    return
  }
  form.value?.focusFirst(store.fieldErrors)
}

async function regenerate(): Promise<void> {
  if (props.token === null) return
  if (payerErrors(name.value, cpf.value, usingOrderDocument.value).cpf !== undefined) {
    // The CPF was never kept past the call: ask for it again.
    await open('pix-form')
    return
  }
  await payWithPix()
}

async function payWithCard(): Promise<void> {
  if (props.token === null) return
  localErrors.value = payerErrors(name.value, cpf.value, usingOrderDocument.value)
  if (Object.keys(localErrors.value).length > 0) {
    form.value?.focusFirst(localErrors.value)
    return
  }
  const made = await store.payWithCard(props.token, { name: name.value, cpf: digitsOf(cpf.value), useOrderDocument: usingOrderDocument.value }, installments.value)
  if (made === null) {
    await focusRefusal()
    return
  }
  const url = safeUrl(made.invoiceUrl)
  if (url === undefined || url.startsWith('/')) return
  fallbackLink.value = url
  stage.value = 'card-wait'
  cardDeadline.value = Date.now() + cardWaitMs
  if (made.returnDropped) {
    // Asaas would not return the client: Asaas opens beside this page, which keeps asking.
    openInNewTab(url)
    await focusHeading()
    return
  }
  leave(url)
}

async function copy(payload: string): Promise<void> {
  const worked = await copyText(payload)
  copied.value = worked
  copyFailed.value = !worked
}

/**
 * lineWords is one line of "Em quantas vezes?" as the server priced it: only
 * the words around its amounts are the page's. "sem juros" is said only when
 * the offer says the client pays nothing on top (`clientPaysInterest` false
 * and no surcharge); the page never assumes it (ADR 0048 section 5).
 */
function lineWords(line: StoreInstallmentLine): string {
  if (line.count === 1) return `1x de ${formatMoney(line.total)}`
  const noInterest = store.payment?.clientPaysInterest === false && line.cardSurcharge.cents === 0
  if (noInterest) return `${line.count}x de ${formatMoney(line.installment)} sem juros`
  return `${line.count}x de ${formatMoney(line.installment)} (total ${formatMoney(line.total)})`
}

const cardLink = computed(() => fallbackLink.value ?? safeUrl(store.card?.invoiceUrl))
const receivedWords = computed(() => (store.received === 'deposit' && props.wholeOrder !== true ? 'Sinal recebido!' : 'Pagamento recebido!'))
</script>

<template>
  <section
    v-if="token !== null && store.online"
    class="pay"
    :aria-labelledby="headingId"
  >
    <!-- A live region that exists before the payment arrives, so a screen reader announces the change. -->
    <p
      class="enc-visually-hidden"
      role="status"
    >
      {{ store.received === null ? '' : receivedWords }}
    </p>
    <h2
      v-if="store.received !== null"
      :id="headingId"
      ref="heading"
      class="pay__title"
      tabindex="-1"
    >
      {{ receivedWords }}
    </h2>

    <template v-else-if="due">
      <h2
        :id="headingId"
        ref="heading"
        class="pay__title"
        tabindex="-1"
      >
        <template v-if="checkout">
          Forma de pagamento
        </template>
        <template v-else-if="due.chargeId">
          A loja pediu o pagamento do {{ wordForKind }}: {{ formatMoney(due.amount) }}
        </template>
        <template v-else-if="due.kind === 'deposit'">
          Pague o sinal para confirmar
        </template>
        <template v-else>
          Pedido confirmado!
        </template>
      </h2>
      <p
        v-if="due.chargeId && due.expiresAt && !checkout"
        class="pay__until"
      >
        Vale até {{ formatInstantDate(due.expiresAt) }}.
      </p>
      <p
        v-if="!due.chargeId && seenStage !== 'offer' && !checkout"
        class="pay__amount enc-number"
      >
        {{ formatMoney(due.amount) }}
      </p>

      <div
        v-if="seenStage === 'offer'"
        class="pay__stack"
      >
        <p class="pay__amount enc-number">
          {{ formatMoney(due.amount) }}
        </p>
        <div class="pay__actions">
          <BaseButton @click="stage = 'choose'">
            Pagar o pedido agora
          </BaseButton>
        </div>
      </div>

      <div
        v-else-if="seenStage === 'choose'"
        class="pay__actions"
      >
        <BaseButton
          variant="primary"
          @click="open('pix-form')"
        >
          Pagar com Pix
        </BaseButton>
        <BaseButton
          v-if="lines.length > 0"
          @click="open('card-form')"
        >
          Pagar com cartão
        </BaseButton>
      </div>

      <PayerForm
        v-else-if="seenStage === 'pix-form'"
        ref="form"
        v-model:name="name"
        v-model:cpf="cpf"
        v-model:use-order-document="useOrderDocument"
        :offer-order-document="orderDocument === true"
        :errors="errors"
        :busy="store.busy !== null"
        submit-label="Pagar com Pix"
        @submit="payWithPix"
        @back="open('choose')"
      />

      <PayerForm
        v-else-if="seenStage === 'card-form'"
        ref="form"
        v-model:name="name"
        v-model:cpf="cpf"
        v-model:use-order-document="useOrderDocument"
        :offer-order-document="orderDocument === true"
        :errors="errors"
        :busy="store.busy !== null"
        submit-label="Continuar para o pagamento"
        hint="Você vai para a página segura do Asaas para digitar o cartão."
        @submit="payWithCard"
        @back="open('choose')"
      >
        <fieldset class="pay__lines">
          <legend>Em quantas vezes?</legend>
          <label
            v-for="line in lines"
            :key="line.count"
            class="enc-check"
          >
            <input
              v-model.number="installments"
              type="radio"
              name="installments"
              :value="line.count"
            >
            {{ lineWords(line) }}
          </label>
        </fieldset>
      </PayerForm>

      <PixCode
        v-else-if="seenStage === 'pix' && pix"
        :pix="pix"
        :expired="pixExpired"
        :copied="copied"
        :copy-failed="copyFailed"
        :busy="store.busy !== null"
        @copy="copy"
        @regenerate="regenerate"
      />

      <div
        v-else-if="seenStage === 'card-wait'"
        class="pay__stack"
      >
        <p role="status">
          {{ checkout ? 'Pagamento em análise. O pedido espera a resposta do cartão.' : 'Pagamento em análise. Avisamos aqui assim que for aprovado.' }}
        </p>
        <div class="pay__actions">
          <a
            v-if="cardLink"
            class="pay__link"
            :href="cardLink"
            target="_blank"
            rel="noopener noreferrer"
          >Abrir a página de pagamento</a>
          <BaseButton
            variant="quiet"
            @click="open('choose')"
          >
            Escolher outra forma de pagar
          </BaseButton>
        </div>
      </div>

      <p
        v-if="store.error"
        ref="problem"
        class="pay__error"
        role="alert"
        tabindex="-1"
      >
        {{ store.error }}
      </p>
    </template>
  </section>
</template>

<style scoped>
.pay {
  display: grid;
  gap: 12px;
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.pay > * {
  margin: 0;
}
.pay__title {
  font-size: 18px;
}
.pay__amount {
  font-size: 24px;
}
.pay__until {
  color: var(--enc-ink-secondary);
}
.pay__stack {
  display: grid;
  gap: 12px;
  justify-items: start;
}
.pay__stack > * {
  margin: 0;
}
.pay__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.pay__lines {
  display: grid;
  gap: 4px;
  margin: 0;
  padding: 0;
  border: 0;
}
.pay__lines legend {
  padding: 0;
  margin-bottom: 4px;
  font-weight: 600;
}
.pay__error {
  color: var(--enc-ink);
  font-weight: 600;
}
.pay__link {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height, 48px);
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
@media (max-width: 640px) {
  .pay__actions > * {
    flex: 1 1 100%;
  }
}
</style>
