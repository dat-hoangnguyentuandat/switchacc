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
  Terminal,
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
  type AccountPool,
  type AntigravityAccountDTO,
  type QuotaBucket,
  type SwitchHistoryEntryDTO,
} from '../api';
import { usePersistentState } from '../utils/usePersistentState';
import { useI18n } from '../utils/i18n';

interface AntigravityPageProps {
  accounts: AntigravityAccountDTO[];
  maskEmails: boolean;
  autoSwitch: boolean;
  accountPool?: AccountPool | null;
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
  accountPool,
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
  const { tr } = useI18n();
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
      { value: 'VERIFICATION_REQUIRED', label: `${tr('Yêu cầu xác minh', 'Verification required', '需要验证')} (${c.VERIFICATION_REQUIRED})` },
      { value: 'TOS_VIOLATION', label: `${tr('Vi phạm TOS', 'TOS violation', '违反 TOS')} (${c.TOS_VIOLATION})` },
      { value: 'UNKNOWN', label: `${tr('Không rõ', 'Unknown', '未知')} (${c.UNKNOWN})` },
    ];
  }, [accounts, tr]);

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

  const poolAccounts = useMemo(() => accountPool == null ? accounts :
    accounts.filter((a) => Object.hasOwn(accountPool, a.email.trim().toLowerCase())), [accounts, accountPool]);

  const gwStats = useMemo(() => {
    const active = accounts.find((a) => a.isCurrent);
    let okCount = 0;
    let errCount = 0;
    let proCount = 0;
    let freeCount = 0;
    let totalGemWeek = 0;
    for (const a of poolAccounts) {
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
      activeEmail: active ? maskEmail(active.email, maskEmails) : tr('Chưa kích hoạt', 'Not active', '未激活'),
      okCount,
      errCount,
      left,
      right: `${poolAccounts.length} ${tr('Acc', 'Acc', '个账号')} · ${totalGemWeek}%`,
    };
  }, [accounts, poolAccounts, maskEmails, tr]);

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const visiblePage = Math.min(currentPage, totalPages);
  useEffect(() => setCurrentPage(1), [search, filterTypes, selectedTags]);
  useEffect(() => setCurrentPage((page) => Math.min(page, totalPages)), [totalPages]);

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
      onToast(res.message || tr('Đã làm mới toàn bộ tài khoản Antigravity', 'Refreshed all Antigravity accounts', '已刷新所有 Antigravity 账号'));
    } catch (e: any) {
      onToast(`${tr('Lỗi làm mới', 'Refresh error', '刷新失败')}: ${e?.message || e}`);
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
      onToast(res.message || tr(`Đã chuyển sang ${email}`, `Switched to ${email}`, `已切换到 ${email}`));
    } catch (e: any) {
      onToast(`${tr('Chuyển thất bại', 'Switch failed', '切换失败')}: ${e?.message || e}`);
    } finally {
      setBusyEmail(null);
    }
  };

  const handleQuickLaunchCLI = async (acc: AntigravityAccountDTO) => {
    setBusyEmail(acc.email);
    try {
      const res = await api.openTerminal('ag', undefined, acc.email);
      onToast(res.message || tr('Đã mở Antigravity CLI', 'Opened Antigravity CLI', '已打开 Antigravity CLI'));
    } catch (e: any) {
      onToast(tr('Không thể mở CLI', 'Could not launch CLI', '无法启动 CLI') + ': ' + (e?.message || e));
    } finally {
      try { await onReload(); } catch { /* The next refresh can update the account list. */ }
      setBusyEmail(null);
    }
  };

  const handleLaunchDesktop = async (acc: AntigravityAccountDTO) => {
    setBusyEmail(acc.email);
    try {
      const res = await api.launchApp('ag', acc.email);
      onToast(res.message || tr('Đã mở Antigravity', 'Opened Antigravity', '已打开 Antigravity'));
    } catch (e: any) {
      onToast(tr('Không thể mở ứng dụng', 'Could not launch app', '无法启动应用') + ': ' + (e?.message || e));
    } finally {
      try { await onReload(); } catch { /* The next refresh can update the account list. */ }
      setBusyEmail(null);
    }
  };

  const handleRefreshOne = async (email: string) => {
    setBusyEmail(email);
    try {
      const res = await api.agRefreshOne(email);
      await onReload();
      onToast(res.message || tr(`Đã cập nhật hạn mức ${email}`, `Updated quota for ${email}`, `已更新 ${email} 的配额`));
    } catch (e: any) {
      onToast(`${tr('Lỗi cập nhật', 'Update error', '更新失败')}: ${e?.message || e}`);
    } finally {
      setBusyEmail(null);
    }
  };

  const handleToggle = async (acc: AntigravityAccountDTO) => {
    setBusyEmail(acc.email);
    try {
      await api.agToggleDisabled(acc.email, !acc.disabled);
      await onReload();
      onToast(
        acc.disabled
          ? tr(`Đã bật ${acc.email}`, `Enabled ${acc.email}`, `已启用 ${acc.email}`)
          : tr(`Đã tắt ${acc.email}`, `Disabled ${acc.email}`, `已禁用 ${acc.email}`),
      );
    } catch (e: any) {
      onToast(`${tr('Lỗi', 'Error', '错误')}: ${e?.message || e}`);
    } finally {
      setBusyEmail(null);
    }
  };

  const handleDelete = (email: string) => {
    setConfirmState({
      title: tr('Xóa tài khoản Antigravity', 'Delete Antigravity Account', '删除 Antigravity 账号'),
      message: tr(
        `Bạn có chắc muốn xóa tài khoản ${email} khỏi switchacc?\nTài khoản sẽ được chuyển vào Thùng rác để có thể khôi phục sau.`,
        `Are you sure you want to delete ${email} from switchacc?\nThe account will be moved to Trash and can be restored later.`,
        `确定要从 switchacc 中删除账号 ${email} 吗？\n该账号将被移至回收站，之后可随时恢复。`,
      ),
      confirmLabel: tr('Xóa tài khoản', 'Delete Account', '删除账号'),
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
          onToast(tr(`Đã xóa ${email}`, `Deleted ${email}`, `已删除 ${email}`));
        } catch (e: any) {
          onToast(`${tr('Xóa thất bại', 'Delete failed', '删除失败')}: ${e?.message || e}`);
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
        title: tr(
          `Xuất JSON Antigravity (${res.count} tài khoản)`,
          `Export Antigravity JSON (${res.count} accounts)`,
          `导出 Antigravity JSON（${res.count} 个账号）`,
        ),
        json: res.json,
        filename: `antigravity_${label}.json`,
      });
    } catch (e: any) {
      onToast(`${tr('Xuất JSON lỗi', 'JSON export error', '导出 JSON 失败')}: ${e?.message || e}`);
    }
  };

  const handleOpenHistory = async () => {
    try {
      const res = await api.getHistory('antigravity');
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
      for (const email of ids) {
        await api.agRefreshOne(email);
      }
      await onReload();
      onToast(
        tr(
          `Đã làm mới ${ids.length} tài khoản đã chọn`,
          `Refreshed ${ids.length} selected accounts`,
          `已刷新所选的 ${ids.length} 个账号`,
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
      title: tr('Xóa nhiều tài khoản Antigravity', 'Delete Multiple Antigravity Accounts', '批量删除 Antigravity 账号'),
      message: tr(
        `Bạn có chắc muốn xóa ${ids.length} tài khoản Antigravity đã chọn?\nCác tài khoản sẽ được chuyển vào Thùng rác.`,
        `Are you sure you want to delete ${ids.length} selected Antigravity accounts?\nThey will be moved to Trash.`,
        `确定要删除所选的 ${ids.length} 个 Antigravity 账号吗？\n这些账号将被移至回收站。`,
      ),
      confirmLabel: tr(`Xóa ${ids.length} tài khoản`, `Delete ${ids.length} Accounts`, `删除 ${ids.length} 个账号`),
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
        onToast(tr(`Đã xóa ${ids.length} tài khoản`, `Deleted ${ids.length} accounts`, `已删除 ${ids.length} 个账号`));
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
          onToast(st.message || tr(`Đã thêm tài khoản ${st.email || ''}`, `Added account ${st.email || ''}`, `已添加账号 ${st.email || ''}`));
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
        'Đang chờ xác thực tài khoản Google trên trình duyệt...',
        'Waiting for Google account authentication in browser...',
        '正在等待浏览器中的 Google 账号授权...',
      ),
    });
    try {
      const res = await api.agStartOAuth(oauthEmail.trim());
      if (res.authUrl) setOauthUrl(res.authUrl);
      onToast(res.message || tr('Đã mở trình duyệt đăng nhập OAuth Google', 'Opened browser for Google OAuth sign-in', '已打开浏览器进行 Google OAuth 登录'));
    } catch (e: any) {
      const errMsg = `${tr('Lỗi OAuth', 'OAuth error', 'OAuth 错误')}: ${e?.message || e}`;
      setOauthState({ status: 'error', message: errMsg });
      onToast(errMsg);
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
      onToast(res.message || tr('Đã thu thập phiên Antigravity hiện tại', 'Captured current Antigravity session', '已捕获当前 Antigravity 会话'));
    } catch (e: any) {
      onToast(`${tr('Lỗi', 'Error', '错误')}: ${e?.message || e}`);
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
        onToast(res.message || tr('Đã nhập danh sách tài khoản', 'Imported account list', '已导入账号列表'));
      } else if (importEmail.trim() && importToken.trim()) {
        const res = await api.agImportToken(importEmail.trim(), importToken.trim());
        await onReload();
        setImportEmail('');
        setImportToken('');
        setAddOpen(false);
        onToast(res.message || tr('Đã lưu tài khoản thành công', 'Saved account successfully', '已成功保存账号'));
      } else {
        onToast(
          tr(
            'Nhập Email + Refresh Token hoặc dán JSON / danh sách email|token',
            'Enter Email + Refresh Token or paste JSON / email|token list',
            '请输入邮箱 + Refresh Token，或粘贴 JSON / email|token 列表',
          ),
        );
      }
    } catch (e: any) {
      onToast(`${tr('Lỗi nhập', 'Import error', '导入失败')}: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleScanChrome = async () => {
    setScanningChrome(true);
    try {
      const res = await api.agScanChrome();
      setChromeCands(res.candidates || []);
      const count = (res.candidates || []).length;
      onToast(tr(`Quét thấy ${count} hồ sơ Chrome`, `Found ${count} Chrome profiles`, `扫描到 ${count} 个 Chrome 配置文件`));
    } catch (e: any) {
      onToast(`${tr('Quét Chrome lỗi', 'Chrome scan error', '扫描 Chrome 失败')}: ${e?.message || e}`);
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
      onToast(res.message || tr('Đã nhập từ file JSON', 'Imported from JSON file', '已从 JSON 文件导入'));
    } catch (e: any) {
      onToast(`${tr('Lỗi đọc file', 'File read error', '读取文件失败')}: ${e?.message || e}`);
    } finally {
      setSubmitting(false);
    }
  };

  const gwEndpoint =
    agServerPort > 0
      ? `http://127.0.0.1:${agServerPort}`
      : localEndpoint;

  return (
    <main className="main-content accounts-page antigravity-overview">
      <header className="account-page-header">
        <div className="page-top-strip">
          <div className="page-top-strip-left">
            <span className="page-top-strip-label">{tr('Quản lý tài khoản', 'Account Manager', '账号管理')}</span>
          </div>
          <div className="page-top-strip-right">
            <div className="ag-installed-version-badge">
              <span className={`switchacc-dot ${ideOnline ? 'green' : 'amber'}`} />
              <span>IDE: {ideOnline ? tr('Online', 'Online', '在线') : tr('Offline', 'Offline', '离线')}</span>
              <span style={{ opacity: 0.35 }}>|</span>
              <span className={`switchacc-dot ${cliOnline ? 'green' : 'amber'}`} />
              <span>CLI: {cliOnline ? tr('Running', 'Running', '运行中') : tr('Idle', 'Idle', '空闲')}</span>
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
              <span>{tr('Tổng quan tài khoản', 'Account Overview', '账号概览')}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'usage' ? ' active' : ''}`}
              onClick={() => setSubTab('usage')}
            >
              <BarChart3 className="tab-icon" size={14} />
              <span>{tr('Mức dùng phiên', 'Session Usage', '会话用量')}</span>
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
              className={`filter-tab${subTab === 'wakeup' ? ' active' : ''}`}
              onClick={() => setSubTab('wakeup')}
            >
              <AlarmClock className="tab-icon" size={14} />
              <span>{tr('Nhiệm vụ đánh thức', 'Wakeup Tasks', '唤醒任务')}</span>
            </button>
            <button
              type="button"
              className={`filter-tab${subTab === 'verification' ? ' active' : ''}`}
              onClick={() => setSubTab('verification')}
            >
              <ShieldCheck className="tab-icon" size={14} />
              <span>{tr('Yêu cầu xác minh', 'Verification', '验证要求')}</span>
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
              placeholder={tr('Tìm kiếm tài khoản...', 'Search accounts...', '搜索账号...')}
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
            options={tierOptions}
            selectedValues={filterTypes}
            allLabel={tr(`Tất cả (${accounts.length})`, `All (${accounts.length})`, `全部 (${accounts.length})`)}
            filterLabel={tr('Lọc', 'Filter', '筛选')}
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
            title={tr('Sắp xếp tài khoản', 'Sort accounts', '排序账号')}
          >
            <option value="overall">{tr('Theo tổng hạn mức', 'By Total Quota', '按总配额')}</option>
            <option value="gemini">{tr('Theo hạn mức Gemini', 'By Gemini Quota', '按 Gemini 配额')}</option>
            <option value="claude">{tr('Theo hạn mức Claude', 'By Claude Quota', '按 Claude 配额')}</option>
            <option value="gemini_reset">{tr('Theo thời gian đặt lại Gemini', 'By Gemini Reset Time', '按 Gemini 重置时间')}</option>
            <option value="claude_reset">{tr('Theo thời gian đặt lại Claude', 'By Claude Reset Time', '按 Claude 重置时间')}</option>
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
            title={tr('Tự động chuyển tài khoản khi hết hạn mức', 'Auto-switch account when quota runs out', '配额耗尽时自动切换账号')}
          >
            <span className={`switchacc-dot${autoSwitch ? ' green' : ''}`} />
            <span>Auto-Switch: {autoSwitch ? tr('Bật', 'On', '开启') : tr('Tắt', 'Off', '关闭')}</span>
          </button>

          <button
            type="button"
            className="btn btn-primary icon-only"
            onClick={() => setAddOpen(true)}
            title={tr('Thêm tài khoản Antigravity', 'Add Antigravity account', '添加 Antigravity 账号')}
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
            title={
              maskEmails
                ? tr('Hiện đầy đủ email', 'Show full emails', '显示完整邮箱')
                : tr('Ẩn email (chế độ riêng tư)', 'Mask emails (privacy mode)', '隐藏邮箱（隐私模式）')
            }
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
            onClick={() => void api.openFolder('ag')}
            title={tr('Mở thư mục kho tài khoản', 'Open account store folder', '打开账号存储文件夹')}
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

          <button
            type="button"
            className={`btn btn-secondary icon-only${showQuickSettings ? ' active' : ''}`}
            onClick={() => setShowQuickSettings((v) => !v)}
            title={tr('Bật/Tắt thanh thiết lập Antigravity Desktop', 'Toggle Antigravity Desktop quick settings bar', '显示/隐藏 Antigravity Desktop 快捷设置栏')}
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
            title={tr('Mở thùng rác tài khoản đã xóa', 'Open deleted accounts trash', '打开已删除账号回收站')}
          >
            <Trash2 size={13} />
            <span>{tr('Thùng rác', 'Trash', '回收站')}{recycleCount > 0 ? ` (${recycleCount})` : ''}</span>
          </button>
        </div>
      </div>

      <div className="grid-view-container antigravity-grid-view">
        {groupByTag ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            {(() => {
              const groups = new Map<string, AntigravityAccountDTO[]>();
              for (const acc of filtered) {
                const key = acc.tags && acc.tags.length > 0 ? acc.tags[0] : tr('Chưa gắn thẻ', 'Untagged', '未分组');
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
                          {acc.isCurrent && <span className="current-tag">{tr('Hiện tại', 'Active', '当前')}</span>}
                          <span className={`tier-badge ${tierClass(acc.tier)}`}>{(acc.tier || 'FREE').toUpperCase()}</span>
                        </div>
                        <div className="card-quota-grid antigravity-card-quota">
                          <div className="ag-quota-grid">
                            <div className="ag-quota-family">
                              <span className="ag-quota-family-name" data-family="Gemini">Gemini</span>
                              <QuotaCell label="5h" bucket={acc.gemini5h} />
                              <QuotaCell label={tr('Tuần', 'Weekly', '每周')} bucket={acc.geminiWeekly} />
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
            title={tr('Cổng chung', 'Common Gateway', '公共网关')}
            badgeText={tr('Giám sát phiên', 'Session Monitor', '会话监控')}
            running={ideOnline || cliOnline}
            runningLabel={ideOnline || cliOnline ? tr('Đang chạy', 'Running', '运行中') : tr('Chờ phiên', 'Waiting', '等待会话')}
            endpoint={gwEndpoint}
            endpointScope={tr('Cục bộ', 'Local', '本地')}
            keyLabel={tr('Phiên đang chạy', 'Active Session', '当前会话')}
            keyValue={gwStats.activeEmail}
            subLabel={tr('Đồng bộ Auth', 'Auth Sync', '认证同步')}
            subValue="Antigravity IDE / CLI (accounts_store)"
            poolSummaryLeft={gwStats.left}
            poolSummaryRight={gwStats.right}
            okCount={gwStats.okCount}
            errCount={gwStats.errCount}
            scopeNote={tr('Phạm vi truy cập: Chỉ cục bộ', 'Access Scope: Local Only', '访问范围：仅限本地')}
            autoSwitch={autoSwitch}
            onAddAccount={() => setCollectionOpen(true)}
            onOpenFolder={async () => {
              try {
                const res = await api.openTerminal('ag');
                onToast(res.message || tr('Đã mở Antigravity CLI', 'Opened Antigravity CLI', '已打开 Antigravity CLI'));
              } catch (e: any) {
                onToast(e?.message || tr('Không thể mở terminal', 'Could not open terminal', '无法打开终端'));
              }
            }}
            onOpenPoolPanel={() => setPoolHealthOpen(true)}
            onOpenDetails={() => setSubTab('usage')}
            onSyncLocal={() => void handleCaptureCurrent()}
            onLaunchApp={async () => {
              try {
                const res = await api.launchApp('ag');
                onToast(res.message || tr('Đã khởi chạy Antigravity', 'Launched Antigravity', '已启动 Antigravity'));
              } catch (e: any) {
                onToast(e?.message || tr('Không thể khởi chạy Antigravity', 'Could not launch Antigravity', '无法启动 Antigravity'));
              }
            }}
            onRefreshAll={() => void handleRefreshAll()}
            refreshing={refreshingAll}
            onToggleAutoSwitch={onToggleAutoSwitch}
            onToast={onToast}
          />

          {filtered.slice((visiblePage - 1) * pageSize, visiblePage * pageSize).map((acc) => {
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
                  {acc.isCurrent && <span className="current-tag">{tr('Hiện tại', 'Active', '当前')}</span>}
                  {acc.disabled && <span className="status-pill disabled">{tr('Đã tắt', 'Disabled', '已禁用')}</span>}
                  {acc.isForbidden && (
                    <span
                      className="status-pill forbidden"
                      title={acc.warningDetail || tr('API trả về 403 Forbidden', 'API returned 403 Forbidden', 'API 返回 403 Forbidden')}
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
                      <span>{acc.warningTitle || tr('Cảnh báo', 'Warning', '警告')}</span>
                    </span>
                  )}
                  <span className={`tier-badge ${tierClass(acc.tier)}`}>
                    {(acc.tier || 'FREE').toUpperCase()}
                  </span>
                  {acc.isGcpTos && (
                    <span className="switchacc-gw-chip" title={tr('Tài khoản GCP ToS', 'GCP ToS account', 'GCP ToS 账号')}>
                      GCP ToS
                    </span>
                  )}
                </div>

                <div className="account-sub-line antigravity-account-meta-inline" style={{ justifyContent: 'space-between', flexWrap: 'wrap', gap: 6 }}>
                  <span className="account-last-used">
                    <Clock size={12} />
                    <span>{tr('Lần làm mới:', 'Updated:', '刷新时间：')} {acc.lastUpdated || tr('Chưa đồng bộ', 'Not synced', '未同步')}</span>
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
                      onClick={() => {
                        setOauthEmail(acc.email);
                        setAddTab('oauth');
                        setAddOpen(true);
                      }}
                      title={tr('Ủy nhiệm / Xác thực OAuth', 'OAuth Authorization', 'OAuth 授权')}
                    >
                      <ShieldCheck size={11} />
                      <span>{tr('Ủy nhiệm', 'Auth', '授权')}</span>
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
                      <span>{tr('Xác minh web', 'Verify on Web', '网页验证')}</span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm btn-secondary"
                      onClick={async () => {
                        try {
                          await navigator.clipboard.writeText(acc.validationUrl!);
                          onToast(tr('Đã sao chép liên kết xác minh', 'Copied verification link', '已复制验证链接'));
                        } catch {
                          onToast(tr('Không thể sao chép liên kết', 'Could not copy link', '无法复制链接'));
                        }
                      }}
                    >
                      <Copy size={12} />
                      <span>{tr('Sao chép liên kết', 'Copy Link', '复制链接')}</span>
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
                      {tr('Chi tiết', 'Details', '详情')}
                    </button>
                  </div>
                )}

                <div className="card-quota-grid antigravity-card-quota">
                  {acc.isForbidden ? (
                    <div className="quota-forbidden" title={acc.warningDetail || acc.error}>
                      <Lock size={14} />
                      <span>{tr('Tài khoản không có quyền (403 Forbidden), đã bỏ qua tự động làm mới', 'Account unauthorized (403 Forbidden), skipped auto-refresh', '账号无权限 (403 Forbidden)，已跳过自动刷新')}</span>
                    </div>
                  ) : (
                  <div className="ag-quota-grid">
                    <div className="ag-quota-family" role="group" aria-label="Gemini">
                      <span className="ag-quota-family-name" data-family="Gemini">
                        Gemini
                      </span>
                      <QuotaCell label="5h" bucket={acc.gemini5h} />
                      <QuotaCell label={tr('Tuần', 'Weekly', '每周')} bucket={acc.geminiWeekly} />
                    </div>
                    {viewMode !== 'compact' && (
                      <div className="ag-quota-family" role="group" aria-label="Claude">
                        <span className="ag-quota-family-name" data-family="Claude">
                          Claude
                        </span>
                        <QuotaCell label="5h" bucket={acc.claude5h} />
                        <QuotaCell label={tr('Tuần', 'Weekly', '每周')} bucket={acc.claudeWeekly} />
                      </div>
                    )}
                  </div>
                  )}

                  {viewMode !== 'compact' && (
                    <div className="quota-credits-field">
                      <span className="quota-credits-label">
                        {tr('Tín dụng AI khả dụng:', 'Available AI credits:', '可用 AI 额度：')} {acc.credits || '0'}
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
                        title={acc.warningTitle || tr('Xem chi tiết lỗi / cảnh báo', 'View error / warning details', '查看错误/警告详情')}
                      >
                        <AlertTriangle size={14} />
                      </button>
                    )}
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
                      onClick={() => void handleLaunchDesktop(acc)}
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
                      onClick={() => handleRefreshOne(acc.email)}
                      disabled={isBusy}
                      title={tr('Làm mới hạn mức', 'Refresh quota', '刷新配额')}
                    >
                      <RefreshCw size={14} className={isBusy ? 'loading-spinner' : ''} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn"
                      onClick={() => void handleExport([acc.email], acc.email.split('@')[0] || 'account')}
                      title={tr('Xuất JSON tài khoản này', 'Export this account as JSON', '导出此账号 JSON')}
                    >
                      <Upload size={14} />
                    </button>
                    <button
                      type="button"
                      className={`card-action-btn${acc.disabled ? '' : ' active'}`}
                      onClick={() => handleToggle(acc)}
                      disabled={isBusy}
                      title={
                        acc.disabled
                          ? tr('Bật tài khoản trong vòng Auto-Switch', 'Enable account in Auto-Switch rotation', '在 Auto-Switch 轮换中启用此账号')
                          : tr('Tắt khỏi Auto-Switch', 'Disable from Auto-Switch', '从 Auto-Switch 中禁用')
                      }
                    >
                      <Power size={14} />
                    </button>
                    <button
                      type="button"
                      className="card-action-btn danger"
                      onClick={() => handleDelete(acc.email)}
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
        )}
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
          title={tr('Trạng thái pool Antigravity', 'Antigravity Pool Status', 'Antigravity 账号池状态')}
          onClose={() => setPoolHealthOpen(false)}
          accounts={poolAccounts.map((a) => ({
            email: maskEmail(a.email, maskEmails),
            tier: (a.tier || 'FREE').toUpperCase(),
            id: a.id,
            disabled: a.disabled,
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
              <h3>{tr('Thêm tài khoản Antigravity', 'Add Antigravity Account', '添加 Antigravity 账号')}</h3>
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
                  <span>{tr('Nhập từ máy / File', 'Import Local / File', '从本地 / 文件导入')}</span>
                </button>
              </div>

              {addTab === 'oauth' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <input
                    className="switchacc-input"
                    placeholder={tr('Email Google dự kiến (không bắt buộc)', 'Expected Google email (optional)', '预期 Google 邮箱（可选）')}
                    value={oauthEmail}
                    onChange={(e) => setOauthEmail(e.target.value)}
                  />
                  <button type="button" className="btn btn-primary" onClick={handleStartOAuth} disabled={submitting || oauthState.status === 'pending'}>
                    {oauthState.status === 'pending' ? <RefreshCw size={15} className="loading-spinner" /> : <Globe size={15} />}
                    <span>
                      {oauthState.status === 'pending'
                        ? tr('Đang chờ xác thực trên trình duyệt...', 'Waiting for browser authentication...', '正在等待浏览器授权...')
                        : tr('Mở trình duyệt đăng nhập OAuth Google', 'Open Browser for Google OAuth Sign-In', '打开浏览器进行 Google OAuth 登录')}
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
                            void api.resetOAuthStatus('antigravity');
                          }}
                        >
                          {tr('Hoàn tất', 'Done', '完成')}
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
                  <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                    {tr('Nhập lẻ 1 tài khoản:', 'Import single account:', '导入单个账号：')}
                  </div>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                    <input
                      className="switchacc-input"
                      placeholder={tr('Email (user@gmail.com)', 'Email (user@gmail.com)', '邮箱 (user@gmail.com)')}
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
                    {tr('Hoặc nhập hàng loạt (JSON hoặc mỗi dòng', 'Or batch import (JSON or one per line:', '或批量导入（JSON 或每行一个')}{' '}
                    <code>email|refresh_token</code>
                    {tr('):', '):', '）：')}
                  </div>
                  <textarea
                    className="switchacc-input switchacc-textarea"
                    placeholder={tr(
                      '[{"email":"a@gmail.com","refresh_token":"1//0g..."}]\nhoặc:\na@gmail.com|1//0g...',
                      '[{"email":"a@gmail.com","refresh_token":"1//0g..."}]\nor:\na@gmail.com|1//0g...',
                      '[{"email":"a@gmail.com","refresh_token":"1//0g..."}]\n或：\na@gmail.com|1//0g...',
                    )}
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
                    <span>{tr('Thu thập phiên Antigravity IDE / CLI đang mở', 'Capture active Antigravity IDE / CLI session', '捕获当前打开的 Antigravity IDE / CLI 会话')}</span>
                  </button>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      onClick={handleScanChrome}
                      disabled={scanningChrome}
                    >
                      <Search size={14} />
                      <span>
                        {scanningChrome
                          ? tr('Đang quét...', 'Scanning...', '正在扫描...')
                          : tr('Quét hồ sơ Chrome cục bộ', 'Scan local Chrome profiles', '扫描本地 Chrome 配置文件')}
                      </span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      onClick={() => fileInputRef.current?.click()}
                      disabled={submitting}
                    >
                      <FileUp size={14} />
                      <span>{tr('Chọn file JSON từ máy', 'Select JSON file from disk', '从本地选择 JSON 文件')}</span>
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
                            {c.added ? tr('Đã có', 'Added', '已添加') : tr('Xác thực OAuth', 'OAuth Sign-In', 'OAuth 授权')}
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
                {tr('Đóng', 'Close', '关闭')}
              </button>
              {addTab === 'token' && (
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={handleImportTokenOrBatch}
                  disabled={submitting}
                >
                  <KeyRound size={15} />
                  <span>{tr('Lưu tài khoản', 'Save Account', '保存账号')}</span>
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
            onToast(tr('Đã lưu thẻ tài khoản', 'Saved account tags', '已保存账号标签'));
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
            onToast(tr('Đã lưu ghi chú tài khoản', 'Saved account note', '已保存账号备注'));
          }}
        />
      )}

      {detailModalAcc && (
        <DetailsModal
          title={tr(
            `Chi tiết Antigravity - ${maskEmail(detailModalAcc.email, maskEmails)}`,
            `Antigravity Details - ${maskEmail(detailModalAcc.email, maskEmails)}`,
            `Antigravity 详情 - ${maskEmail(detailModalAcc.email, maskEmails)}`,
          )}
          onClose={() => setDetailModalAcc(null)}
          errorText={detailModalAcc.error}
          rows={[
            { label: tr('Email', 'Email', '邮箱'), value: maskEmail(detailModalAcc.email, maskEmails) },
            { label: tr('Gói (Tier)', 'Tier', '套餐等级'), value: (detailModalAcc.tier || 'FREE').toUpperCase() },
            {
              label: tr('Trạng thái', 'Status', '状态'),
              value: detailModalAcc.isCurrent
                ? tr('Đang hoạt động', 'Active', '当前使用')
                : detailModalAcc.disabled
                  ? tr('Đã tắt', 'Disabled', '已禁用')
                  : tr('Sẵn sàng', 'Ready', '就绪'),
            },
            { label: 'Project ID', value: detailModalAcc.projectId || '-' },
            { label: tr('Gemini (5h / Tuần)', 'Gemini (5h / Weekly)', 'Gemini (5h / 每周)'), value: `${detailModalAcc.gemini5h.percentage ?? '-'}% / ${detailModalAcc.geminiWeekly.percentage ?? '-'}%` },
            { label: tr('Claude (5h / Tuần)', 'Claude (5h / Weekly)', 'Claude (5h / 每周)'), value: `${detailModalAcc.claude5h.percentage ?? '-'}% / ${detailModalAcc.claudeWeekly.percentage ?? '-'}%` },
            { label: tr('Tín dụng AI khả dụng', 'Available AI Credits', '可用 AI 额度'), value: detailModalAcc.credits || '0' },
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

      {errorModalAcc && (
        <div className="switchacc-modal-backdrop" onClick={() => setErrorModalAcc(null)}>
          <div className="switchacc-modal" style={{ width: 'min(580px, 100%)' }} onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <AlertTriangle size={16} style={{ color: '#e1c28d' }} />
                <h3>
                  {tr('Chi tiết cảnh báo', 'Warning Details', '警告详情')} - {errorModalAcc.warningTitle || tr('Lỗi hạn mức', 'Quota Error', '配额错误')}
                </h3>
              </div>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setErrorModalAcc(null)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12.5, color: 'var(--text-secondary)' }}>
                <span>{tr('Tài khoản:', 'Account:', '账号：')} <strong>{maskEmail(errorModalAcc.email, maskEmails)}</strong></span>
                <span>{tr('Phân loại:', 'Category:', '分类：')} <code>{errorModalAcc.warningKind || 'unknown'}</code></span>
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
                {errorModalAcc.warningDetail || errorModalAcc.error || tr('Không có thông điệp chi tiết.', 'No detailed message available.', '暂无详细信息。')}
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
                  <span>{tr('Mở trang xác minh', 'Open Verification Page', '打开验证页面')}</span>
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
                  <span>{tr('Đăng nhập OAuth Google', 'Sign In with Google OAuth', '使用 Google OAuth 登录')}</span>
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
                    onToast(tr('Đã sao chép chi tiết lỗi', 'Copied error details', '已复制错误详情'));
                  } catch {
                    onToast(tr('Không thể sao chép', 'Could not copy', '无法复制'));
                  }
                }}
              >
                <Copy size={13} />
                <span>{tr('Sao chép', 'Copy', '复制')}</span>
              </button>
              <button type="button" className="btn btn-secondary" onClick={() => setErrorModalAcc(null)}>
                {tr('Đóng', 'Close', '关闭')}
              </button>
            </div>
          </div>
        </div>
      )}

      {collectionOpen && (
        <ApiCollectionModal
          accountPool={accountPool}
          onReload={onReload}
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
          onSaved={(count) =>
            onToast(
              tr(
                `Đã lưu bộ sưu tập API Antigravity (${count} tài khoản)`,
                `Saved Antigravity API collection (${count} accounts)`,
                `已保存 Antigravity API 集合（${count} 个账号）`,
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
          title={tr('Lịch sử chuyển tài khoản Antigravity', 'Antigravity Account Switch History', 'Antigravity 账号切换历史')}
          items={historyItems}
          onClose={() => setHistoryOpen(false)}
          onClear={async () => {
            await api.clearHistory('antigravity');
            setHistoryItems([]);
            onToast(tr('Đã xóa lịch sử chuyển Antigravity', 'Cleared Antigravity switch history', '已清空 Antigravity 切换历史'));
          }}
        />
      )}
    </main>
  );
}
