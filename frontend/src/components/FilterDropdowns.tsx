import { useEffect, useRef, useState } from 'react';
import { Filter, Tag } from 'lucide-react';
import { useI18n } from '../utils/i18n';

export interface MultiFilterOption {
  value: string;
  label: string;
}

export function MultiSelectFilterDropdown({
  options,
  selectedValues,
  allLabel,
  filterLabel,
  onToggleValue,
  onClear,
}: {
  options: MultiFilterOption[];
  selectedValues: string[];
  allLabel: string;
  filterLabel: string;
  onToggleValue: (value: string) => void;
  onClear: () => void;
}) {
  const { tr } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const t = window.setTimeout(() => document.addEventListener('mousedown', onDown), 0);
    return () => {
      window.clearTimeout(t);
      document.removeEventListener('mousedown', onDown);
    };
  }, [open]);

  const count = selectedValues.length;

  return (
    <div className="switchacc-dd" ref={rootRef}>
      <button
        type="button"
        className={`switchacc-dd-trigger${count > 0 ? ' active' : ''}`}
        onClick={() => setOpen((o) => !o)}
      >
        <Filter size={13} />
        <span>{count > 0 ? `${filterLabel} (${count})` : allLabel}</span>
      </button>

      {open && (
        <div className="switchacc-dd-panel">
          <label className={`switchacc-dd-option${count === 0 ? ' selected' : ''}`}>
            <input type="checkbox" checked={count === 0} onChange={onClear} />
            <span>{allLabel}</span>
          </label>
          <div className="switchacc-dd-divider" />
          {options.map((opt) => {
            const checked = selectedValues.includes(opt.value);
            return (
              <label
                key={opt.value}
                className={`switchacc-dd-option${checked ? ' selected' : ''}`}
              >
                <input
                  type="checkbox"
                  checked={checked}
                  onChange={() => onToggleValue(opt.value)}
                />
                <span>{opt.label}</span>
              </label>
            );
          })}
          {count > 0 && (
            <>
              <div className="switchacc-dd-divider" />
              <button type="button" className="switchacc-dd-clear" onClick={onClear}>
                {tr('Xóa bộ lọc', 'Clear filters', '清除筛选')}
              </button>
            </>
          )}
        </div>
      )}
    </div>
  );
}

export function TagFilterDropdown({
  availableTags,
  selectedTags,
  groupByTag,
  onToggleTag,
  onClear,
  onToggleGroupByTag,
}: {
  availableTags: string[];
  selectedTags: string[];
  groupByTag: boolean;
  onToggleTag: (tag: string) => void;
  onClear: () => void;
  onToggleGroupByTag: (enabled: boolean) => void;
  language?: string;
}) {
  const { tr } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const t = window.setTimeout(() => document.addEventListener('mousedown', onDown), 0);
    return () => {
      window.clearTimeout(t);
      document.removeEventListener('mousedown', onDown);
    };
  }, [open]);

  const count = selectedTags.length;

  return (
    <div className="switchacc-dd" ref={rootRef}>
      <button
        type="button"
        className={`switchacc-dd-trigger${count > 0 || groupByTag ? ' active' : ''}`}
        onClick={() => setOpen((o) => !o)}
      >
        <Tag size={13} />
        <span>
          {count > 0
            ? tr(`Thẻ (${count})`, `Tags (${count})`, `标签 (${count})`)
            : tr('Lọc thẻ', 'Tags', '标签筛选')}
        </span>
      </button>

      {open && (
        <div className="switchacc-dd-panel">
          {availableTags.length === 0 ? (
            <div className="switchacc-dd-empty">
              {tr('Chưa có thẻ nào', 'No tags yet', '暂无标签')}
            </div>
          ) : (
            availableTags.map((tag) => {
              const checked = selectedTags.includes(tag);
              return (
                <label
                  key={tag}
                  className={`switchacc-dd-option${checked ? ' selected' : ''}`}
                >
                  <input
                    type="checkbox"
                    checked={checked}
                    onChange={() => onToggleTag(tag)}
                  />
                  <span>{tag}</span>
                </label>
              );
            })
          )}
          <div className="switchacc-dd-divider" />
          <label className="switchacc-dd-option">
            <input
              type="checkbox"
              checked={groupByTag}
              onChange={(e) => onToggleGroupByTag(e.target.checked)}
            />
            <span>{tr('Nhóm theo thẻ', 'Group by tag', '按标签分组')}</span>
          </label>
          {count > 0 && (
            <>
              <div className="switchacc-dd-divider" />
              <button type="button" className="switchacc-dd-clear" onClick={onClear}>
                {tr('Xóa lọc thẻ', 'Clear tag filters', '清除标签筛选')}
              </button>
            </>
          )}
        </div>
      )}
    </div>
  );
}
