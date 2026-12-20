import { useEffect, useMemo, useState } from 'react';
import {
  Server,
  FolderPlus,
  Search,
  Filter,
  Tag,
  X,
} from 'lucide-react';
import { CodexIcon } from '../icons/CodexIcon';
import { RobotIcon } from '../icons/RobotIcon';
import { api, type AccountPool } from '../api';
import { useI18n } from '../utils/i18n';

export interface ApiCollectionAccountItem {
  id: string;
  email: string;
  platform: 'antigravity' | 'codex';
  tier: string;
  disabled: boolean;
  isCurrent: boolean;
  tags: string[];
  pct5h: number | null;
  pctWeekly: number | null;
}

interface StoredCollectionConfig {
  stickyEnabled: boolean;
  stickySeconds: number;
  notifyMode: 'notify' | 'silent' | 'auto';
  mapSessionId: boolean;
  strategy: 'auto' | 'highest_quota' | 'round_robin';
  members: Record<
    string,
    {
      selected: boolean;
      priority: 'normal' | 'high' | 'low';
      imageMode: 'default' | 'on' | 'off';
    }
  >;
}

const DEFAULT_CONFIG: StoredCollectionConfig = {
  stickyEnabled: true,
  stickySeconds: 3600,
  notifyMode: 'notify',
  mapSessionId: true,
  strategy: 'auto',
  members: {},
};

function loadCollectionConfig(storageKey: string): StoredCollectionConfig {
  try {
    const raw = localStorage.getItem(storageKey);
    if (!raw) return { ...DEFAULT_CONFIG, members: {} };
    const parsed = JSON.parse(raw);
    return {
      ...DEFAULT_CONFIG,
      ...parsed,
      members: parsed?.members && typeof parsed.members === 'object' ? parsed.members : {},
    };
  } catch {
    return { ...DEFAULT_CONFIG, members: {} };
  }
}

function maskEmail(email: string, mask: boolean): string {
  if (!mask) return email;
  const idx = email.indexOf('@');
  if (idx <= 2) return email;
  const local = email.slice(0, idx);
  const dom = email.slice(idx + 1);
  return `${local.slice(0, 2)}***${local.slice(-1)}@${dom.slice(0, 1)}***${dom.slice(-4)}`;
}

interface ApiCollectionModalProps {
  accountPool?: AccountPool | null;
  onReload: () => Promise<void>;
  platform: 'antigravity' | 'codex';
  accounts: ApiCollectionAccountItem[];
  maskEmails: boolean;
  onClose: () => void;
  onSaved: (count: number) => void;
}

