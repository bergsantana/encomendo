const paths = {
  box: '<path d="m3 7 9-4 9 4v10l-9 4-9-4zM3 7l9 4 9-4m-9 4v10"/>',
  home: '<path d="m3 10 9-7 9 7v10H3zM9 20v-6h6v6"/>',
  orders: '<path d="M8 5H5v16h14V5h-3M8 3h8v5H8zM9 12h6m-6 4h6"/>',
  cart: '<path d="M2 4h3l2 11h12l2-8H6"/><circle cx="9" cy="20" r="1"/><circle cx="18" cy="20" r="1"/>',
  users: '<circle cx="9" cy="8" r="3"/><path d="M3 20v-2a6 6 0 0 1 12 0v2m1-15a3 3 0 0 1 0 6m2 3a5 5 0 0 1 3 5v1"/>',
  cash: '<rect x="3" y="5" width="18" height="14" rx="2"/><circle cx="12" cy="12" r="2"/><path d="M6.5 12h.01m11 0h.01"/>',
  store: '<path d="M4 11v9h16v-9M3 11l2-7h14l2 7H3m6 9v-5h6v5"/>',
  more: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
  check: '<circle cx="12" cy="12" r="9"/><path d="m8.5 12 2.4 2.4 4.6-4.8"/>',
  back: '<path d="m13 6-6 6 6 6m-6-6h13"/>',
  chat: '<path d="M20 11.5a8 8 0 0 1-11.5 7.2L4 20l1.3-4.2A8 8 0 1 1 20 11.5Z"/><path d="M9 8c0 4 2 6 6 6"/>',
  arrow: '<path d="M4 12h15m-5-5 5 5-5 5"/>',
  truck: '<path d="M3 6h12v11H3zm12 5h4l2 3v3h-6"/><circle cx="7" cy="18" r="2"/><circle cx="18" cy="18" r="2"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M12 3v3m0 12v3M3 12h3m12 0h3M5.6 5.6l2.1 2.1m8.6 8.6 2.1 2.1m0-12.8-2.1 2.1m-8.6 8.6-2.1 2.1"/>'
};

function icon(name) {
  return `<svg class="icon" viewBox="0 0 24 24" aria-hidden="true">${paths[name]}</svg>`;
}

const main = document.querySelector('main');
const sidebar = document.querySelector('.sidebar');
const nav = document.querySelector('.bottom-nav');
const dialog = document.querySelector('dialog');
const toast = document.querySelector('.toast');
const screens = {
  pedidos: ['orders', 'Pedidos'],
  clientes: ['users', 'Clientes'],
  financeiro: ['cash', 'Financeiro'],
  loja: ['store', 'Página da loja']
};
const customers = [
  { name: 'Marina Azevedo', phone: '(92) 98800-0142', last: '05/12/2026' },
  { name: 'Rafael Nogueira', phone: '(92) 98800-0276', last: '04/12/2026' }
];
const sections = ['Modelo', 'Identidade e cores', 'Cabeçalho', 'Banner principal', 'Faixa', 'Catálogo', 'Rodapé', 'Informações', 'Pagamento'];
const models = [
  ['Genérico', 'Itens · Montagem'],
  ['Energia solar', 'Módulos · Telhado · Instalação'],
  ['Motos', 'Peças · Moto · Montagem'],
  ['Móveis planejados', 'Módulos · Ambiente · Montagem']
];
const state = {
  tracking: '', installed: false, device: 'Celular', shopTab: 'Monte o seu',
  model: 'Motos', section: 'Modelo', live: true, date: '2026-12-14', linked: true,
  period: 'custom', from: '2026-11-06', to: '2026-12-05', search: ''
};

const safe = (value) => String(value).replace(/[&<>"']/g, (character) => ({
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
}[character]));
const brDate = (value) => value.split('-').reverse().join('/');
const page = () => Object.hasOwn(screens, location.hash.slice(1)) ? location.hash.slice(1) : 'pedidos';
const button = (label, command, type = '', iconName = '') =>
  `<button type="button" class="${type}" data-command="${command}">${iconName ? icon(iconName) : ''}${label}</button>`;
const badge = (label, className = '') => `<span class="badge ${className}">${icon('check')}${label}</span>`;

