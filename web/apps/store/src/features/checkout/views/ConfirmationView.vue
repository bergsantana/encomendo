<script setup lang="ts">
/**
 * ConfirmationView is "Pedido feito" at `/pedido-feito`: the number, the link
 * to follow the order, the sinal with the store's PIX key (or, once the store's
 * Asaas account is approved, Pix and card, ADR 0039), the frete the client
 * chose with the carrier's days (or "Frete a combinar com a loja", ADR 0038)
 * and "Pronto até".
 *
 * An order placed under "Pagar ao fazer o pedido" (ADR 0046) has no PIX key
 * and no "feito!": it is "falta pagar", with the deadline, what is asked and
 * the payment step already open. Once the payment is seen it reads "Pedido
 * confirmado." with its date and steps.
 *
 * What it shows comes from the confirmation the cart kept in sessionStorage,
 * so a reload still shows the link. A retried order has no link in its answer
 * (the server shows it once): then the page says to ask the store for it, and
 * still shows the sinal and the PIX key.
 */
import { checkoutLabel, daysLine, formatDeadline, formatMoney, formatWeekdayDate, PaymentBlock, safeUrl, safeWhatsappUrl, TrackingSteps } from '@encomendo/storefront'
import { BaseButton } from '@encomendo/ui'
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'

import { copyText } from '../../../clipboard'
import { useStoreSlug } from '../../../siteContext'
import { useCartStore } from '../../../stores/cart'
import { type ClaimOutcome, useClientStore } from '../../../stores/client'
import { usePageStore } from '../../../stores/page'
import PaymentPanel from '../../payment/PaymentPanel.vue'
import { usePaymentStore } from '../../payment/store'
import { tokenOfTrackingUrl, writeClaimIntent } from '../../tracking/claimIntent'
import { useTrackingStore } from '../../tracking/store'

const cart = useCartStore()
const page = usePageStore()
const router = useRouter()
const client = useClientStore()
const slug = useStoreSlug()

const payment = usePaymentStore()
const tracking = useTrackingStore()
const confirmation = computed(() => cart.confirmation)
const placed = computed(() => confirmation.value?.placed)
/** link is the order's `/p/{token}` link, only in the first answer. */
const link = computed(() => placed.value?.trackingUrl)
const replayed = computed(() => placed.value !== undefined && link.value === undefined)
const linkHref = computed(() => safeUrl(link.value))
const talkUrl = computed(() => safeWhatsappUrl(placed.value?.whatsappUrl ?? page.page?.whatsappUrl))
// Without a PIX key the payment block already says "Falar com a loja"; a second link would only repeat it.
const paymentTalks = computed(
  () => placed.value !== undefined && checkout.value === undefined && placed.value.pix === undefined && placed.value.deposit.cents > 0 && safeWhatsappUrl(placed.value.whatsappUrl) !== undefined,
)
/** token pays the order online. A replayed answer has no link and so no token: the page keeps the manual flow. */
const token = computed(() => tokenOfTrackingUrl(link.value))
const paid = computed(() => payment.received !== null)
/** checkout is the payment the order waits for, when it was placed under "Pagar ao fazer o pedido" (ADR 0046). */
const checkout = computed(() => placed.value?.checkout)
const awaitingCheckout = computed(() => checkout.value !== undefined && !paid.value)
/** orderSteps are the order's steps, read once its payment was seen: the order entered the flow then. */
const orderSteps = computed(() => tracking.tracking?.order)
/** readyDate is the date the order's payment confirmed, once the order is read again; until then the one of the placing. */
const readyDate = computed(() => (paid.value && checkout.value !== undefined ? orderSteps.value?.deliveryDate : undefined) ?? placed.value?.readyBy ?? '')
const showEmail = computed(() => placed.value?.confirmationEmail === true && (confirmation.value?.email ?? '') !== '')

const linkCopied = ref(false)
const keyCopied = ref(false)
const copyFailed = ref(false)

/** claim is how adding the order to the account ended, after Entrar sent the client back here to do it. */
const claim = ref<ClaimOutcome | null>(null)

/** claimAfterSignIn adds this order to the account at once, with the token the confirmation already holds, when Entrar sent the client back with a claim intent for this page. */
async function claimAfterSignIn(): Promise<void> {
  const token = tokenOfTrackingUrl(link.value)
  if (token !== null) claim.value = await client.claimAfterSignIn(token, slug, '/pedido-feito')
}

/** askToSignIn records that the client is signing in to add this order. The Entrar URL carries nothing of it. */
function askToSignIn(): void {
  if (tokenOfTrackingUrl(link.value) !== null) writeClaimIntent(slug, '/pedido-feito')
}

onMounted(() => {
  // Nothing was ordered in this tab: there is no confirmation to show.
  if (cart.confirmation === null) {
    void router.replace('/')
    return
  }
  void claimAfterSignIn()
})

// Read in setup, not on mount, so the first paint never shows the sinal block of the wrong flow.
payment.reset()
tracking.reset()
if (placed.value !== undefined) void payment.load(token.value, { hasKey: placed.value.pix !== undefined })

// The payment was seen: the order is in the flow, so the page shows its steps.
watch(paid, (now) => {
  if (now && token.value !== null) void tracking.loadByToken(token.value)
})

