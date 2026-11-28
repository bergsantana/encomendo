<script setup lang="ts">
/**
 * StoreMenu is what the header's menu button opens: "Acompanhar pedido"
 * (when the box is on), "Minhas encomendas" and "Sobre a loja". Each entry is
 * at least 48 px tall. "Fechar menu" is there for a phone, which has no Escape.
 */
defineProps<{
  /** tracking says the store turned the "Acompanhar pedido" box on. */
  tracking: boolean
}>()

defineEmits<{ close: [] }>()
</script>

<template>
  <nav
    class="menu"
    aria-label="Menu da loja"
  >
    <ul class="menu__list">
      <li v-if="tracking">
        <RouterLink
          :to="{ name: 'home', hash: '#acompanhar' }"
          @click="$emit('close')"
        >
          Acompanhar pedido
        </RouterLink>
      </li>
      <li>
        <RouterLink
          :to="{ name: 'minhas-encomendas' }"
          @click="$emit('close')"
        >
          Minhas encomendas
        </RouterLink>
      </li>
      <li>
        <RouterLink
          :to="{ name: 'home', hash: '#sobre' }"
          @click="$emit('close')"
        >
          Sobre a loja
        </RouterLink>
      </li>
      <li>
        <button
          type="button"
          @click="$emit('close')"
        >
          Fechar menu
        </button>
      </li>
    </ul>
  </nav>
</template>

<style scoped>
.menu {
  border-bottom: 1px solid var(--enc-hairline);
  background: var(--enc-surface);
}
.menu__list {
  display: flex;
  flex-direction: column;
  margin: 0 auto;
  padding: 0;
  max-width: 720px;
  list-style: none;
}
.menu__list a,
.menu__list button {
  display: flex;
  align-items: center;
  box-sizing: border-box;
  width: 100%;
  min-height: var(--enc-control-height);
  padding: 0 16px;
  border: 0;
  background: none;
  color: var(--enc-ink);
  font: inherit;
  text-align: left;
  text-decoration: none;
  cursor: pointer;
}
</style>
