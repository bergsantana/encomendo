import { type Ad, ApiError, changeAdBudget, discardAdDraft, endAd, getAd, getAdMinimumBudget, pauseAd, resumeAd, submitAd } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'
import { centsToText, formatMoney, parseCents } from '../../format'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'
import { formatTime } from '../atividade/days'

/**
 * actionCodes is the screen's wording for the answers the ad's actions get
 * (ADR 0043, "Errors (every action)"). `invalid_transition`, `meta_not_connected`
 * and `provider_refused` are left to the server's own title: it names the
 * action or the state of the connection, which no single sentence here could.
 */
const actionCodes = {
  version_conflict: 'Este anúncio mudou. Recarregue e tente de novo.',
  conflict: 'Este anúncio ainda está sendo enviado. Tente de novo em instantes.',
  provider_unavailable: 'Não foi possível falar com a Meta agora. Tente de novo em instantes.',
}

/** Notice is a line the screen shows in the status region, or as an alert when it is a problem. */
interface Notice {
  text: string
  problem: boolean
}

/**
 * useAdStore backs the page of one ad (`ads:read`; the actions need
 * `ads:manage`, ADR 0043): the ad with its results by day, the period asked,
 * and the actions Pausar, Retomar, Encerrar, "Enviar para a Meta", "Excluir
 * rascunho" and "Mudar orçamento". Every action sends the version read; a
 * `version_conflict` reads the ad again so the next try is on what is saved.
 * Whether an action is allowed, what the budget limit leaves and the totals
 * are the server's: this store only shows them.
 */
