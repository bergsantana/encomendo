import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import DeviceSwitch, { type Device } from './DeviceSwitch.vue'

function switchOf(device: Device) {
  const chosen: Device[] = []
  const wrapper = mount(DeviceSwitch, { props: { modelValue: device, 'onUpdate:modelValue': (value: Device) => chosen.push(value) } })
  return { wrapper, chosen }
}

describe('DeviceSwitch', () => {
  it('is the group "Tamanho da prévia" with "Computador" and "Celular", the chosen one pressed', () => {
    const { wrapper } = switchOf('phone')

    const group = wrapper.get('[role=group][aria-label="Tamanho da prévia"]')
    const buttons = group.findAll('button')
    expect(buttons.map((b) => b.text())).toEqual(['Computador', 'Celular'])
    expect(buttons.map((b) => b.attributes('aria-pressed'))).toEqual(['false', 'true'])
  })

  it('marks the pressed one by a class that draws the yellow bar, never by a colour alone', () => {
    const { wrapper } = switchOf('desktop')

    expect(wrapper.findAll('button').map((b) => b.classes('segment--on'))).toEqual([true, false])
  })

  it('asks for the other device and shows it pressed', async () => {
    const { wrapper, chosen } = switchOf('phone')

    await wrapper.findAll('button')[0]?.trigger('click')
    expect(chosen).toEqual(['desktop'])

    await wrapper.setProps({ modelValue: 'desktop' })
    expect(wrapper.findAll('button').map((b) => b.attributes('aria-pressed'))).toEqual(['true', 'false'])
  })

  it('is made of plain buttons that never submit a form', () => {
    const { wrapper } = switchOf('phone')

    expect(wrapper.findAll('button').every((b) => b.attributes('type') === 'button')).toBe(true)
  })
})
