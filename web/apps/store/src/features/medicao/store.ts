import type { StoreMeasurementInput } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { type Arrival, asMeasurement, isExpired } from './arrival'
import { type Answer, createMeasurementStorage, type MeasurementStorage } from './consent'

/** savedShownMs is how long "Preferência salva." stays before the bar goes away on its own. */
export const savedShownMs = 5000

/**
 * useMeasurementStore holds the visitor's answer to the measuring notice and
 * the arrival from an ad (ADR 0043, phase 4). Before "Aceitar" nothing is
 * written to the browser except the answer itself: the arrival waits in memory
 * and "Recusar", or leaving the page, drops it. No answer counts as "Recusar"
 * for an order placed meanwhile, so `forOrder` is empty then. The store page
 * decides whether to ask at all (`StorePage.measuresAds`); this store only
 * remembers and answers.
 */
export const useMeasurementStore = defineStore('measurement', () => {
  /** answer is 'none' until the visitor answers, or after the remembered answer ran out. */
  const answer = ref<Answer | 'none'>('none')
  const arrival = shallowRef<Arrival | null>(null)
  /** changing is true while the visitor asked to change the answer ("Preferências de privacidade"). */
  const changing = ref(false)
  /** saved is true right after an answer: the bar says "Preferência salva." */
  const saved = ref(false)

  let storage: MeasurementStorage | null = null
  let savedTimer: ReturnType<typeof setTimeout> | undefined

  /** asking says the bar is waiting for an answer the visitor has not given yet. */
  const asking = computed(() => answer.value === 'none')

  /**
   * open reads the remembered answer for a store and takes in the arrival read
   * at app start. The arrival waits in memory; with a remembered "Aceitar" it is
   * written once the page says the store still measures (`keepArrival`), so a
   * store that stopped measuring leaves nothing in the browser.
   */
  function open(slug: string, captured: Arrival | null, now: Date = new Date()): void {
    storage = createMeasurementStorage(slug)
    const remembered = storage.readAnswer(now)
    answer.value = remembered ?? 'none'
    changing.value = false
    saved.value = false
    if (remembered === null) storage.clearArrival()
    if (remembered === 'refused') {
      arrival.value = null
      storage.clearArrival()
      return
    }
    if (remembered === 'accepted') {
      arrival.value = captured ?? storage.readArrival(now)
      return
    }
    arrival.value = captured
  }

  function remember(next: Answer): void {
    storage?.writeAnswer(next, new Date())
    answer.value = next
    changing.value = false
    saved.value = true
    clearTimeout(savedTimer)
    savedTimer = setTimeout(() => (saved.value = false), savedShownMs)
  }

  /** keepArrival writes the arrival to the browser for a visitor who said "Aceitar", once the store page says the store measures its ads (the last arrival replaces the older one). */
  function keepArrival(): void {
    if (answer.value === 'accepted' && arrival.value !== null) storage?.writeArrival(arrival.value)
  }

  /** accept remembers "Aceitar" and keeps the arrival that waited in memory. */
  function accept(): void {
    remember('accepted')
    if (arrival.value !== null) storage?.writeArrival(arrival.value)
  }

  /** refuse remembers "Recusar" and erases the arrival, in memory and in the browser, at once. */
  function refuse(): void {
    remember('refused')
    arrival.value = null
    storage?.clearArrival()
  }

  /** change opens the bar again with the choice made ("Preferências de privacidade"). */
  function change(): void {
    saved.value = false
    changing.value = true
  }

  /** dismiss closes the confirmation and the preferences without an answer. */
  function dismiss(): void {
    clearTimeout(savedTimer)
    saved.value = false
    changing.value = false
  }

  /**
   * forOrder is the `measurement` "Fazer pedido" sends: only after "Aceitar",
   * with the arrival while it is under 7 days old. Empty for "Recusar", for no
   * answer and for an expired answer.
   */
  function forOrder(now: Date = new Date()): StoreMeasurementInput | undefined {
    if (answer.value !== 'accepted') return undefined
    const kept = arrival.value
    if (kept !== null && isExpired(kept, now)) {
      arrival.value = null
      storage?.clearArrival()
    }
    return asMeasurement(arrival.value, now)
  }

  return { answer, arrival, changing, saved, asking, open, accept, refuse, change, dismiss, keepArrival, forOrder }
})
