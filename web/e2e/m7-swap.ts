import type { Api } from './support'

/** SwapKit names what seedSwapKit made. */
export interface SwapKit {
  kit: string
  /** swappable is the kit item the client may replace, and instead is its alternative. */
  swappable: string
  instead: string
  /** option is the required option of the other kit item, and choice its dearer choice (+ R$ 30,00, + 2 days). */
  option: string
  choice: string
}

/**
 * seedSwapKit makes a published kit whose first item may be swapped for an
 * alternative that costs R$ 60,00 more and whose second item has a required
 * option with a choice that adds R$ 30,00 and 2 days; swapping loses the
 * kit's discount. The server prices all of it: the store page only shows.
 */
export async function seedSwapKit(api: Api): Promise<SwapKit> {
  const supplier = await api.send<{ id: string }>('POST', '/api/v1/admin/suppliers', { name: 'Bancos do Norte', whatsappPhone: '5511987654321' })
  const item = async (name: string, priceCents: number, options: unknown[] = []): Promise<string> =>
    (
      await api.send<{ id: string }>('POST', '/api/v1/admin/catalog/items', {
        name,
        description: '',
        categoryId: null,
        sourcingMode: 'to_order',
        priceCents,
        mainSupplier: { supplierId: supplier.id, leadDays: 4, costCents: Math.round(priceCents / 2) },
        attributeValueIds: [],
        options,
        published: true,
      })
    ).id
  const seat = await item('Banco Touring', 70000)
  const sport = await item('Banco Sport', 76000)
  const grip = await item('Manopla', 15000, [
    {
      name: 'Cor da costura',
      required: true,
      splitsStock: false,
      choices: [
        { label: 'Preta', extraPriceCents: 0, extraDays: 0 },
        { label: 'Vermelha', extraPriceCents: 3000, extraDays: 2 },
      ],
    },
  ])
  await api.send('POST', '/api/v1/admin/catalog/kits', {
    name: 'Kit Touring',
    description: '',
    priceCents: 80000,
    swapDiscount: 'lose',
    assemblyDays: null,
    safetyMarginDays: null,
    items: [
      { itemId: seat, quantity: 1, swappable: true, alternativeItemIds: [sport] },
      { itemId: grip, quantity: 1, swappable: false, alternativeItemIds: [] },
    ],
    attributeValueIds: [],
    published: true,
  })
  return { kit: 'Kit Touring', swappable: 'Banco Touring', instead: 'Banco Sport', option: 'Cor da costura', choice: 'Vermelha' }
}
