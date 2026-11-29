-- pf_party NDC-ANCHOR-SERVICE (#316; ADR-0061 bổ sung 30/11/2026): chép MỘT LẦN sổ neo HTX từ hệ HTX (pf_coop.htx_anchor*,
-- pf 20261013091454) sang lõi chung (pf_party.htx_anchor*, pf 20261129174900). Đây là chỗ DUY NHẤT mã lõi đọc bảng pf_coop.
-- Bảng cũ chuyển chỉ đọc ở pf 20261129174903, không DROP, không sửa/xóa dòng nào.
--
--   * Sổ: giữ id, anchor_id, action, MST, Nút, tài khoản HTX, chứng cứ, details, event_time, actor_ref, idem_key,
--     rule_version. Sổ mới dựng chuỗi băm riêng (fn_chain, sổ 'pf_party.htx_anchor_event'): chép theo thứ tự seq của từng
--     chuỗi nên seq giữ nguyên; recorded_at = lúc chép (fn_chain chỉ nhận now() — thời điểm nghiệp vụ ở event_time).
--   * Bảng chiếu, bí danh, khóa nhận quyền: chép nguyên cột (last_event_id/last_seq trỏ đúng dòng sổ đã chép).
-- Vai chạy migration (ag_migrator) NOBYPASSRLS, mọi bảng FORCE RLS: chép theo từng tenant (đặt app.tenant_id); danh sách
-- tenant lấy từ đầu chuỗi của sổ cũ (shared.chain_head — tenant có neo luôn có sổ). Chạy lại được (bỏ qua dòng đã có).
-- Đếm trước–sau: scripts/ndc316-anchor-copy/count.sql.
SET LOCAL lock_timeout = '5s';

DO $$
DECLARE
  t uuid;
  prev text := current_setting('app.tenant_id', true);
BEGIN
  FOR t IN SELECT DISTINCT tenant_id FROM shared.chain_head WHERE ledger = 'pf_coop.htx_anchor_event' ORDER BY tenant_id LOOP
    PERFORM set_config('app.tenant_id', t::text, true);

    INSERT INTO pf_party.htx_anchor_event (id, tenant_id, stream_key, anchor_id, action, anchor_key, mst, created_by_kind,
        provisional_org_ref, org_ref, htx_account_ref, verification_ref, agreement_ref, details, event_time, supersedes_id,
        correction_reason, actor_ref, device_id, idem_key, rule_version)
      SELECT e.id, e.tenant_id, e.stream_key, e.anchor_id, e.action, e.anchor_key, e.mst, e.created_by_kind,
        e.provisional_org_ref, e.org_ref, e.htx_account_ref, e.verification_ref, e.agreement_ref, e.details, e.event_time,
        e.supersedes_id, e.correction_reason, e.actor_ref, e.device_id, e.idem_key, e.rule_version
      FROM pf_coop.htx_anchor_event e
      WHERE e.tenant_id = t
        AND NOT EXISTS (SELECT 1 FROM pf_party.htx_anchor_event n WHERE n.tenant_id = e.tenant_id AND n.id = e.id)
      ORDER BY e.anchor_id, e.seq;

    INSERT INTO pf_party.htx_anchor (tenant_id, anchor_id, anchor_key, mst, status, created_by_kind, created_by,
        provisional_org_ref, org_ref, htx_account_ref, agreement_ref, claimed_at, claimed_by, last_event_id, last_seq,
        created_at, updated_at)
      SELECT a.tenant_id, a.anchor_id, a.anchor_key, a.mst, a.status, a.created_by_kind, a.created_by,
        a.provisional_org_ref, a.org_ref, a.htx_account_ref, a.agreement_ref, a.claimed_at, a.claimed_by, a.last_event_id,
        a.last_seq, a.created_at, a.updated_at
      FROM pf_coop.htx_anchor a
      WHERE a.tenant_id = t
        AND NOT EXISTS (SELECT 1 FROM pf_party.htx_anchor n WHERE n.tenant_id = a.tenant_id AND n.anchor_id = a.anchor_id)
      ORDER BY a.anchor_id;

    INSERT INTO pf_party.htx_anchor_alias (tenant_id, org_ref, anchor_id, role, event_id, created_at)
      SELECT al.tenant_id, al.org_ref, al.anchor_id, al.role, al.event_id, al.created_at
      FROM pf_coop.htx_anchor_alias al
      WHERE al.tenant_id = t
        AND NOT EXISTS (SELECT 1 FROM pf_party.htx_anchor_alias n WHERE n.tenant_id = al.tenant_id AND n.org_ref = al.org_ref)
      ORDER BY al.org_ref;

    INSERT INTO pf_party.htx_anchor_claim (tenant_id, anchor_id, event_id, org_ref, claimed_at)
      SELECT c.tenant_id, c.anchor_id, c.event_id, c.org_ref, c.claimed_at
      FROM pf_coop.htx_anchor_claim c
      WHERE c.tenant_id = t
        AND NOT EXISTS (SELECT 1 FROM pf_party.htx_anchor_claim n WHERE n.tenant_id = c.tenant_id AND n.anchor_id = c.anchor_id)
      ORDER BY c.anchor_id;
  END LOOP;
  PERFORM set_config('app.tenant_id', coalesce(prev, ''), true);
END $$;
