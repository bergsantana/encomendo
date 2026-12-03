import { onBeforeUnmount, type Ref, watch } from 'vue'

import type { CheckOutcome } from './store'

/**
 * pollTiming is how politely the page asks whether a payment arrived: the
 * first wait, the growth of each next wait and its ceiling. It is an object so
 * a test can shorten it; nothing else changes it.
 */
export const pollTiming = { firstMs: 3000, factor: 1.5, maxMs: 20000 }

/** PollingOptions say when to ask, what to ask and when to give up. */
export interface PollingOptions {
  /** active is true while the page waits for a payment. */
  active: Ref<boolean>
  /** ask is one poll: it never rejects, and says when to ask again or that the payment is on the order. */
  ask: () => Promise<CheckOutcome>
  /** deadline is the epoch millisecond after which the wait is over (the Pix code's expiry), or null for the card's own cap. */
  deadline: Ref<number | null>
  /** onDeadline runs once when the deadline passes with nothing seen. */
  onDeadline: () => void
  /** onRecorded runs once when the poll finds the payment on the order. */
  onRecorded: () => void
}

/**
 * usePaymentPolling asks `ask` again and again while `active`, with a growing
 * wait: it honours a `Retry-After`, never asks while the tab is hidden (it
 * asks as soon as the tab is shown again), and stops at the deadline, once a
 * payment is found, or when the component goes away. The server reads Asaas
 * at most ten times a minute for each payment, so the wait only grows.
 */
export function usePaymentPolling(options: PollingOptions): void {
  let timer: ReturnType<typeof setTimeout> | undefined
  let delay = pollTiming.firstMs
  let running = false
  let asking = false

  function stop(): void {
    running = false
    if (timer !== undefined) clearTimeout(timer)
    timer = undefined
    document.removeEventListener('visibilitychange', onVisible)
  }

  function expired(): boolean {
    const deadline = options.deadline.value
    return deadline !== null && Date.now() >= deadline
  }

  function schedule(waitMs: number): void {
    if (!running) return
    const deadline = options.deadline.value
    const toDeadline = deadline === null ? Number.POSITIVE_INFINITY : Math.max(deadline - Date.now(), 0)
    timer = setTimeout(() => void tick(), Math.min(waitMs, toDeadline))
  }

  function onVisible(): void {
    if (document.visibilityState !== 'visible' || !running || asking || timer !== undefined) return
    schedule(0)
  }

  async function tick(): Promise<void> {
    timer = undefined
    if (!running) return
    if (expired()) {
      stop()
      options.onDeadline()
      return
    }
    if (document.visibilityState === 'hidden') return // onVisible picks the poll up again.
    asking = true
    const outcome = await options.ask().finally(() => {
      asking = false
    })
    // Checked before `running`: finding the payment is what turns `active` off, and it must still be reported.
    if (outcome.recorded) {
      stop()
      options.onRecorded()
      return
    }
    if (!running) return
    delay = Math.min(Math.round(delay * pollTiming.factor), pollTiming.maxMs)
    schedule(Math.max(delay, (outcome.waitSeconds ?? 0) * 1000))
  }

  function start(): void {
    stop()
    running = true
    delay = pollTiming.firstMs
    document.addEventListener('visibilitychange', onVisible)
    schedule(delay)
  }

  watch(
    options.active,
    (active) => {
      if (active) start()
      else stop()
    },
    { immediate: true },
  )
  onBeforeUnmount(stop)
}
