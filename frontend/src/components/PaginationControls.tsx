import { Rows3 } from 'lucide-react';
import { useI18n } from '../utils/i18n';

interface PaginationControlsProps {
  totalItems: number;
  currentPage: number;
  totalPages: number;
  pageSize: number;
  onPageSizeChange: (size: number) => void;
  onPreviousPage: () => void;
  onNextPage: () => void;
  language?: string;
}

const PAGE_SIZES = [10, 20, 50, 100];

export function PaginationControls({
  totalItems,
  currentPage,
  totalPages,
  pageSize,
  onPageSizeChange,
  onPreviousPage,
  onNextPage,
}: PaginationControlsProps) {
  const { tr } = useI18n();
  const start = totalItems === 0 ? 0 : (currentPage - 1) * pageSize + 1;
  const end = Math.min(totalItems, currentPage * pageSize);

  return (
    <div className="pagination-container switchacc-pagination">
      <div className="pagination-info">
        {tr(
          `Hiển thị ${start} - ${end} trong tổng số ${totalItems} bản ghi`,
          `Showing ${start} - ${end} of ${totalItems} items`,
          `显示第 ${start} - ${end} 项，共 ${totalItems} 项`,
        )}
      </div>

      <div className="pagination-controls">
        <div className="switchacc-page-size-pill">
          <Rows3 size={13} />
          <select
            value={pageSize}
            onChange={(e) => onPageSizeChange(Number(e.target.value))}
            aria-label={tr('Số bản ghi mỗi trang', 'Items per page', '每页显示数量')}
          >
            {PAGE_SIZES.map((sz) => (
              <option key={sz} value={sz}>
                {tr(`${sz} bản ghi/trang`, `${sz} / page`, `${sz} 条/页`)}
              </option>
            ))}
          </select>
        </div>

        <div className="pagination-buttons">
          <button
            type="button"
            className="pagination-btn"
            onClick={onPreviousPage}
            disabled={currentPage <= 1}
          >
            {tr('Trang trước', 'Prev', '上一页')}
          </button>
          <span className="pagination-page">
            {tr(
              `Trang ${currentPage} / ${Math.max(1, totalPages)}`,
              `Page ${currentPage} / ${Math.max(1, totalPages)}`,
              `第 ${currentPage} / ${Math.max(1, totalPages)} 页`,
            )}
          </span>
          <button
            type="button"
            className="pagination-btn"
            onClick={onNextPage}
            disabled={currentPage >= totalPages}
          >
            {tr('Trang sau', 'Next', '下一页')}
          </button>
        </div>
      </div>
    </div>
  );
}
