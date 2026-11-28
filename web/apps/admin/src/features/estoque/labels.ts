import type { AdjustReason, MovementKind, StockChoice, StockItem, StockMovement, StockReview } from '@encomendo/api'

/*
 * The words of Estoque, as docs/product/design-document.md writes them
 * ("Milestone 6 screens", Estoque and Contagem). A sentence the document does
 * not give is marked "not in the design document" and worded in its style.
 */

/** conflictMessage is what an edit to an item de estoque that someone else changed first says; "Recarregar" goes with it. */
export const conflictMessage = 'Outra pessoa alterou este item de estoque. Recarregue para ver a versão atual.'

/** stockOffMessage is the screen of a store that turned Estoque off while the screen was open (`stock_disabled`); "Ir para Hoje" goes with it. */
export const stockOffMessage = 'O Estoque está desligado nesta loja.'

/** loadingMessage is shown while the stock is read. */
export const loadingMessage = 'Carregando o estoque…'

/** emptyMessage is the list of a store with nothing in stock yet. */
export const emptyMessage = 'Nenhum item em estoque ainda. Use Entrada para registrar o que você tem.'

/** noMatchMessage is a search, or the "Estoque baixo" filter, with nothing in it. */
export const noMatchMessage = 'Nenhum item encontrado.'

/** noMovementsMessage is the "Movimentos" of an item that has none. */
export const noMovementsMessage = 'Nenhum movimento ainda.'

/** noMainSupplierMessage is the refusal of "Repor estoque" for an item with no main supplier (`no_main_supplier`). */
export const noMainSupplierMessage = 'Este item não tem fornecedor principal. Escolha um no Catálogo.'

/** quantityMessage asks for a quantity of "Entrada" or "Repor estoque" that is a whole number above zero. */
export const quantityMessage = 'Informe uma quantidade maior que zero.'

/** reasonMessage asks for the "Motivo" of an adjustment. */
export const reasonMessage = 'Escolha o motivo.'

/** sameQuantityMessage refuses an adjustment to the quantity the item already has. */
export const sameQuantityMessage = 'A quantidade é a mesma de agora.'

/** minimumSaved is the notice after "Estoque mínimo". */
export const minimumSaved = 'Mínimo salvo.'

/** restockPendingMessage is the refusal of a second "Repor estoque" (`restock_pending`); not in the design document. */
export const restockPendingMessage = 'Este item já tem uma reposição em Compras. Remova-a ou espere a compra para repor de novo.'

/** notEnoughStockMessage is the refusal of a call that would take more than is on hand (`not_enough_stock`); not in the design document. */
export const notEnoughStockMessage = 'Não há essa quantidade em estoque. Recarregue para ver a quantidade atual.'

/** wholeNumberMessage is a quantity typed as something other than a whole number from 0 to 1000000; not in the design document. */
export const wholeNumberMessage = 'Use um número inteiro de 0 a 1000000.'

/** chooseItemMessage asks "Entrada" for the item first; not in the design document. */
export const chooseItemMessage = 'Escolha o item.'

/** maxQuantityMessage refuses an entry or a restock of more than 9999 units at once; not in the design document. */
export const maxQuantityMessage = 'Use no máximo 9999 unidades por vez.'

/** chooseOption asks for one choice of an option that splits the stock: "Escolha Tamanho." */
export function chooseOption(optionName: string): string {
  return `Escolha ${optionName}.`
}

/** belowReservedMessage refuses an adjusted quantity under what paid orders hold. */
export function belowReservedMessage(reserved: number): string {
  return `A quantidade não pode ficar abaixo do reservado (${reserved}).`
}

/** choicesText writes the choices of a variation under its name: "Tamanho: M · Cor: Azul", or '' for an item with none. */
export function choicesText(choices: readonly StockChoice[]): string {
  return choices.map((choice) => `${choice.name}: ${choice.label}`).join(' · ')
}

/** stockName is an item de estoque as a sentence names it: "Camiseta · Tamanho: M · Cor: Azul". */
export function stockName(item: Pick<StockItem, 'name' | 'choices'>): string {
  const choices = choicesText(item.choices)
  return choices === '' ? item.name : `${item.name} · ${choices}`
}

