<!--
Draft by Claude, 2026-12-02 (ADR 0039, answer 19); item 1.3 and 6.1 updated 2026-12-04
(ADR 0042: the client's CPF or CNPJ and address are kept; payment data never is).
The version line stays 2026-12-02 until the lawyer approves the final text: bumping it
means a new label in app/charge (TermsVersion) and owners accepting again.
NOT REVIEWED BY A LAWYER.
Review before ASAAS_ENABLED is turned on in production. The version below is what
the admin stores on acceptance; change it whenever the text changes, so owners
accept again. The admin renders the text under the first heading.
-->

Versão: 2026-12-02 (rascunho, revisar com advogado)

# Termos do pagamento online (Asaas)

Estes termos valem para a loja que ativa o pagamento online no Encomendo. Ao aceitar, quem representa a loja declara ter poderes para isso.

## 1. O que o Encomendo faz

1.1. O Encomendo cria, em nome da loja e com os dados que a loja informa, uma conta de pagamento no Asaas (Asaas Gestão Financeira Instituição de Pagamento S.A.), vinculada à conta do Encomendo.

1.2. O Encomendo gera cobranças por Pix e cartão de crédito nessa conta, para pedidos da loja, e registra no pedido os pagamentos que o Asaas confirmar.

1.3. O Encomendo guarda o CPF ou CNPJ e o endereço do cliente informados no pedido, e o CPF ou CNPJ de forma criptografada. O Encomendo não guarda dados de pagamento: o cartão é digitado na página do Asaas, e um CPF digitado só na tela de pagamento ("CPF de quem paga") vai para o Asaas e não fica guardado no Encomendo.

## 2. A conta da loja no Asaas

2.1. A conta é da loja. O dinheiro dos pagamentos cai nela, e a loja faz saques para o seu banco pelo Asaas, com o acesso que o Asaas envia ao e-mail informado.

2.2. A aprovação da conta, os documentos exigidos, os prazos de recebimento, as tarifas e a antecipação são do Asaas e seguem os termos do Asaas, que a loja também aceita.

2.3. A loja é responsável pela veracidade dos dados e documentos que informa.

## 3. Taxa do Encomendo

3.1. Em cada pagamento online, 1% (um por cento) do valor pago pelo cliente, incluído o acréscimo do cartão quando houver, é repassado automaticamente ao Encomendo no momento do pagamento (split). O valor é arredondado ao centavo.

3.2. A Taxa do Encomendo é separada das tarifas do Asaas, que a loja paga ao Asaas.

3.3. Quando um pagamento é devolvido, no todo ou em parte, a Taxa do Encomendo correspondente é devolvida na mesma proporção, conforme o Asaas processar a devolução.

3.4. O Encomendo emite à loja a nota fiscal de serviço da Taxa do Encomendo, mensalmente.

3.5. O Encomendo pode mudar a Taxa do Encomendo com aviso de pelo menos 30 dias, no Encomendo e por e-mail. A nova taxa vale só para cobranças criadas depois desse prazo, e a loja pode desligar o pagamento online antes dele (item 7.1).

## 4. Parcelamento e acréscimo do cartão

4.1. A loja escolhe quem paga o custo do parcelamento: a loja (parcelado sem juros) ou o cliente. Quando o cliente paga, o Encomendo calcula o acréscimo pelas tarifas do Asaas e o mostra ao cliente antes do pagamento.

4.2. Quando o Encomendo não consegue ler as tarifas próprias da loja no Asaas, usa as tarifas padrão do Asaas; tarifas negociadas pela loja podem não aparecer no acréscimo.

## 5. Devoluções e contestações

5.1. Devoluções são pedidas pela loja no Encomendo e processadas pelo Asaas, com o saldo da conta da loja.

5.2. Contestações de cartão (chargeback) são de responsabilidade da loja. O Encomendo não responde por valores contestados.

5.3. A loja atende o cliente sobre o pedido, a entrega e as devoluções, conforme o Código de Defesa do Consumidor.

## 6. Dados pessoais

6.1. Para processar pagamentos, o Encomendo envia ao Asaas o nome, o e-mail e o CPF ou CNPJ de quem paga, e o valor e a descrição da cobrança. A loja informa seus clientes sobre esse tratamento, e o Encomendo o descreve na sua política de privacidade.

## 7. Encerramento

7.1. A loja pode pedir ao suporte do Encomendo para desligar o pagamento online. Cobranças abertas são canceladas; pagamentos já feitos e devoluções em andamento continuam no Asaas.

7.2. O Encomendo pode suspender o pagamento online de uma loja em caso de fraude, uso indevido ou ordem do Asaas ou de autoridade.
