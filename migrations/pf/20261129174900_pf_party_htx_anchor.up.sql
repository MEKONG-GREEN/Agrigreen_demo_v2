-- pf_party NDC-ANCHOR-SERVICE (#316; ADR-0052; ADR-0061 bổ sung 30/11/2026): SỔ ĐỊNH DANH HTX THEO MÃ SỐ THUẾ Ở LÕI CHUNG.
--
-- Sổ neo HTX chuyển từ hệ HTX (pf_coop.htx_anchor*, pf 20261013091454) về lõi chung pf/party: App KN và App HTX là hai
-- hệ riêng, chỉ trao đổi qua lõi (lập neo tạm, tra MST, nhận quyền). Cùng cột, ràng buộc và quy tắc với bảng cũ:
--   htx_anchor_event          SỔ của neo, chuỗi 'anchor:<anchor_id>' (provisional_created, legacy_backfilled,
--                             mst_attached, claimed — details của claimed = vết kiểm toán nhận quyền).
--   htx_anchor                bảng chiếu cập nhật cùng giao dịch: anchor_key, mst duy nhất trong tenant.
--   htx_anchor_alias          Nút → neo, chỉ ghi thêm; một Nút thuộc tối đa một neo.
--   htx_anchor_claim          một dòng mỗi neo đã nhận quyền, chỉ ghi thêm (khóa chính = một lần nhận quyền mỗi neo).
--   htx_anchor_connector_call vết kiểm toán MỖI lời gọi của tài khoản dịch vụ các hệ (kn_anchor_sync, htx_anchor_sync)
--                             vào /v1/connector/htx-anchors: thao tác, kết cục hoặc mã problem, MST, neo, người gọi, khóa.
-- Dữ liệu cũ chép một lần ở pf 20261129174901; bảng cũ chuyển chỉ đọc ở pf 20261129174903. Hệ HTX đọc trạng thái xác
-- nhận qua view công bố pf_party_pub.v1_htx_anchor_aliases (pf 20261129174902), không đọc bảng này.
-- RLS p_tenant; không UPDATE/DELETE trên sổ, bí danh, khóa nhận quyền, vết kiểm toán. Không PII.

SET LOCAL lock_timeout = '5s';

CREATE TABLE pf_party.htx_anchor_event (
  id                  uuid        NOT NULL,
  tenant_id           uuid        NOT NULL,
  stream_key          text        NOT NULL,
  seq                 bigint      NOT NULL,
  anchor_id           uuid        NOT NULL,
  action              text        NOT NULL CHECK (action IN ('provisional_created', 'legacy_backfilled', 'mst_attached', 'claimed')),
  anchor_key          text        NOT NULL CHECK (anchor_key ~ '^([0-9]{10}(-[0-9]{3})?|TMP-[0-9A-F]{12})$'),
  mst                 text        NULL CHECK (mst IS NULL OR mst ~ '^[0-9]{10}(-(00[1-9]|0[1-9][0-9]|[1-9][0-9]{2}))?$'),
  created_by_kind     text        NOT NULL CHECK (created_by_kind IN ('kn', 'mkg')),
  provisional_org_ref uuid        NOT NULL,
  org_ref             uuid        NOT NULL,
  htx_account_ref     uuid        NULL,
  verification_ref    text        NULL CHECK (verification_ref IS NULL OR char_length(verification_ref) BETWEEN 3 AND 200),
  agreement_ref       text        NULL CHECK (agreement_ref IS NULL OR char_length(agreement_ref) BETWEEN 3 AND 200),
  details             jsonb       NULL CHECK (details IS NULL OR jsonb_typeof(details) = 'object'),
  event_time          timestamptz NOT NULL,
  recorded_at         timestamptz NOT NULL DEFAULT now(),
  supersedes_id       uuid        NULL,
  correction_reason   text        NULL,
  actor_ref           uuid        NOT NULL,
  device_id           text        NULL,
  idem_key            text        NOT NULL,
  rule_version        text        NOT NULL,
  prev_hash           bytea       NOT NULL,
  row_hash            bytea       NOT NULL,
  PRIMARY KEY (id, recorded_at),
  CHECK ((supersedes_id IS NULL) = (correction_reason IS NULL)),
  CONSTRAINT htx_anchor_event_stream CHECK (stream_key = 'anchor:' || anchor_id::text),
  CHECK (action <> 'mst_attached' OR mst IS NOT NULL),
  CHECK (action <> 'claimed' OR (mst IS NOT NULL AND htx_account_ref IS NOT NULL AND verification_ref IS NOT NULL AND details IS NOT NULL))
) PARTITION BY RANGE (recorded_at);
CREATE INDEX htx_anchor_event_anchor ON pf_party.htx_anchor_event (tenant_id, anchor_id, seq);
SELECT shared.apply_ledger('pf_party.htx_anchor_event', 'pf_party.htx_anchor_event');

CREATE TABLE pf_party.htx_anchor (
  tenant_id           uuid        NOT NULL,
  anchor_id           uuid        NOT NULL,
  anchor_key          text        NOT NULL,
  mst                 text        NULL,
  status              text        NOT NULL CHECK (status IN ('provisional', 'claimed')),
  created_by_kind     text        NOT NULL CHECK (created_by_kind IN ('kn', 'mkg')),
  created_by          uuid        NOT NULL,
  provisional_org_ref uuid        NOT NULL,
  org_ref             uuid        NOT NULL,
  htx_account_ref     uuid        NULL,
  agreement_ref       text        NULL,
  claimed_at          timestamptz NULL,
  claimed_by          uuid        NULL,
  last_event_id       uuid        NOT NULL,
  last_seq            bigint      NOT NULL,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, anchor_id),
  UNIQUE (tenant_id, anchor_key),
  UNIQUE (tenant_id, mst),
  UNIQUE (tenant_id, provisional_org_ref),
  CHECK (status <> 'claimed' OR (mst IS NOT NULL AND htx_account_ref IS NOT NULL AND claimed_at IS NOT NULL AND claimed_by IS NOT NULL)),
  CHECK (mst IS NULL OR anchor_key = mst)
);
CREATE INDEX htx_anchor_org ON pf_party.htx_anchor (tenant_id, org_ref);
CREATE INDEX htx_anchor_status ON pf_party.htx_anchor (tenant_id, status, anchor_id);
SELECT shared.apply_tenant_rls('pf_party.htx_anchor');

