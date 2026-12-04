<script setup lang="ts">
/**
 * ConsentBar is the measuring notice of a store that measures its Meta ads
 * (ADR 0043, phase 4; design document, "Medição de pedidos"). It is a bar fixed
 * at the bottom of the screen, above the cart bar, that never blocks the page:
 * the client may browse and order without answering, and no answer counts as
 * "Recusar". "Recusar" and "Aceitar" are the same size and weight, "Recusar"
 * first, so refusing is as easy as accepting. Focus is not trapped and not
 * taken; the bar sits right after the header, so it is the first stop for the
 * keyboard, and only "Preferências de privacidade" moves focus to it.
 *
 * The answer is remembered in the browser for 6 months (a new text version asks
 * again; see `consent.ts`). The words are pending the lawyer's review: changing
 * one needs `noticeVersion` raised and a new review.
 *
 * It shows while the answer is missing, and when the visitor chose "Preferências
 * de privacidade" (with the choice made), and for a few seconds after an answer
 * ("Preferência salva."). `quiet` keeps it away from the notice, tracking,
 * Pedido feito, Entrar and Minhas encomendas, unless the visitor asked for it.
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'

import { useMeasurementStore } from './store'

const props = defineProps<{
  /** quiet says the screen is one where the notice never opens by itself. */
  quiet: boolean
  /** bottom is the room under the bar, in pixels: the cart bar's height. */
  bottom: number
}>()

const emit = defineEmits<{
  /** height is the bar's own height in pixels, 0 when it is not drawn, so the page leaves room at its end. */
  height: [pixels: number]
}>()

const measurement = useMeasurementStore()
const bar = ref<HTMLElement | null>(null)
const heading = ref<HTMLElement | null>(null)
const closeSaved = ref<HTMLElement | null>(null)
let observer: ResizeObserver | undefined

const open = computed(() => measurement.changing || measurement.saved || (measurement.asking && !props.quiet))
const choice = computed(() =>
  measurement.answer === 'accepted' ? 'Você aceitou a medição dos anúncios.' : measurement.answer === 'refused' ? 'Você recusou a medição dos anúncios.' : null,
)

onMounted(() => {
  // jsdom has no ResizeObserver: the page then leaves no extra room.
  if (typeof ResizeObserver === 'undefined') return
  observer = new ResizeObserver(() => emit('height', bar.value?.offsetHeight ?? 0))
  watch(bar, (element, previous) => {
    if (previous) observer?.unobserve(previous)
    if (element) observer?.observe(element)
    else emit('height', 0)
  }, { immediate: true, flush: 'post' })
})
onBeforeUnmount(() => {
  observer?.disconnect()
  emit('height', 0)
})

// The answered button goes away with the bar's text: focus moves on to "Fechar", so a keyboard or a screen reader keeps its place.
watch(
  () => measurement.saved,
  async (saved) => {
    if (!saved) return
    await nextTick()
    closeSaved.value?.focus()
  },
)

// Asking for the preferences is the visitor's own move, so focus follows it to the bar.
watch(
  () => measurement.changing,
  async (changing) => {
    if (!changing) return
    await nextTick()
    heading.value?.focus()
  },
)
</script>

<template>
  <section
    v-if="open"
    ref="bar"
    class="consent"
    :style="{ bottom: `${bottom}px` }"
    aria-labelledby="consent-title"
  >
    <template v-if="measurement.saved">
      <p
        id="consent-title"
        class="consent__saved"
        role="status"
      >
        Preferência salva.
      </p>
      <button
        ref="closeSaved"
        type="button"
        class="consent__button"
        @click="measurement.dismiss()"
      >
        Fechar
      </button>
    </template>
    <template v-else>
      <h2
        id="consent-title"
        ref="heading"
        class="consent__title"
        tabindex="-1"
      >
        Medição dos anúncios
      </h2>
      <p
        v-if="choice"
        class="consent__choice"
      >
        {{ choice }}
      </p>
      <p class="consent__text">
        Usamos dados da sua visita e do seu pedido para medir os anúncios desta loja no Facebook e no Instagram. Só enviamos à Meta se você aceitar: o valor do pedido, o seu e-mail e telefone em código e de qual anúncio você veio. Nunca o seu CPF ou CNPJ, o seu endereço ou os itens do pedido.
        <RouterLink
          class="consent__more"
          :to="{ name: 'privacidade', hash: '#medicao' }"
        >
          Saiba mais
        </RouterLink>
      </p>
      <div class="consent__buttons">
        <button
          type="button"
          class="consent__button"
          @click="measurement.refuse()"
        >
          Recusar
        </button>
        <button
          type="button"
          class="consent__button"
          @click="measurement.accept()"
        >
          Aceitar
        </button>
      </div>
      <button
        v-if="measurement.changing"
        type="button"
        class="consent__close"
        @click="measurement.dismiss()"
      >
        Fechar
      </button>
    </template>
  </section>
</template>

<style scoped>
/* A bar at the foot of the screen; it never covers the whole page and the page stays usable behind it. */
.consent {
  position: fixed;
  inset-inline: 0;
  z-index: 6;
  box-sizing: border-box;
  display: grid;
  gap: 8px;
  max-height: 40dvh;
  overflow-y: auto;
  padding: 12px 16px;
  border-top: 1px solid var(--enc-hairline);
  background: var(--enc-surface);
  color: var(--enc-ink);
}
.consent__title,
.consent__choice,
.consent__text,
.consent__saved {
  margin: 0;
}
.consent__title {
  font-size: 1rem;
}
.consent__title:focus {
  outline: none;
}
.consent__choice {
  font-weight: 600;
}
.consent__text {
  font-size: 0.9375rem;
  overflow-wrap: anywhere;
}
.consent__more {
  display: inline-flex;
  align-items: center;
  min-height: 48px;
  color: var(--enc-ink);
}
.consent__buttons {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}
/* Recusar and Aceitar share this one style: the same size, the same weight. */
.consent__button {
  min-height: 48px;
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.consent__close {
  justify-self: start;
  min-height: 48px;
  padding: 0;
  border: 0;
  background: none;
  color: var(--enc-ink);
  font: inherit;
  text-decoration: underline;
  cursor: pointer;
}
@media (min-width: 641px) {
  .consent {
    grid-template-columns: minmax(0, 1fr) auto;
    column-gap: 24px;
    align-items: center;
    padding-inline: max(16px, calc((100% - 1200px) / 2));
  }
  .consent__title,
  .consent__choice,
  .consent__text,
  .consent__close {
    grid-column: 1;
  }
  .consent__buttons {
    grid-column: 2;
    grid-row: 1 / span 3;
    grid-template-columns: repeat(2, 140px);
  }
}
</style>