function chrome() {
  const current = page();
  const link = (key) => `<a class="nav-link" href="#${key}" ${key === current ? 'aria-current="page"' : ''}>${icon(screens[key][0])}${screens[key][1]}</a>`;
  sidebar.innerHTML = `
    <div class="brand"><span class="brand-mark">${icon('box')}</span>Encomendo</div>
    <p class="store-name">Iron Garage 6</p>
    <nav class="nav-list">
      <span class="nav-link">${icon('home')}Hoje</span>
      ${link('pedidos')}
      <span class="nav-link">${icon('cart')}Compras</span>
      <span class="nav-link">${icon('box')}Catálogo</span>
      ${link('clientes')}${link('financeiro')}
      <div class="nav-divider"></div>
      ${link('loja')}
      <span class="nav-link">${icon('settings')}Configurações</span>
    </nav>
    <div class="sidebar-footer"><strong>Iron Garage 6</strong><span>Ambiente de demonstração</span></div>`;
  nav.innerHTML = `
    <a href="#pedidos" ${current === 'pedidos' ? 'aria-current="page"' : ''}>${icon('orders')}Pedidos</a>
    <a href="#clientes" ${current === 'clientes' ? 'aria-current="page"' : ''}>${icon('users')}Clientes</a>
    <a href="#financeiro" ${current === 'financeiro' ? 'aria-current="page"' : ''}>${icon('cash')}Financeiro</a>
    <a href="#loja" ${current === 'loja' ? 'aria-current="page"' : ''}>${icon('store')}Loja</a>`;
}

function order() {
  const shipping = state.tracking
    ? `<p>Código de rastreio <strong class="code">${safe(state.tracking)}</strong></p>`
    : `<p>Informe o código de rastreio ou compre a etiqueta para marcar como Enviado.</p>
       <div class="actions">${button('Informar código de rastreio', 'tracking', 'primary', 'truck')}${button('Comprar etiqueta', 'label', 'quiet')}</div>`;
  return `
    <div class="page-header order-header">
      <div>
        <div class="title-row"><h1>Pedido <span class="code">P-0002</span></h1>${badge(state.tracking ? 'Enviado' : 'Pronto', state.tracking ? 'blue' : '')}</div>
        <p class="muted">Marina Azevedo <span aria-hidden="true">·</span> Criado em 05/12/2026</p>
      </div>
      ${button('Mais ações', 'order-options', 'quiet', 'more')}
    </div>
    <div class="surface order-summary">
      <section class="promise" aria-labelledby="promessa-title">
        <h2 id="promessa-title">Entrega prevista</h2>
        <time class="date" datetime="${state.date}">${brDate(state.date)}</time>
        <p class="muted">Correios SEDEX · Manaus, AM</p>
        <p class="muted">Precisa chegar até <strong>${brDate(state.date)}</strong></p>
      </section>
      <section class="shipping" aria-labelledby="envio-title">
        <h2 id="envio-title">Envio</h2>
        ${shipping}
        <span class="small muted">Frete <strong class="number">R$ 11,63</strong> · Até 2 dias úteis após o envio</span>
      </section>
    </div>
    <div class="order-grid">
      <div class="stack">
        <section class="surface pad">
          <div class="section-heading"><h2>Linha do tempo</h2>${button('Alterar data', 'date', 'quiet')}</div>
          <div class="timeline">
            <div class="milestone"><span class="muted">Carburador recebido</span><strong><time datetime="2026-12-05">05/12/2026</time></strong></div>
            <div class="milestone next"><span class="muted">Montagem e entrega prevista</span><strong><time datetime="${state.date}">${brDate(state.date)}</time></strong></div>
          </div>
        </section>
        <section class="surface pad">
          <h2>Itens</h2>
          <table class="data-table">
            <thead><tr><th scope="col">Item</th><th scope="col">Situação</th><th scope="col" class="align-right">Custo</th></tr></thead>
            <tbody><tr><td><strong>Carburador</strong><br><span class="small muted">Sob encomenda · ML</span></td><td>${badge(state.installed ? 'Instalada' : 'Recebida')}</td><td class="align-right number"><strong>R$ 400,00</strong></td></tr></tbody>
          </table>
          ${state.installed ? '' : button('Marcar como instalada', 'installed')}
        </section>
        <section class="surface pad"><h2>Pagamentos</h2><p>Saldo a receber <strong class="number">R$ 12,63</strong></p></section>
      </div>
      <section class="surface pad customer-block">
        <div class="section-heading"><h2>Cliente</h2><a href="#clientes">Ver cadastro</a></div>
        <p><strong>Marina Azevedo</strong><br><span class="muted">(92) 98800-0142</span></p>
        ${button("Abrir conversa no WhatsApp", "whatsapp", "quiet customer-chat", "chat")}
        <div class="note"><h3>Observação do cliente</h3><p>Não usar tinta com efeito metálico.</p></div>
        <div class="callout"><strong>O documento deste pedido não é o do cadastro do cliente.</strong><a href="#clientes">Conferir cadastro em Clientes</a></div>
        <details><summary>Dados da conta e do pedido</summary><p>Feito pela página da loja em 05/12/2026.</p><p>${state.linked ? 'Na conta do cliente' : 'Pedido desvinculado da conta do cliente'}</p>${state.linked ? button('Desvincular da conta do cliente', 'unlink') : ''}</details>
      </section>
    </div>`;
}

