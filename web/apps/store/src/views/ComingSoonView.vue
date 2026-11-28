<script setup lang="ts">
/**
 * ComingSoonView holds the place of the screens step 7.17 builds: the
 * tracking page, Entrar and Minhas encomendas. The router already has their
 * routes, so 7.17 only swaps this view for the real one.
 */
import { useRoute } from 'vue-router'

const route = useRoute()
</script>

<template>
  <main class="soon">
    <h1>{{ route.meta.title }}</h1>
    <p>Em breve.</p>
  </main>
</template>

<style scoped>
.soon {
  padding: 24px 16px;
}
</style>
