import {
  GaugeCircle,
  PlugZap,
  FileText,
  Settings,
  PanelLeftClose,
  PanelLeftOpen,
} from 'lucide-react';
import { RobotIcon } from '../icons/RobotIcon';
import { CodexIcon } from '../icons/CodexIcon';

export type NavPage = 'dashboard' | 'codex' | 'antigravity' | 'mcp' | 'settings';

interface SideNavProps {
  page: NavPage;
  setPage: (p: NavPage) => void;
  onOpenLogs: () => void;
  collapsed: boolean;
  onToggleCollapsed: () => void;
  language?: string;
}

export function SideNav({ page, setPage, onOpenLogs, collapsed, onToggleCollapsed, language = 'vi' }: SideNavProps) {
  const en = language === 'en';
  return (
    <>
      <nav
        className={`side-nav side-nav-classic${collapsed ? ' side-nav-classic-collapsed' : ''}`}
      >
        <div className="nav-items nav-items-no-scroll">
          <button
            type="button"
            className={`nav-item${page === 'dashboard' ? ' active' : ''}`}
            onClick={() => setPage('dashboard')}
            title={en ? 'Dashboard' : 'Bảng điều khiển'}
          >
            <GaugeCircle size={18} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              {en ? 'Dashboard' : 'Bảng điều khiển'}
            </span>
          </button>

          <button
            type="button"
            className={`nav-item${page === 'codex' ? ' active' : ''}`}
            onClick={() => setPage('codex')}
            title="Codex"
          >
            <CodexIcon size={18} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              Codex
            </span>
          </button>

          <button
            type="button"
            className={`nav-item${page === 'antigravity' ? ' active' : ''}`}
            onClick={() => setPage('antigravity')}
            title="Antigravity"
          >
            <RobotIcon size={18} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              Antigravity
            </span>
          </button>
        </div>

        <div className="nav-bottom-actions">
          <button
            type="button"
            className={`nav-item${page === 'mcp' ? ' active' : ''}`}
            onClick={() => setPage('mcp')}
            title="MCP"
          >
            <PlugZap size={16} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              MCP
            </span>
          </button>

          <button
            type="button"
            className="nav-item"
            onClick={onOpenLogs}
            title={en ? 'Logs' : 'Nhật ký'}
          >
            <FileText size={16} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              {en ? 'Logs' : 'Nhật ký'}
            </span>
          </button>

          <button
            type="button"
            className={`nav-item${page === 'settings' ? ' active' : ''}`}
            onClick={() => setPage('settings')}
            title={en ? 'Settings' : 'Cài đặt'}
          >
            <Settings size={16} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              {en ? 'Settings' : 'Cài đặt'}
            </span>
          </button>
        </div>
      </nav>

      <button
        type="button"
        className={`side-nav-classic-handle${collapsed ? ' side-nav-classic-handle-collapsed' : ''}`}
        onClick={onToggleCollapsed}
        title={collapsed ? (en ? 'Expand navigation' : 'Mở rộng thanh điều hướng') : (en ? 'Collapse navigation' : 'Thu gọn thanh điều hướng')}
        style={{ top: 56 }}
      >
        {collapsed ? <PanelLeftOpen size={14} /> : <PanelLeftClose size={14} />}
      </button>
    </>
  );
}
