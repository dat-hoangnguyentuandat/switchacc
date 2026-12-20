import { useCallback, useEffect, useState } from 'react';
import { api, type AppStateDTO, type PreferencesDTO, type UpdateStatusDTO } from './api';
import { usePersistentState } from './utils/usePersistentState';
import { I18nProvider, normalizeLang, trLang } from './utils/i18n';
import { SideNav, type NavPage } from './components/SideNav';
import { DashboardPage } from './pages/DashboardPage';
import { AntigravityPage } from './pages/AntigravityPage';
import { CodexPage } from './pages/CodexPage';
import { SettingsPage } from './pages/SettingsPage';
import { McpPage } from './pages/McpPage';
import { LogViewerModal } from './components/LogViewerModal';
import { UpdateModal } from './components/UpdateModal';

const EMPTY_STATE: AppStateDTO = {
  version: '1.5.25',
  gitCommit: '358335d',
  agStoreDir: '',
  codexStoreDir: '',
  localEndpoint: '',
  agServerPort: 0,
  agRecycleCount: 0,
  codexRecycleCount: 0,
  agSwitchCount: 0,
  codexSwitchCount: 0,
  ideOnline: false,
  cliOnline: false,
  codexDesktopOnline: false,
  codexCliOnline: false,
  preferences: {
    theme: 'dark',
    language: 'vi',
    maskEmails: false,
    alwaysOnTop: false,
    agAutoSwitch: false,
    codexAutoSwitch: false,
    defaultTerminal: 'PowerShell',
  },
  antigravity: [],
  codex: [],
};

