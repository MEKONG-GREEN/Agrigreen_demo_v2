-- pf_apiclient NDC-MKG-VALVE-BILATERAL (#330; báo cáo #324 D-30): chép MỘT LẦN sổ song phương từ hệ HTX
-- (pf_coop.bilateral_pair_event, pf_coop.bilateral_record — pf 000135) sang lõi chung (pf_apiclient.bilateral_*, pf
-- 20261201030000). Đây là chỗ DUY NHẤT mã lõi đọc bảng pf_coop của sổ. Bảng cũ thu quyền ghi ở pf 20261201030002, không
-- DROP, không sửa/xóa dòng nào.
--
--   * Giữ id, cặp, Nút HTX, đối tác, hợp đồng, khóa, payload + băm, phía tác giả, kênh, khách hàng/lô, event_time,
--     actor_ref, idem_key, rule_version. Sổ mới dựng chuỗi băm riêng (fn_chain, sổ 'pf_apiclient.bilateral_*'): chép theo
--     thứ tự (pair_id, seq) của từng cặp nên seq của cặp GIỮ NGUYÊN (feed của cặp và con trỏ của MKG không đổi);
--     recorded_at = lúc chép (fn_chain chỉ nhận now()), recorded_at cũ ở origin_recorded_at (ngày của tổng kiểm).
--   * Vai chạy migration (ag_migrator) NOBYPASSRLS, bảng FORCE RLS với chính sách hai bên: đọc theo từng (tenant chủ,
--     Nút HTX) — Nút lấy từ pf_party.org và pf_coop.cooperative của tenant; ghi từng dòng với ngữ cảnh đúng phía tác giả
--     (bên b: tenant chủ + Nút; bên a: tenant đối tác) để qua WITH CHECK.
--   * ĐẾM: cuối khối so last_seq của từng chuỗi ở shared.chain_head giữa sổ cũ và sổ mới (seq liên tục từ 1 nên last_seq
--     = số dòng của chuỗi). Lệch → lỗi, giao dịch hủy. Đối soát lại bằng scripts/ndc330-bilateral-copy/count.sql.
SET LOCAL lock_timeout = '5s';

DO $$
DECLARE
  t     uuid;
  n     uuid;
  e     pf_coop.bilateral_pair_event;
  r     pf_coop.bilateral_record;
  evs   pf_coop.bilateral_pair_event[];
  recs  pf_coop.bilateral_record[];
  bad   text;
  tenants uuid[];
  nodes   uuid[];
  prev_t text := current_setting('app.tenant_id', true);
  prev_n text := current_setting('app.node_id', true);
BEGIN
  -- Danh sách đọc trọn vào mảng trước vòng lặp: thân vòng đổi app.tenant_id/app.node_id, con trỏ đang mở không được
  -- thấy ngữ cảnh đổi giữa chừng.
  tenants := ARRAY(SELECT DISTINCT tenant_id FROM shared.chain_head
                   WHERE ledger IN ('pf_coop.bilateral_pair_event', 'pf_coop.bilateral_record') ORDER BY tenant_id);
  FOREACH t IN ARRAY tenants LOOP
    PERFORM set_config('app.tenant_id', t::text, true);
    PERFORM set_config('app.node_id', '', true);
    nodes := ARRAY(SELECT o.org_ref FROM pf_party.org o WHERE o.tenant_id = t
                   UNION SELECT c.org_ref FROM pf_coop.cooperative c WHERE c.tenant_id = t
                   ORDER BY 1);
    FOREACH n IN ARRAY nodes LOOP
      PERFORM set_config('app.tenant_id', t::text, true);
      PERFORM set_config('app.node_id', n::text, true);
      evs := ARRAY(SELECT x FROM pf_coop.bilateral_pair_event x WHERE x.tenant_id = t AND x.htx_node_id = n ORDER BY x.pair_id, x.seq);
      recs := ARRAY(SELECT x FROM pf_coop.bilateral_record x WHERE x.tenant_id = t AND x.htx_node_id = n ORDER BY x.pair_id, x.seq);
      CONTINUE WHEN cardinality(evs) = 0 AND cardinality(recs) = 0;

      FOREACH e IN ARRAY evs LOOP
        IF e.author_side = 'a' THEN
          PERFORM set_config('app.tenant_id', e.counterparty_tenant_id::text, true);
          PERFORM set_config('app.node_id', '', true);
        ELSE
          PERFORM set_config('app.tenant_id', t::text, true);
          PERFORM set_config('app.node_id', n::text, true);
        END IF;
        INSERT INTO pf_apiclient.bilateral_pair_event (id, tenant_id, stream_key, pair_id, htx_node_id, counterparty_tenant_id,
            author_side, action, reason, event_time, origin_recorded_at, supersedes_id, correction_reason, actor_ref, device_id,
            idem_key, rule_version)
          VALUES (e.id, e.tenant_id, e.stream_key, e.pair_id, e.htx_node_id, e.counterparty_tenant_id, e.author_side, e.action,
            e.reason, e.event_time, e.recorded_at, e.supersedes_id, e.correction_reason, e.actor_ref, e.device_id, e.idem_key,
            e.rule_version);
      END LOOP;

      FOREACH r IN ARRAY recs LOOP
        IF r.author_side = 'a' THEN
          PERFORM set_config('app.tenant_id', r.counterparty_tenant_id::text, true);
          PERFORM set_config('app.node_id', '', true);
        ELSE
          PERFORM set_config('app.tenant_id', t::text, true);
          PERFORM set_config('app.node_id', n::text, true);
        END IF;
        INSERT INTO pf_apiclient.bilateral_record (id, tenant_id, stream_key, pair_id, htx_node_id, counterparty_tenant_id, contract,
            contract_version, record_ref, business_key, payload, payload_sha256, author_side, channel, client_id, batch_id,
            item_index, event_time, origin_recorded_at, supersedes_id, correction_reason, actor_ref, device_id, idem_key,
            rule_version)
          VALUES (r.id, r.tenant_id, r.stream_key, r.pair_id, r.htx_node_id, r.counterparty_tenant_id, r.contract,
            r.contract_version, r.record_ref, r.business_key, r.payload, r.payload_sha256, r.author_side, r.channel, r.client_id,
            r.batch_id, r.item_index, r.event_time, r.recorded_at, r.supersedes_id, r.correction_reason, r.actor_ref,
            r.device_id, r.idem_key, r.rule_version);
      END LOOP;
    END LOOP;
  END LOOP;

  SELECT string_agg(format('%s %s %s: %s → %s', o.ledger, o.tenant_id, o.stream_key, o.last_seq, coalesce(d.last_seq, 0)), '; '
                    ORDER BY o.ledger, o.tenant_id, o.stream_key)
    INTO bad
    FROM shared.chain_head o
    LEFT JOIN shared.chain_head d
      ON d.ledger = replace(o.ledger, 'pf_coop.', 'pf_apiclient.') AND d.tenant_id = o.tenant_id AND d.stream_key = o.stream_key
   WHERE o.ledger IN ('pf_coop.bilateral_pair_event', 'pf_coop.bilateral_record')
     AND coalesce(d.last_seq, 0) <> o.last_seq;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'chép sổ song phương sang lõi lệch số bản ghi (last_seq cũ → mới): %', bad;
  END IF;

  PERFORM set_config('app.tenant_id', coalesce(prev_t, ''), true);
  PERFORM set_config('app.node_id', coalesce(prev_n, ''), true);
END $$;
