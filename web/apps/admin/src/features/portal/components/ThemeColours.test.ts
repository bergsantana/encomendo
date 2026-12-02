import { contrastIssues } from '@encomendo/storefront'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import type { Issues, ThemeDraft } from '../form'
import { presetColours } from '../testkit'
import ThemeColours from './ThemeColours.vue'

const claro = presetColours('claro')
const lowText = (): ThemeDraft => ({ preset: 'claro', colours: { ...claro, text: '#F5F4F0' }, touched: [] })
/** noText has grounds no single text colour can read on both: mid-dark and mid-light. */
const noText = (): ThemeDraft => ({ preset: 'claro', colours: { ...claro, ground: '#595959', surface: '#A0A0A0', section: '#595959' }, touched: [] })

function colours(model: ThemeDraft, issues: Issues = {}) {
  const wrapper: ReturnType<typeof mount> = mount(ThemeColours, {
    props: { modelValue: model, issues, 'onUpdate:modelValue': (value: ThemeDraft) => void wrapper.setProps({ modelValue: value }) },
  })
  return wrapper
}

type Wrapper = ReturnType<typeof colours>
const field = (wrapper: Wrapper, label: string) => {
  const found = wrapper.findAll('label.colour__label').find((candidate) => candidate.text() === label)
  const id = found?.attributes('for')
  if (id === undefined) throw new Error(`no colour ${label}`)
  return wrapper.get<HTMLInputElement>(`#${id}`)
}
const adjustButton = (wrapper: Wrapper) => {
  const found = wrapper.findAll('button').find((candidate) => candidate.text() === 'Ajustar contraste')
  if (found === undefined) throw new Error('no Ajustar contraste')
  return found
}
const failedWords = 'Algumas cores não chegam ao contraste mínimo com estes fundos. Mude um dos fundos.'

describe('ThemeColours', () => {
  it('says nothing while the combination reads well', () => {
    const wrapper = colours({ preset: 'claro', colours: { ...claro }, touched: [] })

    expect(wrapper.find('.issues').exists()).toBe(false)
    expect(wrapper.find('.problems').exists()).toBe(false)
    expect(wrapper.findAll('input[type=text]').every((input) => input.attributes('aria-invalid') === undefined)).toBe(true)
  })

  it('puts the broken pair under the colour that breaks it, linked and marked invalid, and keeps the summary', () => {
    const wrapper = colours(lowText())
    const text = field(wrapper, 'Texto principal')
    const sentences = contrastIssues(lowText().colours).filter((issue) => issue.fg === 'text').map((issue) => issue.message)

    expect(sentences.length).toBeGreaterThan(0)
    expect(text.attributes('aria-invalid')).toBe('true')
    const described = (text.attributes('aria-describedby') ?? '').split(' ').map((id) => wrapper.get(`#${id}`).text())
    for (const sentence of sentences) expect(described.join(' ')).toContain(sentence)
    expect(field(wrapper, 'Texto secundário').attributes('aria-invalid')).toBeUndefined()
    expect(wrapper.get('.issues').text()).toContain('Estas cores ficam difíceis de ler:')
    expect(wrapper.get('.issues').text()).toContain(sentences[0])
  })

  it('shows a refusal of the server under its role too', () => {
    const wrapper = colours({ preset: 'claro', colours: { ...claro }, touched: [] }, { 'theme.colours.link': 'Ícones e links sobre Fundo da loja: 2,0:1 (mínimo 4,5:1).' })
    const link = field(wrapper, 'Ícones e links')

    expect(link.attributes('aria-invalid')).toBe('true')
    expect(wrapper.get(`#${link.attributes('aria-describedby')?.split(' ').pop()}`).text()).toContain('Ícones e links sobre Fundo da loja')
  })

  it('fixes what it can with "Ajustar contraste" and then says nothing more', async () => {
    const wrapper = colours(lowText())

    await adjustButton(wrapper).trigger('click')

    expect(contrastIssues((wrapper.props() as { modelValue: ThemeDraft }).modelValue.colours)).toEqual([])
    expect(wrapper.text()).not.toContain(failedWords)
    expect(wrapper.find('.issues').exists()).toBe(false)
  })

  it('says to change a background when "Ajustar contraste" cannot fix every pair', async () => {
    const wrapper = colours(noText())
    expect(wrapper.text()).not.toContain(failedWords)

    await adjustButton(wrapper).trigger('click')

    expect(contrastIssues((wrapper.props() as { modelValue: ThemeDraft }).modelValue.colours).length).toBeGreaterThan(0)
    expect(wrapper.text()).toContain(failedWords)

    await field(wrapper, 'Fundo da loja').setValue('#FFFFFF')
    expect(wrapper.text()).not.toContain(failedWords)
  })
})
