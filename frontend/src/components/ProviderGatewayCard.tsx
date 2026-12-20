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
  language = 'vi',
}: ProviderGatewayCardProps) {
  const en = language === 'en';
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
      onToast('Đã sao chép vào clipboard');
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
        <span className="current-tag">{en ? 'Active' : 'Hiện tại'}</span>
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
            title="Sao chép địa chỉ"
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
            title={showKey ? 'Ẩn' : 'Hiện'}
          >
            {showKey ? <EyeOff size={13} /> : <Eye size={13} />}
          </button>
          <button
            type="button"
            className="switchacc-gw-mini-btn"
            onClick={() => copyText('key', keyValue)}
            title="Sao chép"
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
            title="Đồng bộ / Liên kết phiên cục bộ"
          >
            <Link2 size={12} />
            <span>{en ? 'Link' : 'Liên kết'}</span>
          </button>
        </div>
      </div>

      <div className="switchacc-gw-pool-bar" onClick={onOpenPoolPanel} style={{ cursor: 'pointer' }} title="Xem chi tiết pool tài khoản">
        <span className="switchacc-gw-pool-left">{poolSummaryLeft}</span>
        <span className="switchacc-gw-pool-right">{poolSummaryRight}</span>
      </div>

      <div className="switchacc-gw-health-row">
        <span className="switchacc-gw-health-label">{en ? 'Account Status' : 'Trạng thái tài khoản'}</span>
        <span className={`switchacc-gw-health-val${errCount > 0 ? ' has-warn' : ''}`}>
          {errCount > 0
            ? (en ? `${okCount} OK / ${errCount} warning` : `${okCount} OK / ${errCount} cảnh báo`)
            : (en ? `All OK ${okCount}` : `Tất cả OK ${okCount}`)}
        </span>
      </div>

      <div className="switchacc-gw-scope-footer">
        <span className="switchacc-gw-scope-note">{scopeNote}</span>
        <span className={`switchacc-gw-mode-tag${autoSwitch ? ' on' : ''}`}>
          {autoSwitch ? 'Auto-Switch' : (en ? 'Standard' : 'Chuẩn')}
        </span>
      </div>

      {/* Exact 7 Cockpit Tools API Service Card Buttons */}
      <div className="card-footer antigravity-card-footer">
        <div className="antigravity-card-actions" style={{ justifyContent: 'flex-end', width: '100%' }}>
          <button
            type="button"
            className="card-action-btn"
            onClick={onAddAccount}
            title="Thêm vào dịch vụ API (Thành viên bộ sưu tập)"
          >
            <FolderPlus size={14} />
          </button>
          <button
            type="button"
            className="card-action-btn"
            onClick={onOpenFolder}
            title="Khởi chạy CLI nhanh"
          >
            <Terminal size={14} />
          </button>
          <button
            type="button"
            className="card-action-btn"
            onClick={onOpenPoolPanel}
            title="Bảng trạng thái pool tài khoản"
          >
            <Database size={14} />
          </button>
          <button
            type="button"
            className="card-action-btn"
            onClick={onOpenDetails}
            title="Mở thống kê mức dùng phiên"
          >
            <ExternalLink size={14} />
          </button>
          <button
            type="button"
            className="card-action-btn"
            onClick={handleRefreshClick}
            disabled={spinning}
            title="Làm mới hạn mức toàn pool"
          >
            <RefreshCw size={14} className={spinning ? 'loading-spinner' : ''} />
          </button>
          <button
            type="button"
            className="card-action-btn success"
            onClick={onLaunchApp}
            title="Khởi chạy ứng dụng Desktop / CLI"
          >
            <Play size={14} />
          </button>
          <button
            type="button"
            className={`card-action-btn${autoSwitch ? ' active' : ''}`}
            onClick={onToggleAutoSwitch}
            title={autoSwitch ? 'Tắt Auto-Switch' : 'Bật Auto-Switch'}
          >
            <Power size={14} />
          </button>
        </div>
      </div>
    </div>
  );
}
