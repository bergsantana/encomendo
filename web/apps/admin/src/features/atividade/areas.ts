import type { AuditArea } from '@encomendo/api'

/**
 * areaLabels are the names of the areas as the "Área" filter and the tag on
 * an entry say them (docs/product/design-document.md, "Atividade"). Product
 * wording, the same in every store and niche.
 */
export const areaLabels: Record<AuditArea, string> = {
  pedidos: 'Pedidos',
  clientes: 'Clientes',
  catalogo: 'Catálogo',
  fornecedores: 'Fornecedores',
  compras: 'Compras',
  estoque: 'Estoque',
  producao: 'Produção',
  pagina_da_loja: 'Página da loja',
  anuncios: 'Anúncios',
  equipe: 'Equipe',
  configuracoes: 'Configurações',
}

/** areaOrder is the order of the "Área" filter after "Todas". */
export const areaOrder: readonly AuditArea[] = [
  'pedidos',
  'clientes',
  'catalogo',
  'fornecedores',
  'compras',
  'estoque',
  'producao',
  'pagina_da_loja',
  'anuncios',
  'equipe',
  'configuracoes',
]
