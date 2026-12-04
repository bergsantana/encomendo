import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent, h, ref } from 'vue'

import { type DocumentDraft, emptyDocument } from '../document'
import DocumentField from './DocumentField.vue'

/** Host holds the model the way a screen does, so the field is tested through what the person types. */
function host(initial: DocumentDraft = emptyDocument(), props: { error?: string | null; hint?: string } = {}) {
  const model = ref<DocumentDraft>(initial)
  const wrapper = mount(
    defineComponent({
      setup: () => () => h(DocumentField, { modelValue: model.value, 'onUpdate:modelValue': (next: DocumentDraft) => (model.value = next), ...props }),
    }),
    { attachTo: document.body },
  )
  return { wrapper, model }
}

describe('DocumentField', () => {
  it('offers CPF and CNPJ as a pair of choices, CPF first, and labels the field after the chosen one', async () => {
    const { wrapper } = host()

    expect(wrapper.find('legend').text()).toBe('CPF ou CNPJ')
    const radios = wrapper.findAll('input[type="radio"]')
    expect(radios.map((radio) => radio.element.parentElement?.textContent?.trim())).toEqual(['CPF', 'CNPJ'])
    expect((radios[0]?.element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.find('label[for]').text()).toBe('CPF')

    await radios[1]?.setValue(true)

    expect(wrapper.find('label[for]').text()).toBe('CNPJ')
    wrapper.unmount()
  })

  it('masks a CPF as it is typed and drops what is not a digit', async () => {
    const { wrapper, model } = host()
    const input = wrapper.find('input[type="text"]')

    await input.setValue('52998224725')
    expect(model.value).toEqual({ kind: 'cpf', value: '529.982.247-25' })
    expect((input.element as HTMLInputElement).value).toBe('529.982.247-25')

    await input.setValue('529.982.247-25x')
    expect((input.element as HTMLInputElement).value).toBe('529.982.247-25')
    wrapper.unmount()
  })

  it('masks a CNPJ with letters in capitals after the person chooses CNPJ', async () => {
    const { wrapper, model } = host()
    await wrapper.findAll('input[type="radio"]')[1]?.setValue(true)

    await wrapper.find('input[type="text"]').setValue('12abc34501de35')

    expect(model.value).toEqual({ kind: 'cnpj', value: '12.ABC.345/01DE-35' })
    wrapper.unmount()
  })

  it('writes the typed characters again in the mask of the kind chosen next', async () => {
    const { wrapper, model } = host({ kind: 'cnpj', value: '11.222.333/0001-81' })

    await wrapper.findAll('input[type="radio"]')[0]?.setValue(true)

    expect(model.value).toEqual({ kind: 'cpf', value: '112.223.330-00' })
    wrapper.unmount()
  })

  it('shows its error and hint under the field and marks the field invalid', () => {
    const { wrapper } = host(emptyDocument(), { error: 'Informe o CPF ou o CNPJ.', hint: 'Só números.' })
    const input = wrapper.find('input[type="text"]')

    expect(wrapper.text()).toContain('Informe o CPF ou o CNPJ.')
    expect(wrapper.text()).toContain('Só números.')
    expect(input.attributes('aria-invalid')).toBe('true')
    wrapper.unmount()
  })
})
