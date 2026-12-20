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
  KeyRound,
  Download,
  AlertTriangle,
  Globe,
  Database,
  FileUp,
  Copy,
  Check,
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
  SlidersHorizontal,
  Lock,
  ExternalLink,
} from 'lucide-react';
import { RobotIcon } from '../icons/RobotIcon';
import { ProviderGatewayCard } from '../components/ProviderGatewayCard';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { ApiCollectionModal } from '../components/ApiCollectionModal';
import { PaginationControls } from '../components/PaginationControls';
import { MultiSelectFilterDropdown, TagFilterDropdown } from '../components/FilterDropdowns';
import {
  TokenSummaryStrip,
  AntigravityCommonSettingsStrip,
  RecycleBinModal,
  PoolHealthModal,
  SessionUsageSubView,
  InstancesSubView,
  WakeupSubView,
  VerificationSubView,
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
  type AntigravityAccountDTO,
  type QuotaBucket,
  type SwitchHistoryEntryDTO,
} from '../api';
import { usePersistentState } from '../utils/usePersistentState';

interface AntigravityPageProps {
  accounts: AntigravityAccountDTO[];
  maskEmails: boolean;
  autoSwitch: boolean;
  language: string;
  ideOnline: boolean;
  cliOnline: boolean;
  agServerPort: number;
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
  const d =
    dot > 1
      ? domain[0] + '***' + domain[dot - 1] + domain.slice(dot)
      : domain;
  return `${u}@${d}`;
}

function quotaClass(pct: number | null): string {
  if (pct == null) return 'neutral';
  if (pct >= 50) return 'high';
  if (pct >= 20) return 'medium';
  return 'low';
}

function tierClass(tier: string): string {
  const t = tier.toUpperCase();
  if (t.includes('ULTRA')) return 'ultra';
  if (t.includes('PRO') || t.includes('PLUS') || t.includes('TEAM')) return 'pro';
  return 'free';
}

function overallScore(a: AntigravityAccountDTO): number {
  const vals = [
    a.gemini5h.percentage,
    a.geminiWeekly.percentage,
    a.claude5h.percentage,
    a.claudeWeekly.percentage,
  ].filter((v): v is number => v != null);
  if (vals.length === 0) return -1;
  return vals.reduce((s, v) => s + v, 0) / vals.length;
}

