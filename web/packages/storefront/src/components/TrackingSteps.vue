<script setup lang="ts">
/**
 * TrackingSteps is "Etapas": the client labels of the order's status list in
 * order, the earlier ones with a check and the current one marked "Agora". A
 * cancelled order shows one step, "Cancelado". Each step is an icon plus a
 * word; the labels come from the store's list, so nothing here knows a status.
 */
import type { ClientOrder } from '@encomendo/api'
import { IconBan, IconCircle, IconCircleCheck, IconPointFilled } from '@tabler/icons-vue'
import { computed } from 'vue'

type Step = ClientOrder['steps'][number]

const props = defineProps<{
  steps: Step[]
  cancelled: boolean
}>()

// A cancelled order always reads "Cancelado", even if the list were empty.
const shown = computed<Step[]>(() => {
  if (!props.cancelled) return props.steps
  return [{ label: props.steps.find((step) => step.state === 'current')?.label ?? 'Cancelado', state: 'current' }]
})
</script>

<template>
  <section aria-labelledby="steps-title">
    <h2
      id="steps-title"
      class="steps__title"
    >
      Etapas
    </h2>
    <ol class="steps">
      <li
        v-for="(step, index) in shown"
        :key="index"
        class="steps__step"
        :class="`steps__step--${cancelled ? 'cancelled' : step.state}`"
        :aria-current="step.state === 'current' ? 'step' : undefined"
      >
        <IconBan
          v-if="cancelled"
          :size="22"
          aria-hidden="true"
        />
        <IconCircleCheck
          v-else-if="step.state === 'done'"
          :size="22"
          aria-hidden="true"
        />
        <IconPointFilled
          v-else-if="step.state === 'current'"
          :size="22"
          aria-hidden="true"
        />
        <IconCircle
          v-else
          :size="22"
          aria-hidden="true"
        />
        <span class="steps__label">{{ step.label }}</span>
        <span
          v-if="step.state === 'current' && !cancelled"
          class="steps__now"
        >Agora</span>
      </li>
    </ol>
  </section>
</template>

<style scoped>
.steps__title {
  margin: 0 0 8px;
  font-size: 18px;
}
.steps {
  display: grid;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.steps__step {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 36px;
  color: var(--enc-ink-secondary);
}
.steps__step--done {
  color: var(--enc-status-ready-text);
}
.steps__step--current {
  color: var(--enc-ink);
  font-weight: 700;
}
.steps__step--cancelled {
  color: var(--enc-status-neutral-text);
  font-weight: 700;
}
.steps__now {
  padding: 2px 8px;
  border-radius: var(--enc-radius-badge);
  background: var(--enc-status-assembly-fill);
  color: var(--enc-status-assembly-text);
  font-size: 14px;
}
</style>
