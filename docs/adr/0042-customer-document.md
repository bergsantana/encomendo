# ADR 0042 — CPF or CNPJ of the client, required and kept protected

Status: Accepted (2026-12-04). The table of answers is the user's (2026-12-04). The user approved the design below by asking for it to be built ("comece 0042"). The section "Decided during the build" records Claude's choices made while building it.

Amends ADR 0038 answer 11 (the store page never asks for a CPF; the recipient's CPF is typed in "Comprar etiqueta" and never stored) and ADR 0039 section 11 (the payer's CPF is never kept).

## Context

The client's CPF or CNPJ is asked nowhere today, except when a carrier needs it at label time, and it is never stored. The store has no document for the label's recipient or the declaração de conteúdo, and the payment step asks for it each time.

## Decision

### The user's answers (2026-12-04)

| # | Question | Answer |
| --- | --- | --- |
| 1 | What is asked | **CPF or CNPJ**: the client chooses which, and one of them is required |
| 2 | Where | **Finalizar** on the store page, **Novo pedido** in the admin and the customer form in **Clientes** |
| 3 | Which orders | **Every order**, pickup included |
| 4 | Where it is kept, who sees it | **On the customer, protected:** encrypted in the database. The Dono and the Admin see it whole; the Funcionário and the Visualizador see it masked. It goes to the label and to the payer of an Asaas charge. The store page never shows it once saved |

### The value

- `customer.Document` holds a kind (`cpf` / `cnpj`) and its characters. It is built with `shared.ValidCPF` / `shared.ValidCNPJ`; the CNPJ may be alphanumeric (IN RFB 2229/2024).
- It has no `String()` that reveals it. `Reveal()` is called only where it is sent: the label, Asaas, and the Dono/Admin view. `Masked()` is the masked form.
  - The mask, computed after opening the seal and never stored, keeps the middle and hides the rest: "***.456.789-**" for a CPF, "**.345.678/0001-**" for a CNPJ.
- The same check runs in TypeScript (`web/packages/ui`, shared by both apps). The server decides.

### Where it is kept

- **`customers.document_kind`, `customers.document_ciphertext` and `customers.document_key_id`:** the sealed bytes are AES-GCM through the existing `adapter/secretbox`, under a new key ring, `PERSONAL_DATA_KEYS` / `PERSONAL_DATA_KEY_ID`.
  - The `_ciphertext` and `_key_id` suffixes are deliberate: `audit_row` already drops such columns, so the sealed bytes never reach `audit_log`.
  - The development key is refused outside development, as `SHIPPING_TOKEN_KEYS` is.
  - The additional data binds the ciphertext to `(tenant, customer id)`, so it cannot be copied to another row.
- **`orders.document_kind`, `orders.document_ciphertext` and `orders.document_key_id`:** the order keeps its own copy, bound to `(tenant, order id)`, as it keeps its own delivery address.
  - The label and the charge read the **order's** copy: what the client typed for that purchase.
- **No search by document.** Encryption rules it out without a blind index; none is built now.
- **Existing customers and orders keep no document.** A customer gets one on its next save in Clientes, on its next order in the admin, or from a store page order (below). Old orders stay without one, and the label dialog still asks for a CPF when the carrier needs it.

### Who writes it

- **Clientes** (`customer:write`, Dono and Admin): required on create and on every save. They see it whole and may change it.
- **Novo pedido** (`order:write`):
  - a new customer created inline needs a document;
  - for an existing customer **without** one, the order screen asks for it and the save fills the customer too;
  - for a customer **with** one, the order takes the customer's. A Funcionário sees it masked and cannot change it; a Dono or an Admin may replace it in Clientes.