function QuotaCell({ label, bucket }: { label: string; bucket: QuotaBucket }) {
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

export function AntigravityPage({
  accounts,
  maskEmails,
  autoSwitch,
  language,
  ideOnline,
  cliOnline,
  agServerPort,
  localEndpoint,
  storeDir,
  recycleCount,
  switchCount,
  onChangeLanguage,
  onToggleMask,
  onToggleAutoSwitch,
  onReload,
  onToast,
}: AntigravityPageProps) {
  const initialSubTab = (() => {
    const s = new URLSearchParams(window.location.search).get('sub');
    if (s === 'usage' || s === 'instances' || s === 'wakeup' || s === 'verification') return s;
    return 'overview';
  })() as ProviderSubTab;
  const [subTab, setSubTab] = useState<ProviderSubTab>(initialSubTab);
  const [showQuickSettings, setShowQuickSettings] = usePersistentState<boolean>('switchacc.ag.showQuickSettings', true);
  const [recycleOpen, setRecycleOpen] = useState(false);
  const [poolHealthOpen, setPoolHealthOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [pageSize, setPageSize] = usePersistentState<number>('switchacc.ag.pageSize', 20);
  const [currentPage, setCurrentPage] = useState(1);
  const [filterTypes, setFilterTypes] = useState<string[]>([]);
  const [selectedTags, setSelectedTags] = useState<string[]>([]);
  const [groupByTag, setGroupByTag] = usePersistentState<boolean>('switchacc.ag.groupByTag', false);
  const [sortBy, setSortBy] = usePersistentState<
    'overall' | 'gemini' | 'claude' | 'gemini_reset' | 'claude_reset' | 'switched' | 'email'
  >('switchacc.ag.sortBy', 'overall');
  const [sortDir, setSortDir] = usePersistentState<'desc' | 'asc'>('switchacc.ag.sortDir', 'desc');
  const [viewMode, setViewMode] = usePersistentState<'grid' | 'list' | 'compact'>('switchacc.ag.viewMode', 'grid');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [busyEmail, setBusyEmail] = useState<string | null>(null);
  const [refreshingAll, setRefreshingAll] = useState(false);

  // Cockpit-style Add Account Modal
  const [addOpen, setAddOpen] = useState(false);
  const [addTab, setAddTab] = useState<'oauth' | 'token' | 'import'>('oauth');
  const [oauthEmail, setOauthEmail] = useState('');
  const [oauthUrl, setOauthUrl] = useState('');
  const [oauthState, setOauthState] = useState<{
    status: 'idle' | 'pending' | 'success' | 'error';
    email?: string;
    message?: string;
  }>({ status: 'idle' });
  const [oauthCopied, setOauthCopied] = useState(false);
  const [tokenBatchInput, setTokenBatchInput] = useState('');
  const [importEmail, setImportEmail] = useState('');
  const [importToken, setImportToken] = useState('');
  const [chromeCands, setChromeCands] = useState<{ email: string; hasToken: boolean; added: boolean }[]>([]);
  const [scanningChrome, setScanningChrome] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // Cockpit 1:1 Modals (Tags, Note, Details, Export, History)
  const [tagModalAcc, setTagModalAcc] = useState<AntigravityAccountDTO | null>(null);
  const [noteModalAcc, setNoteModalAcc] = useState<AntigravityAccountDTO | null>(null);
  const [detailModalAcc, setDetailModalAcc] = useState<AntigravityAccountDTO | null>(null);
  const [errorModalAcc, setErrorModalAcc] = useState<AntigravityAccountDTO | null>(null);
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

  const normalizeAgTier = (a: AntigravityAccountDTO): 'PRO' | 'ULTRA' | 'FREE' | 'UNKNOWN' => {
    const t = (a.tier || '').toUpperCase();
    if (t.includes('ULTRA')) return 'ULTRA';
    if (t.includes('PRO') || t.includes('PLUS') || t.includes('TEAM')) return 'PRO';
    if (t.includes('FREE')) return 'FREE';
    return 'UNKNOWN';
  };

  const isTosError = (err: string) => /tos|terms|forbidden|403|license/i.test(err || '');
  const isVerifyError = (err: string) => /verify|validation|reauth|401|unauthorized/i.test(err || '');

  const tierOptions = useMemo(() => {
    const c = { PRO: 0, ULTRA: 0, FREE: 0, VERIFICATION_REQUIRED: 0, TOS_VIOLATION: 0, UNKNOWN: 0 };
    for (const a of accounts) {
      c[normalizeAgTier(a)]++;
      if (isVerifyError(a.error)) c.VERIFICATION_REQUIRED++;
      if (isTosError(a.error)) c.TOS_VIOLATION++;
    }
    return [
      { value: 'PRO', label: `PRO (${c.PRO})` },
      { value: 'ULTRA', label: `ULTRA (${c.ULTRA})` },
      { value: 'FREE', label: `FREE (${c.FREE})` },
      { value: 'VERIFICATION_REQUIRED', label: `Yêu cầu xác minh (${c.VERIFICATION_REQUIRED})` },
      { value: 'TOS_VIOLATION', label: `Vi phạm TOS (${c.TOS_VIOLATION})` },
      { value: 'UNKNOWN', label: `Không rõ (${c.UNKNOWN})` },
    ];
  }, [accounts]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = accounts.filter((a) => {
      if (q && !a.email.toLowerCase().includes(q) && !(a.note || '').toLowerCase().includes(q)) {
        return false;
      }
      if (filterTypes.length > 0) {
        const tier = normalizeAgTier(a);
        const matched = filterTypes.some((ft) => {
          if (ft === 'VERIFICATION_REQUIRED') return isVerifyError(a.error);
          if (ft === 'TOS_VIOLATION') return isTosError(a.error);
          return tier === ft;
        });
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
      if (sortBy === 'gemini') return ((a.gemini5h.percentage ?? -1) - (b.gemini5h.percentage ?? -1)) * mult;
      if (sortBy === 'claude') return ((a.claude5h.percentage ?? -1) - (b.claude5h.percentage ?? -1)) * mult;
      if (sortBy === 'gemini_reset') return (a.gemini5h.resetText || '').localeCompare(b.gemini5h.resetText || '') * mult;
      if (sortBy === 'claude_reset') return (a.claude5h.resetText || '').localeCompare(b.claude5h.resetText || '') * mult;
      return (overallScore(a) - overallScore(b)) * mult;
    });
  }, [accounts, search, filterTypes, selectedTags, sortBy, sortDir]);

  const gwStats = useMemo(() => {
    const active = accounts.find((a) => a.isCurrent);
    let okCount = 0;
    let errCount = 0;
    let proCount = 0;
    let freeCount = 0;
    let totalGemWeek = 0;
    for (const a of accounts) {
      if (a.error || a.disabled) errCount++;
      else okCount++;
      if (tierClass(a.tier) === 'free') freeCount++;
      else proCount++;
      if (a.geminiWeekly.percentage != null) totalGemWeek += Math.round(a.geminiWeekly.percentage);
    }
    const left =
      proCount > 0 && freeCount > 0
        ? `PRO (${proCount}) / FREE (${freeCount})`
        : proCount > 0
          ? `PRO (${proCount})`
          : `FREE (${freeCount})`;
    return {
      activeEmail: active ? maskEmail(active.email, maskEmails) : 'Chưa kích hoạt',
      okCount,
      errCount,
      left,
      right: `${accounts.length} Acc · ${totalGemWeek}%`,
    };
  }, [accounts, maskEmails]);

  const allSelected = filtered.length > 0 && filtered.every((a) => selected.has(a.email));

  const toggleSelect = (email: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(email)) next.delete(email);
      else next.add(email);
      return next;
    });
  };

  const toggleSelectAll = () => {
    if (allSelected) setSelected(new Set());
    else setSelected(new Set(filtered.map((a) => a.email)));
  };

  const handleRefreshAll = async () => {
    const started = Date.now();
    setRefreshingAll(true);
    try {
      const res = await api.agRefreshAll();
      await onReload();
      onToast(res.message || 'Đã làm mới toàn bộ tài khoản Antigravity');
    } catch (e: any) {
      onToast(`Lỗi làm mới: ${e?.message || e}`);
    } finally {
      const wait = Math.max(0, 650 - (Date.now() - started));
      window.setTimeout(() => setRefreshingAll(false), wait);
    }
  };

  // Native Antigravity switch (strictly untouched backend mechanism)
  const handleSwitch = async (email: string) => {
    setBusyEmail(email);
    try {
      const res = await api.agSwitch(email);
      await onReload();
      onToast(res.message || `Đã chuyển sang ${email}`);
    } catch (e: any) {
      onToast(`Chuyển thất bại: ${e?.message || e}`);
    } finally {
      setBusyEmail(null);
    }
  };

  const handleRefreshOne = async (email: string) => {
    setBusyEmail(email);
    try {
      const res = await api.agRefreshOne(email);
      await onReload();
      onToast(res.message || `Đã cập nhật hạn mức ${email}`);
    } catch (e: any) {
      onToast(`Lỗi cập nhật: ${e?.message || e}`);
    } finally {
      setBusyEmail(null);
    }
  };

  const handleToggle = async (acc: AntigravityAccountDTO) => {
    setBusyEmail(acc.email);
    try {
      await api.agToggleDisabled(acc.email, !acc.disabled);
      await onReload();
      onToast(acc.disabled ? `Đã bật ${acc.email}` : `Đã tắt ${acc.email}`);
    } catch (e: any) {
      onToast(`Lỗi: ${e?.message || e}`);
    } finally {
      setBusyEmail(null);
    }
  };

  const handleDelete = (email: string) => {
    setConfirmState({
      title: 'Xóa tài khoản Antigravity',
      message: `Bạn có chắc muốn xóa tài khoản ${email} khỏi switchacc?\nTài khoản sẽ được chuyển vào Thùng rác để có thể khôi phục sau.`,
      confirmLabel: 'Xóa tài khoản',
      onConfirm: async () => {
        setBusyEmail(email);
        try {
          await api.agDelete(email);
          setSelected((prev) => {
            const next = new Set(prev);
            next.delete(email);
            return next;
          });
          await onReload();
          onToast(`Đã xóa ${email}`);
        } catch (e: any) {
          onToast(`Xóa thất bại: ${e?.message || e}`);
        } finally {
          setBusyEmail(null);
          setConfirmState(null);
        }
      },
    });
  };

  const handleExport = async (ids: string[], label: string) => {
    try {
      const res = await api.agExport(ids);
      setExportModal({
        title: `Xuất JSON Antigravity (${res.count} tài khoản)`,
        json: res.json,
        filename: `antigravity_${label}.json`,
      });
    } catch (e: any) {
      onToast(`Xuất JSON lỗi: ${e?.message || e}`);
    }
  };

  const handleOpenHistory = async () => {
    try {
      const res = await api.getHistory('antigravity');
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
      for (const email of ids) {
        await api.agRefreshOne(email);
      }
      await onReload();
      onToast(`Đã làm mới ${ids.length} tài khoản đã chọn`);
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
      title: 'Xóa nhiều tài khoản Antigravity',
      message: `Bạn có chắc muốn xóa ${ids.length} tài khoản Antigravity đã chọn?\nCác tài khoản sẽ được chuyển vào Thùng rác.`,
      confirmLabel: `Xóa ${ids.length} tài khoản`,
      onConfirm: async () => {
        for (const email of ids) {
          try {
            await api.agDelete(email);
          } catch {
            // continue remaining
          }
        }
        setSelected(new Set());
        await onReload();
        onToast(`Đã xóa ${ids.length} tài khoản`);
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
        const st = await api.getOAuthStatus('antigravity');
        if (!active) return;
        if (st.authUrl && !oauthUrl) setOauthUrl(st.authUrl);
        if (st.status === 'success') {
          setOauthState({ status: 'success', email: st.email, message: st.message });
          await onReload();
          onToast(st.message || `Đã thêm tài khoản ${st.email || ''}`);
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
    setOauthState({ status: 'pending', message: 'Đang chờ xác thực tài khoản Google trên trình duyệt...' });
    try {
      const res = await api.agStartOAuth(oauthEmail.trim());
      if (res.authUrl) setOauthUrl(res.authUrl);
      onToast(res.message || 'Đã mở trình duyệt đăng nhập OAuth Google');
    } catch (e: any) {
      setOauthState({ status: 'error', message: `Lỗi OAuth: ${e?.message || e}` });
      onToast(`Lỗi OAuth: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleCaptureCurrent = async () => {
    setSubmitting(true);
    try {
      const res = await api.agAddCurrent();
      await onReload();
      setAddOpen(false);
      onToast(res.message || 'Đã thu thập phiên Antigravity hiện tại');
    } catch (e: any) {
      onToast(`Lỗi: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleImportTokenOrBatch = async () => {
    setSubmitting(true);
    try {
      if (tokenBatchInput.trim()) {
        const res = await api.agImportBatch(tokenBatchInput.trim());
        await onReload();
        setTokenBatchInput('');
        setAddOpen(false);
        onToast(res.message || 'Đã nhập danh sách tài khoản');
      } else if (importEmail.trim() && importToken.trim()) {
        const res = await api.agImportToken(importEmail.trim(), importToken.trim());
        await onReload();
        setImportEmail('');
        setImportToken('');
        setAddOpen(false);
        onToast(res.message || 'Đã lưu tài khoản thành công');
      } else {
        onToast('Nhập Email + Refresh Token hoặc dán JSON / danh sách email|token');
      }
    } catch (e: any) {
      onToast(`Lỗi nhập: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleScanChrome = async () => {
    setScanningChrome(true);
    try {
      const res = await api.agScanChrome();
      setChromeCands(res.candidates || []);
      onToast(`Quét thấy ${(res.candidates || []).length} hồ sơ Chrome`);
    } catch (e: any) {
      onToast(`Quét Chrome lỗi: ${e?.message || e}`);
    } finally {
      setScanningChrome(false);
    }
  };

  const handleFileImport = async (file: File | undefined) => {
    if (!file) return;
    const text = await file.text();
    setSubmitting(true);
    try {
      const res = await api.agImportBatch(text);
      await onReload();
      setAddOpen(false);
      onToast(res.message || 'Đã nhập từ file JSON');
    } catch (e: any) {
      onToast(`Lỗi đọc file: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const gwEndpoint =
    agServerPort > 0
      ? `http://127.0.0.1:${agServerPort}`
      : localEndpoint
        ? `${localEndpoint}/api/ag`
        : 'http://127.0.0.1';

  return (
    <main className="main-content accounts-page antigravity-overview">
      <header className="account-page-header">
        <div className="page-top-strip">
          <div className="page-top-strip-left">
            <span className="page-top-strip-label">Quản lý tài khoản</span>
          </div>
          <div className="page-top-strip-right">
            <div className="ag-installed-version-badge">
              <span className={`switchacc-dot ${ideOnline ? 'green' : 'amber'}`} />
              <span>IDE: {ideOnline ? 'Online' : 'Offline'}</span>
              <span style={{ opacity: 0.35 }}>|</span>
              <span className={`switchacc-dot ${cliOnline ? 'green' : 'amber'}`} />
              <span>CLI: {cliOnline ? 'Running' : 'Idle'}</span>
            </div>
          </div>
        </div>

        <div className="page-tabs-row page-tabs-center page-tabs-row-with-leading">
          <div className="page-tabs-leading">
            <div className="platform-group-switcher-trigger">
              <RobotIcon size={16} />
              <span className="platform-group-switcher-trigger-label">Antigravity</span>
            </div>
          </div>
          <div className="page-tabs filter-tabs">
            <button
              type="button"
              className={`filter-tab${subTab === 'overview' ? ' active' : ''}`}
              onClick={() => setSubTab('overview')}
            >
              <span className="tab-icon">
                <RobotIcon size={15} />
              </span>
              <span>Tổng quan tài khoản</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'usage' ? ' active' : ''}`}
              onClick={() => setSubTab('usage')}
            >
              <BarChart3 className="tab-icon" size={14} />
              <span>Mức dùng phiên</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'instances' ? ' active' : ''}`}
              onClick={() => setSubTab('instances')}
            >
              <Layers className="tab-icon" size={14} />
              <span>Nhiều phiên bản</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'wakeup' ? ' active' : ''}`}
              onClick={() => setSubTab('wakeup')}
            >
              <AlarmClock className="tab-icon" size={14} />
              <span>Nhiệm vụ đánh thức</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'verification' ? ' active' : ''}`}
              onClick={() => setSubTab('verification')}
            >
              <ShieldCheck className="tab-icon" size={14} />
              <span>Yêu cầu xác minh</span>
            </button>
          </div>
        </div>
      </header>

      {subTab === 'usage' && (
        <SessionUsageSubView platform="antigravity" platformLabel="Antigravity" />
      )}

      {subTab === 'instances' && (
        <InstancesSubView
          platform="antigravity"
          platformLabel="Antigravity"
          accounts={accounts.map((a) => a.email)}
          onSyncLocal={() => void handleCaptureCurrent()}
          onToast={onToast}
        />
      )}

      {subTab === 'wakeup' && (
        <WakeupSubView
          platform="antigravity"
          platformLabel="Antigravity"
          accounts={accounts.map((a) => a.email)}
          onToast={onToast}
        />
      )}

      {subTab === 'verification' && (
        <VerificationSubView
          platform="antigravity"
          platformLabel="Antigravity"
          allAccounts={accounts.map((a) => ({
            email: a.email,
            tier: (a.tier || 'FREE').toUpperCase(),
            error: a.error,
            lastUpdated: a.lastUpdated,
          }))}
          onRefreshOne={(email) => void handleRefreshOne(email)}
          onReauth={(email) => {
            setOauthEmail(email);
            setAddTab('oauth');
            setAddOpen(true);
          }}
          onReload={onReload}
          onToast={onToast}
        />
      )}

      {subTab === 'overview' && (
      <>
      <TokenSummaryStrip platform="antigravity" onOpenDetail={() => setSubTab('usage')} />

      {/* Cockpit 1:1 Toolbar */}
      <div className="toolbar account-overview-toolbar">
        <div className="toolbar-left">
          <div className="search-box">
            <Search size={16} className="search-icon" />
            <input
              type="text"
              placeholder="Tìm kiếm tài khoản..."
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
            options={tierOptions}
            selectedValues={filterTypes}
            allLabel={`Tất cả (${accounts.length})`}
            filterLabel="Lọc"
            onToggleValue={(v) =>
              setFilterTypes((prev) => (prev.includes(v) ? prev.filter((x) => x !== v) : [...prev, v]))
            }
            onClear={() => setFilterTypes([])}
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
          />

          <select
            className="switchacc-toolbar-select"
            value={sortBy}
            onChange={(e) => setSortBy(e.target.value as any)}
            title="Sắp xếp tài khoản"
          >
            <option value="overall">Theo tổng hạn mức</option>
            <option value="gemini">Theo hạn mức Gemini</option>
            <option value="claude">Theo hạn mức Claude</option>
            <option value="gemini_reset">Theo thời gian đặt lại Gemini</option>
            <option value="claude_reset">Theo thời gian đặt lại Claude</option>
            <option value="switched">Theo lần chuyển gần nhất</option>
            <option value="email">Theo Email</option>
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
            title="Tự động chuyển tài khoản khi hết hạn mức"
          >
            <span className={`switchacc-dot${autoSwitch ? ' green' : ''}`} />
            <span>Auto-Switch: {autoSwitch ? 'Bật' : 'Tắt'}</span>
          </button>

          <button
            type="button"
            className="btn btn-primary icon-only"
            onClick={() => setAddOpen(true)}
            title="Thêm tài khoản Antigravity"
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
            title={maskEmails ? 'Hiện đầy đủ email' : 'Ẩn email (chế độ riêng tư)'}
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
            onClick={() => void api.openFolder('ag')}
            title="Mở thư mục kho tài khoản"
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

          <button
            type="button"
            className={`btn btn-secondary icon-only${showQuickSettings ? ' active' : ''}`}
            onClick={() => setShowQuickSettings((v) => !v)}
            title="Bật/Tắt thanh thiết lập Antigravity Desktop"
          >
            <SlidersHorizontal size={15} />
          </button>
        </div>
      </div>

      {showQuickSettings && (
        <AntigravityCommonSettingsStrip
          onDismiss={() => setShowQuickSettings(false)}
          onToast={onToast}
        />
      )}

      {/* Cockpit Selection Bar */}
      <div className="switchacc-select-bar">
        <label className="switchacc-select-all">
          <input type="checkbox" checked={allSelected} onChange={toggleSelectAll} />
          <span>Chọn tất cả</span>
        </label>

        <span className="switchacc-count-pill">Tất cả {filtered.length}</span>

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
            title="Mở thùng rác tài khoản đã xóa"
          >
            <Trash2 size={13} />
            <span>Thùng rác{recycleCount > 0 ? ` (${recycleCount})` : ''}</span>
          </button>
        </div>
      </div>

      <div className="grid-view-container antigravity-grid-view">
        {groupByTag ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            {(() => {
              const groups = new Map<string, AntigravityAccountDTO[]>();
              for (const acc of filtered) {
                const key = acc.tags && acc.tags.length > 0 ? acc.tags[0] : 'Chưa gắn thẻ';
                const list = groups.get(key) || [];
                list.push(acc);
                groups.set(key, list);
              }
              return Array.from(groups.entries()).map(([gName, items]) => (
                <div key={gName} className="switchacc-tag-group-section">
                  <div className="switchacc-tag-group-header">
                    <span>{gName}</span>
                    <span className="switchacc-count-pill">{items.length}</span>
                  </div>
                  <div className="accounts-grid">
                    {items.map((acc) => (
                      <div key={acc.email} className={`account-card${acc.isCurrent ? ' current' : ''}`}>
                        <div className="card-top">
                          <span className="account-email">{maskEmail(acc.email, maskEmails)}</span>
                          {acc.isCurrent && <span className="current-tag">Hiện tại</span>}
                          <span className={`tier-badge ${tierClass(acc.tier)}`}>{(acc.tier || 'FREE').toUpperCase()}</span>
                        </div>
                        <div className="card-quota-grid antigravity-card-quota">
                          <div className="ag-quota-grid">
                            <div className="ag-quota-family">
                              <span className="ag-quota-family-name" data-family="Gemini">Gemini</span>
                              <QuotaCell label="5h" bucket={acc.gemini5h} />
                              <QuotaCell label="Tuần" bucket={acc.geminiWeekly} />
                            </div>
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              ));
            })()}
          </div>
        ) : (
        <div
          className="accounts-grid"
          style={viewMode === 'list' || viewMode === 'compact' ? { gridTemplateColumns: '1fr' } : undefined}
        >
          {/* Common Port / Pool Monitor Card (preserves 100% native Antigravity switch mechanism) */}
          <ProviderGatewayCard
            title="Cổng chung"
            badgeText="Giám sát phiên"
            running={ideOnline || cliOnline}
            runningLabel={ideOnline || cliOnline ? 'Đang chạy' : 'Chờ phiên'}
            endpoint={gwEndpoint}
            endpointScope="Cục bộ"
            keyLabel="Phiên đang chạy"
            keyValue={gwStats.activeEmail}
            subLabel="Đồng bộ Auth"
            subValue="Antigravity IDE / CLI (accounts_store)"
            poolSummaryLeft={gwStats.left}
            poolSummaryRight={gwStats.right}
            okCount={gwStats.okCount}
            errCount={gwStats.errCount}
            scopeNote="Phạm vi truy cập: Chỉ cục bộ"
            autoSwitch={autoSwitch}
            onAddAccount={() => setCollectionOpen(true)}
            onOpenFolder={async () => {
              try {
                const res = await api.openTerminal('ag');
                onToast(res.message || 'Đã mở Antigravity CLI');
              } catch (e: any) {
                onToast(e?.message || 'Không thể mở terminal');
              }
            }}
            onOpenPoolPanel={() => setPoolHealthOpen(true)}
            onOpenDetails={() => setSubTab('usage')}
            onSyncLocal={() => void handleCaptureCurrent()}
            onLaunchApp={async () => {
              try {
                const res = await api.launchApp('ag');
                onToast(res.message || 'Đã khởi chạy Antigravity');
              } catch (e: any) {
                onToast(e?.message || 'Không thể khởi chạy Antigravity');
              }
            }}
            onRefreshAll={() => void handleRefreshAll()}
            onToggleAutoSwitch={onToggleAutoSwitch}
            onToast={onToast}
          />

          {filtered.slice((currentPage - 1) * pageSize, currentPage * pageSize).map((acc) => {
            const isSelected = selected.has(acc.email);
            const isBusy = busyEmail === acc.email;
            return (
              <div
                key={acc.email}
                className={`account-card${acc.isCurrent ? ' current' : ''}${acc.disabled ? ' disabled' : ''}${isSelected ? ' selected' : ''}`}
              >
                <div className="card-top">
                  <div className="card-select">
                    <input
                      type="checkbox"
                      checked={isSelected}
                      onChange={() => toggleSelect(acc.email)}
                    />
                  </div>
                  <span className="account-email" title={maskEmail(acc.email, maskEmails)}>
                    {maskEmail(acc.email, maskEmails)}
                  </span>
                  {acc.isCurrent && <span className="current-tag">Hiện tại</span>}
                  {acc.disabled && <span className="status-pill disabled">Đã tắt</span>}
                  {acc.isForbidden && (
                    <span
                      className="status-pill forbidden"
                      title={acc.warningDetail || 'API trả về 403 Forbidden'}
                      onClick={() => setErrorModalAcc(acc)}
                      style={{ cursor: 'pointer' }}
                    >
                      <Lock size={11} />
                      <span>403</span>
                    </span>
                  )}
                  {!acc.isForbidden && acc.warningKind && (
                    <span
                      className={`status-pill ${
                        acc.warningKind === 'tos_violation' || acc.warningKind === 'auth_invalid'
                          ? 'forbidden'
                          : 'warning'
                      }`}
                      title={acc.warningDetail || acc.error}
                      onClick={() => setErrorModalAcc(acc)}
                      style={{ cursor: 'pointer' }}
                    >
                      <AlertTriangle size={11} />
                      <span>{acc.warningTitle || 'Cảnh báo'}</span>
                    </span>
                  )}
                  <span className={`tier-badge ${tierClass(acc.tier)}`}>
                    {(acc.tier || 'FREE').toUpperCase()}
                  </span>
                  {acc.isGcpTos && (
                    <span className="switchacc-gw-chip" title="Tài khoản GCP ToS">
                      GCP ToS
                    </span>
                  )}
                </div>

                <div className="account-sub-line antigravity-account-meta-inline" style={{ justifyContent: 'space-between', flexWrap: 'wrap', gap: 6 }}>
                  <span className="account-last-used">
                    <Clock size={12} />
                    <span>Lần làm mới: {acc.lastUpdated || 'Chưa đồng bộ'}</span>
                  </span>
                  <div style={{ display: 'inline-flex', gap: 5, alignItems: 'center' }}>
                    <button
                      type="button"
                      className="switchacc-meta-chip"
                      onClick={() => setNoteModalAcc(acc)}
                      title="Ghi chú tài khoản"
                    >
                      <FileText size={11} />
                      <span>{acc.note ? 'Ghi chú' : 'Thêm'}</span>
                    </button>
                    <button
                      type="button"
                      className="switchacc-meta-chip"
                      onClick={() => {
                        setOauthEmail(acc.email);
                        setAddTab('oauth');
                        setAddOpen(true);
                      }}
                      title="Ủy nhiệm / Xác thực OAuth"
                    >
                      <ShieldCheck size={11} />
                      <span>Ủy nhiệm</span>
                    </button>
                  </div>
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

                {acc.validationUrl && (
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginBottom: 8 }}>
                    <button
                      type="button"
                      className="btn btn-sm btn-secondary"
                      style={{ color: 'var(--warning, #e1c28d)', borderColor: 'var(--warning, #e1c28d)' }}
                      onClick={() => void api.openUrl(acc.validationUrl!)}
                      title={acc.validationUrl}
                    >
                      <ExternalLink size={12} />
                      <span>Xác minh web</span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm btn-secondary"
                      onClick={async () => {
                        try {
                          await navigator.clipboard.writeText(acc.validationUrl!);
                          onToast('Đã sao chép liên kết xác minh');
                        } catch {
                          onToast('Không thể sao chép liên kết');
                        }
                      }}
                    >
                      <Copy size={12} />
                      <span>Sao chép liên kết</span>
                    </button>
                  </div>
                )}

                {(acc.error || acc.warningKind) && viewMode !== 'compact' && (
                  <div
                    className="switchacc-error-banner"
                    style={{
                      display: 'flex',
                      alignItems: 'flex-start',
                      justifyContent: 'space-between',
                      gap: 8,
                      ...(acc.warningKind === 'client_tos_unsupported' ||
                      acc.warningKind === 'quota_stale' ||
                      acc.warningKind === 'verification_required'
                        ? {
                            background: 'rgba(225, 194, 141, 0.1)',
                            borderColor: 'rgba(225, 194, 141, 0.35)',
                            color: '#e1c28d',
                          }
                        : {}),
                    }}
                  >
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <AlertTriangle
                        size={13}
                        style={{ display: 'inline', verticalAlign: '-2px', marginRight: 6 }}
                      />
                      <span>{acc.error || acc.warningTitle}</span>
                    </div>
                    <button
                      type="button"
                      className="switchacc-meta-chip"
                      onClick={() => setErrorModalAcc(acc)}
                      style={{ flexShrink: 0 }}
                    >
                      Chi tiết
                    </button>
                  </div>
                )}

                <div className="card-quota-grid antigravity-card-quota">
                  {acc.isForbidden ? (
                    <div className="quota-forbidden" title={acc.warningDetail || acc.error}>
                      <Lock size={14} />
                      <span>Tài khoản không có quyền (403 Forbidden), đã bỏ qua tự động làm mới</span>
                    </div>
                  ) : (
                  <div className="ag-quota-grid">
                    <div className="ag-quota-family" role="group" aria-label="Gemini">
                      <span className="ag-quota-family-name" data-family="Gemini">
                        Gemini
                      </span>
                      <QuotaCell label="5h" bucket={acc.gemini5h} />
                      <QuotaCell label="Tuần" bucket={acc.geminiWeekly} />
                    </div>
                    {viewMode !== 'compact' && (
                      <div className="ag-quota-family" role="group" aria-label="Claude">
                        <span className="ag-quota-family-name" data-family="Claude">
                          Claude
                        </span>
                        <QuotaCell label="5h" bucket={acc.claude5h} />
                        <QuotaCell label="Tuần" bucket={acc.claudeWeekly} />
                      </div>
                    )}
                  </div>
                  )}

                  {viewMode !== 'compact' && (
                    <div className="quota-credits-field">
                      <span className="quota-credits-label">
                        Tín dụng AI khả dụng: {acc.credits || '0'}
                      </span>
                    </div>
                  )}
                </div>

                {/* Cockpit 1:1 Card Action Bar */}
                <div className="card-footer antigravity-card-footer">
                  <div className="antigravity-card-actions">
                    {(acc.warningKind || acc.error) && (
                      <button
                        type="button"
                        className="card-action-btn is-danger"
                        onClick={() => setErrorModalAcc(acc)}
                        title={acc.warningTitle || 'Xem chi tiết lỗi / cảnh báo'}
                      >
                        <AlertTriangle size={14} />
                      </button>
                    )}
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
                          void api.launchApp('ag').then((res) => onToast(res.message || 'Đã khởi chạy Antigravity'));
                        } else {
                          void handleSwitch(acc.email);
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
                      onClick={() => handleRefreshOne(acc.email)}
                      disabled={isBusy}
                      title="Làm mới hạn mức"
                    >
                      <RefreshCw size={14} className={isBusy ? 'loading-spinner' : ''} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn"
                      onClick={() => void handleExport([acc.email], acc.email.split('@')[0] || 'account')}
                      title="Xuất JSON tài khoản này"
                    >
                      <Upload size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${acc.disabled ? '' : ' active'}`}
                      onClick={() => handleToggle(acc)}
                      disabled={isBusy}
                      title={acc.disabled ? 'Bật tài khoản trong vòng Auto-Switch' : 'Tắt khỏi Auto-Switch'}
                    >
                      <Power size={14} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn danger"
                      onClick={() => handleDelete(acc.email)}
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
        )}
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
      />
      </>
      )}

      {recycleOpen && (
        <RecycleBinModal
          platform="antigravity"
          onRestored={onReload}
          onClose={() => setRecycleOpen(false)}
          onToast={onToast}
        />
      )}

      {poolHealthOpen && (
        <PoolHealthModal
          title="Trạng thái pool Antigravity"
          onClose={() => setPoolHealthOpen(false)}
          accounts={accounts.map((a) => ({
            email: maskEmail(a.email, maskEmails),
            tier: (a.tier || 'FREE').toUpperCase(),
            ok: !a.error && !a.disabled,
            error: a.error,
            pct5h: a.gemini5h.percentage == null ? '-' : `${Math.round(a.gemini5h.percentage)}%`,
            pctWeek: a.geminiWeekly.percentage == null ? '-' : `${Math.round(a.geminiWeekly.percentage)}%`,
          }))}
        />
      )}

      {/* Add Account Modal */}
      {addOpen && (
        <div className="switchacc-modal-backdrop" onClick={() => setAddOpen(false)}>
          <div className="switchacc-modal" style={{ width: 'min(580px, 100%)' }} onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>Thêm tài khoản Antigravity</h3>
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
                  <span>OAuth Google</span>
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
                  <input
                    className="switchacc-input"
                    placeholder="Email Google dự kiến (không bắt buộc)"
                    value={oauthEmail}
                    onChange={(e) => setOauthEmail(e.target.value)}
                  />
                  <button type="button" className="btn btn-primary" onClick={handleStartOAuth} disabled={submitting || oauthState.status === 'pending'}>
                    {oauthState.status === 'pending' ? <RefreshCw size={15} className="loading-spinner" /> : <Globe size={15} />}
                    <span>{oauthState.status === 'pending' ? 'Đang chờ xác thực trên trình duyệt...' : 'Mở trình duyệt đăng nhập OAuth Google'}</span>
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
                            void api.resetOAuthStatus('antigravity');
                          }}
                        >
                          Hoàn tất
                        </button>
                      )}
                    </div>
                  )}
                  {oauthUrl && (
                    <div style={{ display: 'flex', gap: 6 }}>
                      <input className="switchacc-input" value={oauthUrl} readOnly />
                      <button
                        type="button"
                        className="btn btn-secondary icon-only"
                        onClick={() => {
                          void navigator.clipboard?.writeText(oauthUrl);
                          setOauthCopied(true);
                          setTimeout(() => setOauthCopied(false), 1600);
                        }}
                      >
                        {oauthCopied ? <Check size={14} /> : <Copy size={14} />}
                      </button>
                    </div>
                  )}
                </div>
              )}

              {addTab === 'token' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>Nhập lẻ 1 tài khoản:</div>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                    <input
                      className="switchacc-input"
                      placeholder="Email (user@gmail.com)"
                      value={importEmail}
                      onChange={(e) => setImportEmail(e.target.value)}
                    />
                    <input
                      className="switchacc-input"
                      placeholder="Refresh Token (1//0g...)"
                      value={importToken}
                      onChange={(e) => setImportToken(e.target.value)}
                    />
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)', marginTop: 4 }}>
                    Hoặc nhập hàng loạt (JSON hoặc mỗi dòng <code>email|refresh_token</code>):
                  </div>
                  <textarea
                    className="switchacc-input switchacc-textarea"
                    placeholder={'[{"email":"a@gmail.com","refresh_token":"1//0g..."}]\nhoặc:\na@gmail.com|1//0g...'}
                    value={tokenBatchInput}
                    onChange={(e) => setTokenBatchInput(e.target.value)}
                  />
                </div>
              )}

              {addTab === 'import' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <button
                    type="button"
                    className="btn btn-primary"
                    onClick={handleCaptureCurrent}
                    disabled={submitting}
                  >
                    <Download size={15} />
                    <span>Thu thập phiên Antigravity IDE / CLI đang mở</span>
                  </button>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      onClick={handleScanChrome}
                      disabled={scanningChrome}
                    >
                      <Search size={14} />
                      <span>{scanningChrome ? 'Đang quét...' : 'Quét hồ sơ Chrome cục bộ'}</span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      onClick={() => fileInputRef.current?.click()}
                      disabled={submitting}
                    >
                      <FileUp size={14} />
                      <span>Chọn file JSON từ máy</span>
                    </button>
                    <input
                      ref={fileInputRef}
                      type="file"
                      accept=".json,.txt"
                      style={{ display: 'none' }}
                      onChange={(e) => void handleFileImport(e.target.files?.[0])}
                    />
                  </div>
                  {chromeCands.length > 0 && (
                    <div className="switchacc-cand-list">
                      {chromeCands.map((c) => (
                        <div key={c.email} className="switchacc-cand-item">
                          <span>{c.email}</span>
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            onClick={() => {
                              setOauthEmail(c.email);
                              setAddTab('oauth');
                            }}
                          >
                            {c.added ? 'Đã có' : 'Xác thực OAuth'}
                          </button>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setAddOpen(false)}>
                Đóng
              </button>
              {addTab === 'token' && (
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={handleImportTokenOrBatch}
                  disabled={submitting}
                >
                  <KeyRound size={15} />
                  <span>Lưu tài khoản</span>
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
            await api.setTags('antigravity', tagModalAcc.email, tags);
            await onReload();
            onToast('Đã lưu thẻ tài khoản');
          }}
        />
      )}

      {noteModalAcc && (
        <NoteModal
          email={maskEmail(noteModalAcc.email, maskEmails)}
          initialNote={noteModalAcc.note || ''}
          onClose={() => setNoteModalAcc(null)}
          onSave={async (note) => {
            await api.setNote('antigravity', noteModalAcc.email, note);
            await onReload();
            onToast('Đã lưu ghi chú tài khoản');
          }}
        />
      )}

      {detailModalAcc && (
        <DetailsModal
          title={`Chi tiết Antigravity - ${maskEmail(detailModalAcc.email, maskEmails)}`}
          onClose={() => setDetailModalAcc(null)}
          errorText={detailModalAcc.error}
          rows={[
            { label: 'Email', value: maskEmail(detailModalAcc.email, maskEmails) },
            { label: 'Gói (Tier)', value: (detailModalAcc.tier || 'FREE').toUpperCase() },
            { label: 'Trạng thái', value: detailModalAcc.isCurrent ? 'Đang hoạt động' : detailModalAcc.disabled ? 'Đã tắt' : 'Sẵn sàng' },
            { label: 'Project ID', value: detailModalAcc.projectId || '-' },
            { label: 'Gemini (5h / Tuần)', value: `${detailModalAcc.gemini5h.percentage ?? '-'}% / ${detailModalAcc.geminiWeekly.percentage ?? '-'}%` },
            { label: 'Claude (5h / Tuần)', value: `${detailModalAcc.claude5h.percentage ?? '-'}% / ${detailModalAcc.claudeWeekly.percentage ?? '-'}%` },
            { label: 'Tín dụng AI khả dụng', value: detailModalAcc.credits || '0' },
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

      {errorModalAcc && (
        <div className="switchacc-modal-backdrop" onClick={() => setErrorModalAcc(null)}>
          <div className="switchacc-modal" style={{ width: 'min(580px, 100%)' }} onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <AlertTriangle size={16} style={{ color: '#e1c28d' }} />
                <h3>Chi tiết cảnh báo - {errorModalAcc.warningTitle || 'Lỗi hạn mức'}</h3>
              </div>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setErrorModalAcc(null)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12.5, color: 'var(--text-secondary)' }}>
                <span>Tài khoản: <strong>{maskEmail(errorModalAcc.email, maskEmails)}</strong></span>
                <span>Phân loại: <code>{errorModalAcc.warningKind || 'unknown'}</code></span>
              </div>
              <pre
                style={{
                  margin: 0,
                  padding: 12,
                  borderRadius: 8,
                  background: 'var(--bg-primary)',
                  border: '1px solid var(--border)',
                  fontSize: 12.5,
                  lineHeight: 1.5,
                  whiteSpace: 'pre-wrap',
                  wordBreak: 'break-word',
                  maxHeight: 280,
                  overflow: 'auto',
                }}
              >
                {errorModalAcc.warningDetail || errorModalAcc.error || 'Không có thông điệp chi tiết.'}
              </pre>
            </div>
            <div className="switchacc-modal-footer">
              {errorModalAcc.validationUrl && (
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={() => void api.openUrl(errorModalAcc.validationUrl!)}
                >
                  <ExternalLink size={13} />
                  <span>Mở trang xác minh</span>
                </button>
              )}
              {(errorModalAcc.warningKind === 'client_tos_unsupported' ||
                errorModalAcc.warningKind === 'auth_invalid') && (
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={() => {
                    const targetEmail = errorModalAcc.email;
                    setErrorModalAcc(null);
                    setOauthEmail(targetEmail);
                    setAddTab('oauth');
                    setAddOpen(true);
                  }}
                >
                  <Globe size={13} />
                  <span>Đăng nhập OAuth Google</span>
                </button>
              )}
              <button
                type="button"
                className="btn btn-secondary"
                onClick={async () => {
                  try {
                    await navigator.clipboard.writeText(
                      errorModalAcc.warningDetail || errorModalAcc.error || '',
                    );
                    onToast('Đã sao chép chi tiết lỗi');
                  } catch {
                    onToast('Không thể sao chép');
                  }
                }}
              >
                <Copy size={13} />
                <span>Sao chép</span>
              </button>
              <button type="button" className="btn btn-secondary" onClick={() => setErrorModalAcc(null)}>
                Đóng
              </button>
            </div>
          </div>
        </div>
      )}

      {collectionOpen && (
        <ApiCollectionModal
          platform="antigravity"
          maskEmails={maskEmails}
          accounts={accounts.map((a) => ({
            id: a.email,
            email: a.email,
            platform: 'antigravity',
            tier: a.tier || 'FREE',
            disabled: a.disabled,
            isCurrent: a.isCurrent,
            tags: a.tags || [],
            pct5h: a.gemini5h.percentage,
            pctWeekly: a.geminiWeekly.percentage,
          }))}
          onClose={() => setCollectionOpen(false)}
          onSaved={(count) => onToast(`Đã lưu bộ sưu tập API Antigravity (${count} tài khoản)`)}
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
          title="Lịch sử chuyển tài khoản Antigravity"
          items={historyItems}
          onClose={() => setHistoryOpen(false)}
          onClear={async () => {
            await api.clearHistory('antigravity');
            setHistoryItems([]);
            onToast('Đã xóa lịch sử chuyển Antigravity');
          }}
        />
      )}
    </main>
  );
}
