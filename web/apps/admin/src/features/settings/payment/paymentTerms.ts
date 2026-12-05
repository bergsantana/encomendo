/**
 * The terms of the online payment the owner reads and accepts before the Asaas
 * account is made, and with the Dados de cobrança in Plano (ADR 0049, C18). The
 * text is `docs/legal/termos-pagamento-asaas.md`, copied here by hand so the
 * admin ships without fetching a document: when that file changes, change this
 * file too. `paymentTerms.test.ts` compares the two, so a difference fails the
 * build. `version` must equal the backend's `charge.TermsVersion` (the account
 * view's `termsCurrent`) and `billing.TermsVersion` (Plano's `termsVersion`);
 * `label` is the date after "Versão:" in the file and is what `termsLabel`
 * answers. Each clause is a line of the file's markdown (3.1 holds a table),
 * drawn by `LegalText`.
 */
export interface PaymentTerms {
  /** version is the number the API calls `termsCurrent`. */
  version: number
  /** label is the date of this text, such as "2026-12-05". */
  label: string
  title: string
  intro: string
  sections: { heading: string; clauses: string[] }[]
}

/** paymentTerms is the current text of the terms. */
export const paymentTerms: PaymentTerms = {
  version: 2,
  label: "2026-12-05",
  title: "Termos do pagamento online (Asaas)",
  intro: "Estes termos valem para a loja que ativa o pagamento online no Encomendo. Ao aceitar, quem representa a loja declara ter poderes para isso.",
  sections: [
    {
      heading: "1. O que o Encomendo faz",
      clauses: [
        "1.1. O Encomendo cria, em nome da loja e com os dados que a loja informa, uma conta de pagamento no Asaas (Asaas Gestão Financeira Instituição de Pagamento S.A.), vinculada à conta do Encomendo.",
        "1.2. O Encomendo gera cobranças por Pix e cartão de crédito nessa conta, para pedidos da loja, e registra no pedido os pagamentos que o Asaas confirmar.",
        "1.3. O Encomendo guarda o CPF ou CNPJ e o endereço do cliente informados no pedido, e o CPF ou CNPJ de forma criptografada. O Encomendo não guarda dados de pagamento: o cartão é digitado na página do Asaas, e um CPF digitado só na tela de pagamento (\"CPF de quem paga\") vai para o Asaas e não fica guardado no Encomendo.",
      ],
    },
    {
      heading: "2. A conta da loja no Asaas",
      clauses: [
        "2.1. A conta é da loja. O dinheiro dos pagamentos cai nela, e a loja faz saques para o seu banco pelo Asaas, com o acesso que o Asaas envia ao e-mail informado.",
        "2.2. A aprovação da conta, os documentos exigidos, os prazos de recebimento, as tarifas e a antecipação são do Asaas e seguem os termos do Asaas, que a loja também aceita.",
        "2.3. A loja é responsável pela veracidade dos dados e documentos que informa.",
      ],
    },
    {
      heading: "3. Taxa do Encomendo",
      clauses: [
        "3.1. Em cada pagamento online, a taxa do plano da loja, aplicada ao valor pago pelo cliente, incluído o acréscimo do cartão quando houver, é repassada automaticamente ao Encomendo no momento do pagamento (split). O valor é arredondado ao centavo. A taxa de cada plano é:",
        "| Plano | Mensal | Anual |",
        "| --- | --- | --- |",
        "| Básico | 1% | 0,85% |",
        "| Profissional | 0,7% | 0,6% |",
        "| Avançado | 0,25% | 0,21% |",
        "Durante o teste grátis, vale a taxa do Profissional mensal (0,7%). A taxa em vigor aparece em Configurações › Pagamento.",
        "3.2. A Taxa do Encomendo é separada das tarifas do Asaas, que a loja paga ao Asaas.",
        "3.3. Quando um pagamento é devolvido, no todo ou em parte, a Taxa do Encomendo correspondente é devolvida na mesma proporção, conforme o Asaas processar a devolução.",
        "3.4. O Encomendo emite à loja a nota fiscal de serviço da Taxa do Encomendo, mensalmente.",
        "3.5. Quando a loja muda de plano, a taxa muda com ele: na hora, quando a loja passa a um plano maior; no fim do período já pago, quando passa a um plano menor ou muda de mensal para anual ou o contrário. Cada pagamento fica com a taxa em vigor quando foi criado, mesmo que o plano mude antes de o cliente pagar.",
        "3.6. O Encomendo pode mudar a taxa de um plano com aviso de pelo menos 30 dias, no Encomendo e por e-mail. A nova taxa vale só para pagamentos criados depois desse prazo, e a loja pode desligar o pagamento online antes dele (item 7.1).",
      ],
    },
    {
      heading: "4. Parcelamento e acréscimo do cartão",
      clauses: [
        "4.1. A loja escolhe quem paga o custo do parcelamento: a loja (parcelado sem juros) ou o cliente. Quando o cliente paga, o Encomendo calcula o acréscimo pelas tarifas do Asaas e o mostra ao cliente antes do pagamento.",
        "4.2. Quando o Encomendo não consegue ler as tarifas próprias da loja no Asaas, usa as tarifas padrão do Asaas; tarifas negociadas pela loja podem não aparecer no acréscimo.",
      ],
    },
    {
      heading: "5. Devoluções e contestações",
      clauses: [
        "5.1. Devoluções são pedidas pela loja no Encomendo e processadas pelo Asaas, com o saldo da conta da loja.",
        "5.2. Contestações de cartão (chargeback) são de responsabilidade da loja. O Encomendo não responde por valores contestados.",
        "5.3. A loja atende o cliente sobre o pedido, a entrega e as devoluções, conforme o Código de Defesa do Consumidor.",
      ],
    },
    {
      heading: "6. Dados pessoais",
      clauses: [
        "6.1. Para processar pagamentos, o Encomendo envia ao Asaas o nome, o e-mail e o CPF ou CNPJ de quem paga, e o valor e a descrição da cobrança. A loja informa seus clientes sobre esse tratamento, e o Encomendo o descreve na sua política de privacidade.",
      ],
    },
    {
      heading: "7. Encerramento",
      clauses: [
        "7.1. O Dono pode desligar o pagamento online no Encomendo, em Configurações › Pagamento, com \"Desvincular conta do Asaas\". Isso só é possível quando não há cobranças abertas, pagamentos em análise, devoluções em andamento nem contestações; o Encomendo diz o que falta resolver. A conta continua sendo da loja no Asaas, com o saldo e os pagamentos já feitos, e a loja a acessa pelo Asaas. Depois, a loja pode abrir uma nova conta pelo Encomendo.",
        "7.2. O Encomendo pode suspender o pagamento online de uma loja em caso de fraude, uso indevido ou ordem do Asaas ou de autoridade.",
      ],
    },
  ],
}
