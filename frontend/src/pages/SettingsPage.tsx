import { useMemo, useState } from 'react';
import { FolderOpen, RefreshCw } from 'lucide-react';
import switchaccLogo from '../assets/icons/switchacc-logo.png';
import { api, type AppStateDTO, type PreferencesDTO, type UpdateStatusDTO } from '../api';
import { useI18n } from '../utils/i18n';

interface SettingsPageProps {
  state: AppStateDTO;
  onUpdatePrefs: (patch: Partial<PreferencesDTO>) => Promise<void>;
  onOpenUpdateModal: (info: UpdateStatusDTO) => void;
  onToast: (msg: string) => void;
}

export function SettingsPage({ state, onUpdatePrefs, onOpenUpdateModal, onToast }: SettingsPageProps) {
  const { tr } = useI18n();
  const [tab, setTab] = useState<'general' | 'data' | 'about'>('general');
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const prefs = state.preferences;

  const terminalOptions = useMemo(() => {
    const avail = state.availableTerminals && state.availableTerminals.length > 0
      ? state.availableTerminals
      : ['system', 'cmd', 'PowerShell'];
    const catalog = [
      {
        value: 'system',
        label: tr('Mặc định hệ thống (PowerShell)', 'System Default (PowerShell)', '系统默认 (PowerShell)'),
      },
      { value: 'cmd', label: 'Command Prompt (CMD)' },
      { value: 'PowerShell', label: 'PowerShell' },
      { value: 'pwsh', label: 'PowerShell Core (pwsh)' },
      { value: 'wt', label: 'Windows Terminal (wt)' },
    ];
    return catalog.filter((opt) => avail.includes(opt.value) || opt.value === prefs.defaultTerminal);
  }, [state.availableTerminals, prefs.defaultTerminal, tr]);

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true);
    try {
      const st = await api.checkReleaseUpdate();
      if (st.status === 'available') {
        onOpenUpdateModal(st);
      } else if (st.status === 'up_to_date') {
        onToast(
          tr(
            `Bạn đang dùng phiên bản mới nhất v${st.currentVersion}`,
            `You are on the latest version v${st.currentVersion}`,
            `当前已是最新版本 v${st.currentVersion}`,
          ),
        );
      } else if (st.status === 'error') {
        onToast(st.error || tr('Kiểm tra cập nhật thất bại', 'Update check failed', '检查更新失败'));
      }
    } catch (e: any) {
      onToast(
        tr(
          `Kiểm tra cập nhật lỗi: ${e?.message || e}`,
          `Update check error: ${e?.message || e}`,
          `检查更新出错：${e?.message || e}`,
        ),
      );
    } finally {
      setCheckingUpdate(false);
    }
  };

  return (
    <main className="main-content">
      <div className="page-tabs-row settings-page-tabs-row">
        <div className="page-tabs-label">{tr('Cài đặt', 'Settings', '设置')}</div>
        <div className="page-tabs filter-tabs">
          <button
            type="button"
            className={`filter-tab${tab === 'general' ? ' active' : ''}`}
            onClick={() => setTab('general')}
          >
            {tr('Chung', 'General', '常规')}
          </button>
          <button
            type="button"
            className={`filter-tab${tab === 'data' ? ' active' : ''}`}
            onClick={() => setTab('data')}
          >
            {tr('Quản lý dữ liệu', 'Data Management', '数据管理')}
          </button>
          <button
            type="button"
            className={`filter-tab${tab === 'about' ? ' active' : ''}`}
            onClick={() => setTab('about')}
          >
            {tr('Giới thiệu', 'About', '关于')}
          </button>
        </div>
      </div>

      <div className="settings-container">
        <div className="settings-content">
          {tab === 'general' && (
            <>
              <div className="group-title">
                {tr('Giao diện & Hiển thị', 'Appearance & Display', '外观与显示')}
              </div>
              <div className="settings-group">
                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">{tr('Chủ đề giao diện', 'Theme', '界面主题')}</div>
                    <div className="row-desc">
                      {tr(
                        'Chuyển đổi giữa chế độ Tối (Dark) và Sáng (Light)',
                        'Switch between Dark and Light mode',
                        '在深色与浅色模式之间切换',
                      )}
                    </div>
                  </div>
                  <div className="row-control">
                    <select
                      className="settings-select"
                      value={prefs.theme}
                      onChange={(e) => onUpdatePrefs({ theme: e.target.value as 'dark' | 'light' })}
                    >
                      <option value="dark">{tr('Tối (Dark)', 'Dark', '深色')}</option>
                      <option value="light">{tr('Sáng (Light)', 'Light', '浅色')}</option>
                    </select>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">{tr('Ngôn ngữ', 'Language', '语言')}</div>
                    <div className="row-desc">
                      {tr('Ngôn ngữ hiển thị của ứng dụng', 'Application display language', '应用程序显示语言')}
                    </div>
                  </div>
                  <div className="row-control">
                    <select
                      className="settings-select"
                      value={prefs.language}
                      onChange={(e) => onUpdatePrefs({ language: e.target.value as any })}
                    >
                      <option value="vi">Tiếng Việt</option>
                      <option value="en">English</option>
                      <option value="zh">中文</option>
                    </select>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">
                      {tr('Terminal mặc định', 'Default Terminal', '默认终端')}
                    </div>
                    <div className="row-desc">
                      {tr('Terminal được sử dụng khi mở CLI', 'Terminal used when launching CLI', '启动 CLI 时使用的终端')}
                    </div>
                  </div>
                  <div className="row-control">
                    <select
                      className="settings-select"
                      value={prefs.defaultTerminal || 'PowerShell'}
                      onChange={(e) => onUpdatePrefs({ defaultTerminal: e.target.value })}
                    >
                      {terminalOptions.map((opt) => (
                        <option key={opt.value} value={opt.value}>
                          {opt.label}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">
                      {tr('Che địa chỉ Email', 'Mask Email Addresses', '隐藏邮箱地址')}
                    </div>
                    <div className="row-desc">
                      {tr(
                        'Ẩn bớt ký tự email trên danh sách tài khoản khi chụp màn hình',
                        'Partially hide email addresses in the account list for screenshots',
                        '在账号列表中部分隐藏邮箱地址，便于截图',
                      )}
                    </div>
                  </div>
                  <div className="row-control">
                    <label className="switch">
                      <input
                        type="checkbox"
                        checked={prefs.maskEmails}
                        onChange={(e) => onUpdatePrefs({ maskEmails: e.target.checked })}
                      />
                      <span className="slider" />
                    </label>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">
                      {tr('Ghim cửa sổ trên cùng', 'Always on Top', '窗口置顶')}
                    </div>
                    <div className="row-desc">
                      {tr(
                        'Giữ cửa sổ switchacc luôn nổi trên các ứng dụng khác',
                        'Keep the switchacc window above other applications',
                        '使 switchacc 窗口始终保持在其他应用之上',
                      )}
                    </div>
                  </div>
                  <div className="row-control">
                    <label className="switch">
                      <input
                        type="checkbox"
                        checked={prefs.alwaysOnTop}
                        onChange={(e) => onUpdatePrefs({ alwaysOnTop: e.target.checked })}
                      />
                      <span className="slider" />
                    </label>
                  </div>
                </div>
              </div>

              <div className="group-title">
                {tr('Tự động chuyển đổi (Auto-Switch)', 'Auto-Switch', '自动切换 (Auto-Switch)')}
              </div>
              <div className="settings-group">
                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">Auto-Switch Antigravity</div>
                    <div className="row-desc">
                      {tr(
                        'Tự động chuyển sang tài khoản khác khi hạn mức Antigravity xuống thấp',
                        'Automatically switch to another account when Antigravity quota runs low',
                        '当 Antigravity 配额偏低时自动切换到其他账号',
                      )}
                    </div>
                  </div>
                  <div className="row-control">
                    <label className="switch">
                      <input
                        type="checkbox"
                        checked={prefs.agAutoSwitch}
                        onChange={(e) => onUpdatePrefs({ agAutoSwitch: e.target.checked })}
                      />
                      <span className="slider" />
                    </label>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">Auto-Switch Codex</div>
                    <div className="row-desc">
                      {tr(
                        'Tự động chuyển sang tài khoản Codex dự phòng khi chạm giới hạn',
                        'Automatically switch to a backup Codex account when reaching the limit',
                        '达到限额时自动切换到备用 Codex 账号',
                      )}
                    </div>
                  </div>
                  <div className="row-control">
                    <label className="switch">
                      <input
                        type="checkbox"
                        checked={prefs.codexAutoSwitch}
                        onChange={(e) => onUpdatePrefs({ codexAutoSwitch: e.target.checked })}
                      />
                      <span className="slider" />
                    </label>
                  </div>
                </div>
              </div>
            </>
          )}

          {tab === 'data' && (
            <>
              <div className="group-title">
                {tr('Thư mục lưu trữ cục bộ', 'Local Storage Directories', '本地存储目录')}
              </div>
              <div className="settings-group">
                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">
                      {tr('Kho tài khoản Antigravity', 'Antigravity Account Store', 'Antigravity 账号存储')}
                    </div>
                    <div className="row-desc">{state.agStoreDir}</div>
                  </div>
                  <div className="row-control">
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => api.openFolder('ag')}
                    >
                      <FolderOpen size={14} />
                      <span>{tr('Mở thư mục', 'Open Folder', '打开文件夹')}</span>
                    </button>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">
                      {tr('Kho tài khoản Codex', 'Codex Account Store', 'Codex 账号存储')}
                    </div>
                    <div className="row-desc">{state.codexStoreDir}</div>
                  </div>
                  <div className="row-control">
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => api.openFolder('codex')}
                    >
                      <FolderOpen size={14} />
                      <span>{tr('Mở thư mục', 'Open Folder', '打开文件夹')}</span>
                    </button>
                  </div>
                </div>
              </div>
            </>
          )}

          {tab === 'about' && (
            <>
              <div className="group-title">
                {tr('Thông tin ứng dụng', 'Application Info', '应用信息')}
              </div>
              <div className="settings-group">
                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title" style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                      <img src={switchaccLogo} alt="switchacc" style={{ width: 22, height: 22, borderRadius: 6 }} />
                      <span>switchacc</span>
                    </div>
                    <div className="row-desc">
                      {tr(
                        `Phiên bản: v${state.version}`,
                        `Version: v${state.version}`,
                        `版本：v${state.version}`,
                      )}
                    </div>
                  </div>
                  <div className="row-control" style={{ display: 'flex', gap: 8 }}>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={handleCheckUpdate}
                      disabled={checkingUpdate}
                    >
                      <RefreshCw size={14} className={checkingUpdate ? 'loading-spinner' : ''} />
                      <span>{tr('Kiểm tra cập nhật', 'Check for Updates', '检查更新')}</span>
                    </button>
                  </div>
                </div>
              </div>
            </>
          )}
        </div>
      </div>
    </main>
  );
}
