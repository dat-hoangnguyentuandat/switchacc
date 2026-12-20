import { useMemo, useState } from 'react';
import { FolderOpen, RefreshCw } from 'lucide-react';
import switchaccLogo from '../assets/icons/switchacc-logo.png';
import { api, type AppStateDTO, type PreferencesDTO, type UpdateStatusDTO } from '../api';

interface SettingsPageProps {
  state: AppStateDTO;
  onUpdatePrefs: (patch: Partial<PreferencesDTO>) => Promise<void>;
  onOpenUpdateModal: (info: UpdateStatusDTO) => void;
  onToast: (msg: string) => void;
}

export function SettingsPage({ state, onUpdatePrefs, onOpenUpdateModal, onToast }: SettingsPageProps) {
  const [tab, setTab] = useState<'general' | 'data' | 'about'>('general');
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const prefs = state.preferences;

  const terminalOptions = useMemo(() => {
    const avail = state.availableTerminals && state.availableTerminals.length > 0
      ? state.availableTerminals
      : ['system', 'cmd', 'PowerShell'];
    const catalog = [
      { value: 'system', label: 'Mặc định hệ thống (PowerShell)' },
      { value: 'cmd', label: 'Command Prompt (cmd)' },
      { value: 'PowerShell', label: 'PowerShell' },
      { value: 'pwsh', label: 'PowerShell Core (pwsh)' },
      { value: 'wt', label: 'Windows Terminal (wt)' },
    ];
    return catalog.filter((opt) => avail.includes(opt.value) || opt.value === prefs.defaultTerminal);
  }, [state.availableTerminals, prefs.defaultTerminal]);

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true);
    try {
      const st = await api.checkReleaseUpdate();
      if (st.status === 'available') {
        onOpenUpdateModal(st);
      } else if (st.status === 'up_to_date') {
        onToast(`Bạn đang dùng phiên bản mới nhất v${st.currentVersion}`);
      } else if (st.status === 'error') {
        onToast(st.error || 'Kiểm tra cập nhật thất bại');
      }
    } catch (e: any) {
      onToast(`Kiểm tra cập nhật lỗi: ${e?.message || e}`);
    } finally {
      setCheckingUpdate(false);
    }
  };

  return (
    <main className="main-content">
      <div className="page-tabs-row settings-page-tabs-row">
        <div className="page-tabs-label">Cài đặt</div>
        <div className="page-tabs filter-tabs">
          <button
            type="button"
            className={`filter-tab${tab === 'general' ? ' active' : ''}`}
            onClick={() => setTab('general')}
          >
            Chung
          </button>
          <button
            type="button"
            className={`filter-tab${tab === 'data' ? ' active' : ''}`}
            onClick={() => setTab('data')}
          >
            Quản lý dữ liệu
          </button>
          <button
            type="button"
            className={`filter-tab${tab === 'about' ? ' active' : ''}`}
            onClick={() => setTab('about')}
          >
            Giới thiệu
          </button>
        </div>
      </div>

      <div className="settings-container">
        <div className="settings-content">
          {tab === 'general' && (
            <>
              <div className="group-title">Giao diện & Hiển thị</div>
              <div className="settings-group">
                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">Chủ đề giao diện</div>
                    <div className="row-desc">Chuyển đổi giữa chế độ Tối (Dark) và Sáng (Light)</div>
                  </div>
                  <div className="row-control">
                    <select
                      className="settings-select"
                      value={prefs.theme}
                      onChange={(e) => onUpdatePrefs({ theme: e.target.value as 'dark' | 'light' })}
                    >
                      <option value="dark">Tối (Dark)</option>
                      <option value="light">Sáng (Light)</option>
                    </select>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">Ngôn ngữ</div>
                    <div className="row-desc">Ngôn ngữ hiển thị của ứng dụng</div>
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
                    <div className="row-title">Terminal mặc định</div>
                    <div className="row-desc">Terminal được sử dụng khi mở CLI</div>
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
                    <div className="row-title">Che địa chỉ Email</div>
                    <div className="row-desc">Ẩn bớt ký tự email trên danh sách tài khoản khi chụp màn hình</div>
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
                    <div className="row-title">Ghim cửa sổ trên cùng</div>
                    <div className="row-desc">Giữ cửa sổ switchacc luôn nổi trên các ứng dụng khác</div>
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

              <div className="group-title">Tự động chuyển đổi (Auto-Switch)</div>
              <div className="settings-group">
                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">Auto-Switch Antigravity</div>
                    <div className="row-desc">Tự động chuyển sang tài khoản khác khi hạn mức Antigravity xuống thấp</div>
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
                    <div className="row-desc">Tự động chuyển sang tài khoản Codex dự phòng khi chạm giới hạn</div>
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
              <div className="group-title">Thư mục lưu trữ cục bộ</div>
              <div className="settings-group">
                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">Kho tài khoản Antigravity</div>
                    <div className="row-desc">{state.agStoreDir}</div>
                  </div>
                  <div className="row-control">
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => api.openFolder('ag')}
                    >
                      <FolderOpen size={14} />
                      <span>Mở thư mục</span>
                    </button>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title">Kho tài khoản Codex</div>
                    <div className="row-desc">{state.codexStoreDir}</div>
                  </div>
                  <div className="row-control">
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => api.openFolder('codex')}
                    >
                      <FolderOpen size={14} />
                      <span>Mở thư mục</span>
                    </button>
                  </div>
                </div>
              </div>
            </>
          )}

          {tab === 'about' && (
            <>
              <div className="group-title">Thông tin ứng dụng</div>
              <div className="settings-group">
                <div className="settings-row">
                  <div className="row-label">
                    <div className="row-title" style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                      <img src={switchaccLogo} alt="switchacc" style={{ width: 22, height: 22, borderRadius: 6 }} />
                      <span>switchacc</span>
                    </div>
                    <div className="row-desc">Phiên bản: v{state.version}</div>
                  </div>
                  <div className="row-control" style={{ display: 'flex', gap: 8 }}>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={handleCheckUpdate}
                      disabled={checkingUpdate}
                    >
                      <RefreshCw size={14} className={checkingUpdate ? 'loading-spinner' : ''} />
                      <span>Kiểm tra cập nhật</span>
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
