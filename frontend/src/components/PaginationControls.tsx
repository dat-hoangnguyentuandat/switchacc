import { Rows3 } from 'lucide-react';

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
  language = 'vi',
}: PaginationControlsProps) {
  const en = language === 'en';
  const start = totalItems === 0 ? 0 : (currentPage - 1) * pageSize + 1;
  const end = Math.min(totalItems, currentPage * pageSize);

  return (
    <div className="pagination-container switchacc-pagination">
      <div className="pagination-info">
        {en ? `Showing ${start} - ${end} of ${totalItems} items` : `Hiển thị ${start} - ${end} trong tổng số ${totalItems} bản ghi`}
      </div>

      <div className="pagination-controls">
        <div className="switchacc-page-size-pill">
          <Rows3 size={13} />
          <select
            value={pageSize}
            onChange={(e) => onPageSizeChange(Number(e.target.value))}
            aria-label={en ? 'Items per page' : 'Số bản ghi mỗi trang'}
          >
            {PAGE_SIZES.map((sz) => (
              <option key={sz} value={sz}>
                {en ? `${sz} / page` : `${sz} bản ghi/trang`}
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
            {en ? 'Prev' : 'Trang trước'}
          </button>
          <span className="pagination-page">
            {en ? `Page ${currentPage} / ${Math.max(1, totalPages)}` : `Trang ${currentPage} / ${Math.max(1, totalPages)}`}
          </span>
          <button
            type="button"
            className="pagination-btn"
            onClick={onNextPage}
            disabled={currentPage >= totalPages}
          >
            {en ? 'Next' : 'Trang sau'}
          </button>
        </div>
      </div>
    </div>
  );
}
