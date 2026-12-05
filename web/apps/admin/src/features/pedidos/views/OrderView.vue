<script setup lang="ts">
/**
 * OrderView is "Pedido P-0231" (admin v2): the header with the status beside
 * the title and its "Mais ações" menu; one band with "Entrega prevista" and
 * the next valid action ("Próximo status", and "Envio" for a delivery, where
 * "Informar código de rastreio" leads while a code is what moves the order
 * on); the delay banner; then "Linha do tempo", "Itens" with their manual
 * moves and "Pagamentos" in the main column, the "Cliente" panel beside them,
 * and "Histórico" (closed until opened). Every role that reads orders opens
 * it; each button needs its own right (`order:write`, `order:manage` for
 * "Alterar data", cancelling, "Desvincular da conta do cliente", the backup supplier and changing a paid or
 * discounted order, `order:override` for voiding and releasing, `purchase:write`
 * and `receiving:write` for the links into Compras and Receber itens). "Cobranças"
 * (online payment through Asaas) are in "Pagamentos" only while the server offers
 * them: `order:write` creates and cancels a Cobrança, `order:override` refunds one.
 * The buttons only hide what a role cannot do; the API refuses it again. Cost and margin
 * show only when the API sent them.
 *
 * A store page order placed under "Pagar ao fazer o pedido" waits for its
 * payment (`checkout.state` is `awaiting`, ADR 0046): the screen shows
 * "Aguardando pagamento do cliente" and offers only "Cancelar pedido", "Enviar
 * link" and, to the owner, "Liberar sem o pagamento". No move, change,
 * payment, Cobrança, item move or label is offered; the API refuses them with
 * `awaiting_checkout_payment` anyway.
 */
import type { Order, TrackingInput } from '@encomendo/api'
import { ActionMenu, BaseButton } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'

import TrackingCodeDialog from '../../../components/TrackingCodeDialog.vue'
import { usePermission } from '../../../composables/usePermission'
import { formatMoney, storeDay } from '../../../format'
import { isWhatsappUrl } from '../../../openLink'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import AdvanceButtons from '../components/AdvanceButtons.vue'
import CancelChargeDialog from '../components/CancelChargeDialog.vue'
import CheckoutBanner from '../components/CheckoutBanner.vue'
import CheckoutOutcome from '../components/CheckoutOutcome.vue'
import CustomerPanel from '../components/CustomerPanel.vue'
import ChargeDialog from '../components/ChargeDialog.vue'
import ChargesPanel from '../components/ChargesPanel.vue'
import DateDialog from '../components/DateDialog.vue'
import DeadlineTimeline from '../components/DeadlineTimeline.vue'
import DelayBanner from '../components/DelayBanner.vue'
import DeliveryInfo from '../components/DeliveryInfo.vue'
import HandoverDialog from '../components/HandoverDialog.vue'
import LabelDialog from '../components/LabelDialog.vue'
import ItemsTable from '../components/ItemsTable.vue'
import OrderHeader from '../components/OrderHeader.vue'
import OrderHistory from '../components/OrderHistory.vue'
import PaymentDialog from '../components/PaymentDialog.vue'
import PaymentsPanel from '../components/PaymentsPanel.vue'
import ReasonDialog from '../components/ReasonDialog.vue'
import RefundDialog from '../components/RefundDialog.vue'
import ReleaseDialog from '../components/ReleaseDialog.vue'
import ShipmentConfirmDialog from '../components/ShipmentConfirmDialog.vue'
import ShipmentsPanel from '../components/ShipmentsPanel.vue'
import StockDefectDialog from '../components/StockDefectDialog.vue'
import StopMeasurementDialog from '../components/StopMeasurementDialog.vue'
import StoreOrderBlock from '../components/StoreOrderBlock.vue'
import TrackingLinkButton from '../components/TrackingLinkButton.vue'
import UnlinkDialog from '../components/UnlinkDialog.vue'
import { offersDateFix } from '../delay'
import { waitsForTrackingCode } from '../tracking'
import type { PaymentKind } from '../../../paymentLabels'
import type { Handover } from '../labels'
import { useChargeStore } from '../chargeStore'
import { useOrderStore } from '../orderStore'
import { type LabelInput, useShipmentStore } from '../shipmentStore'

