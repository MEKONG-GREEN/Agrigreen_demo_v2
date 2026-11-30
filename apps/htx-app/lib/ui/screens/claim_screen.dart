import 'package:agrigreen_mobile/ui/theme.dart';
import 'package:agrigreen_mobile/ui/widgets/common.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../application/claim_service.dart';
import '../providers.dart';

// Không tự thử lại: mất mạng → báo ngay "cần có mạng" (thao tác trực tuyến).
final _claimProvider = FutureProvider.autoDispose<ClaimState>(
  (ref) => servicesOf(ref).claim.load(),
  retry: (_, _) => null,
);

/// Nhận quyền HTX & chia sẻ dữ liệu (#318, ADR-0061 mục 2 bước 2, 4, 6): quản lý
/// HTX nhận quyền neo HTX tạm do App Khuyến nông lập theo mã số thuế, ký thỏa
/// thuận chia sẻ (nhóm 1–2 chọn sẵn, nhóm 3 tích riêng), xem và thu hồi cấp
/// quyền. Cần mạng.
class ClaimScreen extends ConsumerStatefulWidget {
  const ClaimScreen({super.key});

  @override
  ConsumerState<ClaimScreen> createState() => _ClaimScreenState();
}

class _ClaimScreenState extends ConsumerState<ClaimScreen> {
  final _mst = TextEditingController();
  bool _sign = false;
  Set<String>? _groups;
  bool _busy = false;

  @override
  void dispose() {
    _mst.dispose();
    super.dispose();
  }

  Future<void> _run(Future<void> Function() f, String done) async {
    setState(() => _busy = true);
    try {
      await f();
      ref.invalidate(_claimProvider);
      if (mounted) showMessage(context, done);
    } on ClaimException catch (e) {
      if (mounted) showMessage(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _revoke(ClaimGrant g) async {
    var reason = '';
    final ok = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Thu hồi chia sẻ dữ liệu'),
        content: TextField(
          key: const ValueKey('revoke-reason'),
          onChanged: (v) => reason = v,
          decoration: const InputDecoration(labelText: 'Lý do thu hồi'),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c, false),
            child: const Text('Hủy'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('Thu hồi'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _run(
      () => ref.services.claim.revoke(g.grantId, reason),
      'Đã thu hồi chia sẻ dữ liệu.',
    );
  }

  List<Widget> _form(ClaimState st) {
    final groups = _groups ??= {
      for (final t in st.template)
        if (t.isDefault) t.fieldGroup,
    };
    final grantee = st.granteeLabel ?? '';
    return [
      const SizedBox(height: 8),
      TextField(
        key: const ValueKey('claim-mst'),
        controller: _mst,
        keyboardType: TextInputType.number,
        decoration: const InputDecoration(labelText: 'Mã số thuế của HTX'),
      ),
      if (st.offered) ...[
        const SizedBox(height: 12),
        Text(
          'Thỏa thuận chia sẻ dữ liệu với $grantee',
          style: const TextStyle(fontWeight: FontWeight.bold),
        ),
        Text(
          'Không ký: $grantee chỉ thấy định danh (mã số thuế, mã neo, xã, '
          'trạng thái xác nhận). Ký: chỉ các nhóm được chọn, chỉ đọc, ghi nguồn '
          '“do HTX khai”; HTX thu hồi được bất kỳ lúc nào.',
          style: const TextStyle(color: AgColors.mute),
        ),
        CheckboxListTile(
          key: const ValueKey('claim-sign'),
          value: _sign,
          title: Text('Tôi đồng ý ký thỏa thuận chia sẻ với $grantee'),
          onChanged: (v) => setState(() => _sign = v ?? false),
        ),
        for (final t in st.template)
          CheckboxListTile(
            key: ValueKey('claim-group-${t.fieldGroup}'),
            value: groups.contains(t.fieldGroup),
            title: Text(
              'Nhóm ${t.group} — ${claimGroupLabels[t.fieldGroup] ?? t.fieldGroup}'
              '${t.isDefault ? '' : ' (tích riêng)'}',
            ),
            subtitle: Text(t.label),
            onChanged: _sign
                ? (v) => setState(
                    () => v == true
                        ? groups.add(t.fieldGroup)
                        : groups.remove(t.fieldGroup),
                  )
                : null,
          ),
      ],
      const SizedBox(height: 8),
      FilledButton(
        key: const ValueKey('claim-submit'),
        onPressed: _busy
            ? null
            : () => _run(
                () => ref.services.claim.claim(
                  mst: _mst.text,
                  sign: st.offered && _sign,
                  groups: [
                    for (final t in st.template)
                      if (groups.contains(t.fieldGroup)) t.fieldGroup,
                  ],
                ),
                'Đã nhận quyền HTX.',
              ),
        child: Text(
          st.offered && _sign ? 'Nhận quyền và ký thỏa thuận' : 'Nhận quyền',
        ),
      ),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final st = ref.watch(_claimProvider);
    return Scaffold(
      appBar: AppBar(title: const Text('Nhận quyền & chia sẻ dữ liệu')),
      body: ListView(
        padding: const EdgeInsets.all(12),
        children: st.when(
          loading: () => const [
            Padding(
              padding: EdgeInsets.all(24),
              child: Center(child: CircularProgressIndicator()),
            ),
          ],
          error: (e, _) => [
            Card(
              child: ListTile(
                leading: const Icon(Icons.wifi_off, color: AgColors.amber),
                title: Text(e is ClaimException ? e.message : 'Lỗi: $e'),
              ),
            ),
          ],
          data: (d) => [
            Card(
              child: ListTile(
                leading: Icon(
                  d.claimed ? Icons.verified : Icons.pending_outlined,
                  color: d.claimed ? AgColors.g700 : AgColors.amber,
                ),
                title: Text('Mã neo ${d.anchorKey}'),
                subtitle: Text(
                  '${d.confirmationLabel} · lập bởi '
                  '${d.createdBy == 'kn' ? 'App Khuyến nông' : 'Mekong Green'}',
                ),
              ),
            ),
            if (!d.claimed) ..._form(d),
            const SizedBox(height: 16),
            const Text(
              'Cấp quyền chia sẻ dữ liệu',
              style: TextStyle(fontWeight: FontWeight.bold),
            ),
            if (d.grants.isEmpty) const Text('Chưa chia sẻ dữ liệu nào.'),
            for (final g in d.grants)
              Card(
                child: ListTile(
                  title: Text(g.agreementRef),
                  subtitle: Text(
                    '${g.fieldGroups.map((x) => claimGroupLabels[x] ?? x).join(', ')}\n'
                    '${g.active ? 'Đang chia sẻ' : 'Đã thu hồi'}'
                    '${g.revokeReason == null ? '' : ': ${g.revokeReason}'}',
                  ),
                  isThreeLine: true,
                  trailing: g.active
                      ? OutlinedButton(
                          key: ValueKey('revoke-${g.grantId}'),
                          onPressed: _busy ? null : () => _revoke(g),
                          child: const Text('Thu hồi'),
                        )
                      : null,
                ),
              ),
          ],
        ),
      ),
    );
  }
}
