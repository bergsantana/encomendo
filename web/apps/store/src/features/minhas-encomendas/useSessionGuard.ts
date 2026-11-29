import { watch } from 'vue'
import { useRouter } from 'vue-router'

import { useClientStore } from '../../stores/client'

/**
 * useSessionGuard sends the client to Entrar (and back to `volta`) when the
 * session ends while a screen of Minhas encomendas is open without the client
 * asking: a refresh that was refused, a session revoked elsewhere. It stays
 * quiet while `leaving` is true, which "Sair" sets, because that screen says
 * "Você saiu da sua conta." instead. It also stays quiet when the session
 * could not be asked about (offline): the screen offers "Tentar de novo".
 */
export function useSessionGuard(volta: () => string, leaving: () => boolean = () => false): void {
  const client = useClientStore()
  const router = useRouter()
  watch(
    () => client.signedIn,
    (signedIn) => {
      if (signedIn || leaving() || client.restoreFailed) return
      void router.replace({ name: 'entrar', query: { volta: volta() } })
    },
  )
}
