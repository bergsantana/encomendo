import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent, h } from 'vue'

import BaseButton from './components/BaseButton.vue'
import BaseDialog from './components/BaseDialog.vue'
import BaseInput from './components/BaseInput.vue'
import BaseSelect from './components/BaseSelect.vue'
import PageHeader from './components/PageHeader.vue'
import PageSection from './components/PageSection.vue'
import PageToolbar from './components/PageToolbar.vue'
import StatusBadge from './components/StatusBadge.vue'
import SuspendedBadge from './components/SuspendedBadge.vue'
import { isPhase, phases, toneForPhase } from './phase'

describe('toneForPhase', () => {
  it('gives every phase a tone', () => {
    for (const phase of phases) expect(toneForPhase(phase)).toBeTruthy()
  })

  it.each([
    ['awaiting_deposit', 'planned'],
    ['sourcing', 'waiting'],
    ['assembling', 'assembly'],
    ['ready', 'ready'],
    ['shipped', 'ready'],
    ['handed_over', 'delivered'],
    ['cancelled', 'neutral'],
  ] as const)('maps %s to %s', (phase, tone) => {
    expect(toneForPhase(phase)).toBe(tone)
  })

  it('recognizes only known phases', () => {
    expect(isPhase('sourcing')).toBe(true)
    expect(isPhase('shipped')).toBe(true)
    expect(isPhase('Compras')).toBe(false)
  })

  it('puts Enviado between Pronto and Entregue', () => {
    expect(phases.indexOf('shipped')).toBe(phases.indexOf('ready') + 1)
    expect(phases.indexOf('handed_over')).toBe(phases.indexOf('shipped') + 1)
  })
})

describe('StatusBadge', () => {
  // Two stores, two workflows: the same phase gets the same color whatever its label.
  it.each([
    ['Itens chegando', 'sourcing'],
    ['Na fila', 'sourcing'],
  ] as const)('shows "%s" with the %s color', (label, phase) => {
    const wrapper = mount(StatusBadge, { props: { label, phase } })

    expect(wrapper.text()).toBe(label)
    expect(wrapper.attributes('data-tone')).toBe('waiting')
    expect(wrapper.find('svg').exists()).toBe(true) // icon + word, never color alone
  })

  // Enviado (ADR 0041) has Pronto's color, so only its truck and its word tell them apart; two stores, two words.
  it.each(['Enviado', 'A caminho'])('shows the shipped phase as "%s" with the ready color and a truck', (label) => {
    const wrapper = mount(StatusBadge, { props: { label, phase: 'shipped' } })

    expect(wrapper.text()).toBe(label)
    expect(wrapper.attributes('data-tone')).toBe('ready')
    expect(wrapper.find('svg.tabler-icon-truck').exists()).toBe(true)
  })

  it('keeps the other ready status without the truck', () => {
    const wrapper = mount(StatusBadge, { props: { label: 'Pronto', phase: 'ready' } })

    expect(wrapper.attributes('data-tone')).toBe('ready')
    expect(wrapper.find('svg.tabler-icon-truck').exists()).toBe(false)
  })
})

describe('BaseButton', () => {
  it('renders the variant and emits click', async () => {
    const wrapper = mount(BaseButton, { props: { variant: 'primary' }, slots: { default: 'Salvar' } })

    await wrapper.trigger('click')

    expect(wrapper.classes()).toContain('enc-button--primary')
    expect(wrapper.attributes('type')).toBe('button')
    expect(wrapper.emitted('click')).toHaveLength(1)
  })

  it('has a quiet variant for the low-weight actions', () => {
    const wrapper = mount(BaseButton, { props: { variant: 'quiet' }, slots: { default: 'Cancelar' } })

    expect(wrapper.classes()).toContain('enc-button--quiet')
    expect(wrapper.classes()).not.toContain('enc-button--primary')
  })

  it('does not emit when disabled', async () => {
    const wrapper = mount(BaseButton, { props: { disabled: true }, slots: { default: 'Salvar' } })

    await wrapper.trigger('click')

    expect(wrapper.emitted('click')).toBeUndefined()
  })
})