const store = useOrderStore()
const { order, purchases, production, jobs, loading, loadError, timeZone, busy, notice, whatsappUrl, unlinkedUrl, error, dialogError, guardMessage, conflict, shipmentErrors, history, hasMoreHistory, historyLoading, historyError } =
  storeToRefs(store)
const charges = useChargeStore()
const {
  available: chargesAvailable,
  charges: chargeList,
  online,
  minimum,
  approved,
  busy: chargeBusy,
  error: chargeError,
  dialogError: chargeDialogError,
  notice: chargeNotice,
  created: createdCharge,
} = storeToRefs(charges)
const shipping = useShipmentStore()
const {
  shipments,
  loading: shipmentsLoading,
  loadError: shipmentsError,
  busy: shipmentsBusy,
  notice: shipmentsNotice,
  error: shipmentsFailure,
  dialogError: shipmentsDialogError,
  fieldErrors: shipmentsFieldErrors,
  needsDocument,
  balanceShort,
  purchased,
  printUrl,
} = storeToRefs(shipping)
const canWrite = usePermission('order:write')
const canBuyLabel = usePermission('shipping:buy')
const canManage = usePermission('order:manage')
const canOverride = usePermission('order:override')
const canReadAds = usePermission('ads:read')
const { adsEnabled } = storeToRefs(useStoreFeaturesStore())
const canBuy = usePermission('purchase:write')
const canReceive = usePermission('receiving:write')
const route = useRoute()

const orderId = (): string => String(route.params.orderId ?? '')

onMounted(() => {
  void store.open(orderId())
  void charges.open(orderId())
})
// Leaving the screen changes the route's params before it unmounts: no order to read then.
watch(orderId, (id) => {
  if (id === '') return
  void store.open(id)
  void charges.open(id)
})
// The Envio block is for delivery orders: the shipments are read once the order says it is one, and again when it moves on.
watch(
  () => (order.value?.handover === 'delivery' ? order.value.id : null),
  (id) => id !== null && void shipping.open(id),
)
// An order that moved on (a payment, a release) may have a Cobrança paid meanwhile: read them again.
watch(
  () => order.value?.version,
  (version, before) => {
    if (before !== undefined && order.value !== null) {
      void charges.refresh(order.value.id)
      if (order.value.handover === 'delivery') void shipping.refresh(order.value.id)
    }
  },
)

// A conflict leaves the dialog's stale form behind: close it, so "Recarregar" above is the way out.
watch(conflict, (stale) => stale && close())

type Dialog = 'stop-measurement' | 'payment' | 'void' | 'release' | 'date' | 'cancel' | 'handover' | 'defect' | 'unlink' | 'charge' | 'cancel-charge' | 'refund' | 'label' | 'code' | 'cancel-label' | 'remove-code'
const dialog = ref<Dialog | null>(null)
const target = ref<string | null>(null)

/** refundTarget is the Cobrança and attempt "Devolver pelo Asaas" was opened for. */
const refundTarget = ref<{ chargeId: string; attemptId: string } | null>(null)

function show(which: Dialog, id: string | null = null): void {
  store.clearDialogError()
  charges.clearDialog()
  shipping.clearDialog()
  target.value = id
  dialog.value = which
}

function close(): void {
  store.clearDialogError()
  charges.clearDialog()
  if (dialog.value === 'label') shipping.forgetPurchase()
  shipping.clearDialog()
  dialog.value = null
  target.value = null
  refundTarget.value = null
}

function showRefund(chargeId: string, attemptId: string): void {
  show('refund')
  refundTarget.value = { chargeId, attemptId }
}

