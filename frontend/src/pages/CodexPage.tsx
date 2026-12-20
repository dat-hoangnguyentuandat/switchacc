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
  Check,
  Terminal,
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
  type AccountPool,
  type CodexAccountDTO,
  type QuotaBucket,
  type SwitchHistoryEntryDTO,
} from '../api';
import { usePersistentState } from '../utils/usePersistentState';
import { useI18n } from '../utils/i18n';

interface CodexPageProps {
  accounts: CodexAccountDTO[];
  maskEmails: boolean;
  autoSwitch: boolean;
  accountPool?: AccountPool | null;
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
  accountPool,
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
  const { tr } = useI18n();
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
      { value: 'ERROR', label: `${tr('Lỗi / Cảnh báo', 'Error / Warning', '错误 / 警告')} (${c.ERROR})` },
    ];
  }, [accounts, tr]);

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

  const poolAccounts = useMemo(() => accountPool == null ? accounts :
    accounts.filter((a) => Object.hasOwn(accountPool, a.email.trim().toLowerCase())), [accounts, accountPool]);

  const gwStats = useMemo(() => {
    const active = accounts.find((a) => a.isCurrent);
    let okCount = 0;
    let errCount = 0;
    let paidCount = 0;
    let freeCount = 0;
    let totalWeek = 0;
    for (const a of poolAccounts) {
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
      activeEmail: active ? maskEmail(active.email, maskEmails) : tr('Chưa kích hoạt', 'Not active', '未激活'),
      okCount,
      errCount,
      left,
      right: `${poolAccounts.length} ${tr('Tuần', 'Week', '每周')} ${totalWeek}%`,
    };
  }, [accounts, poolAccounts, maskEmails, tr]);

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const visiblePage = Math.min(currentPage, totalPages);
  useEffect(() => setCurrentPage(1), [search, filterPlans, selectedTags]);
  useEffect(() => setCurrentPage((page) => Math.min(page, totalPages)), [totalPages]);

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
      onToast(res.message || tr('Đã làm mới toàn bộ tài khoản Codex', 'Refreshed all Codex accounts', '已刷新所有 Codex 账号'));
    } catch (e: any) {
      onToast(`${tr('Lỗi làm mới', 'Refresh error', '刷新失败')}: ${e?.message || e}`);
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
      onToast(res.message || tr(`Đã chuyển sang ${acc.email}`, `Switched to ${acc.email}`, `已切换到 ${acc.email}`));
    } catch (e: any) {
      onToast(`${tr('Chuyển thất bại', 'Switch failed', '切换失败')}: ${e?.message || e}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleQuickLaunchCLI = async (acc: CodexAccountDTO) => {
    setBusyId(acc.id);
    try {
      if (!acc.isCurrent) {
        await api.codexSwitch(acc.id);
        await onReload();
      }
      const res = await api.openTerminal('codex');
      onToast(res.message || tr('Đã mở Codex CLI', 'Opened Codex CLI', '已打开 Codex CLI'));
    } catch (e: any) {
      onToast(`${tr('Không thể mở CLI', 'Could not launch CLI', '无法启动 CLI')}: ${e?.message || e}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleRefreshOne = async (acc: CodexAccountDTO) => {
    setBusyId(acc.id);
    try {
      const res = await api.codexRefreshOne(acc.id);
      await onReload();
      onToast(res.message || tr(`Đã cập nhật hạn mức ${acc.email}`, `Updated quota for ${acc.email}`, `已更新 ${acc.email} 的配额`));
    } catch (e: any) {
      onToast(`${tr('Lỗi cập nhật', 'Update error', '更新失败')}: ${e?.message || e}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleToggle = async (acc: CodexAccountDTO) => {
    setBusyId(acc.id);
    try {
      await api.codexToggleDisabled(acc.id, !acc.disabled);
      await onReload();
      onToast(
        acc.disabled
          ? tr(`Đã bật ${acc.email}`, `Enabled ${acc.email}`, `已启用 ${acc.email}`)
          : tr(`Đã tắt ${acc.email}`, `Disabled ${acc.email}`, `已禁用 ${acc.email}`),
      );
    } catch (e: any) {
      onToast(`${tr('Lỗi', 'Error', '错误')}: ${e?.message || e}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleDelete = (acc: CodexAccountDTO) => {
    setConfirmState({
      title: tr('Xóa tài khoản Codex', 'Delete Codex Account', '删除 Codex 账号'),
      message: tr(
        `Bạn có chắc muốn xóa tài khoản Codex ${acc.email}?\nTài khoản sẽ được chuyển vào Thùng rác để có thể khôi phục sau.`,
        `Are you sure you want to delete Codex account ${acc.email}?\nThe account will be moved to Trash and can be restored later.`,
        `确定要删除 Codex 账号 ${acc.email} 吗？\n该账号将被移至回收站，之后可随时恢复。`,
      ),
      confirmLabel: tr('Xóa tài khoản', 'Delete Account', '删除账号'),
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
          onToast(tr(`Đã xóa ${acc.email}`, `Deleted ${acc.email}`, `已删除 ${acc.email}`));
        } catch (e: any) {
          onToast(`${tr('Xóa thất bại', 'Delete failed', '删除失败')}: ${e?.message || e}`);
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
        title: tr(
          `Xuất JSON Codex (${res.count} tài khoản)`,
          `Export Codex JSON (${res.count} accounts)`,
          `导出 Codex JSON（${res.count} 个账号）`,
        ),
        json: res.json,
        filename: `codex_${label}.json`,
      });
    } catch (e: any) {
      onToast(`${tr('Xuất JSON lỗi', 'JSON export error', '导出 JSON 失败')}: ${e?.message || e}`);
    }
  };

  const handleOpenHistory = async () => {
    try {
      const res = await api.getHistory('codex');
      setHistoryItems(res.items || []);
      setHistoryOpen(true);
    } catch (e: any) {
      onToast(`${tr('Lỗi đọc lịch sử', 'Failed to load history', '读取历史记录失败')}: ${e?.message || e}`);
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
      onToast(
        tr(
          `Đã làm mới ${ids.length} tài khoản Codex đã chọn`,
          `Refreshed ${ids.length} selected Codex accounts`,
          `已刷新所选的 ${ids.length} 个 Codex 账号`,
        ),
      );
    } catch (e: any) {
      onToast(`${tr('Lỗi làm mới hàng loạt', 'Batch refresh error', '批量刷新失败')}: ${e?.message || e}`);
    } finally {
      setRefreshingAll(false);
    }
  };

  const handleBatchDelete = () => {
    const ids = Array.from(selected);
    if (ids.length === 0) return;
    setConfirmState({
      title: tr('Xóa nhiều tài khoản Codex', 'Delete Multiple Codex Accounts', '批量删除 Codex 账号'),
      message: tr(
        `Bạn có chắc muốn xóa ${ids.length} tài khoản Codex đã chọn?\nCác tài khoản sẽ được chuyển vào Thùng rác.`,
        `Are you sure you want to delete ${ids.length} selected Codex accounts?\nThey will be moved to Trash.`,
        `确定要删除所选的 ${ids.length} 个 Codex 账号吗？\n这些账号将被移至回收站。`,
      ),
      confirmLabel: tr(`Xóa ${ids.length} tài khoản`, `Delete ${ids.length} Accounts`, `删除 ${ids.length} 个账号`),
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
        onToast(tr(`Đã xóa ${ids.length} tài khoản Codex`, `Deleted ${ids.length} Codex accounts`, `已删除 ${ids.length} 个 Codex 账号`));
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
          onToast(st.message || tr(`Đã thêm tài khoản Codex ${st.email || ''}`, `Added Codex account ${st.email || ''}`, `已添加 Codex 账号 ${st.email || ''}`));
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
    setOauthState({
      status: 'pending',
      message: tr(
        'Đang chờ xác thực tài khoản Codex trên trình duyệt...',
        'Waiting for Codex account authentication in browser...',
        '正在等待浏览器中的 Codex 账号授权...',
      ),
    });
    try {
      const res = await api.codexStartOAuth();
      onToast(res.message || tr('Đã mở luồng đăng nhập OAuth Codex', 'Opened Codex OAuth sign-in flow', '已打开 Codex OAuth 登录流程'));
    } catch (e: any) {
      const errMsg = `${tr('OAuth lỗi', 'OAuth error', 'OAuth 错误')}: ${e?.message || e}`;
      setOauthState({ status: 'error', message: errMsg });
      onToast(errMsg);
    } finally {
      setSubmitting(false);
    }
  };

  const handleImportJson = async () => {
    if (!rawJson.trim()) {
      onToast(tr('Vui lòng dán nội dung auth.json hoặc mảng JSON', 'Please paste auth.json content or a JSON array', '请粘贴 auth.json 内容或 JSON 数组'));
      return;
    }
    setSubmitting(true);
    try {
      const res = await api.codexImportAuth(rawJson.trim());
      await onReload();
      setRawJson('');
      setAddOpen(false);
      onToast(res.message || tr('Đã nhập tài khoản Codex', 'Imported Codex account', '已导入 Codex 账号'));
    } catch (e: any) {
      onToast(`${tr('Lỗi nhập JSON', 'JSON import error', '导入 JSON 失败')}: ${e?.message || e}`);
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
      onToast(res.message || tr('Đã nhập từ phiên Codex cục bộ', 'Imported from local Codex session', '已从本地 Codex 会话导入'));
    } catch (e: any) {
      onToast(`${tr('Lỗi nhập cục bộ', 'Local import error', '本地导入失败')}: ${e?.message || e}`);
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
      onToast(res.message || tr('Đã nhập tài khoản Codex từ file', 'Imported Codex account from file', '已从文件导入 Codex 账号'));
    } catch (e: any) {
      onToast(`${tr('Lỗi file JSON', 'JSON file error', 'JSON 文件错误')}: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="main-content accounts-page codex-accounts-page">
      <header className="account-page-header">
        <div className="page-top-strip">
          <div className="page-top-strip-left">
            <span className="page-top-strip-label">{tr('Quản lý tài khoản', 'Account Manager', '账号管理')}</span>
          </div>
          <div className="page-top-strip-right">
            <div className="ag-installed-version-badge">
              <span className={`switchacc-dot ${desktopOnline ? 'green' : 'amber'}`} />
              <span>Desktop: {desktopOnline ? tr('Running', 'Running', '运行中') : tr('Offline', 'Offline', '离线')}</span>
              <span style={{ opacity: 0.45 }}>|</span>
              <span className={`switchacc-dot ${cliOnline ? 'green' : 'amber'}`} />
              <span>CLI: {cliOnline ? tr('Running', 'Running', '运行中') : tr('Offline', 'Offline', '离线')}</span>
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
              <span>{tr('Tổng quan tài khoản', 'Account Overview', '账号概览')}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'providers' ? ' active' : ''}`}
              onClick={() => setSubTab('providers')}
            >
              <Server className="tab-icon" size={14} />
              <span>{tr('Nhà cung cấp mô hình', 'Model Providers', '模型提供商')}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'wakeup' ? ' active' : ''}`}
              onClick={() => setSubTab('wakeup')}
            >
              <AlarmClock className="tab-icon" size={14} />
              <span>{tr('Nhiệm vụ đánh thức', 'Wakeup Tasks', '唤醒任务')}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'instances' ? ' active' : ''}`}
              onClick={() => setSubTab('instances')}
            >
              <Layers className="tab-icon" size={14} />
              <span>{tr('Nhiều phiên bản', 'Instances', '多实例')}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'sessions' || subTab === 'usage' ? ' active' : ''}`}
              onClick={() => setSubTab('sessions')}
            >
              <FolderOpen className="tab-icon" size={14} />
              <span>{tr('Quản lý phiên', 'Sessions', '会话管理')}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'quota-history' ? ' active' : ''}`}
              onClick={() => setSubTab('quota-history')}
            >
              <BarChart3 className="tab-icon" size={14} />
              <span>{tr('Lịch sử hạn mức', 'Quota History', '配额历史')}</span>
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
              placeholder={tr('Tìm kiếm tài khoản Codex...', 'Search Codex accounts...', '搜索 Codex 账号...')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>

          <div className="view-switcher">
            <button
              type="button"
              className={`view-btn${viewMode === 'compact' ? ' active' : ''}`}
              onClick={() => setViewMode('compact')}
              title={tr('Chế độ thu gọn', 'Compact view', '紧凑视图')}
            >
              <Rows3 size={15} />
            </button>
            <button
              type="button"
              className={`view-btn${viewMode === 'list' ? ' active' : ''}`}
              onClick={() => setViewMode('list')}
              title={tr('Chế độ danh sách', 'List view', '列表视图')}
            >
              <List size={15} />
            </button>
            <button
              type="button"
              className={`view-btn${viewMode === 'grid' ? ' active' : ''}`}
              onClick={() => setViewMode('grid')}
              title={tr('Chế độ lưới', 'Grid view', '网格视图')}
            >
              <LayoutGrid size={15} />
            </button>
          </div>

          <MultiSelectFilterDropdown
            options={planOptions}
            selectedValues={filterPlans}
            allLabel={tr(`Tất cả (${accounts.length})`, `All (${accounts.length})`, `全部 (${accounts.length})`)}
            filterLabel={tr('Lọc', 'Filter', '筛选')}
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
            title={tr('Sắp xếp tài khoản', 'Sort accounts', '排序账号')}
          >
            <option value="overall">{tr('Theo tổng hạn mức', 'By Total Quota', '按总配额')}</option>
            <option value="5h">{tr('Theo hạn mức 5h', 'By 5h Quota', '按 5h 配额')}</option>
            <option value="weekly">{tr('Theo hạn mức Tuần', 'By Weekly Quota', '按每周配额')}</option>
            <option value="5h_reset">{tr('Theo thời gian đặt lại 5h', 'By 5h Reset', '按 5h 重置时间')}</option>
            <option value="weekly_reset">{tr('Theo thời gian đặt lại Tuần', 'By Weekly Reset', '按每周重置时间')}</option>
            <option value="switched">{tr('Theo lần chuyển gần nhất', 'By Last Switched', '按最近切换时间')}</option>
            <option value="email">{tr('Theo Email', 'By Email', '按邮箱')}</option>
          </select>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => setSortDir((d) => (d === 'desc' ? 'asc' : 'desc'))}
            title={
              sortDir === 'desc'
                ? tr('Đang giảm dần - bấm để tăng dần', 'Descending - click for ascending', '当前降序 - 点击切换升序')
                : tr('Đang tăng dần - bấm để giảm dần', 'Ascending - click for descending', '当前升序 - 点击切换降序')
            }
          >
            {sortDir === 'desc' ? <ArrowDown size={15} /> : <ArrowUp size={15} />}
          </button>
        </div>

        <div className="toolbar-right">
          <button
            type="button"
            className={`switchacc-auto-pill${autoSwitch ? ' active' : ''}`}
            onClick={onToggleAutoSwitch}
            title={tr('Tự động chuyển tài khoản Codex khi cạn hạn mức', 'Auto-switch Codex account when quota runs out', '配额耗尽时自动切换 Codex 账号')}
          >
            <span className={`switchacc-dot${autoSwitch ? ' green' : ''}`} />
            <span>Auto-Switch: {autoSwitch ? tr('Bật', 'On', '开启') : tr('Tắt', 'Off', '关闭')}</span>
          </button>

          <button
            type="button"
            className="btn btn-primary icon-only"
            onClick={() => setAddOpen(true)}
            title={tr('Thêm tài khoản Codex', 'Add Codex account', '添加 Codex 账号')}
          >
            <Plus size={16} />
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={handleRefreshAll}
            disabled={refreshingAll}
            title={tr('Làm mới tất cả hạn mức', 'Refresh all quotas', '刷新所有配额')}
          >
            <RefreshCw size={15} className={refreshingAll ? 'loading-spinner' : ''} />
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={onToggleMask}
            title={maskEmails ? tr('Hiện đầy đủ email', 'Show full emails', '显示完整邮箱') : tr('Ẩn email', 'Mask emails', '隐藏邮箱')}
          >
            {maskEmails ? <EyeOff size={15} /> : <Eye size={15} />}
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void handleExport(Array.from(selected), selected.size > 0 ? 'selected' : 'all')}
            title={
              selected.size > 0
                ? tr(`Xuất ${selected.size} tài khoản đã chọn`, `Export ${selected.size} selected accounts`, `导出所选的 ${selected.size} 个账号`)
                : tr('Xuất toàn bộ JSON', 'Export all as JSON', '导出全部 JSON')
            }
          >
            <Upload size={15} />
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void api.openFolder('codex')}
            title={tr('Mở thư mục kho Codex', 'Open Codex store folder', '打开 Codex 存储文件夹')}
          >
            <FolderOpen size={15} />
          </button>

          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void handleOpenHistory()}
            title={tr('Lịch sử chuyển tài khoản', 'Account switch history', '账号切换历史')}
          >
            <History size={15} />
          </button>
        </div>
      </div>

      {/* Cockpit Selection Bar */}
      <div className="switchacc-select-bar">
        <label className="switchacc-select-all">
          <input type="checkbox" checked={allSelected} onChange={toggleSelectAll} />
          <span>{tr('Chọn tất cả', 'Select All', '全选')}</span>
        </label>

        <span className="switchacc-count-pill">{tr(`Tất cả ${filtered.length}`, `All ${filtered.length}`, `全部 ${filtered.length}`)}</span>

        <div className="switchacc-batch-actions">
          {selected.size > 0 && (
            <>
              <span style={{ fontSize: 12, color: 'var(--text-info)', fontWeight: 600 }}>
                {tr(`Đã chọn ${selected.size}`, `${selected.size} selected`, `已选 ${selected.size}`)}
              </span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => void handleBatchRefresh()}>
                <RefreshCw size={13} />
                <span>{tr('Làm mới', 'Refresh', '刷新')}</span>
              </button>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => void handleExport(Array.from(selected), 'selected')}
              >
                <Upload size={13} />
                <span>{tr('Xuất JSON', 'Export JSON', '导出 JSON')}</span>
              </button>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => void handleBatchDelete()}>
                <Trash2 size={13} />
                <span>{tr('Xóa', 'Delete', '删除')}</span>
              </button>
            </>
          )}
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={() => setRecycleOpen(true)}
            title={tr('Mở thùng rác tài khoản Codex đã xóa', 'Open deleted Codex accounts trash', '打开已删除 Codex 账号回收站')}
          >
            <Trash2 size={13} />
            <span>{tr('Thùng rác', 'Trash', '回收站')}{recycleCount > 0 ? ` (${recycleCount})` : ''}</span>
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
            title={tr('Dịch vụ API', 'API Service', 'API 服务')}
            badgeText={tr('Cổng chung', 'Gateway', '公共网关')}
            running={desktopOnline || cliOnline}
            runningLabel={desktopOnline || cliOnline ? tr('Đang chạy', 'Running', '运行中') : tr('Chờ phiên', 'Waiting', '等待会话')}
            endpoint={localEndpoint}
            endpointScope={tr('Cục bộ', 'Local', '本地')}
            keyLabel={tr('Phiên đang dùng', 'Active Session', '当前会话')}
            keyValue={gwStats.activeEmail}
            subLabel={tr('Đồng bộ Auth', 'Auth Sync', '认证同步')}
            subValue="~/.codex/auth.json"
            poolSummaryLeft={gwStats.left}
            poolSummaryRight={gwStats.right}
            okCount={gwStats.okCount}
            errCount={gwStats.errCount}
            scopeNote={tr('Phạm vi truy cập: Chỉ cục bộ', 'Access Scope: Local Only', '访问范围：仅限本地')}
            autoSwitch={autoSwitch}
            language={language}
            onAddAccount={() => setCollectionOpen(true)}
            onOpenFolder={async () => {
              try {
                const res = await api.openTerminal('codex');
                onToast(res.message || tr('Đã mở Codex CLI', 'Opened Codex CLI', '已打开 Codex CLI'));
              } catch (e: any) {
                onToast(e?.message || tr('Không thể mở terminal', 'Could not open terminal', '无法打开终端'));
              }
            }}
            onOpenPoolPanel={() => setPoolHealthOpen(true)}
            onOpenDetails={() => setSubTab('usage')}
            onSyncLocal={() => void handleImportLocal()}
            onLaunchApp={async () => {
              try {
                const res = await api.launchApp('codex');
                onToast(res.message || tr('Đã khởi chạy Codex', 'Launched Codex', '已启动 Codex'));
              } catch (e: any) {
                onToast(e?.message || tr('Không thể khởi chạy Codex', 'Could not launch Codex', '无法启动 Codex'));
              }
            }}
            onRefreshAll={() => void handleRefreshAll()}
            refreshing={refreshingAll}
            onToggleAutoSwitch={onToggleAutoSwitch}
            onToast={onToast}
          />

          {filtered.slice((visiblePage - 1) * pageSize, visiblePage * pageSize).map((acc) => {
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
                  {acc.isCurrent && <span className="current-tag">{tr('Hiện tại', 'Active', '当前')}</span>}
                  {acc.disabled && <span className="status-pill disabled">{tr('Đã tắt', 'Disabled', '已禁用')}</span>}
                  <span className={`tier-badge ${planBadgeClass(acc.plan)}`}>
                    {(acc.plan || 'FREE').toUpperCase()}
                  </span>
                </div>

                <div className="account-sub-line antigravity-account-meta-inline" style={{ justifyContent: 'space-between', flexWrap: 'wrap', gap: 6 }}>
                  <span style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                    {tr('Team Name: Tài khoản cá nhân', 'Team Name: Personal Account', '团队名称：个人账号')}
                  </span>
                  <div style={{ display: 'inline-flex', gap: 5, alignItems: 'center' }}>
                    <button
                      type="button"
                      className="switchacc-meta-chip"
                      onClick={() => setNoteModalAcc(acc)}
                      title={tr('Ghi chú tài khoản', 'Account note', '账号备注')}
                    >
                      <FileText size={11} />
                      <span>{acc.note ? tr('Ghi chú', 'Note', '备注') : tr('Thêm', 'Add', '添加')}</span>
                    </button>
                    <button
                      type="button"
                      className="switchacc-meta-chip"
                      onClick={() => setAddOpen(true)}
                      title={tr('Ủy nhiệm / Xác thực OAuth', 'OAuth Authorization', 'OAuth 授权')}
                    >
                      <ShieldCheck size={11} />
                      <span>{tr('Ủy nhiệm', 'Auth', '授权')}</span>
                    </button>
                  </div>
                </div>

                <div className="account-sub-line antigravity-account-meta-inline">
                  <span className="account-last-used">
                    <Clock size={12} />
                    <span>{tr('Lần làm mới:', 'Updated:', '刷新时间：')} {acc.lastUpdated || tr('Chưa đồng bộ', 'Not synced', '未同步')}</span>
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
                      <CodexQuotaCell label={tr('Tuần', 'Weekly', '每周')} bucket={acc.quotaWeekly} />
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
                      title={tr('Xem chi tiết hạn mức & thông tin', 'View quota & account details', '查看配额与账号详情')}
                    >
                      <Info size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${acc.tags?.length ? ' active' : ''}`}
                      onClick={() => setTagModalAcc(acc)}
                      title={tr('Chỉnh sửa thẻ (Tags)', 'Edit tags', '编辑标签')}
                    >
                      <Tag size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${acc.note ? ' active' : ''}`}
                      onClick={() => setNoteModalAcc(acc)}
                      title={tr('Ghi chú tài khoản', 'Account note', '账号备注')}
                    >
                      <FileText size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${!acc.isCurrent ? ' success' : ''}`}
                      onClick={() => {
                        if (acc.isCurrent) {
                          void api.launchApp('codex').then((res) =>
                            onToast(res.message || tr('Đã khởi chạy Codex', 'Launched Codex', '已启动 Codex')),
                          );
                        } else {
                          void handleSwitch(acc);
                        }
                      }}
                      disabled={isBusy}
                      title={
                        acc.isCurrent
                          ? tr('Khởi chạy Desktop App / CLI', 'Launch Desktop App / CLI', '启动桌面应用 / CLI')
                          : tr('Chuyển sang & chạy tài khoản này', 'Switch to & launch this account', '切换并启动此账号')
                      }
                    >
                      <Play size={14} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn"
                      onClick={() => void handleQuickLaunchCLI(acc)}
                      disabled={isBusy}
                      title={
                        acc.isCurrent
                          ? tr('Khởi chạy CLI nhanh', 'Quick launch CLI', '快速启动 CLI')
                          : tr('Chuyển sang & mở CLI nhanh', 'Switch to & quick launch CLI', '切换并快速启动 CLI')
                      }
                    >
                      <Terminal size={14} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn"
                      onClick={() => handleRefreshOne(acc)}
                      disabled={isBusy}
                      title={tr('Làm mới hạn mức', 'Refresh quota', '刷新配额')}
                    >
                      <RefreshCw size={14} className={isBusy ? 'loading-spinner' : ''} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn"
                      onClick={() => void handleExport([acc.id], acc.email.split('@')[0] || 'codex')}
                      title={tr('Xuất JSON tài khoản này', 'Export this account as JSON', '导出此账号 JSON')}
                    >
                      <Upload size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${acc.disabled ? '' : ' active'}`}
                      onClick={() => handleToggle(acc)}
                      disabled={isBusy}
                      title={acc.disabled ? tr('Bật tài khoản', 'Enable account', '启用账号') : tr('Tắt tài khoản', 'Disable account', '禁用账号')}
                    >
                      <Power size={14} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn danger"
                      onClick={() => handleDelete(acc)}
                      disabled={isBusy}
                      title={tr('Xóa tài khoản', 'Delete account', '删除账号')}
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
        currentPage={visiblePage}
        totalPages={totalPages}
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
          title={tr('Trạng thái pool Codex', 'Codex Pool Status', 'Codex 账号池状态')}
          onClose={() => setPoolHealthOpen(false)}
          accounts={poolAccounts.map((a) => ({
            email: maskEmail(a.email, maskEmails),
            tier: (a.plan || 'FREE').toUpperCase(),
            id: a.id,
            disabled: a.disabled,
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
              <h3>{tr('Thêm tài khoản Codex', 'Add Codex Account', '添加 Codex 账号')}</h3>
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
                  <span>{tr('OAuth trình duyệt', 'Browser OAuth', '浏览器 OAuth')}</span>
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
                  <span>{tr('Nhập từ máy / File', 'Import Local / File', '从本地 / 文件导入')}</span>
                </button>
              </div>

              {addTab === 'oauth' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                    {tr(
                      'Mở trình duyệt để đăng nhập trực tiếp tài khoản OpenAI / Codex và tự động lưu vào kho',
                      'Open your browser to sign in directly to your OpenAI / Codex account and automatically save it to',
                      '打开浏览器直接登录您的 OpenAI / Codex 账号，并自动保存到',
                    )}{' '}
                    <code>codex_accounts_store</code>
                    {tr('.', '.', '。')}
                  </div>
                  <button type="button" className="btn btn-primary" onClick={handleStartOAuth} disabled={submitting || oauthState.status === 'pending'}>
                    {oauthState.status === 'pending' ? <RefreshCw size={15} className="loading-spinner" /> : <Globe size={15} />}
                    <span>
                      {oauthState.status === 'pending'
                        ? tr('Đang chờ xác thực trên trình duyệt...', 'Waiting for browser authentication...', '正在等待浏览器授权...')
                        : tr('Đăng nhập OAuth qua trình duyệt', 'Sign In via Browser OAuth', '通过浏览器 OAuth 登录')}
                    </span>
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
                          {tr('Hoàn tất', 'Done', '完成')}
                        </button>
                      )}
                    </div>
                  )}
                </div>
              )}

              {addTab === 'token' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                  <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                    {tr('Dán 1 object', 'Paste a single', '粘贴单个')} <code>auth.json</code>{' '}
                    {tr('hoặc mảng JSON nhiều tài khoản Codex:', 'object or a JSON array of multiple Codex accounts:', '对象或包含多个 Codex 账号的 JSON 数组：')}
                  </div>
                  <textarea
                    className="switchacc-input switchacc-textarea"
                    placeholder={tr(
                      '{"email": "user@example.com", "tokens": {"access_token": "...", "refresh_token": "..."}}\nhoặc mảng [{"email": ...}, ...]',
                      '{"email": "user@example.com", "tokens": {"access_token": "...", "refresh_token": "..."}}\nor array [{"email": ...}, ...]',
                      '{"email": "user@example.com", "tokens": {"access_token": "...", "refresh_token": "..."}}\n或数组 [{"email": ...}, ...]',
                    )}
                    value={rawJson}
                    onChange={(e) => setRawJson(e.target.value)}
                  />
                </div>
              )}

              {addTab === 'import' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <button type="button" className="btn btn-primary" onClick={handleImportLocal} disabled={submitting}>
                    <Download size={15} />
                    <span>{tr('Nhập từ phiên Codex cục bộ (~/.codex/auth.json)', 'Import from local Codex session (~/.codex/auth.json)', '从本地 Codex 会话导入 (~/.codex/auth.json)')}</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => fileInputRef.current?.click()}
                    disabled={submitting}
                  >
                    <FileUp size={15} />
                    <span>{tr('Chọn file auth.json / danh sách JSON từ máy', 'Select auth.json / JSON list file from disk', '从本地选择 auth.json / JSON 列表文件')}</span>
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
                {tr('Đóng', 'Close', '关闭')}
              </button>
              {addTab === 'token' && (
                <button type="button" className="btn btn-primary" onClick={handleImportJson} disabled={submitting}>
                  <FileJson size={15} />
                  <span>{tr('Nhập JSON', 'Import JSON', '导入 JSON')}</span>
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
            onToast(tr('Đã lưu thẻ tài khoản Codex', 'Saved Codex account tags', '已保存 Codex 账号标签'));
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
            onToast(tr('Đã lưu ghi chú tài khoản Codex', 'Saved Codex account note', '已保存 Codex 账号备注'));
          }}
        />
      )}

      {detailModalAcc && (
        <DetailsModal
          title={tr(
            `Chi tiết Codex - ${maskEmail(detailModalAcc.email, maskEmails)}`,
            `Codex Details - ${maskEmail(detailModalAcc.email, maskEmails)}`,
            `Codex 详情 - ${maskEmail(detailModalAcc.email, maskEmails)}`,
          )}
          onClose={() => setDetailModalAcc(null)}
          errorText={detailModalAcc.error}
          rows={[
            { label: tr('Email', 'Email', '邮箱'), value: maskEmail(detailModalAcc.email, maskEmails) },
            { label: tr('Gói (Plan)', 'Plan', '套餐'), value: (detailModalAcc.plan || 'FREE').toUpperCase() },
            {
              label: tr('Trạng thái', 'Status', '状态'),
              value: detailModalAcc.isCurrent
                ? tr('Đang hoạt động', 'Active', '当前使用')
                : detailModalAcc.disabled
                  ? tr('Đã tắt', 'Disabled', '已禁用')
                  : tr('Sẵn sàng', 'Ready', '就绪'),
            },
            { label: tr('Hạn mức 5h', '5h Quota', '5h 配额'), value: `${detailModalAcc.quota5h.percentage ?? '-'}% ${detailModalAcc.quota5h.resetText ? `(${detailModalAcc.quota5h.resetText})` : ''}` },
            { label: tr('Hạn mức Tuần', 'Weekly Quota', '每周配额'), value: `${detailModalAcc.quotaWeekly.percentage ?? '-'}% ${detailModalAcc.quotaWeekly.resetText ? `(${detailModalAcc.quotaWeekly.resetText})` : ''}` },
            { label: tr('Lần làm mới cuối', 'Last Refreshed', '上次刷新'), value: detailModalAcc.lastUpdated || '-' },
            { label: tr('Lần chuyển cuối', 'Last Switched', '上次切换'), value: detailModalAcc.lastSwitchedAt || '-' },
            { label: tr('Thẻ (Tags)', 'Tags', '标签'), value: (detailModalAcc.tags || []).join(', ') || '-' },
            { label: tr('Ghi chú', 'Note', '备注'), value: detailModalAcc.note || '-' },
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
          accountPool={accountPool}
          onReload={onReload}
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
          onSaved={(count) =>
            onToast(
              tr(
                `Đã lưu bộ sưu tập API Codex (${count} tài khoản)`,
                `Saved Codex API collection (${count} accounts)`,
                `已保存 Codex API 集合（${count} 个账号）`,
              ),
            )
          }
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
          title={tr('Lịch sử chuyển tài khoản Codex', 'Codex Account Switch History', 'Codex 账号切换历史')}
          items={historyItems}
          onClose={() => setHistoryOpen(false)}
          onClear={async () => {
            await api.clearHistory('codex');
            setHistoryItems([]);
            onToast(tr('Đã xóa lịch sử chuyển Codex', 'Cleared Codex switch history', '已清空 Codex 切换历史'));
          }}
        />
      )}
    </main>
  );
}