export function ApiCollectionModal({
  accountPool,
  onReload,
  platform,
  accounts,
  maskEmails,
  onClose,
  onSaved,
}: ApiCollectionModalProps) {
  const { tr } = useI18n();
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState('');
  const storageKey = `switchacc.apiCollection.${platform}`;
  const [cfg, setCfg] = useState<StoredCollectionConfig>(() => {
    const loaded = loadCollectionConfig(storageKey);
    const nextMembers = { ...loaded.members };
    for (const acc of accounts) {
      if (accountPool != null) {
        const key = acc.email.trim().toLowerCase();
        nextMembers[acc.id] = {
          selected: Object.hasOwn(accountPool, key),
          priority: accountPool[key] ?? 'normal',
          imageMode: nextMembers[acc.id]?.imageMode ?? 'default',
        };
      } else if (!nextMembers[acc.id]) {
        nextMembers[acc.id] = {
          selected: !acc.disabled,
          priority: 'normal',
          imageMode: 'default',
        };
      }
    }
    return { ...loaded, members: nextMembers };
  });

  const [search, setSearch] = useState('');
  const [tierFilter, setTierFilter] = useState<string>('ALL');
  const [tagFilter, setTagFilter] = useState<string>('ALL');

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const allTags = useMemo(() => {
    const set = new Set<string>();
    accounts.forEach((a) => (a.tags || []).forEach((t) => set.add(t)));
    return Array.from(set).sort();
  }, [accounts]);

  const allTiers = useMemo(() => {
    const set = new Set<string>();
    accounts.forEach((a) => set.add((a.tier || 'FREE').toUpperCase()));
    return Array.from(set).sort();
  }, [accounts]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return accounts.filter((a) => {
      if (tierFilter !== 'ALL' && (a.tier || 'FREE').toUpperCase() !== tierFilter) return false;
      if (tagFilter !== 'ALL' && !(a.tags || []).includes(tagFilter)) return false;
      if (q && !a.email.toLowerCase().includes(q) && !(a.tier || '').toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  }, [accounts, search, tierFilter, tagFilter]);

  const allFilteredSelected =
    filtered.length > 0 && filtered.every((a) => Boolean(cfg.members[a.id]?.selected));

  const toggleAllFiltered = () => {
    const targetVal = !allFilteredSelected;
    setCfg((prev) => {
      const nextMembers = { ...prev.members };
      for (const a of filtered) {
        const cur = nextMembers[a.id] || { selected: false, priority: 'normal', imageMode: 'default' };
        nextMembers[a.id] = { ...cur, selected: targetVal };
      }
      return { ...prev, members: nextMembers };
    });
  };

  const updateMember = (
    id: string,
    patch: Partial<{ selected: boolean; priority: 'normal' | 'high' | 'low'; imageMode: 'default' | 'on' | 'off' }>,
  ) => {
    setCfg((prev) => {
      const cur = prev.members[id] || { selected: false, priority: 'normal', imageMode: 'default' };
      return {
        ...prev,
        members: {
          ...prev.members,
          [id]: { ...cur, ...patch },
        },
      };
    });
  };

  const summaryStats = useMemo(() => {
    let sum5h = 0;
    let cnt5h = 0;
    let sumW = 0;
    let cntW = 0;
    for (const a of accounts) {
      if (typeof a.pct5h === 'number') {
        sum5h += a.pct5h;
        cnt5h++;
      }
      if (typeof a.pctWeekly === 'number') {
        sumW += a.pctWeekly;
        cntW++;
      }
    }
    const avg5 = cnt5h ? Math.round(sum5h / cnt5h) : 0;
    const avgW = cntW ? Math.round(sumW / cntW) : 0;
    return tr(
      `Tất cả (${accounts.length}) · 5h ${avg5}% · Tuần ${avgW}%`,
      `All (${accounts.length}) · 5h ${avg5}% · Weekly ${avgW}%`,
      `全部 (${accounts.length}) · 5小时 ${avg5}% · 周 ${avgW}%`,
    );
  }, [accounts, tr]);

  const handleSave = async () => {
    if (saving) return;
    setSaving(true);
    setSaveError('');
    const members: AccountPool = {};
    for (const account of accounts) {
      const member = cfg.members[account.id];
      if (member?.selected) members[account.email.trim().toLowerCase()] = member.priority;
    }
    try {
      await api.saveAccountPool(platform, members);
      await onReload();
      onSaved(Object.keys(members).length);
      onClose();
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : tr('Không thể lưu', 'Save failed', '保存失败'));
    } finally {
      setSaving(false);
    }
  };

  const pctBadgeStyle = (v: number | null) => {
    if (v === null) return { color: 'var(--text-muted)', borderColor: 'var(--border)' };
    if (v >= 60) return { color: '#a0ceae', borderColor: 'rgba(160, 206, 174, 0.35)', background: 'rgba(160, 206, 174, 0.1)' };
    if (v >= 20) return { color: '#e1c28d', borderColor: 'rgba(225, 194, 141, 0.35)', background: 'rgba(225, 194, 141, 0.1)' };
    return { color: '#e4a2a2', borderColor: 'rgba(228, 162, 162, 0.35)', background: 'rgba(228, 162, 162, 0.1)' };
  };

  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div
        className="switchacc-modal"
        style={{ width: 'min(920px, 95vw)', maxHeight: '88vh', display: 'flex', flexDirection: 'column' }}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="switchacc-modal-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <div
              style={{
                width: 30,
                height: 30,
                borderRadius: 8,
                background: 'rgba(99, 131, 160, 0.22)',
                border: '1px solid rgba(122, 154, 181, 0.4)',
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                color: '#a1c6e4',
              }}
            >
              <Server size={16} />
            </div>
            <h3>{tr('Thêm vào dịch vụ API', 'Add to API Service', '添加到 API 服务')}</h3>
          </div>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>

        <div className="switchacc-modal-body" style={{ overflowY: 'auto', gap: 12 }}>
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 8,
              fontSize: 13.5,
              fontWeight: 600,
              color: 'var(--text-primary)',
            }}
          >
            <FolderPlus size={15} style={{ color: '#a1c6e4' }} />
            <span>{tr('Thành viên bộ sưu tập', 'Collection Members', '集合成员')}</span>
          </div>

          {/* Sticky session + notification + session mapping + strategy bar */}
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 10,
              flexWrap: 'wrap',
              padding: '10px 12px',
              borderRadius: 10,
              background: 'var(--bg-primary)',
              border: '1px solid var(--border-light)',
              fontSize: 12.5,
            }}
          >
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
              <input
                type="checkbox"
                disabled checked={cfg.stickyEnabled}
                onChange={(e) => setCfg((p) => ({ ...p, stickyEnabled: e.target.checked }))}
              />
              <span>{tr('Gắn phiên', 'Sticky Session', '会话粘滞')}</span>
            </label>
            <input
              type="number"
              min={60}
              max={86400}
              className="switchacc-input"
              style={{ width: 76, height: 30, padding: '0 8px' }}
              disabled value={cfg.stickySeconds}
              onChange={(e) =>
                setCfg((p) => ({ ...p, stickySeconds: Math.max(60, Number(e.target.value) || 3600) }))
              }
            />
            <span style={{ color: 'var(--text-muted)' }}>{tr('giây', 'sec', '秒')}</span>

            <span style={{ color: 'var(--text-secondary)', marginLeft: 4 }}>
              {tr('Thông báo đổi tài khoản', 'Switch Notice', '切换通知')}
            </span>
            <select
              className="switchacc-toolbar-select"
              style={{ height: 30 }}
              disabled value={cfg.notifyMode}
              onChange={(e) => setCfg((p) => ({ ...p, notifyMode: e.target.value as any }))}
            >
              <option value="notify">{tr('Nhắc nhở', 'Notify', '提醒')}</option>
              <option value="silent">{tr('Im lặng', 'Silent', '静默')}</option>
              <option value="auto">{tr('Tự động', 'Auto', '自动')}</option>
            </select>

            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, cursor: 'pointer', marginLeft: 4 }}>
              <input
                type="checkbox"
                disabled checked={cfg.mapSessionId}
                onChange={(e) => setCfg((p) => ({ ...p, mapSessionId: e.target.checked }))}
              />
              <span>{tr('Ánh xạ ID phiên', 'Map Session ID', '映射会话 ID')}</span>
            </label>

            <select
              className="switchacc-toolbar-select"
              style={{ height: 30, maxWidth: 195 }}
              disabled value={cfg.strategy}
              onChange={(e) => setCfg((p) => ({ ...p, strategy: e.target.value as any }))}
            >
              <option value="auto">{tr('Tự động (khuyến nghị)', 'Auto (Recommended)', '自动（推荐）')}</option>
              <option value="highest_quota">{tr('Ưu tiên hạn mức cao', 'Highest Quota First', '优先高配额')}</option>
              <option value="round_robin">{tr('Xoay vòng (Round-robin)', 'Round-robin', '轮询 (Round-robin)')}</option>
            </select>
          </div>

          {/* Search + Filter strip */}
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <div className="search-box" style={{ flex: '1 1 200px', minWidth: 170 }}>
              <Search size={14} className="search-icon" />
              <input
                type="text"
                placeholder={tr('Tìm kiếm tài khoản...', 'Search accounts...', '搜索账号...')}
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>

            <span
              className="switchacc-gw-chip"
              style={{ height: 34, display: 'inline-flex', alignItems: 'center', gap: 6, padding: '0 10px' }}
            >
              <Filter size={12} />
              <span>{summaryStats}</span>
            </span>

            <select
              className="switchacc-toolbar-select"
              value={tagFilter}
              onChange={(e) => setTagFilter(e.target.value)}
            >
              <option value="ALL">{tr('Lọc thẻ', 'Filter Tags', '筛选标签')}</option>
              {allTags.map((tg) => (
                <option key={tg} value={tg}>
                  {tg}
                </option>
              ))}
            </select>

            <select
              className="switchacc-toolbar-select"
              value={tierFilter}
              onChange={(e) => setTierFilter(e.target.value)}
            >
              <option value="ALL">{tr('Tất cả gói', 'All Tiers', '全部套餐')}</option>
              {allTiers.map((tierItem) => (
                <option key={tierItem} value={tierItem}>
                  {tierItem}
                </option>
              ))}
            </select>
          </div>

          {/* Select all header bar */}
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              padding: '8px 12px',
              borderRadius: 9,
              background: 'var(--bg-primary)',
              border: '1px solid var(--border-light)',
              fontSize: 12.5,
              color: 'var(--text-secondary)',
            }}
          >
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
              <input
                type="checkbox"
                checked={allFilteredSelected}
                onChange={toggleAllFiltered}
              />
              <span>
                {tr(
                  `Chọn tất cả (${filtered.length} tài khoản)`,
                  `Select All (${filtered.length} accounts)`,
                  `全选（${filtered.length} 个账号）`,
                )}
              </span>
            </label>
            <span>
              {tr('Đã chọn:', 'Selected:', '已选：')}{' '}
              <strong style={{ color: 'var(--text-primary)' }}>
                {accounts.filter((a) => cfg.members[a.id]?.selected).length} / {accounts.length}
              </strong>
            </span>
          </div>

          {/* Account rows */}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {filtered.length === 0 ? (
              <div style={{ padding: 24, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
                {tr('Không có tài khoản nào phù hợp bộ lọc.', 'No accounts match the filter.', '没有符合筛选条件的账号。')}
              </div>
            ) : (
              filtered.map((acc) => {
                const m = cfg.members[acc.id] || {
                  selected: false,
                  priority: 'normal',
                  imageMode: 'default',
                };
                const tier = (acc.tier || 'FREE').toUpperCase();
                return (
                  <div
                    key={acc.id}
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: 10,
                      flexWrap: 'wrap',
                      padding: '10px 12px',
                      borderRadius: 10,
                      background: m.selected ? 'rgba(54, 83, 110, 0.22)' : 'var(--bg-primary)',
                      border: `1px solid ${m.selected ? 'rgba(122, 154, 181, 0.55)' : 'var(--border-light)'}`,
                      transition: 'background 0.15s ease, border-color 0.15s ease',
                    }}
                  >
                    <label
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: 8,
                        minWidth: 190,
                        flex: '1 1 200px',
                        cursor: 'pointer',
                      }}
                    >
                      <input
                        type="checkbox"
                        checked={m.selected}
                        onChange={(e) => updateMember(acc.id, { selected: e.target.checked })}
                      />
                      {acc.platform === 'antigravity' ? <RobotIcon size={15} /> : <CodexIcon size={15} />}
                      <span
                        style={{
                          fontWeight: 600,
                          fontSize: 13,
                          color: 'var(--text-primary)',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                        title={maskEmail(acc.email, maskEmails)}
                      >
                        {maskEmail(acc.email, maskEmails)}
                      </span>
                    </label>

                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                      <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                        {tr('Ưu tiên', 'Priority', '优先级')}
                      </span>
                      <select
                        className="switchacc-toolbar-select"
                        style={{ height: 28, fontSize: 11.5 }}
                        value={m.priority}
                        onChange={(e) => updateMember(acc.id, { priority: e.target.value as any })}
                      >
                        <option value="normal">{tr('Bình thường', 'Normal', '普通')}</option>
                        <option value="high">{tr('Cao', 'High', '高')}</option>
                        <option value="low">{tr('Thấp', 'Low', '低')}</option>
                      </select>

                      <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                        {tr('Hình ảnh', 'Images', '图像')}
                      </span>
                      <select
                        className="switchacc-toolbar-select"
                        style={{ height: 28, fontSize: 11.5 }}
                        disabled value={m.imageMode}
                        onChange={(e) => updateMember(acc.id, { imageMode: e.target.value as any })}
                      >
                        <option value="default">{tr('Mặc định', 'Default', '默认')}</option>
                        <option value="on">{tr('Bật', 'On', '开启')}</option>
                        <option value="off">{tr('Tắt', 'Off', '关闭')}</option>
                      </select>

                      <span className={`tier-badge ${tier.toLowerCase()}`}>{tier}</span>

                      {typeof acc.pct5h === 'number' && (
                        <span
                          className="switchacc-gw-chip"
                          style={{ fontSize: 11.5, ...pctBadgeStyle(acc.pct5h) }}
                        >
                          {tr('5h', '5h', '5小时')} {Math.round(acc.pct5h)}%
                        </span>
                      )}
                      {typeof acc.pctWeekly === 'number' && (
                        <span
                          className="switchacc-gw-chip"
                          style={{ fontSize: 11.5, ...pctBadgeStyle(acc.pctWeekly) }}
                        >
                          {tr('Tuần', 'Weekly', '周')} {Math.round(acc.pctWeekly)}%
                        </span>
                      )}
                      {acc.tags.length > 0 && (
                        <span className="switchacc-gw-chip" style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                          <Tag size={10} />
                          <span>{acc.tags[0]}</span>
                        </span>
                      )}
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </div>

        <div className="switchacc-modal-footer">
          {saveError && <span role="alert" style={{ color: 'var(--danger)' }}>{saveError}</span>}
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            {tr('Hủy', 'Cancel', '取消')}
          </button>
          <button type="button" className="btn btn-primary" disabled={saving} onClick={handleSave}>
            {tr('Lưu bộ', 'Save Collection', '保存集合')}
          </button>
        </div>
      </div>
    </div>
  );
}