function clientResults() {
  const query = state.search.trim();
  const digits = query.replace(/\D/g, '');
  const normalize = (value) => value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
  const results = customers.map((client, index) => ({ ...client, index })).filter((client) =>
    normalize(client.name).includes(normalize(query)) || (digits && client.phone.replace(/\D/g, '').includes(digits))
  );
  if (!results.length) return '<p class="surface empty" role="status">Nenhum cliente encontrado. Confira o nome ou o WhatsApp e tente novamente.</p>';
  return `
    <div class="surface client-table"><table class="data-table">
      <thead><tr><th scope="col">Nome</th><th scope="col">WhatsApp</th><th scope="col" class="align-right">Pedidos</th><th scope="col">Último pedido</th></tr></thead>
      <tbody>${results.map((client) => `<tr><td><button class="client-link" data-command="client:${client.index}">${safe(client.name)}</button></td><td class="number">${safe(client.phone)}</td><td class="number align-right">${client.last ? 1 : 0}</td><td class="number">${client.last || '—'}</td></tr>`).join('')}</tbody>
    </table></div>
    <div class="client-cards">${results.map((client) => `<article class="surface client-card">
      <h2><button data-command="client:${client.index}">${safe(client.name)}</button></h2>
      <dl><div><dt>WhatsApp</dt><dd class="number">${safe(client.phone)}</dd></div>
      <div><dt>Último pedido</dt><dd class="number">${client.last || '—'}</dd></div><div><dt>Pedidos</dt><dd class="number">${client.last ? 1 : 0}</dd></div></dl>
    </article>`).join('')}</div>`;
}

function clients() {
  return `
    <div class="page-header clients-header"><h1>Clientes</h1>${button('Novo cliente', 'new-client', 'primary')}</div>
    <div class="toolbar client-toolbar"><label>Buscar por nome ou WhatsApp<input type="search" id="client-search" value="${safe(state.search)}" placeholder="Nome ou WhatsApp" autocomplete="off"></label></div>
    <div id="client-results">${clientResults()}</div>`;
}

function finance() {
  return `
    <div class="page-header"><h1>Financeiro</h1></div>
    <div class="finance-layout">
      <section class="surface pad outstanding" aria-labelledby="a-receber">
        <h2 id="a-receber">A receber</h2><p class="muted">Saldos dos pedidos ativos.</p>
        <p class="balance number">R$ 37,08</p><p class="muted">2 pedidos com saldo</p>
        <table class="data-table">
          <thead><tr><th scope="col">Pedido</th><th scope="col">Cliente</th><th scope="col" class="align-right">Saldo</th><th scope="col">Entrega prevista</th></tr></thead>
          <tbody><tr><td><span class="code">P-0001</span></td><td>Rafael Nogueira</td><td class="number align-right"><strong>R$ 24,45</strong></td><td class="number">13/12/2026</td></tr>
          <tr><td><a class="code" href="#pedidos">P-0002</a></td><td>Marina Azevedo</td><td class="number align-right"><strong>R$ 12,63</strong></td><td class="number">${brDate(state.date)}</td></tr></tbody>
        </table>
      </section>
      <section class="surface pad finance-period" aria-labelledby="periodo">
        <h2 id="periodo">Resultado do período</h2><p class="muted">Recebimentos e margem dos pedidos entregues.</p>
        <form class="period-form">
          <label>Período<select id="period"><option value="custom" ${state.period === 'custom' ? 'selected' : ''}>Escolher período</option>
          <option value="current" ${state.period === 'current' ? 'selected' : ''}>Este mês</option>
          <option value="previous" ${state.period === 'previous' ? 'selected' : ''}>Mês passado</option></select></label>
          <label>De<input id="from" value="${brDate(state.from)}" placeholder="DD/MM/AAAA" maxlength="10" aria-describedby="date-format"></label>
          <label>Até<input id="to" value="${brDate(state.to)}" placeholder="DD/MM/AAAA" maxlength="10" aria-describedby="date-format"></label>
          <p id="date-format" class="period-summary small muted">Formato: dia/mês/ano.</p>
        </form>
        <div class="report-section"><h3>Recebido no período</h3><p class="muted">Nenhum pagamento neste período.</p></div>
        <div class="report-section"><h3>Margem dos pedidos entregues</h3><p class="muted">Nenhum pedido entregue neste período.</p></div>
      </section>
    </div>`;
}

