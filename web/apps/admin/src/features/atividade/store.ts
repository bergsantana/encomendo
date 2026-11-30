import { ApiError, type AuditArea, type AuditEntry, type AuditFilter, listAudit, listMembers, type Member } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'
import { areaOrder } from './areas'

/** ActivityFilters are the choices of the screen; an empty string is "Todas" or "not set". */
export interface ActivityFilters {
  area: AuditArea | ''
  /** person is '', 'system', 'store', 'client' or `member:{userId}`. */
  person: string
  /** from and to are civil dates, "YYYY-MM-DD", both included. */
  from: string
  to: string
}

/** noFilters is "Limpar filtros". */
export const noFilters: ActivityFilters = { area: '', person: '', from: '', to: '' }

const pageSize = 50
const memberPrefix = 'member:'
const badDates = 'Confira as datas: "De" não pode ser depois de "Até".'
const lostPermission = 'Você não tem mais permissão para ver a atividade.'

/** isArea narrows a value from a select back to an area the API accepts. */
export function isArea(value: string): value is AuditArea {
  return (areaOrder as readonly string[]).includes(value)
}

/** personFilter turns the "Pessoa" choice into the API's `actorKind` and `memberId`. */
export function personFilter(person: string): Pick<AuditFilter, 'actorKind' | 'memberId'> {
  if (person.startsWith(memberPrefix)) return { actorKind: 'member', memberId: person.slice(memberPrefix.length) }
  if (person === 'system' || person === 'store' || person === 'client') return { actorKind: person }
  return {}
}

/** memberPerson is the "Pessoa" choice for one team member. */
export function memberPerson(member: Pick<Member, 'userId'>): string {
  return `${memberPrefix}${member.userId}`
}

function toRequest(filters: ActivityFilters): AuditFilter {
  const request: AuditFilter = personFilter(filters.person)
  if (filters.area !== '') request.area = filters.area
  if (filters.from !== '') request.from = filters.from
  if (filters.to !== '') request.to = filters.to
  return request
}

/**
 * useActivityStore backs Atividade, the store's log for the Dono and the
 * Admin (`audit:read`): the entries newest first, read page by page with the
 * API's opaque cursor, under the filters of the screen. Changing a filter
 * reads again from the start; an answer that arrives after a newer
 * question is dropped. Cost fields are the API's to hide: the screen shows
 * what it is sent.
 */
export const useActivityStore = defineStore('activity', () => {
  const entries = shallowRef<AuditEntry[]>([])
  const filters = ref<ActivityFilters>({ ...noFilters })
  const team = shallowRef<Member[]>([])
  const nextCursor = ref<string | undefined>(undefined)
  const loading = ref(false)
  const loadingMore = ref(false)
  const error = ref<string | null>(null)
  /** dateError is a refused period, shown next to "De" and "Até"; the page-level `error` stays for everything else. */
  const dateError = ref<string | null>(null)
  /** loadMoreFailed says the last failure was a page after the first, so "Tentar de novo" asks for that page again. */
  const loadMoreFailed = ref(false)
  /** loaded is true once a read answered, so "Nada mudou" never shows before the first answer. */
  const loaded = ref(false)
  const hasMore = computed(() => nextCursor.value !== undefined)
  /** activeFilters counts the filters set, for "Filtrar (2)". */
  const activeFilters = computed(() => Object.values(filters.value).filter((value) => value !== '').length)
  let read = 0

  /** fail files a refusal where it belongs: a refused period next to the date fields, anything else at the top. */
  function fail(failure: ApiError): void {
    if (failure.code === 'invalid') dateError.value = badDates
    else error.value = errorMessage(failure, { forbidden: lostPermission })
  }

  async function loadTeam(): Promise<void> {
    try {
      team.value = (await listMembers(api, { limit: 100 })).items
    } catch (failure) {
      // The people filter then offers only the fixed choices.
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  async function reload(): Promise<void> {
    const mine = ++read
    loading.value = true
    loadingMore.value = false
    error.value = null
    dateError.value = null
    loadMoreFailed.value = false
    entries.value = []
    nextCursor.value = undefined
    try {
      const page = await listAudit(api, toRequest(filters.value), { limit: pageSize })
      if (mine !== read) return
      entries.value = page.items
      nextCursor.value = page.nextCursor
      loaded.value = true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === read) fail(failure)
    } finally {
      if (mine === read) loading.value = false
    }
  }

  /** open starts from no filters, so a visit never begins under the last one's, and reads the team for "Pessoa". */
  async function open(): Promise<void> {
    filters.value = { ...noFilters }
    loaded.value = false
    await Promise.all([reload(), loadTeam()])
  }

  /** apply takes new filters and reads the first page again. */
  async function apply(next: ActivityFilters): Promise<void> {
    filters.value = { ...next }
    await reload()
  }

  /** loadMore appends the next page, keeping what is on screen when it fails. */
  async function loadMore(): Promise<void> {
    const cursor = nextCursor.value
    if (cursor === undefined || loadingMore.value) return
    const mine = ++read
    loadingMore.value = true
    error.value = null
    loadMoreFailed.value = false
    try {
      const page = await listAudit(api, toRequest(filters.value), { cursor, limit: pageSize })
      if (mine !== read) return
      entries.value = [...entries.value, ...page.items]
      nextCursor.value = page.nextCursor
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== read) return
      fail(failure)
      loadMoreFailed.value = true
    } finally {
      if (mine === read) loadingMore.value = false
    }
  }

  /** retry is "Tentar de novo": the page that failed, not the whole list from the start. */
  async function retry(): Promise<void> {
    if (loadMoreFailed.value) await loadMore()
    else await reload()
  }

  return { entries, filters, team, loading, loadingMore, error, dateError, loaded, hasMore, activeFilters, open, apply, reload, loadMore, retry }
})
