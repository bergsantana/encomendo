import type { CoverFocalPoint } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import FocalPointPicker from './FocalPointPicker.vue'

function picker(focal: CoverFocalPoint | null = null, error: string | null = null) {
  const updates: (CoverFocalPoint | null)[] = []
  const wrapper = mount(FocalPointPicker, {
    props: { src: 'http://storage.test/cover.jpg', modelValue: focal, error, 'onUpdate:modelValue': (value: CoverFocalPoint | null) => updates.push(value) },
    attachTo: document.body,
  })
  // jsdom lays nothing out: the photo is a 400 x 200 box at (100, 50).
  const image = wrapper.get('img').element
  image.getBoundingClientRect = () => new DOMRect(100, 50, 400, 200)
  return { wrapper, updates }
}

const button = (wrapper: ReturnType<typeof picker>['wrapper']) => wrapper.get('button.photo')

describe('FocalPointPicker', () => {
  it('is a labelled group with a button named by the point, the hint and the centre as default', () => {
    const { wrapper } = picker()

    expect(wrapper.get('legend').text()).toBe('Enquadramento da foto de capa')
    expect(button(wrapper).attributes('aria-label')).toBe('Ponto principal: 50% na horizontal, 50% na vertical')
    const described = (button(wrapper).attributes('aria-describedby') ?? '').split(' ').map((id) => wrapper.get(`#${id}`).text())
    expect(described).toEqual(['Toque na foto para escolher o ponto principal.', 'Use as setas para mover o ponto; com Shift, de 10 em 10.'])
    expect(wrapper.get('img').attributes('alt')).toBe('')
    expect(wrapper.get('[role=status]').text()).toContain('Ponto principal: 50%')
  })

  it('announces the arrow keys as its shortcuts and describes them in a line only a screen reader gets', () => {
    const { wrapper } = picker()

    expect(button(wrapper).attributes('aria-keyshortcuts')).toBe('ArrowLeft ArrowRight ArrowUp ArrowDown')
    const line = wrapper.findAll('p').find((candidate) => candidate.text() === 'Use as setas para mover o ponto; com Shift, de 10 em 10.')
    expect(line?.classes()).toContain('enc-visually-hidden')
  })

  it('names the drafted point and draws the marker there', () => {
    const { wrapper } = picker({ x: 30, y: 60 })

    expect(button(wrapper).attributes('aria-label')).toBe('Ponto principal: 30% na horizontal, 60% na vertical')
    expect(wrapper.get('.marker').attributes('style')).toContain('left: 30%')
    expect(wrapper.get('.marker').attributes('style')).toContain('top: 60%')
  })

  it('maps a click to whole percent of the photo', async () => {
    const { wrapper, updates } = picker()

    await button(wrapper).trigger('click', { clientX: 300, clientY: 100, detail: 1 })
    await button(wrapper).trigger('click', { clientX: 100 + 133, clientY: 50 + 66, detail: 1 })

    expect(updates).toEqual([
      { x: 50, y: 25 },
      { x: 33, y: 33 },
    ])
  })

  it('clamps a click beyond the photo to 0 and 100', async () => {
    const { wrapper, updates } = picker()

    await button(wrapper).trigger('click', { clientX: 0, clientY: 900, detail: 1 })
    await button(wrapper).trigger('click', { clientX: 9000, clientY: 0, detail: 1 })

    expect(updates).toEqual([
      { x: 0, y: 100 },
      { x: 100, y: 0 },
    ])
  })

  it('ignores the click the keyboard makes on the button, which has no position', async () => {
    const { wrapper, updates } = picker({ x: 30, y: 60 })

    await button(wrapper).trigger('click', { clientX: 0, clientY: 0, detail: 0 })

    expect(updates).toEqual([])
  })

  it('moves 1 with an arrow, 10 with Shift, from the centre when there is no point, and does not scroll', async () => {
    const { wrapper, updates } = picker()

    await button(wrapper).trigger('keydown', { key: 'ArrowLeft' })
    await button(wrapper).trigger('keydown', { key: 'ArrowDown', shiftKey: true })

    expect(updates).toEqual([
      { x: 49, y: 50 },
      { x: 50, y: 60 },
    ])
    // preventDefault: an arrow nudges the point, the page does not scroll.
    const event = new KeyboardEvent('keydown', { key: 'ArrowUp', cancelable: true })
    button(wrapper).element.dispatchEvent(event)
    expect(event.defaultPrevented).toBe(true)
  })

  it('stops at the edges and leaves other keys alone', async () => {
    const { wrapper, updates } = picker({ x: 2, y: 99 })

    await button(wrapper).trigger('keydown', { key: 'ArrowLeft', shiftKey: true })
    await button(wrapper).trigger('keydown', { key: 'ArrowDown', shiftKey: true })
    const tab = new KeyboardEvent('keydown', { key: 'Tab', cancelable: true })
    button(wrapper).element.dispatchEvent(tab)

    expect(updates).toEqual([
      { x: 0, y: 99 },
      { x: 2, y: 100 },
    ])
    expect(tab.defaultPrevented).toBe(false)
  })

  it('Centralizar clears the point, which the request leaves out so the server centres the photo', async () => {
    const { wrapper, updates } = picker({ x: 30, y: 60 })

    await wrapper.findAll('button').find((candidate) => candidate.text() === 'Centralizar')?.trigger('click')

    expect(updates).toEqual([null])
  })

  it('says what the server refused', () => {
    const { wrapper } = picker({ x: 30, y: 60 }, 'Escolha um ponto da foto de capa.')

    expect(wrapper.get('[role=alert]').text()).toBe('Escolha um ponto da foto de capa.')
  })
})
