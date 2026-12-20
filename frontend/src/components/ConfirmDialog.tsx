import { useEffect, useState } from 'react';
import { AlertTriangle, X } from 'lucide-react';
import { useI18n } from '../utils/i18n';

export interface ConfirmDialogProps {
  title: string;
  message: string;
  confirmLabel?: string;
  cancelLabel?: string;
  danger?: boolean;
  onConfirm: () => Promise<void> | void;
  onCancel: () => void;
}

export function ConfirmDialog({
  title,
  message,
  confirmLabel,
  cancelLabel,
  danger = true,
  onConfirm,
  onCancel,
}: ConfirmDialogProps) {
  const { tr } = useI18n();
  const [busy, setBusy] = useState(false);
  const resolvedConfirmLabel = confirmLabel ?? tr('Xác nhận', 'Confirm', '确认');
  const resolvedCancelLabel = cancelLabel ?? tr('Hủy', 'Cancel', '取消');

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busy) onCancel();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [busy, onCancel]);

  const handleConfirm = async () => {
    setBusy(true);
    try {
      await onConfirm();
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="switchacc-modal-backdrop" onClick={() => !busy && onCancel()}>
      <div
        className="switchacc-modal"
        style={{ width: 'min(440px, 94vw)' }}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="switchacc-modal-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <AlertTriangle size={16} style={{ color: danger ? '#e4a2a2' : '#e1c28d' }} />
            <h3>{title}</h3>
          </div>
          <button
            type="button"
            className="btn btn-secondary icon-only"
            disabled={busy}
            onClick={onCancel}
          >
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body">
          <div style={{ fontSize: 13.5, lineHeight: 1.55, color: 'var(--text-secondary)', whiteSpace: 'pre-wrap' }}>
            {message}
          </div>
        </div>
        <div className="switchacc-modal-footer">
          <button type="button" className="btn btn-secondary" disabled={busy} onClick={onCancel}>
            {resolvedCancelLabel}
          </button>
          <button
            type="button"
            className={danger ? 'btn btn-danger' : 'btn btn-primary'}
            disabled={busy}
            onClick={() => void handleConfirm()}
            style={
              danger
                ? {
                    background: 'rgba(228, 162, 162, 0.16)',
                    borderColor: 'rgba(228, 162, 162, 0.45)',
                    color: '#e4a2a2',
                  }
                : undefined
            }
          >
            {busy ? tr('Đang xử lý...', 'Processing...', '处理中...') : resolvedConfirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}

export interface PromptDialogProps {
  title: string;
  label?: string;
  initialValue?: string;
  placeholder?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  onConfirm: (value: string) => Promise<void> | void;
  onCancel: () => void;
}

export function PromptDialog({
  title,
  label,
  initialValue = '',
  placeholder = '',
  confirmLabel,
  cancelLabel,
  onConfirm,
  onCancel,
}: PromptDialogProps) {
  const { tr } = useI18n();
  const [val, setVal] = useState(initialValue);
  const [busy, setBusy] = useState(false);
  const resolvedConfirmLabel = confirmLabel ?? tr('Lưu', 'Save', '保存');
  const resolvedCancelLabel = cancelLabel ?? tr('Hủy', 'Cancel', '取消');

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busy) onCancel();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [busy, onCancel]);

  const submit = async () => {
    const trimmed = val.trim();
    if (!trimmed) return;
    setBusy(true);
    try {
      await onConfirm(trimmed);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="switchacc-modal-backdrop" onClick={() => !busy && onCancel()}>
      <div
        className="switchacc-modal"
        style={{ width: 'min(460px, 94vw)' }}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="switchacc-modal-header">
          <h3>{title}</h3>
          <button
            type="button"
            className="btn btn-secondary icon-only"
            disabled={busy}
            onClick={onCancel}
          >
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body">
          {label && <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>{label}</div>}
          <input
            className="switchacc-input"
            autoFocus
            placeholder={placeholder}
            value={val}
            onChange={(e) => setVal(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !busy) void submit();
            }}
          />
        </div>
        <div className="switchacc-modal-footer">
          <button type="button" className="btn btn-secondary" disabled={busy} onClick={onCancel}>
            {resolvedCancelLabel}
          </button>
          <button
            type="button"
            className="btn btn-primary"
            disabled={busy || !val.trim()}
            onClick={() => void submit()}
          >
            {busy ? tr('Đang lưu...', 'Saving...', '保存中...') : resolvedConfirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
