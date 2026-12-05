import {
  acceptPaymentTerms,
  type AnticipationPayer,
  ApiError,
  newIdempotencyKey,
  getPaymentAccount,
  type InstallmentCost,
  listPaymentFees,
  type MonthFeeList,
  openPaymentAccount,
  type PaymentAccount,
  type PaymentOpenItem,
  type Reference,
  refreshPaymentAccount,
  setPaymentAnticipation,
  setPaymentAnticipationPayer,
  setPaymentInstallmentCost,
  unlinkPaymentAccount,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../../api'
import { useForm } from '../../../composables/useForm'
import { errorMessage } from '../../../errorMessage'
import { paymentProblems } from '../../../paymentProblems'
import { type AccountDraft, accountChecks, toOpenRequest } from './accountForm'

const fixTheFields = 'Confira os campos destacados.'
const accountExists = 'A loja já tem uma conta no Asaas. Recarregue para ver a situação.'
const unlinked = 'Conta do Asaas desvinculada.'
/** documentHasAccount is `document_has_account` (ADR 0047): Asaas opens one account per CPF or CNPJ. The design document's sentence, not the server's title. */
const documentHasAccount = 'Este CPF ou CNPJ já tem uma conta no Asaas. O Asaas não abre outra conta para o mesmo documento. Fale com o suporte do Encomendo para receber por ela de novo.'

/** UnlinkRefusal is an `account_in_use` answer: what is still open, and the orders behind it. */
export interface UnlinkRefusal {
  openItems: PaymentOpenItem[]
  /** orders are named by number ("P-0231"); `id` opens the order screen. */
  orders: Reference[]
}

/**
 * usePaymentStore backs Configurações › Pagamento (the Dono, `payment:account`):
 * the Asaas account and its settings as the API sends them, the terms, and
 * the Taxa do Encomendo. Nothing is worked out here: the state, the rates,
 * the minimum and the fee are the server's. While the server's Asaas switch is
 * off every route answers 404, which `available` reads as "not offered", so
 * the screen simply shows no Pagamento section. The settings of an approved
 * account save at once, each with its own notice.
 */
export const usePaymentStore = defineStore('payment', () => {
  /** account is the last answer; null until read and while the feature is off. */
  const account = shallowRef<PaymentAccount | null>(null)
  /** available is false when the API answered 404 (Asaas off on this server), and null before the first read. */
  const available = ref<boolean | null>(null)
  const loadError = ref<string | null>(null)
  const busy = ref(false)
  const notice = ref<string | null>(null)
  const error = ref<string | null>(null)
  /** thisMonth is "Este mês" of the Taxa do Encomendo: the fee list asked for one month. */
  const thisMonth = shallowRef<MonthFeeList['items'][number] | null>(null)
  /** months is "Ver por mês", read when it is opened. */
  const months = shallowRef<MonthFeeList['items'] | null>(null)
  const monthsError = ref<string | null>(null)
  const create = useForm()
  /** unlinking is true while "Desvincular" sends. */
  const unlinking = ref(false)
  /** unlinkRefusal is what keeps the account in use after a refused "Desvincular"; null otherwise. */
  const unlinkRefusal = shallowRef<UnlinkRefusal | null>(null)

  function take(answer: PaymentAccount): void {
    account.value = answer
    available.value = true
  }

  /** readFees reads this month's fee once the account is approved; the rest of the screen works without it, so a failed read leaves it out. */
  async function readFees(): Promise<void> {
    thisMonth.value = null
    if (account.value?.approved !== true) return
    try {
      thisMonth.value = (await listPaymentFees(api, 1)).items[0] ?? null
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /** open reads the account (and this month's fee). A 404 means the feature is off here, not an error. */
  async function open(): Promise<void> {
    loadError.value = null
    notice.value = null
    error.value = null
    months.value = null
    unlinkRefusal.value = null
    unlinking.value = false
    create.clear()
    try {
      take(await getPaymentAccount(api))
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (failure.status === 404) {
        available.value = false
        account.value = null
        return
      }
      loadError.value = errorMessage(failure, paymentProblems)
      return
    }
    await readFees()
  }

  /**
   * createAccount is "Criar conta no Asaas": the form is checked first, then
   * sent with the terms version the owner accepted. It resolves whether the
   * account was made; a refusal is kept for the form (`create`).
   */
  async function createAccount(draft: AccountDraft, accepted: boolean): Promise<boolean> {
    const current = account.value
    if (current === null) return false
    notice.value = null
    error.value = null
    return create.attempt(
      accountChecks(draft, accepted),
      { byCode: { ...paymentProblems, invalid: fixTheFields, account_exists: accountExists, document_has_account: documentHasAccount } },
      async () => {
        take(await openPaymentAccount(api, toOpenRequest(draft, current.termsCurrent)))
        notice.value = 'Conta criada. O Asaas enviou o acesso para o e-mail informado.'
      },
    )
  }

  /** run does one owner action on the account and keeps the answer; it resolves whether it worked. */
  async function run(call: () => Promise<PaymentAccount>, done: (answer: PaymentAccount) => string | null, own: Partial<Record<string, string>> = {}): Promise<boolean> {
    busy.value = true
    notice.value = null
    error.value = null
    try {
      const answer = await call()
      take(answer)
      notice.value = done(answer)
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      error.value = errorMessage(failure, { ...paymentProblems, ...own })
      return false
    } finally {
      busy.value = false
    }
  }

  /** refresh is "Atualizar situação": the state is read again from Asaas. */
  async function refresh(): Promise<boolean> {
    const done = await run(
      () => refreshPaymentAccount(api),
      () => 'Situação atualizada.',
    )
    if (done) await readFees()
    return done
  }

  /** chooseInstallmentCost is "Juros do parcelamento": it saves at once. */
  function chooseInstallmentCost(cost: InstallmentCost): Promise<boolean> {
    return run(
      () => setPaymentInstallmentCost(api, cost),
      () => 'Juros do parcelamento salvo.',
    )
  }

  /** setAnticipation turns "Antecipação automática do cartão" on or off at once. */
  function setAnticipation(enabled: boolean): Promise<boolean> {
    return run(
      () => setPaymentAnticipation(api, enabled),
      () => (enabled ? 'Antecipação ligada.' : 'Antecipação desligada.'),
      { anticipation_unavailable: 'Antecipação automática: indisponível no momento.' },
    )
  }

  /** payerIntent is the Idempotency-Key of the last "Taxa de antecipação" choice: kept for a retry of the same payer, dropped after success or when the payer changes. */
  let payerIntent: { key: string; payer: AnticipationPayer } | null = null

  /** setAnticipationPayer is "Taxa de antecipação": who pays the anticipation. It saves at once; a retry of the same choice reuses its key (ADR 0030). */
  async function setAnticipationPayer(payer: AnticipationPayer): Promise<boolean> {
    if (payerIntent === null || payerIntent.payer !== payer) payerIntent = { key: newIdempotencyKey(), payer }
    const { key } = payerIntent
    const saved = await run(
      () => setPaymentAnticipationPayer(api, payer, key),
      () => (payer === 'client' ? 'Taxa de antecipação: o cliente paga.' : 'Taxa de antecipação: a loja paga.'),
    )
    if (saved) payerIntent = null
    return saved
  }

  /** acceptTerms is "Ler e aceitar": the owner accepts the version the account named as current. */
  async function acceptTerms(): Promise<boolean> {
    const current = account.value
    if (current === null) return false
    return run(
      () => acceptPaymentTerms(api, current.termsCurrent),
      () => 'Termos aceitos.',
      { invalid: 'Os termos mudaram de novo. Recarregue a página e leia outra vez.' },
    )
  }

  /**
   * unlink is "Desvincular conta do Asaas": Encomendo forgets the account (the
   * account stays at Asaas). It resolves whether the account is gone. A 409
   * `account_in_use` keeps what is open in `unlinkRefusal`; a 404 means another
   * session unlinked it first, which is as good as done. After either, the
   * account is read again, so the section shows "Receber pelo Asaas".
   */
  async function unlink(): Promise<boolean> {
    unlinking.value = true
    notice.value = null
    error.value = null
    unlinkRefusal.value = null
    try {
      await unlinkPaymentAccount(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (failure.code === 'account_in_use') {
        unlinkRefusal.value = { openItems: failure.openItems, orders: failure.references }
        unlinking.value = false
        return false
      }
      if (failure.code !== 'payment_account_not_found') {
        error.value = errorMessage(failure, paymentProblems)
        unlinking.value = false
        return false
      }
    }
    try {
      take(await getPaymentAccount(api))
      thisMonth.value = null
      months.value = null
      notice.value = unlinked
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      error.value = errorMessage(failure, paymentProblems)
      return false
    } finally {
      unlinking.value = false
    }
  }

  /** dismissUnlinkRefusal is "Entendi": the list of what is open was read. */
  function dismissUnlinkRefusal(): void {
    unlinkRefusal.value = null
  }

  /** openMonths reads "Ver por mês", the Taxa do Encomendo of the last twelve months. */
  async function openMonths(): Promise<void> {
    monthsError.value = null
    try {
      months.value = (await listPaymentFees(api, 12)).items
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      monthsError.value = errorMessage(failure, paymentProblems)
    }
  }

  return {
    account,
    available,
    loadError,
    busy,
    notice,
    error,
    thisMonth,
    months,
    monthsError,
    createBusy: create.submitting,
    createError: create.error,
    createFieldErrors: create.fieldErrors,
    unlinking,
    unlinkRefusal,
    open,
    createAccount,
    refresh,
    chooseInstallmentCost,
    setAnticipation,
    setAnticipationPayer,
    acceptTerms,
    openMonths,
    unlink,
    dismissUnlinkRefusal,
  }
})