export function App() {
  const initialTab = (() => {
    const p = new URLSearchParams(window.location.search).get('tab');
    if (p === 'dashboard' || p === 'codex' || p === 'antigravity' || p === 'mcp' || p === 'settings') {
      return p as NavPage;
    }
    try {
      const saved = JSON.parse(window.localStorage.getItem('switchacc.ui.lastPage') || '""');
      if (saved === 'dashboard' || saved === 'codex' || saved === 'antigravity' || saved === 'mcp' || saved === 'settings') {
        return saved as NavPage;
      }
    } catch {
      // ignore
    }
    return 'antigravity';
  })();
  const [page, setPageState] = useState<NavPage>(initialTab);
  const setPage = useCallback((next: NavPage) => {
    setPageState(next);
    try {
      window.localStorage.setItem('switchacc.ui.lastPage', JSON.stringify(next));
    } catch {
      // ignore
    }
  }, []);
  const [logsOpen, setLogsOpen] = useState(false);
  const [updateInfo, setUpdateInfo] = useState<UpdateStatusDTO | null>(null);
  const [updateModalOpen, setUpdateModalOpen] = useState(false);
  const [skippedVersion, setSkippedVersion] = usePersistentState<string>('switchacc.updater.skippedVersion', '');
  const [collapsed, setCollapsed] = usePersistentState<boolean>('switchacc.ui.sidebarCollapsed', false);
  const [state, setState] = useState<AppStateDTO>(EMPTY_STATE);
  const [toast, setToast] = useState<string | null>(null);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => {
      setToast((prev) => (prev === msg ? null : prev));
    }, 3200);
  }, []);

  const reload = useCallback(async () => {
    try {
      const next = await api.getState();
      setState(next);
      document.documentElement.setAttribute('data-theme', next.preferences.theme || 'dark');
      document.documentElement.setAttribute('data-account-style', 'modern');
    } catch {
      // keep previous state on transient error
    }
  }, []);

  useEffect(() => {
    void reload();
    const timer = window.setInterval(() => {
      void reload();
    }, 8000);
    return () => window.clearInterval(timer);
  }, [reload]);

  useEffect(() => {
    let active = true;
    const poll = async () => {
      try {
        const st = await api.getUpdaterStatus();
        if (!active) return;
        setUpdateInfo(st);
        if (st.status === 'available' && st.latestVersion && st.latestVersion !== skippedVersion) {
          setUpdateModalOpen(true);
        }
      } catch {
        // ignore
      }
    };
    const t = window.setTimeout(() => void poll(), 7500);
    return () => {
      active = false;
      window.clearTimeout(t);
    };
  }, [skippedVersion]);

  const updatePrefs = useCallback(
    async (patch: Partial<PreferencesDTO>) => {
      try {
        const updated = await api.updatePrefs(patch);
        setState((prev) => ({ ...prev, preferences: updated }));
        document.documentElement.setAttribute('data-theme', updated.theme || 'dark');
      } catch (e: any) {
        const lang = normalizeLang(state.preferences.language);
        showToast(
          trLang(
            lang,
            `Lưu cài đặt thất bại: ${e?.message || e}`,
            `Failed to save settings: ${e?.message || e}`,
            `保存设置失败：${e?.message || e}`,
          ),
        );
      }
    },
    [showToast, state.preferences.language],
  );

  const curLang = normalizeLang(state.preferences.language);

  return (
    <I18nProvider language={state.preferences.language}>
    <div
      className={`app-container app-container-windows app-container-side-nav-classic${collapsed ? ' app-container-side-nav-classic-collapsed' : ''}`}
    >
      <SideNav
        page={page}
        setPage={setPage}
        onOpenLogs={() => setLogsOpen(true)}
        collapsed={collapsed}
        onToggleCollapsed={() => setCollapsed((c) => !c)}
        language={state.preferences.language}
      />

      <div className="main-wrapper">
      {page === 'dashboard' && (
        <DashboardPage
          state={state}
          onNavigate={setPage}
          onRefreshAG={async () => {
            await api.agRefreshAll();
            await reload();
            showToast(trLang(curLang, 'Đã làm mới tài khoản Antigravity', 'Refreshed Antigravity accounts', '已刷新 Antigravity 账号'));
          }}
          onRefreshCodex={async () => {
            await api.codexRefreshAll();
            await reload();
            showToast(trLang(curLang, 'Đã làm mới tài khoản Codex', 'Refreshed Codex accounts', '已刷新 Codex 账号'));
          }}
        />
      )}

      {page === 'antigravity' && (
        <AntigravityPage
          accounts={state.antigravity}
          maskEmails={state.preferences.maskEmails}
          autoSwitch={state.preferences.agAutoSwitch}
          accountPool={state.preferences.agPool}
          language={state.preferences.language}
          ideOnline={state.ideOnline}
          cliOnline={state.cliOnline}
          agServerPort={state.agServerPort}
          localEndpoint={state.localEndpoint}
          storeDir={state.agStoreDir}
          recycleCount={state.agRecycleCount}
          switchCount={state.agSwitchCount}
          onChangeLanguage={(lang) => void updatePrefs({ language: lang })}
          onToggleMask={() => updatePrefs({ maskEmails: !state.preferences.maskEmails })}
          onToggleAutoSwitch={() => updatePrefs({ agAutoSwitch: !state.preferences.agAutoSwitch })}
          onReload={reload}
          onToast={showToast}
        />
      )}

      {page === 'codex' && (
        <CodexPage
          accounts={state.codex}
          maskEmails={state.preferences.maskEmails}
          autoSwitch={state.preferences.codexAutoSwitch}
          accountPool={state.preferences.codexPool}
          language={state.preferences.language}
          desktopOnline={state.codexDesktopOnline}
          cliOnline={state.codexCliOnline}
          localEndpoint={state.localEndpoint}
          storeDir={state.codexStoreDir}
          recycleCount={state.codexRecycleCount}
          switchCount={state.codexSwitchCount}
          onChangeLanguage={(lang) => void updatePrefs({ language: lang })}
          onToggleMask={() => updatePrefs({ maskEmails: !state.preferences.maskEmails })}
          onToggleAutoSwitch={() =>
            updatePrefs({ codexAutoSwitch: !state.preferences.codexAutoSwitch })
          }
          onReload={reload}
          onToast={showToast}
        />
      )}

      {page === 'mcp' && <McpPage onToast={showToast} />}

      {page === 'settings' && (
        <SettingsPage
          state={state}
          onUpdatePrefs={updatePrefs}
          onOpenUpdateModal={(info) => {
            setUpdateInfo(info);
            setUpdateModalOpen(true);
          }}
          onToast={showToast}
        />
      )}
      </div>

      <LogViewerModal open={logsOpen} onClose={() => setLogsOpen(false)} onToast={showToast} />

      {updateModalOpen && updateInfo && (
        <UpdateModal
          info={updateInfo}
          onUpdateInfo={(next) => setUpdateInfo(next)}
          onSkipVersion={(ver) => {
            setSkippedVersion(ver);
            showToast(trLang(curLang, `Đã bỏ qua phiên bản v${ver}`, `Skipped version v${ver}`, `已跳过版本 v${ver}`));
          }}
          onClose={() => setUpdateModalOpen(false)}
          onToast={showToast}
        />
      )}

      {toast && <div className="switchacc-toast">{toast}</div>}
    </div>
    </I18nProvider>
  );
}