describe('BaseSelect', () => {
  const roles = [
    { value: 'admin', label: 'Admin' },
    { value: 'staff', label: 'Funcionário' },
  ]
  const select = (props: Record<string, unknown> = {}) =>
    mount(BaseSelect, { props: { label: 'Papel', modelValue: 'staff', options: roles, ...props } })

  it('labels the choice and shows every option, with the current one selected', () => {
    const wrapper = select()
    const element = wrapper.get('select')

    expect(wrapper.get(`label[for="${element.attributes('id')}"]`).text()).toBe('Papel')
    expect(wrapper.findAll('option').map((o) => o.text())).toEqual(['Admin', 'Funcionário'])
    expect((element.element as HTMLSelectElement).value).toBe('staff')
  })

  it('emits the value the user picks', async () => {
    const wrapper = select()

    await wrapper.get('select').setValue('admin')

    expect(wrapper.emitted('update:modelValue')).toEqual([['admin']])
  })

  it('shows the error next to the choice and links it', () => {
    const wrapper = select({ error: 'Escolha um papel.' })
    const element = wrapper.get('select')

    expect(element.attributes('aria-invalid')).toBe('true')
    expect(wrapper.get(`#${element.attributes('aria-describedby')}`).text()).toBe('Escolha um papel.')
  })

  it('can be turned off while a change is saved', () => {
    expect(select({ disabled: true }).get('select').attributes('disabled')).toBeDefined()
  })
})

