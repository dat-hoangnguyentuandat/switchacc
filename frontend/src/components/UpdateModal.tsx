import { useEffect, useState } from 'react';
import {
  Download,
  ExternalLink,
  RefreshCw,
  Sparkles,
  AlertTriangle,
  Check,
  X,
} from 'lucide-react';
import { api, type UpdateStatusDTO } from '../api';
import { useI18n } from '../utils/i18n';

interface UpdateModalProps {
  info: UpdateStatusDTO;
  onUpdateInfo: (next: UpdateStatusDTO) => void;
  onSkipVersion: (ver: string) => void;
  onClose: () => void;
  onToast: (msg: string) => void;
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${bytes} B`;
}

export function UpdateModal({
  info,
  onUpdateInfo,
  onSkipVersion,
  onClose,
  onToast,
}: UpdateModalProps) {
  const { tr } = useI18n();
  const [starting, setStarting] = useState(false);

  const isBusy = info.status === 'downloading' || info.status === 'installing' || starting;

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !isBusy) onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [isBusy, onClose]);

  useEffect(() => {
    if (info.status !== 'downloading' && info.status !== 'installing') return;
    let active = true;
    const timer = window.setInterval(async () => {
      try {
        const next = await api.getUpdaterStatus();
        if (active) onUpdateInfo(next);
      } catch {
        // When the app exits to apply update, polling stops naturally.
      }
    }, 500);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [info.status, onUpdateInfo]);

  const handleInstall = async () => {
    if (!info.assetUrl) {
      if (info.releaseUrl) {
        await api.openUrl(info.releaseUrl);
      }
      return;
    }
    setStarting(true);
    try {
      await api.installUpdate();
      onUpdateInfo({ ...info, status: 'downloading', progress: 0, error: '' });
    } catch (e: any) {
      const msg = e?.message || tr('Không thể bắt đầu tải bản cập nhật', 'Unable to start update download', '无法开始下载更新');
      onUpdateInfo({ ...info, status: 'error', error: msg });
      onToast(msg);
    } finally {
      setStarting(false);
    }
  };

  return (
    <div className="switchacc-modal-backdrop" onClick={() => !isBusy && onClose()}>
      <div
        className="switchacc-modal"
        style={{ width: 'min(540px, 94vw)' }}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="switchacc-modal-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
            <div
              style={{
                width: 30,
                height: 30,
                borderRadius: 8,
                background: 'rgba(99, 131, 160, 0.22)',
                border: '1px solid rgba(122, 154, 181, 0.45)',
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                color: '#a1c6e4',
              }}
            >
              <Sparkles size={16} />
            </div>
            <div>
              <h3 style={{ margin: 0 }}>{tr('Có phiên bản mới', 'New Version Available', '发现新版本')}</h3>
              <div style={{ fontSize: 12, color: 'var(--text-muted)', marginTop: 2 }}>
                v{info.currentVersion} -&gt; <strong style={{ color: '#a1c6e4' }}>v{info.latestVersion}</strong>
              </div>
            </div>
          </div>
          <button
            type="button"
            className="btn btn-secondary icon-only"
            disabled={isBusy}
            onClick={onClose}
          >
            <X size={15} />
          </button>
        </div>

        <div className="switchacc-modal-body" style={{ gap: 12 }}>
          {info.releaseNotes && (
            <div
              style={{
                padding: '10px 12px',
                borderRadius: 9,
                background: 'var(--bg-primary)',
                border: '1px solid var(--border-light)',
                fontSize: 12.5,
                lineHeight: 1.55,
                color: 'var(--text-secondary)',
                maxHeight: 220,
                overflowY: 'auto',
                whiteSpace: 'pre-wrap',
              }}
            >
              {info.releaseNotes}
            </div>
          )}

          {(info.status === 'downloading' || info.status === 'installing') && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12.5, color: 'var(--text-secondary)' }}>
                <span>
                  {info.status === 'installing'
                    ? tr(
                        'Đang xác minh SHA-256 và khởi động lại ứng dụng...',
                        'Verifying SHA-256 and restarting the app...',
                        '正在校验 SHA-256 并重启应用...',
                      )
                    : tr(
                        `Đang tải ${info.assetName || 'switchacc.exe'}...`,
                        `Downloading ${info.assetName || 'switchacc.exe'}...`,
                        `正在下载 ${info.assetName || 'switchacc.exe'}...`,
                      )}
                </span>
                <strong>
                  {info.progress}%{' '}
                  {info.totalBytes > 0
                    ? `(${formatBytes(info.downloadedBytes)} / ${formatBytes(info.totalBytes)})`
                    : ''}
                </strong>
              </div>
              <div
                style={{
                  height: 7,
                  borderRadius: 999,
                  background: 'var(--bg-primary)',
                  overflow: 'hidden',
                  border: '1px solid var(--border-light)',
                }}
              >
                <div
                  style={{
                    width: `${Math.max(4, Math.min(100, info.progress))}%`,
                    height: '100%',
                    background: 'linear-gradient(90deg, #36536e, #a1c6e4)',
                    transition: 'width 0.2s ease',
                  }}
                />
              </div>
            </div>
          )}

          {info.status === 'error' && info.error && (
            <div
              style={{
                display: 'flex',
                alignItems: 'flex-start',
                gap: 8,
                padding: '9px 12px',
                borderRadius: 9,
                background: 'rgba(228, 162, 162, 0.12)',
                border: '1px solid rgba(228, 162, 162, 0.35)',
                color: '#e4a2a2',
                fontSize: 12.5,
              }}
            >
              <AlertTriangle size={15} style={{ flexShrink: 0, marginTop: 1 }} />
              <span>{info.error}</span>
            </div>
          )}

          {info.status === 'up_to_date' && (
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 8,
                padding: '9px 12px',
                borderRadius: 9,
                background: 'rgba(160, 206, 174, 0.12)',
                border: '1px solid rgba(160, 206, 174, 0.35)',
                color: '#a0ceae',
                fontSize: 12.5,
              }}
            >
              <Check size={15} />
              <span>
                {tr(
                  `Bạn đang dùng phiên bản mới nhất (v${info.currentVersion}).`,
                  `You are using the latest version (v${info.currentVersion}).`,
                  `当前已是最新版本 (v${info.currentVersion})。`,
                )}
              </span>
            </div>
          )}
        </div>

        <div className="switchacc-modal-footer" style={{ justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
          <div style={{ display: 'flex', gap: 8 }}>
            {info.latestVersion && info.status === 'available' && (
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                disabled={isBusy}
                onClick={() => {
                  onSkipVersion(info.latestVersion!);
                  onClose();
                }}
              >
                {tr('Bỏ qua bản này', 'Skip This Version', '跳过此版本')}
              </button>
            )}
            {info.releaseUrl && (
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => void api.openUrl(info.releaseUrl!)}
              >
                <ExternalLink size={13} />
                <span>GitHub Release</span>
              </button>
            )}
          </div>

          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" className="btn btn-secondary" disabled={isBusy} onClick={onClose}>
              {tr('Để sau', 'Later', '稍后')}
            </button>
            {(info.status === 'available' || info.status === 'error') && (
              <button
                type="button"
                className="btn btn-primary"
                disabled={isBusy}
                onClick={() => void handleInstall()}
              >
                {isBusy ? <RefreshCw size={14} className="loading-spinner" /> : <Download size={14} />}
                <span>
                  {info.assetUrl
                    ? tr('Cập nhật ngay', 'Update Now', '立即更新')
                    : tr('Tải trên GitHub', 'Download on GitHub', '前往 GitHub 下载')}
                </span>
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
