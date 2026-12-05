# Encomendo — design document

Nov 24, 2026 · @Berg

## Overview

Encomendo is a SaaS for small Brazilian businesses that sell made-to-order products: the client builds an order, the business buys or makes only what was sold, and everyone knows when it will be ready.

It started as a spin-off of the Techni Sistemas repair-shop system, designed for a custom motorcycle parts shop, and grew into a multi-niche product.

- **Who uses it:** the owner or attendant, in the web app or the Android app (both management apps with the same features; iOS is postponed), and the end client, who uses the store's page (for example altarpm.encomendo.com.br). Login is optional for clients: an account shows all their orders from every Encomendo store.
- **Problem it solves:** buying parts before the client commits ties up money, and promising a date without knowing supplier lead times leads to late deliveries and constant "when is it ready?" calls.
- **Core promise:** a delivery date calculated from the real lead time of every item, a warning before it slips, and a client page that answers the question on its own.
- **UI language:** Brazilian Portuguese. Same design system as the Repair Shop project.

## How it works

An order moves in six steps. By default nothing is bought before the client pays the deposit (sinal); the owner can change this. The owner can also stop asking for a sinal, for the whole store or per item; an order with no sinal is confirmed when it is made (ADR 0039).

1. **Cliente escolhe:** a ready kit, or builds his own ("Monte o seu") from the catalog.
2. **Pedido e sinal:** the system calculates the delivery date; the client pays the deposit.
3. **Compras geradas:** items to buy are grouped by supplier and sent through a free WhatsApp (wa.me) link.
4. **Itens chegando:** each item has an expected date; an alert fires if it passes the limit.
5. **Montagem:** starts when every item has arrived and been checked.
6. **Entrega ou retirada:** the client pays the balance; the order is delivered or picked up; photos stay in the history.

### Deadline formula

```latex
\text{Entrega} = \text{dia do sinal} + \text{item mais lento} + \text{montagem} + \text{margem de segurança}
```

- **Precisa chegar até** (arrival limit) = delivery date − assembly days. The last day an item can arrive without making the client late.
- **Pode atrasar:** the supplier's expected date is after the arrival limit.
- **Atrasada:** the expected date passed and the item has not arrived.
- Example, Kit Scrambler CB 500X: 15 days (leather seat, the slowest) + 3 assembly + 2 margin = 20 days.

### Life of an item

A comprar → Enviada ao fornecedor → Em produção / em trânsito → Recebida → Instalada. Alerts sit on top of the status, always with an icon and a word.

### System rules

- A purchase only goes out after the deposit is paid (the owner can change this).
- Every purchase line points to one order and one client (or to stock, see Product direction).
- A ready kit has a fixed price. On each kit the owner chooses what a swap does: keep the discount (kit price − removed item + new item, both at single-item price; the default) or lose it (the sum of single-item prices). Either way the date is recalculated.
- The client never sees suppliers, costs or "Pode atrasar"; the owner warns him by WhatsApp when the date changes.
- The supplier message never carries the client's name or phone.
- A client account sees its orders from every store, but a store never sees a client's orders at other stores.
- Encomendo does not replace WhatsApp conversations: it opens them with wa.me links (message prefilled) and keeps the links in the order history.

## Screens