describe('BaseInput', () => {
  const field = (props: Record<string, unknown> = {}) =>
    mount(BaseInput, { props: { label: 'E-mail', modelValue: '', type: 'email', autocomplete: 'username', ...props } })

  it('labels the field so it can be found by its name', () => {
    const wrapper = field()
    const input = wrapper.get('input')

    expect(wrapper.get(`label[for="${input.attributes('id')}"]`).text()).toBe('E-mail')
    expect(input.attributes()).toMatchObject({ type: 'email', autocomplete: 'username' })
    expect(input.attributes('aria-invalid')).toBeUndefined()
  })

  it('takes a day as a date field, in the API\'s YYYY-MM-DD form', async () => {
    const wrapper = field({ label: 'De', type: 'date', modelValue: '2026-11-01' })
    const input = wrapper.get('input')

    expect(input.attributes('type')).toBe('date')
    expect((input.element as HTMLInputElement).value).toBe('2026-11-01')
    await input.setValue('2026-10-05')
    expect(wrapper.emitted('update:modelValue')).toEqual([['2026-10-05']])
  })

  it('emits what the user types', async () => {
    const wrapper = field()

    await wrapper.get('input').setValue('ana@altarpm.com.br')

    expect(wrapper.emitted('update:modelValue')).toEqual([['ana@altarpm.com.br']])
  })

  it('shows the error next to the field and links it for screen readers', () => {
    const wrapper = field({ error: 'Informe seu e-mail.' })
    const input = wrapper.get('input')
    const describedBy = input.attributes('aria-describedby')

    expect(input.attributes('aria-invalid')).toBe('true')
    expect(describedBy).toBeTruthy()
    expect(wrapper.get(`#${describedBy}`).text()).toBe('Informe seu e-mail.')
    expect(wrapper.find('svg').exists()).toBe(true) // an icon, so the error is not color alone
  })

  it('shows a hint under the field and links it for screen readers', () => {
    const wrapper = field({ hint: 'Pelo menos 8 caracteres.' })
    const describedBy = wrapper.get('input').attributes('aria-describedby') ?? ''

    expect(wrapper.get(`#${describedBy}`).text()).toBe('Pelo menos 8 caracteres.')
  })

  it('links both the hint and the error when there are both', () => {
    const wrapper = field({ hint: 'Pelo menos 8 caracteres.', error: 'Informe uma senha.' })
    const ids = (wrapper.get('input').attributes('aria-describedby') ?? '').split(' ')

    expect(ids.map((id) => wrapper.get(`#${id}`).text())).toEqual(['Informe uma senha.', 'Pelo menos 8 caracteres.'])
  })

  it('passes other attributes on to the input, such as a numeric keyboard', () => {
    const wrapper = mount(BaseInput, { props: { label: 'Código', modelValue: '' }, attrs: { inputmode: 'numeric', maxlength: '6' } })

    expect(wrapper.get('input').attributes()).toMatchObject({ inputmode: 'numeric', maxlength: '6' })
    expect(wrapper.attributes('inputmode')).toBeUndefined()
  })

  it('keeps its own id and links even when a parent passes others', () => {
    const wrapper = mount(BaseInput, { props: { label: 'E-mail', modelValue: '', error: 'Informe seu e-mail.' }, attrs: { id: 'x', 'aria-describedby': 'y' } })
    const input = wrapper.get('input')

    expect(wrapper.get('label').attributes('for')).toBe(input.attributes('id'))
    expect(input.attributes('id')).not.toBe('x')
    expect(wrapper.get(`#${input.attributes('aria-describedby')}`).text()).toBe('Informe seu e-mail.')
  })

  it('marks a required field for the browser and for screen readers', () => {
    const input = field({ required: true }).get('input')

    expect(input.attributes('required')).toBeDefined()
    expect(input.attributes('aria-required')).toBe('true')
  })

  it('lets the form move focus to it, e.g. to the first field to fix', () => {
    const wrapper = mount(BaseInput, { props: { label: 'E-mail', modelValue: '' }, attachTo: document.body })

    ;(wrapper.vm as unknown as { focus: () => void }).focus()

    expect(document.activeElement).toBe(wrapper.get('input').element)
    wrapper.unmount()
  })

  describe('a password', () => {
    const password = (props: Record<string, unknown> = {}) =>
      mount(BaseInput, { props: { label: 'Senha', modelValue: 'segredo123', type: 'password', autocomplete: 'current-password', ...props } })

    it('starts hidden, with a button that shows it', () => {
      const wrapper = password()
      const input = wrapper.get('input')
      const reveal = wrapper.get('button')

      expect(input.attributes('type')).toBe('password')
      expect(reveal.attributes()).toMatchObject({ type: 'button', 'aria-label': 'Mostrar senha', 'aria-controls': input.attributes('id') })
      // The changing label says the state; aria-pressed too would read as a double negative.
      expect(reveal.attributes('aria-pressed')).toBeUndefined()
    })

    it('shows the password as text and hides it again, keeping what was typed and the autofill hint', async () => {
      const wrapper = password()

      await wrapper.get('button').trigger('click')
      // Shown as text, it still never autocorrects or capitalises what was typed.
      expect(wrapper.get('input').attributes()).toMatchObject({ type: 'text', autocomplete: 'current-password', autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' })
      expect(wrapper.get('button').attributes('aria-label')).toBe('Ocultar senha')
      expect((wrapper.get('input').element as HTMLInputElement).value).toBe('segredo123')

      await wrapper.get('button').trigger('click')
      expect(wrapper.get('input').attributes('type')).toBe('password')
      expect(wrapper.get('button').attributes('aria-label')).toBe('Mostrar senha')
    })

    it('never submits the form it is in', async () => {
      const form = mount(defineComponent({ render: () => h('form', [h(BaseInput, { label: 'Senha', modelValue: '', type: 'password' })]) }))

      await form.get('button').trigger('click')

      expect(form.emitted('submit')).toBeUndefined()
      expect(form.get('button').attributes('type')).toBe('button')
    })

    it('gives other fields no button', () => {
      expect(field().find('button').exists()).toBe(false)
    })
  })

  it('gives each field in a form its own id', () => {
    const form = defineComponent({
      render: () =>
        h('form', [
          h(BaseInput, { label: 'E-mail', modelValue: '' }),
          h(BaseInput, { label: 'Senha', modelValue: '', type: 'password' }),
        ]),
    })

    const [email, password] = mount(form).findAll('input')

    expect(email?.attributes('id')).toBeTruthy()
    expect(email?.attributes('id')).not.toBe(password?.attributes('id'))
  })
})

describe('SuspendedBadge', () => {
  it('says "Suspensa" with an icon hidden from screen readers, so it is never color alone', () => {
    const wrapper = mount(SuspendedBadge, { attrs: { id: 'suspended-1' } })

    expect(wrapper.text()).toBe('Suspensa')
    expect(wrapper.attributes('id')).toBe('suspended-1')
    expect(wrapper.get('svg').attributes('aria-hidden')).toBe('true')
  })
})

describe('BaseDialog', () => {
  const dialog = (variant?: 'dialog' | 'drawer') =>
    mount(BaseDialog, {
      props: { title: 'Editar item', variant },
      slots: { default: '<label for="x">Nome</label><input id="x"><button type="button">Salvar</button>' },
      attachTo: document.body,
    })

  it('is named by its title and takes focus when it opens', async () => {
    const wrapper = dialog()
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    const surface = wrapper.get('[role=dialog]')
    expect(surface.attributes('aria-modal')).toBe('true')
    expect(document.getElementById(surface.attributes('aria-labelledby') ?? '')?.textContent).toBe('Editar item')
    expect(document.activeElement).toBe(surface.element)
    wrapper.unmount()
  })

  it('asks to close on Escape and on the backdrop', async () => {
    const wrapper = dialog('drawer')

    await wrapper.get('[role=dialog]').trigger('keydown', { key: 'Escape' })
    await wrapper.get('.enc-dialog__backdrop').trigger('click')

    expect(wrapper.emitted('close')).toHaveLength(2)
    wrapper.unmount()
  })

  it('keeps Tab inside, in both directions', async () => {
    const wrapper = dialog()
    const surface = wrapper.get('[role=dialog]')
    const input = wrapper.get('input').element
    const button = wrapper.get('button').element
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    button.focus()
    await surface.trigger('keydown', { key: 'Tab' })
    expect(document.activeElement).toBe(input)

    await surface.trigger('keydown', { key: 'Tab', shiftKey: true })
    expect(document.activeElement).toBe(button)
    wrapper.unmount()
  })

  it('hands focus back to what opened it', async () => {
    const opener = document.createElement('button')
    document.body.append(opener)
    opener.focus()
    const wrapper = dialog()
    await wrapper.vm.$nextTick()

    wrapper.unmount()

    expect(document.activeElement).toBe(opener)
    opener.remove()
  })
})

describe('PageHeader', () => {
  it('is the screen\'s one h1, with its context line and actions in their slots', () => {
    const wrapper = mount(PageHeader, {
      props: { title: 'Pedidos' },
      slots: { default: 'terça-feira, 1 de dezembro', actions: '<button type="button">Novo pedido</button>' },
    })

    expect(wrapper.findAll('h1')).toHaveLength(1)
    expect(wrapper.get('h1').text()).toBe('Pedidos')
    expect(wrapper.get('.enc-page-header__meta').text()).toBe('terça-feira, 1 de dezembro')
    expect(wrapper.get('.enc-page-header__actions button').text()).toBe('Novo pedido')
  })

  it('lets a screen set a code inside the title, keeping the h1\'s words', () => {
    const wrapper = mount(PageHeader, {
      props: { title: 'Pedido de compra C-0012' },
      slots: { title: 'Pedido de compra <span class="enc-code">C-0012</span>' },
    })

    expect(wrapper.get('h1').text()).toBe('Pedido de compra C-0012')
    expect(wrapper.get('h1 .enc-code').text()).toBe('C-0012')
  })

  it('puts a status beside the title, outside the h1, so the heading keeps its name', () => {
    const wrapper = mount(PageHeader, {
      props: { title: 'Pedido P-0231' },
      slots: { status: '<span class="badge">Pronto</span>' },
    })

    expect(wrapper.get('h1').text()).toBe('Pedido P-0231')
    expect(wrapper.get('.enc-page-header__title-row > .badge').text()).toBe('Pronto')
  })

  it('draws no empty context line or actions row when the slots are empty', () => {
    const wrapper = mount(PageHeader, { props: { title: 'Hoje' } })

    expect(wrapper.find('.enc-page-header__meta').exists()).toBe(false)
    expect(wrapper.find('.enc-page-header__actions').exists()).toBe(false)
  })
})

describe('PageSection', () => {
  it('titles its content with an h2, so the page goes h1 then h2', () => {
    const wrapper = mount(PageSection, { props: { title: 'Precisa de você' }, slots: { default: '<p>Nada agora.</p>' } })

    expect(wrapper.get('h2').text()).toBe('Precisa de você')
    expect(wrapper.find('h3').exists()).toBe(false)
    expect(wrapper.text()).toContain('Nada agora.')
  })

  it('takes an h3 inside another section and shows its actions beside the title', () => {
    const wrapper = mount(PageSection, {
      props: { title: 'Pagamentos', level: 3 },
      slots: { actions: '<button type="button">Registrar</button>' },
    })

    expect(wrapper.get('h3').text()).toBe('Pagamentos')
    expect(wrapper.find('h2').exists()).toBe(false)
    expect(wrapper.get('.enc-section__head button').text()).toBe('Registrar')
  })

  it('stands on the ground as a sheet only when asked (admin v2)', () => {
    expect(mount(PageSection, { props: { title: 'Itens' } }).classes()).not.toContain('enc-section--surface')
    expect(mount(PageSection, { props: { title: 'Itens', surface: true } }).classes()).toContain('enc-section--surface')
  })
})

describe('PageToolbar', () => {
  it('is a named group with the filters first and the end actions after them', () => {
    const wrapper = mount(PageToolbar, {
      props: { label: 'Filtros dos pedidos' },
      slots: { default: '<input aria-label="Buscar">', end: '<button type="button">Novo pedido</button>' },
    })

    expect(wrapper.attributes('role')).toBe('group')
    expect(wrapper.attributes('aria-label')).toBe('Filtros dos pedidos')
    expect(wrapper.find('.enc-toolbar__filters input').exists()).toBe(true)
    expect(wrapper.get('.enc-toolbar__end button').text()).toBe('Novo pedido')
  })

  it('draws no end row when nothing goes there', () => {
    const wrapper = mount(PageToolbar, { slots: { default: '<input aria-label="Buscar">' } })

    expect(wrapper.find('.enc-toolbar__end').exists()).toBe(false)
  })
})