/** awaiting is true while a store page order waits for its payment at checkout: it is in no flow, and only cancelling, a new link and the owner's release apply. */
const awaiting = computed(() => order.value?.checkout?.state === 'awaiting')
/** releasedBy is the member who chose "Liberar sem o pagamento", from the history entry that says so. */
const releasedBy = computed(() => history.value.find((entry) => entry.kind === 'released' && entry.checkout === true)?.by?.name)

/** isOpen is true while the order can still change: neither handed over nor cancelled. */
function isOpen(current: Order): boolean {
  return current.status.phase !== 'handed_over' && current.status.phase !== 'cancelled'
}

const open = computed(() => order.value !== null && isOpen(order.value))
// The delay banner already offers the date change; "Entrega" then keeps quiet (one way in per concern).
const bannerFixesDate = computed(() => open.value && order.value !== null && offersDateFix(order.value, canManage.value))
const today = computed(() => storeDay(timeZone.value))

/**
 * canChange says whether "Alterar pedido" is offered: before assembling, and
 * only to `order:manage` once the order is paid or discounted (the API
 * decides in the end).
 */
const canChange = computed(() => {
  const current = order.value
  if (current === null || !isOpen(current) || current.editable === 'closed' || awaiting.value) return false
  if (canManage.value) return true
  return canWrite.value && current.editable === 'free' && current.discount.cents === 0
})

/** hasActions says whether "Mais ações" has anything to list: a role that may do none of its three actions gets no menu. */
const hasActions = computed(() => canChange.value || (open.value && (canManage.value || canWrite.value)))

const canRelease = computed(() => {
  const current = order.value
  if (current === null || !canOverride.value || current.depositPaid || current.released || awaiting.value) return false
  return current.status.phase === 'draft' || current.status.phase === 'awaiting_deposit'
})

/** canCharge offers "Cobrar pelo Asaas": the server has it on and the list says the account is approved, the order is open with something due, and the role writes orders. */
const canCharge = computed(() => chargesAvailable.value === true && approved.value === true && open.value && !awaiting.value && canWrite.value && (order.value?.balanceDue.cents ?? 0) > 0)
/** canOpenPayment offers "Ir para Pagamento", which only the Dono may use (`payment:account`). */
const canOpenPayment = usePermission('payment:account')
/**
 * balanceBelowMinimum is set for a store page order whose saldo is under the
 * online minimum: only Asaas can take its payment, and Asaas takes no less, so
 * "Cobrar pelo Asaas" is off (ADR 0048, choice D). The comparison is of the
 * API's cents; nothing is calculated.
 */
const balanceBelowMinimum = computed(() => {
  const current = order.value
  if (current === null || current.onlineOnly !== true || minimum.value === null) return null
  const due = current.balanceDue
  if (due.cents <= 0 || due.cents >= minimum.value.cents) return null
  return { balance: due, minimum: minimum.value, canDiscount: canManage.value }
})
/** showCharges is true when the server offers online payment and there is something to show or do. */
const showCharges = computed(() => chargesAvailable.value === true && (chargeList.value.length > 0 || canCharge.value))
const cancelledCharge = computed(() => chargeList.value.find((candidate) => candidate.id === target.value))

/** refund is what the refund dialog needs: the Cobrança and attempt, and from the attempt the most that can go back and whether only a total refund is allowed (both are the API's, the numbers the server checks). */
const refund = computed(() => {
  const current = order.value
  const found = refundTarget.value
  if (current === null || found === null) return null
  const charge = chargeList.value.find((candidate) => candidate.id === found.chargeId)
  const attempt = charge?.attempts.find((candidate) => candidate.id === found.attemptId)
  if (charge === undefined || attempt === undefined) return null
  return { charge, attempt, max: attempt.refundable, wholeOnly: attempt.refundWholeOnly }
})
/** hasOnlinePayments says whether a payment of the order was made through Asaas and still counts, which changes what cancelling says. */
const hasOnlinePayments = computed(() => order.value?.payments.some((payment) => !payment.voided && online.value.has(payment.id)) === true)