async function copy(text: string, what: 'link' | 'key'): Promise<void> {
  const worked = await copyText(text)
  if (what === 'link') linkCopied.value = worked
  else keyCopied.value = worked
  copyFailed.value = !worked
}
</script>

<template>
  <div v-if="placed">
    <h2
      v-if="checkout && !paid"
      class="done__title"
    >
      Pedido <span class="enc-code">{{ placed.number }}</span>: falta pagar
    </h2>
    <h2
      v-else
      class="done__title"
    >
      Pedido <span class="enc-code">{{ placed.number }}</span> feito!
    </h2>

    <section
      v-if="link"
      class="done__block"
    >
      <p>Guarde o link do seu pedido para acompanhar.</p>
      <p class="done__link">
        <a
          v-if="linkHref"
          :href="linkHref"
        >{{ link }}</a>
        <template v-else>
          {{ link }}
        </template>
      </p>
      <BaseButton @click="copy(link, 'link')">
        Copiar link
      </BaseButton>
      <p
        v-if="linkCopied"
        role="status"
      >
        Link copiado.
      </p>
    </section>
    <section
      v-else-if="replayed"
      class="done__block"
    >
      <p>Seu pedido {{ placed.number }} já foi feito. Peça o link do pedido à loja pelo WhatsApp.</p>
      <a
        v-if="talkUrl && !paymentTalks"
        :href="talkUrl"
        target="_blank"
        rel="noopener noreferrer"
      >Falar com a loja</a>
    </section>
    <p
      v-if="copyFailed"
      role="alert"
    >
      Não foi possível copiar. Selecione o texto e copie.
    </p>

    <p
      v-if="placed.shipping && placed.freight"
      class="done__freight"
    >
      Frete <span class="enc-number">{{ formatMoney(placed.freight) }}</span> ({{ placed.shipping.name }}), {{ daysLine(placed.shipping.days).toLowerCase() }}
    </p>
    <p
      v-else-if="confirmation?.handover === 'delivery'"
      class="done__freight"
    >
      Frete a combinar com a loja
    </p>

    <section
      v-if="awaitingCheckout && checkout"
      class="done__block"
    >
      <p>Pague até {{ formatDeadline(checkout.expiresAt) }} para confirmar o pedido.</p>
      <p class="done__due">
        {{ checkoutLabel(checkout.kind) }}: <strong class="enc-number">{{ formatMoney(checkout.amount) }}</strong>
      </p>
    </section>
    <PaymentPanel
      :token="token"
      :payer-name="confirmation?.name"
      :order-document="confirmation?.orderDocument"
      :checkout="awaitingCheckout ? checkout : undefined"
    />
    <section
      v-if="awaitingCheckout && payment.manual && token !== null"
      class="done__block"
    >
      <p role="alert">
        Não foi possível abrir o pagamento agora. Tente de novo em instantes.
      </p>
      <BaseButton @click="payment.load(token)">
        Tentar de novo
      </BaseButton>
    </section>
    <PaymentBlock
      v-else-if="payment.manual && !placed.noDepositDue && !checkout"
      :deposit="placed.deposit"
      :pix="placed.pix"
      :whatsapp-url="placed.whatsappUrl"
      :copied="keyCopied"
      @copy-key="copy($event, 'key')"
    />
    <h2
      v-else-if="payment.manual && !checkout"
      class="done__confirmed"
    >
      Pedido confirmado!
    </h2>
    <p
      v-if="checkout && paid"
      class="done__confirmed"
    >
      Pedido confirmado.
    </p>

    <p class="done__ready">
      <template v-if="checkout && !paid">
        Pronto até {{ formatWeekdayDate(placed.readyBy) }}, se for pago hoje.
      </template>
      <template v-else-if="placed.noDepositDue || paid">
        Pronto até {{ formatWeekdayDate(readyDate) }}.
      </template>
      <template v-else>
        Pronto até {{ formatWeekdayDate(placed.readyBy) }}, se o sinal for pago hoje.
      </template>
    </p>
    <TrackingSteps
      v-if="paid && orderSteps"
      :steps="orderSteps.steps"
      :cancelled="orderSteps.cancelled"
    />
    <p v-if="showEmail">
      Enviamos a confirmação para {{ confirmation?.email }}.
    </p>

    <section
      v-if="claim"
      class="done__block"
    >
      <p :role="claim.ok ? 'status' : 'alert'">
        {{ claim.message }}
      </p>
    </section>
    <section
      v-else-if="confirmation?.signedIn"
      class="done__block"
    >
      <p>Este pedido está em Minhas encomendas.</p>
    </section>
    <section
      v-else
      class="done__block"
    >
      <p>Quer ver todos os seus pedidos num lugar só?</p>
      <RouterLink
        class="done__enter"
        :to="{ name: 'entrar' }"
        @click="askToSignIn"
      >
        Entrar
      </RouterLink>
    </section>
  </div>
</template>

<style scoped>
.done__title {
  margin: 12px 0;
  font-size: 1.5rem;
}
.done__confirmed {
  margin: 0 0 12px;
  font-size: 18px;
}
.done__freight {
  margin: 0 0 12px;
  font-weight: 600;
}
.done__block {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  margin: 0 0 16px;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.done__block p {
  margin: 0;
}
.done__link {
  overflow-wrap: anywhere;
}
.done__enter {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
</style>
