import { useState } from 'react';
import { X, Plus, Copy, Check, Download, Trash2, Tag, FileText, History, Info } from 'lucide-react';
import type { SwitchHistoryEntryDTO } from '../api';

export function TagModal({
  email,
  initialTags,
  onSave,
  onClose,
}: {
  email: string;
  initialTags: string[];
  onSave: (tags: string[]) => Promise<void>;
  onClose: () => void;
}) {
  const [tags, setTags] = useState<string[]>(initialTags || []);
  const [draft, setDraft] = useState('');
  const [saving, setSaving] = useState(false);

  const addTag = () => {
    const t = draft.trim();
    if (!t) return;
    if (!tags.some((x) => x.toLowerCase() === t.toLowerCase())) {
      setTags([...tags, t]);
    }
    setDraft('');
  };

  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div className="switchacc-modal" onClick={(e) => e.stopPropagation()}>
        <div className="switchacc-modal-header">
          <h3 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Tag size={15} />
            <span>Chỉnh sửa thẻ - {email}</span>
          </h3>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body">
          <div style={{ display: 'flex', gap: 8 }}>
            <input
              className="switchacc-input"
              placeholder="Nhập tên thẻ (ví dụ: VIP, Team, Dự phòng)..."
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  addTag();
                }
              }}
            />
            <button type="button" className="btn btn-secondary" onClick={addTag}>
              <Plus size={14} />
              <span>Thêm</span>
            </button>
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, minHeight: 34 }}>
            {tags.length === 0 ? (
              <span style={{ fontSize: 12.5, color: 'var(--text-muted)' }}>Chưa có thẻ nào.</span>
            ) : (
              tags.map((t) => (
                <span key={t} className="switchacc-tag-chip">
                  <span>{t}</span>
                  <button
                    type="button"
                    onClick={() => setTags(tags.filter((x) => x !== t))}
                    aria-label="Xóa thẻ"
                  >
                    <X size={11} />
                  </button>
                </span>
              ))
            )}
          </div>
        </div>
        <div className="switchacc-modal-footer">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            Hủy
          </button>
          <button
            type="button"
            className="btn btn-primary"
            disabled={saving}
            onClick={async () => {
              setSaving(true);
              try {
                await onSave(tags);
                onClose();
              } finally {
                setSaving(false);
              }
            }}
          >
            Lưu thẻ
          </button>
        </div>
      </div>
    </div>
  );
}

export function NoteModal({
  email,
  initialNote,
  onSave,
  onClose,
}: {
  email: string;
  initialNote: string;
  onSave: (note: string) => Promise<void>;
  onClose: () => void;
}) {
  const [note, setNote] = useState(initialNote || '');
  const [saving, setSaving] = useState(false);

  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div className="switchacc-modal" onClick={(e) => e.stopPropagation()}>
        <div className="switchacc-modal-header">
          <h3 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <FileText size={15} />
            <span>Ghi chú tài khoản - {email}</span>
          </h3>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body">
          <textarea
            className="switchacc-input switchacc-textarea"
            style={{ minHeight: 140, fontFamily: 'inherit' }}
            placeholder="Ghi chú riêng cho tài khoản (ngày gia hạn, nguồn mua, ghi chú dự án)..."
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
        </div>
        <div className="switchacc-modal-footer">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            Đóng
          </button>
          <button
            type="button"
            className="btn btn-primary"
            disabled={saving}
            onClick={async () => {
              setSaving(true);
              try {
                await onSave(note);
                onClose();
              } finally {
                setSaving(false);
              }
            }}
          >
            Lưu ghi chú
          </button>
        </div>
      </div>
    </div>
  );
}