const shippingShown = computed(() => order.value?.handover === 'delivery' && !awaiting.value)
/** promoteTracking makes "Informar código de rastreio" the next step while a code is what moves the order on (ADR 0041, admin v2). */
const promoteTracking = computed(() => order.value !== null && shippingShown.value && canWrite.value && waitsForTrackingCode(order.value, shipments.value))
/**
 * trackingUndecided holds a carrier order in Pronto while its shipments are
 * read: the move stays secondary, after Envio, so the primary never jumps
 * under the pointer once the answer says a code is what moves it on.
 */
const trackingUndecided = computed(
  () => order.value?.status.phase === 'ready' && order.value.shipping?.source === 'melhor_envio' && shippingShown.value && shipments.value === null && shipmentsError.value === null,
)
const shippingFirst = computed(() => promoteTracking.value || trackingUndecided.value)
const advanceShown = computed(() => open.value && canWrite.value && !awaiting.value && (order.value?.moves.length ?? 0) > 0)
/** hasStoreDetails is true when the customer panel's disclosure has the store page, account or ad facts to show. */
const hasStoreDetails = computed(() => {
  const current = order.value
  return current !== null && (current.origin === 'store' || current.clientLinked || current.fromAd !== undefined || current.measurement !== undefined)
})
const shipmentTarget = computed(() => shipments.value?.shipments.find((shipment) => shipment.id === target.value))

/** buyLabel buys the label and, once it worked, leaves the dialog open on "Etiqueta comprada." with "Imprimir etiqueta". */
async function buyLabel(input: LabelInput): Promise<void> {
  if (order.value !== null) await shipping.buyLabel(order.value.id, input)
}

async function addCode(tracking: TrackingInput): Promise<void> {
  if (order.value !== null) await done(shipping.addCode(order.value, tracking))
}

async function removeCode(): Promise<void> {
  if (order.value !== null && shipmentTarget.value !== undefined) await done(shipping.removeCode(order.value.id, shipmentTarget.value.id))
}

async function cancelLabel(): Promise<void> {
  if (order.value !== null && shipmentTarget.value !== undefined) await done(shipping.cancel(order.value.id, shipmentTarget.value.id))
}

const voidedPayment = computed(() => order.value?.payments.find((payment) => payment.id === target.value))
const defectItem = computed(() => order.value?.items.find((item) => item.id === target.value))
const movingTo = computed(() => order.value?.moves.find((move) => move.key === target.value))

/**
 * advance asks how the order was handed over before the move that hands it
 * over; every other move goes at once. An order in Enviado is a carrier order
 * (ADR 0041): its delivery is confirmed at once, with no question.
 */
async function advance(move: Order['moves'][number]): Promise<void> {
  if (move.phase !== 'handed_over') await store.advance(move.key)
  else if (order.value?.status.phase === 'shipped') await store.advance(move.key, 'delivery')
  else show('handover', move.key)
}

async function handOver(handover: Handover, shipment: TrackingInput | undefined): Promise<void> {
  const key = target.value
  if (key !== null && (await store.advance(key, handover, shipment))) close()
}

async function done(finished: Promise<boolean>): Promise<void> {
  if (await finished) close()
}

async function createCharge(kind: PaymentKind): Promise<void> {
  if (order.value !== null) await charges.create(order.value.id, kind)
}

async function cancelCharge(): Promise<void> {
  const charge = cancelledCharge.value
  if (order.value !== null && charge !== undefined) await done(charges.cancel(order.value.id, charge.id, charge.amount))
}

/** refundCharge asks Asaas for the amount typed, or for the whole payment when the dialog sent none. */
async function refundCharge(cents: number | null): Promise<void> {
  const found = refund.value
  if (order.value !== null && found !== null) await done(charges.refund(order.value.id, found.charge.id, found.attempt.id, cents ?? undefined))
}

/** sendChargeLink asks the API for a new link and the message that asks the client to pay this Cobrança, opens WhatsApp with it, and closes the dialog; a refusal stays in the dialog. */
async function sendChargeLink(chargeId: string): Promise<void> {
  if (order.value === null) return
  const link = await charges.sendLink(order.value.id, chargeId)
  if (link === null) return
  await store.announceLink(order.value.id, link)
  close()
}

