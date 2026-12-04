# Aviso de privacidade da loja

Status: **aprovado, 2026-12-04**. Escrito pelo Claude e aprovado pelo advogado do usuário (ADR 0043, fase 3). Mudar o texto pede nova revisão jurídica.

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
- **Cookies:** the page sets none. Phase 4's consent notice will add a section about the measuring of ads.
