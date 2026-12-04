import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import BaseSelect from './BaseSelect.vue'

describe('BaseSelect', () => {
  it('lists a disabled option that cannot be chosen, next to the ones that can', () => {
    const wrapper = mount(BaseSelect, {
      props: {
        label: 'Conta de anúncios',
        modelValue: '',
        options: [
          { value: '', label: 'Escolha…' },
          { value: 'a', label: 'Conta em reais' },
          { value: 'b', label: 'Conta em dólares', disabled: true },
        ],
      },
    })

    const disabled = wrapper.findAll('option').map((option) => option.attributes('disabled') !== undefined)
    expect(disabled).toEqual([false, false, true])
    expect(wrapper.get('label').text()).toBe('Conta de anúncios')
  })
})
