import { useEffect, useState } from 'react';
import {
  BarChart3,
  RefreshCw,
  X,
  Trash2,
  RotateCcw,
  FolderOpen,
  AlarmClock,
  ShieldAlert,
  Play,
  Layers,
  CheckCircle2,
  Database,
  Server,
  Pencil,
  Copy,
  History,
  Plus,
} from 'lucide-react';
import {
  api,
  type RecycledAccountDTO,
  type WakeupConfigDTO,
  type TokenUsageSummaryDTO,
  type AntigravityDesktopSettingsDTO,
  type CodexProviderDTO,
  type WakeupHistoryDTO,
  type SwitchHistoryEntryDTO,
} from '../api';
import { PromptDialog } from './ConfirmDialog';
import { useI18n } from '../utils/i18n';

export type ProviderSubTab =
  | 'overview'
  | 'usage'
  | 'instances'
  | 'wakeup'
  | 'verification'
  | 'providers'
  | 'sessions'
  | 'quota-history';
export type UsageRangePreset = 'today' | '7d' | '30d' | 'month' | 'all';

export function formatTokensShort(n: number): string {
  if (!n || n <= 0) return '0';
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

export function formatCacheRate(rate: number): string {
  if (!rate || rate <= 0) return '0,0%';
  return `${rate.toFixed(1).replace('.', ',')}%`;
}

export function TokenSummaryStrip({
  platform,
  onOpenDetail,
  language: _language = 'vi',
}: {
  platform: 'antigravity' | 'codex';
  onOpenDetail: () => void;
  language?: string;
}) {
  const { tr, lang } = useI18n();
  const [range, setRange] = useState<UsageRangePreset>('30d');
  const [data, setData] = useState<TokenUsageSummaryDTO | null>(null);
  const [loading, setLoading] = useState(false);

  const load = async (r: UsageRangePreset) => {
    const started = Date.now();
    setLoading(true);
    try {
      const res = await api.getTokenUsage(platform, r);
      setData(res);
    } catch {
      // ignore transient error
    } finally {
      const wait = Math.max(0, 600 - (Date.now() - started));
      window.setTimeout(() => setLoading(false), wait);
    }
  };

  useEffect(() => {
    void load(range);
  }, [platform, range]);

  return (
    <div className="switchacc-usage-strip">
      <div className="switchacc-usage-strip-left">
        <span className="switchacc-usage-strip-title">
          <BarChart3 size={14} />
          <span>{tr('Token cục bộ', 'Local Tokens', '本地 Token')}</span>
        </span>
        <div className="switchacc-range-pills">
          {(
            [
              ['today', tr('Hôm nay', 'Today', '今天')],
              ['7d', tr('7 ngày qua', 'Last 7d', '近 7 天')],
              ['30d', tr('30 ngày qua', 'Last 30d', '近 30 天')],
              ['month', tr('Tháng này', 'This Month', '本月')],
              ['all', tr('Tất cả', 'All', '全部')],
            ] as const
          ).map(([k, lbl]) => (
            <button
              key={k}
              type="button"
              className={`switchacc-range-pill${range === k ? ' active' : ''}`}
              onClick={() => setRange(k)}
            >
              {lbl}
            </button>
          ))}
        </div>
      </div>

      <div className="switchacc-usage-metrics">
        <div className="switchacc-metric">
          <span>{tr('Đầu vào', 'Input', '输入')}</span>
          <strong>{data ? formatTokensShort(data.inputTokens) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{tr('Suy luận', 'Reasoning', '推理')}</span>
          <strong>{data ? formatTokensShort(data.reasoningTokens) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{tr('Đầu ra', 'Output', '输出')}</span>
          <strong>{data ? formatTokensShort(data.outputTokens) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{tr('Bộ đệm', 'Cache', '缓存')}</span>
          <strong>{data ? formatTokensShort(data.cacheTotal) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{tr('Tỷ lệ trúng bộ nhớ đệm', 'Cache Hit', '缓存命中率')}</span>
          <strong>{data ? (lang === 'vi' ? formatCacheRate(data.cacheHitRate) : `${(data.cacheHitRate || 0).toFixed(1)}%`) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{tr('Tổng cộng', 'Total', '总计')}</span>
          <strong style={{ color: 'var(--text-info)' }}>
            {data ? formatTokensShort(data.totalTokens) : '-'}
          </strong>
        </div>
        <div className="switchacc-metric">
          <span>{tr('Lượt', 'Turns', '轮次')}</span>
          <strong>{data ? data.turns.toLocaleString('en-US') : '-'}</strong>
        </div>
      </div>

      <div className="switchacc-usage-strip-actions">
        <button
          type="button"
          className="btn btn-secondary icon-only"
          onClick={() => void load(range)}
          disabled={loading}
          title={tr('Quét lại token cục bộ', 'Rescan local tokens', '重新扫描本地 Token')}
        >
          <RefreshCw size={14} className={loading ? 'loading-spinner' : ''} />
        </button>
        <button type="button" className="btn btn-secondary btn-sm" onClick={onOpenDetail}>
          <BarChart3 size={13} />
          <span>{tr('Chi tiết', 'Details', '详情')}</span>
        </button>
      </div>
    </div>
  );
}

export function AntigravityCommonSettingsStrip({
  onDismiss,
  onToast,
}: {
  onDismiss: () => void;
  onToast: (msg: string) => void;
}) {
  const { tr } = useI18n();
  const [cfg, setCfg] = useState<AntigravityDesktopSettingsDTO>({
    antigravity_desktop_chinese_enabled: false,
    antigravity_desktop_layout: 'software_engineering',
    antigravity_desktop_permission: 'auto',
    antigravity_desktop_quota_capsule_enabled: true,
  });

  useEffect(() => {
    void api.getDesktopSettings().then(setCfg).catch(() => undefined);
  }, []);

  const update = async (patch: Partial<AntigravityDesktopSettingsDTO> & { restoreDefaults?: boolean }) => {
    try {
      const next = await api.updateDesktopSettings(patch);
      setCfg(next);
      if (patch.restoreDefaults) {
        onToast(
          tr(
            'Đã khôi phục mặc định của ứng dụng Antigravity',
            'Restored Antigravity app defaults',
            '已恢复 Antigravity 应用默认设置',
          ),
        );
      }
    } catch (e: any) {
      onToast(
        tr(
          `Lưu cấu hình thất bại: ${e?.message || e}`,
          `Failed to save settings: ${e?.message || e}`,
          `保存配置失败：${e?.message || e}`,
        ),
      );
    }
  };

  return (
    <div className="switchacc-quick-settings">
      <div className="switchacc-qs-field">
        <label>{tr('Ngôn ngữ giao diện máy tính', 'Desktop UI Language', '桌面端界面语言')}</label>
        <select
          className="switchacc-toolbar-select"
          style={{ maxWidth: 'none', width: '100%' }}
          value={cfg.antigravity_desktop_chinese_enabled ? 'zh-CN' : 'en'}
          onChange={(e) => void update({ antigravity_desktop_chinese_enabled: e.target.value === 'zh-CN' })}
        >
          <option value="en">{tr('Tiếng Anh', 'English', '英语')}</option>
          <option value="zh-CN">{tr('Tiếng Trung', 'Chinese', '中文')}</option>
        </select>
      </div>

      <div className="switchacc-qs-field">
        <label>{tr('Bố cục', 'Layout', '布局')}</label>
        <select
          className="switchacc-toolbar-select"
          style={{ maxWidth: 'none', width: '100%' }}
          value={cfg.antigravity_desktop_layout}
          onChange={(e) =>
            void update({
              antigravity_desktop_layout: e.target.value as AntigravityDesktopSettingsDTO['antigravity_desktop_layout'],
            })
          }
        >
          <option value="software_engineering">{tr('Kỹ thuật phần mềm', 'Software Engineering', '软件工程')}</option>
          <option value="knowledge_work">{tr('Công việc tri thức', 'Knowledge Work', '知识工作')}</option>
        </select>
      </div>

      <div className="switchacc-qs-field">
        <label>{tr('Quyền cục bộ mặc định', 'Default Local Permission', '默认本地权限')}</label>
        <select
          className="switchacc-toolbar-select"
          style={{ maxWidth: 'none', width: '100%' }}
          value={cfg.antigravity_desktop_permission}
          onChange={(e) =>
            void update({
              antigravity_desktop_permission: e.target.value as AntigravityDesktopSettingsDTO['antigravity_desktop_permission'],
            })
          }
        >
          <option value="request_review">{tr('Yêu cầu xem xét', 'Request Review', '请求审核')}</option>
          <option value="default">{tr('Mặc định', 'Default', '默认')}</option>
          <option value="auto">{tr('Tự động', 'Auto', '自动')}</option>
          <option value="turbo">Turbo</option>
        </select>
      </div>

      <div className="switchacc-qs-field">
        <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <span>{tr('Chỉ báo hạn mức', 'Quota Capsule', '配额指示器')}</span>
          <span className="switchacc-gw-chip" style={{ fontSize: 10, padding: '1px 6px' }}>
            {tr('Đề xuất', 'Recommended', '推荐')}
          </span>
        </label>
        <select
          className="switchacc-toolbar-select"
          style={{ maxWidth: 'none', width: '100%' }}
          value={cfg.antigravity_desktop_quota_capsule_enabled ? 'enabled' : 'disabled'}
          onChange={(e) =>
            void update({ antigravity_desktop_quota_capsule_enabled: e.target.value === 'enabled' })
          }
        >
          <option value="enabled">{tr('Đã bật', 'Enabled', '已启用')}</option>
          <option value="disabled">{tr('Đã tắt', 'Disabled', '已禁用')}</option>
        </select>
      </div>

      <div className="switchacc-qs-actions">
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          onClick={() => void update({ restoreDefaults: true })}
        >
          {tr('Khôi phục mặc định của ứng dụng', 'Restore App Defaults', '恢复应用默认设置')}
        </button>
        <button
          type="button"
          className="btn btn-secondary icon-only"
          onClick={onDismiss}
          title={tr('Ẩn thanh thiết lập', 'Hide settings bar', '隐藏设置栏')}
        >
          <X size={14} />
        </button>
      </div>
    </div>
  );
}

export function RecycleBinModal({
  platform,
  onRestored,
  onClose,
  onToast,
}: {
  platform: 'antigravity' | 'codex';
  onRestored: () => Promise<void>;
  onClose: () => void;
  onToast: (msg: string) => void;
}) {
  const { tr } = useI18n();
  const [items, setItems] = useState<RecycledAccountDTO[]>([]);
  const [loading, setLoading] = useState(true);

  const load = async () => {
    setLoading(true);
    try {
      const res = await api.listRecycleBin(platform);
      setItems(res.items || []);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
  }, [platform]);

  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div className="switchacc-modal" style={{ width: 'min(600px, 100%)' }} onClick={(e) => e.stopPropagation()}>
        <div className="switchacc-modal-header">
          <h3 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Trash2 size={15} />
            <span>{tr('Thùng rác', 'Recycle Bin', '回收站')} - {platform === 'antigravity' ? 'Antigravity' : 'Codex'}</span>
          </h3>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body" style={{ maxHeight: 380, overflowY: 'auto' }}>
          {loading ? (
            <div style={{ textAlign: 'center', padding: 20, color: 'var(--text-muted)' }}>
              {tr('Đang tải...', 'Loading...', '加载中...')}
            </div>
          ) : items.length === 0 ? (
            <div style={{ textAlign: 'center', padding: 24, color: 'var(--text-muted)', fontSize: 13 }}>
              {tr(
                'Thùng rác đang trống. Khi xóa tài khoản, bản sao lưu sẽ xuất hiện tại đây để khôi phục.',
                'Recycle bin is empty. Deleted accounts appear here for recovery.',
                '回收站为空。删除账号后，备份会显示在此处以便恢复。',
              )}
            </div>
          ) : (
            items.map((it) => (
              <div key={it.id} className="switchacc-history-row" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                <div>
                  <div style={{ fontSize: 13, fontWeight: 600, color: 'var(--text-primary)' }}>{it.email}</div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                    {tr('Đã xóa lúc:', 'Deleted at:', '删除时间：')} {it.deletedAt}
                  </div>
                </div>
                <div style={{ display: 'flex', gap: 6 }}>
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    onClick={async () => {
                      try {
                        const res = await api.restoreRecycleItem(it.id);
                        onToast(res.message || tr('Đã khôi phục tài khoản', 'Account restored', '已恢复账号'));
                        await load();
                        await onRestored();
                      } catch (error) {
                        onToast(String(error));
                      }
                    }}
                  >
                    <RotateCcw size={13} />
                    <span>{tr('Khôi phục', 'Restore', '恢复')}</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      await api.purgeRecycleItem({ id: it.id });
                      await load();
                      await onRestored();
                      onToast(tr('Đã xóa vĩnh viễn', 'Permanently deleted', '已永久删除'));
                    }}
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
        <div className="switchacc-modal-footer">
          {items.length > 0 && (
            <button
              type="button"
              className="btn btn-secondary"
              onClick={async () => {
                await api.purgeRecycleItem({ platform, emptyAll: true });
                await load();
                await onRestored();
                onToast(tr('Đã dọn sạch thùng rác', 'Recycle bin emptied', '已清空回收站'));
              }}
            >
              {tr('Dọn sạch thùng rác', 'Empty Recycle Bin', '清空回收站')}
            </button>
          )}
          <button type="button" className="btn btn-primary" onClick={onClose}>
            {tr('Đóng', 'Close', '关闭')}
          </button>
        </div>
      </div>
    </div>
  );
}

export function PoolHealthModal({
  title,
  accounts,
  onClose,
}: {
  title: string;
  accounts: { email: string; tier: string; id: string; disabled: boolean; error: string; pct5h: string; pctWeek: string }[];
  onClose: () => void;
}) {
  const { tr } = useI18n();
  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div className="switchacc-modal" style={{ width: 'min(640px, 100%)' }} onClick={(e) => e.stopPropagation()}>
        <div className="switchacc-modal-header">
          <h3 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Database size={15} />
            <span>{title}</span>
          </h3>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body" style={{ maxHeight: 400, overflowY: 'auto' }}>
          {accounts.length === 0 ? (
            <div style={{ textAlign: 'center', padding: 24, color: 'var(--text-muted)' }}>
              {tr('Chưa có tài khoản.', 'No accounts yet.', '暂无账号。')}
            </div>
          ) : (
            accounts.map((a) => (
              <div key={a.id} className="switchacc-history-row">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                  <strong style={{ fontSize: 13 }}>{a.email}</strong>
                  <span className={`switchacc-gw-status${!a.disabled && !a.error ? ' is-running' : ''}`}>
                    {a.disabled ? tr('Đã tắt', 'Disabled', '已停用') : a.error ? tr('Lỗi', 'Error', '错误') : tr('OK', 'OK', '正常')}
                  </span>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, color: 'var(--text-secondary)', marginTop: 4 }}>
                  <span>{tr('Gói:', 'Tier:', '套餐：')} {a.tier}</span>
                  <span>{tr('5h:', '5h:', '5小时：')} {a.pct5h} · {tr('Tuần:', 'Weekly:', '周：')} {a.pctWeek}</span>
                </div>
                {a.error && <div style={{ fontSize: 11.5, color: 'var(--danger)', marginTop: 4 }}>{a.error}</div>}
              </div>
            ))
          )}
        </div>
        <div className="switchacc-modal-footer">
          <button type="button" className="btn btn-primary" onClick={onClose}>
            {tr('Đóng', 'Close', '关闭')}
          </button>
        </div>
      </div>
    </div>
  );
}

export function SessionUsageSubView({
  platform,
  platformLabel,
}: {
  platform: 'antigravity' | 'codex';
  platformLabel: string;
}) {
  const { tr, lang } = useI18n();
  const [range, setRange] = useState<UsageRangePreset>('30d');
  const [data, setData] = useState<TokenUsageSummaryDTO | null>(null);
  const [loading, setLoading] = useState(false);
  const [sessionQuery, setSessionQuery] = useState('');
  const [modelFilter, setModelFilter] = useState('ALL');

  const load = async (r: UsageRangePreset, force = false) => {
    const started = Date.now();
    setLoading(true);
    try {
      const res = await api.getTokenUsage(platform, r, force);
      setData(res);
    } finally {
      const wait = Math.max(0, 600 - (Date.now() - started));
      window.setTimeout(() => setLoading(false), wait);
    }
  };

  useEffect(() => {
    void load(range, false);
  }, [platform, range]);

  const daily = data?.daily || [];
  const maxDayTokens = Math.max(1, ...daily.map((d) => d.totalTokens));
  const filteredSessions = (data?.recentSessions || []).filter((s) => {
    if (modelFilter !== 'ALL' && s.model !== modelFilter) return false;
    const q = sessionQuery.trim().toLowerCase();
    if (q && !s.id.toLowerCase().includes(q) && !s.model.toLowerCase().includes(q)) return false;
    return true;
  });

  return (
    <div className="settings-container" style={{ maxWidth: 1120, paddingTop: 16, paddingBottom: 28 }}>
      <div className="settings-group" style={{ padding: 20, marginBottom: 16 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10, marginBottom: 16 }}>
          <div>
            <h3 style={{ margin: 0, fontSize: 16 }}>
              {tr('Mức dùng phiên (Token cục bộ)', 'Session Usage (Local Tokens)', '会话用量（本地 Token）')} - {platformLabel}
            </h3>
            <div style={{ fontSize: 12, color: 'var(--text-muted)', marginTop: 4 }}>
              {tr(
                'Quét trực tiếp từ nhật ký phiên cục bộ trên máy',
                'Scanned directly from local session logs',
                '直接从本地会话日志扫描',
              )}{' '}
              ·{' '}
              {data
                ? tr(
                    `${data.sessions} phiên · Cập nhật ${data.scannedAt}`,
                    `${data.sessions} sessions · Updated ${data.scannedAt}`,
                    `${data.sessions} 个会话 · 更新于 ${data.scannedAt}`,
                  )
                : tr('Đang quét...', 'Scanning...', '扫描中...')}
            </div>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <div className="switchacc-range-pills">
              {(
                [
                  ['today', tr('Hôm nay', 'Today', '今天')],
                  ['7d', tr('7 ngày qua', 'Last 7d', '近 7 天')],
                  ['30d', tr('30 ngày qua', 'Last 30d', '近 30 天')],
                  ['month', tr('Tháng này', 'This Month', '本月')],
                  ['all', tr('Tất cả', 'All', '全部')],
                ] as const
              ).map(([k, lbl]) => (
                <button
                  key={k}
                  type="button"
                  className={`switchacc-range-pill${range === k ? ' active' : ''}`}
                  onClick={() => setRange(k)}
                >
                  {lbl}
                </button>
              ))}
            </div>
            <button type="button" className="btn btn-primary btn-sm" onClick={() => void load(range, true)} disabled={loading}>
              <RefreshCw size={14} className={loading ? 'loading-spinner' : ''} />
              <span>{tr('Quét lại', 'Rescan', '重新扫描')}</span>
            </button>
          </div>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(7, minmax(0, 1fr))', gap: 10 }}>
          {[
            ['input', tr('Đầu vào', 'Input', '输入'), data ? formatTokensShort(data.inputTokens) : '-'],
            ['reasoning', tr('Suy luận', 'Reasoning', '推理'), data ? formatTokensShort(data.reasoningTokens) : '-'],
            ['output', tr('Đầu ra', 'Output', '输出'), data ? formatTokensShort(data.outputTokens) : '-'],
            ['cache', tr('Bộ đệm', 'Cache', '缓存'), data ? formatTokensShort(data.cacheTotal) : '-'],
            [
              'cacheHit',
              tr('Tỷ lệ trúng bộ nhớ đệm', 'Cache Hit', '缓存命中率'),
              data ? (lang === 'vi' ? formatCacheRate(data.cacheHitRate) : `${(data.cacheHitRate || 0).toFixed(1)}%`) : '-',
            ],
            ['total', tr('Tổng cộng', 'Total', '总计'), data ? formatTokensShort(data.totalTokens) : '-'],
            ['turns', tr('Lượt', 'Turns', '轮次'), data ? data.turns.toLocaleString('en-US') : '-'],
          ].map(([key, lbl, val]) => (
            <div key={key} className="switchacc-history-row" style={{ textAlign: 'left' }}>
              <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>{lbl}</div>
              <div style={{ fontSize: 16, fontWeight: 700, marginTop: 4, color: key === 'total' ? 'var(--text-info)' : 'var(--text-primary)' }}>
                {val}
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Daily Trend Bar Chart */}
      {daily.length > 0 && (
        <div className="settings-group" style={{ padding: 20, marginBottom: 16 }}>
          <h4 style={{ margin: '0 0 14px', fontSize: 14.5 }}>
            {tr('Xu hướng tiêu thụ Token theo ngày', 'Daily Token Consumption Trend', '每日 Token 消耗趋势')}
          </h4>
          <div className="switchacc-daily-chart">
            {daily.map((d) => {
              const pct = Math.max(4, Math.round((d.totalTokens / maxDayTokens) * 100));
              return (
                <div
                  key={d.date}
                  className="switchacc-daily-col"
                  title={`${d.date}: ${formatTokensShort(d.totalTokens)} (${d.turns} ${tr('lượt', 'turns', '轮')})`}
                >
                  <span className="switchacc-daily-val">{formatTokensShort(d.totalTokens)}</span>
                  <div className="switchacc-daily-bar-wrap">
                    <div className="switchacc-daily-bar" style={{ height: `${pct}%` }} />
                  </div>
                  <span className="switchacc-daily-lbl">{d.label}</span>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {data && data.byModel && data.byModel.length > 0 && (
        <div className="settings-group" style={{ padding: 20, marginBottom: 16 }}>
          <h4 style={{ margin: '0 0 12px', fontSize: 14.5 }}>
            {tr('Phân bổ theo Model', 'Breakdown by Model', '按模型分布')}
          </h4>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {data.byModel.map((m) => {
              const share = data.totalTokens > 0 ? Math.round((m.totalTokens / data.totalTokens) * 1000) / 10 : 0;
              return (
                <div key={m.model} className="switchacc-history-row">
                  <div style={{ display: 'grid', gridTemplateColumns: '2fr repeat(5, 1fr)', gap: 8, alignItems: 'center', fontSize: 12.5 }}>
                    <strong style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{m.model}</strong>
                    <span>{tr('Vào:', 'In:', '输入：')} {formatTokensShort(m.inputTokens)}</span>
                    <span>{tr('Ra:', 'Out:', '输出：')} {formatTokensShort(m.outputTokens)}</span>
                    <span>{tr('Đệm:', 'Cache:', '缓存：')} {formatTokensShort(m.cacheTotal)}</span>
                    <strong style={{ color: 'var(--text-info)' }}>
                      {tr('Tổng:', 'Total:', '总计：')} {formatTokensShort(m.totalTokens)} ({share}%)
                    </strong>
                    <span style={{ textAlign: 'right', color: 'var(--text-muted)' }}>
                      {m.turns} {tr('lượt', 'turns', '轮')}
                    </span>
                  </div>
                  <div className="ag-quota-bar-track" style={{ marginTop: 6 }}>
                    <div className="ag-quota-bar-fill high" style={{ width: `${Math.min(100, share)}%` }} />
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {data && data.recentSessions && data.recentSessions.length > 0 && (
        <div className="settings-group" style={{ padding: 20 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap', marginBottom: 12 }}>
            <h4 style={{ margin: 0, fontSize: 14.5 }}>
              {tr('Danh sách phiên gần đây', 'Recent Sessions', '最近会话列表')} ({filteredSessions.length})
            </h4>
            <div style={{ display: 'flex', gap: 8 }}>
              <input
                className="switchacc-input"
                style={{ width: 200, height: 32, padding: '0 10px' }}
                placeholder={tr('Tìm ID phiên hoặc model...', 'Search session ID or model...', '搜索会话 ID 或模型...')}
                value={sessionQuery}
                onChange={(e) => setSessionQuery(e.target.value)}
              />
              <select
                className="switchacc-toolbar-select"
                style={{ height: 32 }}
                value={modelFilter}
                onChange={(e) => setModelFilter(e.target.value)}
              >
                <option value="ALL">{tr('Tất cả Model', 'All Models', '全部模型')}</option>
                {(data.byModel || []).map((m) => (
                  <option key={m.model} value={m.model}>{m.model}</option>
                ))}
              </select>
            </div>
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {filteredSessions.map((s) => (
              <div key={s.id} className="switchacc-history-row" style={{ display: 'grid', gridTemplateColumns: '2.2fr 1.2fr 1fr 1fr 1fr', gap: 8, alignItems: 'center', fontSize: 12.5 }}>
                <span style={{ fontFamily: 'monospace', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={s.id}>{s.id}</span>
                <span style={{ color: 'var(--text-secondary)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{s.model}</span>
                <span>{tr('Tổng:', 'Total:', '总计：')} <strong>{formatTokensShort(s.totalTokens)}</strong></span>
                <span>{s.turns} {tr('lượt', 'turns', '轮')}</span>
                <span style={{ textAlign: 'right', color: 'var(--text-muted)' }}>{s.updatedAt}</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

export function CodexProvidersSubView({ onToast }: { onToast: (msg: string) => void }) {
  const { tr } = useI18n();
  const [items, setItems] = useState<CodexProviderDTO[]>([]);
  const [open, setOpen] = useState(false);
  const [name, setName] = useState('');
  const [baseUrl, setBaseUrl] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [wireApi, setWireApi] = useState('responses');

  const load = async () => {
    const res = await api.listCodexProviders();
    setItems(res.items || []);
  };
  useEffect(() => {
    void load();
  }, []);

  return (
    <div className="settings-container" style={{ maxWidth: 1120, paddingTop: 16, paddingBottom: 28 }}>
      <div className="settings-group" style={{ padding: 18, marginBottom: 14 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Server size={16} />
            <div>
              <div style={{ fontWeight: 600, fontSize: 15 }}>
                {tr('Nhà cung cấp mô hình (Codex Model Providers)', 'Codex Model Providers', 'Codex 模型提供商')}
              </div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                {tr(
                  'Quản lý endpoint OpenAI chính thức và các nhà cung cấp API tương thích cho Codex',
                  'Manage official OpenAI endpoints and compatible API providers for Codex',
                  '管理 Codex 的官方 OpenAI 端点及兼容 API 提供商',
                )}
              </div>
            </div>
          </div>
          <button type="button" className="btn btn-primary btn-sm" onClick={() => setOpen(true)}>
            <Plus size={14} />
            <span>{tr('Thêm nhà cung cấp', 'Add Provider', '添加提供商')}</span>
          </button>
        </div>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        {items.map((p) => (
          <div key={p.id} className="settings-group" style={{ padding: 16 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <strong>{p.name}</strong>
                <span className="switchacc-gw-chip">{p.wireApi}</span>
                <span className={`switchacc-gw-status${p.enabled ? ' is-running' : ''}`}>
                  {p.enabled ? tr('Đang bật', 'Enabled', '已启用') : tr('Đã tắt', 'Disabled', '已禁用')}
                </span>
              </div>
              <div style={{ display: 'flex', gap: 6 }}>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={async () => {
                    const res = await api.mutateCodexProvider({ action: 'toggle', id: p.id });
                    setItems(res.items || []);
                  }}
                >
                  {p.enabled ? tr('Tắt', 'Disable', '禁用') : tr('Bật', 'Enable', '启用')}
                </button>
                {p.id !== 'openai_official' && (
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      const res = await api.mutateCodexProvider({ action: 'delete', id: p.id });
                      setItems(res.items || []);
                      onToast(tr('Đã xóa nhà cung cấp', 'Provider deleted', '已删除提供商'));
                    }}
                  >
                    <Trash2 size={13} />
                  </button>
                )}
              </div>
            </div>
            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', marginTop: 8, fontFamily: 'monospace' }}>
              Base URL: {p.baseUrl} {p.apiKey ? `· Key: ${p.apiKey.slice(0, 8)}••••` : ''}
            </div>
          </div>
        ))}
      </div>

      {open && (
        <div className="switchacc-modal-backdrop" onClick={() => setOpen(false)}>
          <div className="switchacc-modal" onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>{tr('Thêm nhà cung cấp mô hình Codex', 'Add Codex Model Provider', '添加 Codex 模型提供商')}</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <input
                className="switchacc-input"
                placeholder={tr('Tên hiển thị (ví dụ: OpenRouter / Relay)', 'Display name (e.g. OpenRouter / Relay)', '显示名称（例如：OpenRouter / Relay）')}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
              <input className="switchacc-input" placeholder="Base URL (https://api.example.com/v1)" value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} />
              <input className="switchacc-input" placeholder="API Key (sk-...)" value={apiKey} onChange={(e) => setApiKey(e.target.value)} />
              <select className="switchacc-input" value={wireApi} onChange={(e) => setWireApi(e.target.value)}>
                <option value="responses">OpenAI Responses API</option>
                <option value="chat_completions">Chat Completions API</option>
              </select>
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setOpen(false)}>
                {tr('Hủy', 'Cancel', '取消')}
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={async () => {
                  if (!name.trim() || !baseUrl.trim()) return;
                  const res = await api.mutateCodexProvider({ action: 'create', name, baseUrl, apiKey, wireApi });
                  setItems(res.items || []);
                  setName(''); setBaseUrl(''); setApiKey('');
                  setOpen(false);
                  onToast(tr('Đã thêm nhà cung cấp mô hình', 'Model provider added', '已添加模型提供商'));
                }}
              >
                {tr('Lưu nhà cung cấp', 'Save Provider', '保存提供商')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export function CodexQuotaHistorySubView({ onToast }: { onToast: (msg: string) => void }) {
  const { tr } = useI18n();
  const [swHist, setSwHist] = useState<SwitchHistoryEntryDTO[]>([]);
  const [wkHist, setWkHist] = useState<WakeupHistoryDTO[]>([]);

  const load = async () => {
    const [a, b] = await Promise.all([api.getHistory('codex'), api.getWakeupHistory('codex')]);
    setSwHist(a.items || []);
    setWkHist(b.items || []);
  };
  useEffect(() => {
    void load();
  }, []);

  return (
    <div className="settings-container" style={{ maxWidth: 1120, paddingTop: 16, paddingBottom: 28 }}>
      <div className="settings-group" style={{ padding: 20, marginBottom: 16 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12 }}>
          <h3 style={{ margin: 0, fontSize: 16, display: 'flex', alignItems: 'center', gap: 8 }}>
            <History size={16} />
            <span>{tr('Lịch sử hạn mức & chuyển đổi Codex', 'Codex Quota & Switch History', 'Codex 配额与切换记录')}</span>
          </h3>
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={() => {
              void load();
              onToast(tr('Đã làm mới lịch sử', 'History refreshed', '已刷新记录'));
            }}
          >
            <RefreshCw size={13} />
            <span>{tr('Làm mới', 'Refresh', '刷新')}</span>
          </button>
        </div>

        {swHist.length === 0 && wkHist.length === 0 ? (
          <div style={{ padding: 24, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
            {tr(
              'Chưa có bản ghi lịch sử chuyển đổi hoặc đánh thức hạn mức nào cho Codex.',
              'No switch or quota wake-up history recorded for Codex yet.',
              '暂无 Codex 的切换或配额唤醒记录。',
            )}
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {swHist.map((h, i) => (
              <div key={`sw-${i}`} className="switchacc-history-row" style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                <div>
                  <strong>{h.email}</strong>
                  <span style={{ marginLeft: 8, fontSize: 12, color: 'var(--text-secondary)' }}>{h.message}</span>
                </div>
                <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>{h.timestamp}</span>
              </div>
            ))}
            {wkHist.map((h, i) => (
              <div key={`wk-${i}`} className="switchacc-history-row" style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                <div>
                  <strong>{h.taskName}</strong>
                  <span style={{ marginLeft: 8, fontSize: 12, color: 'var(--text-secondary)' }}>{h.detail}</span>
                </div>
                <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>{h.timestamp}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

export function InstancesSubView({
  platform,
  platformLabel,
  accounts,
  onSyncLocal,
  onToast,
}: {
  platform: 'antigravity' | 'codex';
  platformLabel: string;
  accounts: string[];
  onSyncLocal: () => void;
  onToast: (msg: string) => void;
}) {
  const { tr } = useI18n();
  const [items, setItems] = useState<
    {
      id: string;
      name: string;
      dataDir: string;
      bindAccount: string;
      extraArgs: string;
      isDefault: boolean;
      running: boolean;
      createdAt: string;
    }[]
  >([]);
  const [search, setSearch] = useState('');
  const [modalOpen, setModalOpen] = useState(false);
  const [name, setName] = useState('');
  const [bindAccount, setBindAccount] = useState('');
  const [dataDir, setDataDir] = useState('');
  const [extraArgs, setExtraArgs] = useState('');
  const [renameTarget, setRenameTarget] = useState<{
    id: string;
    name: string;
    bindAccount: string;
    dataDir: string;
    extraArgs: string;
  } | null>(null);

  const load = async () => {
    const res = await api.listInstances(platform);
    setItems(res.items || []);
  };

  useEffect(() => {
    void load();
  }, [platform]);

  const filtered = items.filter((it) => {
    const q = search.trim().toLowerCase();
    if (!q) return true;
    return (
      it.name.toLowerCase().includes(q) ||
      it.bindAccount.toLowerCase().includes(q) ||
      it.dataDir.toLowerCase().includes(q)
    );
  });

  return (
    <div className="settings-container" style={{ maxWidth: 1120, paddingTop: 16, paddingBottom: 28 }}>
      <div className="toolbar account-overview-toolbar" style={{ marginBottom: 14 }}>
        <div className="toolbar-left">
          <div className="search-box">
            <input
              type="text"
              placeholder={tr(`Tìm phiên bản ${platformLabel}...`, `Search ${platformLabel} instances...`, `搜索 ${platformLabel} 实例...`)}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
        </div>
        <div className="toolbar-right">
          <button
            type="button"
            className="btn btn-primary btn-sm"
            onClick={() => {
              setName('');
              setBindAccount(accounts[0] || '');
              setDataDir('');
              setExtraArgs('');
              setModalOpen(true);
            }}
          >
            <span>{tr('+ Tạo phiên bản mới', '+ New Instance', '+ 新建实例')}</span>
          </button>
          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void load()}
            title={tr('Làm mới', 'Refresh', '刷新')}
          >
            <RefreshCw size={14} />
          </button>
        </div>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        {filtered.map((it) => (
          <div key={it.id} className="settings-group" style={{ padding: 16 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <Layers size={16} />
                <strong style={{ fontSize: 14.5 }}>{it.name}</strong>
                {it.isDefault && <span className="current-tag">{tr('Mặc định', 'Default', '默认')}</span>}
                <span className={`switchacc-gw-status${it.running ? ' is-running' : ''}`}>
                  {it.running ? tr('Đang chạy', 'Running', '运行中') : tr('Đã dừng', 'Stopped', '已停止')}
                </span>
              </div>
              <div style={{ display: 'flex', gap: 6 }}>
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  onClick={onSyncLocal}
                  title={tr('Đồng bộ / Khởi chạy phiên', 'Sync / Launch instance', '同步 / 启动实例')}
                >
                  <Play size={13} />
                  <span>{tr('Đồng bộ', 'Sync', '同步')}</span>
                </button>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={() => void api.mutateInstance({ action: 'openDir', platform, dataDir: it.dataDir })}
                >
                  <FolderOpen size={13} />
                  <span>{tr('Thư mục', 'Folder', '文件夹')}</span>
                </button>
                {!it.isDefault && (
                  <>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      title={tr('Nhân bản phiên bản', 'Duplicate instance', '复制实例')}
                      onClick={async () => {
                        const res = await api.mutateInstance({ action: 'duplicate', id: it.id, platform });
                        if (res.items) setItems(res.items);
                        onToast(res.message || tr('Đã nhân bản phiên bản', 'Instance duplicated', '已复制实例'));
                      }}
                    >
                      <Copy size={13} />
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      title={tr('Sửa tên phiên bản', 'Rename instance', '重命名实例')}
                      onClick={() =>
                        setRenameTarget({
                          id: it.id,
                          name: it.name,
                          bindAccount: it.bindAccount,
                          dataDir: it.dataDir,
                          extraArgs: it.extraArgs,
                        })
                      }
                    >
                      <Pencil size={13} />
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      title={tr('Xóa phiên bản', 'Delete instance', '删除实例')}
                      onClick={async () => {
                        const res = await api.mutateInstance({ action: 'delete', id: it.id, platform });
                        if (res.items) setItems(res.items);
                        onToast(res.message || tr('Đã xóa phiên bản', 'Instance deleted', '已删除实例'));
                      }}
                    >
                      <Trash2 size={13} />
                    </button>
                  </>
                )}
              </div>
            </div>
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 2fr auto', gap: 10, marginTop: 10, fontSize: 12.5, color: 'var(--text-secondary)' }}>
              <span>
                {tr('Tài khoản gắn:', 'Bound Account:', '绑定账号：')}{' '}
                <strong>{it.bindAccount || tr('Chưa gắn', 'Unbound', '未绑定')}</strong>
              </span>
              <span style={{ fontFamily: 'monospace', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={it.dataDir}>
                {tr('Thư mục:', 'Directory:', '目录：')} {it.dataDir || '-'}
              </span>
              <span style={{ color: 'var(--text-muted)' }}>{it.createdAt}</span>
            </div>
          </div>
        ))}
      </div>

      {renameTarget && (
        <PromptDialog
          title={tr('Đổi tên phiên bản', 'Rename Instance', '重命名实例')}
          label={tr('Nhập tên mới cho phiên bản:', 'Enter new instance name:', '输入新的实例名称：')}
          initialValue={renameTarget.name}
          placeholder={tr('Tên phiên bản', 'Instance name', '实例名称')}
          confirmLabel={tr('Cập nhật', 'Update', '更新')}
          onConfirm={async (nextName) => {
            const res = await api.mutateInstance({
              action: 'update',
              id: renameTarget.id,
              platform,
              name: nextName,
              bindAccount: renameTarget.bindAccount,
              dataDir: renameTarget.dataDir,
              extraArgs: renameTarget.extraArgs,
            });
            if (res.items) setItems(res.items);
            setRenameTarget(null);
            onToast(res.message || tr('Đã cập nhật phiên bản', 'Instance updated', '已更新实例'));
          }}
          onCancel={() => setRenameTarget(null)}
        />
      )}

      {modalOpen && (
        <div className="switchacc-modal-backdrop" onClick={() => setModalOpen(false)}>
          <div className="switchacc-modal" onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>{tr(`Tạo phiên bản ${platformLabel} mới`, `Create New ${platformLabel} Instance`, `新建 ${platformLabel} 实例`)}</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setModalOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <input
                className="switchacc-input"
                placeholder={tr('Tên phiên bản (ví dụ: Workspace dự án A)', 'Instance name (e.g. Project A Workspace)', '实例名称（例如：项目 A 工作区）')}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
              <select
                className="switchacc-input"
                value={bindAccount}
                onChange={(e) => setBindAccount(e.target.value)}
              >
                <option value="">{tr('-- Chọn tài khoản gắn (tùy chọn) --', '-- Select bound account (optional) --', '-- 选择绑定账号（可选） --')}</option>
                {accounts.map((em) => (
                  <option key={em} value={em}>
                    {em}
                  </option>
                ))}
              </select>
              <input
                className="switchacc-input"
                placeholder={tr('Thư mục dữ liệu riêng (để trống sẽ tự tạo)', 'Custom data directory (leave blank to auto-create)', '独立数据目录（留空则自动创建）')}
                value={dataDir}
                onChange={(e) => setDataDir(e.target.value)}
              />
              <input
                className="switchacc-input"
                placeholder={tr('Tham số khởi chạy thêm (tùy chọn)', 'Extra launch arguments (optional)', '附加启动参数（可选）')}
                value={extraArgs}
                onChange={(e) => setExtraArgs(e.target.value)}
              />
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setModalOpen(false)}>
                {tr('Hủy', 'Cancel', '取消')}
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={async () => {
                  const res = await api.mutateInstance({
                    action: 'create',
                    platform,
                    name,
                    bindAccount,
                    dataDir,
                    extraArgs,
                  });
                  if (res.items) setItems(res.items);
                  setModalOpen(false);
                  onToast(res.message || tr('Đã tạo phiên bản mới', 'New instance created', '已创建新实例'));
                }}
              >
                {tr('Tạo phiên bản', 'Create Instance', '创建实例')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export function WakeupSubView({
  platform,
  platformLabel,
  accounts,
  onToast,
}: {
  platform: 'antigravity' | 'codex';
  platformLabel: string;
  accounts: string[];
  onToast: (msg: string) => void;
}) {
  const { tr } = useI18n();
  const [cfg, setCfg] = useState<WakeupConfigDTO>({ enabled: false, intervalMinutes: 5, lastRunAt: '' });
  const [tasks, setTasks] = useState<
    {
      id: string;
      name: string;
      enabled: boolean;
      triggerMode: 'scheduled' | 'quota_reset' | 'startup';
      intervalMinutes: number;
      model: string;
      prompt: string;
      accounts: string[];
      lastRunAt: string;
      lastStatus: string;
    }[]
  >([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [taskName, setTaskName] = useState('');
  const [triggerMode, setTriggerMode] = useState<'scheduled' | 'quota_reset' | 'startup'>('scheduled');
  const [intervalMinutes, setIntervalMinutes] = useState(30);
  const [prompt, setPrompt] = useState('hi');

  const loadAll = async () => {
    const [w, t] = await Promise.all([api.getWakeup(platform), api.listWakeupTasks(platform)]);
    if (w.config) setCfg(w.config);
    setTasks(t.items || []);
  };

  useEffect(() => {
    void loadAll();
  }, [platform]);

  const modeLabel = (m: string) => {
    if (m === 'quota_reset') return tr('Khi đặt lại hạn mức', 'On Quota Reset', '配额重置时');
    if (m === 'startup') return tr('Khi khởi động', 'On Startup', '启动时');
    return tr('Định kỳ theo phút', 'Scheduled Interval', '按分钟定时');
  };

  return (
    <div className="settings-container" style={{ maxWidth: 1120, paddingTop: 16, paddingBottom: 28 }}>
      <div className="settings-group" style={{ padding: 18, marginBottom: 14 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <AlarmClock size={18} />
            <div>
              <div style={{ fontWeight: 600, fontSize: 15 }}>
                {tr('Nhiệm vụ đánh thức', 'Wake-up Tasks', '唤醒任务')} - {platformLabel}
              </div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                {tr('Tự động kiểm tra và đánh thức hạn mức', 'Automatically check and wake up quotas', '自动检测并唤醒配额')} ·{' '}
                {tr('Lần chạy cuối:', 'Last run:', '上次运行：')} {cfg.lastRunAt || tr('Chưa chạy', 'Never', '尚未运行')}
              </div>
            </div>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <label className="switch" title={tr('Bật/Tắt bộ lập lịch tổng', 'Toggle master scheduler', '开启/关闭总调度器')}>
              <input
                type="checkbox"
                checked={cfg.enabled}
                onChange={async (e) => {
                  const res = await api.updateWakeup({
                    platform,
                    enabled: e.target.checked,
                    intervalMinutes: cfg.intervalMinutes,
                  });
                  setCfg(res.config);
                  onToast(
                    e.target.checked
                      ? tr('Đã bật bộ lập lịch đánh thức', 'Wake-up scheduler enabled', '已开启唤醒调度器')
                      : tr('Đã tắt bộ lập lịch', 'Scheduler disabled', '已关闭调度器'),
                  );
                }}
              />
              <span className="slider" />
            </label>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              onClick={async () => {
                const res = await api.updateWakeup({ platform, runNow: true });
                setCfg(res.config);
                onToast(res.message || tr('Đã chạy kiểm tra đánh thức', 'Wake-up check executed', '已执行唤醒检查'));
              }}
            >
              <Play size={13} />
              <span>{tr('Chạy ngay', 'Run Now', '立即运行')}</span>
            </button>
            <button
              type="button"
              className="btn btn-primary btn-sm"
              onClick={() => {
                setTaskName(tr(`Đánh thức ${platformLabel}`, `Wake up ${platformLabel}`, `唤醒 ${platformLabel}`));
                setTriggerMode('scheduled');
                setIntervalMinutes(30);
                setPrompt('hi');
                setModalOpen(true);
              }}
            >
              <span>{tr('+ Tạo nhiệm vụ', '+ New Task', '+ 新建任务')}</span>
            </button>
          </div>
        </div>
      </div>

      {tasks.length === 0 ? (
        <div className="settings-group" style={{ padding: 28, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
          {tr(
            'Chưa có nhiệm vụ đánh thức nào. Nhấn ',
            'No wake-up tasks yet. Click ',
            '暂无唤醒任务。点击 ',
          )}
          <strong>{tr('+ Tạo nhiệm vụ', '+ New Task', '+ 新建任务')}</strong>
          {tr(
            ' để thêm lịch đánh thức theo chu kỳ, khi khởi động hoặc khi đặt lại hạn mức.',
            ' to add a scheduled, startup, or quota-reset wake-up task.',
            ' 添加定时、启动或配额重置唤醒计划。',
          )}
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {tasks.map((tk) => (
            <div key={tk.id} className="settings-group" style={{ padding: 16 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <strong style={{ fontSize: 14 }}>{tk.name}</strong>
                  <span className="switchacc-gw-chip">{modeLabel(tk.triggerMode)}</span>
                  {tk.triggerMode === 'scheduled' && (
                    <span className="switchacc-gw-chip">
                      {tr(`Mỗi ${tk.intervalMinutes} phút`, `Every ${tk.intervalMinutes} min`, `每 ${tk.intervalMinutes} 分钟`)}
                    </span>
                  )}
                  <span className={`switchacc-gw-status${tk.enabled ? ' is-running' : ''}`}>
                    {tk.enabled ? tr('Đang bật', 'Enabled', '已启用') : tr('Đã tắt', 'Disabled', '已禁用')}
                  </span>
                </div>
                <div style={{ display: 'flex', gap: 6 }}>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      try {
                        const res = await api.mutateWakeupTask({ action: 'run', id: tk.id, platform });
                        setTasks(res.items || []);
                        onToast(res.message || tr('Đã chạy nhiệm vụ', 'Task executed', '已运行任务'));
                      } catch (error) {
                        onToast(String(error));
                      }
                    }}
                  >
                    <Play size={13} />
                    <span>{tr('Chạy', 'Run', '运行')}</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      const res = await api.mutateWakeupTask({ action: 'toggle', id: tk.id, platform });
                      setTasks(res.items || []);
                    }}
                  >
                    <span>{tk.enabled ? tr('Tắt', 'Disable', '禁用') : tr('Bật', 'Enable', '启用')}</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      const res = await api.mutateWakeupTask({ action: 'delete', id: tk.id, platform });
                      setTasks(res.items || []);
                      onToast(res.message || tr('Đã xóa nhiệm vụ', 'Task deleted', '已删除任务'));
                    }}
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 8, fontSize: 12, color: 'var(--text-secondary)' }}>
                <span>
                  Prompt: <code>{tk.prompt}</code> · {tr('Áp dụng:', 'Scope:', '范围：')}{' '}
                  {tk.accounts?.length
                    ? tr(`${tk.accounts.length} tài khoản`, `${tk.accounts.length} accounts`, `${tk.accounts.length} 个账号`)
                    : tr(`Tất cả (${accounts.length})`, `All (${accounts.length})`, `全部 (${accounts.length})`)}
                </span>
                <span>
                  {tr('Lần cuối:', 'Last run:', '上次：')} {tk.lastRunAt || tr('Chưa chạy', 'Never', '尚未运行')} ({tk.lastStatus})
                </span>
              </div>
            </div>
          ))}
        </div>
      )}

      {modalOpen && (
        <div className="switchacc-modal-backdrop" onClick={() => setModalOpen(false)}>
          <div className="switchacc-modal" onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>{tr('Tạo nhiệm vụ đánh thức', 'Create Wake-up Task', '新建唤醒任务')} - {platformLabel}</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setModalOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <input
                className="switchacc-input"
                placeholder={tr('Tên nhiệm vụ', 'Task name', '任务名称')}
                value={taskName}
                onChange={(e) => setTaskName(e.target.value)}
              />
              <select
                className="switchacc-input"
                value={triggerMode}
                onChange={(e) => setTriggerMode(e.target.value as any)}
              >
                <option value="scheduled">{tr('Định kỳ theo phút', 'Scheduled Interval', '按分钟定时')}</option>
                <option value="quota_reset">{tr('Khi đặt lại hạn mức', 'On Quota Reset', '配额重置时')}</option>
                <option value="startup">{tr('Khi khởi động ứng dụng', 'On App Startup', '应用启动时')}</option>
              </select>
              {triggerMode === 'scheduled' && (
                <select
                  className="switchacc-input"
                  value={intervalMinutes}
                  onChange={(e) => setIntervalMinutes(Number(e.target.value))}
                >
                  <option value={5}>{tr('Mỗi 5 phút', 'Every 5 minutes', '每 5 分钟')}</option>
                  <option value={15}>{tr('Mỗi 15 phút', 'Every 15 minutes', '每 15 分钟')}</option>
                  <option value={30}>{tr('Mỗi 30 phút', 'Every 30 minutes', '每 30 分钟')}</option>
                  <option value={60}>{tr('Mỗi 60 phút', 'Every 60 minutes', '每 60 分钟')}</option>
                </select>
              )}
              <input
                className="switchacc-input"
                placeholder={tr('Prompt đánh thức (mặc định: hi)', 'Wake-up prompt (default: hi)', '唤醒提示词（默认：hi）')}
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
              />
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setModalOpen(false)}>
                {tr('Hủy', 'Cancel', '取消')}
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={async () => {
                  const res = await api.mutateWakeupTask({
                    action: 'create',
                    platform,
                    name: taskName,
                    triggerMode,
                    intervalMinutes,
                    prompt,
                    accounts,
                  });
                  setTasks(res.items || []);
                  setModalOpen(false);
                  onToast(res.message || tr('Đã tạo nhiệm vụ đánh thức', 'Wake-up task created', '已创建唤醒任务'));
                }}
              >
                {tr('Lưu nhiệm vụ', 'Save Task', '保存任务')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export function VerificationSubView({
  platform,
  platformLabel,
  allAccounts,
  onRefreshOne,
  onReauth,
  onReload,
  onToast,
}: {
  platform: 'antigravity' | 'codex';
  platformLabel: string;
  allAccounts: { email: string; tier: string; error: string; lastUpdated: string }[];
  onRefreshOne: (email: string) => void;
  onReauth: (email: string) => void;
  onReload: () => Promise<void>;
  onToast: (msg: string) => void;
}) {
  const { tr } = useI18n();
  const [filter, setFilter] = useState<'all' | 'ok' | 'issue'>('all');
  const [running, setRunning] = useState(false);

  const okCount = allAccounts.filter((a) => !a.error).length;
  const issueCount = allAccounts.length - okCount;
  const visible = allAccounts.filter((a) => {
    if (filter === 'ok') return !a.error;
    if (filter === 'issue') return Boolean(a.error);
    return true;
  });

  const handleRunBatch = async () => {
    setRunning(true);
    try {
      const res = await api.runVerification(platform);
      await onReload();
      onToast(res.message || tr('Đã hoàn tất kiểm tra xác minh', 'Verification check completed', '验证检查已完成'));
    } catch (e: any) {
      onToast(
        tr(
          `Kiểm tra lỗi: ${e?.message || e}`,
          `Verification failed: ${e?.message || e}`,
          `检查出错：${e?.message || e}`,
        ),
      );
    } finally {
      setRunning(false);
    }
  };

  return (
    <div className="settings-container" style={{ maxWidth: 1120, paddingTop: 16, paddingBottom: 28 }}>
      <div className="settings-group" style={{ padding: 18, marginBottom: 14 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10 }}>
          <div>
            <h3 style={{ margin: 0, display: 'flex', alignItems: 'center', gap: 8, fontSize: 16 }}>
              <ShieldAlert size={16} />
              <span>{tr('Yêu cầu xác minh', 'Verification Required', '需要验证')} - {platformLabel}</span>
            </h3>
            <div style={{ fontSize: 12, color: 'var(--text-muted)', marginTop: 4 }}>
              {tr(
                `Tổng ${allAccounts.length} tài khoản · Hợp lệ: ${okCount} · Cần xác minh / Lỗi: ${issueCount}`,
                `Total ${allAccounts.length} accounts · Valid: ${okCount} · Needs Verification / Error: ${issueCount}`,
                `共 ${allAccounts.length} 个账号 · 正常：${okCount} · 需验证 / 异常：${issueCount}`,
              )}
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <div className="switchacc-range-pills">
              <button
                type="button"
                className={`switchacc-range-pill${filter === 'all' ? ' active' : ''}`}
                onClick={() => setFilter('all')}
              >
                {tr('Tất cả', 'All', '全部')} ({allAccounts.length})
              </button>
              <button
                type="button"
                className={`switchacc-range-pill${filter === 'ok' ? ' active' : ''}`}
                onClick={() => setFilter('ok')}
              >
                {tr('Thành công', 'Valid', '正常')} ({okCount})
              </button>
              <button
                type="button"
                className={`switchacc-range-pill${filter === 'issue' ? ' active' : ''}`}
                onClick={() => setFilter('issue')}
              >
                {tr('Cần xác minh', 'Needs Verification', '需验证')} ({issueCount})
              </button>
            </div>

            <button
              type="button"
              className="btn btn-primary btn-sm"
              onClick={() => void handleRunBatch()}
              disabled={running}
            >
              <RefreshCw size={13} className={running ? 'loading-spinner' : ''} />
              <span>{tr('Kiểm tra toàn bộ', 'Check All', '全部检查')}</span>
            </button>
          </div>
        </div>
      </div>

      {visible.length === 0 ? (
        <div className="settings-group" style={{ padding: 24, display: 'flex', alignItems: 'center', gap: 8, color: 'var(--success)', fontSize: 13.5 }}>
          <CheckCircle2 size={16} />
          <span>{tr('Không có tài khoản nào trong mục lọc này.', 'No accounts in this filter.', '此筛选条件下没有账号。')}</span>
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {visible.map((it) => (
            <div key={it.email} className="settings-group" style={{ padding: 16 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <strong>{it.email}</strong>
                  <span className="tier-badge free">{it.tier}</span>
                  <span className={`switchacc-gw-status${!it.error ? ' is-running' : ''}`}>
                    {it.error
                      ? tr('Cần xác minh / Lỗi', 'Needs Verification / Error', '需验证 / 异常')
                      : tr('Hợp lệ', 'Valid', '正常')}
                  </span>
                </div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span style={{ fontSize: 11.5, color: 'var(--text-muted)', marginRight: 6 }}>
                    {it.lastUpdated || '-'}
                  </span>
                  <button type="button" className="btn btn-secondary btn-sm" onClick={() => onRefreshOne(it.email)}>
                    <RefreshCw size={13} />
                    <span>{tr('Thử làm mới', 'Retry Refresh', '重试刷新')}</span>
                  </button>
                  {it.error && (
                    <button type="button" className="btn btn-primary btn-sm" onClick={() => onReauth(it.email)}>
                      <span>{tr('Xác thực lại OAuth', 'Re-authenticate OAuth', '重新 OAuth 认证')}</span>
                    </button>
                  )}
                </div>
              </div>
              {it.error && (
                <div className="switchacc-error-banner" style={{ marginTop: 8, marginBottom: 0 }}>
                  {it.error}
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
