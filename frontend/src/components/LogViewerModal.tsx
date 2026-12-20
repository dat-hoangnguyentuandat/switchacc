import { useEffect, useMemo, useState } from 'react';
import { Copy, Check, FileText, FolderOpen, RefreshCw, X } from 'lucide-react';
import { api, type LogSnapshotDTO } from '../api';
import { useI18n } from '../utils/i18n';

export function LogViewerModal({
  open,
  onClose,
  onToast,
}: {
  open: boolean;
  onClose: () => void;
  onToast: (msg: string) => void;
}) {
  const { tr } = useI18n();
  const [snap, setSnap] = useState<LogSnapshotDTO | null>(null);
  const [selectedFile, setSelectedFile] = useState('');
  const [limit, setLimit] = useState(200);
  const [level, setLevel] = useState<'ALL' | 'INFO' | 'WARN' | 'ERROR'>('ALL');
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(false);
  const [copied, setCopied] = useState(false);

  const load = async (file = selectedFile, lim = limit) => {
    const started = Date.now();
    setLoading(true);
    try {
      const res = await api.getLogs(file, lim);
      setSnap(res);
      if (!file && res.fileName) setSelectedFile(res.fileName);
    } finally {
      window.setTimeout(() => setLoading(false), Math.max(0, 500 - (Date.now() - started)));
    }
  };

  useEffect(() => {
    if (!open) return;
    void load(selectedFile, limit);
  }, [open, selectedFile, limit]);

  const filteredLines = useMemo(() => {
    const raw = (snap?.content || '').split('\n');
    const q = query.trim().toLowerCase();
    return raw.filter((line) => {
      if (level !== 'ALL' && !line.toUpperCase().includes(level)) return false;
      if (q && !line.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [snap, level, query]);

  if (!open) return null;

  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div
        className="switchacc-modal"
        style={{ width: 'min(960px, 95vw)', height: 'min(760px, 88vh)', display: 'flex', flexDirection: 'column' }}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="switchacc-modal-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <FileText size={16} />
            <div>
              <h3 style={{ margin: 0 }}>{tr('Nhật ký hệ thống', 'System Logs', '系统日志')}</h3>
              <div style={{ fontSize: 11.5, color: 'var(--text-muted)', marginTop: 2 }}>
                {snap?.filePath || 'logs/'} · {tr('Cập nhật:', 'Updated:', '更新：')} {snap?.modifiedAt || '-'}
              </div>
            </div>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              onClick={() => void api.openLogsDir()}
              title={tr('Mở thư mục logs', 'Open logs folder', '打开日志文件夹')}
            >
              <FolderOpen size={13} />
              <span>{tr('Thư mục nhật ký', 'Logs Folder', '日志文件夹')}</span>
            </button>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              onClick={() => {
                void navigator.clipboard?.writeText(filteredLines.join('\n'));
                setCopied(true);
                onToast(tr('Đã sao chép nội dung nhật ký', 'Copied log content', '已复制日志内容'));
                window.setTimeout(() => setCopied(false), 1500);
              }}
            >
              {copied ? <Check size={13} /> : <Copy size={13} />}
              <span>{copied ? tr('Đã chép', 'Copied', '已复制') : tr('Sao chép', 'Copy', '复制')}</span>
            </button>
            <button
              type="button"
              className="btn btn-secondary icon-only"
              onClick={() => void load()}
              disabled={loading}
              title={tr('Làm mới nhật ký', 'Refresh logs', '刷新日志')}
            >
              <RefreshCw size={14} className={loading ? 'loading-spinner' : ''} />
            </button>
            <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
              <X size={15} />
            </button>
          </div>
        </div>

        <div style={{ display: 'flex', gap: 8, padding: '10px 18px', borderBottom: '1px solid var(--border-light)', flexWrap: 'wrap' }}>
          <select
            className="switchacc-toolbar-select"
            value={selectedFile}
            onChange={(e) => setSelectedFile(e.target.value)}
            style={{ maxWidth: 220 }}
          >
            {(snap?.files || []).map((f) => (
              <option key={f} value={f}>
                {f}
              </option>
            ))}
          </select>

          <select
            className="switchacc-toolbar-select"
            value={level}
            onChange={(e) => setLevel(e.target.value as any)}
          >
            <option value="ALL">{tr('Tất cả mức', 'All Levels', '全部级别')}</option>
            <option value="INFO">INFO</option>
            <option value="WARN">WARN</option>
            <option value="ERROR">ERROR</option>
          </select>

          <select
            className="switchacc-toolbar-select"
            value={limit}
            onChange={(e) => setLimit(Number(e.target.value))}
          >
            <option value={100}>{tr('100 dòng cuối', 'Last 100 lines', '最近 100 行')}</option>
            <option value={200}>{tr('200 dòng cuối', 'Last 200 lines', '最近 200 行')}</option>
            <option value={500}>{tr('500 dòng cuối', 'Last 500 lines', '最近 500 行')}</option>
            <option value={2000}>{tr('2000 dòng cuối', 'Last 2000 lines', '最近 2000 行')}</option>
          </select>

          <input
            className="switchacc-input"
            style={{ flex: 1, minWidth: 180, height: 34, padding: '0 10px' }}
            placeholder={tr('Lọc nội dung nhật ký...', 'Filter log content...', '筛选日志内容...')}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </div>

        <div style={{ flex: 1, overflow: 'auto', padding: '12px 18px', background: '#141414', fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace', fontSize: 12, lineHeight: 1.55 }}>
          {filteredLines.length === 0 ? (
            <div style={{ color: 'var(--text-muted)', textAlign: 'center', padding: 24 }}>
              {tr('Không có dòng nhật ký nào khớp bộ lọc.', 'No log lines match the filter.', '没有符合筛选条件的日志行。')}
            </div>
          ) : (
            filteredLines.map((line, i) => {
              const upper = line.toUpperCase();
              const color = upper.includes('ERROR')
                ? '#e4a2a2'
                : upper.includes('WARN')
                  ? '#e1c28d'
                  : upper.includes('INFO')
                    ? '#a1c6e4'
                    : '#dedede';
              return (
                <div key={i} style={{ color, whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>
                  {line}
                </div>
              );
            })
          )}
        </div>
      </div>
    </div>
  );
}
