import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Search,
  LayoutGrid,
  List,
  Rows3,
  RefreshCw,
  Plus,
  Play,
  Trash2,
  Eye,
  EyeOff,
  Power,
  Clock,
  X,
  Globe,
  FileJson,
  AlertTriangle,
  Database,
  Download,
  FileUp,
  KeyRound,
  Tag,
  FileText,
  Upload,
  FolderOpen,
  History,
  Info,
  ArrowDown,
  ArrowUp,
  BarChart3,
  Layers,
  AlarmClock,
  ShieldCheck,
  Server,
} from 'lucide-react';
import { CodexIcon } from '../icons/CodexIcon';
import { ProviderGatewayCard } from '../components/ProviderGatewayCard';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { ApiCollectionModal } from '../components/ApiCollectionModal';
import { PaginationControls } from '../components/PaginationControls';
import { MultiSelectFilterDropdown, TagFilterDropdown } from '../components/FilterDropdowns';
import {
  TokenSummaryStrip,
  RecycleBinModal,
  PoolHealthModal,
  SessionUsageSubView,
  InstancesSubView,
  WakeupSubView,
  CodexProvidersSubView,
  CodexQuotaHistorySubView,
  type ProviderSubTab,
} from '../components/ProviderSubViews';
import {
  TagModal,
  NoteModal,
  ExportModal,
  HistoryModal,
  DetailsModal,
} from '../components/AccountModals';
import {
  api,
  type CodexAccountDTO,
  type QuotaBucket,
  type SwitchHistoryEntryDTO,
} from '../api';
import { usePersistentState } from '../utils/usePersistentState';

interface CodexPageProps {
  accounts: CodexAccountDTO[];
  maskEmails: boolean;
  autoSwitch: boolean;
  language: string;
  desktopOnline: boolean;
  cliOnline: boolean;
  localEndpoint: string;
  storeDir: string;
  recycleCount: number;
  switchCount: number;
  onChangeLanguage: (lang: 'vi' | 'en' | 'zh') => void;
  onToggleMask: () => void;
  onToggleAutoSwitch: () => void;
  onReload: () => Promise<void>;
  onToast: (msg: string) => void;
}

function maskEmail(email: string, masked: boolean): string {
  if (!masked || !email.includes('@')) return email;
  const [user, domain] = email.split('@');
  const u = user.length <= 2 ? user[0] + '*' : user.slice(0, 2) + '***' + user.slice(-1);
  const dot = domain.lastIndexOf('.');
  const d = dot > 1 ? domain[0] + '***' + domain[dot - 1] + domain.slice(dot) : domain;
  return `${u}@${d}`;
}

function quotaClass(pct: number | null): string {
  if (pct == null) return 'neutral';
  if (pct >= 50) return 'high';
  if (pct >= 20) return 'medium';
  return 'low';
}

function planBadgeClass(plan: string): string {
  const p = (plan || '').toLowerCase();
  if (p.includes('pro')) return 'pro';
  if (p.includes('plus')) return 'plus';
  if (p.includes('team')) return 'team';
  if (p.includes('enterprise')) return 'enterprise';
  return 'free';
}

function codexScore(a: CodexAccountDTO): number {
  const vals = [a.quota5h.percentage, a.quotaWeekly.percentage].filter((v): v is number => v != null);
  if (vals.length === 0) return -1;
  return vals.reduce((s, v) => s + v, 0) / vals.length;
}

function CodexQuotaCell({ label, bucket }: { label: string; bucket: QuotaBucket }) {
  const pct = bucket?.percentage ?? null;
  const cls = quotaClass(pct);
  return (
    <div className={`ag-quota-cell ${cls}`}>
      <span className="ag-quota-cell-label">{label}</span>
      <div className="ag-quota-cell-meter">
        <div className="ag-quota-bar-track" aria-hidden="true">
          {pct != null && (
            <div
              className={`ag-quota-bar-fill ${cls}`}
              style={{ width: `${Math.max(0, Math.min(100, pct))}%` }}
            />
          )}
        </div>
        <span className={`ag-quota-cell-pct ${cls}`}>
          {pct == null ? '-' : `${Math.round(pct)}%`}
        </span>
      </div>
      <div className="ag-quota-cell-footer">
        {bucket?.resetText && <span className="ag-quota-cell-reset">{bucket.resetText}</span>}
      </div>
    </div>
  );
}

