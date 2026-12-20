import { useEffect, useMemo, useState } from 'react';
import {
  Server,
  FolderPlus,
  Search,
  Filter,
  Tag,
  X,
} from 'lucide-react';
import { RobotIcon } from '../icons/RobotIcon';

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
  platform: 'antigravity' | 'codex';
  accounts: ApiCollectionAccountItem[];
  maskEmails: boolean;
  onClose: () => void;
  onSaved: (count: number) => void;
}

export function ApiCollectionModal({
  platform,
  accounts,
  maskEmails,
  onClose,
  onSaved,
}: ApiCollectionModalProps) {
  const storageKey = `switchacc.apiCollection.${platform}`;
  const [cfg, setCfg] = useState<StoredCollectionConfig>(() => {
    const loaded = loadCollectionConfig(storageKey);
    const nextMembers = { ...loaded.members };
    for (const acc of accounts) {
      if (!nextMembers[acc.id]) {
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
    return `Tất cả (${accounts.length}) · 5h ${avg5}% · Tuần ${avgW}%`;
  }, [accounts]);

  const handleSave = () => {
    try {
      localStorage.setItem(storageKey, JSON.stringify(cfg));
    } catch {
      // ignore storage quota errors
    }
    const selectedCount = accounts.filter((a) => cfg.members[a.id]?.selected).length;
    onSaved(selectedCount);
    onClose();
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
            <h3>Thêm vào dịch vụ API</h3>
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
            <span>Thành viên bộ sưu tập</span>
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
                checked={cfg.stickyEnabled}
                onChange={(e) => setCfg((p) => ({ ...p, stickyEnabled: e.target.checked }))}
              />
              <span>Gắn phiên</span>
            </label>
            <input
              type="number"
              min={60}
              max={86400}
              className="switchacc-input"
              style={{ width: 76, height: 30, padding: '0 8px' }}
              value={cfg.stickySeconds}
              onChange={(e) =>
                setCfg((p) => ({ ...p, stickySeconds: Math.max(60, Number(e.target.value) || 3600) }))
              }
            />
            <span style={{ color: 'var(--text-muted)' }}>giây</span>

            <span style={{ color: 'var(--text-secondary)', marginLeft: 4 }}>Thông báo đổi tài khoản</span>
            <select
              className="switchacc-toolbar-select"
              style={{ height: 30 }}
              value={cfg.notifyMode}
              onChange={(e) => setCfg((p) => ({ ...p, notifyMode: e.target.value as any }))}
            >
              <option value="notify">Nhắc nhở</option>
              <option value="silent">Im lặng</option>
              <option value="auto">Tự động</option>
            </select>

            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, cursor: 'pointer', marginLeft: 4 }}>
              <input
                type="checkbox"
                checked={cfg.mapSessionId}
                onChange={(e) => setCfg((p) => ({ ...p, mapSessionId: e.target.checked }))}
              />
              <span>Ánh xạ ID phiên</span>
            </label>

            <select
              className="switchacc-toolbar-select"
              style={{ height: 30, maxWidth: 195 }}
              value={cfg.strategy}
              onChange={(e) => setCfg((p) => ({ ...p, strategy: e.target.value as any }))}
            >
              <option value="auto">Tự động (khuyến nghị)</option>
              <option value="highest_quota">Ưu tiên hạn mức cao</option>
              <option value="round_robin">Xoay vòng (Round-robin)</option>
            </select>
          </div>

          {/* Search + Filter strip */}
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <div className="search-box" style={{ flex: '1 1 200px', minWidth: 170 }}>
              <Search size={14} className="search-icon" />
              <input
                type="text"
                placeholder="Tìm kiếm tài khoản..."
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
              <option value="ALL">Lọc thẻ</option>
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
              <option value="ALL">Tất cả gói</option>
              {allTiers.map((tr) => (
                <option key={tr} value={tr}>
                  {tr}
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
              <span>Chọn tất cả ({filtered.length} tài khoản)</span>
            </label>
            <span>
              Đã chọn:{' '}
              <strong style={{ color: 'var(--text-primary)' }}>
                {accounts.filter((a) => cfg.members[a.id]?.selected).length} / {accounts.length}
              </strong>
            </span>
          </div>

          {/* Account rows */}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {filtered.length === 0 ? (
              <div style={{ padding: 24, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
                Không có tài khoản nào phù hợp bộ lọc.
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
                      <RobotIcon
                        kind={acc.platform === 'antigravity' ? 'antigravity' : 'codex'}
                        size={15}
                      />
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
                      <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>Ưu tiên</span>
                      <select
                        className="switchacc-toolbar-select"
                        style={{ height: 28, fontSize: 11.5 }}
                        value={m.priority}
                        onChange={(e) => updateMember(acc.id, { priority: e.target.value as any })}
                      >
                        <option value="normal">Bình thường</option>
                        <option value="high">Cao</option>
                        <option value="low">Thấp</option>
                      </select>

                      <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>Hình ảnh</span>
                      <select
                        className="switchacc-toolbar-select"
                        style={{ height: 28, fontSize: 11.5 }}
                        value={m.imageMode}
                        onChange={(e) => updateMember(acc.id, { imageMode: e.target.value as any })}
                      >
                        <option value="default">Mặc định</option>
                        <option value="on">Bật</option>
                        <option value="off">Tắt</option>
                      </select>

                      <span className={`tier-badge ${tier.toLowerCase()}`}>{tier}</span>

                      {typeof acc.pct5h === 'number' && (
                        <span
                          className="switchacc-gw-chip"
                          style={{ fontSize: 11.5, ...pctBadgeStyle(acc.pct5h) }}
                        >
                          5h {Math.round(acc.pct5h)}%
                        </span>
                      )}
                      {typeof acc.pctWeekly === 'number' && (
                        <span
                          className="switchacc-gw-chip"
                          style={{ fontSize: 11.5, ...pctBadgeStyle(acc.pctWeekly) }}
                        >
                          Tuần {Math.round(acc.pctWeekly)}%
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
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            Hủy
          </button>
          <button type="button" className="btn btn-primary" onClick={handleSave}>
            Lưu bộ
          </button>
        </div>
      </div>
    </div>
  );
}
