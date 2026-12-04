import type { MetaAssets, MetaConnection } from '@encomendo/api'

// Fixtures the Anúncios specs share: what GET …/ads/meta/connection and
// …/ads/meta/assets answer, written out as the API would send them.

/** assets is what Meta offers: two Pages, an ad account in reais and one in dollars, and a dataset. */
export const assets: MetaAssets = {
  pages: [
    { id: '1001', name: 'Alta RPM Acessórios' },
    { id: '1002', name: 'Alta RPM Oficina' },
  ],
  adAccounts: [
    { id: 'act_55', name: 'Conta Alta RPM', currency: 'BRL' },
    { id: 'act_77', name: 'Conta Internacional', currency: 'USD' },
  ],
  datasets: [{ id: '9001', name: 'Dataset Alta RPM' }],
}

/** connectedMeta is a connection whose three choices were made. */
export const connectedMeta: MetaConnection = {
  state: 'connected',
  page: assets.pages[0],
  adAccount: assets.adAccounts[0],
  dataset: assets.datasets[0],
  connectedAt: '2026-12-04T15:00:00Z',
}
