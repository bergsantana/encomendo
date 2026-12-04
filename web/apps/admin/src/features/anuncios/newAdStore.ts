import {
  ApiError,
  createAd,
  getAdMinimumBudget,
  getItem,
  getKit,
  getStorefront,
  type ItemSummary,
  type KitSummary,
  listItems,
  listKits,
  type MetaCity,
  newIdempotencyKey,
  type Photo,
  searchMetaCities,
  type Storefront,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'
import { formatMoney, storeDay } from '../../format'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'
import { useAdStore } from './adStore'
import { budgetCents, coverChoice, defaultName, emptyDraft, type Errors, formField, type NewAdDraft, stepErrors, stepOfField, type Step, type TargetKind, toRequest } from './newAdForm'

/** Answers `createAd` and the reads of step 3 get; the texts are the product document's. */
const createCodes = {
  provider_refused: 'A Meta recusou o anúncio. Confira a foto e o texto e tente de novo pelo rascunho.',
  provider_unavailable: 'Não foi possível falar com a Meta agora. Tente de novo em instantes.',
  conflict: 'Este anúncio ainda está sendo enviado. Tente de novo em instantes.',
  invalid: 'Confira os campos destacados.',
}
const readCodes = {
  provider_refused: 'A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo.',
  provider_unavailable: 'Não foi possível falar com a Meta agora. Tente de novo em instantes.',
}

/** quoteDelay is how long the budget step waits after the last keystroke before it asks the server again. */
const quoteDelay = 400
const cityDelay = 300

/**
 * useNewAdStore backs "Novo anúncio" (`ads:manage`, ADR 0043): the draft of the
 * three steps, what the steps read (the target's photos, the store page, Meta's
 * minimum budget with the server's plan, the city search) and "Criar anúncio".
 * The plan "Até R$ {total} em {n} dias" and the minimum come from the API as
 * the store types; nothing is worked out here. Answers that arrive after a
 * newer question are dropped. When Meta refuses or does not answer, the server
 * keeps a draft ("Rascunho") and this store sends the member to it.
 */
export const useNewAdStore = defineStore('newAd', () => {
  const draft = ref<NewAdDraft>(emptyDraft(''))
  const step = ref<Step>(1)
  const errors = ref<Errors>({})
  const storefront = shallowRef<Storefront | null>(null)
  const targetPhotos = shallowRef<Photo[]>([])
  const photosLoading = ref(false)
  const photosError = ref<string | null>(null)
  const pickerItems = shallowRef<ItemSummary[]>([])
  const pickerKits = shallowRef<KitSummary[]>([])
  const searching = ref(false)
  const pickerError = ref<string | null>(null)
  /** minimum is Meta's smallest daily budget as the server read it; null until read. */
  const minimum = shallowRef<{ cents: number; currency: string } | null>(null)
  /** plan is the server's "Até R$ {total} em {n} dias" for the typed budget and dates, or null. */
  const plan = shallowRef<{ days: number; total: { cents: number; currency: string } } | null>(null)
  const quoting = ref(false)
  const quoteError = ref<string | null>(null)
  const cities = shallowRef<MetaCity[]>([])
  const citiesSearching = ref(false)
  const cityError = ref<string | null>(null)
  const submitting = ref(false)
  const error = ref<string | null>(null)
  const timeZone = computed(() => useStoreFeaturesStore().timeZone)
  let attempt: { key: string; body: string } | null = null
  let quoteTimer: ReturnType<typeof setTimeout> | undefined
  let cityTimer: ReturnType<typeof setTimeout> | undefined
  let quoteRead = 0
  let cityRead = 0
  let pickerRead = 0
  let photoRead = 0

  /** hasCover is whether the store page has a cover; it is taken as there when the page could not be read. */
  const hasCover = computed(() => storefront.value === null || storefront.value.cover !== undefined)
  /** coverUrl is the cover's address for a thumbnail, when the page was read. */
  const coverUrl = computed(() => storefront.value?.cover?.url)
  /** pageOffAir is true when the store page is known to be unpublished: a visit ad would be refused. */
  const pageOffAir = computed(() => storefront.value !== null && !storefront.value.published)

  /** minimumText is the minimum as "R$ 6,00" for the hint and the error, or null before it is read. */
  const minimumText = computed(() => (minimum.value === null ? null : formatMoney(minimum.value.cents, minimum.value.currency)))

  /** open starts a new ad on step 1, with today in the store's time zone as its start, and reads the store page. */
  async function open(): Promise<void> {
    clearTimeout(quoteTimer)
    clearTimeout(cityTimer)
    draft.value = emptyDraft(storeDay(timeZone.value))
    step.value = 1
    errors.value = {}
    targetPhotos.value = []
    photosError.value = null
    minimum.value = null
    plan.value = null
    quoteError.value = null
    cities.value = []
    cityError.value = null
    error.value = null
    attempt = null
    storefront.value = null
    try {
      storefront.value = await getStorefront(api)
    } catch (failure) {
      // The cover and the page's state are then unknown; the server checks both when the ad is created.
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  function setPhotoDefault(): void {
    const first = targetPhotos.value[0]
    if (first !== undefined) draft.value.photo = first.id
    else draft.value.photo = hasCover.value ? coverChoice : ''
  }

  /** chooseTargetKind answers "O que você quer anunciar?"; "Monte o seu" and the page use the cover only. */
  function chooseTargetKind(kind: TargetKind): void {
    draft.value.targetKind = kind
    draft.value.target = null
    targetPhotos.value = []
    photosError.value = null
    // An answer about the item chosen before must not land on this choice.
    photoRead += 1
    photosLoading.value = false
    delete errors.value.target
    draft.value.photo = kind === 'build' || kind === 'page' ? (hasCover.value ? coverChoice : '') : ''
    if (!draft.value.nameTouched) draft.value.name = defaultName(draft.value)
  }

  /** searchTargets reads the catalog for the picker; archived ones are never offered (the API leaves them out). */
  async function searchTargets(what: 'items' | 'kits', text: string): Promise<void> {
    const mine = ++pickerRead
    searching.value = true
    pickerError.value = null
    try {
      const request = { q: text.trim() === '' ? undefined : text.trim(), limit: 20 }
      const found = what === 'items' ? (await listItems(api, request)).items : (await listKits(api, request)).items
      if (mine !== pickerRead) return
      if (what === 'items') pickerItems.value = found as ItemSummary[]
      else pickerKits.value = found as KitSummary[]
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === pickerRead) pickerError.value = errorMessage(failure)
    } finally {
      if (mine === pickerRead) searching.value = false
    }
  }

  /** chooseTarget picks the item or kit and reads its photos for step 1's "Foto". */
  async function chooseTarget(id: string): Promise<void> {
    const kind = draft.value.targetKind
    if (kind !== 'item' && kind !== 'kit') return
    const mine = ++photoRead
    photosLoading.value = true
    photosError.value = null
    delete errors.value.target
    try {
      const found = kind === 'item' ? await getItem(api, id) : await getKit(api, id)
      if (mine !== photoRead) return
      draft.value.target = { id: found.id, name: found.name }
      targetPhotos.value = [...found.photos].sort((a, b) => a.position - b.position)
      if (!draft.value.nameTouched) draft.value.name = defaultName(draft.value)
      setPhotoDefault()
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === photoRead) photosError.value = errorMessage(failure)
    } finally {
      if (mine === photoRead) photosLoading.value = false
    }
  }

  /** typeName records that the store wrote its own name, so the target no longer renames the ad. */
  function typeName(text: string): void {
    draft.value.name = text
    draft.value.nameTouched = true
  }

  function minimumNote(): { cents: number; text: string } | null {
    return minimum.value === null || minimumText.value === null ? null : { cents: minimum.value.cents, text: minimumText.value }
  }

  /** dispose stops the waits of the screen that is being left, so no read starts after it. */
  function dispose(): void {
    clearTimeout(quoteTimer)
    clearTimeout(cityTimer)
  }

  /** next checks the step and moves on; it resolves whether it moved. */
  async function next(): Promise<boolean> {
    const found = stepErrors(step.value, draft.value, step.value === 3 ? minimumNote() : null)
    if (step.value === 2 && draft.value.kind === 'traffic' && pageOffAir.value) return false
    errors.value = found
    if (Object.keys(found).length > 0) return false
    if (step.value === 3) return false
    step.value = (step.value + 1) as Step
    if (step.value === 3) await openBudgetStep()
    return true
  }

  /** back goes to the step before; it keeps what was typed. */
  function back(): void {
    errors.value = {}
    if (step.value > 1) step.value = (step.value - 1) as Step
  }

  /** openBudgetStep reads Meta's minimum, the store's own city and, with what is typed, the plan. */
  async function openBudgetStep(): Promise<void> {
    await Promise.all([askQuote(), draft.value.city === null ? loadDefaultCity() : Promise.resolve()])
  }

  /** askQuote asks the server for the minimum and, with a budget and dates typed, the plan. A refused query shows next to its field. */
  async function askQuote(): Promise<void> {
    const mine = ++quoteRead
    quoting.value = true
    quoteError.value = null
    const cents = budgetCents(draft.value)
    const wantsPlan = cents !== null && draft.value.start !== '' && !draft.value.noEnd && draft.value.end !== ''
    try {
      const answer = await getAdMinimumBudget(api, wantsPlan ? { daily: cents, start: draft.value.start, end: draft.value.end } : {})
      if (mine !== quoteRead) return
      minimum.value = answer.minimum
      plan.value = answer.plan ?? null
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== quoteRead) return
      plan.value = null
      showQuoteFailure(failure)
    } finally {
      if (mine === quoteRead) quoting.value = false
    }
  }

  function showQuoteFailure(failure: ApiError): void {
    if (failure.status === 400 && failure.fieldIssues.length > 0) {
      for (const issue of failure.fieldIssues) errors.value[issue.field === 'daily' ? 'budget' : issue.field] = issue.message
      return
    }
    quoteError.value = errorMessage(failure, readCodes)
  }

  /** scheduleQuote asks again once the store stops typing. */
  function scheduleQuote(): void {
    clearTimeout(quoteTimer)
    // An answer still on its way is about the old budget or dates.
    quoteRead += 1
    quoting.value = false
    plan.value = null
    quoteTimer = setTimeout(() => void askQuote(), quoteDelay)
  }

  /** loadDefaultCity reads the store's own city (Endereço de envio) as the start of "Região". */
  async function loadDefaultCity(): Promise<void> {
    const mine = ++cityRead
    try {
      const found = (await searchMetaCities(api)).items
      if (mine === cityRead && draft.value.city === null && found[0] !== undefined) draft.value.city = found[0]
    } catch (failure) {
      // No default is not a problem: the store searches for its city.
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /** searchCities reads Meta's cities for the typed start of a name, once the store stops typing. */
  function searchCities(text: string): void {
    clearTimeout(cityTimer)
    const typed = text.trim()
    if (typed.length < 2) {
      cityRead += 1
      cities.value = []
      cityError.value = null
      citiesSearching.value = false
      return
    }
    citiesSearching.value = true
    cityTimer = setTimeout(() => void readCities(typed), cityDelay)
  }

  async function readCities(typed: string): Promise<void> {
    const mine = ++cityRead
    cityError.value = null
    try {
      const found = (await searchMetaCities(api, typed)).items
      if (mine === cityRead) cities.value = found
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === cityRead) cityError.value = errorMessage(failure, readCodes)
    } finally {
      if (mine === cityRead) citiesSearching.value = false
    }
  }

  /** chooseCity picks one answer of the search for "Região". */
  function chooseCity(city: MetaCity): void {
    draft.value.city = city
    cities.value = []
    delete errors.value.city
  }

  /** budgetChanged is called when the budget or a date changed: the plan is asked again. */
  function budgetChanged(): void {
    delete errors.value.budget
    delete errors.value.start
    delete errors.value.end
    scheduleQuote()
  }

  function adStep(failure: ApiError): Step | null {
    const first = failure.fieldIssues[0]
    return first === undefined ? null : stepOfField(formField(first.field))
  }

  /**
   * create is "Criar anúncio": it checks the last step, sends the whole draft
   * with one Idempotency-Key per unchanged body, and resolves with the id of the
   * ad to open: the one in review, or the draft Meta's refusal left. It resolves
   * null when nothing was made, with the reason in `error` or next to a field.
   */
  async function create(): Promise<string | null> {
    errors.value = stepErrors(3, draft.value, minimumNote())
    if (Object.keys(errors.value).length > 0) return null
    const body = toRequest(draft.value, minimum.value?.currency ?? 'BRL')
    const text = JSON.stringify(body)
    if (attempt === null || attempt.body !== text) attempt = { key: newIdempotencyKey(), body: text }
    submitting.value = true
    error.value = null
    try {
      const created = await createAd(api, body, attempt.key)
      useAdStore().announce('Anúncio enviado. A Meta vai analisar antes de mostrar.')
      return created.id
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      return failCreate(failure)
    } finally {
      submitting.value = false
    }
  }

  /** failCreate files a refusal of "Criar anúncio": a draft Meta's refusal kept is opened; a field error opens the step that holds it. */
  function failCreate(failure: ApiError): string | null {
    const draftId = failure.references[0]?.id
    if (draftId !== undefined && (failure.code === 'provider_refused' || failure.code === 'provider_unavailable')) {
      useAdStore().announce(errorMessage(failure, createCodes), true)
      return draftId
    }
    if (failure.status === 400 && failure.fieldIssues.length > 0) {
      const fields: Errors = {}
      for (const issue of failure.fieldIssues) fields[formField(issue.field)] ??= issue.message
      errors.value = fields
      const stepNumber = adStep(failure)
      if (stepNumber !== null) step.value = stepNumber
      error.value = createCodes.invalid
      return null
    }
    error.value = errorMessage(failure, createCodes)
    return null
  }

  return {
    draft,
    step,
    errors,
    storefront,
    targetPhotos,
    photosLoading,
    photosError,
    pickerItems,
    pickerKits,
    searching,
    pickerError,
    minimum,
    minimumText,
    plan,
    quoting,
    quoteError,
    cities,
    citiesSearching,
    cityError,
    submitting,
    error,
    hasCover,
    coverUrl,
    pageOffAir,
    open,
    dispose,
    chooseTargetKind,
    searchTargets,
    chooseTarget,
    typeName,
    next,
    back,
    askQuote,
    budgetChanged,
    searchCities,
    chooseCity,
    create,
  }
})