- **Store page, Finalizar:**
  - "CPF ou CNPJ" (a choice of two, then the field), required;
  - the order keeps it;
  - **the customer gets it only when this same order created the customer.** A store page order finds its customer by phone only, and an anonymous visitor who types someone else's phone must not change that customer's data (ADR 0033: a store order never changes the customer's name). Every customer saved before this change has no document, so "fill when empty" would have let anyone who knows a client's WhatsApp set that client's document for good (security review, M2).
  - When the order's document is not the one in the customer's record (another one, or none), the order keeps the typed one, `document_differs` is set, and the Dono and the Admin read on the order: "O documento deste pedido não é o do cadastro do cliente. Confira em Clientes."

### Who reads it

- **Read whole:** a new permission, **`identity.PermCustomerDocument`** (`customer:document`), for the Dono and the Admin (ADR 0017's role table gains a row).
- **Everyone else reads it masked** in admin responses: customer view, order view and Novo pedido's customer pick.
- **Store page, tracking and Minhas encomendas:** never, not even masked. Finalizar sends it and nothing answers it back.
- **Atividade (ADR 0034):** "CPF/CNPJ alterado", always masked, for every role.
- **Logs:** never, as today for the payer's CPF.

### Where it goes

- **Label (ADR 0038):**
  - the recipient's document is the order's copy, sent with every label, not only when a carrier needs it;
  - the dialog stops asking, except for an old order without one;
  - the declaração de conteúdo carries it.
- **Asaas (ADR 0039):** the charge's payer document is the order's copy by default.
  - On the store page's payment step, "Usar o CPF/CNPJ informado no pedido" starts checked and hides the field; unchecked, the payer types one, which is not kept, as today.
  - "Cobrar pelo Asaas" in the admin does the same with the order's copy.

### Data and security

- **Migration:**
  - the six columns, with CHECKs that kind, ciphertext and key id are all present or all absent;
  - `encomendo_app` column grants;
  - the store functions that place an order (`store_place_order` and the customer step) take the sealed document and its kind, and fill the customer's only when it is null;
  - RLS is unchanged: same tables, same policies.
- **Required in the API, not in the database:** old rows stay null, so the column is nullable. The use cases refuse a create or a place without a document, and the HTTP tests prove it for each of the three entry points.
- **Client visibility test:** store page, tracking and client area responses contain no document field. This is the same test as rule 7's.

## Consequences

- Every new order has a document for the label, the declaração de conteúdo and the payment, so nobody types it twice.
- The stores now hold personal data that needs protection:
  - encrypted at rest, with its own key ring to rotate;
  - masked for most roles;
  - never sent back to the store page.
- No search by CPF in Clientes.

## Alternatives considered

- **Keep it on the order only:** the client types it on every order. The user chose the customer (answer 4).
- **Plain text, protected only by RLS:** a database dump or a backup would expose every document; a separate key costs little, since `secretbox` exists.
- **Let a store page order overwrite the customer's document:** anyone who knows a client's phone could change it.

## Decided during the build (2026-12-04)

- **Sealing sits in the Postgres adapter.** The repositories take a `DocumentBox` and store only sealed bytes, so no use case handles ciphertext. The additional data binds the row type, the store and the row id.
- **No stored mask (reviews of the build).** A first build kept the masked form in plain text next to the sealed value. It showed 6 of a CPF's 9 base digits, which leaves about a thousand candidates to anyone holding a dump, so it was dropped. The repository opens the seal on every read and the mask is computed in Go. Lists carry no document.
- **The final columns.** `customers`: `document_kind`, `document_ciphertext`, `document_key_id`, `document_set_at` (all or none, CHECK `customers_document_whole`). `orders`: `document_kind`, `document_ciphertext`, `document_key_id` (all or none, `orders_document_whole`) and `document_differs` (true only with a document on a store page order, `orders_document_differs`).
- **`customers.document_set_at`** is a non-secret time, set only when the document's value actually changes (the repository compares the opened old value with the new one and does not re-seal an unchanged document). The audit log reads "CPF/CNPJ informado" or "alterado" from it and from `document_kind`, never from a value. `audit_row` drops `*_ciphertext`, `*_key_id` and `*_hash` columns (0030), so neither the sealed bytes nor the key id reach `audit_log`, and a key rotation adds nothing to Atividade.
- **The idempotency hash leaves the document out (security review, M1).** `idempotency_keys.request_hash` is an unsalted SHA-256 of the request kept for 24 hours, so POST /admin/orders and POST /store/orders scrub `document`, `newCustomer.document` and `contact.document` before hashing, as "Comprar etiqueta" already scrubs `recipientDocument`.
- **The order's copy is written once.** `encomendo_app` may INSERT the order's document columns but never UPDATE them. `document_differs` is valid only on a store page order (CHECK).
- **Store page functions.**
  - `store_customer_document(customer, kind, ciphertext, key_id)` fills the customer's document only for a customer created in the same transaction (the policy checks `xmin`, the function `created_at = now()`); otherwise it hands back the stored sealed one (or none), so the server can compare and set `document_differs`. Its policy `store_fn_fill_document` matches only such rows, and an RLS test proves a direct update of any other customer changes nothing.
  - `store_order_document(token)` returns the order's sealed document for the payment step and the `orderDocument` flag. Both functions belong to `encomendo_store_fn`, and only `encomendo_app` may execute them.
- **Messages the design did not set:**
  - "Escolha CPF ou CNPJ."
  - "Informe o documento no novo cliente."
  - "Use o documento do pedido ou informe outro CPF, não os dois."
  - "Este pedido não tem CPF ou CNPJ. Informe o de quem paga."
- **A CNPJ recipient** goes to Melhor Envio as `company_document`, and a CPF as `document`.
- **Bug fixed on the way:** the Asaas payer path kept only digits, so an alphanumeric CNPJ reached Asaas mangled. It now reads the document like the customer domain does.
- **`PERSONAL_DATA_KEYS` is required in every environment.** The production compose file refuses to start without it, and the development key is refused outside development.
- **The client-visibility guards** refuse any field named like "document" on the store page, tracking and client area. The one exception is the boolean `orderDocument` ("this order has one"), allowed by name and type: it reveals no part of the document.