function preview() {
  return `<section class="preview" aria-labelledby="previa">
    <div class="section-heading"><h2 id="previa">Prévia da loja</h2><div class="segmented" aria-label="Dispositivo da prévia">${['Computador', 'Celular'].map((device) => `<button type="button" data-command="device:${device}" aria-pressed="${state.device === device}">${device}</button>`).join('')}</div></div>
    <p class="muted small">A prévia mostra os blocos marcados No portal. Selecione um bloco para editar.</p>
    <div class="storefront ${state.device === 'Computador' ? 'wide' : ''}">
      <button class="store-edit preview-brand" data-command="section:Cabeçalho"><strong>Iron Garage 6</strong></button>
      <div class="store-tabs">${['Kits prontos', 'Monte o seu'].map((tab) => `<button type="button" data-command="shop:${tab}" aria-pressed="${state.shopTab === tab}">${tab}</button>`).join('')}</div>
      <button class="store-edit" data-command="section:Catálogo"><strong>${state.shopTab}</strong></button><p class="preview-content">Nada disponível no momento.</p>
      <div class="tracking"><h3>Acompanhar pedido</h3><p>Veja o andamento da sua encomenda.</p><label class="small">Link do pedido<input placeholder="Cole o link aqui" type="url"></label>${button("Abrir pedido de exemplo", "public-tracking", "track")}</div>
    </div>
  </section>`;
}

function editorSettings() {
  if (state.section !== 'Modelo') {
    return `<section class="surface pad editor-settings"><h2>${state.section}</h2>
      ${state.section === 'Identidade e cores' ? '<p class="muted">Estilo da página: Esportiva</p>' : '<p class="muted">Veja este bloco na prévia da loja.</p>'}
      <p class="small muted">Campo ilustrativo do protótipo.</p></section>`;
  }
  return `<section class="surface pad editor-settings"><h2>Modelo do negócio</h2><p class="muted">O modelo define as palavras usadas na loja.</p>
    <div class="model-list">${models.map(([name, terms]) => `<div class="model-row"><div><h3>${name}</h3><p class="small muted">${terms}</p></div>${state.model === name ? badge('Em uso') : `<button type="button" data-command="model:${name}" aria-label="Usar modelo ${name}">Usar modelo</button>`}</div>`).join('')}</div>
  </section>`;
}

function shop() {
  return `
    <div class="page-header portal-toolbar">
      <div><div class="title-row"><h1>Página da loja</h1>${badge(state.live ? 'No ar' : 'Em preparação', state.live ? '' : 'blue')}</div>
        <p class="muted"><span class="code">iron-garage-6.encomendo.exemplo</span> · Estilo Esportiva</p></div>
      <div class="actions">${button('Copiar link', 'copy')}${button(state.live ? 'Tirar do ar' : 'Publicar', 'publication', 'quiet')}${button('Gerenciar estilo', 'style', 'quiet')}</div>
    </div>
    <div class="editor">
      <nav class="editor-nav" aria-label="Seções da página da loja">${sections.map((section) => `<button type="button" data-command="section:${section}" aria-pressed="${state.section === section}">${section}</button>`).join('')}</nav>
      ${preview()}${editorSettings()}
    </div>`;
}

function render(focus = '') {
  const current = page();
  const renderPage = { pedidos: order, clientes: clients, financeiro: finance, loja: shop };
  chrome();
  main.innerHTML = `<div class="wrap">${renderPage[current]()}</div>`;
  if (focus) {
    const next = Array.from(document.querySelectorAll('[data-command]')).find((item) => item.dataset.command === focus);
    (next || main).focus({ preventScroll: true });
  }
}