export function CodexPage({
  accounts,
  maskEmails,
  autoSwitch,
  language,
  desktopOnline,
  cliOnline,
  localEndpoint,
  storeDir,
  recycleCount,
  switchCount,
  onChangeLanguage,
  onToggleMask,
  onToggleAutoSwitch,
  onReload,
  onToast,
}: CodexPageProps) {
  const en = language === 'en';
  const initialSubTab = (() => {
    const s = new URLSearchParams(window.location.search).get('sub');
    if (
      s === 'providers' ||
      s === 'wakeup' ||
      s === 'instances' ||
      s === 'sessions' ||
      s === 'quota-history' ||
      s === 'usage'
    ) {
      return s;
    }
    return 'overview';
  })() as ProviderSubTab;
  const [subTab, setSubTab] = useState<ProviderSubTab>(initialSubTab);
  const [recycleOpen, setRecycleOpen] = useState(false);
  const [poolHealthOpen, setPoolHealthOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [pageSize, setPageSize] = usePersistentState<number>('switchacc.codex.pageSize', 20);
  const [currentPage, setCurrentPage] = useState(1);
  const [filterPlans, setFilterPlans] = useState<string[]>([]);
  const [selectedTags, setSelectedTags] = useState<string[]>([]);
  const [groupByTag, setGroupByTag] = usePersistentState<boolean>('switchacc.codex.groupByTag', false);
  const [sortBy, setSortBy] = usePersistentState<
    'overall' | '5h' | 'weekly' | '5h_reset' | 'weekly_reset' | 'switched' | 'email'
  >('switchacc.codex.sortBy', 'overall');
  const [sortDir, setSortDir] = usePersistentState<'desc' | 'asc'>('switchacc.codex.sortDir', 'desc');
  const [viewMode, setViewMode] = usePersistentState<'grid' | 'list' | 'compact'>('switchacc.codex.viewMode', 'grid');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [busyId, setBusyId] = useState<string | null>(null);
  const [refreshingAll, setRefreshingAll] = useState(false);

  // Add Account Modal
  const [addOpen, setAddOpen] = useState(false);
  const [addTab, setAddTab] = useState<'oauth' | 'token' | 'import'>('oauth');
  const [rawJson, setRawJson] = useState('');
  const [oauthState, setOauthState] = useState<{
    status: 'idle' | 'pending' | 'success' | 'error';
    email?: string;
    message?: string;
  }>({ status: 'idle' });
  const [submitting, setSubmitting] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // Cockpit 1:1 Modals
  const [tagModalAcc, setTagModalAcc] = useState<CodexAccountDTO | null>(null);
  const [noteModalAcc, setNoteModalAcc] = useState<CodexAccountDTO | null>(null);
  const [detailModalAcc, setDetailModalAcc] = useState<CodexAccountDTO | null>(null);
  const [collectionOpen, setCollectionOpen] = useState(false);
  const [confirmState, setConfirmState] = useState<{
    title: string;
    message: string;
    confirmLabel?: string;
    onConfirm: () => Promise<void>;
  } | null>(null);
  const [exportModal, setExportModal] = useState<{ title: string; json: string; filename: string } | null>(null);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [historyItems, setHistoryItems] = useState<SwitchHistoryEntryDTO[]>([]);

  const availableTags = useMemo(() => {
    const s = new Set<string>();
    for (const a of accounts) {
      for (const t of a.tags || []) s.add(t);
    }
    return Array.from(s).sort();
  }, [accounts]);

  const normalizeCodexPlan = (a: CodexAccountDTO): 'FREE' | 'PLUS' | 'PRO' | 'TEAM' | 'ENTERPRISE' => {
    const p = (a.plan || '').toUpperCase();
    if (p.includes('ENTERPRISE')) return 'ENTERPRISE';
    if (p.includes('TEAM')) return 'TEAM';
    if (p.includes('PRO')) return 'PRO';
    if (p.includes('PLUS')) return 'PLUS';
    return 'FREE';
  };

  const planOptions = useMemo(() => {
    const c = { FREE: 0, PLUS: 0, PRO: 0, TEAM: 0, ENTERPRISE: 0, ERROR: 0 };
    for (const a of accounts) {
      c[normalizeCodexPlan(a)]++;
      if (a.error) c.ERROR++;
    }
    return [
      { value: 'FREE', label: `FREE (${c.FREE})` },
      { value: 'PLUS', label: `PLUS (${c.PLUS})` },
      { value: 'PRO', label: `PRO (${c.PRO})` },
      { value: 'TEAM', label: `TEAM (${c.TEAM})` },
      { value: 'ENTERPRISE', label: `ENTERPRISE (${c.ENTERPRISE})` },
      { value: 'ERROR', label: `Lỗi / Cảnh báo (${c.ERROR})` },
    ];
  }, [accounts]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = accounts.filter((a) => {
      if (q && !a.email.toLowerCase().includes(q) && !a.id.toLowerCase().includes(q) && !(a.note || '').toLowerCase().includes(q)) {
        return false;
      }
      if (filterPlans.length > 0) {
        const plan = normalizeCodexPlan(a);
        const matched = filterPlans.some((fp) => (fp === 'ERROR' ? Boolean(a.error) : plan === fp));
        if (!matched) return false;
      }
      if (selectedTags.length > 0) {
        const accTags = a.tags || [];
        if (!selectedTags.some((t) => accTags.includes(t))) return false;
      }
      return true;
    });
    const mult = sortDir === 'desc' ? -1 : 1;
    return [...list].sort((a, b) => {
      if (sortBy === 'email') return a.email.localeCompare(b.email) * mult;
      if (sortBy === 'switched') return (a.lastSwitchedAt || '').localeCompare(b.lastSwitchedAt || '') * mult;
      if (sortBy === '5h') return ((a.quota5h.percentage ?? -1) - (b.quota5h.percentage ?? -1)) * mult;
      if (sortBy === 'weekly') return ((a.quotaWeekly.percentage ?? -1) - (b.quotaWeekly.percentage ?? -1)) * mult;
      if (sortBy === '5h_reset') return (a.quota5h.resetText || '').localeCompare(b.quota5h.resetText || '') * mult;
      if (sortBy === 'weekly_reset') return (a.quotaWeekly.resetText || '').localeCompare(b.quotaWeekly.resetText || '') * mult;
      return (codexScore(a) - codexScore(b)) * mult;
    });
  }, [accounts, search, filterPlans, selectedTags, sortBy, sortDir]);

  const gwStats = useMemo(() => {
    const active = accounts.find((a) => a.isCurrent);
    let okCount = 0;
    let errCount = 0;
    let paidCount = 0;
    let freeCount = 0;
    let totalWeek = 0;
    for (const a of accounts) {
      if (a.error || a.disabled) errCount++;
      else okCount++;
      if (planBadgeClass(a.plan) === 'free') freeCount++;
      else paidCount++;
      if (a.quotaWeekly.percentage != null) totalWeek += Math.round(a.quotaWeekly.percentage);
    }
    const left =
      paidCount > 0 && freeCount > 0
        ? `PLUS (${paidCount}) / FREE (${freeCount})`
        : paidCount > 0
          ? `PLUS (${paidCount})`
          : `FREE (${freeCount})`;
    return {
      activeEmail: active ? maskEmail(active.email, maskEmails) : 'Chưa kích hoạt',
      okCount,
      errCount,
      left,
      right: `${accounts.length} Week ${totalWeek}%`,
    };
  }, [accounts, maskEmails]);

  const allSelected = filtered.length > 0 && filtered.every((a) => selected.has(a.id));

  const toggleSelect = (id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const toggleSelectAll = () => {
    if (allSelected) setSelected(new Set());
    else setSelected(new Set(filtered.map((a) => a.id)));
  };

  const handleRefreshAll = async () => {
    const started = Date.now();
    setRefreshingAll(true);
    try {
      const res = await api.codexRefreshAll();
      await onReload();
      onToast(res.message || 'Đã làm mới toàn bộ tài khoản Codex');
    } catch (e: any) {
      onToast(`Lỗi làm mới: ${e?.message || e}`);
    } finally {
      const wait = Math.max(0, 650 - (Date.now() - started));
      window.setTimeout(() => setRefreshingAll(false), wait);
    }
  };

  const handleSwitch = async (acc: CodexAccountDTO) => {
    setBusyId(acc.id);
    try {
      const res = await api.codexSwitch(acc.id);
      await onReload();
      onToast(res.message || `Đã chuyển sang ${acc.email}`);
    } catch (e: any) {
      onToast(`Chuyển thất bại: ${e?.message || e}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleRefreshOne = async (acc: CodexAccountDTO) => {
    setBusyId(acc.id);
    try {
      const res = await api.codexRefreshOne(acc.id);
      await onReload();
      onToast(res.message || `Đã cập nhật hạn mức ${acc.email}`);
    } catch (e: any) {
      onToast(`Lỗi cập nhật: ${e?.message || e}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleToggle = async (acc: CodexAccountDTO) => {
    setBusyId(acc.id);
    try {
      await api.codexToggleDisabled(acc.id, !acc.disabled);
      await onReload();
      onToast(acc.disabled ? `Đã bật ${acc.email}` : `Đã tắt ${acc.email}`);
    } catch (e: any) {
      onToast(`Lỗi: ${e?.message || e}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleDelete = (acc: CodexAccountDTO) => {
    setConfirmState({
      title: 'Xóa tài khoản Codex',
      message: `Bạn có chắc muốn xóa tài khoản Codex ${acc.email}?\nTài khoản sẽ được chuyển vào Thùng rác để có thể khôi phục sau.`,
      confirmLabel: 'Xóa tài khoản',
      onConfirm: async () => {
        setBusyId(acc.id);
        try {
          await api.codexDelete(acc.id);
          setSelected((prev) => {
            const next = new Set(prev);
            next.delete(acc.id);
            return next;
          });
          await onReload();
          onToast(`Đã xóa ${acc.email}`);
        } catch (e: any) {
          onToast(`Xóa thất bại: ${e?.message || e}`);
        } finally {
          setBusyId(null);
          setConfirmState(null);
        }
      },
    });
  };

  const handleExport = async (ids: string[], label: string) => {
    try {
      const res = await api.codexExport(ids);
      setExportModal({
        title: `Xuất JSON Codex (${res.count} tài khoản)`,
        json: res.json,
        filename: `codex_${label}.json`,
      });
    } catch (e: any) {
      onToast(`Xuất JSON lỗi: ${e?.message || e}`);
    }
  };

  const handleOpenHistory = async () => {
    try {
      const res = await api.getHistory('codex');
      setHistoryItems(res.items || []);
      setHistoryOpen(true);
    } catch (e: any) {
      onToast(`Lỗi đọc lịch sử: ${e?.message || e}`);
    }
  };

  const handleBatchRefresh = async () => {
    const ids = Array.from(selected);
    if (ids.length === 0) return;
    setRefreshingAll(true);
    try {
      for (const id of ids) {
        await api.codexRefreshOne(id);
      }
      await onReload();
      onToast(`Đã làm mới ${ids.length} tài khoản Codex đã chọn`);
    } catch (e: any) {
      onToast(`Lỗi làm mới hàng loạt: ${e?.message || e}`);
    } finally {
      setRefreshingAll(false);
    }
  };

  const handleBatchDelete = () => {
    const ids = Array.from(selected);
    if (ids.length === 0) return;
    setConfirmState({
      title: 'Xóa nhiều tài khoản Codex',
      message: `Bạn có chắc muốn xóa ${ids.length} tài khoản Codex đã chọn?\nCác tài khoản sẽ được chuyển vào Thùng rác.`,
      confirmLabel: `Xóa ${ids.length} tài khoản`,
      onConfirm: async () => {
        for (const id of ids) {
          try {
            await api.codexDelete(id);
          } catch {
            // continue
          }
        }
        setSelected(new Set());
        await onReload();
        onToast(`Đã xóa ${ids.length} tài khoản Codex`);
        setConfirmState(null);
      },
    });
  };

  useEffect(() => {
    if (!addOpen) {
      setOauthState({ status: 'idle' });
      return;
    }
    if (oauthState.status !== 'pending') return;
    let active = true;
    const timer = window.setInterval(async () => {
      try {
        const st = await api.getOAuthStatus('codex');
        if (!active) return;
        if (st.status === 'success') {
          setOauthState({ status: 'success', email: st.email, message: st.message });
          await onReload();
          onToast(st.message || `Đã thêm tài khoản Codex ${st.email || ''}`);
        } else if (st.status === 'error') {
          setOauthState({ status: 'error', email: st.email, message: st.message });
        }
      } catch {
        // ignore transient poll errors
      }
    }, 1200);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [addOpen, oauthState.status]);

  const handleStartOAuth = async () => {
    setSubmitting(true);
    setOauthState({ status: 'pending', message: 'Đang chờ xác thực tài khoản Codex trên trình duyệt...' });
    try {
      const res = await api.codexStartOAuth();
      onToast(res.message || 'Đã mở luồng đăng nhập OAuth Codex');
    } catch (e: any) {
      setOauthState({ status: 'error', message: `OAuth lỗi: ${e?.message || e}` });
      onToast(`OAuth lỗi: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleImportJson = async () => {
    if (!rawJson.trim()) {
      onToast('Vui lòng dán nội dung auth.json hoặc mảng JSON');
      return;
    }
    setSubmitting(true);
    try {
      const res = await api.codexImportAuth(rawJson.trim());
      await onReload();
      setRawJson('');
      setAddOpen(false);
      onToast(res.message || 'Đã nhập tài khoản Codex');
    } catch (e: any) {
      onToast(`Lỗi nhập JSON: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleImportLocal = async () => {
    setSubmitting(true);
    try {
      const res = await api.codexImportLocal();
      await onReload();
      setAddOpen(false);
      onToast(res.message || 'Đã nhập từ phiên Codex cục bộ');
    } catch (e: any) {
      onToast(`Lỗi nhập cục bộ: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleFileImport = async (file: File | undefined) => {
    if (!file) return;
    const text = await file.text();
    setSubmitting(true);
    try {
      const res = await api.codexImportAuth(text);
      await onReload();
      setAddOpen(false);
      onToast(res.message || 'Đã nhập tài khoản Codex từ file');
    } catch (e: any) {
      onToast(`Lỗi file JSON: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="main-content accounts-page codex-accounts-page">
      <header className="account-page-header">
        <div className="page-top-strip">
          <div className="page-top-strip-left">
            <span className="page-top-strip-label">{en ? 'Account Manager' : 'Quản lý tài khoản'}</span>
          </div>
          <div className="page-top-strip-right">
            <div className="ag-installed-version-badge">
              <span className={`switchacc-dot ${desktopOnline ? 'green' : 'amber'}`} />
              <span>Desktop: {desktopOnline ? 'Running' : 'Offline'}</span>
              <span style={{ opacity: 0.45 }}>|</span>
              <span className={`switchacc-dot ${cliOnline ? 'green' : 'amber'}`} />
              <span>CLI: {cliOnline ? 'Running' : 'Offline'}</span>
            </div>
          </div>
        </div>

        <div className="page-tabs-row page-tabs-center page-tabs-row-with-leading">
          <div className="page-tabs-leading">
            <div className="platform-group-switcher-trigger">
              <CodexIcon size={16} />
              <span className="platform-group-switcher-trigger-label">Codex</span>
            </div>
          </div>
          <div className="page-tabs filter-tabs">
            <button
              type="button"
              className={`filter-tab${subTab === 'overview' ? ' active' : ''}`}
              onClick={() => setSubTab('overview')}
            >
              <span className="tab-icon">
                <CodexIcon size={15} />
              </span>
              <span>{en ? 'Account Overview' : 'Tổng quan tài khoản'}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'providers' ? ' active' : ''}`}
              onClick={() => setSubTab('providers')}
            >
              <Server className="tab-icon" size={14} />
              <span>{en ? 'Model Providers' : 'Nhà cung cấp mô hình'}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'wakeup' ? ' active' : ''}`}
              onClick={() => setSubTab('wakeup')}
            >
              <AlarmClock className="tab-icon" size={14} />
              <span>{en ? 'Wakeup Tasks' : 'Nhiệm vụ đánh thức'}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'instances' ? ' active' : ''}`}
              onClick={() => setSubTab('instances')}
            >
              <Layers className="tab-icon" size={14} />
              <span>{en ? 'Instances' : 'Nhiều phiên bản'}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'sessions' || subTab === 'usage' ? ' active' : ''}`}
              onClick={() => setSubTab('sessions')}
            >
              <FolderOpen className="tab-icon" size={14} />
              <span>{en ? 'Sessions' : 'Quản lý phiên'}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'quota-history' ? ' active' : ''}`}
              onClick={() => setSubTab('quota-history')}
            >
              <BarChart3 className="tab-icon" size={14} />
              <span>{en ? 'Quota History' : 'Lịch sử hạn mức'}</span>
            </button>
          </div>
        </div>
      </header>

      {subTab === 'providers' && <CodexProvidersSubView onToast={onToast} />}

      {(subTab === 'sessions' || subTab === 'usage') && (
        <SessionUsageSubView platform="codex" platformLabel="Codex" />
      )}

      {subTab === 'instances' && (
        <InstancesSubView
          platform="codex"
          platformLabel="Codex"
          accounts={accounts.map((a) => a.email)}
          onSyncLocal={() => void handleImportLocal()}
          onToast={onToast}
        />
      )}

      {subTab === 'wakeup' && (
        <WakeupSubView
          platform="codex"
          platformLabel="Codex"
          accounts={accounts.map((a) => a.email)}
          onToast={onToast}
        />
      )}

      {subTab === 'quota-history' && <CodexQuotaHistorySubView onToast={onToast} />}

      {subTab === 'overview' && (
      <>
      <TokenSummaryStrip platform="codex" onOpenDetail={() => setSubTab('usage')} language={language} />

      {/* Cockpit 1:1 Toolbar */}
      <div className="toolbar account-overview-toolbar">
        <div className="toolbar-left">
          <div className="search-box">
            <Search size={16} className="search-icon" />
            <input
              type="text"
              placeholder={en ? 'Search Codex accounts...' : 'Tìm kiếm tài khoản Codex...'}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>

          <div className="view-switcher">
            <button
              type="button"
              className={`view-btn${viewMode === 'compact' ? ' active' : ''}`}
              onClick={() => setViewMode('compact')}
              title="Chế độ thu gọn"
            >
              <Rows3 size={15} />
            </button>
            <button
              type="button"
              className={`view-btn${viewMode === 'list' ? ' active' : ''}`}
              onClick={() => setViewMode('list')}
              title="Chế độ danh sách"
            >
              <List size={15} />
            </button>
            <button
              type="button"
              className={`view-btn${viewMode === 'grid' ? ' active' : ''}`}
              onClick={() => setViewMode('grid')}
              title="Chế độ lưới"
            >
              <LayoutGrid size={15} />
            </button>
          </div>

          <MultiSelectFilterDropdown
            options={planOptions}
            selectedValues={filterPlans}
            allLabel={en ? `All (${accounts.length})` : `Tất cả (${accounts.length})`}
            filterLabel={en ? 'Filter' : 'Lọc'}
            onToggleValue={(v) =>
              setFilterPlans((prev) => (prev.includes(v) ? prev.filter((x) => x !== v) : [...prev, v]))
            }
            onClear={() => setFilterPlans([])}
          />

          <TagFilterDropdown
            availableTags={availableTags}
            selectedTags={selectedTags}
            groupByTag={groupByTag}
            onToggleTag={(t) =>
              setSelectedTags((prev) => (prev.includes(t) ? prev.filter((x) => x !== t) : [...prev, t]))
            }
            onClear={() => setSelectedTags([])}
            onToggleGroupByTag={setGroupByTag}
            language={language}
          />

          <select
            className="switchacc-toolbar-select"
            value={sortBy}
            onChange={(e) => setSortBy(e.target.value as any)}
            title={en ? 'Sort accounts' : 'Sắp xếp tài khoản'}
          >
            <option value="overall">{en ? 'By Total Quota' : 'Theo tổng hạn mức'}</option>
            <option value="5h">{en ? 'By 5h Quota' : 'Theo hạn mức 5h'}</option>
            <option value="weekly">{en ? 'By Weekly Quota' : 'Theo hạn mức Tuần'}</option>
            <option value="5h_reset">{en ? 'By 5h Reset' : 'Theo thời gian đặt lại 5h'}</option>
            <option value="weekly_reset">{en ? 'By Weekly Reset' : 'Theo thời gian đặt lại Tuần'}</option>
            <option value="switched">{en ? 'By Last Switched' : 'Theo lần chuyển gần nhất'}</option>
            <option value="email">{en ? 'By Email' : 'Theo Email'}</option>
          </select>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => setSortDir((d) => (d === 'desc' ? 'asc' : 'desc'))}
            title={sortDir === 'desc' ? 'Đang giảm dần - bấm để tăng dần' : 'Đang tăng dần - bấm để giảm dần'}
          >
            {sortDir === 'desc' ? <ArrowDown size={15} /> : <ArrowUp size={15} />}
          </button>
        </div>

        <div className="toolbar-right">
          <button
            type="button"
            className={`switchacc-auto-pill${autoSwitch ? ' active' : ''}`}
            onClick={onToggleAutoSwitch}
            title="Tự động chuyển tài khoản Codex khi cạn hạn mức"
          >
            <span className={`switchacc-dot${autoSwitch ? ' green' : ''}`} />
            <span>Auto-Switch: {autoSwitch ? (en ? 'On' : 'Bật') : (en ? 'Off' : 'Tắt')}</span>
          </button>

          <button
            type="button"
            className="btn btn-primary icon-only"
            onClick={() => setAddOpen(true)}
            title="Thêm tài khoản Codex"
          >
            <Plus size={16} />
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={handleRefreshAll}
            disabled={refreshingAll}
            title="Làm mới tất cả hạn mức"
          >
            <RefreshCw size={15} className={refreshingAll ? 'loading-spinner' : ''} />
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={onToggleMask}
            title={maskEmails ? 'Hiện đầy đủ email' : 'Ẩn email'}
          >
            {maskEmails ? <EyeOff size={15} /> : <Eye size={15} />}
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void handleExport(Array.from(selected), selected.size > 0 ? 'selected' : 'all')}
            title={selected.size > 0 ? `Xuất ${selected.size} tài khoản đã chọn` : 'Xuất toàn bộ JSON'}
          >
            <Upload size={15} />
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void api.openFolder('codex')}
            title="Mở thư mục kho Codex"
          >
            <FolderOpen size={15} />
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void handleOpenHistory()}
            title="Lịch sử chuyển tài khoản"
          >
            <History size={15} />
          </button>
        </div>
      </div>

      {/* Cockpit Selection Bar */}
      <div className="switchacc-select-bar">
        <label className="switchacc-select-all">
          <input type="checkbox" checked={allSelected} onChange={toggleSelectAll} />
          <span>{en ? 'Select All' : 'Chọn tất cả'}</span>
        </label>

        <span className="switchacc-count-pill">{en ? `All ${filtered.length}` : `Tất cả ${filtered.length}`}</span>

        <div className="switchacc-batch-actions">
          {selected.size > 0 && (
            <>
              <span style={{ fontSize: 12, color: 'var(--text-info)', fontWeight: 600 }}>
                Đã chọn {selected.size}
              </span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => void handleBatchRefresh()}>
                <RefreshCw size={13} />
                <span>Làm mới</span>
              </button>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => void handleExport(Array.from(selected), 'selected')}
              >
                <Upload size={13} />
                <span>Xuất JSON</span>
              </button>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => void handleBatchDelete()}>
                <Trash2 size={13} />
                <span>Xóa</span>
              </button>
            </>
          )}
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={() => setRecycleOpen(true)}
            title="Mở thùng rác tài khoản Codex đã xóa"
          >
            <Trash2 size={13} />
            <span>{en ? 'Trash' : 'Thùng rác'}{recycleCount > 0 ? ` (${recycleCount})` : ''}</span>
          </button>
        </div>
      </div>

      <div className="grid-view-container">
        <div
          className="accounts-grid"
          style={viewMode === 'list' || viewMode === 'compact' ? { gridTemplateColumns: '1fr' } : undefined}
        >
          {/* Common Port / API Service Card for Codex */}
          <ProviderGatewayCard
            title={en ? 'API Service' : 'Dịch vụ API'}
            badgeText={en ? 'Gateway' : 'Cổng chung'}
            running={accounts.length > 0 || desktopOnline || cliOnline}
            runningLabel={accounts.length > 0 ? (en ? 'Running' : 'Đang chạy') : (en ? 'Ready' : 'Sẵn sàng')}
            endpoint={localEndpoint ? `${localEndpoint}/api/codex` : 'http://127.0.0.1'}
            endpointScope={en ? 'Local' : 'Cục bộ'}
            keyLabel={en ? 'Active Session' : 'Phiên đang dùng'}
            keyValue={gwStats.activeEmail}
            subLabel={en ? 'Auth Sync' : 'Đồng bộ Auth'}
            subValue="~/.codex/auth.json"
            poolSummaryLeft={gwStats.left}
            poolSummaryRight={gwStats.right}
            okCount={gwStats.okCount}
            errCount={gwStats.errCount}
            scopeNote={en ? 'Access Scope: Local Only' : 'Phạm vi truy cập: Chỉ cục bộ'}
            autoSwitch={autoSwitch}
            language={language}
            onAddAccount={() => setCollectionOpen(true)}
            onOpenFolder={async () => {
              try {
                const res = await api.openTerminal('codex');
                onToast(res.message || 'Đã mở Codex CLI');
              } catch (e: any) {
                onToast(e?.message || 'Không thể mở terminal');
              }
            }}
            onOpenPoolPanel={() => setPoolHealthOpen(true)}
            onOpenDetails={() => setSubTab('usage')}
            onSyncLocal={() => void handleImportLocal()}
            onLaunchApp={async () => {
              try {
                const res = await api.launchApp('codex');
                onToast(res.message || 'Đã khởi chạy Codex');
              } catch (e: any) {
                onToast(e?.message || 'Không thể khởi chạy Codex');
              }
            }}
            onRefreshAll={() => void handleRefreshAll()}
            onToggleAutoSwitch={onToggleAutoSwitch}
            onToast={onToast}
          />

          {filtered.slice((currentPage - 1) * pageSize, currentPage * pageSize).map((acc) => {
            const isSelected = selected.has(acc.id);
            const isBusy = busyId === acc.id;
            return (
              <div
                key={acc.id}
                className={`account-card${acc.isCurrent ? ' current' : ''}${acc.disabled ? ' disabled' : ''}${isSelected ? ' selected' : ''}`}
              >
                <div className="card-top">
                  <div className="card-select">
                    <input
                      type="checkbox"
                      checked={isSelected}
                      onChange={() => toggleSelect(acc.id)}
                    />
                  </div>
                  <span className="account-email" title={maskEmail(acc.email, maskEmails)}>
                    {maskEmail(acc.email, maskEmails)}
                  </span>
                  {acc.isCurrent && <span className="current-tag">{en ? 'Active' : 'Hiện tại'}</span>}
                  {acc.disabled && <span className="status-pill disabled">{en ? 'Disabled' : 'Đã tắt'}</span>}
                  <span className={`tier-badge ${planBadgeClass(acc.plan)}`}>
                    {(acc.plan || 'FREE').toUpperCase()}
                  </span>
                </div>

                <div className="account-sub-line antigravity-account-meta-inline" style={{ justifyContent: 'space-between', flexWrap: 'wrap', gap: 6 }}>
                  <span style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                    {en ? 'Team Name: Personal Account' : 'Team Name: Tài khoản cá nhân'}
                  </span>
                  <div style={{ display: 'inline-flex', gap: 5, alignItems: 'center' }}>
                    <button
                      type="button"
                      className="switchacc-meta-chip"
                      onClick={() => setNoteModalAcc(acc)}
                    >
                      <FileText size={11} />
                      <span>{acc.note ? (en ? 'Note' : 'Ghi chú') : (en ? 'Add' : 'Thêm')}</span>
                    </button>
                    <button
                      type="button"
                      className="switchacc-meta-chip"
                      onClick={() => setAddOpen(true)}
                    >
                      <ShieldCheck size={11} />
                      <span>{en ? 'Auth' : 'Ủy nhiệm'}</span>
                    </button>
                  </div>
                </div>

                <div className="account-sub-line antigravity-account-meta-inline">
                  <span className="account-last-used">
                    <Clock size={12} />
                    <span>{en ? 'Updated:' : 'Lần làm mới:'} {acc.lastUpdated || (en ? 'Not synced' : 'Chưa đồng bộ')}</span>
                  </span>
                </div>

                {acc.tags && acc.tags.length > 0 && (
                  <div className="switchacc-card-tags">
                    {acc.tags.map((t) => (
                      <span key={t} className="switchacc-tag-chip is-readonly">
                        {t}
                      </span>
                    ))}
                  </div>
                )}

                {acc.note && <div className="switchacc-card-note">{acc.note}</div>}

                {acc.error && viewMode !== 'compact' && (
                  <div className="switchacc-error-banner">
                    <AlertTriangle
                      size={13}
                      style={{ display: 'inline', verticalAlign: '-2px', marginRight: 6 }}
                    />
                    {acc.error}
                  </div>
                )}

                <div className="card-quota-grid antigravity-card-quota">
                  <div className="ag-quota-grid">
                    <div className="ag-quota-family" style={{ gridTemplateColumns: '1fr 1fr' }}>
                      <CodexQuotaCell label="5h" bucket={acc.quota5h} />
                      <CodexQuotaCell label={en ? 'Weekly' : 'Tuần'} bucket={acc.quotaWeekly} />
                    </div>
                  </div>
                </div>

                {/* Cockpit 1:1 Card Action Bar */}
                <div className="card-footer antigravity-card-footer">
                  <div className="antigravity-card-actions">
                    <button
                      type="button"
                      className="card-action-btn"
                      onClick={() => setDetailModalAcc(acc)}
                      title="Xem chi tiết hạn mức & thông tin"
                    >
                      <Info size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${acc.tags?.length ? ' active' : ''}`}
                      onClick={() => setTagModalAcc(acc)}
                      title="Chỉnh sửa thẻ (Tags)"
                    >
                      <Tag size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${acc.note ? ' active' : ''}`}
                      onClick={() => setNoteModalAcc(acc)}
                      title="Ghi chú tài khoản"
                    >
                      <FileText size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${!acc.isCurrent ? ' success' : ''}`}
                      onClick={() => {
                        if (acc.isCurrent) {
                          void api.launchApp('codex').then((res) => onToast(res.message || 'Đã khởi chạy Codex'));
                        } else {
                          void handleSwitch(acc);
                        }
                      }}
                      disabled={isBusy}
                      title={acc.isCurrent ? 'Khởi chạy Desktop App / CLI' : 'Chuyển sang & chạy tài khoản này'}
                    >
                      <Play size={14} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn"
                      onClick={() => handleRefreshOne(acc)}
                      disabled={isBusy}
                      title="Làm mới hạn mức"
                    >
                      <RefreshCw size={14} className={isBusy ? 'loading-spinner' : ''} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn"
                      onClick={() => void handleExport([acc.id], acc.email.split('@')[0] || 'codex')}
                      title="Xuất JSON tài khoản này"
                    >
                      <Upload size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${acc.disabled ? '' : ' active'}`}
                      onClick={() => handleToggle(acc)}
                      disabled={isBusy}
                      title={acc.disabled ? 'Bật tài khoản' : 'Tắt tài khoản'}
                    >
                      <Power size={14} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn danger"
                      onClick={() => handleDelete(acc)}
                      disabled={isBusy}
                      title="Xóa tài khoản"
                    >
                      <Trash2 size={14} />
                    </button>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      </div>

      <PaginationControls
        totalItems={filtered.length}
        currentPage={Math.min(currentPage, Math.max(1, Math.ceil(filtered.length / pageSize)))}
        totalPages={Math.max(1, Math.ceil(filtered.length / pageSize))}
        pageSize={pageSize}
        onPageSizeChange={(sz) => {
          setPageSize(sz);
          setCurrentPage(1);
        }}
        onPreviousPage={() => setCurrentPage((p) => Math.max(1, p - 1))}
        onNextPage={() =>
          setCurrentPage((p) => Math.min(Math.max(1, Math.ceil(filtered.length / pageSize)), p + 1))
        }
        language={language}
      />
      </>
      )}

      {recycleOpen && (
        <RecycleBinModal
          platform="codex"
          onRestored={onReload}
          onClose={() => setRecycleOpen(false)}
          onToast={onToast}
        />
      )}

      {poolHealthOpen && (
        <PoolHealthModal
          title="Trạng thái pool Codex"
          onClose={() => setPoolHealthOpen(false)}
          accounts={accounts.map((a) => ({
            email: maskEmail(a.email, maskEmails),
            tier: (a.plan || 'FREE').toUpperCase(),
            ok: !a.error && !a.disabled,
            error: a.error,
            pct5h: a.quota5h.percentage == null ? '-' : `${Math.round(a.quota5h.percentage)}%`,
            pctWeek: a.quotaWeekly.percentage == null ? '-' : `${Math.round(a.quotaWeekly.percentage)}%`,
          }))}
        />
      )}

      {/* Add Codex Account Modal */}
      {addOpen && (
        <div className="switchacc-modal-backdrop" onClick={() => setAddOpen(false)}>
          <div className="switchacc-modal" style={{ width: 'min(580px, 100%)' }} onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>Thêm tài khoản Codex</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setAddOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <div className="switchacc-add-tabs">
                <button
                  type="button"
                  className={`switchacc-add-tab${addTab === 'oauth' ? ' active' : ''}`}
                  onClick={() => setAddTab('oauth')}
                >
                  <Globe size={14} />
                  <span>OAuth trình duyệt</span>
                </button>
                <button
                  type="button"
                  className={`switchacc-add-tab${addTab === 'token' ? ' active' : ''}`}
                  onClick={() => setAddTab('token')}
                >
                  <KeyRound size={14} />
                  <span>Token / JSON</span>
                </button>
                <button
                  type="button"
                  className={`switchacc-add-tab${addTab === 'import' ? ' active' : ''}`}
                  onClick={() => setAddTab('import')}
                >
                  <Database size={14} />
                  <span>Nhập từ máy / File</span>
                </button>
              </div>

              {addTab === 'oauth' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                    Mở trình duyệt để đăng nhập trực tiếp tài khoản OpenAI / Codex và tự động lưu vào kho <code>codex_accounts_store</code>.
                  </div>
                  <button type="button" className="btn btn-primary" onClick={handleStartOAuth} disabled={submitting || oauthState.status === 'pending'}>
                    {oauthState.status === 'pending' ? <RefreshCw size={15} className="loading-spinner" /> : <Globe size={15} />}
                    <span>{oauthState.status === 'pending' ? 'Đang chờ xác thực trên trình duyệt...' : 'Đăng nhập OAuth qua trình duyệt'}</span>
                  </button>
                  {oauthState.status !== 'idle' && (
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 10,
                        padding: '10px 12px',
                        borderRadius: 9,
                        fontSize: 12.5,
                        lineHeight: 1.45,
                        background:
                          oauthState.status === 'success'
                            ? 'rgba(160, 206, 174, 0.14)'
                            : oauthState.status === 'error'
                              ? 'rgba(228, 162, 162, 0.14)'
                              : 'rgba(161, 198, 228, 0.12)',
                        border:
                          oauthState.status === 'success'
                            ? '1px solid rgba(160, 206, 174, 0.45)'
                            : oauthState.status === 'error'
                              ? '1px solid rgba(228, 162, 162, 0.45)'
                              : '1px solid rgba(161, 198, 228, 0.35)',
                        color:
                          oauthState.status === 'success'
                            ? '#a0ceae'
                            : oauthState.status === 'error'
                              ? '#e4a2a2'
                              : '#a1c6e4',
                      }}
                    >
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                        {oauthState.status === 'pending' && <RefreshCw size={14} className="loading-spinner" />}
                        {oauthState.status === 'success' && <Check size={15} />}
                        {oauthState.status === 'error' && <AlertTriangle size={15} />}
                        <span>{oauthState.message}</span>
                      </div>
                      {oauthState.status === 'success' && (
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          onClick={() => {
                            setAddOpen(false);
                            void api.resetOAuthStatus('codex');
                          }}
                        >
                          Hoàn tất
                        </button>
                      )}
                    </div>
                  )}
                </div>
              )}

              {addTab === 'token' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                  <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                    Dán 1 object <code>auth.json</code> hoặc mảng JSON nhiều tài khoản Codex:
                  </div>
                  <textarea
                    className="switchacc-input switchacc-textarea"
                    placeholder={'{"email": "user@example.com", "tokens": {"access_token": "...", "refresh_token": "..."}}\nhoặc mảng [{"email": ...}, ...]'}
                    value={rawJson}
                    onChange={(e) => setRawJson(e.target.value)}
                  />
                </div>
              )}

              {addTab === 'import' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <button type="button" className="btn btn-primary" onClick={handleImportLocal} disabled={submitting}>
                    <Download size={15} />
                    <span>Nhập từ phiên Codex cục bộ (~/.codex/auth.json)</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => fileInputRef.current?.click()}
                    disabled={submitting}
                  >
                    <FileUp size={15} />
                    <span>Chọn file auth.json / danh sách JSON từ máy</span>
                  </button>
                  <input
                    ref={fileInputRef}
                    type="file"
                    accept=".json"
                    style={{ display: 'none' }}
                    onChange={(e) => void handleFileImport(e.target.files?.[0])}
                  />
                </div>
              )}
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setAddOpen(false)}>
                Đóng
              </button>
              {addTab === 'token' && (
                <button type="button" className="btn btn-primary" onClick={handleImportJson} disabled={submitting}>
                  <FileJson size={15} />
                  <span>Nhập JSON</span>
                </button>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Cockpit 1:1 Modals */}
      {tagModalAcc && (
        <TagModal
          email={maskEmail(tagModalAcc.email, maskEmails)}
          initialTags={tagModalAcc.tags || []}
          onClose={() => setTagModalAcc(null)}
          onSave={async (tags) => {
            await api.setTags('codex', tagModalAcc.id, tags);
            await onReload();
            onToast('Đã lưu thẻ tài khoản Codex');
          }}
        />
      )}

      {noteModalAcc && (
        <NoteModal
          email={maskEmail(noteModalAcc.email, maskEmails)}
          initialNote={noteModalAcc.note || ''}
          onClose={() => setNoteModalAcc(null)}
          onSave={async (note) => {
            await api.setNote('codex', noteModalAcc.id, note);
            await onReload();
            onToast('Đã lưu ghi chú tài khoản Codex');
          }}
        />
      )}

      {detailModalAcc && (
        <DetailsModal
          title={`Chi tiết Codex - ${maskEmail(detailModalAcc.email, maskEmails)}`}
          onClose={() => setDetailModalAcc(null)}
          errorText={detailModalAcc.error}
          rows={[
            { label: 'Email', value: maskEmail(detailModalAcc.email, maskEmails) },
            { label: 'Gói (Plan)', value: (detailModalAcc.plan || 'FREE').toUpperCase() },
            { label: 'Trạng thái', value: detailModalAcc.isCurrent ? 'Đang hoạt động' : detailModalAcc.disabled ? 'Đã tắt' : 'Sẵn sàng' },
            { label: 'Hạn mức 5h', value: `${detailModalAcc.quota5h.percentage ?? '-'}% ${detailModalAcc.quota5h.resetText ? `(${detailModalAcc.quota5h.resetText})` : ''}` },
            { label: 'Hạn mức Tuần', value: `${detailModalAcc.quotaWeekly.percentage ?? '-'}% ${detailModalAcc.quotaWeekly.resetText ? `(${detailModalAcc.quotaWeekly.resetText})` : ''}` },
            { label: 'Lần làm mới cuối', value: detailModalAcc.lastUpdated || '-' },
            { label: 'Lần chuyển cuối', value: detailModalAcc.lastSwitchedAt || '-' },
            { label: 'Thẻ (Tags)', value: (detailModalAcc.tags || []).join(', ') || '-' },
            { label: 'Ghi chú', value: detailModalAcc.note || '-' },
          ]}
        />
      )}

      {exportModal && (
        <ExportModal
          title={exportModal.title}
          jsonContent={exportModal.json}
          filename={exportModal.filename}
          onClose={() => setExportModal(null)}
          onToast={onToast}
        />
      )}

      {collectionOpen && (
        <ApiCollectionModal
          platform="codex"
          maskEmails={maskEmails}
          accounts={accounts.map((a) => ({
            id: a.id,
            email: a.email,
            platform: 'codex',
            tier: a.plan || 'FREE',
            disabled: a.disabled,
            isCurrent: a.isCurrent,
            tags: a.tags || [],
            pct5h: a.quota5h.percentage,
            pctWeekly: a.quotaWeekly.percentage,
          }))}
          onClose={() => setCollectionOpen(false)}
          onSaved={(count) => onToast(`Đã lưu bộ sưu tập API Codex (${count} tài khoản)`)}
        />
      )}

      {confirmState && (
        <ConfirmDialog
          title={confirmState.title}
          message={confirmState.message}
          confirmLabel={confirmState.confirmLabel}
          onConfirm={confirmState.onConfirm}
          onCancel={() => setConfirmState(null)}
        />
      )}

      {historyOpen && (
        <HistoryModal
          title="Lịch sử chuyển tài khoản Codex"
          items={historyItems}
          onClose={() => setHistoryOpen(false)}
          onClear={async () => {
            await api.clearHistory('codex');
            setHistoryItems([]);
            onToast('Đã xóa lịch sử chuyển Codex');
          }}
        />
      )}
    </main>
  );
}
