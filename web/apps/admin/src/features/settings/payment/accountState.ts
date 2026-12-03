import { IconCircleCheck, IconCircleX, IconClock, IconFileUpload } from '@encomendo/ui'
import type { PaymentAccountState } from '@encomendo/api'
import type { Component } from 'vue'

/** AccountStateView is how the Asaas account's state reads: the word, its icon and the tone of its tag. */
export interface AccountStateView {
  label: string
  icon: Component
  tone: 'ready' | 'waiting' | 'alert' | 'planned'
}

/**
 * accountStateView words the account's state as the design document does, in
 * icon and word. The state itself is Asaas's (read by the API); a state the
 * screen does not know yet reads as the server wrote it.
 */
export function accountStateView(state: PaymentAccountState): AccountStateView {
  switch (state) {
    case 'awaiting_documents':
      return { label: 'Envie os documentos', icon: IconFileUpload, tone: 'waiting' }
    case 'under_review':
      return { label: 'Em análise', icon: IconClock, tone: 'planned' }
    case 'approved':
      return { label: 'Aprovada', icon: IconCircleCheck, tone: 'ready' }
    case 'rejected':
      return { label: 'Recusada', icon: IconCircleX, tone: 'alert' }
  }
}
