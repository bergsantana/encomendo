import { ApiError, type ClientProfile, type ClientSession, claimStoreOrder, deleteClientAccount, logoutClient } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api, clientSession } from '../api'
import { takeClaimIntent } from '../features/tracking/claimIntent'
import { storeErrorMessage } from '../errors'

/** ClaimOutcome is how "Adicionar às minhas encomendas" ended, with the sentence the client reads. */
export interface ClaimOutcome {
  /** ok is true when the order is in this account now (just added, or already there). */
  ok: boolean
  message: string
}

const claimMessages = {
  claimed: 'Pedido adicionado às suas encomendas.',
  already_yours: 'Este pedido já está nas suas encomendas.',
  claimed_by_other: 'Este pedido já está em outra conta. Se foi engano, fale com a loja.',
  tracking_not_found: 'Este link não vale mais. Peça o link novo à loja.',
  unauthenticated: 'Sua sessão acabou. Entre de novo para adicionar o pedido.',
}

/**
 * useClientStore is the signed-in client of this page. The session itself
 * lives in the one `clientSession` holder (memory only, ADR 0033); this store
 * mirrors it so screens react to it, restores it on load and runs the calls
 * every client screen shares: sign in, "Sair" and claiming an order.
 */
export const useClientStore = defineStore('client', () => {
  const session = shallowRef<ClientSession | null>(clientSession.current())
  const profile = shallowRef<ClientProfile | null>(session.value?.account ?? null)
  /** restored is true once the refresh at load has answered, whatever it said. */
  const restored = ref(false)
  /** restoreFailed says the refresh could not be asked (offline, 5xx): the client may still have a session. */
  const restoreFailed = ref(false)
  let pending: Promise<void> | null = null

  const signedIn = computed(() => session.value !== null)
  const emails = computed(() => profile.value?.emails ?? [])

  /** sync copies what the holder has, after a call that may have refreshed or dropped the session. */
  function sync(): void {
    const current = clientSession.current()
    session.value = current
    if (current === null) profile.value = null
    else if (profile.value?.id !== current.account.id) profile.value = current.account
  }

  /**
   * ensureRestored signs the client back in from the refresh cookie, once.
   * It never rejects: any failure leaves the visitor anonymous, and
   * ordering and tracking never wait on it.
   */
  function ensureRestored(): Promise<void> {
    pending ??= clientSession
      .restore()
      .then(() => {
        restoreFailed.value = false
      })
      .catch(() => {
        restoreFailed.value = true
      })
      .finally(() => {
        sync()
        restored.value = true
      })
    return pending
  }

  /** retryRestore asks again after a failure to ask. */
  function retryRestore(): Promise<void> {
    pending = null
    restored.value = false
    return ensureRestored()
  }

  /** signIn keeps the session a code or Google sign-in returned. */
  function signIn(next: ClientSession): void {
    clientSession.set(next)
    restored.value = true
    sync()
  }

  /** setProfile keeps the account after a rename. */
  function setProfile(next: ClientProfile): void {
    profile.value = next
  }

  /**
   * signOut ends the session on the server and drops it here. It returns an
   * error sentence when the server could not be reached: the cookie would
   * still be alive, so the client must not be told they left.
   */
  async function signOut(): Promise<string | null> {
    try {
      await logoutClient(api, clientSession.current()?.accessToken ?? null)
    } catch (error) {
      return error instanceof ApiError ? storeErrorMessage(error) : 'Não foi possível sair agora. Tente de novo.'
    }
    clientSession.clear()
    sync()
    return null
  }

  /**
   * deleteAccount is "Excluir minha conta": the server ends every session of
   * the account and unlinks its orders (they stay in their stores), then this
   * page drops the session too. It returns an error sentence when the account
   * was not deleted, for the dialog to show; the client stays signed in then.
   */
  async function deleteAccount(): Promise<string | null> {
    try {
      await deleteClientAccount(api)
    } catch {
      // A refused refresh may have dropped the session meanwhile: the holder says.
      sync()
      return 'Não foi possível excluir a conta. Tente de novo.'
    }
    clientSession.clear()
    sync()
    return null
  }

  /**
   * claimOrder adds the order of a tracking token to the signed-in account.
   * The token is only ever sent to the claim route; it is never kept.
   */
  async function claimOrder(token: string): Promise<ClaimOutcome> {
    try {
      const done = await claimStoreOrder(api, token)
      return { ok: true, message: claimMessages[done.result] }
    } catch (error) {
      sync()
      if (!(error instanceof ApiError)) return { ok: false, message: 'Não foi possível adicionar o pedido. Tente de novo.' }
      return { ok: false, message: storeErrorMessage(error, claimMessages) }
    }
  }

  /**
   * claimAfterSignIn adds the order of `token` when the client came back from
   * Entrar to do exactly that: only a claim intent written for `path` (this
   * page) and still good counts, and it is used up. It returns null when
   * there was no such intent or the client is not signed in. It never reads a
   * `volta`.
   */
  async function claimAfterSignIn(token: string, slug: string, path: string): Promise<ClaimOutcome | null> {
    if (!takeClaimIntent(slug, path)) return null
    await ensureRestored()
    return signedIn.value ? claimOrder(token) : null
  }

  return { session, profile, restored, restoreFailed, signedIn, emails, sync, ensureRestored, retryRestore, signIn, setProfile, signOut, deleteAccount, claimOrder, claimAfterSignIn }
})
