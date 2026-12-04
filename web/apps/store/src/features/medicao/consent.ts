import { type Arrival, arrivalFrom, isExpired } from './arrival'

/**
 * noticeVersion is the version of the measuring notice's text. A new version
 * asks every visitor again (ADR 0043, phase 4), so change it with any word of
 * the text in `ConsentBar.vue`, and only after the new text was reviewed.
 */
export const noticeVersion = 1

/** answerMonths is how long a remembered answer, either one, is kept before the notice asks again. */
export const answerMonths = 6

/** Answer is what the visitor chose: "Aceitar" or "Recusar". No answer is not stored at all. */
export type Answer = 'accepted' | 'refused'

interface SavedAnswer {
  answer: Answer
  version: number
  answeredAt: string
}

/**
 * MeasurementStorage is the visitor's answer and, after "Aceitar", the last
 * arrival, in `localStorage` of the store's own origin. It is never a cookie,
 * and nothing is written before "Aceitar" except the answer itself. A browser
 * that blocks storage makes the page ask again on the next visit.
 */
export interface MeasurementStorage {
  /** readAnswer is the remembered answer, or null when there is none, it is older than 6 months, or it is of another text version. */
  readAnswer(now: Date): Answer | null
  writeAnswer(answer: Answer, now: Date): void
  /** readArrival is the kept arrival; one that is invalid or older than 7 days is erased and answered as null. */
  readArrival(now: Date): Arrival | null
  writeArrival(arrival: Arrival): void
  clearArrival(): void
  /** clear forgets the answer and the arrival. */
  clear(): void
}

function addMonths(from: Date, months: number): Date {
  const next = new Date(from.getTime())
  next.setMonth(next.getMonth() + months)
  return next
}

/** createMeasurementStorage scopes the two keys to one store. */
export function createMeasurementStorage(slug: string): MeasurementStorage {
  const answerKey = `encomendo:store:${slug}:measurement-answer`
  const arrivalKey = `encomendo:store:${slug}:measurement-arrival`
  const read = (key: string): unknown => {
    try {
      const text = localStorage.getItem(key)
      return text === null ? null : (JSON.parse(text) as unknown)
    } catch {
      return null
    }
  }
  const write = (key: string, value: unknown): void => {
    try {
      localStorage.setItem(key, JSON.stringify(value))
    } catch {
      // Storage full or blocked: the page asks again next time.
    }
  }
  const remove = (key: string): void => {
    try {
      localStorage.removeItem(key)
    } catch {
      // See above.
    }
  }
  return {
    readAnswer(now) {
      const saved = read(answerKey) as Partial<SavedAnswer> | null
      const answered = typeof saved?.answeredAt === 'string' ? Date.parse(saved.answeredAt) : Number.NaN
      const valid = (saved?.answer === 'accepted' || saved?.answer === 'refused') && saved.version === noticeVersion && !Number.isNaN(answered)
      if (!valid || saved === null || now.getTime() >= addMonths(new Date(answered), answerMonths).getTime()) {
        if (saved !== null) remove(answerKey)
        return null
      }
      return saved.answer ?? null
    },
    writeAnswer(answer, now) {
      write(answerKey, { answer, version: noticeVersion, answeredAt: now.toISOString() } satisfies SavedAnswer)
    },
    readArrival(now) {
      const saved = read(arrivalKey) as { fbclid?: unknown; utm?: unknown; landedAt?: unknown } | null
      if (saved === null) return null
      const landed = typeof saved.landedAt === 'string' ? new Date(saved.landedAt) : new Date(Number.NaN)
      const arrival = Number.isNaN(landed.getTime()) ? null : arrivalFrom(saved.fbclid, saved.utm, landed)
      if (arrival === null || isExpired(arrival, now)) {
        remove(arrivalKey)
        return null
      }
      return arrival
    },
    writeArrival(arrival) {
      write(arrivalKey, arrival)
    },
    clearArrival() {
      remove(arrivalKey)
    },
    clear() {
      remove(answerKey)
      remove(arrivalKey)
    },
  }
}