export function ExportModal({
  title,
  jsonContent,
  filename,
  onClose,
  onToast,
}: {
  title: string;
  jsonContent: string;
  filename: string;
  onClose: () => void;
  onToast: (msg: string) => void;
}) {
  const [copied, setCopied] = useState(false);

  const handleDownload = () => {
    const blob = new Blob([jsonContent], { type: 'application/json;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    a.click();
    URL.revokeObjectURL(url);
    onToast(`Đã tải xuống ${filename}`);
  };

  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div className="switchacc-modal" style={{ width: 'min(620px, 100%)' }} onClick={(e) => e.stopPropagation()}>
        <div className="switchacc-modal-header">
          <h3>{title}</h3>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body">
          <textarea
            className="switchacc-input switchacc-textarea"
            style={{ minHeight: 240 }}
            value={jsonContent}
            readOnly
          />
        </div>
        <div className="switchacc-modal-footer">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            Đóng
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => {
              void navigator.clipboard?.writeText(jsonContent);
              setCopied(true);
              onToast('Đã sao chép JSON vào clipboard');
              setTimeout(() => setCopied(false), 1600);
            }}
          >
            {copied ? <Check size={14} /> : <Copy size={14} />}
            <span>{copied ? 'Đã chép' : 'Sao chép JSON'}</span>
          </button>
          <button type="button" className="btn btn-primary" onClick={handleDownload}>
            <Download size={14} />
            <span>Tải file .json</span>
          </button>
        </div>
      </div>
    </div>
  );
}

export function HistoryModal({
  title,
  items,
  onClear,
  onClose,
}: {
  title: string;
  items: SwitchHistoryEntryDTO[];
  onClear: () => Promise<void>;
  onClose: () => void;
}) {
  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div className="switchacc-modal" style={{ width: 'min(640px, 100%)' }} onClick={(e) => e.stopPropagation()}>
        <div className="switchacc-modal-header">
          <h3 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <History size={15} />
            <span>{title}</span>
          </h3>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body" style={{ maxHeight: 380, overflowY: 'auto' }}>
          {items.length === 0 ? (
            <div style={{ padding: '24px 0', textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
              Chưa có lịch sử chuyển tài khoản nào.
            </div>
          ) : (
            items.map((h, i) => (
              <div key={`${h.timestamp}-${i}`} className="switchacc-history-row">
                <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                  <strong style={{ fontSize: 13, color: 'var(--text-primary)' }}>{h.email}</strong>
                  <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>{h.timestamp}</span>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8, marginTop: 4 }}>
                  <span style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{h.message}</span>
                  <span className={`switchacc-gw-status${h.success ? ' is-running' : ''}`}>
                    {h.success ? 'Thành công' : 'Lỗi'}
                  </span>
                </div>
              </div>
            ))
          )}
        </div>
        <div className="switchacc-modal-footer">
          {items.length > 0 && (
            <button type="button" className="btn btn-secondary" onClick={onClear}>
              <Trash2 size={14} />
              <span>Xóa lịch sử</span>
            </button>
          )}
          <button type="button" className="btn btn-primary" onClick={onClose}>
            Đóng
          </button>
        </div>
      </div>
    </div>
  );
}

export function DetailsModal({
  title,
  rows,
  errorText,
  onClose,
}: {
  title: string;
  rows: { label: string; value: string }[];
  errorText?: string;
  onClose: () => void;
}) {
  return (
    <div className="switchacc-modal-backdrop" onClick={onClose}>
      <div className="switchacc-modal" style={{ width: 'min(560px, 100%)' }} onClick={(e) => e.stopPropagation()}>
        <div className="switchacc-modal-header">
          <h3 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Info size={15} />
            <span>{title}</span>
          </h3>
          <button type="button" className="btn btn-secondary icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="switchacc-modal-body">
          {rows.map((r) => (
            <div key={r.label} className="switchacc-detail-row">
              <span className="switchacc-detail-label">{r.label}</span>
              <span className="switchacc-detail-val">{r.value || '-'}</span>
            </div>
          ))}
          {errorText && <div className="switchacc-error-banner">{errorText}</div>}
        </div>
        <div className="switchacc-modal-footer">
          <button type="button" className="btn btn-primary" onClick={onClose}>
            Đóng
          </button>
        </div>
      </div>
    </div>
  );
}
