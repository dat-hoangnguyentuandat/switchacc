import { useState } from 'react';
import {
  Copy,
  Check,
  Eye,
  EyeOff,
  FolderPlus,
  Terminal,
  Database,
  ExternalLink,
  RefreshCw,
  Play,
  Power,
  Radio,
  GitFork,
  Link2,
} from 'lucide-react';
import { useI18n } from '../utils/i18n';

interface ProviderGatewayCardProps {
  title: string;
  badgeText: string;
  running: boolean;
  runningLabel: string;
  endpoint: string;
  endpointScope: string;
  keyLabel: string;
  keyValue: string;
  subLabel: string;
  subValue: string;
  poolSummaryLeft: string;
  poolSummaryRight: string;
  okCount: number;
  errCount: number;
  scopeNote: string;
  autoSwitch: boolean;
  onAddAccount: () => void;
  onOpenFolder: () => void;
  onOpenPoolPanel: () => void;
  onOpenDetails: () => void;
  onRefreshAll: () => void;
  onSyncLocal: () => void;
  onLaunchApp: () => void;
  onToggleAutoSwitch: () => void;
  onToast: (msg: string) => void;
  language?: string;
}

export function ProviderGatewayCard({
  title,
  badgeText,
  running,
  runningLabel,
  endpoint,
  endpointScope,
  keyLabel,
  keyValue,
  subLabel,
  subValue,
  poolSummaryLeft,
  poolSummaryRight,
  okCount,
  errCount,
  scopeNote,
  autoSwitch,
  onAddAccount,
  onOpenFolder,
  onOpenPoolPanel,
  onOpenDetails,
  onRefreshAll,
  onSyncLocal,
  onLaunchApp,
  onToggleAutoSwitch,
  onToast,
}: ProviderGatewayCardProps) {
  const { tr } = useI18n();
  const [showKey, setShowKey] = useState(false);
  const [copiedField, setCopiedField] = useState<'ep' | 'key' | null>(null);
  const [spinning, setSpinning] = useState(false);

  const handleRefreshClick = () => {
    setSpinning(true);
    onRefreshAll();
    window.setTimeout(() => setSpinning(false), 900);
  };

  const copyText = (field: 'ep' | 'key', val: string) => {
    if (!val) return;
    void navigator.clipboard?.writeText(val).then(() => {
      setCopiedField(field);
      onToast(tr('Đã sao chép vào clipboard', 'Copied to clipboard', '已复制到剪贴板'));
      window.setTimeout(() => setCopiedField((prev) => (prev === field ? null : prev)), 1600);
    });
  };

  const maskedKey =
    keyValue.length > 10 ? `${keyValue.slice(0, 10)}••••••••` : keyValue || '-';

  return (
    <div className="account-card current switchacc-gateway-card">
      <div className="card-top" style={{ gap: 6, flexWrap: 'wrap' }}>
        <span className="switchacc-gw-title">{title}</span>
        <span className="switchacc-gw-chip">
          <GitFork size={12} />
          <span>{badgeText}</span>
        </span>
        <span className="current-tag">{tr('Hiện tại', 'Active', '当前')}</span>
        <span className={`switchacc-gw-status${running ? ' is-running' : ''}`}>
          <Radio size={11} />
          <span>{runningLabel}</span>
        </span>
      </div>

      <div className="switchacc-gw-rows">
        <div className="switchacc-gw-row">
          <span className="switchacc-gw-scope-pill">{endpointScope}</span>
          <span className="switchacc-gw-mono" title={endpoint}>
            {endpoint}
          </span>
          <button
            type="button"
            className="switchacc-gw-mini-btn"
            onClick={() => copyText('ep', endpoint)}
            title={tr('Sao chép địa chỉ', 'Copy address', '复制地址')}
          >
            {copiedField === 'ep' ? <Check size={13} /> : <Copy size={13} />}
          </button>
        </div>

        <div className="switchacc-gw-row">
          <span className="switchacc-gw-key-label">{keyLabel}</span>
          <span className="switchacc-gw-mono">{showKey ? keyValue : maskedKey}</span>
          <button
            type="button"
            className="switchacc-gw-mini-btn"
            onClick={() => setShowKey((s) => !s)}
            title={showKey ? tr('Ẩn', 'Hide', '隐藏') : tr('Hiện', 'Show', '显示')}
          >
            {showKey ? <EyeOff size={13} /> : <Eye size={13} />}
          </button>
          <button
            type="button"
            className="switchacc-gw-mini-btn"
            onClick={() => copyText('key', keyValue)}
            title={tr('Sao chép', 'Copy', '复制')}
          >
            {copiedField === 'key' ? <Check size={13} /> : <Copy size={13} />}
          </button>
        </div>

        <div className="switchacc-gw-row">
          <span className="switchacc-gw-key-label">{subLabel}:</span>
          <span className="switchacc-gw-subval" style={{ flex: 1 }}>
            {subValue}
          </span>
          <button
            type="button"
            className="switchacc-gw-link-btn"
            onClick={onSyncLocal}
            title={tr('Đồng bộ / Liên kết phiên cục bộ', 'Sync / Link local session', '同步 / 关联本地会话')}
          >
            <Link2 size={12} />
            <span>{tr('Liên kết', 'Link', '关联')}</span>
          </button>
        </div>
      </div>

      <div
        className="switchacc-gw-pool-bar"
        onClick={onOpenPoolPanel}
        style={{ cursor: 'pointer' }}
        title={tr('Xem chi tiết pool tài khoản', 'View account pool details', '查看账号池详情')}
      >
        <span className="switchacc-gw-pool-left">{poolSummaryLeft}</span>
        <span className="switchacc-gw-pool-right">{poolSummaryRight}</span>
      </div>

      <div className="switchacc-gw-health-row">
        <span className="switchacc-gw-health-label">
          {tr('Trạng thái tài khoản', 'Account Status', '账号状态')}
        </span>
        <span className={`switchacc-gw-health-val${errCount > 0 ? ' has-warn' : ''}`}>
          {errCount > 0
            ? tr(
                `${okCount} OK / ${errCount} cảnh báo`,
                `${okCount} OK / ${errCount} warning`,
                `${okCount} OK / ${errCount} 警告`,
              )
            : tr(`Tất cả OK ${okCount}`, `All OK ${okCount}`, `全部 OK ${okCount}`)}
        </span>
      </div>

      <div className="switchacc-gw-scope-footer">
        <span className="switchacc-gw-scope-note">{scopeNote}</span>
        <span className={`switchacc-gw-mode-tag${autoSwitch ? ' on' : ''}`}>
          {autoSwitch ? 'Auto-Switch' : tr('Chuẩn', 'Standard', '标准')}
        </span>
      </div>

      {/* Exact 7 Cockpit Tools API Service Card Buttons */}
      <div className="card-footer antigravity-card-footer">
        <div className="antigravity-card-actions" style={{ justifyContent: 'flex-end', width: '100%' }}>
          <button
            type="button"
            className="card-action-btn"
            onClick={onAddAccount}
            title={tr(
              'Thêm vào dịch vụ API (Thành viên bộ sưu tập)',
              'Add to API service (Pool member)',
              '添加到 API 服务（池成员）',
            )}
          >
            <FolderPlus size={14} />
          </button>
          <button
            type="button"
            className="card-action-btn"
            onClick={onOpenFolder}
            title={tr('Khởi chạy CLI nhanh', 'Quick launch CLI', '快速启动 CLI')}
          >
            <Terminal size={14} />
          </button>
          <button
            type="button"
            className="card-action-btn"
            onClick={onOpenPoolPanel}
            title={tr('Bảng trạng thái pool tài khoản', 'Account pool status panel', '账号池状态面板')}
          >
            <Database size={14} />
          </button>
          <button
            type="button"
            className="card-action-btn"
            onClick={onOpenDetails}
            title={tr('Mở thống kê mức dùng phiên', 'Open session usage stats', '打开会话用量统计')}
          >
            <ExternalLink size={14} />
          </button>
          <button
            type="button"
            className="card-action-btn"
            onClick={handleRefreshClick}
            disabled={spinning}
            title={tr('Làm mới hạn mức toàn pool', 'Refresh quota for entire pool', '刷新全池配额')}
          >
            <RefreshCw size={14} className={spinning ? 'loading-spinner' : ''} />
          </button>
          <button
            type="button"
            className="card-action-btn success"
            onClick={onLaunchApp}
            title={tr('Khởi chạy ứng dụng Desktop / CLI', 'Launch Desktop / CLI app', '启动桌面端 / CLI 应用')}
          >
            <Play size={14} />
          </button>
          <button
            type="button"
            className={`card-action-btn${autoSwitch ? ' active' : ''}`}
            onClick={onToggleAutoSwitch}
            title={
              autoSwitch
                ? tr('Tắt Auto-Switch', 'Disable Auto-Switch', '关闭 Auto-Switch')
                : tr('Bật Auto-Switch', 'Enable Auto-Switch', '开启 Auto-Switch')
            }
          >
            <Power size={14} />
          </button>
        </div>
      </div>
    </div>
  );
}
