export { default as ActionMenu } from './components/ActionMenu.vue'
export { default as AwaitingPaymentBadge } from './components/AwaitingPaymentBadge.vue'
export { default as BaseButton } from './components/BaseButton.vue'
export { default as BaseDialog } from './components/BaseDialog.vue'
export { default as BaseInput } from './components/BaseInput.vue'
export { default as BaseSelect } from './components/BaseSelect.vue'
export { default as DocumentField } from './components/DocumentField.vue'
export type { SelectOption } from './components/BaseSelect.vue'
export { default as PageHeader } from './components/PageHeader.vue'
export { default as PageSection } from './components/PageSection.vue'
export { default as PageToolbar } from './components/PageToolbar.vue'
export { default as StatusBadge } from './components/StatusBadge.vue'
export { default as SuspendedBadge } from './components/SuspendedBadge.vue'
export {
  documentCharacters,
  documentDraftOf,
  documentError,
  documentInput,
  documentKindName,
  documentLine,
  emptyDocument,
  formatDocument,
  isValidCnpj,
  isValidCpf,
  isValidDocument,
  maskCnpj,
  maskCpf,
  maskDocument,
} from './document'
export type { DocumentDraft, DocumentKind } from './document'
export { trapTab } from './focusTrap'
export { useHoldSheet, useSheetOpen } from './sheetOpen'
export { phoneMaxWidth, phoneQuery, useIsPhone, useMediaQuery } from './responsive'
export { isPhase, phases, toneForPhase } from './phase'
export type { Phase, StatusTone } from './phase'

// Tabler outline icons, re-exported so apps use the one icon set without depending on it directly.
export { IconArchive, IconArrowDown, IconArrowUp, IconArrowsExchange, IconBrandWhatsapp, IconCamera, IconCheck, IconChevronDown, IconMenu2, IconPlus, IconX } from '@tabler/icons-vue'
// Icons for the assignment and page-address controls of the admin's Produção and Página da loja.
export { IconCopy, IconExternalLink, IconUserMinus, IconUserPlus, IconWorldOff } from '@tabler/icons-vue'
// Alert icons for "Pode atrasar" and "Atrasada" (AlertBadge in the admin's Pedidos).
export { IconAlertTriangle, IconClockExclamation } from '@tabler/icons-vue'
// Icons for the admin's bottom navigation bar on phones: Hoje, Pedidos, Compras and Mais.
export { IconClipboardList, IconDots, IconHome2, IconShoppingCart } from '@tabler/icons-vue'
// Icons for the admin's side menu (v2), one per entry, always beside its word.
export { IconBox, IconBuildingStore, IconBuildingWarehouse, IconCash, IconHistory, IconPackageImport, IconSettings, IconSpeakerphone, IconTool, IconUserSearch, IconUsers, IconUsersGroup } from '@tabler/icons-vue'
// The truck on the order's promoted "Informar código de rastreio" (v2).
export { IconTruckDelivery } from '@tabler/icons-vue'
// Icons for the admin's online payment states (ADR 0039): the Asaas account's state and a Cobrança's state, always beside their word.
export { IconBan, IconCircleCheck, IconCircleX, IconClock, IconFileUpload, IconReceiptRefund, IconUnlink } from '@tabler/icons-vue'
// Icons for the admin's Anúncios statuses (ADR 0043): Rascunho, Pausado, Ativo and Encerrado, always beside their word.
export { IconAlertCircle, IconFlag, IconPencil, IconPlayerPause, IconPlayerPlay } from '@tabler/icons-vue'
// Icons for Configurações › Plano (ADR 0049): the menu entry of an unpaid store and the state of a Fatura, always beside their word.
export { IconCreditCard, IconReceipt2 } from '@tabler/icons-vue'
// Icon for the admin's Interessados status "Em conversa" (ADR 0043), always beside its word.
export { IconMessageCircle } from '@tabler/icons-vue'
