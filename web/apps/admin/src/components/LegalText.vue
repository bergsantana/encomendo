<script setup lang="ts">
/**
 * LegalText draws the lines of one section of a bundled legal text (the
 * payment terms, the store terms) as sub-headings, paragraphs, lists and
 * tables, with their bold runs. The text is a constant the admin ships, never
 * HTML: every run is drawn as text.
 */
import { computed } from 'vue'

import { legalBlocks, spans } from './legalText'

const props = defineProps<{
  lines: readonly string[]
}>()

const blocks = computed(() => legalBlocks(props.lines))
</script>

<template>
  <template
    v-for="(block, index) in blocks"
    :key="index"
  >
    <h4
      v-if="block.kind === 'heading'"
      class="legal-heading"
    >
      {{ block.text }}
    </h4>
    <p
      v-else-if="block.kind === 'paragraph'"
      class="legal-paragraph"
    >
      <template
        v-for="(span, at) in spans(block.text)"
        :key="at"
      >
        <strong v-if="span.strong">{{ span.text }}</strong>
        <template v-else>
          {{ span.text }}
        </template>
      </template>
    </p>
    <ul
      v-else-if="block.kind === 'list'"
      class="legal-list"
    >
      <li
        v-for="(item, at) in block.items"
        :key="at"
        :class="{ 'legal-list__nested': item.nested }"
      >
        <template
          v-for="(span, run) in spans(item.text)"
          :key="run"
        >
          <strong v-if="span.strong">{{ span.text }}</strong>
          <template v-else>
            {{ span.text }}
          </template>
        </template>
      </li>
    </ul>
    <div
      v-else
      class="legal-table"
    >
      <table>
        <thead>
          <tr>
            <th
              v-for="(cell, at) in block.head"
              :key="at"
              scope="col"
            >
              {{ spans(cell).map((span) => span.text).join('') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="(row, at) in block.rows"
            :key="at"
          >
            <td
              v-for="(cell, column) in row"
              :key="column"
            >
              <template
                v-for="(span, run) in spans(cell)"
                :key="run"
              >
                <strong v-if="span.strong">{{ span.text }}</strong>
                <template v-else>
                  {{ span.text }}
                </template>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </template>
</template>

<style scoped>
.legal-heading,
.legal-paragraph,
.legal-list {
  margin: 0;
}
.legal-heading {
  font-size: var(--enc-body-size);
  font-weight: 600;
}
.legal-list {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  padding-left: var(--enc-space-4);
}
.legal-list__nested {
  margin-left: var(--enc-space-4);
}
.legal-table {
  overflow-x: auto;
}
table {
  border-collapse: collapse;
  min-width: 100%;
}
th,
td {
  padding: var(--enc-space-1) var(--enc-space-2);
  border: 1px solid var(--enc-hairline);
  text-align: left;
  vertical-align: top;
}
</style>
