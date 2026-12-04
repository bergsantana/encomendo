# Plan: CPF or CNPJ of the client (ADR 0042)

Branch `feat/customer-document`, worktree `../encomendo-customer-doc`: one commit and one PR. The user merges. Every step ships its tests.

Model per step: **O** = Opus (schema, RLS, store functions, auth, encryption), **S** = Sonnet.

## Steps

1. **O — `customer` domain:**
   - `Document` (kind, characters, `Masked`, `Reveal`, no revealing `String`), built on `shared.ValidCPF` / `ValidCNPJ` with the alphanumeric CNPJ;
   - the customer holds an optional document;
   - fuzz tests for parsing and masking.
2. **O — `identity`:** `PermCustomerDocument` for owner and admin; the role table tests (ADR 0017).
3. **O — migration `0032_customer_document.sql`** (`/new-migration`):
   - the columns on `customers` and `orders` with their CHECKs;
   - the column grants;
   - `store_place_order` and the customer step take the sealed document, filling the customer's only when it is null;
   - Down;
   - integration and RLS tests, including the store page scope.
4. **O — sealing:**
   - the `PERSONAL_DATA_KEYS` key ring in config (development key refused outside development);
   - a `DocumentSealer` port in app/customer, also used by app/order, implemented with `adapter/secretbox` and bound to (tenant, row id);
   - the repositories store only sealed bytes;
   - contract tests on fake and real.
5. **S — app/customer:**
   - create and update require a document;
   - views carry a whole or masked document by `customer:document`;
   - audit catalogue entry (masked).
6. **S — app/order:**
   - Novo pedido requires a document (a new customer's, or one for a customer without one), copies it to the order and fills the customer's;
   - store `Place` takes it and keeps the "fill only when empty" rule, plus the "outro documento" mark;
   - the order view masks by permission.
7. **S — shipping and charge:**
   - the label's recipient document comes from the order copy, and the dialog asks only when it is missing;
   - Asaas's payer defaults to the order copy;
   - tests on both paths.
8. **S — HTTP and OpenAPI:**
   - the request fields `document` (`{kind, value}`) on customer create and update, admin order create and store order place;
   - the response field `document` (`{kind, masked, value?}`, `value` only with `customer:document`);
   - `pnpm api:types`;
   - the client visibility test for the store, tracking and client area;
   - problem tests.
9. **S — web, shared:** the CPF/CNPJ check and mask in `web/packages/ui`, and a `DocumentField` component (choice CPF / CNPJ, then the masked input), with Vitest.
10. **S — web admin:**
    - Clientes form and view;
    - Novo pedido (field for a new customer, or for an existing one without a document; masked for a Funcionário);
    - the order's "outro documento" note;
    - the label dialog's fallback;
    - "Cobrar pelo Asaas";
    - Vitest and Playwright at desktop and phone (390 × 844).
11. **S — web store:**
    - Finalizar's "CPF ou CNPJ", required;
    - the payment step's "Usar o CPF/CNPJ informado no pedido";
    - Vitest and the store Playwright specs, desktop and phone.
12. **O — docs:**
    - ADR 0042 Accepted;
    - amend ADR 0038 answer 11 and ADR 0039 section 11;
    - `docs/architecture.md` (schema rows, the permission table, `.env` keys);
    - the design document's Finalizar, Clientes, Novo pedido and Comprar etiqueta texts;
    - the CLAUDE.md glossary row;
    - `.env.example`, `deploy/README.md` and the production key list.
13. **O — review and finish:**
    - `tenancy-security-reviewer` (sealing, masking, store functions, the overwrite rule), `go-reviewer` and `web-reviewer`;
    - `make lint test` and `make test-integration`;
    - a run on the sandbox stack: a store page order with a CPF, a label without the dialog asking.

## Order with ADR 0041

Both change orders and the same screens. Building ADR 0042 first, then 0041 (or the reverse), avoids two migrations numbered 0032 and conflicting edits to the order screen. The user picks the order.