function announce(message) {
  toast.textContent = message;
  toast.hidden = false;
  clearTimeout(announce.timer);
  announce.timer = setTimeout(() => { toast.hidden = true; }, 3500);
}

function promptDialog(title, body, submitLabel, submit, returnFocus) {
  dialog.innerHTML = `<form method="dialog"><h2 id="dialog-title">${title}</h2>${body}
    <div class="actions"><button type="button" data-command="close">${submit ? 'Cancelar' : 'Fechar'}</button>
    ${submit ? `<button type="submit" class="primary">${submitLabel}</button>` : ''}</div></form>`;
  const form = dialog.querySelector('form');
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    if (!submit) return;
    const result = submit(new FormData(form));
    if (result !== false) {
      dialog.close();
      render(returnFocus);
    }
  });
  dialog.showModal();
}

document.addEventListener('click', async (event) => {
  const control = event.target.closest('[data-command]');
  if (!control) return;
  const [command, value] = control.dataset.command.split(':');
  const show = (title, body, label, callback, focus = control.dataset.command) =>
    promptDialog(title, body, label, callback, focus);
  switch (command) {
    case 'menu': {
      const isOpen = sidebar.classList.toggle('open');
      control.setAttribute('aria-expanded', String(isOpen));
      if (isOpen) sidebar.querySelector('a').focus();
      break;
    }
    case 'close': dialog.close(); break;
    case 'tracking':
      show('Informar código de rastreio', '<p>Ao salvar o código, o pedido passa para Enviado.</p><label>Código de rastreio<input name="code" required minlength="3" maxlength="80" autofocus autocomplete="off"></label>', 'Salvar e marcar como Enviado', (data) => {
        const code = data.get('code').trim();
        if (code.length < 3) {
          const input = dialog.querySelector('[name="code"]');
          input.setCustomValidity('Informe um código com pelo menos três caracteres.');
          input.addEventListener('input', () => input.setCustomValidity(''), { once: true });
          input.reportValidity();
          return false;
        }
        state.tracking = code;
        announce('Pedido marcado como Enviado.');
      }, 'order-options');
      break;
    case 'label':
      show('Comprar etiqueta', '<p>Correios SEDEX · R$ 11,63</p><p>Esta prévia simula a compra. Nenhuma cobrança será feita.</p>', 'Simular compra', () => {
        state.tracking = 'BR012345678EX';
        announce('Etiqueta simulada. Pedido marcado como Enviado.');
      }, 'order-options');
      break;
    case 'whatsapp':
      show('Abrir conversa no WhatsApp', '<p>Esta prévia usa um contato fictício.</p>');
      break;
    case 'public-tracking':
      show('Acompanhar pedido', `<p>Pedido P-0002 · ${state.tracking ? 'Enviado' : 'Pronto'}</p><p>Entrega prevista para <strong>${brDate(state.date)}</strong>.</p>`);
      break;
    case 'date':
      show('Alterar data', `<label>Entrega prevista<input type="date" name="date" required value="${state.date}"></label>`, 'Salvar data', (data) => {
        state.date = data.get('date'); announce('Data atualizada na prévia.');
      });
      break;
    case 'order-options':
      show('Mais ações', '<p>As demais transições dependem do fluxo da loja.</p><a href="#clientes" data-command="close">Ver cadastro do cliente</a>');
      break;
    case 'unlink':
      show('Desvincular da conta do cliente', '<p>O pedido deixa de aparecer na conta dessa cliente.</p>', 'Desvincular', () => {
        state.linked = false; announce('Pedido desvinculado na prévia.');
      }, 'order-options');
      break;
    case 'installed':
      state.installed = true; render('order-options'); announce('Item marcado como instalado.'); break;
    case 'client': {
      const client = customers[Number(value)];
      show(safe(client.name), `<p>WhatsApp <strong>${safe(client.phone)}</strong></p><p>Último pedido <strong>${client.last || '—'}</strong></p>${value === '0' ? '<a href="#pedidos" data-command="close">Abrir pedido P-0002</a>' : ''}`);
      break;
    }
    case 'new-client':
      show('Novo cliente', '<label>Nome<input name="name" required maxlength="100" autocomplete="off"></label><label>WhatsApp<input name="phone" type="tel" required maxlength="24" autocomplete="off"></label>', 'Salvar cliente', (data) => {
        const name = data.get('name').trim();
        const phone = data.get('phone').trim();
        const invalid = !name ? ['name', 'Informe o nome do cliente.']
          : phone.replace(/\D/g, '').length < 10 ? ['phone', 'Informe o DDD e o número do WhatsApp.'] : null;
        if (invalid) {
          const input = dialog.querySelector(`[name="${invalid[0]}"]`);
          input.setCustomValidity(invalid[1]);
          input.addEventListener('input', () => input.setCustomValidity(''), { once: true });
          input.reportValidity();
          return false;
        }
        customers.push({ name, phone, last: '' });
        state.search = '';
        announce('Cliente adicionado à prévia.');
      });
      break;
    case 'device': state.device = value; render(control.dataset.command); break;
    case 'shop': state.shopTab = value; render(control.dataset.command); break;
    case 'section': state.section = value; render(control.dataset.command); break;
    case 'model':
      show('Alterar modelo do negócio', `<p>Usar as palavras do modelo <strong>${safe(value)}</strong> na loja?</p>`, 'Usar modelo', () => {
        state.model = value; announce('Modelo atualizado na prévia.');
      }, 'section:Modelo');
      break;
    case 'publication':
      show(state.live ? 'Tirar do ar' : 'Publicar', '<p>A alteração é simulada nesta prévia.</p>', state.live ? 'Tirar do ar' : 'Publicar', () => {
        state.live = !state.live; announce(state.live ? 'Loja publicada na prévia.' : 'Loja retirada do ar na prévia.');
      });
      break;
    case 'copy': {
      const url = 'https://iron-garage-6.encomendo.exemplo';
      try {
        await navigator.clipboard.writeText(url);
        announce('Link de exemplo copiado.');
      } catch {
        show('Link da loja', `<label>Copie o link de exemplo<input value="${url}" readonly autofocus></label>`);
        dialog.querySelector('input').select();
      }
      break;
    }
    case 'style':
      show('Gerenciar estilo', '<p>Estilo da página: Esportiva.</p><p>Importar e exportar ficam neste grupo no produto.</p>');
      break;
  }
});