Ten screens are drawn on the [design canvas](https://claude.ai/artifact/MvmDDtPSwjrSVhy4nzvzAa) with example data from a motorcycle shop; two more are specified in the GPT prompt but not drawn yet.

| Screen | Device | What it shows |
| --- | --- | --- |
| Fluxo e regras | Canvas board | The 6-step flow, deadline formula, item lifecycle and system rules |
| Hoje (was Painel) | Web | Summary cards, orders sorted by delivery date with items received, "Precisa de você" alerts, today's purchases |
| Pedido P-0231 | Web | Item × deadline timeline (today, arrival limit, assembly, delivery), delay banner, 3 ways to fix the late seat, values with cost and margin visible only to the owner |
| Compras | Web | Items to buy grouped by supplier, each tied to its order and client; WhatsApp message preview; supplier's promised date |
| Catálogo | Web | Items with supplier, lead time, cost, price, margin, "No portal" switch; drawer with client options and a backup supplier |
| Editar kit | Web | Kit items, which ones the client may swap, kit price vs single-item sum, margin, calculated lead time |
| Cliente: escolher | Phone | Client's motorcycle, "Kit pronto" or "Monte o seu", available kits |
| Cliente: Monte o seu | Phone, interactive | Category chips, add/remove items; total, deposit and ready-by date update live |
| Cliente: acompanhar | Phone | Delivery forecast, steps, items in plain words, payment summary, WhatsApp button |
| Dono: receber itens | Android (workshop) | Checklist of what arrived, photos of item and invoice, "Tudo certo / Com defeito", tells when an order is complete |
| Produção | Web, not drawn | Kanban for in-house items with weekly capacity |
| Cliente: minhas encomendas | Phone, not drawn | Login (optional, email code or Google), then every order from every Encomendo store with status and forecast |
| Construtor do portal | Web, not drawn | Template choice, logo, brand color, cover photo, sections on/off, live phone preview |

## Product direction

Encomendo serves many niches: each business builds its client portal from a niche template and can buy to order, keep stock, or make items in-house.

### Sourcing chosen per item

One order can mix all three (a furniture shop makes cabinets, keeps hinges in stock and orders glass), so the sourcing mode belongs to each catalog item, not to the business.

| Mode | When the item is ready | What it adds |
| --- | --- | --- |
| Sob encomenda | Supplier lead time | Purchase line tied to the order |
| Estoque | Immediately, if enough is on hand (reserved for the order); otherwise supplier lead time + "sem estoque" warning | Reservations, minimum-quantity alert, restock purchases tied to "estoque" |
| Produção própria | Production time + wait for free capacity | Production board (kanban) and a weekly capacity number |

The deadline formula stays the same: delivery = latest ready date among the order's items + assembly + safety margin.

### Templates and portal builder

- A template is a niche preset: categories, item fields ("Serve em": motorcycle model, roof type, room), default sourcing per category, sample kits and wording. Configuration, not separate code.
- Each store page lives at its own subdomain (for example altarpm.encomendo.com.br) and is the only thing the client sees.
- The portal builder stays limited: a page style, logo, brand color, cover photo (with its title, text, button and framing), and sections on or off (Kits prontos, Monte o seu, Acompanhar pedido). There is **one controlled layout per style, one shared commerce implementation** (ADR 0036): a template may offer several styles (Motos has Custom, Clássica and Esportiva), "Padrão" is the layout every store has today, and the owner never uploads HTML, CSS or scripts. Status colors and contrast stay fixed so every portal stays readable, and ordering, prices, dates and tracking are the same under every style.

## Naming

The product is called **Encomendo** ("I order"): specific to what it does, not tied to a niche, and as a made-up word more likely to be registrable. INPI (classes 9 and 42), the .com.br domain and the Instagram handle still need checking.

**Slogan:** Venda primeiro. Compre o necessário. Entregue com confiança.

Alternatives considered: No Prazo, Pronto Quando, Sob Medida (too common), Monte, Techni Encomendas (family brand, cheaper if starting with automotive niches only).

### Menu

Hoje · Pedidos · Compras · Produção · Estoque · Catálogo · Clientes · Financeiro. Produção and Estoque appear only when the business turns them on.

| Before (canvas) | After | Why |
| --- | --- | --- |
| Painel | Hoje | It is the "what needs me today" screen |
| Fornecedores (menu item) | Tab inside Compras | Both opened the same screen |
| Catálogo + Kits | Catálogo, tabs Itens and Kits | A kit is a bundle of catalog items |
| Chegada limite | Precisa chegar até | Says what it means |
| Em risco | Pode atrasar | Clear next to "Atrasada" |
| Folga | Margem de segurança | "Folga" can read as a day off |
| Marcar como pedido | Marcar como enviada ao fornecedor | "Pedido" meant both client and supplier orders |
| Montar meu kit | Monte o seu | Shorter, works in any niche |

### Words set by the template

- **Peças:** Produtos, Itens, Módulos (furniture), Componentes (PCs)
- **Moto (what it fits):** Ambiente, Telhado, Plataforma
- **Montagem:** Instalação, Produção, Entrega

### Roles

A store's team (Equipe) has four roles (ADR 0017). Each person has one role per store.

| Role (code) | Shown as | Can do (docs/architecture.md 5.4) |
| --- | --- | --- |
| `owner` | Dono | Everything, finance, billing, the status workflow; one per store |
| `admin` | Admin | Catalog, suppliers, purchasing, orders, stock, production, portal, the team except the owner |
| `staff` | Funcionário | Orders, receiving, production stages; reads catalog and stock |
| `viewer` | Visualizador | Reads only, without costs or margins |

### Account and store screens (staff)

The exact wording of the screens that start, move and end a staff session. Web and Android use the same text. `{…}` is filled in by the app.

**Messages any of these screens can show**

| When | Text |
| --- | --- |
| A field to fix, empty or refused by the server (above the form) | Confira os campos destacados. |
| No connection | Sem conexão com o servidor. Confira a internet e tente de novo. |
| Server failure (5xx) | O servidor não respondeu. Tente de novo em instantes. |
| Too many attempts (429) | Muitas tentativas. Tente de novo em {wait}. |
| Any other refusal | The pt-BR `title` the API sent. |
| A password rule (hint under the field) | Pelo menos 8 caracteres. |

- `{wait}` comes from `Retry-After`: under 60 seconds it is "1 segundo" or "N segundos"; from 60 on it is minutes, rounded up, "1 minuto" or "N minutos". Without the header it is "1 minuto".
- When the session could not be restored on load (offline or a server failure), the connection or server message shows above the form on every screen below.

**Password fields (every screen below)**

- Each password field has a button inside it, on the right: "Mostrar senha" shows what was typed, then "Ocultar senha" hides it again. It is never a submit button.
- Wherever a new password is chosen (Criar conta, Esqueci a senha, a Convite with a new account), it is typed twice. The second field is "Confirmar senha" ("Confirmar nova senha" in Esqueci a senha). It is checked in the form only, because the API takes the password once:
  - empty: "Repita a senha." ("Repita a nova senha.");
  - different: "As senhas não são iguais."
- Entrar and a Convite for an existing account keep one field.

**Entrar (login)**

- Title and button: "Entrar". Fields: "E-mail", "Senha". Links: "Esqueci a senha", "Criar conta".
- Empty fields: "Informe seu e-mail.", "Informe sua senha."
- Wrong email or password: "E-mail ou senha incorretos."
- After a password reset: "Senha alterada. Entre com a nova senha."
- When the session could not be restored on load: the connection, server or rate-limit message.
  - Except after a rate limit, a button "Tentar de novo" asks for the session again (logging in again would start a new login). While it waits: "Tentando de novo…".
  - The page opens once the server answers with the session. If the server answers that there is none, the message goes and the login form stays.

**Criar conta (sign-up)**

- Title and button: "Criar conta". Fields: "Nome", "E-mail", "Senha" (hint "Pelo menos 8 caracteres."), "Confirmar senha". Link: "Já tenho conta".
- Empty fields: "Informe seu nome.", "Informe seu e-mail.", "Informe uma senha.", "Repita a senha."
- Email in use, next to the field: "Já existe uma conta com este e-mail."

**Lojas (store picker)**

- With stores: title "Escolha a loja", one button per store with its link `{slug}.encomendo.com.br` beside it, then "Criar outra loja".
- A suspended store (the platform suspends a store; decided by the user on 2026-11-26, ADR 0022):
  - stays in the list with "Suspensa" beside it, and cannot be entered;
  - choosing it shows "Esta loja está suspensa. Fale com o suporte do Encomendo." and stays on the picker;
  - when a screen inside the store learns that the store was suspended, it shows the same message and goes back to the picker.
- A store suspended for not paying Encomendo (ADR 0049) is different: it stays in the list with "Pagamento pendente" beside it and can be entered. The Dono lands on Configurações › Plano; everyone else sees "Esta loja está suspensa por falta de pagamento do Encomendo. Fale com o Dono da loja." with "Trocar de loja" ("Planos e assinatura").
- Without stores: title "Crie sua loja".
- Create form: fields "Nome da loja" and "Link da loja", button "Criar loja"; "Sair" below.
  - Link hint: "Use de 3 a 40 letras minúsculas, números e hífens." until the link is valid, then "Sua loja ficará em {link}.encomendo.com.br."
  - Empty fields: "Informe o nome da loja.", "Informe o link da loja."
  - Link in use, next to the field: "Este link já está em uso. Escolha outro."
  - The Dono of a store suspended for not paying Encomendo (ADR 0049 C28), above the button: "Uma loja sua está suspensa por falta de pagamento. Reative-a em Configurações › Plano antes de criar outra."
- A store the member no longer belongs to: "Você não faz mais parte desta loja."
- In the menu: "Trocar de loja", only for members of two or more stores.

**Esqueci a senha**

- Title "Esqueci a senha". First step: "Informe o e-mail da sua conta. Enviaremos um código para você criar uma nova senha.", field "E-mail", button "Enviar código". Empty field: "Informe seu e-mail."
- Second step, the same whether or not the account exists: "Se houver uma conta com {e-mail}, enviamos um código de 6 dígitos. Ele vale por 10 minutos."
  - Fields "Código", "Nova senha" (hint "Pelo menos 8 caracteres.") and "Confirmar nova senha", button "Alterar senha".
  - Buttons "Enviar outro código" (then "Se houver uma conta com {e-mail}, enviamos um novo código. O anterior deixou de valer.") and "Usar outro e-mail".
  - "Informe os 6 dígitos do código.", "Informe a nova senha.", and next to the code: "Código errado ou vencido. Confira o e-mail ou peça um novo código."
- Link: "Voltar para o login".

**Convite (accepting an invitation)**

- While loading: "Verificando o convite…"
- Title: "Entrar na equipe da loja {loja}".
  - New account: "Convite para {e-mail}. Crie sua conta para aceitar.", fields "Nome", "Senha" (hint "Pelo menos 8 caracteres.") and "Confirmar senha". Empty fields: "Informe seu nome.", "Informe uma senha.", "Repita a senha."
  - Existing account: "Você já tem uma conta com {e-mail}. Entre com a sua senha para aceitar.", field "Senha", link "Esqueci a senha". Empty field: "Informe sua senha."
  - Button "Aceitar convite". Wrong password, next to the field: "Senha incorreta." Already in the store: "Você já faz parte desta loja."
- An invitation that no longer works, also when it runs out between opening and accepting: title "Convite indisponível", "Este convite não vale mais. Peça um novo a quem convidou você."
- A link without its token: title "Abra o convite pelo e-mail", "Este endereço não traz o convite. Abra de novo o link que chegou no seu e-mail."
- When the invitation cannot be read for another reason (offline, 5xx, 429): title "Convite", the matching message from the table above, button "Tentar de novo".
- Link: "Entrar".

**Menu**

- The store's name under the logo; the member's name and "Sair" at the foot.
- On a phone (640 px wide or less) the menu is a drawer: a top bar shows the button "Menu" and the store's name, and the drawer holds everything above, plus a button "Fechar menu". Choosing an entry closes it. *Drafted by Claude on 2026-11-27 for milestone 3.5, for the user to review: the words "Menu" and "Fechar menu".*
- When the server cannot be reached: "Não foi possível sair. {the connection or server message}"

### The Android app

The Android app opens the web admin, so every screen and word above is the web's (ADR 0029). The app shows only two pages of its own:

- **Offline:** when the admin cannot be loaded, "Sem conexão com o servidor. Confira a internet e tente de novo." and the button "Tentar de novo", which opens the admin again.
- **Old WebView:** when the phone's Android System WebView is too old to open the admin safely, "Para abrir o Encomendo, atualize o {WebView} deste aparelho na Play Store e abra o app de novo." and the button "Atualizar na Play Store", which opens that app's Play Store page. `{WebView}` is the name the phone gives it, usually "Android System WebView". *Drafted by Claude on 2026-11-27 in step 3.5.2, for the user to review.*

### Equipe (the team)

Only for roles with `members:manage` (Dono, Admin): the menu entry "Equipe" is hidden from the others. Role names are in "Roles" above.

- **Title** "Equipe". Table "Nome", "E-mail", "Papel", and an "Ações" column read only by screen readers. The signed-in member's row says "(você)" after the name.
  - The owner's row shows "Dono" and nothing to change: the owner's role never changes and the owner is never removed.
  - Other rows: the role as a choice of Admin, Funcionário, Visualizador (read aloud as "Papel de {nome}"), and "Remover".
  - Picking a role only drafts it. "Alterar papel" appears once it differs, and saves it. On the member's own row it asks first: "Você deixará de gerenciar a equipe.", buttons "Cancelar" and "Confirmar".
  - "Remover" asks first: "Remover {nome} da equipe?" (own row: "Você sairá da equipe e perderá o acesso a esta loja."), buttons "Cancelar" and "Confirmar remoção".
  - Screen readers hear each row's buttons with the person: "Alterar papel de {nome}", "Remover {nome}".
  - "Carregar mais" when the team runs past one page. While loading: "Carregando a equipe…"
- **After a change:** "{nome} agora é {papel}.", "{nome} saiu da equipe."
- **When a change fails:** the message shows in that row, such as "Você não tem mais permissão para gerenciar a equipe.", after which the screen leaves for Hoje once the session catches up, or a message from the table above. "Esta pessoa não faz mais parte da equipe." shows at the top instead, since that row goes when the list is read again. If the team could not be read at all: the message and "Tentar de novo".
- "Cancelar" puts things back as they were: a role question restores the role the member has.
- **Sheets (admin v2):** the team is the sheet "Membros" and the pending invitations the sheet "Convites pendentes"; on a wide screen the invite form is a sheet beside them.
- **Invite form** "Convidar para a equipe": fields "E-mail" and "Papel" (Funcionário unless another is chosen), button "Enviar convite".
  - "Informe o e-mail." Already on the team, next to the email: "Esta pessoa já faz parte da equipe."
  - Sent: "Convite enviado para {e-mail}." Saved but the email did not go out: 'O convite foi salvo, mas o e-mail não saiu. Use "Reenviar" para tentar de novo.'
- **"Convites pendentes"**: table "E-mail", "Papel", "Vale até" (dd/mm/aaaa), buttons "Reenviar" and "Cancelar convite" (read aloud with the email: "Reenviar convite para {e-mail}", "Cancelar convite para {e-mail}"); "Carregar mais convites".
  - After them: "Convite reenviado para {e-mail}.", "Convite para {e-mail} cancelado."
  - "Reenviar" whose email did not go out, in the row: 'O convite foi salvo, mas o e-mail não saiu. Use "Reenviar" para tentar de novo.' (the list is read again for the new expiry).
  - At the top, with the lists read again: "Este convite não está mais pendente.", or "Esta pessoa já faz parte da equipe." when the person joined meanwhile.

### Catálogo

Drafted by Claude on 2026-11-26 for milestone 3, for the user to review (ADR 0025). Web and Android use the same text. The messages in "Account and store screens" above (no connection, server failure, rate limit, another refusal) apply here too. `{Montagem}` is a niche word from the template, "Montagem" until templates exist.

**Who sees what**

- Every role sees the menu entry "Catálogo" (`catalog:read`).
- Only Dono and Admin (`catalog:write`) see buttons that change anything. The other roles see the same screens read-only.
- "Custo" and "Margem" show only to the Dono, and only because the API sends them. The other roles see neither the column nor the field.

**Tabs:** "Itens" and "Kits".

**Itens**

- Table: "Item", "Categoria", "Origem", "Fornecedor", "Prazo", "Custo", "Preço", "Margem", "No portal".
  - "Origem" is "Sob encomenda", "Estoque" or "Produção própria".
  - "Prazo" is "{n} dias" ("1 dia").
  - "Margem" is "{valor} ({n}%)", or "—" without a cost.
  - "No portal" is a switch, read aloud as "Mostrar {item} na página da loja".
- Above the table: the search field "Buscar item", the filter "Todas as categorias", the box "Mostrar arquivados", and the buttons "Novo item", "Categorias" and "Campos".
- While loading: "Carregando o catálogo…". At the end of a page: "Carregar mais".
- On the phone each row is a card with the same columns, one labelled line each (Categoria, Origem, Fornecedor, Prazo, Preço, and for the Dono Custo and Margem), then the "No portal" switch. Tapping a card opens the item.
- On Android a role that only reads opens the item as its details in labelled lines (name, category, origin, price, suppliers, fields, options) with the title "Item" and one "Fechar" button, not as disabled fields.
- Nothing is kept on the phone (ADR 0029): without a connection the catalog shows "Sem conexão com o servidor. Confira a internet e tente de novo.", as on the web.
- Empty catalog: "Nenhum item no catálogo ainda." with "Novo item". A search with no results: "Nenhum item encontrado."
- An archived row shows "Arquivado" beside the name.

**Item form** (drawer on the web, a full screen on the phone): title "Novo item" or "Editar item". While the item is read: "Carregando o item…". The fields are grouped under headings, with no boxes (admin v2): "Identificação" (name, description, category, "Serve em"), "Origem e prazo", "Preço" and "Na página da loja" (photos and "Mostrar na página da loja"); "Peso e medidas" and "Opções do cliente" keep their own headings. The kit form groups "Identificação", "Itens do kit" (with "Ao trocar um item"), "Preço e prazo", "Peso e medidas" and "Na página da loja".

- **Fields:**
  - "Nome";
  - "Descrição" (optional);
  - "Categoria" ("Sem categoria" unless one is chosen);
  - "Origem";
  - "Preço".
  - "Estoque" and "Produção própria" appear in "Origem" only when the store turned them on.
- **Sob encomenda and Estoque**, section "Fornecedor":
  - "Fornecedor principal", a choice of the store's suppliers plus "Novo fornecedor";
  - "Prazo do fornecedor (dias)";
  - "Custo" (Dono only).
  - "Adicionar fornecedor reserva" opens the same three fields under "Fornecedor reserva", with "Remover fornecedor reserva".
- **Produção própria:** "Dias de produção" and "Custo de produção" (Dono only).
- **"Novo fornecedor":**
  - fields "Nome do fornecedor" and "WhatsApp do fornecedor", with the hint "Com DDD, como (11) 98765-4321.";
  - button "Adicionar fornecedor";
  - empty fields: "Informe o nome do fornecedor.", "Informe o WhatsApp do fornecedor.";
  - an invalid number: "Confira o número: use DDD e 8 ou 9 dígitos.";
  - a name over 120 characters: "Use um nome de até 120 caracteres.";
  - a name with line breaks or other control characters: "Use um nome sem quebras de linha ou caracteres de controle.";
  - a name already in the store: "Já existe um fornecedor com este nome."
- **Campos:** one choice per store field, labelled with the field's name (such as "Serve em"). Several values may be picked.
- **"Opções do cliente":**
  - each option has "Nome da opção", the box "Obrigatória" and its choices;
  - each choice has "Escolha", "Acréscimo no preço" and "Dias a mais";
  - buttons "Nova opção", "Adicionar escolha", "Remover escolha", "Remover opção";
  - hint: "O cliente escolhe uma destas opções ao pedir. Dias a mais entram no prazo."
- **"Fotos":**
  - button "Adicionar fotos", hint "JPEG, PNG ou WebP, até 10 MB. A primeira é a capa.";
  - on the phone, "Adicionar fotos" asks "Da galeria" or "Tirar foto";
  - each photo has "Usar como capa" and "Remover foto"; the first shows "Capa" in place of "Usar como capa";
  - photos change at once, not with "Salvar", and belong to a saved item.
- **"Mostrar na página da loja"** (the "No portal" switch).
- **Buttons:** "Salvar" and "Cancelar". When editing, also "Arquivar", or "Restaurar" for an archived item.
- **Empty or wrong fields**, with "Confira os campos destacados." above the form:
  - "Informe o nome do item.", "Informe o preço.";
  - "Escolha o fornecedor principal.", "Informe o prazo do fornecedor.", "Use um prazo de 0 a 365 dias.", "Informe um custo de zero ou mais.", "O fornecedor reserva precisa ser outro.";
  - "Informe os dias de produção.";
  - "Informe o nome da opção.", "Adicione ao menos uma escolha.", "Já existe uma escolha com este nome."
  - Also: "Use um nome de até 120 caracteres.", "Use um nome sem quebras de linha ou caracteres de controle.", "Use uma descrição de até 2000 caracteres.", "Use um valor de até R$ 1.000.000.000,00.", "Escolha a origem do item.", "Escolha o fornecedor reserva.", "Produção própria não usa fornecedor.", "Use de 1 a 365 dias de produção.", "Dias e custo de produção só valem para produção própria.", "Escolha até 200 valores.", "Cada valor só pode ser escolhido uma vez.", "Use até 20 opções.";
  - options: "Use um nome de até 80 caracteres.", "Use até 50 escolhas.", "Informe a escolha.", "Use uma escolha de até 80 caracteres.", "Use uma escolha sem quebras de linha ou caracteres de controle.", "Informe um acréscimo de zero ou mais.", "Use de 0 a 365 dias a mais.";
  - photos: "Liste todas as fotos, cada uma uma vez." (the order sent when moving a photo).
- **Photos:**
  - "Esta foto passa de 10 MB.", "Use uma foto JPEG, PNG ou WebP.";
  - "Cada item pode ter até 8 fotos.";
  - "A foto não foi enviada. Tente de novo."
- **After saving:** "Item salvo.", "{item} foi arquivado.", "{item} voltou ao catálogo."
- **Refusals:**
  - archiving an item in a kit: "Este item está no kit {kit}. Tire-o do kit antes de arquivar.";
  - someone else saved first: "Outra pessoa alterou este item. Recarregue para ver a versão atual.", with the button "Recarregar".

**Categorias** (dialog)

- Title "Categorias" (while loading: "Carregando as categorias…"). A list in the store's order, with "Mover para cima", "Mover para baixo", "Renomear" and "Excluir". Button "Nova categoria", field "Nome da categoria".
- "Informe o nome da categoria.", "Já existe uma categoria com este nome."
- Also: "Use um nome de até 120 caracteres.", "Use um nome sem quebras de linha ou caracteres de controle.", "Use uma posição de zero ou mais."
- A category in use: "Esta categoria tem itens. Mude os itens de categoria antes de excluir."

**Campos** (dialog)

- Title "Campos dos itens" (while loading: "Carregando os campos…"), hint "Campos como \"Serve em\" ajudam o cliente a achar o que serve para ele."
- Each field has "Nome do campo" and its "Valores", with "Adicionar valor", "Remover valor" and "Excluir campo". Button "Novo campo".
- "Informe o nome do campo.", "Informe o valor.", "Este valor já existe neste campo."
- Also: "Use um nome de até 120 caracteres.", "Use um valor de até 80 caracteres.", "Use um valor sem quebras de linha ou caracteres de controle.", "Use até 200 valores por campo."
- Removing a value or a field in use asks first: "Remover {valor}? Ele sai de {n} itens e kits.", buttons "Cancelar" and "Remover".

**Also on the Itens screens** (added by Claude in step 3.12, for the user to review)

- Read-only roles: the item opens with the title "Item", the fields disabled and one button, "Fechar". "Categorias" and "Campos" open to read, without "Nova categoria", "Novo campo" or any button that changes anything. The "No portal" switch shows its state, disabled.
- The category filter is read aloud as "Filtrar por categoria". The table is read aloud as "Itens do catálogo".
- Leaving the item form with edits not saved (Cancelar, Escape or a click outside) asks "Descartar as alterações?", with "Continuar editando" (the keyboard lands here) and "Descartar".
- On an empty catalog only the toolbar's "Novo item" is the primary button; the one beside "Nenhum item no catálogo ainda." is a plain button.
- Item form:
  - "Descrição" is the label, with no "(opcional)": an empty one is allowed;
  - the choice of supplier starts at "Escolha o fornecedor"; the backup supplier's choice is labelled "Fornecedor reserva" and, left empty, says "Escolha o fornecedor reserva."; the group "Fornecedor reserva" has the same "Prazo do fornecedor (dias)" and "Custo" fields;
  - production days outside 1 to 365: "Use de 1 a 365 dias de produção.";
  - the "No portal" switch waits, disabled, while the change is saved;
  - the new supplier's number is typed with its DDD; the app sends it with 55 in front;
  - "Novo fornecedor" also has a "Cancelar" button;
  - options and choices are numbered for screen readers, "Opção 1", "Escolha 1";
  - an empty choice: "Informe a escolha.";
  - "Salvar" closes the form after "Item salvo.". A new item has no photos until it is saved: "Salve o item para adicionar fotos.";
  - photos are read aloud as "Foto {n}"; while a photo goes up: "Enviando a foto…". The first photo shows "Capa" instead of "Usar como capa";
  - a photo the server refuses as not JPEG, PNG or WebP, or over 10 MB: "Use uma foto JPEG, PNG ou WebP de até 10 MB.";
  - an item archived in a kit the API does not name: "Este item está em um kit. Tire-o do kit antes de arquivar.";
  - archiving an item that several kits hold: "Este item está nos kits {A}, {B} e {C}. Tire-o dos kits antes de arquivar."
- Categorias: a category that was deleted elsewhere meanwhile: "Esta categoria não existe mais."; renaming shows a field "Novo nome de {categoria}" with "Salvar" and "Cancelar"; the dialog closes with "Fechar". The buttons are read aloud with the category, as "Mover {categoria} para cima", "Renomear {categoria}", "Excluir {categoria}".
- Campos:
  - each field has "Salvar campo" (nothing is saved until then); its values are "Valor 1", "Valor 2" …, with "Remover valor";
  - removing a field whose values are in use asks first: "Remover {campo}? Seus valores saem dos itens e kits que os usam." (no count: the API counts each value, and adding them up would count an item twice);
  - a field name already used: "Já existe um campo com este nome.";
  - the question is read out as the group "Confirmar remoção", with the keyboard on "Cancelar"; "Remover" is not the primary button;
  - a field deleted elsewhere meanwhile: "Este campo não existe mais."

**Kits**

- Table: "Kit", "Itens", "Preço do kit", "Soma avulsa", "Margem", "Prazo", "No portal". Button "Novo kit". Empty: "Nenhum kit ainda."
- **Kit editor**, title "Novo kit" or "Editar kit":
  - **Fields:** "Nome", "Descrição" (optional), "Preço do kit".
  - **"Itens do kit":** "Adicionar item". Each row has the item, "Quantidade", the box "Cliente pode trocar" and "Remover do kit".
  - **A swappable item** shows "Pode trocar por", a choice of several items, with "Sugestões da categoria {categoria}" first.
  - **"Ao trocar um item":**
    - "Manter o desconto do kit" (the default), hint "Preço do kit − item retirado + item novo, pelos preços avulsos.";
    - "Cobrar a soma dos itens avulsos", hint "O kit trocado custa a soma dos preços avulsos dos seus itens."
  - **Days:**
    - "Dias de {Montagem}" and "Margem de segurança (dias)";
    - each with the hint "Padrão da loja: {n} dias" and blank to use it.
  - **Totals, from the API:**
    - "Soma dos itens avulsos: {valor}";
    - "Desconto do kit: {valor}";
    - "Margem: {valor} ({n}%)" (Dono only);
    - "Prazo calculado: {n} dias (item mais lento {a} + {Montagem} {b} + margem de segurança {c})".
  - **Other sections:** "Campos", "Fotos", "Mostrar na página da loja", "Salvar", "Cancelar", "Arquivar" / "Restaurar", as for items.
- **Kit errors:**
  - "Informe o nome do kit.", "Informe o preço do kit.";
  - the name, description and amount-too-high messages are those of items;
  - "Escolha o que acontece ao trocar um item.", "Use de 0 a 60 dias.", "Use até 50 itens no kit.", "Escolha um item do catálogo.", "Este item já está no kit.", "Use uma quantidade de 1 a 99.";
  - "Só itens que o cliente pode trocar têm alternativas.", "O item não pode ser trocado por ele mesmo.", "Esta alternativa já foi escolhida.", "Use até 50 alternativas.";
  - "Adicione ao menos um item.";
  - "Escolha ao menos um item para a troca.";
  - "{item} está arquivado e não pode entrar no kit.";
  - "Outra pessoa alterou este kit. Recarregue para ver a versão atual."
- A kit price above the single-item sum shows, without blocking: "O preço do kit está acima da soma avulsa."

**Also on the Kits screens** (added by Claude in step 3.13, for the user to review)

- Tabs: "Itens" and "Kits" are a tab list; the arrow keys, Home and End move between them.
- Table: read aloud as "Kits do catálogo"; the box "Mostrar arquivados"; while loading "Carregando os kits…"; at the end of a page "Carregar mais". "Margem" is "{valor} ({n}%)", or "—" without a cost. An archived row shows "Arquivado" beside the name. On an empty list only the toolbar's "Novo kit" is the primary button.
- Read-only roles: the kit opens with the title "Kit", the fields disabled and one button, "Fechar". The "No portal" switch shows its state, disabled.
- "Itens do kit":
  - the picker is "Item a adicionar", starting at "Escolha o item", with the button "Adicionar item"; it lists non-archived items that are not in the kit yet, and when there are none it says "Nenhum item disponível para adicionar.";
  - "Remover do kit" is read aloud with the item, "Remover {item} do kit";
  - a row whose item was archived after the kit was saved shows "Arquivado";
  - under "Pode trocar por", an archived item that the row still names is listed as "{item} (arquivado)" so it can be unticked; the items after the suggestions are under "Outros itens", and an item with no category gets one list with no heading.
- Quantity and days:
  - "Quantidade" outside 1 to 99: "Use uma quantidade de 1 a 99.";
  - days outside 0 to 60: "Use de 0 a 60 dias.";
  - the store's default reads "Padrão da loja: 1 dia" or "Padrão da loja: {n} dias".
- The totals block is read aloud as "Totais do kit". It shows what the API sent with the kit as last saved; nothing is worked out on the screen:
  - a new kit: "Os totais e o prazo aparecem depois de salvar.";
  - a saved kit whose form has edits: "Os totais e o prazo mostram o último salvamento. Eles se atualizam depois de salvar.";
  - "Margem: —" when the Dono's kit has no cost to take a margin from.
- After "Salvar" the editor stays open on the saved kit, so the new totals show and a new kit can take photos: "Kit salvo.". "Arquivar" and "Restaurar" close it: "{kit} foi arquivado.", "{kit} voltou ao catálogo."
- Photos: "Salve o kit para adicionar fotos." and "Cada kit pode ter até 8 fotos."
- An archived item the API names, said once per item: "{item} está arquivado e não pode entrar no kit."; when it names none: "Um item do kit está arquivado e não pode entrar no kit." Restoring a kit holding an archived item says the same.
- Leaving the kit form with edits not saved asks "Descartar as alterações?", as for items.

**On the phone, for Kits** (added by Claude in step 3.16, for the user to review)

- "Catálogo" is one screen with the tabs "Itens" and "Kits" under its title; the open tab is kept when a form is closed.
- Each kit row is a card with one labelled line each: "Itens", "Preço do kit", "Soma avulsa", "Margem" (only when the API sent it, "{valor} ({n}%)" or "—"), "Prazo", then the "No portal" switch, read aloud as "Mostrar {kit} na página da loja". Tapping the card opens the kit. There is no search field. An archived card shows "Arquivado" beside the name.
- On an empty list "Novo kit" is the toolbar's primary button, and the one beside "Nenhum kit ainda." is a plain button. After a failed read: "Tentar de novo".
- Nothing is kept on the phone (ADR 0029): without a connection the kits show "Sem conexão com o servidor. Confira a internet e tente de novo.", as for items.
- A role that only reads opens the kit as its details in labelled lines (name, description, price, each item with its quantity and what it can be swapped for, "Ao trocar um item", the days, the totals, fields, "Mostrar na página da loja") with the title "Kit" and one "Fechar" button.
- The editor shows "Carregando o kit…" while it reads, and "Tentar de novo" if it cannot.
- The totals block has the visible heading "Totais do kit".
- "Quantidade" and "Cliente pode trocar" sit on each item's card; "Pode trocar por" is a list of boxes, with the headings "Sugestões da categoria {categoria}" and "Outros itens" as on the web. The two ways to swap are a choice of two ("Manter o desconto do kit", "Cobrar a soma dos itens avulsos"), each with its hint.
- "Salvar" shows "Kit salvo." at the top and stays on the kit; system Back is "Cancelar".

## Milestone 4 screens

Drafted by Claude on 2026-11-27 for milestone 4, for the user to review in the plan's PR (ADR 0030). Web and the Android shell use the same text. The messages in "Account and store screens" (no connection, server failure, rate limit, another refusal) apply here too. `{Montagem}` is the template's niche word, "Montagem" until templates exist. Status names come from the order's workflow and are never written here. Dates are "dd/mm/aaaa"; a weekday is added where it helps ("sex., 12/12/2026").

### Menu

Hoje · Pedidos · Catálogo · Clientes · Financeiro · Equipe · Configurações. "Clientes" needs `order:read`, "Financeiro" `finance:read` (Dono only), "Configurações" `settings:write` (Dono only).

### Configurações

- Title "Configurações". While loading: "Carregando as configurações…". Sections "Lista de status", "Prazos e sinal", "Compras", "Estoque e Produção", "WhatsApp da loja", "Fuso horário".
- **Lista de status:** hint "Os status que você e seus clientes veem em cada pedido. Vale para os pedidos novos; os pedidos que já existem continuam com a lista em que foram criados."
  - One choice per preset, with its name (such as "Encomenda com montagem") and its steps in order. Each step shows the staff name with its status badge and, under it, "O cliente vê: {client label}".
  - The current one is marked "Em uso". Button "Usar esta lista". After it: "Lista de status alterada. Os próximos pedidos usam {nome}." If the list no longer exists: "Esta lista de status não está mais disponível. Recarregue para ver as listas atuais."
- **Prazos e sinal:** "Sinal (%)", hint "Quanto o cliente paga para confirmar o pedido."; "Dias de {Montagem}"; "Margem de segurança (dias)", hint "Folga somada ao prazo para não prometer em cima da hora."
- **Compras:** box "Liberar compras antes do sinal", hint "Desligado: nada é comprado antes de o cliente pagar o sinal."
- **Estoque e Produção:** boxes "Usar Estoque" and "Usar Produção própria", hint "Desligados, os menus e as origens ficam escondidos."
- **WhatsApp da loja:** field with the hint "Com DDD, como (92) 99123-4567."
- **Fuso horário:** a choice of "Horário de Brasília", "Horário do Amazonas (Manaus)", "Horário do Acre (Rio Branco)", "Horário de Fernando de Noronha"; hint "Decide quando um dia começa para os prazos e alertas."
- Button "Salvar". After it: "Configurações salvas." Errors: "Use um sinal de 0 a 100%.", "Use de 0 a 365 dias.", "Confira o número: use DDD e 8 ou 9 dígitos.", and, when someone saved first, "Outra pessoa alterou as configurações. Recarregue para ver a versão atual."

### Clientes

- Button "Novo cliente" in the page header (only with `customer:write`), then the search "Buscar por nome ou WhatsApp" (placeholder "Nome ou WhatsApp"), then the table on a white sheet: "Nome" (the link that opens the customer), "WhatsApp", "Pedidos", "Último pedido" ("—" for a customer with no order). While loading: "Carregando os clientes…". Empty: "Nenhum cliente ainda." A search with no results: "Nenhum cliente encontrado." with the button "Limpar a busca", which empties the box and shows the whole list again. "Carregar mais".
- On the phone the search takes the full width, "Novo cliente" stays beside the title, and each row is a card with the name first and a caption on every other value; tapping opens the customer.
- **Customer form** (drawer; full screen on the phone), title "Novo cliente" or "Cliente":
  - "Nome", "WhatsApp" (hint "Com DDD, como (92) 99123-4567."), "E-mail" (optional), "Observações".
  - "Endereços": "Adicionar endereço"; each has "Nome do endereço" (such as "Casa"), "CEP", "Rua", "Número", "Complemento", "Bairro", "Cidade", "UF", and "Remover endereço".
  - Order of the drawer (admin v2): the contact fields ("Nome", "WhatsApp", "CPF ou CNPJ", "E-mail") first, then "Pedidos deste cliente" and "Novidades pelo WhatsApp" of a saved customer, then "Observações" and "Endereços". The read-only view lists the contact lines (name, WhatsApp, document, e-mail, addresses), then "Observações".
  - "Pedidos deste cliente": the orders, newest first (the highest number first), with number, status and "Entrega prevista". The drawer reads up to 500 orders; with more, it shows the 500 with the nearest delivery and says "Mostrando os 500 pedidos com entrega mais próxima."
  - Buttons "Salvar", "Cancelar". Read-only roles: title "Cliente", the details in labelled lines, and "Fechar".
- A customer that is not there (a wrong address): "Cliente não encontrado."
- Errors: "Informe o nome do cliente.", "Informe o WhatsApp do cliente.", "Confira o número: use DDD e 8 ou 9 dígitos.", "Já existe um cliente com este WhatsApp.", "Confira o e-mail.", "Confira o CEP: use 8 dígitos.", "Escolha a UF.", "Use até 10 endereços.", "Use um nome de até 120 caracteres.", "Use observações de até 2000 caracteres.", and for each address "Informe o nome do endereço.", "Use um nome de endereço de até 40 caracteres.", "Informe a rua.", "Use uma rua de até 200 caracteres.", "Use um número de até 20 caracteres.", "Use um complemento de até 100 caracteres.", "Use um bairro de até 100 caracteres.", "Informe a cidade.", "Use uma cidade de até 100 caracteres.", "Outra pessoa alterou este cliente. Recarregue para ver a versão atual."
- After saving: "Cliente salvo."

### Pedidos

- Title "Pedidos". Tabs: "Ativos", then one per status of the store's current list, then "Entregues" and "Cancelados". Search "Buscar por número ou cliente". Filter "Só com alerta". Button "Novo pedido". A link from Hoje may preset a phase: the list then shows a chip with the word of that phase in the store's own list and a ×, such as "Aguardando sinal ×", which takes the filter off. With no result: "Nenhum pedido encontrado." (never "Nenhum pedido ainda." while a filter is on).
- The search and filters are on the page's ground above one white sheet that holds the tabs, the chip and the table; the sheet's rows are the order's number, customer, status and promised date first, then the secondary figures. Table "Pedido", "Cliente", "Status", "Entrega prevista", "Itens prontos", "Total". "Pedido" shows the number in mono (P-0231). "Itens prontos" is "{a} de {b}". An alert sits on top of the status: "Pode atrasar" or "Atrasada", with its icon. On the phone the tab row scrolls to the open tab, so the active filter is never out of sight.
- While loading: "Carregando os pedidos…". Empty: "Nenhum pedido ainda." with "Novo pedido". No results: "Nenhum pedido encontrado." "Carregar mais".
- On the phone each order is a card: number and status (with its alert), then "Cliente", "Entrega prevista", "Itens prontos", "Total".

### Novo pedido and Alterar pedido

- Title "Novo pedido" or "Alterar pedido P-0231". The form is one white sheet per group, in the order the order is made: Cliente, Itens, Entrega and Valores. "Resumo", the approval and the buttons are one column after them: on a wide screen it is on the right and stays in view while the fields change; on a narrow one it comes after the groups, so the summary is always before the button that saves.
- **Cliente:** "Buscar cliente" (name or WhatsApp), or "Novo cliente" with "Nome" and "WhatsApp" and the button "Criar cliente" (which only takes the two fields: the customer is made, or found by its WhatsApp, when the order is saved). "Informe o cliente do pedido." Once chosen: the name and WhatsApp, with "Trocar cliente" (not when changing an order). A search with nothing: "Nenhum cliente encontrado."
- **Itens:** "Adicionar kit" and "Adicionar item".
  - A kit shows its items; a swappable one has "Trocar" with the kit's alternatives. A swap shows "{item} no lugar de {item}".
  - Each item has "Quantidade" (1 to 99); a kit line is one kit (add the kit again for another). Each item or kit has its client options ("Escolha uma opção" for a required one: "Escolha {opção}."), and "Remover".
  - "Adicione ao menos um item ou kit." "{item} está arquivado e não pode entrar no pedido." "Use uma quantidade de 1 a 99."
  - "Adicionar kit" and "Adicionar item" open a list with "Buscar kit" or "Buscar item", the price of each, "Nenhum kit encontrado." or "Nenhum item encontrado.", and "Fechar". A line shows what the quote said of it: its price and "{item}: previsto para {data}".
- **Entrega:** a choice of "Retirada na loja" and "Entrega". "Entrega" shows "Endereço" (the customer's, or "Novo endereço") and "Frete". "Escolha o endereço de entrega." "Novo endereço" shows the address fields of Clientes; the address is saved on the customer with the order (anyone who can make orders; ADR 0030, Amendments).
- **Valores** (Dono and Admin only change these): "Desconto", "Sinal (%)" with the hint "Padrão da loja: {n}%", "Dias de {Montagem}" and "Margem de segurança (dias)", each "Padrão da loja: {n} dias".
  - "O desconto não pode passar do valor dos itens." "Use um sinal de 0 a 100%." "Use de 0 a 60 dias." "Confira o valor." (a discount or freight that is not an amount).
- **Resumo**, always from the API ("Calculando…" while it waits; "Os valores aparecem quando o pedido tiver itens." before that): "Itens: {valor}", "Frete: {valor}", "Desconto: −{valor}", "Total: {valor}", "Sinal ({n}%): {valor}" (since milestone 11 the sinal is a percent of the items less the discount: the frete never enters it, ADR 0038), "Entrega prevista: {data}" ("{n} dias depois do sinal"), and for the Dono "Custo: {valor}" and "Margem: {valor} ({n}%)" ("—" when the order has no cost to give). The other roles never see the last two.
- Buttons, the main one first: "Salvar e enviar ao cliente" (moves the order to the next status and opens WhatsApp with the tracking link), "Salvar rascunho", "Cancelar". When changing: "Salvar alterações". A refusal of the save is shown right above the buttons.
- **Changing a paid order** (Dono and Admin, before {Montagem}):
  - a notice "Este pedido já tem pagamento. Combine a mudança com o cliente antes de salvar.";
  - box "O cliente aprovou a mudança", required: "Confirme que o cliente aprovou a mudança.";
  - before saving, under "O que muda": "Total: {antes} → {depois}", "Entrega prevista: {antes} → {depois}" and, when the new total is below what was paid, "Valor a devolver: {valor}" (from the quote; it shows again after saving);
  - after saving: "Pedido alterado." and, only when the API sends the message, the button "Avisar o cliente pelo WhatsApp", which opens the link when tapped; and "Abrir pedido".
  - Past {Montagem}: "Este pedido já está em {Montagem} e não pode mais ser alterado."
- After creating: "Pedido P-0231 criado." with "Link de acompanhamento: {link}" and "Enviar pelo WhatsApp" (for a draft, which has no message yet, it asks for a new link first, so the link shown is the new one), "Abrir pedido" and "Voltar para Pedidos". "Salvar e enviar ao cliente" also opens WhatsApp at once; the button stays for a browser that blocks it. The link opened by "Salvar e enviar ao cliente" stays as that button, so a browser that blocks the automatic opening still lets the person tap it. Leaving with edits: "Descartar as alterações?" as in Catálogo.

### Pedido (the order screen)

- **Header:** "Pedido P-0231", the status badge, the customer's name and WhatsApp with the button "Abrir conversa no WhatsApp" (it opens the link the API sends with the order), "Criado em {data}". While loading: "Carregando o pedido…"; an order that is not there: "Pedido não encontrado." with "Tentar de novo" and "Voltar para Pedidos". The header holds one button, "Mais ações", which opens "Alterar pedido" (opens Alterar pedido; not for staff once the order has a discount or a payment), "Cancelar pedido" and "Enviar link de acompanhamento". It closes with Escape, a click outside or a choice, and it is not drawn when the role may do none of the three. "Próximo status" comes right under the header, before the delay banner, so the usual move is the first thing to act on.
- **Entrega:** "Entrega prevista: {data}", "Precisa chegar até: {data}", "{Retirada na loja | Entrega em {endereço}}". Button "Alterar data" (Dono, Admin). The "Linha do tempo" below is part of this block, under its own heading.
- **Delay banner,** when an item has an alert (the warning icon and the words of the title are the alert; items under it do not repeat them): "{n} item pode atrasar a entrega" / "{n} itens podem atrasar a entrega" or "{n} item atrasado" / "{n} itens atrasados", then per item "{item}: previsto para {data}, precisa chegar até {data}." Ways to fix, as buttons: "Usar o fornecedor reserva ({fornecedor}, {n} dias)" (Dono and Admin, while the item is still "A comprar" and has a backup supplier), and "Alterar a data de entrega". After the switch: "{item} agora vem de {fornecedor}. Previsto: {data}." "Falar com o fornecedor" comes with Compras (M5).
- **Linha do tempo:** under the title, the marks as text ("Hoje: {data}", "Precisa chegar até: {data}", "{Montagem}: {data} a {data}", "Entrega: {data}"). Each entry starts with a small sample of its mark on the band (a thin line, a dashed line, the tinted block, a thick line), so the drawing can be read. One row per item, on a band from today to the delivery date, marked "Hoje", "Precisa chegar até", "{Montagem}" and "Entrega". Each item shows its expected date ("Previsto: {data}") or "Recebido em {data}".
- **Itens:** table "Item", "Origem", "Situação", "Previsto", "Ações". "Situação" names:
  - Sob encomenda (and Estoque until M6): "A comprar", "Enviada ao fornecedor", "Em trânsito", "Recebida", "Instalada";
  - Produção própria: "Planejado", "Em produção", "Pronto", "Instalado".
  - Actions, one step at a time: "Marcar como enviada ao fornecedor", "Marcar como em trânsito", "Marcar como recebida", "Marcar como instalada"; "Iniciar produção", "Marcar como pronto"; on receiving, "Tudo certo" or "Com defeito". A defective item goes back: "{item} voltou para A comprar." / "{item} voltou para Em produção."
- **Pagamentos:** "Total {valor}", "Sinal {valor} ({n}%)", "Pago {valor}", "Saldo {valor}", and "Valor a devolver {valor}" when it applies. List "Data", "Tipo" ("Sinal", "Saldo"), "Forma", "Valor", "Registrado por", with "Anulado" on a voided one.
  - "Registrar pagamento": "Tipo", "Valor" (filled with what is still owed: of the deposit for "Sinal", the balance for "Saldo"), "Forma" ("Pix", "Dinheiro", "Cartão de crédito", "Cartão de débito", "Transferência", "Outro"), "Registrar". "O valor passa do que falta pagar ({valor})." "Informe um valor maior que zero." Only on orders made by the team: a store page order is paid only through Asaas and has no "Registrar pagamento" (ADR 0048, "Asaas como única forma de pagamento").
  - After it: "Pagamento registrado." Every dialog has "Voltar" or "Cancelar" next to its button.
  - "Anular" (Dono): "Anular o pagamento de {valor}?" with "Motivo" and "Anular pagamento". "Informe o motivo." After it: "Pagamento anulado."
  - "Liberar sem sinal" (Dono, while waiting for the deposit): "Liberar o pedido sem o sinal? As compras e a produção podem começar antes do pagamento.", "Liberar pedido" (the dialog is titled "Liberar o pedido sem o sinal?"). After it: "Pedido liberado."
- **Next status:** one primary button for the usual next step, as "Mover para {status}": the first status the API allows that comes after the current one in the order's workflow. Every other status the order can move to sits behind "Outros status", as "Mover para {status}" buttons. With no allowed status ahead (only moves back within the phase) there is no primary, and all of them are behind "Outros status". The screen only picks which allowed move shows first; the API decides what is allowed. Refusals:
  - "O sinal ainda não foi pago. Registre o sinal ou libere o pedido sem ele.";
  - "Nem todos os itens chegaram e foram conferidos.";
  - "Falta receber o saldo de {valor}.";
  - "Este pedido não pode ir para {status}."
  - Moving to the handover status asks "Como o pedido foi entregue?" with "Entrega" and "Retirada na loja".
- **Alterar data** (Dono, Admin): "Nova data de entrega", "Motivo" (with the hint "Opcional."), "Salvar e avisar o cliente", which opens WhatsApp. "Escolha uma data a partir de hoje." After it: "Data alterada. Envie a mensagem para avisar o cliente." with the button "Abrir o WhatsApp", which stays until the next action, in case the browser blocked the automatic opening.
- **Alterar pedido by someone who may not:** "Só o Dono ou um Admin altera um pedido com pagamento ou desconto." Once the order is delivered or cancelled: "Este pedido já foi entregue ou cancelado."
- **Link de acompanhamento:** "Enviar link de acompanhamento", which opens WhatsApp; the hint "Cada envio cria um link novo. O link anterior deixa de funcionar." After it: "Link de acompanhamento criado." with the button "Abrir o WhatsApp", which stays until the next action.
- **Cancelar pedido** (Dono, Admin, before handover): "Cancelar o pedido P-0231?" with "Motivo" and "Cancelar pedido". "Informe o motivo." If paid: "Os pagamentos registrados continuam no pedido. A devolução é feita fora do Encomendo." After it: "Pedido cancelado."
- **Histórico:** closed by default behind the button "Histórico"; open, it lists "{quem} {o quê}" with date and time ("O sistema" when nobody did it), such as "Ana criou o pedido", "Ana marcou {item} como recebida (com defeito)", "Ana anulou o pagamento de {valor}: {motivo}", "Ana liberou o pedido sem o sinal", "Ana usou o fornecedor reserva em {item}", "Ana alterou a entrega de {data} para {data}" (with ". Motivo: {motivo}" when there is one), "Ana moveu para Em montagem", "Ana registrou o sinal de R$ 300,00 (Pix)", "Ana alterou o pedido (cliente aprovou)", "Ana enviou o link de acompanhamento", "Ana cancelou: {motivo}".
- "Outra pessoa alterou este pedido. Recarregue para ver a versão atual.", with "Recarregar".

### Hoje

- Title "Hoje", with the date ("sexta-feira, 27 de novembro").
- The work comes first: "Precisa de você", then "Próximas entregas", each on a white sheet. On a wide screen the summary cards are a quiet column on the right; on a narrower one they come after the two lists.
- **Summary cards:** "Pedidos ativos", "Aguardando sinal", "Com alerta", "Entregas nos próximos 7 dias". Each opens Pedidos with that filter.
- **"Precisa de você"**, most urgent first. Each entry names the order and the customer and opens the order; an order entry also gives the promised date, "Entrega {data}", before its verb (an entry with no order, such as purchasing, has no date). On a phone the order, what changed, and then the date and the verb are lines of the entry:
  - "{item} está atrasado." (Atrasada)
  - "{item} pode atrasar a entrega." (Pode atrasar)
  - "Aguardando o sinal há {n} dias." (after 3 days)
  - "Pronto há {n} dias e ainda não entregue." (after 2 days)
  - "Valor a devolver: {valor}."
  - Nothing: "Nada precisa de você agora."
  - One row for each order: when several items of one order are late or at risk, the order has one entry, "{n} itens estão atrasados." or "{n} itens podem atrasar a entrega." (the item's own sentence above for one item). It keeps the place of the first entry.
  - Each entry ends with the one thing to do, as a word at its right edge inside the same link: "Resolver" (late, at risk), "Comprar" ("{n} itens para comprar de {fornecedor}."), "Informar prazo" ("Pedido de compra C-0012 sem prazo do fornecedor"), "Avisar" ("Avise {fornecedor}: …") and "Abrir pedido" (the rest). The "Estoque baixo" entry keeps its own "Repor estoque" beside it.
  - Five entries show at most, purchasing first, then orders, then "Estoque baixo". With more, the button "Ver os outros {n}" shows the rest in place and becomes "Ver menos".
- **"Próximas entregas":** the active orders by delivery date: number, customer, status, "Itens prontos {a} de {b}", "Entrega {data}". "Ver todos os pedidos" is at the end of the sheet's title row. Nothing coming: "Nenhuma entrega prevista."
- While loading: "Carregando o resumo de hoje…". With more active orders than Hoje reads: "Mostrando só os 500 pedidos ativos com entrega mais próxima. Os números e os avisos desta tela cobrem só esses pedidos."
- "Entregas nos próximos 7 dias" opens the plain order list until the list can filter by delivery window.

### Financeiro

- Title "Financeiro", Dono only. Period: "Este mês", "Mês passado", "Últimos 30 dias", "Escolher período" (from, to).
- Two sheets (admin v2), side by side on a wide screen and one under the other below 1100 px and on the phone: **"A receber"** (and "A devolver") first, **"Resultado do período"** after it. The period never changes "A receber": while another period loads, its sheet stays and only the second one shows "Carregando o financeiro…".
- **Resultado do período:** the line "Recebimentos e margem dos pedidos entregues.", then the period choice (below), then "Recebido no período" and "Margem dos pedidos entregues".
- **Recebido no período:** total, then by type ("Sinal", "Saldo") and by form (Pix, Dinheiro …). Voided payments don't count.
- **A receber:** the line "Saldos dos pedidos ativos." (whatever the period), the sum of the balances of active orders as the sheet's big figure, then "{n} pedidos com saldo" ("1 pedido com saldo") and the list "Pedido", "Cliente", "Saldo", "Entrega prevista". Before the first answer: "Carregando os saldos…"; if the first read fails: "Os saldos aparecem quando o financeiro carregar."
- **A devolver:** orders with "Valor a devolver", when there are any, on a sheet of its own under "A receber": "Pedido", "Cliente", "Status", "Valor a devolver".
- **Margem dos pedidos entregues:** "Pedido", "Entregue em", "Total", "Custo", "Margem" ("{valor} ({n}%)", or "—" without a cost), and the period's total as "Total do período", with the hint "Custo e margem somam só os pedidos com todos os custos informados." No order handed over in the period: "Nenhum pedido entregue neste período."
- Empty period: "Nenhum pagamento neste período."
- The choice is "Período". "Escolher período" shows "De" and "Até" (days); the period is read when either day changes and both are filled in. A period the API refuses: "Confira o período: o início não pode passar do fim, e o período tem no máximo 366 dias."
- While loading: "Carregando o financeiro…". With more orders than Financeiro reads: "A loja tem mais pedidos do que o Financeiro lê de uma vez. "A receber", "A devolver" e as margens cobrem só parte dos pedidos."

### WhatsApp messages

Prefilled texts the API puts in `wa.me` links. `{loja}` is the store's name, `{nome}` the customer's first name.

- **Tracking link:** "Olá, {nome}! Aqui é da {loja}. Acompanhe seu pedido {número} por este link: {link}"
- **Date changed:** "Olá, {nome}! Aqui é da {loja}. A entrega do seu pedido {número} mudou de {data antiga} para {data nova}.{ Motivo: {motivo}.} Qualquer dúvida, é só responder esta mensagem."
- **Order changed after payment:** "Olá, {nome}! Aqui é da {loja}. Como combinamos, seu pedido {número} foi alterado. Novo total: {valor}. Entrega prevista: {data}.{ Valor a devolver: {valor}.} Qualquer dúvida, é só responder esta mensagem."
- **Sent with the order:** "Olá, {nome}! Aqui é da {loja}. Recebemos seu pedido {número}, total {valor}. O sinal é {valor}. Acompanhe por este link: {link}"

The texts never name a supplier, a cost or "Pode atrasar" (System rules).

## Milestone 5 screens

Drafted by Claude on 2026-11-28 for milestone 5, for the user to review in the plan's PR (ADR 0031). The messages in "Account and store screens" and the date and `{Montagem}` conventions of "Milestone 4 screens" apply here too. A **pedido de compra** is what the store sends one supplier, numbered per store as "C-0012"; a client's order stays a **pedido** ("P-0231"). Costs and "Preço pago" are the Dono's only.

### Menu

Hoje · Pedidos · Compras · Catálogo · Clientes · Financeiro · Equipe · Configurações. "Compras" needs `purchase:write` (Dono, Admin). A Funcionário, who only receives, gets the entry "Receber itens" in its place.

### Compras

- Title "Compras". Tabs "A comprar", "Enviadas", "Receber itens", "Fornecedores". While loading: "Carregando as compras…".
- **A comprar:** one card per supplier, with its name, its WhatsApp and "{n} itens" ("1 item").
  - Each supplier is one white sheet (admin v2). Each line has a box (all checked at first), "{qtd}× {item}" with its choices ("Cor: Preto"), "Pedido P-0231" (opens the order) and "Precisa chegar até {data}" in columns beside the item, with the caption above each value on a desk and inline on a phone. A replacement shows the badge "Reposição". For the Dono: "Custo (por unidade) {valor}". A line left unchecked reads as set aside, and the sheet's footer counts the picks: "{n} de {m} marcados" ("1 de 1 marcado").
  - "Ver mensagem" shows the text the API built for the checked lines, with "Copiar mensagem". After copying: "Mensagem copiada."; if the browser refuses: "Não foi possível copiar a mensagem."
  - Refusals: "Algum item marcado já não está em A comprar. A lista foi atualizada; confira e envie de novo." (`item_not_to_buy`) and "Um pedido desta compra foi entregue ou cancelado. A lista foi atualizada; confira e envie de novo." (`order_closed`). "Enviar pelo WhatsApp" is a secondary button on each card, since a screen of several suppliers has no single primary action.
  - Button "Enviar pelo WhatsApp", with the hint "Os itens marcados ficam como Enviada ao fornecedor." "Marque ao menos um item."
  - After it: "Pedido de compra C-0012 criado." with "Abrir o WhatsApp" (it stays until the next action, in case the browser blocked the automatic opening), "Copiar mensagem" and "Ver pedido de compra".
  - Empty: "Nada para comprar agora." with the hint "Os itens aparecem aqui quando o cliente paga o sinal." (with "Liberar compras antes do sinal" on: "… quando o pedido sai do rascunho.").
  - With more active orders than one read covers: "Mostrando só os itens dos 500 pedidos ativos com entrega mais próxima. A lista pode não ter tudo."
- **Enviadas:** filter "Abertos" / "Todos".
  - Table "Pedido de compra", "Fornecedor", "Enviado em", "Prazo do fornecedor" ("Sem prazo" when there is none), "Recebidos" ("{a} de {b}"), "Situação" ("Enviado", "Em trânsito", "Recebido", "Desfeito").
  - On the phone each is a card with the same lines. Empty: "Nenhum pedido de compra ainda." "Carregar mais".
- **Avisar o fornecedor**, at the top of the tabs "A comprar" and "Enviadas" when there are any, under the tab row so the row never moves (not on "Receber itens" or "Fornecedores"): "{n} itens já enviados não são mais necessários." Each shows "C-0012 · {fornecedor}", "{qtd}× {item}", and why: "O pedido P-0231 foi cancelado." or "{item} saiu do pedido P-0231."
  - A third reason, when the item's quantity or choices changed after it was sent: "{item} mudou no pedido P-0231." One notice reads "1 item já enviado não é mais necessário."
  - Buttons "Avisar pelo WhatsApp" and "Marcar como resolvido". After it: "Resolvido. A linha foi cancelada."

### Pedido de compra

- Title "Pedido de compra C-0012" with its state badge beside it, the supplier's name and "Enviado em {data} por {quem}", and "Abrir conversa no WhatsApp" in the header (admin v2), apart from the pedido's own steps. One band under the title holds, on the left, "Prazo do fornecedor" as the big date ("Sem prazo" when there is none), "Falta receber {n} de {m} itens" ("Tudo recebido" when no line is open; nothing when every line was cancelled) and the supplier's "Código de rastreio"; on the right, "Próximo passo" with the actions: "Marcar como em trânsito" is the one primary action while a line is only sent, and "Receber itens" is once every line is on its way. The band stacks below 1100 px. While loading: "Carregando as compras…". A pedido de compra that is not there: "Pedido de compra não encontrado."
- The dialogs are titled "Informar prazo", "Informar preço pago" and "Desfazer envio". A line already closed: "Esta linha já foi recebida ou cancelada. Recarregue para ver a situação atual."
- **Itens:** table "Item", "Qtd", "Pedido", "Precisa chegar até", "Previsto", "Situação".
  - "Situação" names: "Enviada ao fornecedor", "Em trânsito", "Recebida", "Com defeito (reposição em Compras)", "Cancelada", "Avisar o fornecedor".
  - For the Dono, "Custo (por unidade)" and "Preço pago (por unidade)" too.
  - A line whose "Previsto" is after "Precisa chegar até" shows "Pode atrasar" with its icon.
- **Prazo do fornecedor:** "Informar prazo" opens "Data prometida pelo fornecedor" (for every item), then "Prazo diferente para um item" (one date per line), and "Salvar prazo".
  - "Escolha uma data a partir de hoje."
  - After it: "Prazo salvo. As datas previstas dos pedidos foram atualizadas." When a line is now late for its order: "{item} do pedido P-0231 pode atrasar a entrega. Veja o pedido para resolver."
- "Marcar como em trânsito". After it: "Itens em trânsito."
- "Receber itens" opens Receber itens on this pedido de compra (for those who receive, while it has open lines).
- **Informar preço pago** (Dono): one field per line, "Preço pago (por unidade)", filled with the cost at order time; "Salvar preços".
  - "Confira o valor."
  - After it: "Preços salvos. As margens do Financeiro usam o preço pago."
- **Desfazer envio**, while nothing was received: "Desfazer o envio do pedido de compra C-0012? Os itens voltam para A comprar. O número C-0012 não será usado de novo." with "Desfazer envio" and "Voltar".
  - After it: "Envio desfeito."
  - Once something was received: "Este pedido de compra já tem itens recebidos e não pode ser desfeito."
- "Outra pessoa alterou este pedido de compra. Recarregue para ver a versão atual.", with "Recarregar".

### Receber itens

Workshop sizes: 18 px text, 56 px targets, a 64 px main button.

- Title "Receber itens". While loading: "Carregando o que falta receber…". Search "Buscar item, pedido ou fornecedor".
  - A search with nothing: "Nenhum item encontrado."
  - When the list was cut: "A lista está cortada. Salve o que já conferiu para ver os itens que faltam."
  - Opened from a pedido de compra (`?pedido=`), it shows only that one: "Mostrando só o pedido de compra C-0012." with "Mostrar todos". If it has nothing left to receive: "Este pedido de compra não tem itens para receber."
- One group per pedido de compra, "C-0012 · {fornecedor}", then "Comprados sem pedido de compra", the lines still in "A comprar", for items bought at the counter. Empty: "Nada para receber agora."
- Each line shows "{qtd}× {item}", its choices and "Pedido P-0231", with two large buttons, "Tudo certo" and "Com defeito".
  - Hint above the list: "Marque um item só quando toda a quantidade chegou."
  - "Com defeito" opens "O que houve?" (required: "Conte o que houve com {item}.") and "Foto do item".
  - "Tudo certo" also offers "Foto do item". At most 2 photos per item: "Cada item pode ter até 2 fotos."
- "Foto da nota fiscal", once per save, at most 4: "Cada recebimento pode ter até 4 fotos da nota."
  - A receipt holds at most 20 photos in all, the invoice's included: "Cada recebimento pode ter até 20 fotos no total."
  - Each photo is listed as "Foto 1", "Foto 2", with "Remover foto".
  - The file input offers the camera or the gallery. While a photo goes up: "Enviando a foto…".
  - Errors as in Catálogo: "Use uma foto JPEG, PNG ou WebP de até 10 MB.", "A foto não foi enviada. Tente de novo."
- Button "Salvar recebimento" ("Marque Tudo certo ou Com defeito em ao menos um item.").
  - A save that fails keeps every check and photo, and "Tentar de novo" sends the same save again.
  - A save refused because a line was already received, or its order was handed over or cancelled, says "Algum item já foi recebido ou o pedido dele foi entregue ou cancelado. A lista foi atualizada; confira e salve de novo." and the list is read again.
- After it: "Recebimento salvo." Then, as they apply:
  - "{item} voltou para A comprar. A reposição está em Compras.";
  - "Pedido P-0231: todos os itens chegaram e foram conferidos." with "Abrir pedido".

### Fornecedores (tab of Compras)

- Table "Fornecedor", "WhatsApp" (cards on the phone). Search "Buscar fornecedor". Button "Novo fornecedor". While loading: "Carregando os fornecedores…".
- Empty: "Nenhum fornecedor ainda. Você também pode criar um fornecedor no cadastro do item." A search with nothing: "Nenhum fornecedor encontrado." "Outra pessoa alterou este fornecedor. Recarregue para ver a versão atual."
- **Form** (drawer; full screen on the phone), title "Novo fornecedor" or "Fornecedor":
  - "Nome" and "WhatsApp" (hint "Com DDD, como (92) 99123-4567."), with the errors already used in Catálogo;
  - "Itens deste fornecedor": "Item", "Papel" ("Principal", "Reserva"), "Prazo (dias)" and, for the Dono, "Custo"; none: "Nenhum item usa este fornecedor.";
  - "Salvar", "Cancelar". After it: "Fornecedor salvo."

### Changes to Pedido (the order screen)

- An item bought from a supplier no longer has the buttons "Marcar como enviada ao fornecedor", "Marcar como em trânsito", "Tudo certo" or "Com defeito". Its "Situação" shows the status, then "C-0012" (opens the pedido de compra) and "Prazo do fornecedor {data}" when there is one.
  - It keeps "Marcar como instalada" once received.
  - While "A comprar" it shows "Ver em Compras"; once sent it shows "Receber itens" (for those who receive).
  - Items of Produção própria keep their buttons.
- If the API refuses a move because purchasing drives it: "Este item é movido por Compras. Use Compras ou Receber itens."
- The delay banner gains "Falar com o fornecedor ({fornecedor})" (Dono, Admin), which opens WhatsApp.
- **Histórico** gains:
  - "Ana enviou {item} ao fornecedor (C-0012)";
  - "Ana informou o prazo do fornecedor de {item}: {data}";
  - "Ana marcou {item} como em trânsito";
  - "Ana desfez o envio de {item} (C-0012)";
  - "Ana recebeu {item} (tudo certo)";
  - "Ana recebeu {item} com defeito: {nota}".

### Changes to Hoje

- A summary card "Compras a enviar" ({n} itens), for Dono and Admin, which opens Compras.
- **"Precisa de você"** gains, for Dono and Admin:
  - "{n} itens para comprar de {fornecedor}." ("1 item para comprar de {fornecedor}." for one; opens A comprar);
  - "Pedido de compra C-0012 sem prazo do fornecedor há {n} dias." (more than 2 days after sending; opens that pedido de compra, where "Informar prazo" is);
  - "Avise {fornecedor}: {item} não é mais necessário (C-0012)."

### Supplier messages

Prefilled texts the API puts in `wa.me` links to a supplier. `{fornecedor}` is the supplier's name and `{loja}` the store's. The lines sum the same item with the same choices.

- **Pedido de compra:**
  "Olá, {fornecedor}! Aqui é da {loja}.
  Pedido de compra {C-0012}:
  • {qtd}× {item} ({opção}: {escolha}, …)
  Pode me confirmar a data de entrega?"
- **Falar com o fornecedor:** "Olá, {fornecedor}! Aqui é da {loja}. Sobre o pedido de compra {C-0012}: {qtd}× {item} ({opção}: {escolha}, …). Consegue me confirmar a data de entrega?" (before it is sent: "Sobre {qtd}× {item} ({opção}: {escolha}, …): consegue me dizer o prazo de entrega?")
- **Avisar o fornecedor:** "Olá, {fornecedor}! Aqui é da {loja}. Sobre o pedido de compra {C-0012}: não vou mais precisar de {qtd}× {item} ({opção}: {escolha}, …). Consegue cancelar?"

Product rule: these texts never carry the client's name, phone or address, nor the client's order number (System rules).

## Milestone 6 screens

Drafted by Claude on 2026-11-28 for milestone 6, for the user to review in the plan's PR (ADR 0032). The messages in "Account and store screens" and the date and `{Montagem}` conventions of "Milestone 4 screens" apply here too. An **item de estoque** is a catalog item, or one of its variations when its options split the stock ("Camiseta · Tamanho: M · Cor: Azul"). Quantities are whole units. "Em estoque" is what is on the shelf, "Reservado" what paid orders hold, and "Disponível" the difference.

### Menu

Hoje · Pedidos · Compras · Produção · Estoque · Catálogo · Clientes · Financeiro · Equipe · Configurações.

- "Produção" shows only when the store uses Produção própria, for every role. A Visualizador only reads.
- "Estoque" shows only when the store uses Estoque, for every role. Only the Dono and Admins change it.

### Changes to Configurações

- **Estoque e Produção** gains, under "Usar Produção própria":
  - "Capacidade por semana", hint "Quantas unidades a oficina começa por semana. Vazio: sem limite.";
  - "Use de 1 a 100000 unidades.".
- A new section, **Etapas da produção**, shown when "Usar Produção própria" is on:
  - hint "As colunas do quadro de Produção, na ordem. Todo trabalho começa em Na fila e termina em Pronto.";
  - one row per stage with its name and "Subir", "Descer", "Remover"; button "Nova etapa"; the first stage is "Em produção";
  - errors: "Informe o nome da etapa.", "Use um nome de até 40 caracteres.", "Já existe uma etapa com este nome.", "Use de 1 a 10 etapas.";
  - removing a stage that has work in it: "A etapa {etapa} tem trabalhos. Mova-os antes de remover a etapa.";
  - saved with "Salvar" as the rest of the screen: "Configurações salvas.";
  - when the stages fail after the rest was saved, next to the stage error: "As outras configurações foram salvas.".

### Changes to Catálogo

- In **"Opções do cliente"**, on an item whose "Origem" is "Estoque", each option gains the box "Separa o estoque", hint "Cada escolha tem sua própria contagem, como tamanho ou cor. Deixe desmarcado para opções como gravação."
- On an item of another origin: "Separa o estoque só vale para itens de Estoque."

### Estoque

- Title "Estoque". Tabs "Itens" and "Contagem". While loading: "Carregando o estoque…". Search "Buscar item". Filter "Todos" / "Estoque baixo".
- **Itens:** table "Item", "Em estoque", "Reservado", "Disponível", "Mínimo" (cards on the phone). A variation shows its choices under the name ("Tamanho: M · Cor: Azul").
  - Below the minimum: the badge "Estoque baixo" with its icon.
  - Empty: "Nenhum item em estoque ainda. Use Entrada para registrar o que você tem." A search with nothing: "Nenhum item encontrado."
  - Items whose "Separa o estoque" options changed show above the table under **"Revise o estoque"**: "{item}: as opções que separam o estoque mudaram. Ajuste esta contagem para zero e registre de novo nas variações certas."
- Each row's actions (Dono, Admin): "Entrada" and "Movimentos" as buttons beside the item, and "Mais ações" (named "Mais ações de {item}" for screen readers) which opens "Ajustar", "Estoque mínimo" and "Repor estoque". The others see only "Movimentos", with no menu. "Em estoque", "Reservado", "Disponível" and "Mínimo" sit together as labelled columns (inline, labelled, on a phone).
- **Entrada** (sheet; full screen on the phone): "Item" (search the catalog's Estoque items), its split options as required choices, "Quantidade", "Observação" (hint "Opcional."), "Registrar entrada".
  - "Informe uma quantidade maior que zero." "Escolha {opção}."
  - After it: "Entrada registrada: {qtd}× {item}."
- **Ajustar:** "Nova quantidade em estoque" (filled with "Em estoque"), "Motivo" ("Contagem", "Perda", "Avaria", "Correção"), "Observação", "Salvar ajuste".
  - "Escolha o motivo." "A quantidade não pode ficar abaixo do reservado ({n})." "A quantidade é a mesma de agora."
  - After it: "Estoque ajustado: {item} agora tem {n}."
- **Movimentos:** title "Movimentos de {item}", list "Data", "Movimento", "Quantidade" (+3, −1), "Por", "Referência".
  - "Movimento" names: "Entrada", "Recebido (C-0012)", "Ajuste: {motivo}", "Usado no pedido P-0231", "Com defeito no pedido P-0231".
  - Empty: "Nenhum movimento ainda." "Carregar mais".
- **Estoque mínimo:** "Avisar quando o disponível ficar abaixo de", "Salvar". Hint "Vazio: sem aviso." After it: "Mínimo salvo."
- **Repor estoque:** "Quantidade" (filled with the minimum less what is available, at least 1), hint "Entra em Compras para {fornecedor}.", "Adicionar a Compras".
  - An item without a main supplier: "Este item não tem fornecedor principal. Escolha um no Catálogo."
  - After it: "{qtd}× {item} adicionado a Compras." with "Ver em Compras".
- "Outra pessoa alterou este item de estoque. Recarregue para ver a versão atual.", with "Recarregar".
- Estoque turned off while open: "O Estoque está desligado nesta loja." with "Ir para Hoje".

### Contagem

Workshop sizes: 18 px text, 56 px targets, a 64 px main button.

- Hint: "Conte o que está na prateleira. Só as diferenças viram ajustes."
- One row per item de estoque: name and choices, "Em estoque: {n}", "Reservado: {n}" when something is reserved, field "Contado". Search "Buscar item".
- Rows with a difference show "{+n | −n}". Button "Salvar contagem ({n} diferenças)". "Nenhuma diferença para salvar."
- After it: "Contagem salva: {n} itens ajustados."
- A row that moved meanwhile: "O estoque de {item} mudou durante a contagem. Confira de novo." The row shows its new "Em estoque" and keeps what was typed.
- A count below what is reserved: "{item} tem {n} reservado para pedidos. Confira a contagem."

### Produção

Workshop sizes on the board and the job card.

- Title "Produção". Tabs "Quadro" and "Semanas". While loading: "Carregando a produção…". Filter "Todos" / "Minhas".
- **Quadro:** opens with "Capacidade desta semana" ("{usado} de {capacidade} unidades", the week's dates and a bar; "Ver as próximas semanas" opens "Semanas"; with no capacity set it says there is no limit), then the columns "Na fila", one per stage, "Pronto", each with its count. On the phone, one column at a time, with the columns as tabs.
  - Each card shows "{qtd}× {item}", its choices, "Pedido P-0231", "Precisa chegar até {data}", "Previsto: {data}", and "Responsável: {nome}" or "Sem responsável". A late card shows "Pode atrasar" or "Atrasada" with its icon.
  - "Na fila" is ordered by when the order was released; hint "Os trabalhos entram na fila quando o cliente paga o sinal."
  - "Pronto" keeps a card until it is installed on the order screen.
  - Empty board: "Nada para produzir agora." An empty column: "Nenhum trabalho aqui."
  - Screen readers: the tabs are "Colunas do quadro", each stage column "Etapa {n}"; the buttons read "Iniciar: {item}", "Subir etapa {n}".
- **Card actions** (who has them: Dono, Admin, Funcionário):
  - in "Na fila": "Iniciar" (to the first stage);
  - in a stage: "Mover para {próxima etapa}" and "Voltar para {etapa anterior}" ("Voltar para Na fila" from the first stage);
  - in the last stage: "Tudo certo" (to Pronto) and "Com defeito".
  - "Com defeito" asks "O que houve?" (required: "Conte o que houve com {item}.") and "Voltar para {primeira etapa}". After it: "{item} voltou para {primeira etapa}."
  - After a move: "{item} em {etapa}." / "{item} pronto." / after "Voltar para": "{item} voltou para {etapa}."
  - A move on a card that moved meanwhile: "Este trabalho não está mais onde estava. Recarregue para ver a versão atual."; on a card whose order was handed over or cancelled: "O pedido deste trabalho foi entregue ou cancelado. Recarregue para ver a situação atual."
- **Responsável:**
  - Dono and Admin: "Escolher responsável" (the store's team), "Tirar responsável". After it: "{nome} é o responsável por {item}." / "{item} ficou sem responsável."
    - While the team loads: "Carregando a equipe…". No one who can produce: "Nenhuma pessoa da equipe pode ser responsável."
  - Funcionário: "Pegar" on a card without one, "Largar" on their own. After it: "Você pegou {item}." / "Você largou {item}."
  - "Este trabalho já tem responsável." when someone took it first. "Só o responsável pode largar este trabalho." on someone else's.
- **Semanas:** the next 6 weeks, "Semana de {seg} a {dom}", "{usado} de {capacidade} unidades", and its jobs ("{qtd}× {item} · P-0231"). This week first, marked "Esta semana".
  - Without a capacity: "Sem limite por semana. Defina a capacidade em Configurações." (link for the Dono), and each week reads "{usado} unidades".
  - A week with no jobs: "Nenhum trabalho nesta semana."
- "Outra pessoa mexeu neste trabalho. Recarregue para ver a versão atual.", with "Recarregar".
- Produção turned off while open: "A Produção própria está desligada nesta loja." with "Ir para Hoje".

### Changes to Compras and Receber itens

- **A comprar:** a restock line shows the badge "Estoque" in place of "Pedido P-0231" and "Precisa chegar até", and has "Remover" while it is not sent ("Remover {qtd}× {item} de Compras?", "Remover", "Voltar"; after it: "Removido de Compras.").
- A stock item without enough on hand shows "Sem estoque" next to its order.
- **Pedido de compra:** a restock line shows "Estoque" in the "Pedido" column and "—" in "Precisa chegar até". In "Informar prazo" each line reads "{qtd}× {item} (P-0231)", a restock line "{qtd}× {item} (Estoque)"; "Informar preço pago" lists the restock lines beside the items.
- **Receber itens:**
  - a restock line shows "Para o estoque"; after "Tudo certo": "{qtd}× {item} entrou no estoque."; after "Com defeito": "{item} voltou para Compras.";
  - a line flagged "Avisar o fornecedor" that arrives offers "Guardar no estoque" (Estoque on, item of origin Estoque) next to "Tudo certo". After it: "{qtd}× {item} guardado no estoque."

### Changes to Pedido (the order screen)

- **Itens**, "Situação" names gain:
  - Estoque: "Reservado do estoque", "Instalado"; a short item keeps the bought names with the badge "Sem estoque" ("Não havia estoque quando o pedido foi liberado.");
  - Produção própria, with Produção on: "Na fila", then the stage name ("Em produção", "Corte"…), "Pronto", "Instalado".
- A reserved item has "Marcar como instalada" and "Com defeito" (Dono, Admin): "O que houve?" (required), "Registrar defeito". After it: "{item}: uma unidade com defeito saiu do estoque. Outra foi reservada." or "{item}: uma unidade com defeito saiu do estoque. Sem estoque, o item foi para Compras."
  - If the item is no longer reserved: "Este item não está mais reservado do estoque. Recarregue para ver a situação atual.", with "Recarregar".
- An in-house item, with Produção on, has no move buttons but "Marcar como instalado" once ready, and "Ver em Produção".
  - If the API refuses a move because Produção drives it: "Este item é movido pela Produção. Use o quadro de Produção."
- **Histórico** gains:
  - "O sistema reservou {item} do estoque";
  - "O sistema não achou estoque para {item}";
  - "Ana marcou {item} como instalada (estoque)";
  - "Ana registrou defeito em {item} do estoque: {nota}";
  - "Ana iniciou a produção de {item}";
  - "Ana moveu {item} para {etapa}";
  - "Ana voltou {item} para {etapa}";
  - "Ana marcou {item} como pronto";
  - "Ana marcou {item} com defeito: {nota}";
  - "O sistema marcou {item} como Pode atrasar";
  - "O sistema marcou {item} como Atrasada".

### Changes to Hoje

- A summary card "Produção desta semana" ("{usado} de {capacidade} unidades"; "{usado} unidades" without a limit) for those who see Produção; it opens Produção.
- **"Precisa de você"** gains, for Dono and Admin with Estoque on: "Estoque baixo: {item} ({disponível} de {mínimo})." It opens Estoque with "Estoque baixo"; "Repor estoque" is next to it.

## Milestone 7 screens

Drafted by Claude on 2026-11-28 for milestone 7, for the user to review in the plan's PR (ADR 0033). The store page is the client's: phone first, 16–17 px body, 48 px controls, the light ground of the design system, and only the brand colour the owner picked on the header band and the main button. The messages in "Account and store screens" (no connection, server failure, rate limit, another refusal) apply here too, and so do the date conventions of "Milestone 4 screens". `{Peças}`, `{peça}`, `{Montagem}` and `{Serve em}` are the store's template words ("Peças", "peça", "Montagem", "Moto" for Motos; "Itens", "item", "Montagem", none for Genérico). Status names come from the order's workflow, by their client label. Prices are "R$ 1.234,56". The client never sees a supplier, a cost, a margin, "Pode atrasar", the margem de segurança or the assembly days as a number.

### The store page (`{slug}.encomendo.com.br`)

- **Header:** the logo (or the store's initials on the brand colour), the store name, the short description under it, and "Falar com a loja" (opens `wa.me` to the store's WhatsApp, text "Olá! Vim pela página da loja."). Without a WhatsApp number the button is not shown. A menu button opens "Acompanhar pedido", "Minhas encomendas" and "Sobre a loja".
- **Cover photo** under the header when the store has one; without it, nothing (no stock photo). A store with a page style (ADR 0036) shows the cover as the style's hero: the saved "Título da capa" and "Texto da capa" (the store's name and description when empty), the button of the chosen destination ("Ver kits prontos", "Monte o seu" or the fit question; none when that section or filter is off), and the photo framed on the saved point. The unpublished page ("Loja em preparação") uses the style without the hero. Under every style the order flow below is the same.
- **Clássica (ADR 0036)** lists the store's categories under the title "Catálogo de {peças}" (lower case, in the store's own word: "Catálogo de peças", "Catálogo de módulos"), with "Kits prontos" last when both sections are on. A category narrows "Monte o seu" and brings it into view. On a phone, and wherever the page is too narrow for a column, the list is a bar with that title, 48 px high, that opens and closes.
- **Esportiva (ADR 0036)** puts the fit question in the hero as a select labelled with the store's own question (for Motos "Qual a sua moto?"), whose first option is "Escolha" and then the field's values; choosing one filters the page, "Alterar" (once a value is chosen) moves focus to the select, and "Ver tudo" (once a value is chosen, or before any answer) shows everything. Under the hero come a strip of the store's categories ("Todas" first, a thumbnail from the category's first photo when there is one) that scrolls inside itself, then "Monte o seu" with a filter column ("Categorias", "Filtrar" with the search "Buscar {peça}") beside the items and the order. On a phone the items are compact rows (a small photo or none, name, price, "Pronto em até {dias} dias", "Adicionar" or the quantity), the search sits beside a "Filtrar" button ("Filtrar (2)" with two filters on) that opens a full-screen sheet "Filtros" with the same filters, "Ver resultados" and "Fechar". The filters apply as they are touched, so both buttons only close the sheet and focus goes back to "Filtrar".
- **First step, "{Serve em}"** (only when the store marks a field "Filtro da página"): title "Qual {a sua moto}?", the field's values as large chips, and "Ver tudo". The choice shows as a chip at the top, "{valor} ×", and stays while the client moves around the page. Hint under the chips: "Mostramos só o que serve para {valor}." With nothing for that value: "Nada para {valor} ainda. Veja tudo ou fale com a loja."
- **Two big choices** under it, when both sections are on: "Kits prontos" ("Escolha um kit montado pela loja.") and "Monte o seu" ("Escolha {peça} por {peça}."). With one section on, the page opens it directly.
- **Sobre a loja:** "Horário" (the opening hours), "Retirada" (the pickup address), then the store's own fields (up to five), each its title and text. Empty fields are not shown.
- While loading: "Carregando a loja…". The store is not published: "Loja em preparação. Volte em breve." with "Falar com a loja" when it has a WhatsApp. The store is suspended or the address is unknown: "Loja não encontrada." with "Ir para Minhas encomendas".
- A read that fails shows its message (the general ones) with "Tentar de novo". Every inner screen (a kit, Monte o seu, Seu pedido, Finalizar) starts with "Voltar", which goes to the page or to the step before. The menu has "Fechar menu" as its last entry, for a phone has no Escape key.

### Kits prontos

- One card per kit: photo, name, "R$ {preço}", "{n} {peças}", "Pronto em até {dias} dias". When the kit costs less than its items: "Economize R$ {desconto}". Button "Ver kit".
- Empty: "Nenhum kit no momento." (with the filter on: "Nenhum kit para {valor}.").
- **Kit (detail):** photos, name, description, its items ("{qtd}× {peça}"), each swappable one with "Trocar". Price block "Kit: R$ {preço}", and when it differs "Separados: R$ {soma}".
  - **Trocar {peça}** (sheet): the alternatives with their price difference ("+ R$ 120,00", "− R$ 40,00", "Mesmo preço") and "Pronto em até {dias} dias" when it changes the date. Button "Usar esta". "Voltar ao original".
  - A kit that loses its discount on a swap says so before the client confirms: "Com esta troca o kit perde o desconto e passa a custar R$ {soma}." (Reworded in milestone 8: "a soma das {peças}" fitted only a feminine niche word.)
  - The client options of each item ("Cor da costura") as required choices, with "+ R$ {extra}" and "+ {n} dias" when they add them. "Escolha {opção}."
  - Button "Adicionar ao pedido". After it: "Kit adicionado ao pedido." with "Ver pedido".
  - A link to a kit the store no longer offers: "Este kit não está mais disponível."

### Monte o seu

- Category chips ("Todas", then the store's categories), and a search "Buscar {peça}".
- Each item: photo, name, "R$ {preço}", "Pronto em até {dias} dias". Button "Adicionar"; once added, "−", the quantity and "+" (1 to 99), and "Pronta entrega" in place of the days when the quote says the item is available for that quantity.
- An item with options opens a sheet with its options (as in the kit) and "Adicionar".
- Empty: "Nada disponível no momento." With a filter or a search and nothing: "Nada encontrado."

### O seu pedido (the cart bar and the summary)

- A bar fixed at the bottom while the cart has something: "{n} {peças} · R$ {total}" and "Ver pedido". Under every page style, Padrão included (ADR 0036), the bar also shows "Pronto até {data}" with "Se o sinal for pago hoje." The date comes from the backend quote; while the quote has no date yet, neither line is shown.
- **Seu pedido** (summary), live as the client changes it:
  - each line with its quantity, options and price, "Remover";
  - "Total R$ {total}";
  - "Sinal para confirmar R$ {sinal} ({p}%)";
  - "Pronto até {dia da semana}, {data}" with the hint "Se o sinal for pago hoje. A data é confirmada quando a loja recebe o sinal." (shown under every page style, from the quote; nothing is shown while the quote has no date);
  - with Entrega chosen: the frete the client picked (milestone 11, "Calcular frete"), or "Frete a combinar com a loja" when the store has no way to quote it; and the hint "O frete não entra no sinal.".
  - While it recalculates: "Atualizando o total…". If the price or the date changed since the item was added: "O preço ou o prazo mudou. Confira antes de continuar."
  - An item no longer offered: "{peça} não está mais disponível. Remova para continuar."
  - Button "Continuar". Empty: "Seu pedido está vazio." with "Ver kits" / "Monte o seu".

### Finalizar (checkout)

- "Seus dados": "Nome", "WhatsApp" (hint "Com DDD, como (92) 99123-4567. A loja fala com você por ele."), "E-mail" (hint "Opcional. Enviamos a confirmação e o link do pedido.").
  - Logged in: the e-mail is the account's, shown as "Confirmação para {email}"; the name is filled from the account's name ("Seu nome"), editable. The WhatsApp is always typed.
- "Como você recebe": "Retirar na loja" (shows the pickup address when the store has one) or "Entrega" (the address fields of the Clientes form: "CEP", "Rua", "Número", "Complemento", "Bairro", "Cidade", "UF", whose list starts with "Escolha") with the frete options of milestone 11, or "Frete a combinar com a loja" when the store has none.
- "Observação para a loja" (optional, up to 500 characters).
- The summary again (total, sinal, "Pronto até").
- Button "Fazer pedido e pagar" (every store page order is paid when it is made, ADR 0046 and ADR 0048). While it sends: "Enviando seu pedido…". While the store does not take orders through the site, the button is off (see "Asaas como única forma de pagamento").
- Errors: "Informe seu nome.", "Informe seu WhatsApp.", "Confira o número: use DDD e 8 ou 9 dígitos.", "Confira o e-mail.", the address messages of Clientes, "Use uma observação de até 500 caracteres.".
- Fields to fix: "Confira os campos destacados." above the button.
- The cart changed on the server (a price, a date, an item gone): "Algo mudou no seu pedido. Confira o resumo e envie de novo." and the summary shows the new values. With an item gone the summary names it ("{peça} não está mais disponível. Remova para continuar.") and "Voltar ao pedido" leads to where it is removed; "Fazer pedido e pagar" waits until it is.
- The same order still being sent (the first try has not finished): "Seu pedido ainda está sendo enviado. Tente de novo em instantes." Another refusal of the key: "Não foi possível enviar o pedido. Tente de novo."
- While the total cannot be updated, "Fazer pedido e pagar" is off: the page never sends the total of an earlier order.
- Too many orders from this connection or this number (429): "Muitos pedidos em pouco tempo. Tente de novo em {wait} ou fale com a loja."

### Pedido feito (confirmation)

- Title "Pedido P-0231 feito!". "Guarde o link do seu pedido para acompanhar." with the link and "Copiar link" ("Link copiado."). When the browser refuses to copy: "Não foi possível copiar. Selecione o texto e copie."
- **The payment:** the page goes straight to the payment of the order, through Asaas (see "Store page: after Fazer pedido e pagar", ADR 0046). The PIX key of milestone 7 and "Enviar o comprovante pelo WhatsApp" were removed by ADR 0048: the page never shows a PIX key.
- With an e-mail: "Enviamos a confirmação para {email}."
- When the same order is sent twice (a retry after the connection dropped), the second answer has no link: "Seu pedido P-0231 já foi feito. Peça o link do pedido à loja pelo WhatsApp." with "Falar com a loja". The deadline to pay shows as above; the payment is made on the link.
- Not logged in: "Quer ver todos os seus pedidos num lugar só?" with "Entrar" (after login the order is added to the account at once). Logged in: "Este pedido está em Minhas encomendas."

### Acompanhar pedido (`/p/{token}`)

- Title "Pedido P-0231", the store name and logo.
- "Entrega prevista: {dia da semana}, {data}" (the promise). Before the sinal: "Aguardando o sinal. A data é confirmada quando a loja recebe o sinal." Retirada: "Retirada na loja" and the pickup address; Entrega: "Entrega no endereço combinado".
- **Etapas:** the client labels of the order's list, in order, the current one marked "Agora" and the earlier ones with a check. A cancelled order shows one step: "Cancelado".
- **Itens:** "{qtd}× {nome}", its options, and one word: "A caminho", "Em produção", "Separado para você" or "Pronto". Before the sinal the items show no word.
- **Pagamento:** "Total R$ {total}", "Pago R$ {pago}", "Falta R$ {saldo}". With something to pay, the payment block of milestone 10 (Pix or card, through Asaas); never a PIX key (ADR 0048). An order made before ADR 0048 that still waits for its sinal, while no online payment is open (the store does not take online payments now, or the block could not be read, or in Minhas encomendas), also shows "Sinal: R$ {sinal}" under the totals, with "Falar com a loja".
- "Falar com a loja" (wa.me: "Olá! Sobre o pedido P-0231…").
- Not logged in: "Adicionar às minhas encomendas" opens Entrar, then adds it. Logged in: "Adicionar às minhas encomendas". After it: "Pedido adicionado às suas encomendas." Already in this account: "Este pedido já está nas suas encomendas." In another account: "Este pedido já está em outra conta. Se foi engano, fale com a loja."
- **Acompanhar pedido** box on the store page (section on): "Tem o link do pedido? Cole aqui." with "Abrir". A link from another store or an unknown one: "Não achamos este pedido. Confira o link que a loja enviou."
- A wrong or old link (the store sent a new one): "Este link não vale mais. Peça o link novo à loja." with "Falar com a loja".
- While it loads: "Carregando o pedido…". When the order cannot be read: the connection or server sentence ("Sem conexão com o servidor. Confira a internet e tente de novo." or "O servidor não respondeu. Tente de novo em instantes.") with "Tentar de novo".
- "Adicionar às minhas encomendas", when anonymous, goes to Entrar with nothing about the order in the address: the page keeps, for this tab only and for 15 minutes, that the client asked to add the order, and Entrar sends the client back to this page, which adds it at once. The same goes for "Entrar" on Pedido feito. A client who opens an old Entrar address, or whose wait ran out, is just signed in and taken to Minhas encomendas.
- After the order is added, "Ver minhas encomendas" (a link to the list) takes the focus. If the session ended while the client was there: "Sua sessão acabou. Entre de novo para adicionar o pedido." When the app cannot tell whether the client is signed in: "Sem conexão com o servidor. Confira a internet e tente de novo." and nothing is sent to Entrar.

### Entrar (client) and Minhas encomendas

- Login never blocks ordering or tracking. Title "Entrar", "Para ver todos os seus pedidos, de todas as lojas Encomendo."
- "Continuar com o Google", then "ou", "E-mail" and "Receber código". On a store page, "Continuar com o Google" opens the Encomendo account page (`conta.encomendo.com.br`) and comes back to the store page signed in, with "Voltando para a loja…" while it returns. The Google button exists only at `conta`; a store page shows a link to it. No tracking link or order is ever carried in that address.
  - After it: "Enviamos um código de 6 dígitos para {email}. Ele vale por 10 minutos." Field "Código", button "Entrar", link "Reenviar código" (after 60 s: "Reenviar em {n} s"), "Usar outro e-mail".
  - Errors: "Informe seu e-mail.", "Confira o e-mail.", "Informe o código de 6 dígitos.", "Código incorreto. Você tem mais {n} tentativas.", "Código vencido. Peça um novo.", "Muitas tentativas com este código. Peça um novo.".
  - "Código incorreto. Você tem mais 1 tentativa." when one try is left. After "Código vencido" or "Muitas tentativas com este código", "Reenviar código" works at once, with no wait.
  - Too many tries (429): "Muitas tentativas. Tente de novo em {tempo}." ("30 segundos", "2 minutos"). No connection: "Sem conexão com o servidor. Confira a internet e tente de novo."
  - Google refused: "Não conseguimos entrar com o Google. Tente de novo ou use o e-mail."
  - Google needs the e-mail confirmed (the account exists, Google does not vouch for the address): the code step with "Para entrar com o Google, confirme este e-mail com o código." above "Enviamos um código de 6 dígitos para {email}. Ele vale por 10 minutos."
  - After an error, the keyboard goes to the field that was refused (E-mail or Código), and to E-mail after "Usar outro e-mail".
- **Minhas encomendas** (also at `conta.encomendo.com.br`): one card per order, newest first: the store name and logo, "P-0231", the current step by its client label, "Entrega prevista {data}" or "Aguardando o sinal", "Falta R$ {saldo}" when something is due. Tapping opens the tracking view of that order.
  - Filter chips by store when the account has orders in more than one: "Todas" and one chip per store, over the orders loaded so far. "Carregar mais" brings the next page. A cancelled order's card says "Cancelado" and shows no date or "Falta".
  - Under the title, "Conta: {e-mail}". While loading: "Carregando suas encomendas…". When it cannot be read, the connection or server sentence with "Tentar de novo".
  - Empty: "Você ainda não tem encomendas aqui. Ao fazer um pedido logado, ou abrir o link de um pedido e tocar em Adicionar às minhas encomendas, ele aparece aqui."
  - "Seu nome" (editable, "Salvar") and "Sair". After "Salvar": "Nome salvo." (it goes away when the client types again). If the name was changed elsewhere: "Seu nome foi alterado em outro lugar. Confira e salve de novo." and the field shows the name as it is now. After Sair: "Você saiu da sua conta." with "Entrar", and nothing typed in Entrar is kept. If "Sair" cannot reach the server, the client stays signed in and sees the connection or server sentence.
  - One order, from a card: the tracking view above, with "Minhas encomendas" as the way back, no "Adicionar às minhas encomendas", and, while something is due, "Pague pelo link do pedido que a loja enviou." (no PIX key, ADR 0048). An order that is not this account's: "Não achamos este pedido nas suas encomendas." With no session: Entrar, then back to the order. If the connection fails before the session is known: "Sem conexão com o servidor. Confira a internet e tente de novo." with "Tentar de novo". If the session ends while the list is open, the client goes to Entrar and back to the list.

### E-mails to clients

- **Código:** subject "Seu código Encomendo: {código}"; body "Use o código {código} para entrar. Ele vale por 10 minutos. Se não foi você, ignore este e-mail."
- **Pedido feito:** subject "Pedido P-0231 na {loja}"; body: "Recebemos seu pedido P-0231 na {loja}.", the items in plain words, "Total R$ {total}", then the payment lines of "E-mail Pedido feito" (ADR 0046: what to pay, the 24 hours and the order's link), "Pronto até {data}, se for pago hoje." Since ADR 0048 every store page order is paid when it is made, and the e-mail never carries a PIX key. Nothing else is ever sent to a client by e-mail.

### Página da loja (portal builder, admin)

Menu: Hoje · Pedidos · Compras · Produção · Estoque · Catálogo · Clientes · Financeiro · **Página da loja** · Equipe · Configurações. "Página da loja" needs `portal:write` (Dono, Admin).

- Title "Página da loja" with the state badge ("No ar" or "Em preparação") beside it, and under it the address `{slug}.encomendo.com.br` and "Estilo da página: {estilo}" with the save state. The actions are one group on the right: "Abrir" (opens outside the Android shell), "Copiar" (after it: "Endereço copiado."; when the browser refuses: "Não foi possível copiar. Selecione o endereço e copie."), "Ver prévia" (below 901 px only) and "Publicar" or "Tirar do ar". On the phone they are two rows of two, in that order.
- **Prévia ao lado** (ADR 0036): the screen is a preview-first workspace. The head shows the store address, the page style in use, the save state and "Publicar" or "Tirar do ar". Below it the groups "Modelo", "Identidade e cores", "Cabeçalho", "Banner principal", "Faixa", "Catálogo", "Rodapé" and "Informações" (ADR 0037; "Aparência" became the first five and "Seções" moved into "Catálogo"; the "Pagamento" group, with the PIX key, was removed by ADR 0048) sit beside a live preview of the store with the owner's own catalog, drawn by the same composition as the real page and following the unsaved values. The preview and the open group each stand on their own sheet: the preview's is titled "Prévia da loja" and holds the device control "Computador" / "Celular" (only where the window is wide enough to hold a desktop page beside the form, 1360 px and up; anywhere narrower the preview is a phone), which changes the preview's own layout, not only its size. The open group's sheet is titled by the group's name ("Modelo do negócio" for "Modelo").
  - Save state: "Alterações não salvas" while the form differs from what is saved; "Salvando…" while it saves; "Página da loja salva." after it. "Alterações não salvas" and "No ar" / "Em preparação" are separate indicators: an unsaved field never makes the live store a draft.
  - On the phone, and in a window narrower than 900 px, one group is edited at a time and the preview opens full screen with the existing "Ver prévia" (dialog title "Prévia da página") and closes with "Fechar", back to the same group with the unsaved values kept.
  - Hint over the preview, before the frame: "Prévia: mostra só o que está marcado No portal. Clique em uma parte da prévia para editá-la." While it loads: "Carregando a prévia…"; when it cannot be read: "Não foi possível carregar a prévia." with "Tentar de novo", and the form keeps working.
- **Modelo:** hint "O modelo muda as palavras da loja, como Peças, Produtos ou Módulos. A aparência da página é o estilo, em Identidade e cores." One row per template ("Genérico", "Motos", "Energia solar", "Móveis planejados") with its words ("{Peças} · {Serve em} · {Montagem}"). The current one is marked "Em uso". Button "Usar este modelo", then a confirmation: "Usar o modelo {nome}? As palavras da loja passam a ser {Peças}, {Serve em} e {Montagem}. Categorias e o campo {Serve em} que faltam são criados; nada é apagado." When the store's page style is not a style of the new template, the confirmation adds "O estilo {estilo} é só do modelo {modelo}; a página volta ao Padrão." (`{estilo}` is the style in use, `{modelo}` the template that owns it). The title, cover text and button the owner saved are kept and come back when a style is chosen again. A template with no "Serve em" field (Genérico) says "As palavras da loja passam a ser {Itens} e {Montagem}. As categorias que faltam são criadas; nada é apagado." "Usar modelo" / "Voltar". After it: "Modelo {nome} em uso." and, when the template suggests another status list: "Este modelo sugere a lista de status {lista}. Você pode trocar em Configurações." with "Ir para Configurações".
- **Aparência:** "Logo" (square, at least 256 px; JPEG, PNG or WebP up to 5 MB), "Foto de capa" (wide, at least 1200 × 400 px), each with "Enviar", "Trocar", "Remover" (while a photo goes up: "Enviando a foto…"); "Cor da loja", the palette swatches by name ("Grafite", "Azul", "Verde", "Vinho", "Laranja queimado", "Petróleo", "Roxo", "Marrom", "Oliva", "Índigo"), the current one marked.
  - Photo errors: those of Catálogo, with this page's limit of 5 MB ("Esta foto passa de 5 MB.", "Use uma foto JPEG, PNG ou WebP de até 5 MB.").
  - **"Estilo da página"** (ADR 0036): one card per style of the template in use, and "Padrão" first, always, with the one in use marked "Em uso". Motos has "Padrão", "Custom", "Clássica" and "Esportiva"; a template with no styles shows only "Padrão". Under the cards: "Prévia com os seus itens. Salve para usar na loja." Choosing a card changes the preview at once, with the store's own catalog, and is saved with "Salvar". Choosing "Esportiva" suggests the swatch "Vinho" but never changes "Cor da loja" by itself: under the cards it says "Sugestão de cor para este estilo: Vinho." with the button "Usar Vinho" (it goes away once the colour is Vinho, and focus moves to the chosen swatch in "Cor da loja"). The brand colour is a separate choice: a style never changes "Cor da loja". A style changes how the page is arranged, never prices, dates or the order of a client who already ordered.
  - **"Capa"**: "Título da capa" (hint "Até 60 caracteres. Vazio: o nome da loja."), "Texto da capa" (hint "Até 160 caracteres. Vazio: a descrição da loja."), "Botão da capa" (a choice: "Ver kits prontos", "Monte o seu", the store's own fit question such as "Qual a sua moto?", and "Sem botão"; a destination whose section or "Filtro da página" is off is not offered for a new choice; a button saved earlier whose destination was turned off since stays saved and selected in the editor, and the page shows no button for it.) and "Enquadramento da foto de capa" (the owner taps or clicks the cover photo to mark the main point and can move it with the arrow keys, 1 % at a time, 10 % with Shift, with the hint "Toque na foto para escolher o ponto principal." and the button "Centralizar"; the preview follows it; shown only when the store has a cover. The photo is one control named "Ponto principal: {x}% na horizontal, {y}% na vertical", and a line only a screen reader reads says "Use as setas para mover o ponto; com Shift, de 10 em 10."). A new cover photo, or removing it, clears the point. The cover shows on the page only when the store is published and has a style.
  - Errors: "Escolha um estilo do modelo em uso.", "Use um título de até 60 caracteres.", "Use um texto de até 160 caracteres.", "Escolha um destino da lista.", "Escolha um ponto da foto de capa.".
- **Seções:** switches "Kits prontos", "Monte o seu", "Acompanhar pedido", each with its hint ("Kits montados por você, com preço fechado.", "O cliente escolhe {peça} por {peça}.", "Campo para o cliente abrir o pedido pelo link."). At least one of the first two: "Deixe Kits prontos ou Monte o seu ligado." "Filtro da página": the store's fields, or "Nenhum", hint "O cliente escolhe primeiro: {Serve em}.".
- **Informações:** "Descrição curta" (hint "Aparece sob o nome e quando o link é compartilhado. Até 160 caracteres."), "Horário" (hint "Como Seg a sex, 9h às 18h."), "Endereço para retirada"; "WhatsApp da loja" shows the number of Configurações ("Não informado" when none is set) with "Alterar em Configurações" (only for the Dono, who opens Configurações); "Mais informações": up to five, each "Título" and "Texto", "Adicionar informação", "Remover".
  - Errors: "Use até 160 caracteres.", "Use até 120 caracteres.", "Use um endereço de até 200 caracteres.", "Informe o título.", "Use um título de até 30 caracteres.", "Informe o texto.", "Use um texto de até 300 caracteres.", "Use até 5 informações.".
- **Pagamento:** removed by ADR 0048, with the PIX key ("Chave PIX", "Nome de quem recebe"). The store page is paid only through Asaas, set up in Configurações › Pagamento. While the store does not take orders through the site, the page bar says so (see "Asaas como única forma de pagamento").
- Buttons "Salvar" (each tab, Aparência included; after it: "Página da loja salva.") and, at the top, "Publicar" or "Tirar do ar".
  - "Publicar": "Publicar a página da loja? Ela fica aberta para qualquer pessoa em {slug}.encomendo.com.br." "Publicar" / "Voltar". After it: "Página publicada." Without anything No portal: "Marque ao menos um item ou kit No portal antes de publicar." with "Ir para Catálogo".
  - "Tirar do ar": "Tirar a página do ar? Os clientes veem Loja em preparação. Os links de pedidos continuam funcionando." "Tirar do ar" / "Voltar". After it: "Página fora do ar."
- "Outra pessoa alterou esta página. Recarregue para ver a versão atual.", with "Recarregar".

### Aparência da página (ADR 0037)

Drafted by Claude on 2026-12-02 from the owner's request (IRON GARAGE is only the reference configuration). Every setting is optional; a store that never edits it keeps its page as it is.

- **Clicar na prévia:** the hint before the preview says "Clique em uma parte da prévia para editá-la." and, under the preview, the part the pointer is over is named "Editar: {grupo}". A click on the header, banner, strip, catalog or footer of the preview opens its group. The tab list stays the keyboard path.
- **Identidade e cores:** "Estilo da página", "Logo", "Cor da loja" (as before) and **"Cores da loja"**: the card "Automática" (hint "Usa o estilo e a Cor da loja.") and one card per combination: "Claro", "Areia", "Oceano", "Noite", "Garagem", each with its swatches and the word "Claro" or "Escuro". "Personalizar cores" (closed by default) lists "Fundo da loja", "Fundo das seções", "Produtos e formulários", "Texto principal", "Texto secundário", "Destaque", "Fundo dos botões", "Texto dos botões", "Ícones e links", "Fundo do cabeçalho", "Textos e ícones do cabeçalho", "Fundo do rodapé", "Textos do rodapé", each with a colour picker and its hex code.
  - Changing a background re-picks the text colours on it that the owner has not set, so they stay legible.
  - "Cor da loja" carries the hint "Vale quando as Cores da loja estão em Automática."
  - A pair below WCAG AA is named under "Estas cores ficam difíceis de ler:", with an icon and words: "{Texto principal} sobre {Fundo da loja}: 3,2:1 (mínimo 4,5:1)." The same message also sits under the text colour's own field. The button "Ajustar contraste" fixes what it can; when no text colour can reach the minimum on those backgrounds: "Algumas cores não chegam ao contraste mínimo com estes fundos. Mude um dos fundos." Saving is refused while a pair fails; the server says the same on the field.
- **Cabeçalho:** "Mostrar": "Logo e nome", "Só o logo", "Só o nome". "Links do cabeçalho" (até 3): "Texto do link", "Leva para" ("Kits prontos", "Monte o seu", "Acompanhar pedido", "Sobre a loja", "Rodapé e contato"), "Subir", "Descer", "Remover", "Adicionar link" (with three: "Use até 3 links."). A link whose section is off: "Destino oculto: este link não aparece na loja." "Carrinho no cabeçalho": "Não mostrar no cabeçalho", "Só ícone", "Ícone e texto", "Só texto"; "Texto do carrinho" (empty: "Carrinho").
- **Banner principal:** "Foto de capa" and "Enquadramento da foto de capa" (as before), "Título", "Texto", "Mostrar botão", "Texto do botão" (empty: the default words of the destination, such as "Ver kits prontos"), "Leva para" (the sections above and the store's fit question), "Escurecer a foto" (0 to 80 %) and "Fundo sólido atrás do texto". With no destination available, "Mostrar botão" is disabled with "Ligue Kits prontos, Monte o seu ou Acompanhar pedido para ter um destino." On Padrão: "No estilo Padrão, a foto aparece abaixo do cabeçalho, sem título nem botão. Escolha um estilo em Identidade e cores para usar o banner completo."
- **Faixa:** "Mostrar a faixa"; up to 4 items, each "Texto", "Ícone" (optional: "Vídeo", "Atendimento", "Comunidade", "Calendário", "Entrega", "Garantia", "Ferramenta", "Prazo", "Estrela", "WhatsApp", "Pacote", "Coração"), "Tipo" ("Só texto", "Link", "Botão") and, for Link and Botão, "Leva para" (a section, or "Endereço externo" with an https address). A link or button item whose section is off: "Destino oculto: este item aparece só como texto na loja." A plain-text item is never drawn as a link. An external link opens in a new tab.
- **Catálogo:** the old "Seções" and "Filtro da página", then "Exibição de preços": "Destaque" ("Pagamento à vista / Pix", "Parcelamento no cartão"), "Mostrar preço à vista / Pix", "Mostrar parcelas", "Mostrar total parcelado". The installment choices are disabled: "O Encomendo ainda não calcula parcelas. Estas opções passam a valer quando a loja tiver parcelamento configurado." Under them: "Produtos com Preço sob consulta mostram Consultar produto, em qualquer configuração." Hiding the price shows "Preço na revisão do pedido" on the card; the cart, summary and checkout always show every value.
- **Rodapé:** "Mostrar o rodapé"; "Logo ou nome", "Sobre nós" (até 300 caracteres), "Contato" ("E-mail", "Telefone"; WhatsApp and "Endereço para retirada" are read from Configurações and Informações and shown with where to change them), "Redes sociais" (até 6, one per network: "Instagram", "Facebook", "TikTok", "YouTube", "X (Twitter)", "LinkedIn", "Pinterest", "Site"; https only), "Imagem do rodapé" (Enviar, Trocar, Remover; "Faixa acima do rodapé" or "Fundo do rodapé", the focal point, "Escurecer a foto" 30 to 80 %; with "Faixa acima do rodapé" and a photo: "Título sobre a foto" (até 80, uma linha) and "Texto sobre a foto" (até 240), drawn over a darkened side of the photo), "Destaque do rodapé" ("Mostrar destaque", hint "Uma faixa abaixo da foto. Não precisa de foto. Sem título e sem texto, ela não aparece."; "Título do destaque" até 40, "Texto do destaque" até 160, "Observação" até 200, "Aparece pequena, abaixo do destaque."). Order on the page: the photo with its words, the highlight band, then the columns. Empty parts are never drawn.
- **Importar estilo / Exportar estilo (arquivo de estilo, ADR 0037 seção 10):** two secondary buttons in "Identidade e cores", under "Estilo da página", in the group "Arquivo de estilo" ("Exporte o estilo do formulário para guardar ou levar a outra loja. Importe um arquivo para preencher o formulário."): "Importar estilo" and "Exportar estilo".
  - "Importar estilo" opens the dialog "Importar estilo (JSON)": "Arquivo de estilo" (the file field) with the hint "Arquivo .json exportado do Encomendo, até 64 KB. Fotos não vêm no arquivo: envie-as no editor." and "Cancelar". A good file leads to "Importar estilo?": "O arquivo substitui no formulário: {grupos}. Nada é salvo até você clicar em Salvar." with "Importar estilo" and "Voltar". After it: "Estilo importado. Confira a prévia e clique em Salvar." (and, when the file has the price display: "O Catálogo tem o seu próprio Salvar."); the preview changes at once and the page says "Alterações não salvas". The five look groups share one "Salvar"; Catálogo has its own.
  - A file with any problem changes nothing: "Nada foi importado." under "O arquivo tem valores que não podem ser usados.", with the problems under the group names ("Identidade e cores", "Cabeçalho", "Banner principal", "Faixa", "Catálogo", "Rodapé") and the field of each. Other refusals: "Este arquivo não é um JSON válido.", "Este arquivo não é um estilo do Encomendo.", "Esta versão do arquivo de estilo não é suportada.", "Este arquivo é grande demais. O limite é 64 KB.", "Campos desconhecidos: {caminhos}." (até 5, then "e mais {n}"), "Este arquivo de estilo não tem nenhum grupo para aplicar.", "Não foi possível ler o arquivo.", "Este estilo de página não existe no Modelo da loja.", "Use uma cor no formato #RRGGBB.", "Campo obrigatório.", "Use um destes valores: {lista}.".
  - "Exportar estilo" downloads the form as it is now, as "{loja}-estilo.json". The file holds no photos, sections, filter, Informações, Modelo or publish state.
- Errors: "Use um texto de até {n} caracteres.", "Informe o texto.", "Escolha um destino da lista.", "Use um endereço que comece com https://.", "Use um endereço do {Instagram}.", "Confira o endereço.", "Confira o e-mail.", "Confira o telefone: use DDD e 8 ou 9 dígitos.", "Use até 3 links.", "Use até 4 itens.", "Use até 6 redes.", "Esta rede já está na lista.", "Informe o endereço.", "Escreva em uma linha só, sem quebras de linha.", "Use só texto, sem caracteres de controle.".

### Detalhe do item (store page)

Added on 2026-12-02 from the owner's review ("não há como clicar no item e inspecionar descrições"). On every store page style, the item's name and photo on its card open a dialog (a full-height sheet on a phone): the photos ("Fotos", each thumbnail "Ver foto {n} de {total}"), the name, the full description with its line breaks, the price as the card shows it, "Pronto em até {n} dias", "Você escolhe: {opções}." when the item has client options, the same "Adicionar" and quantity controls as the card, and "Fechar". An item with "Preço sob consulta" shows "Consultar produto" and no "Adicionar". Esc and "Fechar" close it and focus returns to the card.

### Preço sob consulta (Catálogo and store page; ADR 0037)

- Item and kit forms: the checkbox "Preço sob consulta" (hint "O cliente vê Consultar produto e fala com a loja pelo WhatsApp. Não entra em pedidos nem kits."), which hides "Preço". Lists show "Sob consulta" in the price column.
- Errors: "Tire o preço ou desmarque Preço sob consulta.", "Este item está em um kit. Tire-o dos kits antes de marcar Preço sob consulta.", "Este item está com preço sob consulta e não pode entrar em um kit.", "Este item está com preço sob consulta. Defina um preço para vendê-lo."
- Novo pedido (Pedidos): an on-request row of the catalog picker cannot be chosen and says "Preço sob consulta: não entra em pedidos."
- Store page card: "Preço sob consulta" and the link "Consultar produto" (WhatsApp, "Olá! Quero consultar o preço de {nome}."); without the store's WhatsApp: "Consulte a loja pelos contatos desta página." and no buy button. Never "R$ 0,00", never installments. A product that comes with no price and is not on request (an incomplete record) shows "Preço indisponível" and no buy button.

### Changes to Pedidos, Pedido and Hoje

- **Pedidos:** a store page order shows the badge "Da loja" beside its number; a filter "Da loja".
- **Pedido (the order screen):**
  - Under the customer: "Feito pela página da loja em {data}", and when the client typed a name other than the customer's: "Pedido feito como {nome}". The client's e-mail ("E-mail do cliente: {email}") and "Observação do cliente" when given.
  - Before the first save by the team: "Fornecedor e custo são fixados no sinal." in place of the supplier and cost lines.
  - With a client account: "Na conta do cliente" and, for Dono and Admin, "Desvincular da conta do cliente" ("Desvincular? O pedido sai de Minhas encomendas do cliente, e o link do pedido muda: quem tinha o link antigo não consegue mais abrir o pedido." "Desvincular" / "Voltar"; after it: "Pedido desvinculado. Envie o link novo ao cliente." with "Enviar pelo WhatsApp", which opens through the same path as "Abrir o WhatsApp"). If the order is no longer in an account: "Este pedido não está mais na conta de um cliente. Recarregue para ver a situação atual." with "Recarregar".
  - **Histórico** gains "Pedido feito pela página da loja", "O cliente adicionou o pedido à conta dele" and "Ana desvinculou o pedido da conta do cliente".
- **Sentences of the payment calls' problem codes, added during the build (the admin step, 10.8; none of them was specified):**
  - `provider_unavailable`: "Não foi possível falar com o Asaas agora. Tente de novo em instantes." (the sentence of Configurações › Pagamento, now on every payment call).
  - `account_not_approved`: "A conta no Asaas ainda não foi aprovada."
  - `provider_key_rejected`: "O Asaas deixou de aceitar a chave de acesso da conta. Fale com o suporte do Encomendo."
  - `online_payment_off`: "Este pedido não aceita mais pagamento online." (the order was cancelled or handed over meanwhile).
  - `conflict`: "Esta ação ainda está sendo feita. Tente de novo em instantes."
  - `charge_not_open`: "Esta cobrança já não está aberta. Recarregue para ver a situação." (cancelling, or "Enviar pelo WhatsApp" of, a Cobrança that is no longer open).
  - `charge_already_paid`: "Esta cobrança acabou de ser paga. O pagamento é registrado no pedido."
  - `nothing_to_charge`: "O pedido não tem mais nada a cobrar disso. Recarregue para ver a situação."
  - `charge_state` (a refund of a payment holding no money): "Este pagamento não tem valor a devolver. Recarregue para ver a situação."
  - The refund dialog's field refusals use the server's own sentence ("O valor passa do que pode ser devolvido (R$ {máximo}).") and, when none comes, "Informe um valor maior que zero.".
  - A team member who left, on the lines of "Cobranças": "Alguém da equipe criou uma cobrança de {valor}".
  - Página da loja › Catálogo, "Parcelamento no cartão", "Mostrar parcelas" and "Mostrar total parcelado" are off until the account is approved: "O parcelamento no cartão vale quando a conta do Asaas da loja for aprovada, em Configurações › Pagamento."; once it is, "O parcelamento vem do Asaas e aparece nos produtos que podem ser divididos em duas ou mais parcelas. O total parcelado só aparece quando o servidor o informa."
  - Financeiro, "Acréscimo do cartão": "Pago pelos clientes no parcelamento. Não entra nos totais acima."
- **Hoje, "Precisa de você":** "{P-0231} {cliente} Pedido da loja, aguardando o sinal." for each store page order still waiting, newest first, as the other entries name the order and the customer; from day 4 it reads "Aguardando o sinal há {n} dias." as for any order.

## Milestone 8 screens

Drafted by Claude on 2026-11-29 for milestone 8, for the user to review in the plan's PR (ADR 0034). The messages in "Account and store screens" and the date and money conventions of "Milestone 4 screens" apply here too.

### Atividade (admin; Dono and Admin)

- Menu entry "Atividade", after Equipe. Title "Atividade da loja". Under it: "Quem mudou o quê na loja nos últimos 12 meses."
- **Filters:** "Área" ("Todas", "Pedidos", "Clientes", "Catálogo", "Fornecedores", "Compras", "Estoque", "Produção", "Página da loja", "Equipe", "Configurações"), "Pessoa" ("Todas", then the team, then "O sistema", "A página da loja", "O cliente"), "De" and "Até" (dd/mm/aaaa), "Limpar filtros". On the phone they sit in a full-screen sheet "Filtros", opened by "Filtrar" ("Filtrar (2)" with two active), with "Ver resultados" and "Fechar".
- **Entries,** newest first, grouped under "Hoje", "Ontem" or the date:
  - "{quem} {criou | alterou | excluiu} {o assunto}", with the time ("14:32") and the area as a tag.
  - {quem}: the member's name, "O sistema", "A página da loja", or "O cliente". A member who left: their name, or "Ex-membro" when it is unknown.
  - With no one signed in (an invitation accepted, or the store's creation at sign-up), the sentence names no one: "{nome} entrou na equipe pelo convite." or "A loja foi criada.", and other such changes read "{O assunto} foi {criado | alterado | excluído}." (the participle agrees with the subject: "As configurações foram alteradas.", "A categoria Bancos foi excluída."). When the invitation's person has no name to show: "Uma pessoa entrou na equipe pelo convite." These entries are listed under "Pessoa: Todas" only.
  - {o assunto}: "o pedido P-0231", "o cliente {nome}", "o item {nome}", "o kit {nome}", "a categoria {nome}", "o campo {nome}", "o fornecedor {nome}", "o pedido de compra C-0012", "o item de estoque {nome}", "o trabalho de {item} (P-0231)", "as etapas da produção", "as configurações", "a página da loja", "o convite para {e-mail}", "a participação de {nome} na equipe", "a linha de compra {nome}". When the reader may not read the name, the kind's own words stand alone: "o pedido", "o item", "o trabalho de produção", "o convite", "a participação na equipe". A kind this screen does not know yet reads "um registro".
  - Button "Ver alterações" opens the entry: one line per field, "{campo}: {de} → {para}". On creation, "{campo}: {para}"; on deletion, "{campo}: {de}". Empty values read "vazio". Yes or no: "Sim" or "Não". Money: "R$ 1.234,56". Dates: dd/mm/aaaa.
  - Changes to a child of the subject say whose: "Item {nome}: Situação: A comprar → Comprado", "Pagamento de R$ 300,00 (Pix): Anulado: Não → Sim".
- **Costs:** the Dono sees cost and price-paid fields; the Admin never does, and an entry made only of them is not listed for the Admin.
- "Carregar mais". While loading: "Carregando a atividade…". Empty: "Nada mudou neste período." (with filters: "Nada encontrado com estes filtros."). When it cannot be read: the connection or server sentence with "Tentar de novo" (after a failed "Carregar mais" it asks for that page again, not the list from the start). If the period is refused (start after end), the message sits under "Até", and on the phone the "Filtros" sheet stays open with it: "Confira as datas: "De" não pode ser depois de "Até"." If the role lost the right meanwhile: "Você não tem mais permissão para ver a atividade."

### Minha conta (admin; every role)

- In the menu's account block, above "Trocar de loja": "Minha conta".
- Title "Minha conta". "Nome", "E-mail" (read only), "Loja: {loja}", "Papel: {Dono | Admin | Funcionário | Visualizador}". Three sheets, who you are apart from the store: "Seus dados" (Nome, E-mail), "Nesta loja" (Loja, Papel) and "Avisos por e-mail".
- Group "Avisos por e-mail": switch "Avisar quando chegar um pedido pela página da loja", hint "Vale só para esta loja." Saved at once: "Aviso ligado." / "Aviso desligado." Another device changed it meanwhile: "Este aviso foi alterado em outro lugar. Recarregue para ver como está." Saving fails: "Não foi possível salvar. Tente de novo." and the switch returns to where it was. The "outro lugar" message comes with "Recarregar", which reads the switch again. While the screen reads: "Carregando…". When it cannot be read: the connection or server sentence with "Tentar de novo".

### E-mail to staff: new store page order

- Subject: "Novo pedido na página da loja: P-0231"
- Body: "A {loja} recebeu o pedido P-0231 pela página da loja.", "{n} itens · Total R$ {total} · Sinal a confirmar R$ {sinal}" ("1 item" for one), "Abrir o pedido: {link}", then "Você recebe este aviso porque ligou Avisos por e-mail em Minha conta. Para desligar: {link de Minha conta}". Never the client's name, phone, e-mail or address.

### Excluir minha conta (store app, Minhas encomendas)

- Under "Sair": the plain button "Excluir minha conta".
- Dialog "Excluir sua conta?": "Suas encomendas saem desta lista, mas continuam nas lojas. Os links de acompanhamento que você recebeu continuam funcionando. Isso não pode ser desfeito." Buttons "Excluir conta" and "Cancelar" (the keyboard lands on "Cancelar").
- After it: the client is signed out and sees "Sua conta foi excluída." on Entrar. When it fails: "Não foi possível excluir a conta. Tente de novo." inside the dialog.

### Changes elsewhere

- **Histórico** (order screen) gains "O sistema moveu para {status}" (after the sinal, or after "Liberar sem sinal") and "O cliente excluiu a conta".
- **Staff e-mails** (Criar conta, Convidar para a equipe, Esqueci a senha) refuse letters with accents and other non-ASCII characters with "Confira o e-mail.", as client e-mails do.
- **Store page:** after the sinal is recorded, "Acompanhar pedido" shows the order at its next step instead of "Aguardando o sinal".

## Milestone 10 screens

Drafted by Claude on 2026-12-02 for milestone 10 (ADR 0039, accepted), for the user to review in the milestone's pull request. Everything here exists only while the server's `ASAAS_ENABLED` is on, except "Pedir sinal" and "Pede sinal". The money, date and error conventions of "Milestone 4 screens" apply here too. Nothing here shows a supplier, a cost or "Pode atrasar" to a client, and the Taxa do Encomendo is shown to the Dono only.

### Configurações › Pagamento (Dono)

- New section "Pagamento" in Configurações, after "Prazos e sinal". The Admin, Funcionário and Visualizador don't see it.
- **Without an account:** "Receba Pix e cartão pela página da loja e por link de pagamento. O dinheiro cai na conta da loja no Asaas." and "Sem a conta aprovada, a página da loja fica no ar, mas não recebe pedidos." (ADR 0048) with "Receber pelo Asaas".
  - Step 1, "Termos": "O Encomendo cria uma conta no Asaas em nome da loja. Em cada pagamento online, {taxa} fica com o Encomendo (Taxa do Encomendo); o restante, menos as tarifas do Asaas, é da loja." ({taxa} is the store's rate, "1%" by default, ADR 0048) with the box "Li e aceito os termos" and the link "Ler os termos" (the text of `docs/legal/termos-pagamento-asaas.md`, version {n}). When the terms change, the Dono sees "Os termos do pagamento online mudaram. Leia e aceite para continuar recebendo." with "Ler e aceitar"; until then nothing stops, the banner stays.
  - Step 2, "Dados da conta": "Nome ou razão social", "E-mail" (hint "O Asaas envia o acesso da conta para este e-mail."), "CPF ou CNPJ", "Data de nascimento" (CPF) or "Tipo de empresa" ("MEI", "Limitada", "Individual", "Associação"; CNPJ), "Celular", the address fields of Clientes, "Renda ou faturamento mensal". Button "Criar conta no Asaas". While it sends: "Criando a conta…".
  - Errors: the field messages of Clientes, "Confira o CPF.", "Confira o CNPJ.", "Informe a data de nascimento.", "Informe a renda ou o faturamento mensal.", and from Asaas: "O Asaas recusou estes dados: {motivo}." Asaas down: "Não foi possível falar com o Asaas agora. Tente de novo em instantes."
- **With an account:** "Conta no Asaas" with its state, in words and an icon:
  - "Envie os documentos": "O Asaas enviou um e-mail para o endereço informado, com o acesso à conta. Crie a senha e envie os documentos da loja pelo app ou site do Asaas." with "Abrir o Asaas" (Asaas's login, in a new tab).
  - Under every state but "Aprovada" (ADR 0048): "Até a conta ser aprovada, a página da loja fica no ar, mas não recebe pedidos."
  - "Em análise": "O Asaas está analisando a conta. Avisamos aqui quando terminar."
  - "Aprovada": "A loja recebe pagamentos online."
  - "Recusada": "O Asaas recusou a conta: {motivo}. Fale com o suporte do Encomendo."
  - "Atualizar situação" reads the state again.
- **"Juros do parcelamento"** (approved accounts): "A loja paga (parcelado sem juros)" or "O cliente paga (o valor da parcela aumenta)". Hint: "Vale para o cartão em até 12x. Pix não tem acréscimo. O cartão à vista só tem acréscimo quando o cliente paga a antecipação." When the store's own rates can't be read: "As parcelas usam as tarifas padrão do Asaas. Se a loja negociou outra tarifa, ela não aparece aqui."
- **"Antecipação automática do cartão"** (switch; when Asaas doesn't answer for it: "Antecipação automática: indisponível no momento."): "Desligada: o cartão à vista cai em 32 dias e o parcelado, uma parcela por mês. Ligada: o Asaas adianta o dinheiro do cartão." (the timing comes from Asaas, sandbox check 7) Saved at once: "Antecipação ligada." / "Antecipação desligada." Its cost note and "Taxa de antecipação" are in "Asaas como única forma de pagamento" (ADR 0048).
- **"Taxa do Encomendo"**: "Este mês: R$ {valor} em {n} pagamentos." with "Ver por mês": a list "Mês", "Pagamentos", "Recebido pela loja", "Taxa do Encomendo", "Devolvida". Hint "{taxa} de cada pagamento online, já descontado no Asaas. Pagamentos registrados à mão, só em pedidos feitos pela equipe, não pagam a taxa." ({taxa}: the store's rate, ADR 0048)
- "Pix e cartão aparecem na página da loja quando a conta for aprovada. Só então a página recebe pedidos." (ADR 0048; the PIX key of Página da loja no longer exists.)

### Desvincular conta do Asaas (Dono; ADR 0047)

- **Where:** at the end of Configurações › Pagamento, under every state of the account (also "Envie os documentos", "Em análise" and "Recusada"), a quiet button "Desvincular conta do Asaas".
- **The confirmation:** title "Desvincular a conta do Asaas?", then:
  - "O Encomendo deixa de usar a conta do Asaas desta loja. A conta continua existindo no Asaas, com o saldo da loja: os saques e extratos seguem pelo app ou site do Asaas."
  - "A partir de agora:" followed by the list
    - "A página da loja continua no ar, mas deixa de receber pedidos.";
    - "Não é possível criar cobranças nem devolver pagamentos pelo Encomendo. Devoluções e contestações feitas no Asaas depois disso não aparecem no Encomendo.";
    - "As cobranças e os pagamentos já feitos continuam nos pedidos.";
    - "O Asaas pode avisar por e-mail que deixou de enviar avisos ao Encomendo."
  - "Para voltar a receber pelo Encomendo, é preciso criar uma conta nova no Asaas."
  - Buttons "Desvincular" (destructive) and "Voltar".
- **While it sends:** "Desvinculando…".
- **After it:** "Conta do Asaas desvinculada." The section shows the state without an account ("Receber pelo Asaas").
- **The refusal** (`409 account_in_use`): "Não dá para desvincular agora. Resolva antes:" with one line per kind that has a count, in this order:
  - "{n} cobrança aberta" / "{n} cobranças abertas";
  - "{n} pagamento em andamento (Pix gerado ou cartão em análise)" / "{n} pagamentos em andamento (Pix gerado ou cartão em análise)";
  - "{n} pagamento a devolver" / "{n} pagamentos a devolver";
  - "{n} pagamento contestado no cartão" / "{n} pagamentos contestados no cartão";
  - "{n} devolução em andamento no Asaas" / "{n} devoluções em andamento no Asaas";
  - "{n} pedido aguardando pagamento" / "{n} pedidos aguardando pagamento";
  - "{n} pedido da loja com saldo a receber" / "{n} pedidos da loja com saldo a receber" (ADR 0048);
  - "Avisos do Asaas ainda em processamento. Tente de novo em alguns minutos." (no number).
  - Then "Pedidos:" with each order number named ("P-0231"), each a link to the order, and the hint "Cancele as cobranças abertas no pedido, ou espere o cliente pagar. Pedidos aguardando pagamento são cancelados sozinhos em até 24 horas. Pedidos da loja com saldo a receber: cobre o saldo pelo Asaas ou cancele o pedido." Button "Entendi".
- **Asaas down never stops it:** unlinking does not call Asaas.
- **Already gone** (another session unlinked first, `404`): the screen reloads the account and shows "Conta do Asaas desvinculada."
- **Opening a new account** after it is the usual "Receber pelo Asaas", terms included. When Asaas refuses the CPF or CNPJ because it already has an account (`422 document_has_account`), the form shows above the button: "Este CPF ou CNPJ já tem uma conta no Asaas. O Asaas não abre outra conta para o mesmo documento. Fale com o suporte do Encomendo para receber por ela de novo." with the link "Falar com o suporte".
- **Order screen afterwards:** "Cobrar pelo Asaas" and "Devolver pelo Asaas" are hidden (the store has no approved account); each Cobrança keeps its history.
- **Atividade:** "{nome} desvinculou a conta do Asaas" ("Conta do Asaas desvinculada"), with the account's last state ("Conta de recebimento: Aprovada"). "Juros do parcelamento" shows for the Dono only, as on every change of the account. The opening and every other change of the account read "a conta do Asaas" too ("{nome} criou a conta do Asaas", "{nome} alterou a conta do Asaas").

### Changes to Configurações › Prazos e sinal

- Switch "Pedir sinal" above "Sinal (%)", on by default. Hint "Desligado: nenhum pedido novo pede sinal. Na página da loja, o cliente paga o pedido todo ao fazer o pedido; o pedido feito pela equipe é confirmado assim que é feito." (reworded by ADR 0048) Off, "Sinal (%)" is hidden.
- Turning it off: "Desligar o sinal? Na página da loja, o cliente passa a pagar o pedido todo ao fazer o pedido. Pedidos feitos pela equipe são confirmados ao serem feitos, e as compras e a produção começam na hora. Pedidos já feitos continuam pedindo o sinal." with "Desligar" and "Voltar".

### Changes to Catálogo

- Item form, while "Pedir sinal" is on: box "Pede sinal", checked by default, hint "Se nenhum item do pedido pede sinal, o cliente da página da loja paga o pedido todo ao fazer o pedido, e o pedido feito pela equipe é confirmado ao ser feito. Se um pede, o pedido inteiro pede." (reworded by ADR 0048)
- Kit form: no box; the line "Pede sinal: sim (um item do kit pede)" or "Pede sinal: não".

### Changes to Novo pedido and Pedido (the order screen)

- **Resumo:** with no sinal due, "Sem sinal" in place of "Sinal ({n}%): {valor}", and "Entrega prevista: {data}" counted from today.
- **Pagamentos** gains "Cobranças" (Dono, Admin, Funcionário; the Visualizador reads it):
  - "Cobrar pelo Asaas" (with an approved account and something due): "O que cobrar" ("Sinal: {valor}", what is still owed of the deposit; "Saldo: {valor}") and "Criar cobrança". Hint "O link vale por 3 dias." Below the minimum: the button is disabled with "Pagamentos online a partir de R$ {mínimo}.". After it: "Cobrança criada." with "Enviar pelo WhatsApp" (`wa.me` to the customer: "Olá, {nome}! Aqui é da {loja}. Você pode pagar o {sinal | saldo} do pedido {número}, R$ {valor}, por Pix ou cartão neste link: {link de acompanhamento}"), which sends the tracking link the same way as "Enviar link".
  - List: "Criada em", "O quê" ("Sinal", "Saldo"), "Valor", "Situação" ("Aberta", "Paga", "Expirada", "Cancelada", "Devolvida", "Contestada", "A devolver"), and for the Dono "Taxa do Encomendo".
  - Each Cobrança lists what was done to it, as lines of the list (not of Histórico): "{quem} criou uma cobrança de {valor}", "{quem} cancelou a cobrança de {valor}", "O sistema cancelou a cobrança de {valor} (o pedido mudou)" and "{quem} pediu a devolução de {valor}". "Enviar pelo WhatsApp" makes a new link each time (the old one stops working) and the Cobrança stays payable on it.
  - "Cancelar cobrança" on an open one: "Cancelar a cobrança de {valor}? O link para de funcionar." with "Cancelar cobrança" and "Voltar".
  - A payment made through Asaas shows "Asaas" under "Forma" ("Pix (Asaas)", "Cartão de crédito (Asaas) 3x") and, when the client paid it, "Acréscimo do cartão: {valor}". It has no "Anular". The Dono has "Devolver pelo Asaas": the dialog "Devolver pelo Asaas" with "Valor" (filled with the "Valor a devolver" when the order has one, else the whole payment; hint "Até R$ {máximo}."), the line "Devolução total: o pagamento é anulado quando o Asaas confirmar." or "Devolução parcial: o pagamento passa a contar R$ {restante}.", and "Devolver" and "Voltar". Errors: "Informe um valor maior que zero.", "O valor passa do que pode ser devolvido (R$ {máximo})." After it: "Devolução pedida ao Asaas." A payment partly refunded shows "Devolvido R$ {valor}". A card in installments is refunded whole: "Valor" is fixed, with the hint "Cartão parcelado: só devolução total."
  - **"Enviar pelo WhatsApp" of a Cobrança** is the admin's own route for it (one per Cobrança, also on the row of an open one, not only after "Cobrança criada."). It makes a new link each time, as above; when the Cobrança is no longer open (paid, cancelled or past its 3 days) the dialog says "Esta cobrança já não está aberta. Recarregue para ver a situação." (added during the build).
  - Changing the order's values with an open charge: "Este pedido tem cobrança aberta. Ao salvar, ela é cancelada e o link para de funcionar."
  - "A devolver": "Pagamento online de {valor} acima do que falta. Devolva pelo Asaas." with "Devolver pelo Asaas" (Dono).
  - "Contestada": "O cliente contestou o pagamento de {valor} no cartão. O Asaas avisa o resultado."
- **Cancelar pedido** with online payments: the dialog's line "Os pagamentos registrados continuam no pedido. A devolução é feita fora do Encomendo." becomes "Os pagamentos online não são devolvidos sozinhos. Depois de cancelar, use Devolver pelo Asaas em cada um."
- A charge link that expired shows "Expirada" and "Criar outra cobrança".
- **Histórico** gains "O sistema registrou o sinal de R$ 300,00 (Pix, Asaas)", "O sistema registrou o saldo de R$ 700,00 (Cartão de crédito, Asaas, 3x)", "Pedido sem sinal: liberado pelo sistema", "Ana criou uma cobrança de {valor}", "Ana cancelou a cobrança de {valor}", "O sistema cancelou a cobrança de {valor} (o pedido mudou)", "Ana pediu a devolução de {valor}", "O sistema registrou a devolução de {valor} (Asaas)", "O sistema anulou o pagamento de {valor}: Devolvido pelo Asaas".
- **Hoje, "Precisa de você":** "{P-0231} {cliente} Pagamento online acima do que falta: devolva pelo Asaas." and "{P-0231} {cliente} Pagamento contestado no cartão." "Aguardando sinal" never counts an order with no sinal due.
- **Financeiro:** "Recebido no período" counts each payment for what it counts towards its order (its amount less what was refunded; a voided payment is left out), splits "Pix (Asaas)" and "Cartão (Asaas)" from the hand-recorded forms, and adds "Acréscimo do cartão" apart: what clients paid on top for the card installments, in no total and not revenue towards any order.

### Changes to the store page

- **O seu pedido and Finalizar:** since ADR 0048 every store page order is paid when it is made; the summary is the one of "Pagar ao fazer o pedido" ("Pagar agora R$ {valor}"). The milestone 10 lines "Sem sinal: o pedido é confirmado ao ser feito." and "Se o pedido for feito hoje." are no longer used on the store page.
- **Product price display (ADR 0037):** with an approved account, "Parcelamento no cartão" stops being disabled. A card shows "ou {n}x de R$ {parcela} sem juros" (the store pays the installments and, while anticipation is on, the anticipation too) or "ou até {n}x no cartão" (the client pays either; ADR 0048). The values come from the backend: {n} is the most installments the price allows with at least R$ 5,00 each (up to 12), and a product that doesn't split in two shows no line. When the client pays the interest the line has no value, because it depends on the store's card rates. A product "sob consulta" never shows one.
- **Pedido feito, Acompanhar pedido and Minhas encomendas**, while something is due and the account is approved:
  - With an open Cobrança from the store: "A loja pediu o pagamento do {sinal | saldo}: R$ {valor}", "Vale até {data}.", and the Pix and card choices below for that amount.
  - An order awaiting its checkout payment: the block of "Pagar ao fazer o pedido". An order placed before ADR 0048 with its sinal due: "Pague o sinal para confirmar", "R$ {sinal}"; with none: "Pedido confirmado!" and "Pagar o pedido agora", "R$ {total}". "Pagar depois, direto com a loja" was removed by ADR 0048.
  - "Pagar com Pix" and "Pagar com cartão" first ask "Nome de quem paga" (filled with the order's contact name when there is one) and "CPF de quem paga" (hint "O CPF vai só para o Asaas, para gerar o pagamento. O Encomendo não guarda."); errors "Informe o nome de quem paga.", "Confira o CPF.". Then "Pagar com Pix" shows then the QR code, "Copiar código Pix" ("Código copiado."), "Este código vale até {hora}." and "Esperando o pagamento…". After it: "Sinal recebido!" or "Pagamento recebido!", and the page shows the order's new state. An expired code: "Este código venceu." with "Gerar outro código".
  - "Pagar com cartão": "Em quantas vezes?" with one line per option ("1x de R$ {valor}", "3x de R$ 100,00 sem juros" or "3x de R$ 100,52 (total R$ 301,56)"; "sem juros" only when the store pays the installments and the anticipation, ADR 0048), then "Continuar para o pagamento" ("Você vai para a página segura do Asaas para digitar o cartão."). Back from Asaas: "Pagamento em análise. Avisamos aqui assim que for aprovado." or the paid state.
  - Errors: "Confira o CPF.", "Não foi possível abrir o pagamento agora. Tente de novo em instantes.", "O valor do pedido mudou. Confira e tente de novo.", and too many tries (429) "Muitas tentativas. Tente de novo em {tempo}."
  - **Added during the build (steps 10.9 and 10.10), with no spec before:**
    - After "Continuar para o pagamento", below "Pagamento em análise. Avisamos aqui assim que for aprovado.": the link "Abrir a página de pagamento" (Asaas's page again, in a new tab, while the card is not approved) and the quiet button "Escolher outra forma de pagar" (back to "Pagar com Pix" and "Pagar com cartão").
    - "Voltar" on the payer step ("Nome de quem paga" and "CPF de quem paga"), back to the choice of Pix or card.
    - "Pronto até {data}." with no condition, when no sinal is due or the payment was received; "Pronto até {data}, se o sinal for pago hoje." stays for an order still waiting for its sinal.
- **No PIX key, ever (ADR 0048).** Without an approved account the store page takes no new orders; the orders already placed show their amounts, and the payment block only while the store takes online payments. An amount below Asaas's minimum (R$ 5,00) is never offered by hand: see "Asaas como única forma de pagamento".
- **Minhas encomendas** has no payment block of its own (it has no tracking link to pay by). With something due, it says "Pague pelo link do pedido que a loja enviou." with "Falar com a loja".
- **E-mail "Pedido feito"**: the one of "Pagar ao fazer o pedido" (every store page order since ADR 0048), with no PIX key.

### Pagar ao fazer o pedido (ADR 0046)

Drafted by Claude on 2026-12-05 from the user's answers (ADR 0046), **proposed**. The name "Pagar ao fazer o pedido", the minimum order, the automatic refund and the Pedidos filter are the user's; the other texts below are to confirm with the user.

- **Since ADR 0048 it is not an option:** every new store page order is paid when it is made. A store takes store page orders only while `ASAAS_ENABLED` is on and its Conta de recebimento is approved; otherwise its page stays up and takes no orders.
- It applies to store page orders only. Novo pedido is unchanged.
- "Aguardando pagamento" is never a status of the store's list. It is shown in place of the status while a store page order waits for its payment, as "Cancelado" is.
- Nothing here shows a client a supplier, a cost, the Taxa do Encomendo or "Pode atrasar".

**What the client pays:**
- with a sinal due on the order, the sinal (the frete stays out of it, as always); a sinal under R$ 5,00 is raised to R$ 5,00, and the rest stays as balance;
- with none, the whole order, frete included;
- in both cases, the whole order when what would be left to pay is under R$ 5,00 (ADR 0048, choice D, confirmed by the user).

#### Pedido mínimo (every store page order)

- Every store page cart needs at least **R$ 5,00** in items (the frete does not count). Novo pedido in the admin has no minimum.
- "O seu pedido", the cart bar and Finalizar, below it: "O pedido mínimo é R$ 5,00." with "Faltam R$ {valor}." "Continuar" and "Fazer pedido" are off until the cart reaches it.
- If the server refuses ("Fazer pedido" with a cart below it, for example after a price changed): "O pedido mínimo é R$ 5,00." above the button, and the summary shows the values as they are now.

#### Configurações › Prazos e sinal (Dono)

- **No switch.** ADR 0046's "Pagar ao fazer o pedido" switch, its paused state and its suggestion ("Sua loja não pede sinal. Quer que o cliente pague ao fazer o pedido?") were removed by ADR 0048. "Pedir sinal" alone decides what the client pays: the sinal, or the whole order.
- Under "Pedir sinal", always: "Na página da loja, o cliente paga ao fazer o pedido, pelo Asaas. Sem o pagamento em 24 horas, o pedido é cancelado sozinho. Até ser pago, o pedido não aparece em Hoje, Compras nem Produção."
- Turning "Pedir sinal" off uses the dialog of "Changes to Configurações › Prazos e sinal".

#### Store page: O seu pedido and Finalizar

- **Summary:**
  - "Total R$ {total}";
  - "Pagar agora R$ {valor}", with "Sinal ({p}%)" (or "Sinal mínimo" when it was raised to R$ 5,00) or "Pedido todo, com o frete";
  - the hint "Pagamento ao fazer o pedido, por Pix ou cartão.";
  - with the sinal, the existing "O frete não entra no sinal." stays;
  - with "Frete a combinar com a loja" and no sinal: "O frete é combinado com a loja e pago depois."
- **Date hints:** the cart bar's becomes "Se o pedido for pago hoje."; the summary's "Pronto até" hint becomes "Se o pedido for pago hoje. A data é confirmada com o pagamento."
- **Finalizar:**
  - Above the button: "Para confirmar, pague {o sinal | o pedido} de R$ {valor} agora, por Pix ou cartão. Você tem 24 horas; sem o pagamento, o pedido é cancelado."
  - The button reads **"Fazer pedido e pagar"**. While it sends: "Enviando seu pedido…".
  - If the server decided otherwise since the quote (the store changed "Pedir sinal" or the items): the usual "Algo mudou no seu pedido. Confira o resumo e envie de novo." with the new summary.
  - If the store stopped taking orders since the page was opened (`409 store_not_taking_orders`): "Esta loja ainda não recebe pedidos pelo site." above the button, which turns off; nothing is saved (ADR 0048).

#### Store page: after "Fazer pedido e pagar"

- **The page goes straight to the payment:**
  - title **"Pedido P-0231: falta pagar"**;
  - "Guarde o link do seu pedido para acompanhar." with the link and "Copiar link";
  - "Pague até {dia da semana}, {hora} para confirmar o pedido." and "{Sinal | Total do pedido}: R$ {valor}";
  - the payment step of milestone 10, already open: "Pagar com Pix" / "Pagar com cartão", the payer, then the Pix code or the card page.
  - No PIX key, and no "Pagar depois, direto com a loja".
- The Pix code's line "Este código vale até {hora}." never goes past the order's deadline.
- **Paid:** "Pagamento recebido!" (or "Sinal recebido!"), "Pedido confirmado.", "Pronto até {data}." and the order's steps.
- **Card in analysis at the deadline:** "Pagamento em análise. O pedido espera a resposta do cartão."
- **A replay of the same order** (the connection dropped): "Seu pedido P-0231 já foi feito. Peça o link do pedido à loja pelo WhatsApp." with "Falar com a loja" and the deadline line. The payment is made on the link.

#### Acompanhar pedido and Minhas encomendas

- **Awaiting:**
  - "Aguardando pagamento", in place of the steps and of "Entrega prevista";
  - "Pague até {dia da semana}, {hora} para confirmar o pedido. Sem o pagamento, o pedido é cancelado.";
  - "{Sinal | Total do pedido}: R$ {valor}", and the payment block;
  - the items show no word.
- **Expired:** the one step "Cancelado", and "O pagamento não foi feito em 24 horas, e o pedido foi cancelado. Para comprar, faça um novo pedido." with "Voltar à loja" and "Falar com a loja".
- **Paid after the cancel** (the system gives it back on its own):
  - while it goes back: "Recebemos o seu pagamento depois do cancelamento. Ele está sendo devolvido.";
  - after it: "Pagamento devolvido. O valor volta pela mesma forma de pagamento.";
  - when Asaas refused the refund: "Recebemos o seu pagamento depois do cancelamento. A loja vai devolver o valor." with "Falar com a loja".
- **Minhas encomendas card:** "Aguardando pagamento" in place of the step and the date. When its store takes online payment, the existing line "Pague pelo link do pedido que a loja enviou.".

#### E-mail "Pedido feito"

- For every store page order (ADR 0048), the e-mail reads:
  - "Recebemos seu pedido P-0231 na {loja}.";
  - the items, and "Total R$ {total}";
  - "Pague {o sinal de R$ {sinal} | o pedido} em até 24 horas pelo link do pedido: {link}. Sem o pagamento, o pedido é cancelado.";
  - "Pronto até {data}, se for pago hoje."
- No PIX key. Nothing is sent when the order is paid or cancelled.

#### Admin: Pedidos, Pedido and Hoje

- **Pedidos:**
  - The default list leaves out orders awaiting their payment.
  - A quiet chip **"Aguardando pagamento"** lists them, with the hint "Pedidos da loja que o cliente ainda não pagou. Não entram em Hoje, Compras nem Produção, e são cancelados sozinhos em 24 horas."
  - Their row shows "Aguardando pagamento" (clock icon, neutral colour) in place of the status badge.
- **Pedido, while awaiting:**
  - the banner "Aguardando pagamento do cliente. O pedido entra na fila quando for pago, e é cancelado sozinho em {dia}, {hora}.";
  - "Cancelar pedido" (Dono, Admin);
  - "Enviar link": a new link, on which the client still pays;
  - for the Dono, **"Liberar sem o pagamento"**: "Liberar sem o pagamento? O pedido entra na fila agora, e o cliente paga depois pelo link do pedido, por Pix ou cartão." with "Liberar" and "Voltar" (reworded by ADR 0048);
  - no moves, "Alterar pedido", "Registrar pagamento" or "Cobrar pelo Asaas";
  - a refused call (another tab, an old screen): "Este pedido aguarda o pagamento do cliente. Libere sem o pagamento ou cancele."
- **Pedido, afterwards**, by how it ended:
  - paid: "Pago ao fazer o pedido", under the payments;
  - released: "Liberado sem o pagamento por {nome}";
  - expired: "Cancelado pelo sistema: não foi pago em 24 horas.";
  - expired with a payment that came after: "Pagamento feito depois do cancelamento: devolvendo pelo Asaas", then "Pagamento devolvido pelo sistema", or the existing "A devolver" with "Devolver pelo Asaas" (Dono) when Asaas refused the automatic refund.
- **Histórico** gains:
  - "Pedido feito pela página da loja, com pagamento ao fazer o pedido";
  - "O sistema cancelou o pedido: não foi pago em 24 horas.";
  - "{Nome} liberou o pedido sem o pagamento";
  - "O sistema devolveu o pagamento de R$ {valor} ({Pix | Cartão de crédito}, Asaas), feito depois do cancelamento".
- **Hoje:**
  - an unpaid order is in no count and has no "Precisa de você" line;
  - a payment that arrived after the cancel is refunded by the system and never shows; only when Asaas refused that refund: "{P-0231} {cliente} Pago depois do cancelamento: a devolução automática falhou. Devolva pelo Asaas." (Dono).
- **E-mail to staff "Novo pedido da loja"** (Avisos por e-mail) goes out when the order is paid, never for one that expires.

- **Pedido feito, when the payment cannot be opened:** "Não foi possível abrir o pagamento agora. Tente de novo em instantes." with "Tentar de novo".
- **Admin order screen, when the automatic refund failed:** "A devolver: o pagamento veio depois do cancelamento e a devolução automática falhou. Devolva pelo Asaas."

### Asaas como única forma de pagamento (ADR 0048)

Drafted by Claude on 2026-12-05 from the user's answers (ADR 0048, accepted). Asaas is the only way a client pays through Encomendo; the PIX key of milestone 7 is gone everywhere. Money is written "R$ 1.234,56" and rates "2,00% ao mês". The anticipation's cost and the Taxa do Encomendo are shown to the Dono only. Nothing here shows a client a supplier, a cost, the Taxa do Encomendo or "Pode atrasar".

**Who pays how:**
- A store page order is paid only through Asaas: the sinal (or the whole order) when it is made, and the saldo through a Cobrança. This holds for store page orders already open when ADR 0048 shipped too.
- An order made by the team (Novo pedido) may be paid by hand ("Registrar pagamento": Pix direto, dinheiro, cartão na maquininha…) or through a Cobrança. A payment by hand pays no Taxa do Encomendo.

#### Store page: a store that does not take orders

A store takes orders through its page only while online payment is on for Encomendo and its Conta de recebimento is "Aprovada". Otherwise (no account, "Envie os documentos", "Em análise", "Recusada", or the account unlinked):
- The page stays published. The catalog, the kits, Monte o seu, the cart and "Calcular frete" work as usual.
- Under the header, a quiet notice: **"Esta loja ainda não recebe pedidos pelo site."** with "Falar com a loja" (`wa.me` to the store, "Olá! Vim pela página da loja.") when the store has a WhatsApp.
- Finalizar: the same sentence above **"Fazer pedido e pagar"**, which is off. The fields can still be filled.
- If the server refuses an order for this reason (the page was opened before): the same sentence, the button turns off, and nothing is saved.
- Acompanhar pedido and Minhas encomendas keep working for orders already made. The payment block shows only while the store takes online payments; otherwise the amounts show with "Falar com a loja".

#### Admin: Página da loja

- When the page is "No ar" and the store does not take orders, under the state badge: "A página está no ar, mas ainda não recebe pedidos: a conta do Asaas não está aprovada." with "Ir para Pagamento" (the Dono; the Admin sees the sentence only). The admin cannot tell "Asaas off on the server" from "account not approved" (the API sends one fact, `onlinePaymentApproved`), so with Asaas off on the server the same sentence shows; the Pagamento section already says "Antecipação automática: indisponível no momento." or is not drawn.
- "Publicar" is allowed either way. Its confirmation adds, in that case: "A página ainda não recebe pedidos: falta a conta do Asaas aprovada."

#### Pedido (the order screen): a store page order

- **Pagamentos** has no "Registrar pagamento". In its place: **"Pedido da página da loja: pago só pelo Asaas. Para o saldo, use Cobrar pelo Asaas."**
- Without an approved account: "Pedido da página da loja: pago só pelo Asaas. Não é possível cobrar enquanto a conta do Asaas da loja não estiver aprovada." with "Ir para Pagamento" (the Dono). With Asaas off on the server the same sentence shows (the order screen cannot tell the two apart).
- A refusal from an old screen or another tab (`409 online_payment_only`): **"Pedidos da página da loja são pagos só pelo Asaas. Use Cobrar pelo Asaas."**
- Payments recorded by hand before ADR 0048 stay in the list and count; "Anular" (Dono) stays on them.
- **A saldo below the online minimum** (to confirm with the user, ADR 0048 choice D): "Cobrar pelo Asaas" is off with "O saldo de R$ {valor} fica abaixo do mínimo para pagamento online (R$ 5,00)." and, for the Dono and the Admin, "Para fechar o pedido, dê esse valor como desconto em Alterar pedido."
- An order made by the team is unchanged: "Registrar pagamento" and "Cobrar pelo Asaas" both stay.

#### Pedido: the anticipation of a card payment (Dono)

- Under each card payment made through Asaas while "Antecipação automática do cartão" was on: **"Antecipação: cerca de R$ {valor}"**, with **" (estimado)"** when the rates came from the safety table. For example: "Antecipação: cerca de R$ 49,80 (estimado)". The line never says who paid the anticipation: the API sends the estimate only, and "Taxa de antecipação" in Configurações › Pagamento says who pays it.
- Pix payments and payments by hand have no such line. The Admin, Funcionário and Visualizador never see it.

#### Configurações › Pagamento: anticipation (Dono)

- **The cost note**, under "Antecipação automática do cartão", whether it is on or off:
  - "Receber antes tem custo. O Asaas cobra por mês antecipado: {a} ao mês no cartão à vista e {b} ao mês no parcelado." ({a} and {b} as "2,00%"). When the rates come from the safety table, the sentence ends "… no parcelado (estimado)."
  - "Exemplo: R$ 1.000,00 à vista: cerca de R$ {x}. R$ 1.000,00 em 3x: cerca de R$ {y}." With the safety table: "cerca de R$ 20,00" and "cerca de R$ 49,80".
  - Hint: "O Asaas conta os dias até cada parcela cair, então o valor real pode ser um pouco diferente."
  - **A suspect rate** (above 4,00% ao mês): "O Asaas informou {taxa} ao mês para a antecipação, acima do esperado. Até conferirmos, o Encomendo usa a tabela padrão (estimado). Confira a taxa no app do Asaas ou fale com o suporte do Encomendo."
- **"Taxa de antecipação"**: "A loja paga" or "O cliente paga (entra no Acréscimo do cartão)". While the switch is off it stays visible but disabled, with "Ligue a antecipação para escolher."; it is hidden when Asaas does not offer anticipation. Hint: "Vale só para o cartão. Quando o cliente paga, a antecipação entra no Acréscimo do cartão, numa linha só, também no cartão à vista. Diferenças de arredondamento ou de taxa ficam com a loja." Saved at once: "Taxa de antecipação: a loja paga." / "Taxa de antecipação: o cliente paga." The choice is kept while the switch is off, and has no effect then.

#### Store page: the card lines

- "{n}x de R$ {parcela} sem juros" only when the store pays the installments and the anticipation. Otherwise each line carries what the client pays: "1x de R$ {valor}" (with the anticipation when the client pays it) or "3x de R$ {parcela} (total R$ {total})".
- Pix never has a surcharge.

#### Sentences of the new problem codes

- `online_payment_only`: "Pedidos da página da loja são pagos só pelo Asaas. Use Cobrar pelo Asaas."
- `store_not_taking_orders`: "Esta loja ainda não recebe pedidos pelo site."

## Milestone 11 screens

Drafted by Claude on 2026-12-03 for milestone 11 (ADR 0038, accepted), for the user to review in the milestone's pull request. The money, date and error conventions of "Milestone 4 screens" apply here too, and the store page conventions of "Milestone 7 screens". Melhor Envio exists only while the server's `MELHOR_ENVIO_ENABLED` is on; the "Tabela de frete", "Peso e medidas" and the typed "Código de rastreio" work either way. A client never sees the label's cost, the store's Melhor Envio account or balance, a supplier's tracking code or the store's CPF or CNPJ (rule 7). "Código de rastreio" is the carrier's code; "link de acompanhamento" stays the order's own link.

**The sinal and the frete.** On every order, admin and store page, the sinal is a percent of the items less the discount; the frete is never in it. The total, "Falta pagar" and the Taxa do Encomendo still count the frete. A sinal already paid stays what it was.

### Configurações › Envio (Dono; the Admin sees the "Remuneração por postagem" only)

- New section "Envio" in Configurações, after "Pagamento". The Funcionário and Visualizador don't see it; the Admin sees only its "Remuneração por postagem" (below). While it loads: "Carregando o envio…". When it can't be read: the connection or server sentence with "Tentar de novo". "Outra pessoa alterou o envio. Recarregue para ver a versão atual." with "Recarregar".
- **Melhor Envio** (with the server switch on):
  - Not connected: "Calcule o frete dos Correios e de outras transportadoras e compre etiquetas pela conta da loja no Melhor Envio. Você paga só as etiquetas que comprar, com o saldo da conta." Button "Conectar Melhor Envio", hint "Você entra na sua conta do Melhor Envio e autoriza o Encomendo. Ainda não tem conta? Crie uma no site do Melhor Envio; é grátis." While it opens: "Abrindo o Melhor Envio…".
  - Connected: "Conectado à conta {e-mail}" (and "{nome}" under it when the account has one), "Conectado por {nome} em {data}.", "Saldo no Melhor Envio: R$ {valor}" (when it can't be read: "Saldo indisponível no momento."), the link "Abrir o Melhor Envio" (new tab; to add balance), the quiet "Reconectar" and "Desconectar".
  - Needs reconnecting (icon and words, never colour alone): "Reconecte o Melhor Envio para calcular fretes." and under it "A autorização da conta venceu ou foi retirada. Até reconectar, o cálculo usa só a Tabela de frete e não dá para comprar etiquetas." Button "Reconectar Melhor Envio".
  - "Desconectar": "Desconectar o Melhor Envio? O Encomendo deixa de calcular fretes e comprar etiquetas por esta conta. As etiquetas já compradas continuam valendo no Melhor Envio." with "Desconectar" and "Voltar". After it: "Melhor Envio desconectado."
  - Back from Melhor Envio, one message at the top of the section: "Melhor Envio conectado." · "Você não autorizou o Encomendo no Melhor Envio. Nada foi conectado." · "A conexão demorou demais ou foi aberta em outro navegador. Tente de novo." · "Só o Dono da loja conecta o Melhor Envio." · "Não foi possível conectar o Melhor Envio agora. Tente de novo em instantes."
  - With the server switch off: "O cálculo por transportadora ainda não está disponível. Use a Tabela de frete." and no button.
- **Endereço de envio** (hint "Sai na etiqueta como remetente. O CEP é o ponto de partida do frete."): "Nome de quem envia", "CPF ou CNPJ" (hint "Só o Dono vê. O cliente nunca vê."), "Telefone", "E-mail", then the address fields of Clientes ("CEP", "Rua", "Número", "Complemento", "Bairro", "Cidade", "UF"). Box **"Declarar o valor dos produtos"**, on by default, hint "Ligado: cada produto vai com o valor que o cliente pagou, e a transportadora cobre esse valor se o pacote se perder. O frete fica um pouco mais caro." Button "Salvar"; after it: "Endereço de envio salvo."
  - Errors: "Informe o nome de quem envia.", "Use um nome de até 100 caracteres.", "Confira o CPF ou CNPJ.", "Confira o telefone: use DDD e 8 ou 9 dígitos.", "Confira o e-mail.", "Confira o CEP: use 8 dígitos.", "Informe a rua.", "Informe o número (ou S/N).", "Informe o bairro.", "Informe a cidade.", "Escolha a UF.", and the length messages of Clientes.
- **Remuneração por postagem** (ADR 0040), its own form after the Endereço de envio, for the Dono and the Admin (`shipping:fee`). The Admin opens Configurações and sees only this form, under "Envio"; never the sender, the Tabela de frete or anything else. **"Porcentagem sobre o frete"** (%, up to two decimals, 0 to 100) and **"Valor fixo por envio"** (R$, up to R$ 100,00), both optional (blank is zero), with the help text "Somada a cada opção do Melhor Envio que o cliente vê. O cliente vê só o frete final. A Tabela de frete não muda." Button "Salvar remuneração"; after it: "Remuneração por postagem salva." The fee is a percent of the carrier's price, rounded to the cent, plus the fixed amount; the server adds it, the client sees only the final frete. "Outra pessoa alterou o envio. Recarregue para ver a versão atual." with "Recarregar" when the settings moved on.
  - Errors: "Use uma porcentagem de 0 a 100, com até duas casas decimais." and "Use um valor de R$ 0,00 a R$ 100,00."
- **Tabela de frete** (hint "Para a entrega da própria loja ou preços fixos por região. Aparece junto com as transportadoras, ou sozinha quando o Melhor Envio não está conectado."):
  - Empty: "Nenhuma regra ainda. Sem regras e sem o Melhor Envio, o cliente vê Frete a combinar com a loja." with "Adicionar regra".
  - Each rule: "Nome da regra" (hint "Como Entrega local ou Sudeste. O cliente vê este nome."), "Região" ("Todo o Brasil", "Estados (UF)", "Faixas de CEP"), the UFs as chips to mark, or the ranges ("De", "Até", "Adicionar faixa", "Remover faixa"), "Frete" (R$), "Prazo (dias úteis)", "Grátis acima de" (optional, hint "Deixe em branco para cobrar sempre."), and "Subir", "Descer", "Remover regra". "Adicionar regra" at the end.
  - Under the list: "Quando várias regras servem para um CEP, valem as mais específicas: faixa de CEP antes de estado, estado antes de Todo o Brasil. Regras do mesmo nível aparecem todas como opções."
  - Button "Salvar tabela"; after it: "Tabela de frete salva."
  - Errors: "Informe o nome da regra.", "Use um nome de até 40 caracteres.", "Escolha a região.", "Escolha ao menos uma UF.", "Escolha UFs da lista.", "Esta UF já está na regra.", "Informe ao menos uma faixa de CEP.", "Use até 20 faixas de CEP.", "Confira o CEP: use 8 dígitos.", "O CEP inicial vem antes do final.", "Use um frete de R$ 0,00 a R$ 10.000,00.", "Use de 0 a 60 dias úteis.", "Use um valor maior que zero.", "Use até 30 regras."
- On the phone each rule is a card; the section's buttons sit in the sticky footer of their form.

### Changes to Catálogo

- Item form, group **"Peso e medidas"** (optional): "Peso (g)", "Altura (cm)", "Largura (cm)", "Comprimento (cm)". Hint "Com a embalagem. Sem peso e medidas, o item não entra no cálculo por transportadora."
- Kit form, the same group with the hint "Deixe em branco para usar os itens do kit." and under it "Preencha só se o kit vai numa caixa só."
- Errors: "Preencha peso, altura, largura e comprimento, ou deixe todos em branco.", "Use um peso de 1 g a 100 kg.", "Use de 1 a 200 cm."

### Changes to Novo pedido and Alterar pedido

- **Entrega**, under "Endereço": the button **"Calcular frete"** (needs items and an address: "Escolha o endereço de entrega para calcular o frete."). While it asks: "Calculando o frete…".
  - The options, cheapest first, each with its name ("{Transportadora} {serviço}", such as "Correios SEDEX", or the rule's name), "R$ {valor}" or "Grátis", and the line **"Chega em até {n} dias úteis depois de enviado"** ("Chega em até 1 dia útil depois de enviado"; with 0, "Chega no dia em que é enviado"). Choosing one fills "Frete" and shows "Frete por {opção}". "Frete" stays editable; a value other than the option's shows "Frete ajustado: a cotação era R$ {valor}." The promise ("Entrega prevista") never moves with the carrier's days.
  - Next to the options, one line when Melhor Envio gave none: "Não foi possível calcular o frete por transportadora agora." (it failed) · for the Dono "Conecte o Melhor Envio em Configurações › Envio para ver as transportadoras." (not connected; nothing for the others) · "Reconecte o Melhor Envio para calcular fretes." (Dono) or "O Melhor Envio da loja precisa ser reconectado pelo Dono." (the others) · "Preencha o Endereço de envio em Configurações › Envio para calcular por transportadora." · "Sem peso e medidas: {itens}. Preencha em Catálogo para calcular por transportadora."
  - No option at all: "Nenhuma opção de frete para este CEP. Digite o frete."
- **"Os itens mudaram. Recalcular frete?"** shows when the order's items or address changed after the frete was quoted, with "Recalcular frete" and "Manter R$ {valor}". The frete stays until someone recalculates.
- Saving refused: "O frete mudou. Confira o novo valor e salve de novo." (the options come back with the new prices) · "Esta opção de frete não está mais disponível. Escolha outra."
- **Resumo:** "Frete: R$ {valor} ({opção})"; under "Sinal ({n}%): {valor}" the hint "O frete não entra no sinal."

### Changes to Pedido (the order screen)

- **Envio** (delivery orders), under Entrega:
  - The chosen frete: "Frete: {opção}, R$ {valor}" and "Chega em até {n} dias úteis depois de enviado". With the lines changed: "Os itens mudaram. Recalcular frete?" with "Alterar pedido".
  - Each shipment: the transportadora, **"Código de rastreio: {código}"** (mono) with **"Copiar código"** ("Código copiado."; when the browser refuses: "Não foi possível copiar. Selecione o código e copie.") and **"Abrir site da transportadora"** (new tab; not shown for "Outra"). A label bought here shows its state: "Etiqueta no carrinho", "Etiqueta paga", "Etiqueta pronta para imprimir", "Postado", "Saiu para entrega", "Entregue", "Não entregue", "Cancelada", and its events with date and time ("Postado em {data} às {hora}"). Before the carrier gives the code: "O código de rastreio aparece até 1 dia útil depois da postagem." For the Dono only: "Custo da etiqueta: R$ {valor}".
  - For the Dono only (ADR 0040): "Remuneração por postagem: R$ {valor}", the fee inside the order's Melhor Envio frete, when it has one; and "Ganho no frete: R$ {valor}", the frete less the cost of the labels not cancelled, once a label was bought (negative when the labels cost more).
  - Buttons: **"Comprar etiqueta"** (Dono and Admin), "Imprimir etiqueta", "Cancelar etiqueta" (Dono and Admin), "Informar código de rastreio", "Enviar código pelo WhatsApp", and "Remover código" on a typed one. With three or more they sit behind "Mais ações".
  - "Comprar etiqueta" unavailable, with the reason beside it: "A etiqueta pode ser comprada quando o pedido estiver pronto." · "Este pedido não tem frete por transportadora. Calcule o frete em Alterar pedido." · "Conecte o Melhor Envio em Configurações › Envio." · "Reconecte o Melhor Envio para calcular fretes."
- **Comprar etiqueta** (dialog): "{Transportadora} {serviço} para {cidade}/{UF}", "Para: {nome}, {endereço}". "CPF de quem recebe", only when the carrier needs it, hint "Esta transportadora pede o CPF de quem recebe. Ele vai só para o Melhor Envio; o Encomendo não guarda." **"Chave da nota fiscal"** (optional), hint "Sem nota, a etiqueta sai com declaração de conteúdo." The line "O valor sai do saldo da loja no Melhor Envio." Buttons "Comprar etiqueta" and "Voltar". While it buys: "Comprando a etiqueta…". After it: "Etiqueta comprada. Imprima e cole no pacote." with "Imprimir etiqueta" (several volumes: "{n} etiquetas compradas, uma por volume.").
  - Errors: **"Saldo insuficiente no Melhor Envio. Adicione saldo e tente de novo."** with "Abrir o Melhor Envio" · "Informe o CPF de quem recebe. Esta transportadora pede." · "Confira o CPF de quem recebe." · "A chave da nota fiscal tem 44 números." · "Preencha o Endereço de envio em Configurações › Envio." · "Este pedido não pode ter etiqueta agora." · "O Melhor Envio recusou: {motivo}." · "Não foi possível falar com o Melhor Envio agora. Tente de novo em instantes." · "Esta ação ainda está sendo feita. Tente de novo em instantes."
- **Cancelar etiqueta:** "Cancelar a etiqueta? O valor volta para o saldo da loja no Melhor Envio." with "Cancelar etiqueta" and "Voltar". After it: "Etiqueta cancelada." Once posted: "A etiqueta já foi postada e não pode ser cancelada."
- **Imprimir etiqueta** opens the label in a new tab; when it can't: "Não foi possível abrir a etiqueta agora. Tente de novo em instantes."
- **Informar código de rastreio** (dialog): "Transportadora" ("Correios", "Jadlog", "Loggi", "J&T Express", "Total Express", "Outra"), "Nome da transportadora" (with "Outra"), "Código de rastreio". "Salvar" and "Cancelar". After it: "Código de rastreio salvo." with "Enviar código pelo WhatsApp". "Remover código": "Remover o código {código}?" with "Remover" and "Voltar".
  - Errors: "Escolha a transportadora.", "Informe o nome da transportadora.", "Informe o código de rastreio.", "Use só letras, números e hífen, até 40 caracteres.", "Confira o código: os dos Correios são como AA123456789BR.", "O código de rastreio é só para pedidos com entrega."
- **"Como o pedido foi entregue?"** (moving to the handover status): with "Entrega", the optional "Transportadora" and "Código de rastreio", hint "Opcional. Com o código, o cliente acompanha a entrega pelo link do pedido." After it, with a code: "Pedido entregue." and "Enviar código pelo WhatsApp".
- **Histórico** gains "Ana informou o código de rastreio {código} ({Transportadora})", "O sistema moveu para {status}: postado pela transportadora ({Transportadora} {código})" and "Postado pela transportadora ({Transportadora} {código}), mas o pedido ainda está em {status}".

### Changes to Hoje

- **"Precisa de você":** ADR 0038's "Pedido P-0231 postado, mas ainda em {status}", laid out as every Hoje entry, the number and customer first: "{P-0231} {cliente} Postado, mas ainda em {status}.", action "Abrir pedido". It leaves the list once someone moves the order.
- For the Dono: "Reconecte o Melhor Envio para calcular fretes." with "Reconectar", which opens Configurações › Envio.

### Changes to Compras and Receber itens

- **"Marcar como em trânsito"** becomes a dialog: "Marcar o pedido de compra C-0012 como em trânsito?", the optional "Transportadora" and "Código de rastreio", hint "Opcional. Se o fornecedor mandou o código, guarde aqui para acompanhar. O prazo continua sendo o que o fornecedor informou." Buttons "Marcar como em trânsito" and "Voltar".
- **Pedido de compra:** "Código de rastreio: {código} ({Transportadora})" with "Copiar código" and "Abrir site da transportadora"; "Informar código" when there is none, "Alterar código" and "Remover código" when there is (the dialog "Código de rastreio do fornecedor", the fields above, "Salvar"). After it: "Código salvo." / "Código removido." Once every line is received: "O pedido de compra já foi recebido."
- **Enviadas** and **Receber itens:** under each pedido de compra, "{Transportadora}: {código}" with "Copiar código" and "Abrir site da transportadora".
- A supplier's code never fills "Previsto"; "Informar prazo" stays the only source.

### Changes to the store page

- **Item and kit detail:** a block **"Calcular frete"**: "CEP" (hint "Só números, como 69050000.") and "Calcular", and the link "Não sei meu CEP" (the Correios search, new tab). With a required option not chosen yet: "Escolha {opção} para calcular o frete."
- **The options** (detail, cart and checkout): one per line, "{Transportadora} {serviço}" or the store's rule name, "R$ {valor}" or "Grátis", and **"Chega em até {n} dias úteis depois de enviado"**; under the list, "O prazo da transportadora começa quando o pedido sai da loja." "Retirar na loja" stays its own choice, free.
  - While it asks: "Calculando o frete…". A CEP that is not 8 digits: "Confira o CEP: use 8 dígitos." When carriers failed or are busy, with the store's rules still shown: **"Não foi possível calcular o frete por transportadora agora."** With no option at all: **"Frete a combinar com a loja"** and "A loja combina o frete com você pelo WhatsApp." When the quote itself fails: "Não foi possível calcular o frete agora. Tente de novo." Too many tries (429): "Muitas consultas de frete. Tente de novo em {tempo}."
- **Seu pedido:** a "Frete" block with the CEP and the options; the chosen one shows "Frete ({opção}): R$ {valor}" and "Trocar". "Total R$ {total}" includes the frete; "Sinal para confirmar R$ {sinal} ({p}%)" keeps the hint "O frete não entra no sinal." An option that is gone: "Esta opção de frete não está mais disponível. Escolha outra."
- **Finalizar, Entrega:** "CEP" first (filled from Seu pedido), then **"Frete"** with the options; "Escolha uma opção de frete." when one is missing; with none, "Frete a combinar com a loja". Changing the CEP asks again: "O CEP mudou. Escolha o frete de novo." Changing the cart's items, on any page (adding an item or kit, removing one, changing a quantity), drops the chosen frete and its options, because they priced other items: Seu pedido and Finalizar ask the options again for the CEP and say "Seu pedido mudou. Escolha o frete de novo." The client also gives a CPF or CNPJ at Finalizar (ADR 0042; see "CPF or CNPJ of the client").
- **Pedido feito:** "Frete R$ {valor} ({opção}), chega em até {n} dias úteis depois de enviado" (or "Frete a combinar com a loja"), and the sinal block as before, without the frete.
- **Acompanhar pedido and Minhas encomendas:** a block **"Envio"**: the transportadora, "Código de rastreio: {código}", "Copiar código" ("Código copiado."), "Abrir site da transportadora", and the events "Postado", "Saiu para entrega", "Entregue", "Não entregue" with date and time. A label not yet posted: "A loja já preparou o envio. O código de rastreio aparece aqui quando o pacote for postado." Pagamento gains "Frete R$ {valor} ({opção})".
- Every page style (Padrão, Custom, Clássica, Esportiva) shows the same blocks through the shared composition.

### E-mails and WhatsApp

- **E-mail "Pedido feito":** after the items, "Frete R$ {valor} ({opção}, chega em até {n} dias úteis depois de enviado)" or, on a delivery with none, "Frete a combinar com a loja". "Sinal para confirmar" is without the frete.
- **"Enviar código pelo WhatsApp"** (`wa.me` to the customer): "Olá, {nome}! Aqui é da {loja}. Seu pedido {número} foi enviado pela {Transportadora}. Código de rastreio: {código}." and, when the carrier's site takes the code, " Acompanhe em: {site}". It never carries the order's link, a cost or a supplier.

## CPF or CNPJ of the client (ADR 0042)

These texts replace what the screens above said of a CPF: "The store page never asks for a CPF", the payer step's "CPF de quem paga" as the only way, and "CPF de quem recebe" on every label.

- **The field, everywhere:** "CPF ou CNPJ", a choice of **"CPF"** and **"CNPJ"**, then the field named after the choice ("CPF", masked "123.456.789-09"; "CNPJ", masked "11.222.333/0001-81", letters allowed in a new CNPJ). Errors: "Informe o CPF ou o CNPJ.", "Confira o CPF.", "Confira o CNPJ."
- **Finalizar (store page):** in "Seus dados", after "WhatsApp", required, hint "Para a nota, a etiqueta e o pagamento. A loja guarda com segurança." It is never shown back once the order is placed.
- **Pagamento (store page):** when the order has a document, "Usar o CPF/CNPJ informado no pedido", checked; it hides "CPF de quem paga". Unchecked, the field comes back with its hint "O CPF vai só para o Asaas, para gerar o pagamento. O Encomendo não guarda."
- **Clientes (customer form):** "CPF ou CNPJ" after "WhatsApp", required on every save. The view shows "CPF 123.456.789-09" or "CNPJ 11.222.333/0001-81" to the Dono and the Admin, and the masked form ("CPF ***.456.789-**") to the other roles. A customer saved before has none until the next save.
- **Novo pedido:** "Novo cliente" asks "Nome", "WhatsApp" and "CPF ou CNPJ". A customer found by the search shows their document (masked for the Funcionário and the Visualizador). A customer without one shows the field with the hint "Este cliente ainda não tem CPF ou CNPJ." and the order saves it on the customer. "Este cliente já tem documento. Altere em Clientes." if a document is sent for a customer who has one.
- **Pedido (order screen):** "CPF" or "CNPJ" under the customer in the "Cliente" panel, whole or masked as above. On a store page order whose document is not the one in the customer's record (a customer who already existed: the store page writes only a customer it creates): "O documento deste pedido não é o do cadastro do cliente." with the link "Conferir cadastro em Clientes" (Dono and Admin), in the "Cliente" panel beside the order (admin v2).
- **Comprar etiqueta:** the label takes the order's document; "CPF de quem recebe" appears only on an order made before this change, when the carrier needs it.
- **Atividade:** "CPF/CNPJ alterado", always masked.

## Enviado: delivered only when the tracking says so (ADR 0041)

These texts change what Milestone 11 said: a posted label no longer hands the order over.

- **Which orders:** only an order delivered with a carrier frete (a Melhor Envio option) passes through **Enviado**. A pickup, or a delivery with a frete from the store's Tabela (own delivery, motoboy), goes from Pronto to Entregue as before.
- **The status word comes from the store's list** ("Enviado" in every preset). Its badge has Pronto's colour and a truck icon, with the word.
- **Into Enviado:**
  - when the carrier posts the label (Histórico: "O sistema moveu para {status}: postado pela transportadora"; an entry from before this change, when a post handed the order over, still reads "postado");
  - when staff save "Informar código de rastreio" on an order in Pronto: the order moves at once, as the person who typed it;
  - or by choosing the status.
  - Without a code: "Informe o código de rastreio ou compre a etiqueta antes." In the Envio panel: "Informe o código de rastreio ou compre a etiqueta para marcar como {status}."
- **Into Entregue:**
  - when Melhor Envio confirms the delivery (Histórico: "O sistema moveu para {status}: entregue pela transportadora");
  - by hand, only for the Dono and the Admin (Histórico: "{Nome} marcou como entregue sem a confirmação do rastreio" when no delivered event exists). A Funcionário gets "O rastreio ainda não confirmou a entrega."
  - The balance must be paid, as always.
- **A move to Enviado on another order:** "Só pedidos com frete por transportadora passam por {status}."
- **Hoje, "Precisa de você":**
  - "{P-0231} {cliente} Postado, mas ainda em {status}." (unchanged);
  - "{P-0231} {cliente} Entregue pela transportadora, mas ainda em {status}." (usually the balance; Histórico: "Entregue pela transportadora, mas o pedido ainda está em {status}");
  - "{P-0231} {cliente} Não entregue pela transportadora.";
  - "{P-0231} {cliente} {status} há {n} dias: confira a entrega." (a typed code, more than the carrier's days + 5; {status} is the store's word, "Enviado" in every preset).
  - Action "Abrir pedido".
- **Pedidos:** "Ativos" includes Enviado. "Entregues" is the handed-over phase only.
- **Store page, Acompanhar pedido and Minhas encomendas:** Enviado is a step of the order's steps, with its client label ("Enviado"), and the Envio block of Milestone 11. The client answer carries no phase, so the store page draws no truck badge.
- **Estoque:** the units reserved for the order leave the stock when it enters Enviado (or Entregue, for an order that skips Enviado).

## Anúncios na Meta (ADR 0043)

### Configurações › Anúncios (phase 1)

- Visible to every role with `ads:read`; only the Dono connects, picks and disconnects. Hidden when Meta is off on the server.
- **Not connected:** "Conecte a conta da Meta da loja para criar anúncios no Facebook e no Instagram." and "Conectar a Meta", which opens Meta's login in the same tab.
- **Back from Meta:**
  - "Meta conectada. Agora escolha a página, a conta de anúncios e o conjunto de dados.";
  - "A conexão com a Meta foi cancelada.";
  - "O tempo para conectar acabou. Tente de novo.";
  - "Só o dono da loja pode conectar a Meta.";
  - "Não foi possível conectar a Meta. Tente de novo."
- **Choosing:**
  - "Página do Facebook", "Conta de anúncios" (an account not in reais shows "(não está em reais)" and cannot be chosen: "A conta de anúncios precisa estar em reais (BRL).") and "Conjunto de dados";
  - "Salvar".
- **Connected:** the Page, the ad account and the dataset, with "Trocar" and "Desconectar".
  - "Desconectar a Meta? Os anúncios que já estão no ar continuam na Meta até você pausá-los lá." with "Desconectar" and "Voltar".
- **In the Android app:** "Para conectar a Meta, abra o Encomendo no navegador." in place of "Conectar a Meta" (Facebook blocks its login inside apps); the rest of the section works there.
- **Meta asked for a new login:** "A Meta pediu para conectar de novo." with "Conectar a Meta".
- **Errors:** "Não foi possível falar com a Meta agora. Tente de novo em instantes." and "Conecte a Meta em Configurações › Anúncios."
- The other roles see the state and the names, with no buttons.

### Anúncios (phase 2)

Everything here is staff data: no ad, spend or result ever reaches the store page, tracking or Minhas encomendas (rule 7). Money is shown as "R$ 1.234,56"; the API carries cents.

- **Menu:** "Anúncios", after "Página da loja", for every role with `ads:read`. Hidden when Meta is off on the server. Title "Anúncios", under it: "Anúncios da loja no Facebook e no Instagram."
- **Status words** (badge with icon + word, as every status): "Rascunho", "Em análise", "Ativo", "Pausado", "Encerrado", "Recusado". **Kinds:** "Visitar a página", "Conversar no WhatsApp", "Formulário".

#### The list

- **Not connected** (or Page and ad account not picked yet): "Conecte a Meta em Configurações › Anúncios para criar anúncios." with "Abrir Configurações" (Dono). The ads made before stay listed under it. **Meta asked for a new login:** "A Meta pediu para conectar de novo." with "Conectar a Meta" (Dono).
- **Empty:** "Nenhum anúncio ainda." and, for the Dono and the Admin (`ads:manage`), **"Novo anúncio"**; the other roles see only the sentence.
- **Filter:** "Todos", "Ativos", "Em análise", "Pausados", "Encerrados", "Recusados", "Rascunhos".
- **Each row:** the name; what it shows ("{item}", "{kit}", "Monte o seu" or "Página da loja") and the kind; the status badge; "R$ {valor} por dia"; the dates ("{início} a {fim}", or "Desde {início}"); **"Gasto hoje R$ {valor}"** and **"Gasto total R$ {valor}"**; the key result of the kind: "{n} cliques", "{n} conversas" or "{n} contatos". An active ad before its start: "Começa em {data}". Under the list: "Atualizado às {hora}." (the worker's last read; "Os resultados aparecem depois da primeira leitura da Meta." before it).
- On a phone the row stacks: name and badge, then budget and dates, then the two spends and the result.
- "Carregar mais" at the end of a page.

#### Novo anúncio (Dono and Admin)

Three steps, "1 de 3" over each title, with "Continuar" and "Voltar"; the last step has "Criar anúncio". On a phone each step is one column, the buttons fixed at the bottom.

1. **O que anunciar**
   - "O que você quer anunciar?": **"Um item"**, **"Um kit"**, **"Monte o seu"**, **"A página da loja"**. Item and kit open a search of the catalog ("Buscar item" / "Buscar kit"); archived ones are not offered.
   - **"Foto":** the photos of the chosen item or kit, and "Foto de capa da loja". "Monte o seu" and "A página da loja" use the cover only: "Este anúncio usa a foto de capa da página da loja." Without a cover: "A loja ainda não tem foto de capa. Adicione em Página da loja."
   - **"Texto do anúncio"**, hint "Aparece acima da foto. A Meta mostra as primeiras linhas e esconde o resto em \"Ver mais\"." with a count "{n}/500".
   - **"Nome do anúncio"**, hint "Só para você achar o anúncio no Encomendo. Os clientes não veem." Filled with the item's or kit's name, "Monte o seu" or "Página da loja".
2. **Como as pessoas respondem**
   - **"Visitar a página"**: "Leva para a página do item na sua loja." With it, **"Título"** (optional), hint "Aparece abaixo da foto. Até 40 caracteres."
   - **"Conversar no WhatsApp"**: "Abre uma conversa com a loja no WhatsApp." With it, **"Mensagem de boas-vindas"**, filled with "Olá! Que bom falar com você. Como podemos ajudar?", hint "A primeira mensagem que a pessoa vê na conversa." Note: "O WhatsApp da loja precisa estar ligado à página do Facebook na Meta."
   - **"Formulário"**: "A pessoa deixa nome e WhatsApp sem sair do Facebook ou do Instagram. Os contatos chegam em Interessados." With it: "O formulário pede nome e WhatsApp." and the boxes **"Pedir e-mail"** and **"Perguntar se quer receber novidades pelo WhatsApp"** (hint "A pessoa vê \"Quero receber novidades da loja pelo WhatsApp\", desmarcado.").
   - A "Visitar a página" ad while the page is off the air: "Publique a página da loja antes de criar um anúncio de visita." with "Abrir Página da loja".
3. **Orçamento, região e duração**
   - **"Orçamento por dia"** (R$), hint "Mínimo da Meta: R$ {mínimo} por dia." (read when the step opens; while it loads, "Consultando a Meta…").
   - **"Região":** a city search, "Buscar cidade", each answer "{cidade}, {estado}"; it starts with the store's city (from Configurações › Envio › Endereço de envio) when there is one. **"Raio"**: "{n} km", 1 to 80, starting at 10 km. Hint "O anúncio aparece para quem está nesta área."
   - **"Duração":** "Começa em" (today by default) and "Termina em" with "Sem data para terminar". Hint "Até 90 dias."
   - **The total**, under the fields, from the server: **"Até R$ {total} em {n} dias"**, or "R$ {valor} por dia, até você pausar ou encerrar" without an end. Under it: "A Meta cobra na conta de anúncios da loja, com a forma de pagamento cadastrada lá. O Encomendo não cobra nada pelos anúncios. Em alguns dias a Meta pode gastar um pouco mais que o orçamento do dia e menos em outros."
   - **"Prévia do anúncio"** (admin v2) sits beside steps 1 and 2: the chosen photo, the text as typed and, from step 2, the title or welcome message and the kind. It says "É só uma prévia: a Meta pode mostrar o anúncio um pouco diferente." Before there is anything to show: "A foto aparece aqui depois que você escolher o que anunciar." and "O texto aparece aqui enquanto você escreve." On step 3 the same place holds **"Revise antes de criar"**: what the ad shows, its name, kind, budget, region, dates and the server's total, read back above "Criar anúncio".
   - **"Criar anúncio"**. While it works: "Enviando o anúncio para a Meta…". After it, the ad's page with "Anúncio enviado. A Meta vai analisar antes de mostrar."
- **Field errors:** "Escolha o que anunciar." · "Este item não está mais no catálogo." · "Este kit não está mais no catálogo." · "Este item não aparece na página da loja. Publique-o antes de anunciar." · "Escolha uma foto." · "Esta foto não é do item escolhido." · "A loja ainda não tem foto de capa. Adicione em Página da loja." · "Escreva o texto do anúncio." · "O texto do anúncio é longo demais." · "Dê um nome ao anúncio." · "O nome é longo demais." · "Use um título de até 40 caracteres." · "O título é só para anúncios de visita." · "Escreva a mensagem de boas-vindas." · "A mensagem de boas-vindas é longa demais." · "A mensagem de boas-vindas é só para anúncios de WhatsApp." · "O formulário é só para anúncios de formulário." · "Informe o orçamento por dia." · "O orçamento deve ser em reais." · **"O orçamento mínimo por dia é R$ {valor}."** · "Escolha uma cidade." · "O raio vai de 1 a 80 km." · "Informe quando o anúncio começa." · "O início não pode ser antes de hoje." · "O fim deve ser depois do início." · "Um anúncio dura no máximo 90 dias."
- **When Meta refuses or does not answer:** "A Meta recusou o anúncio. Confira a foto e o texto e tente de novo pelo rascunho." or "Não foi possível falar com a Meta agora. Tente de novo em instantes." The ad stays as **"Rascunho"**, and the screen opens it.

#### The ad's page

- **Header:** the name, the status badge, the kind, what it shows (with a link to the item or kit in Catálogo), and the photo and text as the store wrote them (a preview, not Meta's own render).
- **By status:**
  - "Rascunho": "Este anúncio ainda não foi para a Meta." with **"Enviar para a Meta"** and **"Excluir rascunho"** ("Excluir este rascunho?" with "Excluir" and "Voltar"; after it: "Rascunho excluído.").
  - "Em análise": **"Em análise pela Meta"**, "A Meta analisa cada anúncio antes de mostrar, em geral em até 24 horas."
  - "Ativo": "No ar." (before the start: "Começa em {data}.") with **"Pausar"**.
  - "Pausado": "Pausado. Não gasta enquanto estiver pausado." with **"Retomar"**.
  - "Recusado": **"Recusado pela Meta: {motivo}"**, then "Um anúncio recusado não pode ser alterado. Crie um novo anúncio com outra foto ou outro texto." with "Novo anúncio".
  - "Encerrado": "Encerrado em {data}." No buttons.
  - Meta not delivering an approved ad: "A Meta não está mostrando o anúncio: confira a forma de pagamento da conta de anúncios na Meta." or "A conta de anúncios está desativada na Meta."
- **"Encerrar"** (in review, active, paused): "Encerrar o anúncio? Ele para de vez e não pode ser retomado. Os resultados continuam aqui." with "Encerrar" and "Voltar".
- **Orçamento:** "R$ {valor} por dia", the region "{cidade}, {estado} · {n} km", the dates, and "Até R$ {total} em {n} dias" when it has an end. **"Mudar orçamento"** (not on Encerrado or Recusado) opens "Novo orçamento por dia" with the minimum hint and "Salvar"; after it: "Orçamento alterado." Beside the button: "A Meta permite mudar o orçamento 4 vezes por hora. Restam {n}." With none left the button is off, with "Tente de novo às {hora}."
- **Resultados:** the totals since the start: "Gasto", "Alcance" (pessoas), "Impressões", "Cliques", and "Conversas" (WhatsApp) or "Contatos" (Formulário). Then **by day**, "Últimos 30 dias" by default with "Período" (up to 90 days): a table with "Dia", "Gasto", "Alcance", "Impressões", "Cliques", "Conversas" / "Contatos", and the period's sums in its last row, with no "Alcance" sum (the same person may be reached on several days). On a phone the table becomes one card per day. "Nenhum resultado neste período." when Meta reported nothing. "Atualizado às {hora}."
- **The other roles** (Funcionário, Visualizador) see the page with no buttons.
- **Errors (every action):** "Este anúncio mudou. Recarregue e tente de novo." · "Este anúncio não pode ser pausado agora." · "Este anúncio não pode ser retomado agora." · "Este anúncio não pode ser encerrado agora." · "O orçamento deste anúncio não pode mais ser mudado." · "Este anúncio já foi enviado para a Meta." · "Só um rascunho pode ser excluído. Encerre o anúncio." · **"A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às {hora}."** · "Este anúncio ainda está sendo enviado. Tente de novo em instantes." · "Conecte a Meta em Configurações › Anúncios." · "Termine de conectar a Meta em Configurações › Anúncios." · "A Meta não aceita mais o acesso desta loja. Conecte a Meta de novo em Configurações › Anúncios." · "A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo." · "Não foi possível falar com a Meta agora. Tente de novo em instantes." · "Escolha um período de até 90 dias." · "O fim do período deve ser depois do início."
- **In the Android app:** all of Anúncios works in the shell; only "Conectar a Meta" needs the browser.

### Interessados (phase 3)

People who left their name and WhatsApp in a store's Meta form, or whom the team added by hand. An Interessado is not a customer: a customer needs a CPF or CNPJ (ADR 0042), and becomes one only through "Criar pedido". Everything here is staff data: no Interessado ever reaches the store page, tracking or Minhas encomendas (rule 7). Hidden when Meta is off on the server.

- **One per WhatsApp in the store.** A new form from the same number joins the same Interessado's history; a "Perdido" goes back to "Novo"; "Novo", "Em conversa" and "Virou pedido" keep their status, and the Interessado comes back to the top of the list.
- **Menu:** "Interessados", after "Clientes", for every role. Title "Interessados", under it: "Pessoas que pediram contato pelos formulários dos seus anúncios ou que a equipe cadastrou."
- **Status words** (badge with icon + word): "Novo" (waiting), "Em conversa" (planned), "Virou pedido" (delivered), "Perdido" (neutral).

#### The list

- **Filter:** "Todos", "Novos", "Em conversa", "Viraram pedido", "Perdidos". Search "Buscar por nome ou WhatsApp". Button **"Novo interessado"** (Dono, Admin, Funcionário).
- From an ad's page, "Ver interessados" (on a "Formulário" ad) opens the list with the chip "Anúncio: {nome} ×".
- **Each row:** the name; the WhatsApp ("(92) 99123-4567"); the status badge; where it came from: "Formulário do anúncio {anúncio}", "Formulário da Meta" (an ad made outside the Encomendo) or "Cadastrado pela equipe"; "Última atividade {data}"; and **"Chamar no WhatsApp"** (not for the Visualizador). Newest activity first.
- On a phone each row is a card: name and badge, then WhatsApp and origin, then the date and "Chamar no WhatsApp".
- While loading: "Carregando os interessados…". Empty: "Nenhum interessado ainda. Os contatos dos anúncios com formulário aparecem aqui." A search or filter with nothing: "Nenhum interessado encontrado." "Carregar mais".

#### Novo interessado (Dono, Admin, Funcionário)

- Drawer (full screen on a phone), title "Novo interessado": "Nome", "WhatsApp" (hint "Com DDD, como (92) 99123-4567."), "E-mail" (optional), "Observação" (optional, hint "Como a pessoa chegou, por exemplo: direct do Instagram."). Buttons "Salvar" and "Cancelar".
- After it: "Interessado cadastrado." and its page. It starts as "Novo", from "Cadastrado pela equipe".
- **Errors:** "Informe o nome." · "O nome é longo demais." · "Informe o WhatsApp." · "Confira o número: use DDD e 8 ou 9 dígitos." · "Confira o e-mail." · "Use uma observação de até 1000 caracteres." · "Já existe um interessado com este WhatsApp." with **"Abrir interessado"**.

#### The Interessado's page

- **Header:** the name, the status badge, the WhatsApp, the e-mail when there is one, and the origin. When a customer of the store has the same WhatsApp: "Já é cliente: {nome}", which opens Clientes.
- **Actions** (Dono, Admin, Funcionário):
  - **"Chamar no WhatsApp"**: opens WhatsApp with "Olá, {primeiro nome}! Aqui é da {loja}. Recebemos o seu contato pelo nosso anúncio. Como podemos ajudar?" (or "Olá, {primeiro nome}! Aqui é da {loja}. Como podemos ajudar?" for one the team added). Nothing is sent by the Encomendo. On a "Novo" one, after it the page offers "Já falou com a pessoa?" with **"Marcar como Em conversa"**; the status never changes by itself.
  - **"Criar pedido"** (not on "Virou pedido"): opens Novo pedido with "Novo cliente" filled with the name and the WhatsApp (or the customer chosen, when "Já é cliente"), and the notice "Pedido para o interessado {nome}. Ao salvar, ele passa para Virou pedido." The CPF or CNPJ is asked there as for any new customer. After saving, the Interessado shows **"Virou pedido P-0231"**, which opens the order.
  - **"Mudar status"** offers only the allowed moves: from "Novo", to "Em conversa", "Virou pedido" or "Perdido"; from "Em conversa", to "Virou pedido" or "Perdido"; from "Perdido", to "Em conversa". "Virou pedido" by hand (an order made without "Criar pedido") asks "Marcar como Virou pedido? Isso não pode ser desfeito." with "Marcar" and "Voltar". After a move: "Status alterado."
  - **"Corrigir dados"**: "Nome" and "E-mail", with "O WhatsApp não muda. Para outro número, cadastre um novo interessado." and "Salvar"; after it: "Dados corrigidos."
  - **"Adicionar observação"**: a text box and "Adicionar"; after it: "Observação adicionada." Notes are never changed or removed.
  - **"Apagar dados"** (Dono and Admin), for when the person asks: "Apagar os dados de {nome}? O nome, o WhatsApp, o e-mail, as respostas e as observações são apagados para sempre. Os pedidos e os clientes não mudam." with "Apagar dados" and "Voltar". After it: "Dados apagados."
- **Retention**, under the header, when it has no order: "Sem pedido, os dados são apagados em {data}." (12 months after the last activity; a form, a status change, a note or a correction moves it).
- **Histórico**, newest first:
  - "Preencheu o formulário do anúncio {anúncio}" (or "Preencheu um formulário da Meta"), with the answers as "{pergunta}: {resposta}" and, when the form asked, "Quer receber novidades pelo WhatsApp: Sim" or "Não";
  - "{Nome} cadastrou o interessado";
  - "{Nome} mudou para {status}";
  - "Voltou para Novo: preencheu o formulário de novo";
  - "Virou pedido P-0231";
  - "{Nome}: {observação}";
  - "{Nome} corrigiu os dados";
  - "Os dados foram apagados" (by the team: "{Nome} apagou os dados").
  - With more than 100: "Mostrando os 100 eventos mais recentes."
- **Erased:** title "Interessado apagado", "Os dados deste interessado foram apagados em {data}." The status, the origin and the dates stay; the history keeps its lines without names of the person, answers or notes. No actions.
- **The Visualizador** sees the page without actions and without "Chamar no WhatsApp".
- **Errors (every action):** "Este interessado mudou. Recarregue e tente de novo." · "Este interessado já virou pedido e não muda mais de status." · "Um interessado perdido volta primeiro para Em conversa." · "Os dados deste interessado foram apagados." · "Escreva a observação." · "Interessado não encontrado." (a wrong address).
- **Novo pedido from an Interessado**, errors: "Este interessado não foi encontrado." · "Os dados deste interessado foram apagados."

#### Hoje, Minha conta and the e-mail

- **Hoje, "Precisa de você"** (Dono, Admin, Funcionário): "{n} novos interessados esperando contato." ("1 novo interessado esperando contato."), action **"Ver"**, which opens Interessados on "Novos". It comes after the orders' entries and before "Estoque baixo".
- **Minha conta › Avisos por e-mail:** a second switch, **"Avisar quando chegar um novo interessado"**, with the same hint and messages as the first. On for the Dono by default; a member who had the store order switch on finds this one on too.
- **E-mail to staff: new Interessado**, sent when an Interessado arrives by a form, and when a form brings a "Perdido" back to "Novo" (never for one the team added, nor for a form that only joins the history):
  - Subject: "Novo interessado na {loja}"
  - Body: "Chegou um novo interessado pelo formulário do anúncio \"{anúncio}\"." (or "Chegou um novo interessado por um formulário da Meta."; for a "Perdido" that came back: "Um interessado que estava como Perdido preencheu o formulário de novo."), "Abrir o interessado: {link}", then "Você recebe este aviso porque ligou Avisos por e-mail em Minha conta. Para desligar: {link de Minha conta}".
  - Never the person's name, WhatsApp, e-mail or answers, like the store order e-mail.
- **The ad's page** ("Formulário"): "Ver interessados" beside "Contatos".

### Página de privacidade (phase 3)

Meta asks every form for a privacy link (ADR 0043). Every store has one, served by the Encomendo; a store may use its own instead.

- **The page:** `{slug}.encomendo.com.br/privacidade`. It shows the approved text of `docs/product/privacy-notice.md`, word for word, with the placeholders filled: the store's name, its CNPJ (only when the Dono's "Endereço de envio" document is a CNPJ; a CPF is never shown), its WhatsApp (with a link to WhatsApp), the e-mail of Página da loja › Rodapé, the text's date ("Atualizado em 4 de dezembro de 2026.") and "12 meses". A line marked "(se houver)" is left out when its data is missing. Changing the text needs a new legal review.
- It has the store's name or logo and colours at the top, and "Voltar para a loja" when the page is published. No cart, no sign-in, no measuring notice, no cookies. It works while the store page is off the air, because forms may link to it then. The browser tab: "Aviso de privacidade — {loja}".
- While loading: "Carregando…". When it cannot load: "Não foi possível carregar o aviso. Tente de novo." with "Tentar de novo". An unknown address shows the store page's own "Loja não encontrada".
- The store page does not link to it in phase 3; phase 4 adds "Privacidade" at the foot of the store page and the section on measuring ("Medição de pedidos (phase 4)" below).
- **Configurações › Anúncios, "Privacidade"** (every role reads; the Dono changes):
  - **"Link da sua política de privacidade"** (optional), hint "Os anúncios com formulário levam a este link. Sem ele, usam o aviso que o Encomendo publica para a loja." with **"Ver o aviso da loja"**, which opens `/privacidade`.
  - "Salvar"; after it: "Link salvo." Emptied and saved: "Agora os formulários usam o aviso do Encomendo."
  - Under it: "Vale para os próximos anúncios com formulário. Os que já estão na Meta continuam com o link de antes."
  - A store without WhatsApp and without its own link: "O aviso do Encomendo mostra o WhatsApp da loja. Informe o WhatsApp em Configurações para criar anúncios com formulário, ou use o seu próprio link."
  - **Errors:** "Use um link que comece com https://." · "O link é longo demais." · "As configurações de anúncios mudaram. Recarregue e tente de novo."
- **Novo anúncio, "Formulário":** the line "O formulário leva ao aviso de privacidade da loja." Without WhatsApp and without the store's own link, "Criar anúncio" answers on the form: "O aviso de privacidade mostra o WhatsApp da loja. Informe o WhatsApp em Configurações ou o link da sua política em Configurações › Anúncios."

### Medição de pedidos (phase 4)

The store page tells Meta about an order only when the client said "Aceitar" (ADR 0043, answers 7 and 8). The Encomendo sends it from the server, through Meta's Conversions API; no Meta script, Pixel or cookie runs on the store page. The client's CPF or CNPJ, name, address and items never go to Meta. Everything the team sees here is staff data: no ad, consent or click id reaches tracking or Minhas encomendas (rule 7).

#### The measuring notice (store page)

**Texts pending the lawyer's review** (pendente de revisão do advogado), like the "Medição dos anúncios" section of `docs/product/privacy-notice.md`. They ship in the build, but Meta stays off in production until the user brings both back approved; a changed word then needs a new review.

- **When:** only on a store that measures its ads (`measuresAds`: connected to Meta). It opens on the first visit, on the store's pages (the home, a kit, Monte o seu, Seu pedido and Finalizar), and never on `/privacidade`, the tracking page, Pedido feito, Entrar or Minhas encomendas.
- **How it looks:** a bar fixed at the bottom of the screen, above the cart bar, that does not block the page; the client may keep browsing and ordering without answering. On a phone it is full width, the two buttons side by side under the text. Focus is not trapped; it is the first stop after the header for the keyboard.
- **Title:** "Medição dos anúncios"
- **Text:** "Usamos dados da sua visita e do seu pedido para medir os anúncios desta loja no Facebook e no Instagram. Só enviamos à Meta se você aceitar: o valor do pedido, o seu e-mail e telefone em código e de qual anúncio você veio. Nunca o seu CPF ou CNPJ, o seu endereço ou os itens do pedido."
- **Link:** "Saiba mais" opens `/privacidade#medicao`.
- **Buttons:** **"Recusar"** and **"Aceitar"**, the same size and the same weight (secondary style both), "Recusar" first: refusing is as easy as accepting.
- **"Fechar"** (an × with that accessible name) hides the bar for this page view only and answers nothing: no answer counts as a refusal, so nothing is kept, and the bar comes back on the next visit. On a phone the bar never covers a focused field (Finalizar with the keyboard open).
- **No answer** counts as "Recusar" for an order placed meanwhile: nothing is kept or sent.
- **Remembered** in the browser for this store (its own address) for **6 months**, either answer; then the notice asks again. A new version of the text asks again too.
- **After "Aceitar":** the page keeps, in the browser, the last arrival from an ad (Meta's click id and the `utm_*` of the address it arrived on) for 7 days, and sends it with "Fazer pedido". Before an answer the arrival stays in memory only; "Recusar" drops it. The page then takes `fbclid` and `utm_*` off the address bar, so a link the client shares does not carry the click.
- **Changing it:** **"Preferências de privacidade"**, at the foot of the page, opens the same bar with the choice made: "Você aceitou a medição dos anúncios." or "Você recusou a medição dos anúncios.", and the same two buttons. After a change: "Preferência salva." "Recusar" erases the kept arrival at once. A change applies to the next orders; for an order already placed the client asks the store (Pedido › "Parar a medição").
- Nothing on Finalizar changes: the order flow, prices and dates are the same with either answer.

#### The foot of the store page

- **"Privacidade"**, on every published store page while the Encomendo serves the notice (`privacyNotice`), opens `/privacidade`. **"Preferências de privacidade"** beside it, only when the store measures its ads (`measuresAds`).
- Under every style: with the store's footer shown (Rodapé), in its last row; with the footer hidden, a thin line of its own at the very end of the page, in the page's secondary text colour, 48 px tall on a phone.
- **`/privacidade`** shows the section "Medição dos anúncios" (anchor `medicao`) only for a store that measures, and only once the lawyer approved it; until then the page stays the approved phase 3 text.

#### The ad's arrival and Monte o seu

- An item's ad leads to `/monte?item={id}`. A store with the "{Serve em}" filter (for Motos, "Qual a sua moto?") first asks the question on its page: the page keeps the item through that step, and once the client answers, Monte o seu opens with the item chosen when it serves the answer ("Ver tudo" included). When it does not serve, Monte o seu opens without it, as today.
- The arrival (click id and `utm_*`) is read on the first page the visitor opens, before any redirect, so the question step never loses it.

#### Pedido (the order screen)

- Under "Feito pela página da loja em {data}":
  - **"Veio do anúncio {nome}"**, a link to the ad's page in Anúncios (plain text when Anúncios is off on the server). For an order made with "Criar pedido" from an Interessado of a "Formulário" ad: **"Veio do formulário do anúncio {nome}"**.
  - **"Medição dos anúncios: o cliente aceitou em {data}."** on a store page order whose client said "Aceitar", with **"Parar a medição"** (Dono, Admin, Funcionário): "Parar a medição deste pedido? Nada mais deste pedido vai para a Meta, e ele deixa de contar nos resultados do anúncio. O que já foi enviado fica com a Meta." with "Parar a medição" and "Voltar". After it: "Medição parada." Then the line reads "Medição dos anúncios parada em {data}." and "Veio do anúncio" goes.
- **Histórico** gains "{Nome} parou a medição dos anúncios".
- Nothing of this shows on the tracking page, in Minhas encomendas or in e-mails to the client.

#### Anúncios: "Pedidos" and "Valor dos pedidos"

- **The list**, each row, after the key result: **"{n} pedidos · R$ {valor}"** ("1 pedido · R$ {valor}"; none: "Nenhum pedido ainda").
- **The ad's page, Resultados:** two more totals since the start, **"Pedidos"** and **"Valor dos pedidos"**, with the hint "Pedidos feitos na página da loja por quem chegou por este anúncio e aceitou a medição. Pedidos cancelados não contam." On a "Formulário" ad: "Pedidos criados dos interessados deste anúncio. Pedidos cancelados não contam." Above the table by day: **"No período: {n} pedidos · R$ {valor}"**; the table by day has no order column (Meta's days and the store's days may differ).
- These come from the Encomendo's own orders, not from Meta, and change at once when an order is placed, cancelled or stopped. "Valor dos pedidos" is the orders' total, frete included.

#### Configurações › Anúncios

- **Connected**, under the dataset: "Medição de pedidos: a página da loja pede permissão aos clientes. Os pedidos de quem aceitar são enviados à Meta pelo conjunto de dados {nome}. Nunca o CPF ou CNPJ, o endereço ou os itens." With the connection asking for a new login: "Os pedidos esperam até 7 dias pela nova conexão; depois disso, não são enviados."

### Campanhas de WhatsApp (phase 5)

Messages of news and offers, sent from the store's own WhatsApp number to the people who asked for them (ADR 0043, which amends rule 8 for these campaigns only). Order notices, the supplier message and the tracking code stay `wa.me` links, sent by a person. Meta charges each delivered message to the store's WhatsApp account; the Encomendo charges nothing. Everything here is staff data: the store page shows only the Finalizar box (rule 7), and no screen lists the people a campaign went to. Hidden when WhatsApp campaigns are off on the server.

- **Who receives:** only a WhatsApp number with an open **aceite de novidades** for this store, whether it is a customer's, an Interessado's or both; one message per number.
- **Rest between campaigns:** a number that received a campaign of the store in the last 7 days is left out of the next one, and the screen says how many.
- **Hours:** messages go out between 9h and 20h in the store's time zone.
- **Status words** (badge with icon + word, as every status). Templates: "Em análise" (waiting), "Aprovado" (ready), "Recusado" (alert), "Pausado" (planned), "Desativado" (alert). Campaigns: "Rascunho" (neutral), "Enviando" (waiting), "Enviada" (delivered), "Cancelada" (neutral).
- Money as "R$ 0,32"; the API carries cents. Every cost says "estimado": the real cost is on Meta's bill.

#### Configurações › Anúncios, "WhatsApp para campanhas"

- A group of its own under the Meta connection, for every role with `ads:read`; only the Dono connects and disconnects. The WhatsApp is connected apart from the Meta connection of the ads: a store may have either one.
- **Not connected:** "Conecte o WhatsApp da loja para enviar campanhas de novidades a quem pediu para receber." and **"Conectar o WhatsApp"**. Under it: "A Meta cobra cada mensagem entregue na conta do WhatsApp da loja, cerca de R$ {valor} por mensagem. O Encomendo não cobra nada pelas campanhas."
- **Connecting** (a Meta window over the page):
  - while it is open: "Termine a conexão na janela da Meta.";
  - "WhatsApp conectado.";
  - "A conexão com o WhatsApp foi cancelada.";
  - "O navegador bloqueou a janela da Meta. Permita janelas deste site e tente de novo.";
  - "O tempo para conectar acabou. Tente de novo.";
  - "Este número de WhatsApp já está conectado a outra loja do Encomendo.";
  - "Só o dono da loja pode conectar o WhatsApp.";
  - "Não foi possível conectar o WhatsApp. Tente de novo."
- **Connected**, in labelled lines:
  - **"Número":** "(92) 99123-4567".
  - **"Nome exibido":** the name, with "Em análise pela Meta" while Meta reviews it, or "Recusado pela Meta. Corrija no WhatsApp Manager da Meta."
  - **"Qualidade":** "Alta", "Média", "Baixa" or "Sem avaliação ainda". With "Baixa": "Muitas pessoas bloquearam ou denunciaram as mensagens. Envie menos e só para quem pediu."
  - **"Limite de envio":** "{n} pessoas por dia" or "Sem limite", hint "A Meta aumenta o limite quando a loja verifica a empresa na Meta e as mensagens são bem recebidas."
  - **"Pagamento na Meta":** "Cadastrado", or "Falta cadastrar a forma de pagamento na conta do WhatsApp na Meta. Sem ela, as campanhas não são enviadas." (nothing when Meta does not say).
  - **"App WhatsApp Business":** "Este número continua no app WhatsApp Business. As respostas às campanhas chegam lá." or "Este número não está no app WhatsApp Business. O Encomendo não mostra respostas: ele só lê quem responde Parar."
  - "Atualizado às {hora}."
  - **"Desconectar"**: "Desconectar o WhatsApp? As campanhas em envio são canceladas. Os modelos, as campanhas e os aceites continuam guardados." with "Desconectar" and "Voltar". After it: "WhatsApp desconectado."
- **Meta asked for a new login:** "A Meta pediu para conectar o WhatsApp de novo." with "Conectar o WhatsApp".
- **In the Android app:** "Para conectar o WhatsApp, abra o Encomendo no navegador." in place of "Conectar o WhatsApp" (Facebook blocks its login inside apps); the rest works there.
- The other roles see the state and the lines, with no buttons.

#### The aceite de novidades

- **Finalizar (store page):** under "Seus dados", a box, **unchecked**, **"Quero receber novidades da loja pelo WhatsApp"**, with the hint "{loja} envia ofertas e novidades pelo WhatsApp. Para parar, é só responder Parar." Only on a store with its WhatsApp connected for campaigns. Checked, it opens the aceite for the WhatsApp typed in the order; unchecked, it changes nothing (it never stops one already given). Nothing else about it shows on the store page, Pedido feito, tracking, Minhas encomendas or the e-mails.
- **The Meta form:** the box "Perguntar se quer receber novidades pelo WhatsApp" of a "Formulário" ad (phase 2) now opens the aceite when the person answers yes, also for the forms that arrived before.
- **"Parar":** a person who answers "Parar" (or "pare", "sair", "stop", "cancelar", "descadastrar") to any message of the store's WhatsApp account stops at once; so does one who turns off the store's offers in WhatsApp itself. Every message carries the line "Para não receber mais, responda Parar."
- **Clientes › the customer, and the Interessado's page,** a section **"Novidades pelo WhatsApp"**:
  - **Receiving:** "Recebe novidades pelo WhatsApp desde {data}." with where it came from: "Marcou ao fazer o pedido P-0231 na página da loja.", "Marcado por {nome} a pedido da pessoa." or "Respondeu sim no formulário do anúncio."
  - **Not receiving:** "Não recebe novidades pelo WhatsApp." and, when it stopped: "Parou em {data}: respondeu Parar no WhatsApp.", "Parou em {data}: {nome} parou o envio a pedido da pessoa.", "Parou em {data}: desligou as ofertas da loja no próprio WhatsApp." or "Parou em {data}: os dados do interessado foram apagados."
  - **"Marcar que quer receber"** (Dono, Admin, Funcionário): "Marque só se {primeiro nome} pediu para receber novidades da loja pelo WhatsApp." with "Marcar" and "Voltar". After it: "Aceite registrado."
  - **"Parar de enviar"** (Dono, Admin, Funcionário): "Parar de enviar novidades para {primeiro nome}? Só volta a receber se pedir de novo." with "Parar de enviar" and "Voltar". After it: "Envio de novidades parado."
  - **"Ver histórico"**: every aceite, newest first: "Aceitou em {data} ({origem})" and "Parou em {data} ({como})".
  - The Visualizador reads it without the buttons. On an erased Interessado the section shows only "Os dados deste interessado foram apagados."
  - **Errors:** "Os dados deste interessado foram apagados." · "Não foi possível salvar. Tente de novo."
- **"Apagar dados"** of an Interessado, and the 12-month erasure, also stop the news to that number. The confirmation of "Apagar dados" gains: "Se recebia novidades pelo WhatsApp, deixa de receber."

#### Modelos de mensagem

- In Anúncios, tab **"Campanhas de WhatsApp"**, section **"Modelos de mensagem"**. Every role reads; the Dono and the Admin write.
- **Empty:** "Nenhum modelo ainda. A Meta precisa aprovar cada mensagem antes do primeiro envio." with **"Novo modelo"** (Dono, Admin).
- **Each row:** the name, the status badge, the message as "Maria" reads it, the button's text when there is one, and "Criado em {data}". By status:
  - "Em análise": "A Meta analisa cada modelo, em geral em até 24 horas."
  - "Recusado": **"Recusado pela Meta: {motivo}"**, then "Um modelo recusado não pode ser alterado. Crie outro com um texto diferente."
  - "Pausado": "Pausado pela Meta porque muitas pessoas bloquearam ou ignoraram a mensagem. A Meta pode liberar de novo em algumas horas."
  - "Desativado": "Desativado pela Meta por baixa qualidade. Crie outro modelo."
  - From a WhatsApp no longer connected: "De outra conta do WhatsApp: não pode ser usado."
- **"Novo modelo"** (drawer; full screen on a phone):
  - **"Nome do modelo"**, hint "Só para você achar o modelo. Os clientes não veem."
  - **"Mensagem"**, hint "Escreva {{1}} onde entra o primeiro nome da pessoa. Ex.: Oi, {{1}}! Chegaram os kits de verão." with the button **"Inserir primeiro nome"** and a count "{n}/1024".
  - The fixed last line, shown under the message: "Para não receber mais, responda Parar." with the note "A Meta exige um jeito de parar. O Encomendo põe esta linha em toda mensagem."
  - **"Botão (opcional)":** "Sem botão", "Página da loja", "Um kit", "Um item" or "Monte o seu" (kit and item open "Buscar kit" / "Buscar item", published ones only); with a button, **"Texto do botão"**, filled with "Ver na loja".
  - **"Como a pessoa vê"**: the message with "Maria" in place of {{1}}, the last line and the button.
  - Note: "Só novidades e ofertas. Avisos de pedido continuam pelo botão do WhatsApp de cada pedido."
  - **"Enviar para análise"**. While it works: "Enviando o modelo para a Meta…". After it: "Modelo enviado. A Meta vai analisar antes do primeiro envio."
  - **Field errors:** "Dê um nome ao modelo." · "O nome é longo demais." · "Escreva a mensagem." · "A mensagem é longa demais." · "Use {{1}}, o primeiro nome, uma vez só." · "Só {{1}}, o primeiro nome, pode ficar entre chaves duplas." · "A mensagem não pode começar nem terminar com {{1}}." · "Escreva o texto do botão." · "O texto do botão tem até 25 letras." · "Escolha o kit." · "Escolha o item." · "Este kit não aparece na página da loja." · "Este item não aparece na página da loja."
  - **Other errors:** "Publique a página da loja antes de criar um modelo com botão." · "Conecte o WhatsApp em Configurações › Anúncios." · "A Meta recusou o modelo. Confira o texto e tente de novo." · "Não foi possível falar com a Meta agora. Tente de novo em instantes."
- **"Excluir"** (Dono, Admin): "Excluir o modelo {nome}? Ele também é apagado na Meta. As campanhas já enviadas continuam no histórico." with "Excluir" and "Voltar". After it: "Modelo excluído." Refused: "Este modelo está em uma campanha em rascunho ou em envio. Troque o modelo da campanha ou cancele-a antes." with the campaigns' names.

#### Campanhas

- **Menu:** Anúncios gets two tabs, **"Anúncios"** and **"Campanhas de WhatsApp"**. Under the second title: "Mensagens de novidades para quem pediu para receber." On a phone the tabs scroll sideways.
- **WhatsApp not connected:** "Conecte o WhatsApp em Configurações › Anúncios para enviar campanhas." with "Abrir Configurações" (Dono). The campaigns made before stay listed.
- **Empty:** "Nenhuma campanha ainda." and **"Nova campanha"** (Dono, Admin).
- **Filter:** "Todas", "Rascunhos", "Enviando", "Enviadas", "Canceladas".
- **Each row:** the name, the badge, the template's name, who receives ("Todos que aceitaram", "Clientes com pedido nos últimos {n} dias" or "Interessados: {status}"), and, once started, "{n} pessoas · {n} entregues · {n} lidas" and the date. On a phone the row stacks. "Carregar mais".

##### Nova campanha (Dono and Admin)

- **"Nome da campanha"**, hint "Só para você. Os clientes não veem."
- **"Modelo":** the approved templates; the others shown off with their status. None approved: "Nenhum modelo aprovado ainda." with "Novo modelo". Under the choice, "Como a pessoa vê".
- **"Quem recebe":**
  - **"Todos que aceitaram receber novidades"**;
  - **"Clientes com pedido nos últimos {n} dias"**, with the number of days (1 to 365, 90 to start);
  - **"Interessados"**, with "Novos", "Em conversa", "Viraram pedido" or "Perdidos".
  - Note: "Só recebe quem marcou que quer novidades da loja pelo WhatsApp e não pediu para parar."
- **The count**, from the server, updated as the choice changes:
  - **"{n} pessoas vão receber."** ("1 pessoa vai receber."; none: "Ninguém com aceite neste público.")
  - "{n} ficaram de fora porque receberam uma campanha nos últimos 7 dias."
  - "{n} ficaram de fora porque não sabemos o primeiro nome." (only with {{1}})
  - **"Custo estimado: R$ {valor}"**, "R$ {preço} por mensagem entregue, cobrado pela Meta na conta do WhatsApp da loja."
  - "Com o limite atual da Meta ({limite} pessoas por dia), o envio leva {n} dias." (only when it takes more than one)
  - "As mensagens saem entre 9h e 20h."
- The count and the cost sit in the sheet **"Revise antes de enviar"**, which holds the two buttons below, so on a phone they are read right above "Enviar campanha".
- **"Salvar rascunho"** ("Rascunho salvo.") and **"Enviar campanha"**: "Enviar para {n} pessoas? Custo estimado: R$ {valor}, cobrado pela Meta na conta do WhatsApp da loja. Depois de começar, só dá para cancelar o que ainda não saiu." with "Enviar" and "Voltar". After it: "Campanha em envio."
- **Field errors:** "Dê um nome à campanha, com até 100 letras." · "Escolha um modelo." · "Este modelo é de outra conta do WhatsApp." · "Escolha quem recebe." · "Informe de 1 a 365 dias." · "Escolha o status dos interessados." · "Não há ninguém com aceite para receber esta campanha."
- **Other errors:** "O número de pessoas mudou. Confira e envie de novo." (the count shows the new numbers) · "Este modelo ainda não foi aprovado pela Meta." · "Este modelo foi pausado pela Meta." · "Este modelo foi desativado pela Meta." · "Outra campanha está sendo enviada. Espere terminar ou cancele-a." · "Conecte o WhatsApp em Configurações › Anúncios." · "A Meta pediu para conectar o WhatsApp de novo." · "Falta cadastrar a forma de pagamento na conta do WhatsApp na Meta." · "A Meta recusou o nome exibido do número. Corrija no WhatsApp Manager da Meta." · "Esta campanha mudou. Recarregue e tente de novo." · "Esta campanha já foi enviada." · "Esta campanha ainda está sendo enviada. Tente de novo em instantes."

##### The campaign's page

- **Header:** the name, the badge, who receives, and the template as "Maria" reads it.
- **"Rascunho":** the form above, with **"Excluir rascunho"** ("Excluir este rascunho?" with "Excluir" and "Voltar"; after it: "Rascunho excluído.").
- **"Enviando":** "Enviando: {n} de {total}." and, when it waits: "As mensagens saem entre 9h e 20h. Continua às 9h." or "Limite diário da Meta atingido. Continua {data} às {hora}." When it stopped: "O envio parou: a Meta pediu para conectar o WhatsApp de novo." · "O envio parou: falta a forma de pagamento na Meta." · "O envio parou: o modelo foi pausado pela Meta." (each with "Continua sozinho quando for resolvido."). **"Cancelar envio"**: "Cancelar o envio? Quem ainda não recebeu não recebe mais. O que já saiu não volta." with "Cancelar envio" and "Voltar". After it: "Envio cancelado."
- **"Enviada":** "Enviada em {data}." **"Cancelada":** "Cancelada em {data} por {nome}.", "Cancelada: o WhatsApp foi desconectado.", "Cancelada: a Meta desativou o modelo." or "Cancelada: a campanha ficou parada por mais de 30 dias." The last one is the system's: a sending campaign with no person sent for more than 30 days (counted from the start when nobody was sent) is cancelled by itself, whatever held it (a billing or quality issue, a suspended store), so its people's numbers reach the 30-day erasure.
- **Resultados** (once started): "Pessoas", "Enviadas", "Entregues", "Lidas", "Falharam", "Não enviadas" (hint "Canceladas antes da vez, ou a pessoa pediu para parar antes."), **"Pediram para parar"** (hint "Responderam Parar até 7 dias depois de receber esta campanha."), "Ficaram de fora: {n} receberam outra campanha nos últimos 7 dias · {n} sem primeiro nome". **"Custo estimado: R$ {valor}"**, hint "Mensagens entregues × R$ {preço}. O valor certo está na cobrança da Meta." When some failed, "Por que falharam": "Não têm WhatsApp: {n}" · "Desligaram as ofertas da loja no WhatsApp: {n}" · "A Meta limitou as mensagens de marketing para esta pessoa: {n}" · "Outro motivo: {n}". "Lidas" carries the hint "Só conta quem deixa a confirmação de leitura ligada." "Atualizado às {hora}."
- Counts only: the page never lists the people or their numbers.
- **The other roles** see the pages without buttons.
- **In the Android app:** campaigns and templates work in the shell; only "Conectar o WhatsApp" needs the browser.

## Planos e assinatura (ADR 0049)

Drafted by Claude on 2026-12-05 from the user's answers (ADR 0049, accepted). Everything here exists only while the server's `BILLING_ENABLED` is on. While it is off, every store has every feature and Configurações has no "Plano".

Conventions:
- Money is written "R$ 1.234,56", rates "0,85%", dates "dd/mm/aaaa".
- Every amount, date and rate comes from the backend.
- The messages of "Account and store screens" (no connection, server failure, rate limit) apply here too.
- Nothing here reaches a client. The store page of a store that doesn't pay says only "Esta loja ainda não recebe pedidos pelo site." (ADR 0048).

### The plans

| Plano | Mensal | Anual | Inclui |
| --- | --- | --- | --- |
| Básico | R$ 50,00 por mês · taxa de 1% por venda online | R$ 500,00 por ano · 0,85% | Pedidos, compras, estoque, produção, página da loja, pagamento online e envio |
| Profissional | R$ 110,00 por mês · 0,7% | R$ 800,00 por ano · 0,6% | Tudo do Básico, mais Anúncios na Meta (Instagram, Facebook e WhatsApp), Interessados e Campanhas de WhatsApp |
| Avançado | R$ 220,00 por mês · 0,25% | R$ 1.800,00 por ano · 0,21% | Tudo do Profissional, com a menor taxa por venda |

- Every store starts with **14 days of Teste grátis do Profissional**, one per store. Stores that existed before billing get theirs on the day billing starts.
- When the trial ends with no plan chosen, the store goes to **Básico mensal** (Q1).

### Configurações › Plano (Dono)

- **Where:** a new section "Plano", first in Configurações. Only the Dono sees it (`billing:manage`). It is the one screen the Dono still reaches while the store is suspended for non-payment.
- **Status, at the top**, one of:
  - **Trial, nothing chosen:** "Teste grátis do Profissional: faltam {n} dias (até {data})." and, below it, "Depois do teste: Básico mensal, R$ 50,00 por mês e taxa de 1% por venda online. Anúncios, Interessados e Campanhas de WhatsApp são desligados, e os anúncios no ar são pausados. Escolha um plano para manter tudo." with "Escolher plano".
  - **Trial, a plan chosen:** "Teste grátis do Profissional: faltam {n} dias (até {data}). Depois do teste: {plano} {mensal|anual}, R$ {valor}; a primeira fatura vence em {data}." with "Manter o plano atual" (withdraws the choice; the line then becomes the nothing-chosen one).
  - **Paid and on time:** "Plano {plano} · {mensal|anual} · taxa de {taxa} por venda online. Próxima fatura em {data} (R$ {valor})."
  - **A change marked:** "Muda para {plano} {mensal|anual} em {data}." with "Manter o plano atual".
  - **A cancel marked:** "Assinatura cancelada: a loja continua funcionando até {data}. Depois disso, a loja fica suspensa e os dados ficam guardados." with "Manter a assinatura". During the trial: "Assinatura cancelada: o teste termina em {data} e a loja fica suspensa. Nada é cobrado." with "Manter a assinatura".
  - **Past due:** "Fatura vencida em {data}. Pague até {data} para a loja não ser suspensa." with "Pagar".
  - **Suspended:** "Loja suspensa por falta de pagamento desde {data}. Pague a fatura para reativar na hora. Seus dados estão guardados." with "Pagar".
  - **Cancelled:** "Assinatura cancelada em {data}. A loja está suspensa e os dados estão guardados. Escolha um plano e pague a fatura para reativar." with "Escolher plano".
- **"Manter a assinatura"** answers "Assinatura mantida. A próxima fatura vence em {data}." (during the trial: "Assinatura mantida.").
- **"Manter o plano atual"** answers "Mudança de plano desfeita."

### The plan cards

- A switch "Mensal" / "Anual". Under "Anual": "Economize até R$ 840,00 por ano."
- One card per plan. The current one is marked "Seu plano", and during the trial Profissional is marked "Em teste".
- **Básico:** "R$ 50,00/mês · Taxa de 1% por venda online" or "R$ 500,00/ano · Taxa de 0,85% · Economize R$ 100,00". Then "Pedidos, compras, estoque, produção, página da loja, pagamento online e envio."
- **Profissional:** "R$ 110,00/mês · Taxa de 0,7%" or "R$ 800,00/ano · Taxa de 0,6% · Economize R$ 520,00". Then "Tudo do Básico, mais Anúncios na Meta (Instagram, Facebook e WhatsApp), Interessados e Campanhas de WhatsApp."
- **Avançado:** "R$ 220,00/mês · Taxa de 0,25%" or "R$ 1.800,00/ano · Taxa de 0,21% · Economize R$ 840,00". Then "Tudo do Profissional, com a menor taxa por venda."
- Button "Escolher este plano", or "Seu plano" (off) on the current one.
- **Footnote:** "A taxa vale para cada pagamento online pelo Asaas, no sinal e no saldo. Pagamentos registrados à mão não pagam taxa."
- **While a cancel is marked:** the buttons are off, with "Para mudar de plano, toque antes em Manter a assinatura."

### Mudar de plano (the dialog, fed by the backend's preview)

- **Upgrade:** "Mudar para {plano} agora. Você paga hoje R$ {valor} pelos {n} dias que faltam até {data}. A taxa por venda passa a {taxa} agora." with "Mudar agora" and "Voltar".
- **Upgrade below the minimum:** "Sem cobrança extra: a diferença é menor que R$ 5,00."
- **Downgrade, or a cycle change:** "Mudar para {plano} {mensal|anual} em {data}, no fim do período já pago. Até lá nada muda." with "Marcar mudança" and "Voltar".
  - **To Básico, added:** "No Básico, os anúncios no ar são pausados e as campanhas agendadas, canceladas. Interessados, campanhas e resultados ficam guardados."
  - **To yearly, added:** "O ciclo anual começa na próxima fatura, em {data}: R$ {valor} por ano."
- **During the trial:** "Durante o teste, o plano escolhido começa quando o teste acabar, em {data}. A primeira fatura vence nesse dia: R$ {valor}." with "Escolher" and "Voltar". To Básico, the Básico sentence above is added.
- **After a cancel (reactivation):** "Reativar a loja no {plano} {mensal|anual}: R$ {valor}. A loja volta a funcionar assim que o pagamento for confirmado." with "Gerar fatura" and "Voltar". The new invoice opens "Pagar".
- **With the invoice of the period unpaid** (due today, past due or suspended; the preview's `reissues`, ADR 0049 C31; drafted by Claude): "Mudar para {plano} {mensal|anual} agora. A fatura em aberto é cancelada e emitida de novo nesse plano: R$ {valor}, com o mesmo vencimento." with "Mudar agora" and "Voltar".
  - **Suspended, added:** "Pague a nova fatura para reativar a loja na hora."
  - **Past due, added:** "Pague-a até {data} para a loja não ser suspensa."
  - **To Básico, added:** the Básico sentence above.
  - A suspended Dono sees the plan cards too: choosing a plan is a way back besides paying the invoice as it is.
- **Errors:**
  - `billing_invoice_open`: "Há uma fatura da mudança de plano em aberto. Pague-a antes.";
  - `billing_cancel_pending`: "A assinatura está com o cancelamento marcado. Toque em Manter a assinatura para mudar de plano.";
  - `plan_unchanged`: "Este já é o seu plano.";
  - `billing_details_required`: opens "Dados de cobrança";
  - another session first: "O plano mudou em outra sessão. Recarregue para ver a situação atual."
- **After it:** "Plano alterado para {plano}." / "Mudança marcada para {data}." / "Plano escolhido para depois do teste." / after a reactivation choice, "Fatura gerada. Pague-a para reativar a loja." / with the invoice issued again while suspended, "Plano alterado para {plano}. A nova fatura aparece em instantes: pague-a para reativar a loja." (past due: "Plano alterado para {plano}. A nova fatura aparece em instantes.")

### Dados de cobrança

- **When it opens:** before the first plan is confirmed, and from "Alterar dados de cobrança".
- **Fields:** "Nome ou razão social", "CPF ou CNPJ" and "E-mail para as faturas".
- **Note:** "Usamos estes dados só para as faturas do Encomendo, cobradas pelo Asaas."
- **Afterwards** the document shows masked ("***.456.789-**"). Changing it means typing it again.
- **Box:** "Li e aceito os Termos de uso e os Termos do pagamento online (versão {v})." Each name opens its text inside the app, to read only, with "Fechar": the store terms (`docs/product/store-terms.md`) and the payment terms (`docs/legal/termos-pagamento-asaas.md`), both bundled with the admin. No page outside the app.
- **When the terms change** (the version accepted is below the current one; drafted by Claude): Dados de cobrança reads "Os termos de uso e do pagamento online mudaram (versão {v}). Leia e aceite para manter os dados de cobrança em dia." with "Ler e aceitar", which opens the form with the box unchecked. Nothing stops meanwhile (ADR 0049 C18).
- Button "Salvar dados".
- **Errors:**
  - the field messages of Clientes, "Confira o CPF." and "Confira o CNPJ.";
  - "Aceite os termos para continuar.";
  - "O Asaas recusou estes dados: {motivo}.";
  - "Não foi possível falar com o Asaas agora. Tente de novo em instantes."

### Faturas

- **List:** "Faturas", with the period, the plan, the amount and the state:
  - "Paga em {data}";
  - "Em aberto · vence {data}";
  - "Vencida";
  - "Cancelada".
- **Kinds** as a second line: "Primeira fatura", "Renovação", "Mudança de plano" and "Reativação".
- **Per open invoice:** "Pagar", with "Pix, boleto ou cartão à vista, na página do Asaas.", and, on a yearly invoice, "Pagar no cartão em até 12x".
- **Paid in installments**, a line under the invoice: "Paga no cartão em {n}x · Acréscimo do cartão: R$ {valor}." The count and the amount come from the confirmed payment (the API's `installments` and `surchargeCents`).
- **Back on the tab** after paying on Asaas's page, Plano reads the subscription again while an invoice is open or the store is unpaid, so a confirmed payment shows, and reactivates the store, with no reload.
- **Opening the payment:** "Pagar" opens Asaas's page in a new tab, with "Abrindo a página do Asaas…". Back in Plano: "Quando o Asaas confirmar o pagamento, a fatura aparece como paga. O Pix confirma em instantes; o boleto, em até 3 dias úteis."

### Pagar no cartão em até 12x (yearly invoices; Q2)

- **Title:** "Em quantas vezes?"
- **One line per count, from the backend:**
  - "1x de R$ 800,00 (sem acréscimo)";
  - "2x de R$ {parcela} (total R$ {total})" and so on up to "12x de R$ {parcela} (total R$ {total})". Each line from 2x shows "Acréscimo do cartão: R$ {valor}".
- **Counts left out:** those whose installment would be below R$ 5,00.
- **Hint:** "O parcelamento tem acréscimo do cartão, cobrado pelo Asaas. Pix, boleto e cartão à vista não têm acréscimo." It never says "sem juros".
- Button "Pagar em {n}x" opens Asaas's card page in a new tab.
- **Example** (with the table rates): "12x de R$ 67,36 (total R$ 808,34) · Acréscimo do cartão: R$ 8,34".

### Cancelar assinatura (Dono; Q3)

- **Where:** at the end of Plano, a quiet button "Cancelar assinatura". It is shown in every state but suspended and cancelled.
- **Confirmation,** title "Cancelar a assinatura?". The text names the date:
  - **paid and on time:** "A loja continua funcionando até {data}, o fim do período já pago. Depois disso, a loja fica suspensa: a equipe não entra, e a página da loja fica no ar sem receber pedidos. Os dados ficam guardados. O período já pago não é devolvido.";
  - **during the trial:** "O teste continua até {data}. Depois disso, a loja fica suspensa, sem nenhuma cobrança. Os dados ficam guardados.";
  - **with the current invoice unpaid** (due today or overdue): "Como a fatura deste período não foi paga, o cancelamento vale agora: a loja fica suspensa na hora, e a fatura é cancelada. Os dados ficam guardados.";
  - **always added:** "Os anúncios no ar são pausados e as campanhas agendadas, canceladas. Para voltar, escolha um plano e pague a fatura."
- **Buttons:** "Cancelar assinatura" (destructive) and "Voltar".
- **After it:** "Assinatura cancelada. A loja funciona até {data}." or, at once, "Assinatura cancelada. A loja está suspensa."
- **The refusals:**
  - with an upgrade's invoice open: "Há uma fatura da mudança de plano em aberto. Pague-a antes de cancelar.";
  - `billing_not_cancellable`: "A assinatura já está cancelada ou suspensa." (the screen reloads).

### Banners (every screen of the store)

- **To the Dono:**
  - trial, 3 days and 1 day before its end, nothing chosen: "Seu teste grátis termina em {n} dias. Sem escolher um plano, a loja passa ao Básico e os anúncios são desligados." with "Ver planos";
  - trial, a plan chosen: "Seu teste grátis termina em {n} dias. Depois dele: {plano}." with "Ver plano";
  - past due: "Fatura do Encomendo vencida. Pague até {data} para não suspender a loja." with "Pagar";
  - a cancel marked, from 7 days before: "Assinatura cancelada: a loja fica suspensa em {data}." with "Manter a assinatura".
- **To everyone else:**
  - past due: "A fatura do Encomendo desta loja está vencida. Avise o Dono da loja.";
  - a cancel marked, from 7 days before: "A assinatura do Encomendo desta loja termina em {data}. Fale com o Dono da loja."
- **Blocking screen** (everyone but the Dono, in a suspended or cancelled store): "Esta loja está suspensa por falta de pagamento do Encomendo. Fale com o Dono da loja." with "Trocar de loja".
- **The Dono, in a suspended or cancelled store,** lands on Configurações › Plano from any other screen.
- **Store picker:** "Pagamento pendente" beside the store. It can still be entered.
- **Look:** the past-due banner has the alert tone, as Plano's "Fatura vencida" tag; the others the waiting tone. Its action is a link to Configurações › Plano, drawn as a button. No banner shows once the store is suspended or cancelled: the Dono is on Plano and everyone else on the blocking screen.

### Features the plan doesn't include (Básico)

- **The menu** hides "Anúncios", "Interessados" and "Campanhas". Hoje shows no Interessados.
- **Configurações › Anúncios** shows only "Anúncios, Interessados e Campanhas de WhatsApp estão nos planos Profissional e Avançado." with "Ver planos" (the Dono) or "Fale com o Dono da loja." (the others).
- **An ad paused by the plan:** the badge stays "Pausado", and the ad's page reads "Pausado: o plano Básico não inclui anúncios." (or "Pausado: a loja está suspensa."). A campaign cancelled by the plan reads "Cancelada: o plano Básico não inclui campanhas." (or "Cancelada: a loja foi suspensa.").
- **After an upgrade,** nothing restarts by itself. The ads show "Retomar", as for any paused ad.
- **`plan_feature_unavailable`:** "Disponível nos planos Profissional e Avançado."
- **Store page:** no "Quero receber novidades da loja pelo WhatsApp" box and no measuring notice. Nothing else changes for the client.

### E-mails to the Dono

| When | Subject |
| --- | --- |
| Trial start | "Seu teste grátis do Encomendo começou: 14 dias do Profissional" |
| Trial, 3 days and 1 day before its end | "Seu teste grátis do Encomendo termina em {n} dias". The body says what happens: "Depois do teste, a loja passa ao Básico mensal (R$ 50,00 por mês e taxa de 1%), e os anúncios e campanhas são desligados." or "Depois do teste, a loja segue no {plano}." |
| An invoice issued | "Sua fatura do Encomendo está disponível" |
| Past due | "Sua fatura do Encomendo venceu" |
| D + 6 | "Sua loja será suspensa em 2 dias" |
| Suspension | "Sua loja foi suspensa por falta de pagamento" |
| Payment confirmed | "Pagamento recebido: sua loja está ativa" |
| A duplicate payment, or one for a cancelled invoice, refunded | "Recebemos um pagamento a mais; devolvemos R$ {valor}" |
| A cancel marked | "Assinatura cancelada: sua loja funciona até {data}" |
| A cancel in effect | "Sua assinatura do Encomendo terminou" |

### Sentences of the new problem codes

- `tenant_unpaid`: "Esta loja está suspensa por falta de pagamento do Encomendo."
- `plan_feature_unavailable`: "Disponível nos planos Profissional e Avançado."
- `billing_details_required`: "Preencha os dados de cobrança antes."
- `billing_invoice_open`: "Há uma fatura da mudança de plano em aberto. Pague-a antes."
- `billing_cancel_pending`: "A assinatura está com o cancelamento marcado. Toque em Manter a assinatura para mudar de plano."
- `billing_not_cancellable`: "A assinatura já está cancelada ou suspensa."
- `plan_unchanged`: "Este já é o seu plano."
- `invoice_not_open`: "Esta fatura não está mais em aberto. Recarregue para ver as faturas."
- `owns_unpaid_store` (on "Criar loja" in the store picker, C28): "Uma loja sua está suspensa por falta de pagamento. Reative-a em Configurações › Plano antes de criar outra." It shows on the create form, like "Este link já está em uso".

### Atividade

- "{nome} escolheu o plano {plano}"
- "{nome} marcou a mudança para {plano} em {data}"
- "{nome} cancelou a assinatura"
- "{nome} manteve a assinatura"
- "{nome} alterou os dados de cobrança": the document shows masked only.
- "O sistema emitiu a fatura de {período}"
- "O sistema suspendeu a loja por falta de pagamento"
- "O sistema reativou a loja"

## Visual identity

Encomendo reuses the Repair Shop [design system](https://claude.ai/artifact/LbV8eABEAJLXfSWEGodUSw): calm, "a well-kept workshop", where graphite does actions and color only means status.

- **Ground and cards:** warm off-white #F5F4F0, white cards with a hairline border; radius 8 px on cards and buttons, 4 px on badges (stamped tags, not pills).
- **Text:** ink #1B1D20, secondary #545860. Money and quantities always in ink, bold, tabular figures.
- **Primary button:** graphite #1B1D20, one per screen. Secondary: white with a #7D796F border.
- **Accent:** safety yellow #FFC800 only for the logo mark, current selection and focus; never text, never a status.
- **Status (always icon + word):**

| Status | Fill | Text |
| --- | --- | --- |
| A comprar / Planejado | #E5E9EE | #36414D |
| Aguardando fornecedor / Em produção | #FDE9D6 | #7A3300 |
| Em montagem | #E1EDF9 | #0A4478 |
| Pronto / Recebida | #DFF1E3 | #145226 |
| Pode atrasar / Atrasada | #FBE3E3 | #981418 |
| Entregue | #E5EBE7 | #36423A |

- **Type:** IBM Plex Sans (Condensed for dense tables), IBM Plex Mono for codes such as P-0231. Icons: Tabler outline.
- **Sizes:** web app 14 px body, 13 px tables, 32 px controls; client portal 16–17 px body, 48 px controls; workshop phone and tablet (1023 px and narrower) 18 px body, 56 px targets, 64 px primary action; on a desktop monitor the workshop screens use the web app sizes, and "Tudo certo" / "Com defeito" stays large. On a phone the web app also has a bottom bar with Hoje, Pedidos, Compras and "Mais" (ADR 0035).
- **Logo direction:** yellow rounded square with a package-and-check icon, then "Encomendo" in bold ink.
- **Avoid:** gradients, glass effects, purple AI look, emoji, stock photos, donut charts.

## Market

The back-office half already exists in manufacturing ERPs; what was not found anywhere is a client-facing kit builder with a live delivery date, niche templates and WhatsApp supplier orders, at a small-shop price.

### Target niches

- **Strongest fits:** solar installers, custom PC builders, planned furniture (marcenaria), car customization (sound, lighting, wheels), boat outfitting (relevant in Amazonas).
- **Good fits:** opticians (frame + lab lenses), bathroom and kitchen remodels, custom bicycles and e-bikes, uniforms and promotional merchandise.
- **With stock and in-house production on:** bakeries and cake shops, print shops, sign makers, furniture shops with their own workshop, tailors, 3D printing, auto parts stores taking special orders.
- **Also in scope:** motorcycle customization, automotive accessories, jewelry, personalized gifts, party decoration kits, clothing, small manufacturers.
- **Worked backwards:** events and weddings (fixed date → last day to order each item).
- Solar and furniture look like the largest markets in Brazil.

### Competitors

| Product | What it covers | What it lacks for this market |
| --- | --- | --- |
| [Odoo](https://www.odoo.com/documentation/14.0/applications/inventory_and_mrp/inventory/management/products/mto.html) | Purchase per sale (MTO), stock-then-buy routes, customer portal | Large ERP set up per company, usually with an implementation partner |
| [MRPeasy](https://www.mrpeasy.com/resources/user-manual/one/) | Make-to-order and make-to-stock, earliest delivery date, B2B portal with statuses | Built for factories (10–200 staff) selling to businesses, not consumers building a kit |
| [Katana](https://support.katanamrp.com/en/articles/5908448-workflow-basics) | Make-to-order and to-stock, purchases linked to sales | Supplier orders exported as PDF; no consumer configurator |
| Bling, [Omie](https://www.omie.com.br/blog/sistema-para-marcenaria-nao-perca-margem-no-orcamento/) | Stock, NF-e, marketplaces; Omie markets to marcenarias | No client kit builder or supplier-delay alerts found |

### Differentiators

- The end client sees price and ready-by date change while building the kit.
- Niche templates ready on day one instead of configuring an ERP.
- "Pode atrasar" explained in plain words, with ways to fix it.
- Supplier orders by free wa.me link.
- Monthly price a small shop can pay, no implementation project.

**Biggest risk:** an Odoo partner could build a niche version; the defense is being ready to use, in Portuguese and cheap.

This was a quick scan of the main players, not a full market study.

## Open questions and next steps

### Assumptions to confirm

Confirmed on 2026-11-26 (ADR 0023):

- Deposit is 50% by default.
- Assembly 3 days and safety margin 2 days by default, editable per kit and per order.
- Kit swap: the owner chooses per kit whether a swap keeps the discount.
- The client never sees "Pode atrasar"; the owner warns by WhatsApp.
- Produção and Estoque stay hidden until the store turns them on.

### Next steps

- [ ] Check INPI, .com.br domain and Instagram handle for "Encomendo"
- [ ] Apply the new menu and wording to the canvas
- [ ] Draw Produção, Estoque and the portal builder; add the sourcing field to Catálogo
- [ ] Draw client login and Minhas encomendas
- [ ] Generate screens with the GPT prompt (saved as encomendo-design-prompt.md in the Repair Shop project)
- [ ] Pick the launch niche

### Links

- [Design canvas, 10 screens](https://claude.ai/artifact/MvmDDtPSwjrSVhy4nzvzAa)
- [Repair Shop design system](https://claude.ai/artifact/LbV8eABEAJLXfSWEGodUSw)

### Sources (competitors)

- [Odoo — Replenish on order (MTO)](https://www.odoo.com/documentation/14.0/applications/inventory_and_mrp/inventory/management/products/mto.html)
- [Odoo — MTO and dropshipping in one order](https://www.odoo.com/forum/help-1/using-mto-and-dropshipping-in-a-single-sales-order-in-odoo-276862)
- [MRPeasy — Getting started](https://www.mrpeasy.com/resources/user-manual/one/)
- [The Fabricator — MRPeasy B2B portal](https://www.thefabricator.com/thefabricator/product/cadcamsoftware/customer-portal-integrates-web-store-into-mrp-software)
- [Katana — Workflow basics](https://support.katanamrp.com/en/articles/5908448-workflow-basics)
- [Omie — Sistema para marcenaria](https://www.omie.com.br/blog/sistema-para-marcenaria-nao-perca-margem-no-orcamento/)
