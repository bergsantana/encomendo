import type { Template } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'

import { generico, motos } from '../testkit'
import TemplateTab from './TemplateTab.vue'

const solar: Template = { ...generico, key: 'solar', name: 'Energia solar' }

async function tab(props: { currentKey: string; styleKey: string; styleName: string }) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { template: '<i />' } }] })
  const wrapper = mount(TemplateTab, {
    props: { templates: [generico, motos, solar], busy: false, suggested: null, canSettings: false, ...props },
    global: { plugins: [router] },
    attachTo: document.body,
  })
  return wrapper
}

async function ask(wrapper: Awaited<ReturnType<typeof tab>>, name: string) {
  await wrapper.get(`button[aria-label="Usar este modelo, ${name}"]`).trigger('click')
  return wrapper.get('[role=dialog]').text()
}

describe('TemplateTab: the style a change of Modelo drops', () => {
  it('adds the sentence when the new Modelo has no such style', async () => {
    const wrapper = await tab({ currentKey: 'motos', styleKey: 'motos_sport', styleName: 'Esportiva' })

    const text = await ask(wrapper, 'Genérico')

    expect(text).toContain('As palavras da loja passam a ser Itens e Montagem.')
    expect(text).toContain('O estilo Esportiva é só do modelo Motos; a página volta ao Padrão.')
  })

  it('does not add it for Padrão', async () => {
    const wrapper = await tab({ currentKey: 'motos', styleKey: '', styleName: 'Padrão' })

    expect(await ask(wrapper, 'Genérico')).not.toContain('a página volta ao Padrão')
  })

  it('does not add it when the new Modelo has the style', async () => {
    const wrapper = await tab({ currentKey: 'generico', styleKey: 'motos_sport', styleName: 'Esportiva' })

    expect(await ask(wrapper, 'Motos')).not.toContain('a página volta ao Padrão')
  })
})
