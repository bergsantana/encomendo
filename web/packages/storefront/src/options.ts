import type { StoreOption } from '@encomendo/api'

/** OptionPick is one chosen choice: which catalog item, which option, which choice. It is what the order lines send as `options`. */
export interface OptionPick {
  itemId: string
  optionId: string
  choiceId: string
}

/**
 * missingOptions lists the required options of one item that have no choice
 * yet, in the order the item lists them. The button "Adicionar" waits for the
 * list to be empty ("Escolha {opção}.").
 */
export function missingOptions(itemId: string, options: readonly StoreOption[], picks: readonly OptionPick[]): StoreOption[] {
  return options.filter((option) => option.required && !picks.some((pick) => pick.itemId === itemId && pick.optionId === option.id))
}