/** sendCreatedLink is "Enviar pelo WhatsApp" after "Cobrança criada.": it sends the Cobrança just made. */
async function sendCreatedLink(): Promise<void> {
  if (createdCharge.value !== null) await sendChargeLink(createdCharge.value.id)
}

/** unlinkedLink is the wa.me message of the new tracking link, only when it is one (the API makes it; this only guards the link). */
const unlinkedLink = computed(() => (unlinkedUrl.value !== null && isWhatsappUrl(unlinkedUrl.value) ? unlinkedUrl.value : null))

const money = (value: { cents: number; currency: string }) => formatMoney(value.cents, value.currency)
</script>

<template>
  <section class="order">
    <p
      v-if="loading"
      class="muted"
    >
      Carregando o pedido…
    </p>
    <template v-else-if="loadError">
      <p role="alert">
        {{ loadError }}
      </p>
      <div class="buttons">
        <BaseButton @click="store.open(orderId())">
          Tentar de novo
        </BaseButton>
        <RouterLink
          :to="{ name: 'orders' }"
          class="link-button"
        >
          Voltar para Pedidos
        </RouterLink>
      </div>
    </template>

    <template v-else-if="order">
      <OrderHeader
        :order="order"
        :time-zone="timeZone"
      >
        <template
          v-if="hasActions"
          #actions
        >
          <ActionMenu label="Mais ações">
            <RouterLink
              v-if="canChange"
              :to="{ name: 'change-order', params: { orderId: order.id } }"
            >
              Alterar pedido
            </RouterLink>
            <BaseButton
              v-if="open && canManage"
              variant="quiet"
              @click="show('cancel')"
            >
              Cancelar pedido
            </BaseButton>
            <TrackingLinkButton
              v-if="open && canWrite"
              :busy="busy"
              @send="store.sendTracking()"
            />
          </ActionMenu>
        </template>
      </OrderHeader>

      <CheckoutBanner
        v-if="order.checkout"
        :checkout="order.checkout"
        :time-zone="timeZone"
        :can-release="canOverride && awaiting"
        :busy="busy"
        @release="show('release')"
      />

      <div
        v-if="notice"
        class="notice"
      >
        <p role="status">
          {{ notice }}
        </p>
        <BaseButton
          v-if="whatsappUrl"
          @click="store.openWhatsappLink()"
        >
          Abrir o WhatsApp
        </BaseButton>
        <a
          v-if="unlinkedLink"
          class="link-button"
          :href="unlinkedLink"
          target="_blank"
          rel="noopener"
          @click.prevent="store.openUnlinkedLink()"
        >Enviar pelo WhatsApp</a>
      </div>
      <div
        v-if="error"
        class="alert"
        role="alert"
      >
        <p>{{ error }}</p>
        <BaseButton
          v-if="conflict"
          @click="store.reload()"
        >
          Recarregar
        </BaseButton>
      </div>

      <div
        class="summary"
        :class="{ 'summary--single': !advanceShown && !shippingShown }"
      >
        <DeliveryInfo
          class="summary__promise"
          :order="order"
          :can-change-date="open && canManage && !bannerFixesDate && !awaiting"
          @change-date="show('date')"
        />
        <!-- The next step first in reading order: the move, or the tracking code when a code is what moves the order on. -->
        <div
          v-if="advanceShown || shippingShown"
          class="summary__next"
        >
          <AdvanceButtons
            v-if="advanceShown && !shippingFirst"
            class="next__advance"
            :moves="order.moves"
            :current="order.status.key"
            :statuses="order.workflow.statuses"
            :guard-message="guardMessage"
            :busy="busy"
            @advance="advance"
          />
          <ShipmentsPanel
            v-if="shippingShown"
            class="next__shipping"
            :promote="promoteTracking"
            :order="order"
            :shipments="shipments"
            :loading="shipmentsLoading"
            :load-error="shipmentsError"
            :time-zone="timeZone"
            :can-write="canWrite"
            :can-buy="canBuyLabel"
            :can-change="canChange"
            :busy="shipmentsBusy"
            :notice="shipmentsNotice"
            :error="shipmentsFailure"
            :print-url="printUrl"
            @retry="shipping.open(order.id)"
            @buy="show('label')"
            @add-code="show('code')"
            @print="shipping.print(order.id, $event)"
            @cancel="show('cancel-label', $event)"
            @send="shipping.sendCode(order.id, $event)"
            @remove="show('remove-code', $event)"
          />
          <AdvanceButtons
            v-if="advanceShown && shippingFirst"
            class="next__advance"
            :moves="order.moves"
            :current="order.status.key"
            :statuses="order.workflow.statuses"
            :guard-message="guardMessage"
            secondary
            :busy="busy"
            @advance="advance"
          />
        </div>
      </div>
      <DelayBanner
        v-if="open && !awaiting"
        :order="order"
        :can-fix="canManage"
        :busy="busy"
        :purchases="purchases"
        @use-backup="store.switchSupplier($event)"
        @talk-to-supplier="store.openSupplierChat($event)"
        @change-date="show('date')"
      />

      <div class="grid">
        <div class="main">
          <DeadlineTimeline
            class="sheet"
            :order="order"
            :today="today"
          />
          <p
            v-if="order.sourcingPending"
            class="muted"
          >
            Fornecedor e custo são fixados no sinal.
          </p>
          <ItemsTable
            class="sheet"
            :items="order.items"
            :can-move="open && canWrite && !awaiting"
            :busy="busy"
            :purchases="purchases"
            :can-buy="canBuy && !awaiting"
            :can-receive="canReceive && !awaiting"
            :can-defect="open && canManage && !awaiting"
            :production="awaiting ? false : production"
            :jobs="jobs"
            @defect="show('defect', $event)"
            @move="(itemId, to, check) => store.moveItem(itemId, to, check)"
          />
          <PaymentsPanel
            class="sheet"
            :order="order"
            :time-zone="timeZone"
            :can-record="open && canWrite && !awaiting"
            :can-void="canOverride"
            :can-release="canRelease"
            :busy="busy"
            :online="online"
            :can-refund="canOverride"
            :account-approved="chargesAvailable === true ? approved : chargesAvailable === false ? false : null"
            :can-open-payment="canOpenPayment"
            @record="show('payment')"
            @void="show('void', $event)"
            @release="show('release')"
            @refund="showRefund"
          >
            <ChargesPanel
              v-if="showCharges"
              :charges="chargeList"
              :time-zone="timeZone"
              :can-charge="canCharge"
              :below-minimum="balanceBelowMinimum"
              :can-cancel="open && canWrite && !awaiting"
              :can-refund="canOverride"
              :busy="chargeBusy || busy"
              :notice="chargeNotice"
              :error="chargeError"
              @charge="show('charge')"
              @send-link="sendChargeLink"
              @cancel="show('cancel-charge', $event)"
              @refund="showRefund"
            />
          </PaymentsPanel>
          <CheckoutOutcome
            v-if="order.checkout"
            :checkout="order.checkout"
            :released-by="releasedBy"
          />
        </div>
        <CustomerPanel
          class="aside"
          :order="order"
          :has-details="hasStoreDetails"
          @chat="store.openChat()"
        >
          <StoreOrderBlock
            :order="order"
            :time-zone="timeZone"
            :can-unlink="canManage"
            :can-stop-measurement="canWrite"
            :ad-linked="adsEnabled && canReadAds"
            :busy="busy"
            @unlink="show('unlink')"
            @stop-measurement="show('stop-measurement')"
          />
        </CustomerPanel>
        <OrderHistory
          class="sheet"
          :entries="history"
          :items="order.items"
          :time-zone="timeZone"
          :loading="historyLoading"
          :error="historyError"
          :has-more="hasMoreHistory"
          :status-label="order.status.label"
          @more="store.loadMoreHistory()"
        />
      </div>

      <PaymentDialog
        v-if="dialog === 'payment'"
        :order="order"
        :error="dialogError"
        :busy="busy"
        @submit="(payment) => done(store.pay(payment))"
        @close="close"
      />
      <ReasonDialog
        v-if="dialog === 'void' && voidedPayment"
        :title="`Anular o pagamento de ${money(voidedPayment.amount)}?`"
        confirm="Anular pagamento"
        :error="dialogError"
        :busy="busy"
        @submit="(reason) => done(store.annul(voidedPayment?.id ?? '', reason))"
        @close="close"
      />
      <ChargeDialog
        v-if="dialog === 'charge'"
        :order="order"
        :minimum="minimum"
        :error="chargeDialogError"
        :busy="chargeBusy || busy"
        :created="createdCharge !== null"
        @submit="createCharge"
        @whatsapp="sendCreatedLink"
        @close="close"
      />
      <CancelChargeDialog
        v-if="dialog === 'cancel-charge' && cancelledCharge"
        :amount="money(cancelledCharge.amount)"
        :error="chargeDialogError"
        :busy="chargeBusy"
        @confirm="cancelCharge"
        @close="close"
      />
      <RefundDialog
        v-if="dialog === 'refund' && refund"
        :max="refund.max"
        :suggested="order.refundDue"
        :whole-only="refund.wholeOnly"
        :error="chargeDialogError"
        :busy="chargeBusy"
        @submit="refundCharge"
        @close="close"
      />
      <StockDefectDialog
        v-if="dialog === 'defect' && defectItem"
        :name="defectItem.name"
        :error="dialogError"
        :busy="busy"
        @submit="(note) => done(store.recordDefect(defectItem?.id ?? '', note))"
        @close="close"
      />
      <StopMeasurementDialog
        v-if="dialog === 'stop-measurement'"
        :error="dialogError"
        :busy="busy"
        @confirm="done(store.stopMeasurement())"
        @close="close"
      />
      <UnlinkDialog
        v-if="dialog === 'unlink'"
        :error="dialogError"
        :busy="busy"
        @confirm="done(store.unlink())"
        @close="close"
      />
      <ReleaseDialog
        v-if="dialog === 'release'"
        :checkout="awaiting"
        :error="dialogError"
        :busy="busy"
        @confirm="done(store.release())"
        @close="close"
      />
      <DateDialog
        v-if="dialog === 'date'"
        :current="order.deliveryDate"
        :error="dialogError"
        :busy="busy"
        @submit="(date, reason) => done(store.changeDate(date, reason))"
        @close="close"
      />
      <ReasonDialog
        v-if="dialog === 'cancel'"
        :title="`Cancelar o pedido ${order.number}?`"
        confirm="Cancelar pedido"
        :error="dialogError"
        :busy="busy"
        @submit="(reason) => done(store.cancel(reason))"
        @close="close"
      >
        <p
          v-if="hasOnlinePayments"
          class="muted"
        >
          Os pagamentos online não são devolvidos sozinhos. Depois de cancelar, use Devolver pelo Asaas em cada um.
        </p>
        <p
          v-else-if="order.paid.cents > 0"
          class="muted"
        >
          Os pagamentos registrados continuam no pedido. A devolução é feita fora do Encomendo.
        </p>
      </ReasonDialog>
      <LabelDialog
        v-if="dialog === 'label'"
        :order="order"
        :needs-document="needsDocument"
        :purchased="purchased"
        :busy="shipmentsBusy"
        :error="shipmentsDialogError"
        :field-errors="shipmentsFieldErrors"
        :balance-short="balanceShort"
        @buy="buyLabel"
        @print="shipping.print(order.id, $event)"
        @close="close"
      />
      <TrackingCodeDialog
        v-if="dialog === 'code'"
        title="Informar código de rastreio"
        :busy="shipmentsBusy"
        :error="shipmentsDialogError"
        :field-errors="shipmentsFieldErrors"
        @submit="addCode"
        @close="close"
      />
      <ShipmentConfirmDialog
        v-if="dialog === 'cancel-label' && shipmentTarget"
        title="Cancelar a etiqueta?"
        confirm="Cancelar etiqueta"
        :busy="shipmentsBusy"
        :error="shipmentsDialogError"
        @confirm="cancelLabel"
        @close="close"
      >
        <p>Cancelar a etiqueta? O valor volta para o saldo da loja no Melhor Envio.</p>
      </ShipmentConfirmDialog>
      <ShipmentConfirmDialog
        v-if="dialog === 'remove-code' && shipmentTarget"
        title="Remover código"
        confirm="Remover"
        :busy="shipmentsBusy"
        :error="shipmentsDialogError"
        @confirm="removeCode"
        @close="close"
      >
        <p>Remover o código {{ shipmentTarget.tracking?.trackingCode ?? '' }}?</p>
      </ShipmentConfirmDialog>
      <HandoverDialog
        v-if="dialog === 'handover' && movingTo"
        :status="movingTo.label"
        :planned="order.handover"
        :error="guardMessage ?? error"
        :field-errors="shipmentErrors"
        :busy="busy"
        @confirm="handOver"
        @close="close"
      />
    </template>
  </section>