CREATE TABLE pf_party.htx_anchor_alias (
  tenant_id  uuid        NOT NULL,
  org_ref    uuid        NOT NULL,
  anchor_id  uuid        NOT NULL,
  role       text        NOT NULL CHECK (role IN ('provisional', 'claimed')),
  event_id   uuid        NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, org_ref),
  FOREIGN KEY (tenant_id, anchor_id) REFERENCES pf_party.htx_anchor (tenant_id, anchor_id)
);
CREATE INDEX htx_anchor_alias_anchor ON pf_party.htx_anchor_alias (tenant_id, anchor_id);
SELECT shared.apply_tenant_rls('pf_party.htx_anchor_alias');

CREATE TABLE pf_party.htx_anchor_claim (
  tenant_id  uuid        NOT NULL,
  anchor_id  uuid        NOT NULL,
  event_id   uuid        NOT NULL,
  org_ref    uuid        NOT NULL,
  claimed_at timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, anchor_id),
  FOREIGN KEY (tenant_id, anchor_id) REFERENCES pf_party.htx_anchor (tenant_id, anchor_id)
);
SELECT shared.apply_tenant_rls('pf_party.htx_anchor_claim');

CREATE TABLE pf_party.htx_anchor_connector_call (
  tenant_id  uuid        NOT NULL,
  id         uuid        NOT NULL,
  operation  text        NOT NULL CHECK (operation IN ('create', 'lookup', 'claim')),
  outcome    text        NOT NULL CHECK (outcome ~ '^[a-z][a-z0-9_.]{1,99}$'),
  mst        text        NULL CHECK (mst IS NULL OR mst ~ '^[0-9]{10}(-[0-9]{3})?$'),
  anchor_id  uuid        NULL,
  actor_ref  uuid        NOT NULL,
  idem_key   text        NULL CHECK (idem_key IS NULL OR char_length(idem_key) BETWEEN 1 AND 255),
  called_at  timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, id)
);
CREATE INDEX htx_anchor_connector_call_time ON pf_party.htx_anchor_connector_call (tenant_id, called_at DESC);
SELECT shared.apply_tenant_rls('pf_party.htx_anchor_connector_call');

CREATE TRIGGER trg_no_update BEFORE UPDATE ON pf_party.htx_anchor_connector_call
  FOR EACH ROW EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_delete BEFORE DELETE ON pf_party.htx_anchor_connector_call
  FOR EACH ROW EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_truncate BEFORE TRUNCATE ON pf_party.htx_anchor_connector_call
  FOR EACH STATEMENT EXECUTE FUNCTION shared.fn_immutable();

REVOKE ALL ON pf_party.htx_anchor_event, pf_party.htx_anchor, pf_party.htx_anchor_alias, pf_party.htx_anchor_claim,
  pf_party.htx_anchor_connector_call FROM PUBLIC;
GRANT SELECT, INSERT ON pf_party.htx_anchor_event, pf_party.htx_anchor_alias, pf_party.htx_anchor_claim,
  pf_party.htx_anchor_connector_call TO r_party;
GRANT SELECT, INSERT, UPDATE ON pf_party.htx_anchor TO r_party;
