# Aviso de privacidade da loja

Status: texto base **aprovado, 2026-12-04**. Escrito pelo Claude e aprovado pelo advogado do usuário (ADR 0043, fase 3). Mudar o texto pede nova revisão jurídica. A seção **"Medição dos anúncios"** (fase 4), abaixo do texto aprovado, é um **rascunho pendente de revisão do advogado**: a página não a mostra e a Meta não é ligada em produção até a aprovação.

É o texto que o Encomendo serve em `{slug}.encomendo.com.br/privacidade`, o link de privacidade que a Meta exige em todo anúncio com formulário (Lead Ads). As partes entre chaves vêm dos dados da loja; uma linha marcada "(se houver)" some quando o dado falta. A loja pode usar o próprio link no lugar deste.

---

## Aviso de privacidade — {nome da loja}

Atualizado em {data}.

Este aviso explica como **{nome da loja}** trata os dados que você informa nos formulários dos nossos anúncios no Facebook e no Instagram e nos pedidos feitos na nossa página.

### Quem cuida dos seus dados

- **{nome da loja}** decide como os seus dados são usados (controladora). {CNPJ: 00.000.000/0000-00} (se houver).
- O **Encomendo** é o sistema que a loja usa para receber contatos e pedidos. Ele guarda e processa os dados só para a loja, seguindo as instruções dela (operador).

### Quais dados coletamos

Pelo formulário do anúncio:
- nome;
- número de WhatsApp;
- e-mail (se você informar);
- as respostas que você der às perguntas do formulário;
- de qual anúncio você veio.

Se você fizer um pedido, também coletamos o que o pedido precisa, como endereço de entrega e CPF ou CNPJ. Isso está descrito na página do pedido.

### Para que usamos

- Para **responder ao seu contato**: falar com você pelo WhatsApp sobre o produto, o orçamento ou o pedido que você procurou.
- Para **saber de quais anúncios vêm os contatos**, e assim decidir onde anunciar.
- **Novidades pelo WhatsApp:** só se você marcar "Quero receber novidades da loja pelo WhatsApp". Você pode parar a qualquer momento, respondendo "Parar" ou pedindo à loja.

Não vendemos os seus dados.

### Com quem os dados são compartilhados

- **Meta (Facebook e Instagram):** o formulário é da Meta, então ela recebe o que você digitou, conforme a política de privacidade dela.
- **Encomendo:** o sistema da loja, como descrito acima.
- **Autoridades:** só quando a lei exigir.

### Por quanto tempo guardamos

- O seu contato fica guardado enquanto for útil para responder a você.
- Se não virar pedido, ele é apagado em até {12 meses} depois do último contato.
- Os dados de um pedido ficam pelo tempo que a lei exige (por exemplo, para fins fiscais).

### Seus direitos (LGPD, art. 18)

Você pode pedir a qualquer momento:
- confirmar se temos dados seus e ver quais são;
- corrigir dados errados;
- apagar os seus dados, quando a lei permitir;
- parar de receber novidades;
- saber com quem compartilhamos os seus dados.

Para pedir, fale com a loja:
- **WhatsApp:** {WhatsApp da loja}
- **E-mail:** {e-mail da loja} (se houver)

Respondemos em até 15 dias.

### Segurança

Os dados ficam em servidores com acesso restrito à equipe da loja. Documentos como CPF e CNPJ são guardados criptografados.

### Mudanças neste aviso

Se este aviso mudar, a nova versão aparece nesta página, com a data de atualização.

---

## Rascunho da fase 4 (pendente de revisão do advogado)

Escrito pelo Claude em 2026-12-04 para a medição dos pedidos (ADR 0043, fase 4). Não faz parte do texto aprovado acima: a página `/privacidade` só o mostra depois da aprovação, e só nas lojas que medem os anúncios (conectadas à Meta), como uma seção com a âncora `medicao`, depois de "Com quem os dados são compartilhados". O aviso de medição da página da loja, que leva a esta seção, está em `docs/product/design-document.md`, "Medição de pedidos (phase 4)", também pendente de revisão.

### Medição dos anúncios (rascunho — pendente de revisão do advogado)

**{nome da loja}** anuncia no Facebook e no Instagram. Para saber quais anúncios trazem pedidos, a loja pode avisar a Meta quando um pedido é feito nesta página. Isso só acontece se você clicar em **"Aceitar"** no aviso "Medição dos anúncios".

- Se você clicar em "Recusar", ou não responder, nada sobre a sua visita ou o seu pedido é enviado à Meta, e a página não guarda de qual anúncio você veio.
- Recusar não muda nada no seu pedido: o preço, o prazo e o atendimento são os mesmos.
- Nenhum código da Meta roda nesta página. Quem envia os dados é o Encomendo, a partir dos servidores dele, depois que você faz o pedido.

Se você aceitar, enviamos à Meta:
- que você fez um pedido nesta página e, se o primeiro pagamento for registrado em até 7 dias, que ele foi pago;
- a data e o valor do pedido;
- um código do pedido, para a Meta não contar o mesmo pedido duas vezes;
- o seu e-mail (se você informar) e o seu telefone, transformados em código (hash) antes de sair do Encomendo: não dá para ler o e-mail ou o telefone a partir desse código, e a Meta só consegue compará-lo com os dados que ela já tem;
- o identificador do clique no anúncio, quando você chegou por um anúncio;
- o navegador que você usa (user agent) e o endereço IP de onde o pedido foi feito;
- o endereço desta página.