</template>

<style scoped>
.order {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 18px;
}
/*
 * Admin v2: the promise and the next valid action share one band under the
 * title; the timeline, items, payments and history fill the main column, and
 * the customer stands beside them.
 */
.summary {
  display: grid;
  grid-template-columns: minmax(225px, 0.83fr) minmax(330px, 1.17fr);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.summary--single {
  grid-template-columns: minmax(0, 1fr);
}
.summary__promise,
.summary__next {
  box-sizing: border-box;
  padding: 21px 23px;
  min-width: 0;
}
.summary__next {
  display: flex;
  flex-direction: column;
  gap: 18px;
  border-left: 1px solid var(--enc-hairline);
  border-radius: 0 var(--enc-radius-card) var(--enc-radius-card) 0;
  background: var(--enc-surface-tint);
}
.grid {
  display: grid;
  grid-template-areas:
    'main aside'
    'history aside';
  grid-template-rows: auto 1fr;
  grid-template-columns: minmax(0, 1.6fr) minmax(275px, 1fr);
  gap: 18px 22px;
  align-items: start;
}
/* In the page's order the customer comes before the history, so a stacked screen reaches the note and the warning first. */
.aside {
  grid-area: aside;
}
.history {
  grid-area: history;
}
.main {
  grid-area: main;
  display: flex;
  flex-direction: column;
  gap: 18px;
  min-width: 0;
}
.sheet {
  box-sizing: border-box;
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}

/* Where the two columns stop fitting (the 880 px of v2 plus the 220 px menu), everything stacks in reading order. */
@media (max-width: 1100px) {
  .summary,
  .grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .grid {
    grid-template-areas: none;
    grid-template-rows: none;
  }
  .main,
  .aside,
  .history {
    grid-area: auto;
  }
  .summary__next {
    border-left: 0;
    border-top: 1px solid var(--enc-hairline);
    border-radius: 0 0 var(--enc-radius-card) var(--enc-radius-card);
  }
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.notice {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  font-weight: 600;
}
.alert {
  display: flex;
  align-items: center;
  gap: 12px;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.link-button {
  display: inline-flex;
  align-items: center;
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
}

/* Phone: the alert wraps; the links in a row fill it. */
@media (max-width: 640px) {
  .order,
  .main {
    gap: 13px;
  }
  .summary__promise,
  .summary__next,
  .sheet {
    padding: 13px 14px;
  }
  /* The next step's buttons take the band's width, one under the other (v2). */
  .summary__next :deep(.enc-section__actions) {
    flex-direction: column;
    width: 100%;
  }
  .alert {
    flex-wrap: wrap;
  }
  .link-button {
    justify-content: center;
  }
}
</style>
