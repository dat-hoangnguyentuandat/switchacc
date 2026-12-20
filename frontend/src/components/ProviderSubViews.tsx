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
  language = 'vi',
}: {
  platform: 'antigravity' | 'codex';
  onOpenDetail: () => void;
  language?: string;
}) {
  const en = language === 'en';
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
          <span>{en ? 'Local Tokens' : 'Token cục bộ'}</span>
        </span>
        <div className="switchacc-range-pills">
          {(
            [
              ['today', en ? 'Today' : 'Hôm nay'],
              ['7d', en ? 'Last 7d' : '7 ngày qua'],
              ['30d', en ? 'Last 30d' : '30 ngày qua'],
              ['month', en ? 'This Month' : 'Tháng này'],
              ['all', en ? 'All' : 'Tất cả'],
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
          <span>{en ? 'Input' : 'Đầu vào'}</span>
          <strong>{data ? formatTokensShort(data.inputTokens) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{en ? 'Reasoning' : 'Suy luận'}</span>
          <strong>{data ? formatTokensShort(data.reasoningTokens) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{en ? 'Output' : 'Đầu ra'}</span>
          <strong>{data ? formatTokensShort(data.outputTokens) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{en ? 'Cache' : 'Bộ đệm'}</span>
          <strong>{data ? formatTokensShort(data.cacheTotal) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{en ? 'Cache Hit' : 'Tỷ lệ trúng bộ nhớ đệm'}</span>
          <strong>{data ? (en ? `${(data.cacheHitRate || 0).toFixed(1)}%` : formatCacheRate(data.cacheHitRate)) : '-'}</strong>
        </div>
        <div className="switchacc-metric">
          <span>{en ? 'Total' : 'Tổng cộng'}</span>
          <strong style={{ color: 'var(--text-info)' }}>
            {data ? formatTokensShort(data.totalTokens) : '-'}
          </strong>
        </div>
        <div className="switchacc-metric">
          <span>{en ? 'Turns' : 'Lượt'}</span>
          <strong>{data ? data.turns.toLocaleString('en-US') : '-'}</strong>
        </div>
      </div>

      <div className="switchacc-usage-strip-actions">
        <button
          type="button"
          className="btn btn-secondary icon-only"
          onClick={() => void load(range)}
          disabled={loading}
          title={en ? 'Rescan local tokens' : 'Quét lại token cục bộ'}
        >
          <RefreshCw size={14} className={loading ? 'loading-spinner' : ''} />
        </button>
        <button type="button" className="btn btn-secondary btn-sm" onClick={onOpenDetail}>
          <BarChart3 size={13} />
          <span>{en ? 'Details' : 'Chi tiết'}</span>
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
        onToast('Đã khôi phục mặc định của ứng dụng Antigravity');
      }
    } catch (e: any) {
      onToast(`Lưu cấu hình thất bại: ${e?.message || e}`);
    }
  };

  return (
    <div className="switchacc-quick-settings">
      <div className="switchacc-qs-field">
        <label>Ngôn ngữ giao diện máy tính</label>
        <select
          className="switchacc-toolbar-select"
          style={{ maxWidth: 'none', width: '100%' }}
          value={cfg.antigravity_desktop_chinese_enabled ? 'zh-CN' : 'en'}
          onChange={(e) => void update({ antigravity_desktop_chinese_enabled: e.target.value === 'zh-CN' })}
        >
          <option value="en">Tiếng Anh</option>
          <option value="zh-CN">Tiếng Trung</option>
        </select>
      </div>

      <div className="switchacc-qs-field">
        <label>Bố cục</label>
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
          <option value="software_engineering">Kỹ thuật phần mềm</option>
          <option value="knowledge_work">Công việc tri thức</option>
        </select>
      </div>

      <div className="switchacc-qs-field">
        <label>Quyền cục bộ mặc định</label>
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
          <option value="request_review">Yêu cầu xem xét</option>
          <option value="default">Mặc định</option>
          <option value="auto">Tự động</option>
          <option value="turbo">Turbo</option>
        </select>
      </div>

      <div className="switchacc-qs-field">
        <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <span>Chỉ báo hạn mức</span>
          <span className="switchacc-gw-chip" style={{ fontSize: 10, padding: '1px 6px' }}>
            Đề xuất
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
          <option value="enabled">Đã bật</option>
          <option value="disabled">Đã tắt</option>
        </select>
      </div>

      <div className="switchacc-qs-actions">
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          onClick={() => void update({ restoreDefaults: true })}
        >
          Khôi phục mặc định của ứng dụng
        </button>
        <button
          type="button"
          className="btn btn-secondary icon-only"
          onClick={onDismiss}
          title="Ẩn thanh thiết lập"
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
            <span>Thùng rác - {platform === 'antigravity' ? 'Antigravity' : 'Codex'}</span>
          </h3>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body" style={{ maxHeight: 380, overflowY: 'auto' }}>
          {loading ? (
            <div style={{ textAlign: 'center', padding: 20, color: 'var(--text-muted)' }}>Đang tải...</div>
          ) : items.length === 0 ? (
            <div style={{ textAlign: 'center', padding: 24, color: 'var(--text-muted)', fontSize: 13 }}>
              Thùng rác đang trống. Khi xóa tài khoản, bản sao lưu sẽ xuất hiện tại đây để khôi phục.
            </div>
          ) : (
            items.map((it) => (
              <div key={it.id} className="switchacc-history-row" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                <div>
                  <div style={{ fontSize: 13, fontWeight: 600, color: 'var(--text-primary)' }}>{it.email}</div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>Đã xóa lúc: {it.deletedAt}</div>
                </div>
                <div style={{ display: 'flex', gap: 6 }}>
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    onClick={async () => {
                      const res = await api.restoreRecycleItem(it.id);
                      onToast(res.message || 'Đã khôi phục tài khoản');
                      await load();
                      await onRestored();
                    }}
                  >
                    <RotateCcw size={13} />
                    <span>Khôi phục</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      await api.purgeRecycleItem({ id: it.id });
                      await load();
                      await onRestored();
                      onToast('Đã xóa vĩnh viễn');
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
                onToast('Đã dọn sạch thùng rác');
              }}
            >
              Dọn sạch thùng rác
            </button>
          )}
          <button type="button" className="btn btn-primary" onClick={onClose}>
            Đóng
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
  accounts: { email: string; tier: string; ok: boolean; error: string; pct5h: string; pctWeek: string }[];
  onClose: () => void;
}) {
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
            <div style={{ textAlign: 'center', padding: 24, color: 'var(--text-muted)' }}>Chưa có tài khoản trong pool.</div>
          ) : (
            accounts.map((a) => (
              <div key={a.email} className="switchacc-history-row">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                  <strong style={{ fontSize: 13 }}>{a.email}</strong>
                  <span className={`switchacc-gw-status${a.ok ? ' is-running' : ''}`}>
                    {a.ok ? 'OK' : 'Cảnh báo'}
                  </span>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, color: 'var(--text-secondary)', marginTop: 4 }}>
                  <span>Gói: {a.tier}</span>
                  <span>5h: {a.pct5h} · Tuần: {a.pctWeek}</span>
                </div>
                {a.error && <div style={{ fontSize: 11.5, color: 'var(--danger)', marginTop: 4 }}>{a.error}</div>}
              </div>
            ))
          )}
        </div>
        <div className="switchacc-modal-footer">
          <button type="button" className="btn btn-primary" onClick={onClose}>
            Đóng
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
            <h3 style={{ margin: 0, fontSize: 16 }}>Mức dùng phiên (Token cục bộ) - {platformLabel}</h3>
            <div style={{ fontSize: 12, color: 'var(--text-muted)', marginTop: 4 }}>
              Quét trực tiếp từ nhật ký phiên cục bộ trên máy · {data ? `${data.sessions} phiên · Cập nhật ${data.scannedAt}` : 'Đang quét...'}
            </div>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <div className="switchacc-range-pills">
              {(
                [
                  ['today', 'Hôm nay'],
                  ['7d', '7 ngày qua'],
                  ['30d', '30 ngày qua'],
                  ['month', 'Tháng này'],
                  ['all', 'Tất cả'],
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
              <span>Quét lại</span>
            </button>
          </div>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(7, minmax(0, 1fr))', gap: 10 }}>
          {[
            ['Đầu vào', data ? formatTokensShort(data.inputTokens) : '-'],
            ['Suy luận', data ? formatTokensShort(data.reasoningTokens) : '-'],
            ['Đầu ra', data ? formatTokensShort(data.outputTokens) : '-'],
            ['Bộ đệm', data ? formatTokensShort(data.cacheTotal) : '-'],
            ['Tỷ lệ trúng bộ nhớ đệm', data ? formatCacheRate(data.cacheHitRate) : '-'],
            ['Tổng cộng', data ? formatTokensShort(data.totalTokens) : '-'],
            ['Lượt', data ? data.turns.toLocaleString('en-US') : '-'],
          ].map(([lbl, val]) => (
            <div key={lbl} className="switchacc-history-row" style={{ textAlign: 'left' }}>
              <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>{lbl}</div>
              <div style={{ fontSize: 16, fontWeight: 700, marginTop: 4, color: lbl === 'Tổng cộng' ? 'var(--text-info)' : 'var(--text-primary)' }}>
                {val}
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Daily Trend Bar Chart */}
      {daily.length > 0 && (
        <div className="settings-group" style={{ padding: 20, marginBottom: 16 }}>
          <h4 style={{ margin: '0 0 14px', fontSize: 14.5 }}>Xu hướng tiêu thụ Token theo ngày</h4>
          <div className="switchacc-daily-chart">
            {daily.map((d) => {
              const pct = Math.max(4, Math.round((d.totalTokens / maxDayTokens) * 100));
              return (
                <div key={d.date} className="switchacc-daily-col" title={`${d.date}: ${formatTokensShort(d.totalTokens)} (${d.turns} lượt)`}>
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
          <h4 style={{ margin: '0 0 12px', fontSize: 14.5 }}>Phân bổ theo Model</h4>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {data.byModel.map((m) => {
              const share = data.totalTokens > 0 ? Math.round((m.totalTokens / data.totalTokens) * 1000) / 10 : 0;
              return (
                <div key={m.model} className="switchacc-history-row">
                  <div style={{ display: 'grid', gridTemplateColumns: '2fr repeat(5, 1fr)', gap: 8, alignItems: 'center', fontSize: 12.5 }}>
                    <strong style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{m.model}</strong>
                    <span>Vào: {formatTokensShort(m.inputTokens)}</span>
                    <span>Ra: {formatTokensShort(m.outputTokens)}</span>
                    <span>Đệm: {formatTokensShort(m.cacheTotal)}</span>
                    <strong style={{ color: 'var(--text-info)' }}>Tổng: {formatTokensShort(m.totalTokens)} ({share}%)</strong>
                    <span style={{ textAlign: 'right', color: 'var(--text-muted)' }}>{m.turns} lượt</span>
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
            <h4 style={{ margin: 0, fontSize: 14.5 }}>Danh sách phiên gần đây ({filteredSessions.length})</h4>
            <div style={{ display: 'flex', gap: 8 }}>
              <input
                className="switchacc-input"
                style={{ width: 200, height: 32, padding: '0 10px' }}
                placeholder="Tìm ID phiên hoặc model..."
                value={sessionQuery}
                onChange={(e) => setSessionQuery(e.target.value)}
              />
              <select
                className="switchacc-toolbar-select"
                style={{ height: 32 }}
                value={modelFilter}
                onChange={(e) => setModelFilter(e.target.value)}
              >
                <option value="ALL">Tất cả Model</option>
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
                <span>Tổng: <strong>{formatTokensShort(s.totalTokens)}</strong></span>
                <span>{s.turns} lượt</span>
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
              <div style={{ fontWeight: 600, fontSize: 15 }}>Nhà cung cấp mô hình (Codex Model Providers)</div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                Quản lý endpoint OpenAI chính thức và các nhà cung cấp API tương thích cho Codex
              </div>
            </div>
          </div>
          <button type="button" className="btn btn-primary btn-sm" onClick={() => setOpen(true)}>
            <Plus size={14} />
            <span>Thêm nhà cung cấp</span>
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
                  {p.enabled ? 'Đang bật' : 'Đã tắt'}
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
                  {p.enabled ? 'Tắt' : 'Bật'}
                </button>
                {p.id !== 'openai_official' && (
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      const res = await api.mutateCodexProvider({ action: 'delete', id: p.id });
                      setItems(res.items || []);
                      onToast('Đã xóa nhà cung cấp');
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
              <h3>Thêm nhà cung cấp mô hình Codex</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <input className="switchacc-input" placeholder="Tên hiển thị (ví dụ: OpenRouter / Relay)" value={name} onChange={(e) => setName(e.target.value)} />
              <input className="switchacc-input" placeholder="Base URL (https://api.example.com/v1)" value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} />
              <input className="switchacc-input" placeholder="API Key (sk-...)" value={apiKey} onChange={(e) => setApiKey(e.target.value)} />
              <select className="switchacc-input" value={wireApi} onChange={(e) => setWireApi(e.target.value)}>
                <option value="responses">OpenAI Responses API</option>
                <option value="chat_completions">Chat Completions API</option>
              </select>
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setOpen(false)}>Hủy</button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={async () => {
                  if (!name.trim() || !baseUrl.trim()) return;
                  const res = await api.mutateCodexProvider({ action: 'create', name, baseUrl, apiKey, wireApi });
                  setItems(res.items || []);
                  setName(''); setBaseUrl(''); setApiKey('');
                  setOpen(false);
                  onToast('Đã thêm nhà cung cấp mô hình');
                }}
              >
                Lưu nhà cung cấp
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export function CodexQuotaHistorySubView({ onToast }: { onToast: (msg: string) => void }) {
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
            <span>Lịch sử hạn mức & chuyển đổi Codex</span>
          </h3>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => { void load(); onToast('Đã làm mới lịch sử'); }}>
            <RefreshCw size={13} />
            <span>Làm mới</span>
          </button>
        </div>

        {swHist.length === 0 && wkHist.length === 0 ? (
          <div style={{ padding: 24, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
            Chưa có bản ghi lịch sử chuyển đổi hoặc đánh thức hạn mức nào cho Codex.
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
              placeholder={`Tìm phiên bản ${platformLabel}...`}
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
            <span>+ Tạo phiên bản mới</span>
          </button>
          <button type="button" className="btn btn-secondary icon-only" onClick={() => void load()} title="Làm mới">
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
                {it.isDefault && <span className="current-tag">Mặc định</span>}
                <span className={`switchacc-gw-status${it.running ? ' is-running' : ''}`}>
                  {it.running ? 'Đang chạy' : 'Đã dừng'}
                </span>
              </div>
              <div style={{ display: 'flex', gap: 6 }}>
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  onClick={onSyncLocal}
                  title="Đồng bộ / Khởi chạy phiên"
                >
                  <Play size={13} />
                  <span>Đồng bộ</span>
                </button>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={() => void api.mutateInstance({ action: 'openDir', platform, dataDir: it.dataDir })}
                >
                  <FolderOpen size={13} />
                  <span>Thư mục</span>
                </button>
                {!it.isDefault && (
                  <>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      title="Nhân bản phiên bản"
                      onClick={async () => {
                        const res = await api.mutateInstance({ action: 'duplicate', id: it.id, platform });
                        if (res.items) setItems(res.items);
                        onToast(res.message || 'Đã nhân bản phiên bản');
                      }}
                    >
                      <Copy size={13} />
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      title="Sửa tên phiên bản"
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
                      title="Xóa phiên bản"
                      onClick={async () => {
                        const res = await api.mutateInstance({ action: 'delete', id: it.id, platform });
                        if (res.items) setItems(res.items);
                        onToast(res.message || 'Đã xóa phiên bản');
                      }}
                    >
                      <Trash2 size={13} />
                    </button>
                  </>
                )}
              </div>
            </div>
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 2fr auto', gap: 10, marginTop: 10, fontSize: 12.5, color: 'var(--text-secondary)' }}>
              <span>Tài khoản gắn: <strong>{it.bindAccount || 'Chưa gắn'}</strong></span>
              <span style={{ fontFamily: 'monospace', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={it.dataDir}>
                Thư mục: {it.dataDir || '-'}
              </span>
              <span style={{ color: 'var(--text-muted)' }}>{it.createdAt}</span>
            </div>
          </div>
        ))}
      </div>

      {renameTarget && (
        <PromptDialog
          title="Đổi tên phiên bản"
          label="Nhập tên mới cho phiên bản:"
          initialValue={renameTarget.name}
          placeholder="Tên phiên bản"
          confirmLabel="Cập nhật"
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
            onToast(res.message || 'Đã cập nhật phiên bản');
          }}
          onCancel={() => setRenameTarget(null)}
        />
      )}

      {modalOpen && (
        <div className="switchacc-modal-backdrop" onClick={() => setModalOpen(false)}>
          <div className="switchacc-modal" onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>Tạo phiên bản {platformLabel} mới</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setModalOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <input
                className="switchacc-input"
                placeholder="Tên phiên bản (ví dụ: Workspace dự án A)"
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
              <select
                className="switchacc-input"
                value={bindAccount}
                onChange={(e) => setBindAccount(e.target.value)}
              >
                <option value="">-- Chọn tài khoản gắn (tùy chọn) --</option>
                {accounts.map((em) => (
                  <option key={em} value={em}>
                    {em}
                  </option>
                ))}
              </select>
              <input
                className="switchacc-input"
                placeholder="Thư mục dữ liệu riêng (để trống sẽ tự tạo)"
                value={dataDir}
                onChange={(e) => setDataDir(e.target.value)}
              />
              <input
                className="switchacc-input"
                placeholder="Tham số khởi chạy thêm (tùy chọn)"
                value={extraArgs}
                onChange={(e) => setExtraArgs(e.target.value)}
              />
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setModalOpen(false)}>
                Hủy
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
                  onToast(res.message || 'Đã tạo phiên bản mới');
                }}
              >
                Tạo phiên bản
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
    if (m === 'quota_reset') return 'Khi đặt lại hạn mức';
    if (m === 'startup') return 'Khi khởi động';
    return 'Định kỳ theo phút';
  };

  return (
    <div className="settings-container" style={{ maxWidth: 1120, paddingTop: 16, paddingBottom: 28 }}>
      <div className="settings-group" style={{ padding: 18, marginBottom: 14 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <AlarmClock size={18} />
            <div>
              <div style={{ fontWeight: 600, fontSize: 15 }}>Nhiệm vụ đánh thức - {platformLabel}</div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                Tự động kiểm tra và đánh thức hạn mức · Lần chạy cuối: {cfg.lastRunAt || 'Chưa chạy'}
              </div>
            </div>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <label className="switch" title="Bật/Tắt bộ lập lịch tổng">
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
                  onToast(e.target.checked ? 'Đã bật bộ lập lịch đánh thức' : 'Đã tắt bộ lập lịch');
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
                onToast(res.message || 'Đã chạy kiểm tra đánh thức');
              }}
            >
              <Play size={13} />
              <span>Chạy ngay</span>
            </button>
            <button
              type="button"
              className="btn btn-primary btn-sm"
              onClick={() => {
                setTaskName(`Đánh thức ${platformLabel}`);
                setTriggerMode('scheduled');
                setIntervalMinutes(30);
                setPrompt('hi');
                setModalOpen(true);
              }}
            >
              <span>+ Tạo nhiệm vụ</span>
            </button>
          </div>
        </div>
      </div>

      {tasks.length === 0 ? (
        <div className="settings-group" style={{ padding: 28, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
          Chưa có nhiệm vụ đánh thức nào. Nhấn <strong>+ Tạo nhiệm vụ</strong> để thêm lịch đánh thức theo chu kỳ, khi khởi động hoặc khi đặt lại hạn mức.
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
                    <span className="switchacc-gw-chip">Mỗi {tk.intervalMinutes} phút</span>
                  )}
                  <span className={`switchacc-gw-status${tk.enabled ? ' is-running' : ''}`}>
                    {tk.enabled ? 'Đang bật' : 'Đã tắt'}
                  </span>
                </div>
                <div style={{ display: 'flex', gap: 6 }}>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      const res = await api.mutateWakeupTask({ action: 'run', id: tk.id, platform });
                      setTasks(res.items || []);
                      onToast(res.message || 'Đã chạy nhiệm vụ');
                    }}
                  >
                    <Play size={13} />
                    <span>Chạy</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      const res = await api.mutateWakeupTask({ action: 'toggle', id: tk.id, platform });
                      setTasks(res.items || []);
                    }}
                  >
                    <span>{tk.enabled ? 'Tắt' : 'Bật'}</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      const res = await api.mutateWakeupTask({ action: 'delete', id: tk.id, platform });
                      setTasks(res.items || []);
                      onToast(res.message || 'Đã xóa nhiệm vụ');
                    }}
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 8, fontSize: 12, color: 'var(--text-secondary)' }}>
                <span>Prompt: <code>{tk.prompt}</code> · Áp dụng: {tk.accounts?.length ? `${tk.accounts.length} tài khoản` : `Tất cả (${accounts.length})`}</span>
                <span>Lần cuối: {tk.lastRunAt || 'Chưa chạy'} ({tk.lastStatus})</span>
              </div>
            </div>
          ))}
        </div>
      )}

      {modalOpen && (
        <div className="switchacc-modal-backdrop" onClick={() => setModalOpen(false)}>
          <div className="switchacc-modal" onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>Tạo nhiệm vụ đánh thức - {platformLabel}</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setModalOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <input
                className="switchacc-input"
                placeholder="Tên nhiệm vụ"
                value={taskName}
                onChange={(e) => setTaskName(e.target.value)}
              />
              <select
                className="switchacc-input"
                value={triggerMode}
                onChange={(e) => setTriggerMode(e.target.value as any)}
              >
                <option value="scheduled">Định kỳ theo phút</option>
                <option value="quota_reset">Khi đặt lại hạn mức</option>
                <option value="startup">Khi khởi động ứng dụng</option>
              </select>
              {triggerMode === 'scheduled' && (
                <select
                  className="switchacc-input"
                  value={intervalMinutes}
                  onChange={(e) => setIntervalMinutes(Number(e.target.value))}
                >
                  <option value={5}>Mỗi 5 phút</option>
                  <option value={15}>Mỗi 15 phút</option>
                  <option value={30}>Mỗi 30 phút</option>
                  <option value={60}>Mỗi 60 phút</option>
                </select>
              )}
              <input
                className="switchacc-input"
                placeholder="Prompt đánh thức (mặc định: hi)"
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
              />
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setModalOpen(false)}>
                Hủy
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
                  onToast(res.message || 'Đã tạo nhiệm vụ đánh thức');
                }}
              >
                Lưu nhiệm vụ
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
      onToast(res.message || 'Đã hoàn tất kiểm tra xác minh');
    } catch (e: any) {
      onToast(`Kiểm tra lỗi: ${e?.message || e}`);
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
              <span>Yêu cầu xác minh - {platformLabel}</span>
            </h3>
            <div style={{ fontSize: 12, color: 'var(--text-muted)', marginTop: 4 }}>
              Tổng {allAccounts.length} tài khoản · Hợp lệ: {okCount} · Cần xác minh / Lỗi: {issueCount}
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <div className="switchacc-range-pills">
              <button
                type="button"
                className={`switchacc-range-pill${filter === 'all' ? ' active' : ''}`}
                onClick={() => setFilter('all')}
              >
                Tất cả ({allAccounts.length})
              </button>
              <button
                type="button"
                className={`switchacc-range-pill${filter === 'ok' ? ' active' : ''}`}
                onClick={() => setFilter('ok')}
              >
                Thành công ({okCount})
              </button>
              <button
                type="button"
                className={`switchacc-range-pill${filter === 'issue' ? ' active' : ''}`}
                onClick={() => setFilter('issue')}
              >
                Cần xác minh ({issueCount})
              </button>
            </div>

            <button
              type="button"
              className="btn btn-primary btn-sm"
              onClick={() => void handleRunBatch()}
              disabled={running}
            >
              <RefreshCw size={13} className={running ? 'loading-spinner' : ''} />
              <span>Kiểm tra toàn bộ</span>
            </button>
          </div>
        </div>
      </div>

      {visible.length === 0 ? (
        <div className="settings-group" style={{ padding: 24, display: 'flex', alignItems: 'center', gap: 8, color: 'var(--success)', fontSize: 13.5 }}>
          <CheckCircle2 size={16} />
          <span>Không có tài khoản nào trong mục lọc này.</span>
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
                    {it.error ? 'Cần xác minh / Lỗi' : 'Hợp lệ'}
                  </span>
                </div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span style={{ fontSize: 11.5, color: 'var(--text-muted)', marginRight: 6 }}>
                    {it.lastUpdated || '-'}
                  </span>
                  <button type="button" className="btn btn-secondary btn-sm" onClick={() => onRefreshOne(it.email)}>
                    <RefreshCw size={13} />
                    <span>Thử làm mới</span>
                  </button>
                  {it.error && (
                    <button type="button" className="btn btn-primary btn-sm" onClick={() => onReauth(it.email)}>
                      <span>Xác thực lại OAuth</span>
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