document.addEventListener('input', (event) => {
  if (['from', 'to'].includes(event.target.id)) event.target.setCustomValidity('');
  if (event.target.id === 'client-search') {
    state.search = event.target.value;
    document.querySelector('#client-results').innerHTML = clientResults();
  }
});

document.addEventListener('change', (event) => {
  const field = event.target;
  if (field.id === 'period') {
    state.period = field.value;
    if (state.period === 'current') [state.from, state.to] = ['2026-12-01', '2026-12-05'];
    if (state.period === 'previous') [state.from, state.to] = ['2026-11-01', '2026-11-30'];
  } else if (['from', 'to'].includes(field.id)) {
    const entered = field.value.trim();
    const iso = entered.split('/').reverse().join('-');
    const milliseconds = Date.parse(iso + 'T00:00:00Z');
    if (!/^\d{2}\/\d{2}\/\d{4}$/.test(entered) || !Number.isFinite(milliseconds) ||
        new Date(milliseconds).toISOString().slice(0, 10) !== iso) {
      field.setCustomValidity('Informe uma data válida no formato dia/mês/ano.');
      field.reportValidity();
      return;
    }
    if ((field.id === 'from' && iso > state.to) || (field.id === 'to' && iso < state.from)) {
      field.setCustomValidity('A data inicial deve ser anterior ou igual à data final.');
      field.reportValidity();
      return;
    }
    state[field.id] = iso;
    state.period = 'custom';
  } else {
    return;
  }
  render();
  document.getElementById(field.id).focus();
});

document.addEventListener('submit', (event) => {
  if (event.target.matches('.period-form')) event.preventDefault();
});

document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && sidebar.classList.contains('open')) {
    sidebar.classList.remove('open');
    const menu = document.querySelector('[data-command="menu"]');
    menu.setAttribute('aria-expanded', 'false');
    menu.focus();
  }
});

window.addEventListener('hashchange', () => {
  document.querySelector('[data-command="menu"]').setAttribute('aria-expanded', 'false');
  sidebar.classList.remove('open');
  render();
  window.scrollTo(0, 0);
  main.focus({ preventScroll: true });
});
render();
