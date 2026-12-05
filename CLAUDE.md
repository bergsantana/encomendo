# Encomendo

Multi-tenant SaaS for small Brazilian businesses that sell made-to-order products: the client builds an order, the business buys or makes only what was sold, and everyone knows when it will be ready.

- `backend/`: one Go modular monolith, one JSON API.
- `web/`: Vue workspace with two apps. `admin` is the management app; `store` is each tenant's store page at `{slug}.encomendo.com.br`, plus the client area (Minhas encomendas).
- `web/apps/android`: the Android **management** app, a Capacitor shell that opens the hosted web admin (ADR 0029). Clients never use it.
- `mobile/`: the earlier native Kotlin Multiplatform Android app, **frozen** since ADR 0029. It keeps building in CI and gets no new features; it is removed once the shell reaches the Play Store.

## Sources of truth

- `docs/architecture.md`: layers, schema, auth, RLS, status workflows, testing, CI and build order. Follow it. If something is ambiguous, pick the option that keeps the dependency rule, tenant isolation and testability intact, and record the choice as an ADR in `docs/adr/`.
- `docs/product/`: what the product does and why (design document, product overview). Read the section for a feature before building it. When product behaviour disagrees with the architecture, the design document wins.
- `docs/api/openapi.yaml`: the API contract, written by hand.
- Each app has its own `CLAUDE.md` with its conventions: `backend/`, `web/` (the Android shell included), `mobile/` (frozen). Read it before editing that app.

## Commands

```bash
make dev-up            # docker compose with hot reload: postgres, redis, api, Vite admin + store
make stack-up          # built-image stack behind nginx, as CI and e2e run it
make lint              # all linters
make test              # unit tests, all apps
make test-integration  # testcontainers: repos, RLS, cache
make migrate           # apply SQL migrations as encomendo_owner
```

Run the narrowest command that proves your change while iterating (one package, one test), and the full `make lint test` before you call the work done.

## Non-negotiable rules

These summarize `docs/architecture.md` section 2. Read it for the full list.

1. **No generated code in `backend/`.** No sqlc, gorm/gen, mockgen, mockery, oapi-codegen, wire or fx. GORM is a library and is allowed. Web and mobile may generate (openapi-typescript, Room/KSP); never hand-edit a generated file.
2. **Dependency rule:** `adapter → app → domain`, never the reverse. Only `cmd/api/main.go` knows every concrete type.
3. **Tenant isolation is enforced three times:** JWT principal (or the store page subdomain) → app-layer authorization → Postgres RLS. A client account crosses tenants only to read its own orders.
4. **GORM never creates schema.** No `AutoMigrate`. Schema comes only from SQL migrations.
5. **Every feature ships with tests**, at the levels in `backend/CLAUDE.md`. Every bug fix starts with a failing test that reproduces it.
6. **Management on every device:** a management feature is done when its web admin screen works at desktop and phone sizes, and the Android shell opens it (ADR 0029). There is no second implementation. Don't add features to the frozen `mobile/` app. The store page and client area are web only. Don't add iOS targets, files or CI jobs.
7. **Clients never see internal data.** Store page, tracking and client area responses never contain suppliers, costs, margins or "Pode atrasar".
8. **WhatsApp through `wa.me` links only, except marketing campaigns (ADR 0043), which use Meta's Marketing Messages API on the store's own WhatsApp account.** No other message is sent through a paid API.
9. **Rules hang on phases, names come from data.** Each store picks its own status list. Code branches on the order's `workflow.Phase`, never on a status key or label. Niche words come from the template.

If a rule blocks you, stop and explain the trade-off. Never weaken a rule to get green: no skipped tests, no lowered coverage gate, no `//nolint` or `eslint-disable` without a comment saying why.

## Language

