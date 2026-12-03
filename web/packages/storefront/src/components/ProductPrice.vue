<script setup lang="ts">
/**
 * ProductPrice is the price of one product on a card or the kit page, under
 * the owner's "Exibição de preços" (ADR 0037): the price in ink and bold, or
 * "Preço sob consulta" with "Consultar produto" (a `wa.me` link, opened in a
 * new tab) or, with no number to ask, the words "Consulte a loja pelos
 * contatos desta página."; "Preço na revisão do pedido" when the owner hides
 * prices; "Preço indisponível" for a product with none. It never shows
 * "R$ 0,00" and never adds up anything: the amount is the server's.
 * The card line is the server's too: "ou 3x de R$ 100,00 sem juros" when the
 * store pays the interest, "ou até 12x no cartão" when the client does.
 * `prefix` is a word before the price ("Kit:").
 */
import type { CatalogDisplay } from '@encomendo/api'
import { IconBrandWhatsapp } from '@tabler/icons-vue'
import { computed } from 'vue'

import { formatMoney } from '../format'
import { priceLines, type PricedProduct } from '../priceDisplay'

const props = defineProps<{
  product: PricedProduct
  /** name is the product's name, so "Consultar produto" says which one. */
  name: string
  /** display is the owner's choice; left out, the defaults (the price, all on). */
  display?: CatalogDisplay
  prefix?: string
}>()

const view = computed(() => priceLines(props.product, props.display))
</script>

<template>
  <div class="product-price">
    <template v-if="view.state === 'price'">
      <template
        v-for="line in view.lines"
        :key="line.kind"
      >
        <p
          v-if="line.kind === 'cash'"
          class="product-price__line enc-number"
        >
          <template v-if="prefix">
            {{ prefix }}
          </template>
          {{ formatMoney(line.money) }}
        </p>
        <p
          v-else
          class="product-price__card enc-number"
        >
          <template v-if="line.installment">
            ou {{ line.count }}x de {{ formatMoney(line.installment) }} sem juros
          </template>
          <template v-else>
            ou até {{ line.count }}x no cartão
          </template>
        </p>
      </template>
    </template>
    <template v-else-if="view.state === 'on_request'">
      <p class="product-price__words">
        Preço sob consulta
      </p>
      <a
        v-if="view.inquiryUrl"
        class="product-price__inquiry"
        :href="view.inquiryUrl"
        target="_blank"
        rel="noopener noreferrer"
        :aria-label="`Consultar produto ${name} (abre em nova aba)`"
      >
        <IconBrandWhatsapp
          :size="20"
          aria-hidden="true"
        />
        Consultar produto
      </a>
      <p
        v-else
        class="product-price__hint"
      >
        Consulte a loja pelos contatos desta página.
      </p>
    </template>
    <p
      v-else-if="view.state === 'hidden'"
      class="product-price__words"
    >
      Preço na revisão do pedido
    </p>
    <p
      v-else
      class="product-price__words"
    >
      Preço indisponível
    </p>
  </div>
</template>

<style scoped>
.product-price {
  display: grid;
  gap: 4px;
  min-width: 0;
}
.product-price p {
  margin: 0;
}
.product-price__words {
  font-size: var(--enc-body-size, 16px);
  font-weight: 600;
}
.product-price__card {
  font-weight: 400;
  color: var(--enc-ink-secondary);
  font-size: 14px;
}
.product-price__hint {
  color: var(--enc-ink-secondary);
  font-size: 14px;
}
.product-price__inquiry {
  display: inline-flex;
  align-items: center;
  justify-self: start;
  gap: 8px;
  min-height: var(--enc-control-height, 48px);
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
</style>
