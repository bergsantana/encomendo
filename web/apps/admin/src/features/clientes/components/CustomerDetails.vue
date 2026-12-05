<script setup lang="ts">
/**
 * CustomerDetails is the customer as labelled lines, for the roles that may
 * read customers but not change them (`customer:write`): the contact lines
 * first (name, WhatsApp, document, e-mail, addresses), the notes last. The CPF or CNPJ shows
 * as the API gave it: whole with `customer:document`, masked otherwise; nothing
 * for a customer who has none yet (ADR 0042).
 */
import type { Address, Customer } from '@encomendo/api'
import { documentLine } from '@encomendo/ui'

import { formatWhatsapp } from '../../../phone'

defineProps<{
  customer: Customer
}>()

/** oneLine writes an address the way a person would on an envelope. */
function oneLine(address: Address): string {
  const street = [address.street, address.number].filter((part) => part !== '').join(', ')
  const place = [address.complement, address.district].filter((part) => part !== '').join(' · ')
  const city = `${address.city} - ${address.state}`
  return [street, place, city, `CEP ${address.cep}`].filter((part) => part !== '').join(' · ')
}
</script>

<template>
  <dl class="details">
    <div>
      <dt>Nome</dt>
      <dd>{{ customer.name }}</dd>
    </div>
    <div>
      <dt>WhatsApp</dt>
      <dd>{{ formatWhatsapp(customer.phone) }}</dd>
    </div>
    <div v-if="customer.document">
      <dt>Documento</dt>
      <dd>{{ documentLine(customer.document) }}</dd>
    </div>
    <div>
      <dt>E-mail</dt>
      <dd>{{ customer.email ?? '—' }}</dd>
    </div>
    <div>
      <dt>Endereços</dt>
      <dd v-if="customer.addresses.length === 0">
        —
      </dd>
      <dd
        v-for="address in customer.addresses"
        v-else
        :key="address.id"
      >
        <strong>{{ address.label }}</strong>: {{ oneLine(address) }}
      </dd>
    </div>
    <div>
      <dt>Observações</dt>
      <dd class="notes">
        {{ customer.notes === '' ? '—' : customer.notes }}
      </dd>
    </div>
  </dl>
</template>

<style scoped>
.details {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin: 0;
}
dt {
  font-weight: 600;
}
dd {
  margin: 0;
}
.notes {
  white-space: pre-wrap;
}
</style>
