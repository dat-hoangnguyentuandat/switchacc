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
}

export function SideNav({ page, setPage, onOpenLogs, collapsed, onToggleCollapsed }: SideNavProps) {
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
            title="Bảng điều khiển"
          >
            <GaugeCircle size={18} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              Bảng điều khiển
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
            title="Nhật ký"
          >
            <FileText size={16} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              Nhật ký
            </span>
          </button>

          <button
            type="button"
            className={`nav-item${page === 'settings' ? ' active' : ''}`}
            onClick={() => setPage('settings')}
            title="Cài đặt"
          >
            <Settings size={16} />
            <span className="nav-item-text" aria-hidden={collapsed || undefined}>
              Cài đặt
            </span>
          </button>
        </div>
      </nav>

      <button
        type="button"
        className={`side-nav-classic-handle${collapsed ? ' side-nav-classic-handle-collapsed' : ''}`}
        onClick={onToggleCollapsed}
        title={collapsed ? 'Mở rộng thanh điều hướng' : 'Thu gọn thanh điều hướng'}
        style={{ top: 56 }}
      >
        {collapsed ? <PanelLeftOpen size={14} /> : <PanelLeftClose size={14} />}
      </button>
    </>
  );
}
