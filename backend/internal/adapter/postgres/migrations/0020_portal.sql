-- Milestone 7: the niche templates and each store's page settings (ADR 0033;
-- docs/plans/m7-code-design.md section 2.1).
--
-- templates is global, not tenant-scoped, like status_workflows: every store
-- reads the same four, and encomendo_app may only read them. A template is
-- data: its words, the categories and the "Serve em" field it seeds, and the
-- status list it suggests (domain/portal ParseTemplate reads data). The seed
-- rows below equal backend/internal/domain/portal/testdata/*.json, and an
-- integration test keeps them equal. A store's template is tenants.niche.
--
-- storefronts holds one row per store, made on the first portal write; no
-- row means "unpublished, Genérico". The store page reads it (tenant_read),
-- only staff write it, and nothing deletes it. It is audited, since it holds
-- the PIX key. Clients read the logo and the pickup address only through
-- the client views of 0021, never this table. 0021 also fences the store
-- page scope off every write here.

-- +goose Up
CREATE TABLE templates (
    key      text  PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9_]{1,62}$'),
    name     text  NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    position int   NOT NULL UNIQUE CHECK (position >= 1),
    data     jsonb NOT NULL CHECK (jsonb_typeof(data) = 'object')
);

INSERT INTO templates (key, name, position, data) VALUES
    ('generico', 'Genérico', 1, '{
  "words": {"item": "item", "items": "Itens", "assembly": "Montagem", "fits": null, "fits_question": null},
  "categories": ["Produtos", "Acessórios", "Kits"],
  "field": null,
  "suggested_workflow": "encomenda_montagem"
}'),
    ('motos', 'Motos', 2, '{
  "words": {"item": "peça", "items": "Peças", "assembly": "Montagem", "fits": "Moto", "fits_question": "Qual a sua moto?"},
  "categories": ["Motor", "Freios", "Suspensão", "Transmissão", "Elétrica", "Acabamento", "Acessórios"],
  "field": {"name": "Moto", "values": ["CG 160", "CB 300F", "XRE 300", "Fazer 250", "MT-03", "Biz 125", "Pop 110i", "NXR 160 Bros"]},
  "suggested_workflow": "encomenda_montagem"
}'),
    ('solar', 'Energia solar', 3, '{
  "words": {"item": "módulo", "items": "Módulos", "assembly": "Instalação", "fits": "Telhado", "fits_question": "Qual o seu telhado?"},
  "categories": ["Painéis solares", "Inversores", "Estruturas de fixação", "Cabos e conectores", "Proteção elétrica", "Baterias"],
  "field": {"name": "Telhado", "values": ["Cerâmico", "Fibrocimento", "Metálico", "Laje", "Solo"]},
  "suggested_workflow": "orcamento_primeiro"
}'),
    ('moveis', 'Móveis planejados', 4, '{
  "words": {"item": "módulo", "items": "Módulos", "assembly": "Montagem", "fits": "Ambiente", "fits_question": "Qual o ambiente?"},
  "categories": ["Armários", "Gavetas", "Prateleiras", "Bancadas", "Portas", "Ferragens"],
  "field": {"name": "Ambiente", "values": ["Cozinha", "Quarto", "Sala", "Banheiro", "Escritório", "Área de serviço"]},
  "suggested_workflow": "orcamento_primeiro"
}');

GRANT SELECT ON templates TO encomendo_app;

-- Nothing set tenants.niche before milestone 7, so every row is null and
-- the key holds.
ALTER TABLE tenants ADD CONSTRAINT tenants_niche_fk FOREIGN KEY (niche) REFERENCES templates (key);

CREATE TABLE storefronts (
    tenant_id           uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    -- One of the ten palette keys (domain/portal Colours).
    colour              text        NOT NULL DEFAULT 'grafite' CHECK (colour IN
        ('grafite', 'azul', 'verde', 'vinho', 'laranja', 'petroleo', 'roxo', 'marrom', 'oliva', 'indigo')),
    -- The object keys the API issues, t/{tenant}/portal/{logo|cover}/{photo
    -- id} (domain/portal PortalPhotoKey): held to this store's own folder,
    -- so no row can point at another store's object (as photos, 0008).
    logo_key            text        CHECK (logo_key ~ ('^t/' || tenant_id || '/portal/logo/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$')),
    cover_key           text        CHECK (cover_key ~ ('^t/' || tenant_id || '/portal/cover/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$')),
    sections            jsonb       NOT NULL DEFAULT '{"kits": true, "build": true, "tracking": true}'
        CHECK (jsonb_typeof(sections) = 'object'),
    -- The "Serve em" field the store page filters by; none when it goes.
    filter_attribute_id uuid,
    info                jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(info) = 'object'),
    pix_kind            text        CHECK (pix_kind IN ('cpf', 'cnpj', 'email', 'phone', 'random')),
    pix_value           text        CHECK (char_length(pix_value) BETWEEN 1 AND 77),
    pix_receiver        text        CHECK (char_length(pix_receiver) BETWEEN 1 AND 60),
    published_at        timestamptz,
    version             int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, filter_attribute_id) REFERENCES attributes (tenant_id, id)
        ON DELETE SET NULL (filter_attribute_id),
    CHECK ((pix_kind IS NULL) = (pix_value IS NULL)),
    CHECK (pix_receiver IS NULL OR pix_kind IS NOT NULL)
);

ALTER TABLE storefronts ENABLE ROW LEVEL SECURITY;
ALTER TABLE storefronts FORCE ROW LEVEL SECURITY;
-- The store page reads its store's row; the 0021 fence leaves it reads only.
CREATE POLICY tenant_read ON storefronts FOR SELECT
    USING (tenant_id = current_tenant_id());
CREATE POLICY staff_insert ON storefronts FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
CREATE POLICY staff_update ON storefronts FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

CREATE TRIGGER storefronts_audit AFTER INSERT OR UPDATE OR DELETE ON storefronts
    FOR EACH ROW EXECUTE FUNCTION audit_row();

-- No DELETE: a store keeps its row; unpublishing clears published_at.
GRANT SELECT, INSERT ON storefronts TO encomendo_app;
GRANT UPDATE (colour, logo_key, cover_key, sections, filter_attribute_id, info, pix_kind, pix_value,
    pix_receiver, published_at, version, updated_at) ON storefronts TO encomendo_app;

-- +goose Down
DROP TABLE storefronts;
ALTER TABLE tenants DROP CONSTRAINT tenants_niche_fk;
DROP TABLE templates;