- Code identifiers, comments, commits and docs: **English**. Feature folders follow the pt-BR menu, as in the architecture (`hoje`, `pedidos`, `compras`, `catalogo` …); the code inside them is still English.
- Everything a user sees: **Brazilian Portuguese**, with the exact wording in `docs/product/` ("Precisa chegar até", "Pode atrasar", "Margem de segurança", "Marcar como enviada ao fornecedor").
- Status names come from the order's status workflow. Niche words come from the tenant's template: Peças / Produtos / Módulos, Moto / Ambiente / Telhado, Montagem / Instalação. Never hard-code either.

## Domain glossary

The full table is in `docs/architecture.md` section 4.2. The names you will use most:

| UI (pt-BR) | Code |
| --- | --- |
| Pedido, item do pedido | `order.Order`, `order.Item` |
| Lista de status da loja | `workflow.StatusWorkflow`; rules hang on `workflow.Phase` |
| Item do catálogo | `catalog.Item` |
| Sob encomenda / Estoque / Produção própria | `catalog.SourcingMode`: `to_order` / `stock` / `in_house` |
| Kit pronto, trocar item | `catalog.Kit`, kit swap (`kit_swap.go`) |
| Monte o seu | custom order, priced by the storefront Preview |
| Fornecedor, prazo, fornecedor reserva | `supplier.Supplier`, `supplier.SupplierItem` |
| Compras, pedido ao fornecedor | `purchasing.PurchaseLine`, `purchasing.SupplierOrder` |
| Receber itens, Tudo certo / Com defeito | `purchasing.Receipt` (`ok` / `defective`) |
| Sinal / Saldo | `PaymentKind`: `deposit` / `balance` |
| Precisa chegar até | `ArrivalLimit` |
| Pode atrasar / Atrasada | `Alert`: `at_risk` / `late` |
| Margem de segurança | `SafetyMargin` |
| Entrega / Retirada | `Handover`: `delivery` / `pickup` |
| Cliente (of one store) / conta do cliente | `customer.Customer` / `identity.ClientAccount` |
| Página da loja, Minhas encomendas | `storefront`, `clientarea` |
| Equipe, membro, papel: Dono / Admin / Funcionário / Visualizador | `tenancy.Membership`, `shared.Role` (`owner` / `admin` / `staff` / `viewer`, ADR 0017) |
| Convite (para a equipe) | `tenancy.Invitation` (ADR 0011) |
| Esqueci a senha, código | password reset code in `identity` (ADR 0011) |
| Categoria; campo do item ("Serve em") e seus valores | `catalog.Category`; `catalog.Attribute` with ordered values (ADR 0025) |
| Opções do cliente, escolha | `catalog.CustomizationOption`, its choices (extra price, extra days; ADR 0024) |
| Fornecedor principal / fornecedor reserva | `supplier.SupplierItem` with role `main` / `backup`, held by `catalog.Item` (ADR 0025) |
| Cliente pode trocar, pode trocar por | swappable `catalog.KitItem` and its alternatives (ADR 0025) |
| Manter o desconto / cobrar a soma avulsa | kit swap mode `keep` / `lose` (ADR 0023) |
| Arquivar / Restaurar | `Archive` / `Restore` on items and kits; nothing in the catalog is deleted (ADR 0025) |
| Número do pedido (P-0231) | `order.Number`: counted per store from 1, shown with `String()` as "P-" and at least four digits (ADR 0030) |
| Pedido de compra (C-0012) | `purchasing.SupplierOrder` and its `Number`: counted per store from 1, shown as "C-" and at least four digits; never called "pedido" alone (ADR 0031) |
| Linha de compra, reposição | `purchasing.PurchaseLine`; a replacement line made by a "Com defeito" check (ADR 0031) |
| Recebimento | `purchasing.Receipt`: one save on Receber itens, all or nothing per line (ADR 0031) |
| Avisar o fornecedor | a supplier notice: a sent line no longer needed, flagged until resolved (ADR 0031) |
| Prazo do fornecedor / Preço pago | the supplier's promised date (fills the forecast, never the promise) / the unit price actually paid, owner only (ADR 0031) |
| Linha do pedido (um kit, ou um item avulso) | `order.Line`: a kit sold at its kit price holds one `order.Item` per kit item, each with its own status and expected date; a loose item is a line of one |
| Entrega prevista (a promessa) / Previsto (a previsão) | The promise is `Order.Promise()` (the API calls it `deliveryDate`), moved only by `ChangeDeliveryDate`; the forecast is each `order.Item`'s expected date. An alert compares the forecast to the promise less assembly days (ADR 0030) |
| Anular pagamento | `Order.VoidPayment`: a wrong payment is voided with a reason and never deleted; a voided payment does not count. Owner only |
| Cadastrar cliente (tela Clientes) | `identity.PermCustomerWrite` (`customer:write`, owner and admin); creating a customer inside a new order needs only `order:write` |
| CPF ou CNPJ (do cliente) | `customer.Document` (kind `cpf` / `cnpj`), sealed with `PERSONAL_DATA_KEYS` on the customer and as the order's own copy; whole only with `identity.PermCustomerDocument` (`customer:document`, owner and admin), masked otherwise, never on the store page after Finalizar (ADR 0042) |
| Cancelar, alterar a data, alterar pedido pago, desconto | `identity.PermOrderManage` (`order:manage`, owner and admin) |
| Liberar sem o sinal, anular pagamento | `identity.PermOrderOverride` (`order:override`, owner only) |
| Item de estoque, variação; Separa o estoque | `inventory.StockItem`: a catalog item plus one choice per option marked "Separa o estoque" (`catalog.CustomizationOption.SplitsStock`); exists only once stocked (ADR 0032) |
| Em estoque / Reservado / Disponível | the sum of `inventory.Movement`s / active `inventory.Reservation`s / the difference |
| Entrada, ajuste, contagem, movimento | `inventory.Movement` kinds `entry`, `adjustment` (reason Contagem, Perda, Avaria, Correção), `receipt`, `consumption`, `write_off`; append-only (ADR 0032) |
| Reserva, sem estoque | `inventory.Reservation`, made when the order is released; a short item takes the bought path with `OutOfStock` (ADR 0032) |
| Estoque mínimo, estoque baixo | the minimum on `inventory.StockItem`; low when "Disponível" is below it |
| Repor estoque, linha para o estoque | a restock `purchasing.PurchaseLine` with `stock_item_id`, badge "Estoque"; not the "Reposição" of a defect (ADR 0032) |
| Produção, trabalho, Na fila, etapa | `production.Job` (one per in-house order item); "Na fila" is read from orders; the store's `production.StageList` (ADR 0032) |
| Capacidade por semana | `tenant_settings.weekly_capacity`, units started per week; the forecast is `schedule` capacity planning on read (ADR 0032) |
| Responsável, pegar / largar | job assignment: `identity.PermProductionAssign` (`production:assign`, owner and admin) assigns anyone; `production:write` takes or drops (ADR 0032) |
| Página da loja, Publicar / Tirar do ar | `portal.Storefront` and its `Publish` / `Unpublish`; the store page itself is `storefront` (ADR 0033) |
| Prévia (da página da loja), Computador / Celular | the preview-first editor of Página da loja: it renders the shared storefront composition with the unsaved form state, and the device controls change its layout, not only its size (ADR 0036) |
| Modelo (da loja), palavras da loja | `portal.Template` (a seeded global row, key in `tenants.niche`) and its `portal.Words`; a Modelo can be the parent of page styles (ADR 0033, ADR 0036) |
| Estilo da página; Padrão / Custom / Clássica / Esportiva | `portal.Presentation`, key `storefronts.presentation_key` (`motos_cruiser_1` / `motos_cruiser_2` / `motos_sport`; null = Padrão, the legacy layout), registry `portal.Presentations()` scoped by `Parents` (ADR 0036) |
| Capa: título, texto, botão, enquadramento da foto | `portal.Hero`: `Title` (60), `Text` (160), `CTA` (`kits` / `build` / `fit`), `Focal` (`portal.FocalPoint`, 0–100 %) (ADR 0036) |
| Filtro da página | the `catalog.Attribute` the store page asks first ("Qual a sua moto?"), `Storefront` filter (ADR 0033) |
| Pedido da loja | an order with `order.OriginStore`, placed by `apporder.ForStorefront.Place`; its contact is `order.PlacedContact` (ADR 0033) |
| Código de acesso (cliente) | `identity.LoginCode`, the client's 6-digit email code (ADR 0033) |
| Adicionar às minhas encomendas / Desvincular da conta do cliente | the claim (`store_claim_order`, first claim wins) / `Order.UnlinkClient` (ADR 0033) |
| Cores da loja; Automática; combinação (Claro, Areia, Oceano, Noite, Garagem) | `portal.Theme`: a `ThemePreset` key and thirteen role colours, checked for WCAG AA in Go and in `web/packages/storefront/src/appearance/theme.ts`; no theme is "Automática" (ADR 0037) |
| Cabeçalho, link do cabeçalho, carrinho no cabeçalho | `portal.Header`: `HeaderBrand`, up to 3 `HeaderLink`s to a `portal.SectionTarget`, `CartDisplay` (ADR 0037) |
| Leva para (seção da loja) | `portal.SectionTarget`: `kits` / `build` / `tracking` / `about` / `footer`; the page drops a link whose section is off (ADR 0037) |
| Banner principal (texto do botão, escurecer a foto, fundo sólido) | `portal.Hero` with `Label`, `Shade`, `Panel` (ADR 0036, ADR 0037) |
| Faixa (abaixo do banner), item da faixa | `portal.Strip` and its `StripItem` (`info` / `link` / `button`, `StripIcon`) (ADR 0037) |
| Exibição de preços, destaque | `portal.CatalogDisplay` (`cash` / `installments`); installments are not computed yet (ADR 0037) |
| Rodapé, redes sociais, imagem do rodapé | `portal.Footer`, `portal.SocialLink`, photo slot `footer` (ADR 0037) |
| Preço sob consulta, Consultar produto | `catalog.Item.PriceOnRequest` / `catalog.Kit.PriceOnRequest`: no price, never sold or put in a kit; the store page's `inquiryUrl` is a `wa.me` link (ADR 0037) |
| Atividade (da loja), alteração | `audit.Entry`, explained from `audit_log` by `domain/audit`'s field catalogue and read by `app/audit` with `identity.PermAuditRead` (`audit:read`, owner and admin); cost fields for the owner only (ADR 0034) |
| Avisos por e-mail, aviso de pedido da loja | the member's switch `tenancy.Membership.NotifiesStoreOrders`; the email is `apporder.StaffNotices.StoreOrderPlaced`, run by the outbox relay (`app/relay`) in `cmd/worker` (ADR 0034) |
| Minha conta (equipe) | the caller's own membership in the selected store: `apptenancy.Members.Mine` |
| Excluir minha conta (cliente) | `appidentity.ClientAccounts.DeleteAccount`, through the store function `client_delete_account`; the stores keep their orders and customers (ADR 0034) |
| Envio, Configurações › Envio | the `shipping` context (ADR 0038) |
| Calcular frete, opção de frete | `shipping.Quoter`, `shipping.Option`; the order keeps a `shipping.Choice` (ADR 0038) |
| Tabela de frete, regra | `shipping.Table`, `shipping.Rule`; "Grátis acima de" applies to table rules only (ADR 0038) |
| Conectar Melhor Envio | `shipping.Connection`: encrypted tokens, state `connected` / `needs_reconnect`; `identity.PermShippingConnect` (`shipping:connect`, owner only; ADR 0038) |
| Endereço de envio (remetente) | `shipping.Origin`, stored in `shipping_settings`; separate from `portal.Info.PickupAddress`, which is free text (ADR 0038) |
| Declarar o valor dos produtos | `shipping.Settings` `DeclareValue` (default on): each product declares its line price in a quote and a label (ADR 0038) |
| Peso e medidas (do item, do kit) | `shipping.Package`, held by `catalog.Item` and `catalog.Kit`; a kit's own package ships as one box (ADR 0038) |
| Etiqueta, Comprar etiqueta | a Melhor Envio label behind a `shipping.Shipment`; `identity.PermShippingBuy` (`shipping:buy`, owner and admin; ADR 0038) |
| Código de rastreio, Transportadora | `shipping.Shipment` tracking code and `shipping.Carrier`; never "tracking", which is the client's order link (ADR 0038) |
| Postado, Saiu para entrega, Entregue, Não entregue | `shipping.TrackingEvent` kinds |
| Enviado (fase), pedido por transportadora | `workflow.PhaseShipped` (`shipped`), only for a delivery whose frete is a Melhor Envio option; a typed code or a posted label moves it there, a confirmed delivery (`shipping.shipment_delivered`) or an owner or admin by hand hands it over (ADR 0041) |
| Recalcular frete, "Os itens mudaram" | `order.LinesKey` of the quoted lines kept in `shipping.Choice`; `Order.ShippingStale` when the lines or the CEP changed; the frete stays until staff recalculate (ADR 0038) |
| Enviar código pelo WhatsApp | the `wa.me` message `shipped` (`order_messages.kind`), made from a shipment with a code (ADR 0038, amendment A14) |
| Frete fora do sinal | `DepositDue = (total − frete) × percent` on every order; a frozen sinal stays (ADR 0038, amending ADR 0030) |
| Receber pelo Asaas, Conta de recebimento | `charge.Account`: the store's Asaas subaccount, states `awaiting_documents` / `under_review` / `approved` / `rejected`; owner only, `identity.PermPaymentAccount` (`payment:account`) (ADR 0039) |
| Desvincular conta do Asaas | `charge.Account.Unlink` / `appcharge.Service.UnlinkAccount`: Encomendo forgets the store's Asaas account (the row and its sealed key are deleted; the account and its balance stay at Asaas; Cobranças, attempts and payments stay as history); owner only (`payment:account`), refused with `account_in_use` while anything is open; a new account is a new "Receber pelo Asaas" (ADR 0047) |
| Cobrança; Cobrar pelo Asaas | `charge.Charge`: one online request for an amount of an order, paid on Encomendo's page by Pix or card; each Pix code or card try is a `charge.Attempt` (one Asaas payment); never called "pagamento", which is the `order.Payment` a paid attempt produces (ADR 0039) |
| Taxa do Encomendo | `charge.Fee`: the store's rate (`charge.FeeRate`, `tenants.fee_basis_points`) of everything the client pays through Asaas, sinal and saldo each; split to Encomendo's wallet; a payment by hand pays none; owner only. The rate is the plan's, written only by the `billing_sync_tenant` trigger (70 basis points during the trial); with `BILLING_ENABLED` off, the per-store value, 1% by default (ADR 0039, ADR 0048, ADR 0049) |
| Remuneração por postagem; Ganho no frete | `shipping.PostingFee` (percent in basis points + fixed), applied to Melhor Envio options only; set with `identity.PermShippingFee` (`shipping:fee`, owner and admin) on its own form; owner sees it per order, with the frete less the labels (ADR 0040) |
| Juros do parcelamento: a loja paga / o cliente paga; Acréscimo do cartão | `charge.InstallmentCost` (`store` / `client`); the card cost part of an `order.Payment`, never counted towards the order (ADR 0039) |
| Antecipação automática do cartão | anticipation on `charge.Account`, set on Asaas by the owner (ADR 0039) |
| Taxa de antecipação: a loja paga / o cliente paga | `charge.AnticipationPayer` (`store` / `client`) on `charge.Account`; card only, while anticipation is on; the client's part is grossed up into the Acréscimo do cartão, and the store absorbs any gap; owner only, `payment:account` (ADR 0048) |
| Custo da antecipação (estimado) | `charge.AnticipationRates` (Asaas's `/myAccount/fees`, else the table 2,00% / 2,49% ao mês, "estimado"; above 4% ao mês suspect, replaced by the table) and `charge.AnticipationEstimate` per card payment; Dono only (ADR 0048) |
| A devolver, Devolver pelo Asaas, Contestada | a charge paid after its amount stopped fitting the balance; the refund (`order:override`); a chargeback (ADR 0039) |
| Pedir sinal (loja) / Pede sinal (item), Pedido sem sinal | `tenancy` setting `AsksDeposit` / `catalog.Item.AsksDeposit`; an order whose deposit due is zero, released by the system when it reaches awaiting_deposit (ADR 0039) |
| Pagar ao fazer o pedido (loja) | every new store page order, no longer a setting (ADR 0048 removed `PaysAtCheckout`): the client pays the sinal, or the total when no sinal is due, through Asaas when placing it; "Pedir sinal" alone decides which (ADR 0046, ADR 0048) |
| Pedido da loja, pago só pelo Asaas | `Order.OnlineOnly()`, true exactly for `order.OriginStore` (old orders included); a payment by hand is refused (`order.ErrOnlineOnly`, `409 online_payment_only`, RLS); the saldo goes through a Cobrança (ADR 0048) |
| Loja recebe pedidos pelo site | `storefront.PageView.TakesOrders`: `ASAAS_ENABLED` on and the Conta de recebimento approved; otherwise the page stays published, Finalizar is off ("Esta loja ainda não recebe pedidos pelo site.") and Place answers `409 store_not_taking_orders` (ADR 0048) |
| Aguardando pagamento; pagamento ao fazer o pedido | `order.Checkout` (state `awaiting` / `paid` / `released` / `expired`, `ExpiresAt`) on a store page order; amount `Order.CheckoutDue()`: the sinal when one is due (raised to R$ 5,00, capped at the total), else the total with the frete; a situation shown in place of the status over phase awaiting_deposit, never a status (ADR 0046) |
| Cancelado pelo sistema: não foi pago em 24 horas | `Order.ExpireCheckout`, run by `cmd/worker` through `apporder.System` after `charge.ForSystem.ExpireCheckouts` cancels the open attempts (ADR 0046) |
| Liberar sem o pagamento | the owner's release (`order:override`) of an order awaiting its checkout payment (ADR 0046) |
| Pagamento devolvido (pago depois do cancelamento) | a paid attempt of an order the system cancelled at checkout, refunded whole by the worker through `charge` (`Refund`, Taxa do Encomendo returned); "A devolver" only when Asaas refuses (ADR 0046) |
| Pedido mínimo (página da loja) | `order.MinStoreOrderCents`, R$ 5,00 of items (frete out) on every store page order, `below_minimum`; staff orders have none (ADR 0046) |
| Anúncios; anúncio; Visitar a página / Conversar no WhatsApp / Formulário | the `ads` context; `ads.Ad` (one Encomendo ad behind Meta's campaign, ad set, creative and ad) and `ads.Kind` `traffic` / `whatsapp` / `lead_form` (ADR 0043) |
| Conectar a Meta | `ads.Connection`: the store's Meta business, Page, ad account and dataset; token sealed with `META_TOKEN_KEYS`; `identity.PermAdsConnect` (`ads:connect`, owner only) (ADR 0043) |
| Orçamento por dia, Região, Duração; Resultados (Gasto, Alcance, Cliques, Conversas, Contatos) | `ads.Budget`, `ads.Area`, `ads.Schedule`; `ads.Results`; `ads:manage` (owner, admin) changes ads, `ads:read` reads them (ADR 0043) |
| Interessados; Novo / Em conversa / Virou pedido / Perdido | the `leads` context; `leads.Lead`, `leads.Status` `new` / `talking` / `converted` / `lost`, from Meta's Lead Ads forms (ADR 0043) |
| Campanhas de WhatsApp; modelo de mensagem; aceite de novidades, "Parar" | the `campaigns` context; `campaigns.Campaign`, `campaigns.Template`, `campaigns.Consent`; sent through Meta's Marketing Messages API, the one exception to rule 8 (ADR 0043) |
| Conectar o WhatsApp; Nome exibido, Qualidade, Limite de envio | `campaigns.WhatsAppAccount`: the store's own WhatsApp Business account and number from Meta's Embedded Signup, token sealed with `META_TOKEN_KEYS`; `ads:connect` (owner only) (ADR 0043) |
| Novidades pelo WhatsApp; Marcar que quer receber / Parar de enviar | an open `campaigns.Consent` per store and WhatsApp number, source `finalizar` / `staff` / `lead_form`, closed by `reply_stop` / `staff` / `whatsapp_stop` / `erased`; staff change it with `order:write` (ADR 0043) |
| Aviso de medição (Aceitar / Recusar) | the store page's consent for the Conversions API; `ads.Conversion` events are sent only with it; no Meta Pixel script (ADR 0043) |
| Plano Básico / Profissional / Avançado; Mensal / Anual | the `billing` context: `billing.PlanKey` (`basico` / `profissional` / `avancado`), `billing.Cycle` (`monthly` / `yearly`); each pair a versioned `billing.PlanPrice` row of `billing_plans` (price, rate per sale, rank, features); never in `tenancy` (ADR 0049) |
| Recurso do plano; "Disponível nos planos Profissional e Avançado" | `billing.Feature` (`ads` / `leads` / `campaigns`; Básico has none), read through each context's `PlanFeatures` port; `billing.ErrFeatureNotInPlan`, `403 plan_feature_unavailable` (ADR 0049) |
| Assinatura; Teste grátis | `billing.Subscription`, one per store, states `trialing` / `active` / `past_due` / `suspended` / `cancelled`; one 14-day trial of Profissional per store, ending on the plan chosen, else Básico mensal (ADR 0049) |
| Fatura (do Encomendo); Pagamento da fatura | `billing.Invoice` (`first` / `renewal` / `proration` / `reactivation`) and `billing.Payment` (one Asaas payment on Encomendo's own account); never "Cobrança", which is `charge.Charge` (ADR 0049) |
| Mudar de plano; Manter o plano atual | `Subscription.ChangePlan` (an upgrade at once, prorated by days with `billing.Prorate`, waived below R$ 5,00; a downgrade or a cycle change at the end of the paid period, as the pending change) / `Subscription.CancelChange` (ADR 0049) |
| Cancelar assinatura / Manter a assinatura | `Subscription.RequestCancel` / `Subscription.WithdrawCancel`: a pending cancel, effective at the end of the paid period (the trial's end during the trial, at once when the current period is unpaid), no refund; then `cancelled` and the store unpaid, data kept; `billing:manage` (ADR 0049) |
| Acréscimo do cartão (fatura anual em até 12x) | the surcharge on a `billing.Payment` in installments, `charge.CardCost` with Encomendo's own card rates ("o cliente paga", no anticipation); the Dono pays it; never counted towards the invoice (ADR 0049) |
| Dados de cobrança | `billing.Details`: name, CPF or CNPJ (sent to Asaas, kept masked only) and the e-mail for invoices (ADR 0049) |
| Configurações › Plano | `identity.PermBillingManage` (`billing:manage`, owner only); `GET /admin/plan` needs only `settings:read` (ADR 0049) |
| Loja suspensa por falta de pagamento; "Pagamento pendente" | `tenancy.StatusUnpaid`, `tenancy.ErrTenantUnpaid`, `403 tenant_unpaid`: written only by the billing trigger; the Dono still reaches Plano, the store page takes no orders, data is kept; not the platform's `suspended` (ADR 0022, ADR 0049) |

For a term that isn't listed, don't invent a context or a name on your own. Ask, record the decision as an ADR, and add the term here.

## Clean code (every app)

- One package or module per bounded context. Names say what the code does: `order.Service`, never `utils`, `common`, `helpers`, `manager`.
- Small interfaces next to the code that consumes them. Constructor injection. No globals, no service locators.
- Functions around 40 lines at most. More than four parameters means an input type.
- Return early; keep the happy path unindented.
- Prefer idiomatic code for the language over textbook patterns. Add an abstraction only when it has a second implementation or a test needs it.
- Money is integer cents plus a currency, everywhere. Never floats.
- Prices, deposits and dates are calculated by the backend only. Clients display them.

## Comments

- Every exported or public identifier has a doc comment that starts with its name and says what it guarantees.
- Comments explain **why** (a rule, a trap, a decision), not what the next line does.
- Link the rule a non-obvious check enforces: `// Product rule: the supplier message never carries the client's name or phone (docs/product/design-document.md, System rules).`
- No commented-out code. `TODO` only with an issue number: `// TODO(#42): …`.

## Working in parallel sessions

Several sessions may run at once, each in its own git worktree. To avoid collisions:

- Work only inside the area your task names (one bounded context, or one app's feature folder).
- These files have **one owner per milestone**; if you are not the owner, describe the change you need instead of editing them:
  - `backend/cmd/api/main.go`
  - `backend/internal/adapter/http/router.go`
  - `docs/api/openapi.yaml`
  - `backend/internal/adapter/postgres/migrations/`
- Local services: set `COMPOSE_PROJECT_NAME` to your worktree name before `make dev-up`, so containers and volumes don't clash.
- Branch from `main`, keep PRs small, and rebase on `main` before opening one.

## Model routing

Spend the strongest model where a mistake spreads or leaks; use Sonnet where a written rule or skill already holds the design.

- Defaults are set in `.claude/`: subagents without a `model` run on Sonnet (`CLAUDE_CODE_SUBAGENT_MODEL`); `tenancy-security-reviewer` runs on Opus at high effort; the other reviewers on Sonnet. Skill `model` applies only when the skill is invoked as `/name`: `/new-migration` and `/new-bounded-context` use Opus, `/new-endpoint` uses Sonnet.
- When you spawn an agent, pass `model` explicitly if the default is wrong for the task: Opus for planning or reviewing schema, RLS, auth, tenancy or cross-context design; Sonnet for implementation that follows a plan or skill; Haiku for pure lookups.
- Main session: plan a milestone on Opus (or `/model opusplan`), write the plan down, then execute on Sonnet.

## Definition of done

- `make lint test` passes, plus `make test-integration` when adapters changed. Show the output; don't just say it passed.
- Tests exist at every level the change touches.
- `docs/api/openapi.yaml` matches every endpoint added or changed.
- Management features: the web admin screen works at desktop and phone sizes (tested at 390 × 844), and the Android shell still builds.
- Any decision not covered by `docs/architecture.md` has an ADR.
- No new dependency without a one-line justification in the PR description.

## Commits and PRs

- Conventional Commits, scoped by context or app: `feat(order): add pickup handover`, `fix(web/catalogo): keep filter on reload`.
- One bounded context or one concern per PR. Use the PR template.

## Open questions: ask, don't decide

The list is in `docs/architecture.md` section 12: payments (manual or PIX), store page SEO, custom domains, and whether stores may rename statuses or build their own lists. If your task depends on one, stop and ask.