export const useAdStore = defineStore('ad', () => {
  const ad = shallowRef<Ad | null>(null)
  const loading = ref(false)
  const loadError = ref<string | null>(null)
  const notFound = ref(false)
  /** period is the days asked for, or null for the last 30 days. */
  const period = ref<{ from: string; to: string } | null>(null)
  /** periodError is a refused period, shown next to "De" and "Até". */
  const periodError = ref<string | null>(null)
  const notice = ref<Notice | null>(null)
  const busy = ref(false)
  /** budgetError is the refusal of "Mudar orçamento", shown inside its dialog. */
  const budgetError = ref<string | null>(null)
  /** minimumText is Meta's smallest daily budget as money, for the hint of "Mudar orçamento"; null until read. */
  const minimumText = ref<string | null>(null)
  /** arrival is a line another screen leaves for the next open, such as "Anúncio enviado." after "Criar anúncio". */
  let arrival: Notice | null = null
  let read = 0

  /** announce leaves a line to show once the ad page opens. */
  function announce(text: string, problem = false): void {
    arrival = { text, problem }
  }

  /** refresh reads the ad again under the period in force; `quiet` keeps what is on screen while it reads. */
  async function refresh(adId: string, quiet = false): Promise<boolean> {
    const mine = ++read
    if (!quiet) loading.value = true
    loadError.value = null
    periodError.value = null
    try {
      const found = await getAd(api, adId, period.value ?? undefined)
      if (mine !== read) return false
      ad.value = found
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== read) return false
      fail(failure)
      return false
    } finally {
      if (mine === read) loading.value = false
    }
  }

  function fail(failure: ApiError): void {
    if (failure.status === 404 && failure.code === 'not_found' && ad.value === null) {
      notFound.value = true
      return
    }
    if (failure.status === 400 && period.value !== null) {
      periodError.value = failure.fieldIssues.find((issue) => issue.field === 'to')?.message ?? failure.title
      return
    }
    loadError.value = errorMessage(failure, actionCodes)
  }

  /** open reads the ad for the last 30 days and shows what another screen left for it. */
  async function open(adId: string): Promise<void> {
    ad.value = null
    notFound.value = false
    period.value = null
    notice.value = arrival
    arrival = null
    budgetError.value = null
    minimumText.value = null
    await refresh(adId)
  }

  /** showPeriod reads the days from `from` to `to`; a refused period leaves the ad as it was and says why. */
  async function showPeriod(adId: string, from: string, to: string): Promise<void> {
    const before = period.value
    period.value = { from, to }
    if (!(await refresh(adId, true)) && periodError.value !== null) period.value = before
  }

  /** lastThirtyDays goes back to the default period. */
  async function lastThirtyDays(adId: string): Promise<void> {
    period.value = null
    await refresh(adId, true)
  }

  /** keepPeriod reads the ad again under a custom period: an action answers the last 30 days, which would not match what "Período" says. */
  async function keepPeriod(adId: string): Promise<void> {
    if (period.value !== null) await refresh(adId, true)
  }

  /** limitMessage is the budget limit's sentence, with the hour in the store's time zone. */
  function limitMessage(retryAt: string | undefined, title: string): string {
    if (retryAt === undefined) return title
    return `A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às ${formatTime(retryAt, useStoreFeaturesStore().timeZone)}.`
  }

  /** act runs one action on the ad; it resolves whether it worked. A refusal becomes the notice, and a version conflict reads the ad again. */
  async function act(call: (current: Ad) => Promise<Ad | null>, done?: string): Promise<boolean> {
    const current = ad.value
    if (current === null || busy.value) return false
    busy.value = true
    notice.value = null
    try {
      const changed = await call(current)
      if (changed !== null) {
        ad.value = changed
        await keepPeriod(changed.id)
      }
      if (done !== undefined) notice.value = { text: done, problem: false }
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      notice.value = { text: failureText(failure), problem: true }
      if (failure.code === 'version_conflict' || failure.code === 'invalid_transition' || failure.code === 'budget_change_limit') await refresh(current.id, true)
      return false
    } finally {
      busy.value = false
    }
  }

  function failureText(failure: ApiError): string {
    if (failure.code === 'budget_change_limit') return limitMessage(failure.retryAt, failure.title)
    return errorMessage(failure, actionCodes)
  }

  /** pause is "Pausar". */
  const pause = () => act((current) => pauseAd(api, current.id, current.version), 'Anúncio pausado.')
  /** resume is "Retomar". */
  const resume = () => act((current) => resumeAd(api, current.id, current.version), 'Anúncio retomado.')
  /** end is "Encerrar", after the question. */
  const end = () => act((current) => endAd(api, current.id, current.version), 'Anúncio encerrado.')
  /** submit is "Enviar para a Meta" on a draft. */
  const submit = () => act((current) => submitAd(api, current.id, current.version), 'Anúncio enviado. A Meta vai analisar antes de mostrar.')

  /** discard is "Excluir rascunho", after the question; the page then has no ad to show. */
  async function discard(): Promise<boolean> {
    const deleted = await act(async (current) => {
      await discardAdDraft(api, current.id, current.version)
      return null
    })
    if (deleted) ad.value = null
    return deleted
  }

  /** typedBudget reads a typed budget as cents, or null when it is not an amount; Meta's minimum is the server's to enforce. */
  function typedBudget(text: string): number | null {
    const cents = parseCents(text)
    return cents === null || cents <= 0 ? null : cents
  }

  /**
   * changeBudget is "Salvar" on "Mudar orçamento": it resolves whether the new
   * budget was saved. A refusal stays in the dialog, in `budgetError`; the limit
   * of 4 changes an hour says at what hour to try again.
   */
  async function changeBudget(text: string): Promise<boolean> {
    budgetError.value = null
    const cents = typedBudget(text)
    if (cents === null) {
      budgetError.value = 'Informe o orçamento por dia.'
      return false
    }
    const current = ad.value
    if (current === null || busy.value) return false
    busy.value = true
    try {
      ad.value = await changeAdBudget(api, current.id, { cents, currency: current.dailyBudget.currency }, current.version)
      await keepPeriod(current.id)
      notice.value = { text: 'Orçamento alterado.', problem: false }
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      const field = failure.fieldIssues.find((issue) => issue.field === 'dailyBudget')
      budgetError.value = field?.message ?? failureText(failure)
      if (failure.code === 'version_conflict' || failure.code === 'budget_change_limit') await refresh(current.id, true)
      return false
    } finally {
      busy.value = false
    }
  }

  /** loadMinimum reads Meta's minimum for the hint of "Mudar orçamento"; without it the hint is left out and the server still refuses a budget under it. */
  async function loadMinimum(): Promise<void> {
    minimumText.value = null
    try {
      const { minimum } = await getAdMinimumBudget(api)
      minimumText.value = formatMoney(minimum.cents, minimum.currency)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /** startingBudget is the text the budget dialog opens with: the ad's own budget. */
  function startingBudget(): string {
    return ad.value === null ? '' : centsToText(ad.value.dailyBudget.cents)
  }

  return { ad, loading, loadError, notFound, period, periodError, notice, busy, budgetError, minimumText, announce, open, refresh, showPeriod, lastThirtyDays, pause, resume, end, submit, discard, changeBudget, loadMinimum, startingBudget }
})