Nunca enviamos à Meta: CPF ou CNPJ, nome, endereço, os itens do pedido, a observação para a loja.

Para que usamos: para saber quais anúncios trazem pedidos e quanto eles valem, e assim decidir onde anunciar. A loja vê no Encomendo quantos pedidos e qual valor vieram de cada anúncio. Fazemos isso com o seu consentimento (LGPD, art. 7º, I).

Por quanto tempo:
- No seu navegador, esta página guarda a sua escolha por 6 meses. Se você aceitou, guarda também de qual anúncio você veio, por até 7 dias.
- No Encomendo, o identificador do clique e o telefone que você digitou no pedido ficam guardados para esse envio por até 7 dias, e depois são apagados dessa parte (o telefone continua no seu cadastro de cliente da loja, como qualquer pedido); o navegador e o endereço IP, só até o envio à Meta, também por até 7 dias. Com o pedido ficam o registro do seu aceite e de qual anúncio você veio, pelo tempo que os dados do pedido são guardados.
- A Meta usa o que recebe conforme os termos e a política de privacidade dela.

Como recusar ou mudar de ideia:
- A qualquer momento, em **"Preferências de privacidade"**, no fim da página da loja.
- A mudança vale para os próximos pedidos. Para que a loja pare de enviar dados de um pedido já feito, fale com a loja pelos contatos em "Seus direitos". O que já foi enviado fica com a Meta.


---

## Dados do Dono para a cobrança do Encomendo (ADR 0049; rascunho, pendente de revisão do advogado)

Escrito pelo Claude em 2026-12-05 para os planos (ADR 0049, seção 14). **Não faz parte do aviso da loja acima**, nem é mostrado em `/privacidade`: aquele aviso fala aos clientes e interessados da loja, e aqui o titular é o Dono, e o controlador é o Encomendo (`docs/product/store-terms.md`, 8.1.2). Este texto vai para a política de privacidade do próprio Encomendo, que ainda não existe; até lá, os Termos de uso (8.1.2) e a nota de "Dados de cobrança" em Configurações › Plano o dizem.

### Dados de cobrança da assinatura

- Para cobrar a assinatura do Encomendo, o Dono informa em Configurações › Plano o nome ou a razão social, o CPF ou o CNPJ e um e-mail para as faturas.
- O Encomendo envia esses dados ao **Asaas** (Asaas Gestão Financeira Instituição de Pagamento S.A.), que emite e cobra as faturas do Encomendo por Pix, boleto ou cartão. O cartão é digitado na página do Asaas e não passa pelo Encomendo.
- O Encomendo **guarda o CPF ou o CNPJ apenas mascarado** (por exemplo, "\*\*\*.456.789-\*\*"); o número completo fica com o Asaas. Para mudá-lo, o Dono digita de novo.
- Usamos esses dados só para emitir, cobrar e registrar as faturas da assinatura, e para os avisos de cobrança por e-mail ao Dono. Base legal: a execução do contrato com a Loja (LGPD, art. 7º, V) e o cumprimento de obrigação legal, como a nota fiscal (art. 7º, II).
- Guardamos os registros das faturas pelo prazo que a lei exige, mesmo depois do cancelamento.
---

## Notes for the build (phase 3, English)

- **Placeholders:**
  - store name: `portal.Info` or the tenant name;
  - CNPJ: the sender's document in `shipping.Origin`, only when it is a CNPJ;
  - WhatsApp: the store's contact phone;
  - email: the store's contact email, if any;
  - date: the text's version date;
  - retention: a constant for now.
- **The "12 meses" retention** (user, 2026-12-04): a daily job **anonymises** an Interessado that never became an order 12 months after its last update. It keeps the source ad, the dates and the status for counting, and erases the name, phone, email and answers. Atividade records how many, with no data.
- **The "Encomendo" paragraph** names Encomendo as operator (LGPD art. 5, VII). The data processing terms between Encomendo and each store belong in the stores' terms of use, which do not exist yet. That is an open point for the user.
- **Cookies:** the page sets none, and neither does the store page for measuring (phase 4). The measuring notice keeps its answer in the browser's `localStorage` on the store's own origin (`{slug}.encomendo.com.br`), not in a cookie: the answer and the notice's version for 6 months, and, with "Aceitar" only, the last ad arrival (`fbclid`, `utm_*`, the time) for 7 days. No Meta script runs, so there is no `_fbp` or `_fbc` cookie. Storage like this counts as a cookie for the LGPD and the ANPD's cookie guide, which is why the notice asks first and the draft section above names it.
- **Phase 4 draft:** the section "Medição dos anúncios" above is not rendered until the lawyer approves it. Then it moves into the approved text (after "Com quem os dados são compartilhados"), shown only when `getStorePage` says `measuresAds`, and the text's date (`updatedOn`) changes; the word-for-word test reads it from there.