/** entryDone is the notice after "Registrar entrada". */
export function entryDone(quantity: number, name: string): string {
  return `Entrada registrada: ${quantity}× ${name}.`
}

/** adjustDone is the notice after "Salvar ajuste". */
export function adjustDone(name: string, onHand: number): string {
  return `Estoque ajustado: ${name} agora tem ${onHand}.`
}

/** restockDone is the notice after "Adicionar a Compras"; "Ver em Compras" goes with it. */
export function restockDone(quantity: number, name: string): string {
  return `${quantity}× ${name} adicionado a Compras.`
}

/** restockHint is the hint of "Repor estoque": where the line goes. */
export function restockHint(supplierName: string): string {
  return `Entra em Compras para ${supplierName}.`
}

/** reasonLabels are the "Motivo" choices of an adjustment, in the order the document lists them. */
export const reasonOptions: readonly { value: AdjustReason; label: string }[] = [
  { value: 'count', label: 'Contagem' },
  { value: 'loss', label: 'Perda' },
  { value: 'damage', label: 'Avaria' },
  { value: 'correction', label: 'Correção' },
]

/** reasonLabel is the word of an adjustment's reason. */
export function reasonLabel(reason: AdjustReason): string {
  return reasonOptions.find((option) => option.value === reason)?.label ?? reason
}

/** movementName is the "Movimento" column: "Entrada", "Recebido (C-0012)", "Ajuste: Perda", "Usado no pedido P-0231", "Com defeito no pedido P-0231". */
export function movementName(movement: Pick<StockMovement, 'kind' | 'reason' | 'ref'>): string {
  const labels: Record<MovementKind, string> = {
    entry: 'Entrada',
    receipt: movement.ref === undefined ? 'Recebido' : `Recebido (${movement.ref})`,
    adjustment: movement.reason === undefined ? 'Ajuste' : `Ajuste: ${reasonLabel(movement.reason)}`,
    consumption: movement.ref === undefined ? 'Usado no pedido' : `Usado no pedido ${movement.ref}`,
    write_off: movement.ref === undefined ? 'Com defeito no pedido' : `Com defeito no pedido ${movement.ref}`,
  }
  return labels[movement.kind]
}

/** signedQuantity shows a movement's quantity as the document does: "+3", "−1" (a real minus sign). */
export function signedQuantity(quantity: number): string {
  return quantity < 0 ? `−${Math.abs(quantity)}` : `+${quantity}`
}

/** reviewText is one line of "Revise o estoque". Only the first is worded in the design document; the other two follow it. */
export function reviewText(review: StockReview): string {
  const name = stockName(review.stockItem)
  if (review.reason === 'options_changed') return `${name}: as opções que separam o estoque mudaram. Ajuste esta contagem para zero e registre de novo nas variações certas.`
  if (review.reason === 'archived') return `${name}: este item foi arquivado no Catálogo. Ajuste esta contagem para zero ou restaure o item.`
  return `${name}: este item não é mais de Estoque no Catálogo. Ajuste esta contagem para zero.`
}

/** diffsText is the count of differences on "Salvar contagem": "1 diferença", "3 diferenças". */
export function diffsText(count: number): string {
  return count === 1 ? '1 diferença' : `${count} diferenças`
}

/** noDiffsMessage is the Contagem with nothing to save. */
export const noDiffsMessage = 'Nenhuma diferença para salvar.'

/** countHint is the line above Contagem. */
export const countHint = 'Conte o que está na prateleira. Só as diferenças viram ajustes.'

/** countDone is the notice after "Salvar contagem". */
export function countDone(adjusted: number): string {
  return adjusted === 1 ? 'Contagem salva: 1 item ajustado.' : `Contagem salva: ${adjusted} itens ajustados.`
}

/** stockMovedMessage is a row of Contagem whose item moved while it was counted (`stock_moved`). */
export function stockMovedMessage(name: string): string {
  return `O estoque de ${name} mudou durante a contagem. Confira de novo.`
}

/** countBelowReservedMessage is a row counted under what paid orders hold. */
export function countBelowReservedMessage(name: string, reserved: number): string {
  return `${name} tem ${reserved} reservado para pedidos. Confira a contagem.`
}
